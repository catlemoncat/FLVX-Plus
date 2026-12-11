package opscenter

import (
	"encoding/json"
	"math"
	"sync"
	"testing"
	"time"
)

func TestAlertThresholds(t *testing.T) {
	s := Evaluate([]NodeSample{{NodeID: 1, Name: "healthy", Status: 1, Timestamp: 999, CPU: 84.9, Memory: 84.9, Disk: 89.9}, {NodeID: 2, Name: "loaded", Status: 1, Timestamp: 999, CPU: 85, Memory: 95, Disk: 90}}, 1000)
	if s.Fresh != 2 || len(s.Alerts) != 3 || s.Alerts[0].Kind != "memory" || s.Alerts[0].Severity != "critical" {
		t.Fatalf("%+v", s)
	}
	for _, a := range s.Alerts {
		if a.Value == nil || a.Threshold == nil || *a.Value < *a.Threshold {
			t.Fatal(a)
		}
	}
}
func TestStaleOfflineInvalid(t *testing.T) {
	now := int64(500000)
	s := Evaluate([]NodeSample{{NodeID: 1, Status: 0, Timestamp: now, CPU: 100}, {NodeID: 2, Status: 1, Timestamp: now - MaxMetricAgeMs - 1, CPU: 100}, {NodeID: 3, Status: 1, Timestamp: now + 1}, {NodeID: 4, Status: 1, Timestamp: now, CPU: math.NaN()}, {NodeID: 5, Status: 1, Timestamp: now - MaxMetricAgeMs}}, now)
	if s.Offline != 1 || s.Missing != 3 || s.Fresh != 1 || len(s.Alerts) != 4 {
		t.Fatalf("%+v", s)
	}
	if _, err := json.Marshal(s); err != nil {
		t.Fatal(err)
	}
}
func TestEmptySnapshot(t *testing.T) {
	s := Evaluate(nil, 123)
	if s.Alerts == nil || s.Total != 0 || s.At != 123 {
		t.Fatal(s)
	}
}
func TestHistoryIsolationAndExpiry(t *testing.T) {
	var h History
	now := time.Now()
	a := Identity{1, 100}
	b := Identity{1, 101}
	c := Identity{2, 100}
	h.Record(a, "password", now.Add(-HistoryRetention-time.Second))
	h.Record(a, "password", now.Add(-time.Second))
	h.Record(b, "passkey", now)
	h.Record(c, "passkey", now)
	h.Record(a, "invalid", now)
	h.Record(a, "passkey", now.Add(time.Second))
	got := h.List(a, now)
	if len(got) != 1 || got[0].Method != "password" || len(h.List(b, now)) != 1 || len(h.List(c, now)) != 1 {
		t.Fatal(got)
	}
}
func TestHistoryBoundedAndConcurrent(t *testing.T) {
	var h History
	now := time.Now()
	a := Identity{1, 100}
	h.Record(a, "password", now)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 150; j++ {
				h.Record(Identity{2, 100}, "passkey", now)
				_ = h.List(a, now)
			}
		}()
	}
	wg.Wait()
	if h.count != HistoryCapacity || len(h.List(a, now)) != 0 || len(h.List(Identity{2, 100}, now)) != UserHistoryLimit {
		t.Fatal(h.count)
	}
}
