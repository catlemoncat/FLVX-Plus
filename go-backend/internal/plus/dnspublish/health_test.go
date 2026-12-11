package dnspublish

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type healthFake struct {
	rows             []Record
	created, deleted int
	listErr          bool
	changed          bool
	lists            int
}

func (f *healthFake) List(_ context.Context, _ string) ([]Record, error) {
	f.lists++
	if f.listErr {
		return nil, errors.New("private provider response")
	}
	out := append([]Record{}, f.rows...)
	if f.changed && f.lists%2 == 0 && len(out) > 0 {
		out[0].TTL++
	}
	return out, nil
}
func (f *healthFake) Create(_ context.Context, r Record) (Record, error) {
	f.created++
	r.ID = r.Content
	f.rows = append(f.rows, r)
	return r, nil
}
func (f *healthFake) Delete(_ context.Context, id string) error {
	for i, r := range f.rows {
		if r.ID == id {
			f.rows = append(f.rows[:i], f.rows[i+1:]...)
			f.deleted++
			return nil
		}
	}
	return errors.New("not found")
}
func hc(mode string) HealthConfig {
	return HealthConfig{Mode: mode, Owner: strings.Repeat("c", 32), Port: 30000, Request: Request{Name: "health.example.com", Addresses: []string{"8.8.8.8", "1.1.1.1"}, TTL: 300}}
}
func monitor(t *testing.T, mode string, f *healthFake) (*Monitor, map[string]bool) {
	t.Helper()
	m, e := NewMonitor(cfg(), hc(mode), f)
	if e != nil {
		t.Fatal(e)
	}
	up := map[string]bool{"8.8.8.8": true, "1.1.1.1": true}
	m.probe = func(_ context.Context, ip string, _ int) (time.Duration, bool) { return 2 * time.Millisecond, up[ip] }
	return m, up
}
func ticks(m *Monitor, n int) {
	for i := 0; i < n; i++ {
		m.Tick(context.Background())
	}
}
func TestHealthFailoverRecovery(t *testing.T) {
	f := &healthFake{}
	m, up := monitor(t, "active", f)
	ticks(m, 2)
	if f.created != 0 {
		t.Fatal("early publish")
	}
	ticks(m, 3)
	if f.created != 2 || len(f.rows) != 2 {
		t.Fatal(f)
	}
	up["8.8.8.8"] = false
	ticks(m, 2)
	if f.deleted != 0 {
		t.Fatal("early deletion")
	}
	ticks(m, 1)
	if f.deleted != 1 || len(f.rows) != 1 || f.rows[0].Content != "1.1.1.1" {
		t.Fatal(f)
	}
	up["1.1.1.1"] = false
	ticks(m, 4)
	if f.deleted != 1 || len(f.rows) != 1 {
		t.Fatal("last record removed")
	}
	up["8.8.8.8"] = true
	ticks(m, 2)
	if f.created != 2 {
		t.Fatal("early restore")
	}
	ticks(m, 1)
	if f.created != 3 || len(f.rows) != 2 {
		t.Fatal(f)
	}
	ticks(m, 2)
	if len(f.rows) != 1 || f.rows[0].Content != "8.8.8.8" {
		t.Fatal(f)
	}
	t.Log("3-failure removal, all-down retention, 3-success recovery, create-before-delete")
}
func TestHealthObserveAndUnowned(t *testing.T) {
	f := &healthFake{}
	m, up := monitor(t, "observe", f)
	ticks(m, 5)
	if f.created != 0 || f.deleted != 0 {
		t.Fatal(f)
	}
	if m.Status().Mode != "observe" || !m.Status().DNSKnown {
		t.Fatal(m.Status())
	}
	m, up = monitor(t, "active", f)
	f.rows = []Record{{ID: "old", Name: hc("active").Request.Name, Content: "8.8.8.8", Type: "A", TTL: 300}}
	up["8.8.8.8"] = false
	ticks(m, 5)
	if f.created != 0 || f.deleted != 0 || m.Status().DNSKnown {
		t.Fatal(f, m.Status())
	}
	f.rows[0].Comment = "flvx-plus-health:other"
	ticks(m, 2)
	if f.created != 0 || f.deleted != 0 {
		t.Fatal(f)
	}
}
func TestHealthSameFamilyAndProviderFailure(t *testing.T) {
	f := &healthFake{}
	c := hc("active")
	c.Request.Addresses = []string{"8.8.8.8", "2606:4700:4700::1111"}
	m, e := NewMonitor(cfg(), c, f)
	if e != nil {
		t.Fatal(e)
	}
	up := true
	m.probe = func(_ context.Context, ip string, _ int) (time.Duration, bool) {
		return time.Millisecond, ip != "8.8.8.8" || up
	}
	ticks(m, 5)
	up = false
	ticks(m, 4)
	if f.deleted != 0 || len(f.rows) != 2 {
		t.Fatal("last IPv4 record removed", f)
	}
	f.listErr = true
	ticks(m, 1)
	if m.Status().DNSKnown || strings.Contains(m.Status().Message, "private") {
		t.Fatal(m.Status())
	}
}
func TestHealthDriftAndRestart(t *testing.T) {
	f := &healthFake{}
	m, up := monitor(t, "active", f)
	ticks(m, 5)
	m, up = monitor(t, "active", f)
	up["8.8.8.8"] = false
	ticks(m, 2)
	if f.deleted != 0 {
		t.Fatal("startup bypassed thresholds")
	}
	f.changed = true
	f.lists = 0
	ticks(m, 1)
	if f.deleted != 0 || !strings.Contains(m.Status().Message, "变化") {
		t.Fatal(f, m.Status())
	}
	f.changed = false
	ticks(m, 1)
	if f.deleted != 1 {
		t.Fatal(f)
	}
}
func TestHealthTCPReal(t *testing.T) {
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, e := ln.Accept()
		if e == nil {
			c.Close()
		}
	}()
	if _, ok := probeTCP(context.Background(), "127.0.0.1", port); !ok {
		t.Fatal("live endpoint failed")
	}
	<-done
	ln.Close()
	if _, ok := probeTCP(context.Background(), "127.0.0.1", port); ok {
		t.Fatal("closed endpoint succeeded")
	}
	t.Log("real local TCP handshake and closed-port failure")
}
func TestHealthConfigAndStatusHTTP(t *testing.T) {
	for _, mode := range []string{"", "off"} {
		m, e := MonitorFromEnv(Config{}, func(k string) string {
			if k == "FLVX_PLUS_DNS_HEALTH_MODE" {
				return mode
			}
			return ""
		})
		if e != nil || m != nil {
			t.Fatal(m, e)
		}
	}
	c := hc("active")
	c.Owner = ""
	if _, e := NewMonitor(cfg(), c, &healthFake{}); e == nil {
		t.Fatal("missing owner")
	}
	c = hc("active")
	c.Request.Addresses[0] = "127.0.0.1"
	if _, e := NewMonitor(cfg(), c, &healthFake{}); e == nil {
		t.Fatal("local probe target")
	}
	var m *Monitor
	h := m.HTTP(func(r *http.Request) bool { return r.Header.Get("X-Test-Admin") == "yes" })
	for _, admin := range []bool{false, true} {
		r := httptest.NewRequest("POST", "/api/v1/tunnel/dns-health/status", nil)
		if admin {
			r.Header.Set("X-Test-Admin", "yes")
		}
		w := httptest.NewRecorder()
		h(w, r)
		var x struct {
			Code int
			Data HealthStatus
		}
		if json.Unmarshal(w.Body.Bytes(), &x) != nil {
			t.Fatal(w.Body.String())
		}
		if admin && (x.Code != 0 || x.Data.Mode != "off") || !admin && x.Code != 403 {
			t.Fatal(x)
		}
	}
}
func TestCloudflareHealthDeleteHTTP(t *testing.T) {
	id := strings.Repeat("b", 32)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "DELETE" || r.URL.Path != "/zones/"+cfg().ZoneID+"/dns_records/"+id || r.Header.Get("Authorization") != "Bearer "+cfg().Token {
			t.Error("invalid request")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]string{"id": id}})
	}))
	defer srv.Close()
	p := &cloudflare{zone: cfg().ZoneID, token: cfg().Token, base: srv.URL, client: srv.Client()}
	if e := p.Delete(context.Background(), "../bad"); e == nil || calls != 0 {
		t.Fatal(e, calls)
	}
	if e := p.Delete(context.Background(), id); e != nil || calls != 1 {
		t.Fatal(e, calls)
	}
}
func TestHealthBlocksManualPublish(t *testing.T) {
	f := &fake{}
	s := Service{cfg(), f}
	q := query()
	p, e := s.Preview(context.Background(), q)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(confirmed(q, p))
	w := httptest.NewRecorder()
	s.HTTP(true, func(*http.Request) bool { return true }, q.Name)(w, httptest.NewRequest("POST", "/api/v1/tunnel/dns-publish/apply", strings.NewReader(string(b))))
	if f.calls != 0 || !strings.Contains(w.Body.String(), "自动健康检查") {
		t.Fatal(w.Body.String(), f.calls)
	}
}
