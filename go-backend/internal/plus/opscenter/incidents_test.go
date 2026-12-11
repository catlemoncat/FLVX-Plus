package opscenter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func resource(now int64, cpu float64) NodeSample {
	return NodeSample{NodeID: 1, CreatedAt: 10, Name: "test", Status: 1, Timestamp: now, CPU: cpu}
}
func state(t *testing.T) IncidentState {
	t.Helper()
	s, e := ParseIncidents("")
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func advance(t *testing.T, s *IncidentState, n []NodeSample, now int64) {
	t.Helper()
	if e := s.Advance(n, now, true); e != nil {
		t.Fatal(e)
	}
}
func TestIncidentSustainedAndRecovery(t *testing.T) {
	s := state(t)
	for i := int64(1); i <= 3; i++ {
		now := i * 30000
		advance(t, &s, []NodeSample{resource(now, 90)}, now)
	}
	if len(s.Events) != 1 || s.Events[0].Transition != "opened" || len(s.View(true).Active) != 1 {
		t.Fatal(s)
	}
	for i := int64(4); i <= 7; i++ {
		now := i * 30000
		advance(t, &s, []NodeSample{resource(now, 90)}, now)
	}
	if len(s.Events) != 1 {
		t.Fatal("duplicate")
	}
	for i := int64(8); i <= 10; i++ {
		now := i * 30000
		advance(t, &s, []NodeSample{resource(now, 10)}, now)
	}
	if len(s.Events) != 2 || s.Events[1].Transition != "recovered" || len(s.View(true).Active) != 0 {
		t.Fatal(s)
	}
}
func TestIncidentRepeatedMetricAndGap(t *testing.T) {
	s := state(t)
	n := resource(30000, 90)
	for i := int64(1); i <= 4; i++ {
		advance(t, &s, []NodeSample{n}, i*30000)
	}
	if len(s.Events) != 0 {
		t.Fatal("repeated metric counted")
	}
	advance(t, &s, []NodeSample{resource(240000, 90)}, 240000)
	advance(t, &s, []NodeSample{resource(270000, 90)}, 270000)
	if len(s.Events) != 0 {
		t.Fatal("gap counted")
	}
	advance(t, &s, []NodeSample{resource(300000, 90)}, 300000)
	if len(s.Events) != 1 {
		t.Fatal(s)
	}
}
func TestIncidentUnknownDoesNotRecover(t *testing.T) {
	s := state(t)
	for i := int64(1); i <= 3; i++ {
		now := i * 30000
		advance(t, &s, []NodeSample{resource(now, 90)}, now)
	}
	for i := int64(4); i <= 6; i++ {
		n := resource(1, 0)
		advance(t, &s, []NodeSample{n}, i*30000+120000)
	}
	for _, e := range s.Events {
		if e.Alert.Kind == "cpu" && e.Transition == "recovered" {
			t.Fatal("false recovery")
		}
	}
	if len(s.View(true).Active) != 2 {
		t.Fatal(s)
	}
}
func TestIncidentDeletedAndRecreated(t *testing.T) {
	s := state(t)
	for i := int64(1); i <= 3; i++ {
		now := i * 30000
		advance(t, &s, []NodeSample{resource(now, 90)}, now)
	}
	n := resource(120000, 10)
	n.CreatedAt = 99
	advance(t, &s, []NodeSample{n}, 120000)
	if len(s.Events) != 2 || s.Events[1].Transition != "retired" || s.Events[1].Delivery != "disabled" || len(s.View(true).Active) != 0 {
		t.Fatal(s)
	}
}
func TestIncidentOfflineConfirmation(t *testing.T) {
	s := state(t)
	n := resource(0, 0)
	n.Status = 0
	for i := int64(1); i <= 3; i++ {
		advance(t, &s, []NodeSample{n}, i*30000)
	}
	if len(s.Events) != 1 || s.Events[0].Alert.Kind != "offline" {
		t.Fatal(s)
	}
	for i := int64(4); i <= 6; i++ {
		advance(t, &s, []NodeSample{resource(i*30000, 0)}, i*30000)
	}
	if len(s.Events) != 2 || s.Events[1].Transition != "recovered" {
		t.Fatal(s)
	}
}
func TestIncidentHistoryBoundedAndBatch(t *testing.T) {
	s := state(t)
	for i := 0; i < MaxEvents+50; i++ {
		s.add(int64(i), Alert{}, "opened", true)
	}
	if len(s.Events) != MaxEvents || s.Events[0].ID != 51 {
		t.Fatal(s.Events[0])
	}
	b := s.Claim(1000)
	if len(b) != 10 {
		t.Fatal(len(b))
	}
	s.Finish(b, false, 1000)
	s.DisablePending()
	// A single failure is rescheduled, not terminal; DisablePending turns the
	// retry off together with the remaining pending events.
	if len(s.Claim(1000)) != 0 || s.Events[0].Delivery != "disabled" || s.Events[0].Attempts != 1 {
		t.Fatal(s.Events[0])
	}
	raw, _ := json.Marshal(s)
	p, e := ParseIncidents(string(raw))
	if e != nil || p.Sequence != s.Sequence || len(p.Events) != MaxEvents {
		t.Fatal(e)
	}
}

type fileStore struct {
	path string
	fail bool
}

func (f *fileStore) Read() (string, error) {
	b, e := os.ReadFile(f.path)
	if os.IsNotExist(e) {
		return "", nil
	}
	return string(b), e
}
func (f *fileStore) Write(v string, _ int64) error {
	if f.fail {
		return errors.New("disk failure")
	}
	return os.WriteFile(f.path, []byte(v), 0600)
}

type senderFunc func(context.Context, []IncidentEvent) error

func (f senderFunc) Send(c context.Context, e []IncidentEvent) error { return f(c, e) }
func TestIncidentDurableClaimAndFailure(t *testing.T) {
	f := &fileStore{path: filepath.Join(t.TempDir(), "state.json")}
	calls := 0
	sender := senderFunc(func(_ context.Context, e []IncidentEvent) error {
		calls++
		p, err := ReadIncidents(f)
		if err != nil || p.Events[0].Delivery != "attempted" || len(e) != 1 {
			t.Fatal("claim not durable", p, err)
		}
		return errors.New("network failure")
	})
	for i := int64(1); i <= 2; i++ {
		now := i * 30000
		if e := PollIncidents(context.Background(), f, []NodeSample{resource(now, 90)}, now, sender); e != nil {
			t.Fatal(e)
		}
	}
	f.fail = true
	if e := PollIncidents(context.Background(), f, []NodeSample{resource(90000, 90)}, 90000, sender); e == nil || calls != 0 {
		t.Fatal(e, calls)
	}
	f.fail = false
	if e := PollIncidents(context.Background(), f, []NodeSample{resource(90000, 90)}, 90000, sender); e == nil || calls != 1 {
		t.Fatal(e, calls)
	}
	f2 := &fileStore{path: f.path}
	if e := PollIncidents(context.Background(), f2, []NodeSample{resource(120000, 90)}, 120000, sender); e != nil || calls != 1 {
		t.Fatal(e, calls)
	}
	s, e := ReadIncidents(f2)
	if e != nil || s.Events[0].Delivery != "retry" || s.Events[0].Attempts != 1 || s.Events[0].RetryAt != 90000+retryBackoffMs[0] {
		t.Fatal(s, e)
	}
}

func TestIncidentRetryBackoffAndTerminalFailure(t *testing.T) {
	f := &fileStore{path: filepath.Join(t.TempDir(), "state.json")}
	calls := 0
	sender := senderFunc(func(_ context.Context, e []IncidentEvent) error {
		calls++
		return errors.New("network failure")
	})
	// Open the incident: three confirmations, the third poll claims and fails.
	now := int64(0)
	for i := int64(1); i <= 3; i++ {
		now = i * 30000
		if e := PollIncidents(context.Background(), f, []NodeSample{resource(now, 90)}, now, sender); i < 3 && e != nil {
			t.Fatal(e)
		}
	}
	if calls != 1 {
		t.Fatal("expected first delivery attempt", calls)
	}
	s, _ := ReadIncidents(f)
	if s.Events[0].Delivery != "retry" || s.Events[0].RetryAt != now+retryBackoffMs[0] {
		t.Fatal(s.Events[0])
	}
	// Before the backoff elapses nothing is resent.
	now += 30000
	if e := PollIncidents(context.Background(), f, []NodeSample{resource(now, 90)}, now, sender); e != nil || calls != 1 {
		t.Fatal(e, calls)
	}
	// Retries 2, 3 and 4 follow the backoff; after the fourth failure the event is terminal.
	expectedAttempts := 1
	for _, backoff := range []int64{retryBackoffMs[0], retryBackoffMs[1], retryBackoffMs[2]} {
		s, _ = ReadIncidents(f)
		now = s.Events[0].RetryAt
		if s.Events[0].RetryAt-s.Events[0].ClaimedAt != backoff {
			t.Fatal("unexpected backoff", s.Events[0], backoff)
		}
		_ = PollIncidents(context.Background(), f, []NodeSample{resource(now, 90)}, now, sender)
		expectedAttempts++
		if calls != expectedAttempts {
			t.Fatal("expected retry", calls, expectedAttempts)
		}
	}
	s, _ = ReadIncidents(f)
	if s.Events[0].Delivery != "failed" || s.Events[0].Attempts != MaxDeliveryAttempts {
		t.Fatal(s.Events[0])
	}
	now += 24 * 60 * 60 * 1000
	if e := PollIncidents(context.Background(), f, []NodeSample{resource(now, 90)}, now, sender); e != nil || calls != MaxDeliveryAttempts {
		t.Fatal("terminal failure must not be retried", e, calls)
	}
}

func TestIncidentStaleAttemptIsReaped(t *testing.T) {
	f := &fileStore{path: filepath.Join(t.TempDir(), "state.json")}
	// Simulate a crash between Claim() and Finish(): the claim is persisted but
	// the outcome never is.
	crashing := senderFunc(func(_ context.Context, e []IncidentEvent) error {
		return nil
	})
	now := int64(0)
	for i := int64(1); i <= 2; i++ {
		now = i * 30000
		if e := PollIncidents(context.Background(), f, []NodeSample{resource(now, 90)}, now, crashing); e != nil {
			t.Fatal(e)
		}
	}
	now = 90000
	s, _ := ReadIncidents(f)
	if e := s.AdvanceWithNodeThresholds([]NodeSample{resource(now, 90)}, now, true, DefaultThresholds(), nil); e != nil {
		t.Fatal(e)
	}
	claimed := s.Claim(now)
	if len(claimed) != 1 {
		t.Fatal(claimed)
	}
	if e := writeIncidents(f, s, now); e != nil {
		t.Fatal(e)
	}
	// Still within AttemptTimeout: left alone.
	calls := 0
	sender := senderFunc(func(_ context.Context, e []IncidentEvent) error { calls++; return nil })
	now += 60000
	if e := PollIncidents(context.Background(), f, []NodeSample{resource(now, 90)}, now, sender); e != nil || calls != 0 {
		t.Fatal(e, calls)
	}
	s, _ = ReadIncidents(f)
	if s.Events[0].Delivery != "attempted" {
		t.Fatal(s.Events[0])
	}
	// Past AttemptTimeout: reaped into retry, and because the backoff is shorter
	// than the time already elapsed it is re-sent on the following poll.
	now += AttemptTimeout + 1
	if e := PollIncidents(context.Background(), f, []NodeSample{resource(now, 90)}, now, sender); e != nil || calls != 0 {
		t.Fatal(e, calls)
	}
	s, _ = ReadIncidents(f)
	if s.Events[0].Delivery != "retry" {
		t.Fatal(s.Events[0])
	}
	now = s.Events[0].RetryAt
	if e := PollIncidents(context.Background(), f, []NodeSample{resource(now, 90)}, now, sender); e != nil || calls != 1 {
		t.Fatal(e, calls)
	}
	s, _ = ReadIncidents(f)
	if s.Events[0].Delivery != "sent" || s.Events[0].Attempts != 2 {
		t.Fatal(s.Events[0])
	}
}
func TestTelegramRealLocalHTTP(t *testing.T) {
	token := "123456:abcdefghijklmnopqrstuv"
	chat := "-123456"
	got := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got++
		if r.Method != "POST" || r.URL.Path != "/bot"+token+"/sendMessage" {
			t.Error("bad request")
		}
		var b map[string]string
		if json.NewDecoder(r.Body).Decode(&b) != nil || b["chat_id"] != chat || !strings.Contains(b["text"], "节点告警") || strings.Contains(b["text"], token) {
			t.Error("bad payload", b)
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	bot, e := NewTelegram(token, chat)
	if e != nil {
		t.Fatal(e)
	}
	bot.origin = server.URL
	if e = bot.Send(context.Background(), []IncidentEvent{{ID: 1, Alert: Alert{Name: "local", Kind: "offline"}, Transition: "opened"}}); e != nil || got != 1 {
		t.Fatal(e, got)
	}
	if b, e := NewTelegram("bad", chat); e == nil || b != nil {
		t.Fatal("accepted bad token")
	}
}
func TestTelegramRefusesRedirectAndBadResponse(t *testing.T) {
	token := "123456:abcdefghijklmnopqrstuv"
	called := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called++ }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer server.Close()
	bot, _ := NewTelegram(token, "-1")
	bot.origin = server.URL
	events := []IncidentEvent{{ID: 1}}
	if e := bot.Send(context.Background(), events); e == nil || called != 0 || strings.Contains(e.Error(), token) {
		t.Fatal(e, called)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"ok":false}`)) }))
	defer bad.Close()
	bot.origin = bad.URL
	if e := bot.Send(context.Background(), events); e == nil {
		t.Fatal("false ack accepted")
	}
}
