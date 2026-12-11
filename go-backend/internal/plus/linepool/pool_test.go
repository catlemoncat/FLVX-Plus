package linepool

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/http/middleware"
)

type disk struct{ dir, identity string }

func (d *disk) NodeIdentity(id int64) (string, error) {
	if id != 1 {
		return "", nil
	}
	return d.identity, nil
}
func (d *disk) Read(k string) (string, error) {
	b, e := os.ReadFile(filepath.Join(d.dir, k))
	if os.IsNotExist(e) {
		return "", nil
	}
	return string(b), e
}
func (d *disk) Write(k, v string, _ int64) error {
	return os.WriteFile(filepath.Join(d.dir, k), []byte(v), 0600)
}
func direct() Entry { return Entry{Label: "广港 IX", Kind: "ix", Mode: "direct", IP: "10.20.150.37"} }
func nat() Entry {
	return Entry{Label: "IEPL NAT", Kind: "iepl", Mode: "nat", IP: "192.0.2.10", Port: 31000, ListenIP: "10.20.150.37", ListenPort: 30000}
}
func TestNormalizeDirectAndNAT(t *testing.T) {
	a := direct()
	a.IP = " ::ffff:10.20.150.37 "
	b := nat()
	b.ListenIP = "2001:0db8:0:0:0:0:0:1"
	v, e := Normalize([]Entry{a, b})
	if e != nil || v[0].IP != "10.20.150.37" || v[1].ListenIP != "2001:db8::1" {
		t.Fatal(v, e)
	}
	v, e = Normalize([]Entry{})
	if e != nil || v == nil {
		t.Fatal(v, e)
	}
}
func TestRejectInvalidEndpoint(t *testing.T) {
	for _, ip := range []string{"localhost", "127.0.0.1", "::1", "0.0.0.0", "::", "ff02::1", "fe80::1%eth0", "169.254.169.254", "10.0.0.1:443", "255.255.255.255"} {
		v := direct()
		v.IP = ip
		if _, e := Normalize([]Entry{v}); !errors.Is(e, ErrInvalid) {
			t.Fatalf("accepted %s", ip)
		}
	}
	v := nat()
	v.ListenPort = 0
	if _, e := Normalize([]Entry{v}); e == nil {
		t.Fatal("accepted missing listen port")
	}
	v = direct()
	v.Port = 1
	if _, e := Normalize([]Entry{v}); e == nil {
		t.Fatal("accepted direct port")
	}
	if _, e := Normalize([]Entry{direct(), direct()}); e == nil {
		t.Fatal("duplicate")
	}
	if _, e := Normalize(make([]Entry, 33)); e == nil {
		t.Fatal("too many")
	}
	if _, e := Normalize(nil); e == nil {
		t.Fatal("null")
	}
}
func TestPersistenceAndRevision(t *testing.T) {
	d := &disk{t.TempDir(), "first"}
	s := Service{d}
	v, e := s.Get(1)
	if e != nil || v.Revision != 0 || v.Entries == nil {
		t.Fatal(v, e)
	}
	v, e = s.Save(1, 0, []Entry{direct(), nat()})
	if e != nil || v.Revision != 1 {
		t.Fatal(v, e)
	}
	next, e := (Service{&disk{d.dir, d.identity}}).Get(1)
	if e != nil || !reflect.DeepEqual(v, next) {
		t.Fatal(next, e)
	}
	if _, e = s.Save(1, 0, []Entry{}); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if got, _ := s.Get(1); !reflect.DeepEqual(got, v) {
		t.Fatal(got)
	}
	v, e = s.Save(1, 1, []Entry{})
	if e != nil || v.Revision != 2 || len(v.Entries) != 0 {
		t.Fatal(v, e)
	}
	d.identity = "replacement"
	v, e = s.Get(1)
	if e != nil || v.Revision != 0 || len(v.Entries) != 0 {
		t.Fatal(v, e)
	}
	if _, e = s.Get(2); !errors.Is(e, ErrMissing) {
		t.Fatal(e)
	}
}
func TestConcurrentRevisionConflict(t *testing.T) {
	s := Service{&disk{t.TempDir(), "first"}}
	var wg sync.WaitGroup
	results := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := s.Save(1, 0, []Entry{direct()}); results <- e }()
	}
	wg.Wait()
	close(results)
	ok, conflict := 0, 0
	for e := range results {
		if e == nil {
			ok++
		} else if errors.Is(e, ErrConflict) {
			conflict++
		} else {
			t.Fatal(e)
		}
	}
	if ok != 1 || conflict != 19 {
		t.Fatal(ok, conflict)
	}
}
func TestLinePoolHTTPJWT(t *testing.T) {
	d := &disk{t.TempDir(), "first"}
	s := Service{d}
	admin := func(r *http.Request) bool {
		c, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
		return ok && c.RoleID == 0
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/node/line-pool/get", s.HTTP(false, admin))
	mux.HandleFunc("/api/v1/node/line-pool/save", s.HTTP(true, admin))
	secret := "isolated-test-only"
	now := time.Now()
	token, _ := auth.GenerateTokenAt(1, "admin", 0, secret, now)
	user, _ := auth.GenerateTokenAt(2, "user", 1, secret, now)
	restricted, _ := auth.GenerateLoginTokenAt(1, "admin", 0, secret, now, true)
	server := httptest.NewServer(middleware.JWT(middleware.AuthOptions{JWTSecret: secret, GetUserAuthState: func(id int64) (*auth.UserAuthState, error) {
		role := 0
		if id == 2 {
			role = 1
		}
		return &auth.UserAuthState{ID: id, RoleID: role, Status: 1}, nil
	}})(mux))
	defer server.Close()
	call := func(path, token, body string, code int) envelope {
		t.Helper()
		req, e := http.NewRequest("POST", server.URL+"/api/v1/node/line-pool"+path, bytes.NewBufferString(body))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Authorization", token)
		res, e := server.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		var v envelope
		if e = json.NewDecoder(res.Body).Decode(&v); e != nil || v.Code != code {
			t.Fatalf("%s got %#v %v want %d", path, v, e, code)
		}
		return v
	}
	get := `{"nodeId":1}`
	save := `{"nodeId":1,"revision":0,"entries":[{"label":"IX","kind":"ix","mode":"direct","ip":"10.20.150.37"}]}`
	call("/get", "", get, 401)
	call("/get", user, get, 403)
	call("/save", restricted, save, 403)
	call("/save", user, save, 403)
	call("/get", token, get, 0)
	call("/get", token, `{"nodeId":2}`, -1)
	call("/save", token, `{"nodeId":1,"entries":[]}`, -1)
	call("/save", token, `{"nodeId":1,"revision":0,"entries":null}`, -1)
	call("/get", token, get+`{}`, -1)
	call("/get", token, get+strings.Repeat(" ", 65536), -1)
	call("/get", token, `{"nodeId":1,"unexpected":true}`, -1)
	v := call("/save", token, save, 0)
	if v.Data.Revision != 1 {
		t.Fatal(v)
	}
	call("/save", token, save, 409)
	if r := call("/get", token, get, 0); !reflect.DeepEqual(r.Data, v.Data) {
		t.Fatal(r)
	}
	call("/save", token, `{"nodeId":1,"revision":1,"entries":[]}`, 0)
	t.Log("15 actual HTTP requests with JWT middleware, disk-backed test adapter")
}
