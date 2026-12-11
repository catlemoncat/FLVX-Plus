package opscenter

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fileHistoryStore struct{ path string }

func (s fileHistoryStore) Read() (string, error) {
	b, e := os.ReadFile(s.path)
	if os.IsNotExist(e) {
		return "", nil
	}
	return string(b), e
}
func (s fileHistoryStore) Write(v string, _ int64) error {
	return os.WriteFile(s.path, []byte(v), 0600)
}
func TestDurableHistoryRestartAndIsolation(t *testing.T) {
	s := fileHistoryStore{filepath.Join(t.TempDir(), "history.json")}
	now := time.Now()
	a := Identity{1, 10}
	b := Identity{1, 11}
	c := Identity{2, 10}
	var h DurableHistory
	for _, id := range []Identity{a, b, c} {
		if e := h.Record(s, id, "password", now); e != nil {
			t.Fatal(e)
		}
	}
	var restarted DurableHistory
	if e := restarted.Record(s, a, "passkey", now.Add(time.Second)); e != nil {
		t.Fatal(e)
	}
	for _, id := range []Identity{a, b, c} {
		v, e := restarted.List(s, id, now.Add(time.Second))
		expected := 1
		if id == a {
			expected = 2
		}
		if e != nil || len(v) != expected {
			t.Fatal(v, e)
		}
	}
	v, e := restarted.List(s, a, now.Add(HistoryRetention+2*time.Second))
	if e != nil || len(v) != 0 {
		t.Fatal(v, e)
	}
}
func TestDurableHistoryConcurrentAndBounded(t *testing.T) {
	s := fileHistoryStore{filepath.Join(t.TempDir(), "history.json")}
	var h DurableHistory
	now := time.Now()
	id := Identity{1, 10}
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := h.Record(s, id, "password", now); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	state, e := loadHistory(s, now)
	if e != nil || len(state.Events) != 40 {
		t.Fatal(len(state.Events), e)
	}
	v, e := h.List(s, id, now)
	if e != nil || len(v) != UserHistoryLimit {
		t.Fatal(len(v), e)
	}
}
func TestDurableHistoryCorruptionNotOverwritten(t *testing.T) {
	s := fileHistoryStore{filepath.Join(t.TempDir(), "history.json")}
	bad := `{"version":99,"events":[]}`
	if e := s.Write(bad, 0); e != nil {
		t.Fatal(e)
	}
	var h DurableHistory
	if e := h.Record(s, Identity{1, 1}, "password", time.Now()); e == nil {
		t.Fatal("accepted invalid version")
	}
	v, _ := s.Read()
	if v != bad {
		t.Fatal("corrupt state overwritten")
	}
	if _, e := h.List(s, Identity{1, 1}, time.Now()); e == nil {
		t.Fatal("invalid list")
	}
}

type failedHistoryStore struct{}

func (failedHistoryStore) Read() (string, error)     { return "", nil }
func (failedHistoryStore) Write(string, int64) error { return errors.New("write failed") }
func TestDurableHistoryWriteFailure(t *testing.T) {
	var h DurableHistory
	if e := h.Record(failedHistoryStore{}, Identity{1, 1}, "password", time.Now()); e == nil {
		t.Fatal("write error hidden")
	}
}

func TestDurableHistoryOutOfOrderTimestamps(t *testing.T) {
	s := fileHistoryStore{filepath.Join(t.TempDir(), "history.json")}
	var h DurableHistory
	now := time.Now()
	id := Identity{1, 10}
	if err := h.Record(s, id, "passkey", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := h.Record(s, id, "password", now); err != nil {
		t.Fatal(err)
	}
	earlier, e := h.List(s, id, now)
	if e != nil || len(earlier) != 1 || earlier[0].Method != "password" {
		t.Fatal(earlier, e)
	}
	later, e := h.List(s, id, now.Add(time.Second))
	if e != nil || len(later) != 2 || later[0].Method != "passkey" {
		t.Fatal(later, e)
	}
}

func TestRecoverySecurityEvents(t *testing.T) {
	s := fileHistoryStore{filepath.Join(t.TempDir(), "history.json")}
	var h DurableHistory
	now := time.Now()
	id := Identity{1, 1}
	methods := []string{"password-recovery", "passkey-recovery", "recovery-reset", "recovery-rotate", "totp-enable", "totp-disable"}
	for i, m := range methods {
		if e := h.Record(s, id, m, now.Add(time.Duration(i)*time.Second)); e != nil {
			t.Fatal(e)
		}
	}
	if e := h.Record(s, id, "raw-recovery-secret", now); e == nil {
		t.Fatal("unsupported event accepted")
	}
	events, e := h.List(s, id, now.Add(time.Minute))
	if e != nil || len(events) != len(methods) {
		t.Fatal(events, e)
	}
	if events[0].Method != "totp-disable" || events[len(events)-1].Method != "password-recovery" {
		t.Fatal(events)
	}
	other, e := h.List(s, Identity{2, 1}, now.Add(time.Minute))
	if e != nil || len(other) != 0 {
		t.Fatal(other, e)
	}
}
