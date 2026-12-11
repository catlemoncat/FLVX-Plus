package opscenter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNodeRuleIdentityAndSnapshot(t *testing.T) {
	r := NodeThresholds{"1:10": {60, 80, 90, 95}}
	if !r.Valid() {
		t.Fatal(r)
	}
	samples := []NodeSample{{NodeID: 1, CreatedAt: 10, Status: 1, Timestamp: 100, CPU: 70}, {NodeID: 2, CreatedAt: 10, Status: 1, Timestamp: 100, CPU: 70}}
	s := EvaluateWithNodeThresholds(samples, 100, DefaultThresholds(), r)
	if len(s.Alerts) != 1 || s.Alerts[0].NodeID != 1 {
		t.Fatal(s)
	}
	samples[0].CreatedAt = 11
	s = EvaluateWithNodeThresholds(samples, 100, DefaultThresholds(), r)
	if len(s.Alerts) != 0 {
		t.Fatal(s)
	}
	if _, e := ParseNodeThresholds(`{"1:10":{"cpu":0,"memory":80,"disk":90,"critical":95}}`); e == nil {
		t.Fatal("accepted invalid")
	}
}
func TestNodeRuleChangeRequiresThreeFreshSamples(t *testing.T) {
	s, _ := ParseIncidents("")
	n := NodeSample{NodeID: 1, CreatedAt: 1, Status: 1, CPU: 90}
	r := NodeThresholds{"1:1": {70, 80, 90, 95}}
	for i := int64(1); i <= 4; i++ {
		n.Timestamp = i * 30000
		var over NodeThresholds
		if i >= 3 {
			over = r
		}
		if e := s.AdvanceWithNodeThresholds([]NodeSample{n}, n.Timestamp, false, DefaultThresholds(), over); e != nil {
			t.Fatal(e)
		}
	}
	if len(s.Events) != 0 {
		t.Fatal(s.Events)
	}
	n.Timestamp = 150000
	if e := s.AdvanceWithNodeThresholds([]NodeSample{n}, n.Timestamp, false, DefaultThresholds(), r); e != nil || len(s.Events) != 1 {
		t.Fatal(e, s.Events)
	}
}
func TestTelegramTestMessage(t *testing.T) {
	called := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		if !strings.HasSuffix(r.URL.Path, "/sendMessage") {
			t.Error(r.URL.Path)
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer s.Close()
	b, e := NewTelegram("12345:abcdefghijklmnopqrstuvwxyz", "-123")
	if e != nil {
		t.Fatal(e)
	}
	b.origin = s.URL
	b.client = s.Client()
	if e = b.Test(context.Background()); e != nil || called != 1 {
		t.Fatal(e, called)
	}
}
