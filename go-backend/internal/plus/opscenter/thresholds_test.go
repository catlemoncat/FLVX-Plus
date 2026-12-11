package opscenter

import "testing"

func TestThresholdValidation(t *testing.T) {
	v, e := ParseThresholds("")
	if e != nil || v != DefaultThresholds() {
		t.Fatal(v, e)
	}
	v, e = ParseThresholds(`{"cpu":70,"memory":80,"disk":90,"critical":92}`)
	if e != nil || v.CPU != 70 {
		t.Fatal(v, e)
	}
	for _, raw := range []string{`{}`, `null`, `{"cpu":0,"memory":80,"disk":90,"critical":95}`, `{"cpu":70,"memory":80,"disk":98,"critical":95}`, `{"cpu":70,"memory":80,"disk":90,"critical":101}`, `{"cpu":70.5,"memory":80,"disk":90,"critical":95}`, `{"cpu":70,"memory":80,"disk":90,"critical":95} {}`, `{"cpu":70,"memory":80,"disk":90,"critical":95,"x":1}`} {
		if _, e := ParseThresholds(raw); e == nil {
			t.Fatal("accepted invalid rules", raw)
		}
	}
}
func TestThresholdSnapshot(t *testing.T) {
	samples := []NodeSample{{NodeID: 1, Status: 1, Timestamp: 1000, CPU: 75, Memory: 92, Disk: 89}}
	s := EvaluateWithThresholds(samples, 1000, AlertThresholds{70, 80, 90, 90})
	if len(s.Alerts) != 2 || s.Alerts[0].Kind != "memory" || s.Alerts[0].Severity != "critical" || s.Alerts[1].Kind != "cpu" || *s.Alerts[1].Threshold != 70 {
		t.Fatal(s)
	}
}
func TestThresholdChangeRequiresFreshConfirmations(t *testing.T) {
	s, _ := ParseIncidents("")
	old := DefaultThresholds()
	changed := AlertThresholds{80, 85, 90, 95}
	sample := NodeSample{NodeID: 1, CreatedAt: 1, Name: "test", Status: 1, CPU: 90}
	for i := int64(1); i <= 4; i++ {
		sample.Timestamp = i * 30000
		rules := old
		if i >= 3 {
			rules = changed
		}
		if e := s.AdvanceWithThresholds([]NodeSample{sample}, sample.Timestamp, false, rules); e != nil {
			t.Fatal(e)
		}
	}
	if len(s.Events) != 0 {
		t.Fatal("old confirmations reused")
	}
	sample.Timestamp = 150000
	if e := s.AdvanceWithThresholds([]NodeSample{sample}, sample.Timestamp, false, changed); e != nil {
		t.Fatal(e)
	}
	if len(s.Events) != 1 || s.Events[0].Transition != "opened" {
		t.Fatal(s.Events)
	}
	relaxed := AlertThresholds{95, 85, 90, 95}
	// Same sample after policy change must not count as recovery.
	if e := s.AdvanceWithThresholds([]NodeSample{sample}, 180000, false, relaxed); e != nil {
		t.Fatal(e)
	}
	for i := int64(7); i <= 8; i++ {
		sample.Timestamp = i * 30000
		if e := s.AdvanceWithThresholds([]NodeSample{sample}, sample.Timestamp, false, relaxed); e != nil {
			t.Fatal(e)
		}
	}
	if len(s.Events) != 1 {
		t.Fatal("premature recovery")
	}
	sample.Timestamp = 270000
	if e := s.AdvanceWithThresholds([]NodeSample{sample}, sample.Timestamp, false, relaxed); e != nil {
		t.Fatal(e)
	}
	if len(s.Events) != 2 || s.Events[1].Transition != "recovered" {
		t.Fatal(s.Events)
	}
}
