package dnspublish

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go-backend/internal/auth"
	"go-backend/internal/http/middleware"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func cfg() Config {
	return Config{ZoneID: strings.Repeat("a", 32), ZoneName: "example.com", Token: "test-token-not-real"}
}
func query() Request {
	return Request{Name: "entry.example.com", Addresses: []string{"8.8.8.8", "2606:4700:4700::1111"}, TTL: 300}
}

type fake struct {
	records []Record
	calls   int
	failAt  int
}

func (f *fake) List(context.Context, string) ([]Record, error) {
	return append([]Record{}, f.records...), nil
}
func (f *fake) Create(_ context.Context, r Record) (Record, error) {
	f.calls++
	if f.calls == f.failAt {
		return Record{}, errors.New("secret should never leak")
	}
	r.ID = "new-" + r.Type
	f.records = append(f.records, r)
	return r, nil
}
func confirmed(q Request, p Plan) Request {
	q.Confirm = p.Name
	q.Fingerprint = p.Fingerprint
	return q
}
func TestValidation(t *testing.T) {
	for _, name := range []string{"example.com", "fakeexample.com", "x.other.com", "*.example.com", "a..example.com", "x/a.example.com", "a_.example.com"} {
		q := query()
		q.Name = name
		if _, _, e := desired(cfg(), q); e == nil {
			t.Fatal(name)
		}
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.2", "169.254.1.1", "100.64.1.2", "::1", "fc00::1", "fe80::1%eth0", "192.0.2.1", "2001:db8::1", "example.com", "::ffff:127.0.0.1", "0.0.0.0", "224.0.0.1"} {
		q := query()
		q.Addresses = []string{ip}
		if _, _, e := desired(cfg(), q); e == nil {
			t.Fatal(ip)
		}
	}
	q := query()
	q.Addresses = []string{"8.8.8.8", "::ffff:8.8.8.8"}
	if _, _, e := desired(cfg(), q); e == nil {
		t.Fatal("duplicate")
	}
	q = query()
	q.TTL = 59
	if _, _, e := desired(cfg(), q); e == nil {
		t.Fatal("ttl")
	}
	q = query()
	if _, _, e := desired(Config{}, q); !errors.Is(e, errDisabled) {
		t.Fatal(e)
	}
	q = query()
	q.Name = "ENTRY.Example.com."
	name, records, e := desired(cfg(), q)
	if e != nil || name != "entry.example.com" || len(records) != 2 {
		t.Fatal(name, records, e)
	}
}
func TestPreviewApplyIdempotency(t *testing.T) {
	f := &fake{}
	s := Service{cfg(), f}
	q := query()
	p, e := s.Preview(context.Background(), q)
	if e != nil || len(p.Missing) != 2 || f.calls != 0 {
		t.Fatal(p, e)
	}
	if _, e = s.Apply(context.Background(), q); e == nil {
		t.Fatal("unconfirmed")
	}
	p, e = s.Apply(context.Background(), confirmed(q, p))
	if e != nil || len(p.Created) != 2 || f.calls != 2 {
		t.Fatal(p, e)
	}
	p, e = s.Preview(context.Background(), q)
	if e != nil || len(p.Missing) != 0 || len(p.Existing) != 2 {
		t.Fatal(p, e)
	}
	p, e = s.Apply(context.Background(), confirmed(q, p))
	if e != nil || f.calls != 2 || len(p.Created) != 0 {
		t.Fatal(p, e)
	}
}
func TestStaleAndConflicts(t *testing.T) {
	q := query()
	f := &fake{}
	s := Service{cfg(), f}
	p, _ := s.Preview(context.Background(), q)
	f.records = []Record{{ID: "existing", Name: q.Name, Type: "A", Content: "1.1.1.1", TTL: 300}}
	if _, e := s.Apply(context.Background(), confirmed(q, p)); !errors.Is(e, errStale) {
		t.Fatal(e)
	}
	p, _ = s.Preview(context.Background(), q)
	if len(p.Blockers) != 1 {
		t.Fatal(p)
	}
	if _, e := s.Apply(context.Background(), confirmed(q, p)); e == nil || f.calls != 0 {
		t.Fatal(e)
	}
	for _, r := range []Record{{Name: q.Name, Type: "CNAME", Content: "other.example.com"}, {Name: q.Name, Type: "NS", Content: "other.example.com"}, {Name: q.Name, Type: "A", Content: "8.8.8.8", Proxied: true}} {
		f.records = []Record{r}
		p, _ = s.Preview(context.Background(), q)
		if len(p.Blockers) == 0 {
			t.Fatal(r)
		}
	}
}
func TestPartialFailure(t *testing.T) {
	f := &fake{failAt: 2}
	s := Service{cfg(), f}
	q := query()
	p, _ := s.Preview(context.Background(), q)
	p, e := s.Apply(context.Background(), confirmed(q, p))
	if !errors.Is(e, errProvider) || len(p.Created) != 1 || len(f.records) != 1 {
		t.Fatal(p, e)
	}
	p, e = s.Preview(context.Background(), q)
	if e != nil || len(p.Missing) != 1 {
		t.Fatal(p, e)
	}
}
func TestCloudflareLocalHTTP(t *testing.T) {
	q := query()
	var records []Record
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+cfg().Token || r.URL.Path != "/zones/"+cfg().ZoneID+"/dns_records" {
			t.Error("wrong provider request")
			http.Error(w, "bad", 400)
			return
		}
		methods = append(methods, r.Method)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			if r.URL.Query().Get("name.exact") != q.Name {
				t.Error("missing exact filter")
			}
			if records == nil {
				records = []Record{}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": records, "result_info": map[string]int{"total_pages": 1}})
			return
		}
		if r.Method != "POST" {
			t.Error("unexpected mutation", r.Method)
			http.Error(w, "bad", 400)
			return
		}
		var rec Record
		if json.NewDecoder(r.Body).Decode(&rec) != nil || rec.Proxied || rec.TTL != 300 || rec.Name != q.Name {
			t.Error("bad payload", rec)
		}
		rec.ID = "new-" + rec.Type
		records = append(records, rec)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": rec})
	}))
	defer server.Close()
	c := cfg()
	s := Service{c, &cloudflare{zone: c.ZoneID, token: c.Token, base: server.URL, client: server.Client()}}
	p, e := s.Preview(context.Background(), q)
	if e != nil {
		t.Fatal(e)
	}
	p, e = s.Apply(context.Background(), confirmed(q, p))
	if e != nil || len(p.Created) != 2 || strings.Join(methods, ",") != "GET,GET,POST,POST" {
		t.Fatal(p, e, methods)
	}
	t.Log("4 real local HTTP provider requests, preview and two DNS-only creates")
}
func TestProviderPaginationAndFailure(t *testing.T) {
	pages := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		if pages == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []Record{{ID: "a", Name: "entry.example.com", Type: "A", Content: "8.8.8.8"}}, "result_info": map[string]int{"total_pages": 2}})
			return
		}
		if pages == 2 {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []Record{{ID: "b", Name: "entry.example.com", Type: "AAAA", Content: "2606:4700:4700::1111"}}, "result_info": map[string]int{"total_pages": 2}})
			return
		}
		http.Error(w, "secret", 502)
	}))
	defer server.Close()
	c := cfg()
	p := &cloudflare{zone: c.ZoneID, token: c.Token, base: server.URL, client: server.Client()}
	r, e := p.List(context.Background(), query().Name)
	if e != nil || len(r) != 2 {
		t.Fatal(r, e)
	}
	if _, e = p.List(context.Background(), query().Name); !errors.Is(e, errProvider) {
		t.Fatal(e)
	}
}
func TestAdminHTTPJWT(t *testing.T) {
	f := &fake{}
	s := Service{cfg(), f}
	admin := func(r *http.Request) bool {
		c, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
		return ok && c.RoleID == 0
	}
	m := http.NewServeMux()
	m.HandleFunc("/api/v1/tunnel/dns-publish/preview", s.HTTP(false, admin))
	m.HandleFunc("/api/v1/tunnel/dns-publish/apply", s.HTTP(true, admin))
	secret := "isolated-secret"
	now := time.Now()
	a, _ := auth.GenerateTokenAt(1, "admin", 0, secret, now)
	u, _ := auth.GenerateTokenAt(2, "user", 1, secret, now)
	restricted, _ := auth.GenerateLoginTokenAt(1, "admin", 0, secret, now, true)
	srv := httptest.NewServer(middleware.JWT(middleware.AuthOptions{JWTSecret: secret, GetUserAuthState: func(id int64) (*auth.UserAuthState, error) {
		role := 0
		if id == 2 {
			role = 1
		}
		return &auth.UserAuthState{ID: id, RoleID: role, Status: 1}, nil
	}})(m))
	defer srv.Close()
	call := func(path, token string, body []byte, code int) Plan {
		t.Helper()
		r, _ := http.NewRequest("POST", srv.URL+"/api/v1/tunnel/dns-publish/"+path, bytes.NewReader(body))
		r.Header.Set("Authorization", token)
		res, e := srv.Client().Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		var v struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data Plan   `json:"data"`
		}
		if json.NewDecoder(res.Body).Decode(&v) != nil || v.Code != code {
			t.Fatalf("want %d got %#v", code, v)
		}
		if strings.Contains(v.Msg, cfg().Token) {
			t.Fatal("leak")
		}
		return v.Data
	}
	q := query()
	b, _ := json.Marshal(q)
	call("preview", "", b, 401)
	call("preview", u, b, 403)
	call("apply", restricted, b, 403)
	call("preview", a, append(append([]byte{}, b...), []byte("{}")...), -1)
	call("preview", a, []byte(`{"unknown":1}`), -1)
	call("preview", a, append(append([]byte{}, b...), bytes.Repeat([]byte(" "), 16384)...), -1)
	p := call("preview", a, b, 0)
	call("apply", a, b, -1)
	b, _ = json.Marshal(confirmed(q, p))
	p = call("apply", a, b, 0)
	if len(p.Created) != 2 {
		t.Fatal(p)
	}
	t.Log("9 real local panel HTTP requests through JWT middleware")
}
