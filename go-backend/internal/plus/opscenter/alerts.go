package opscenter

import (
	"math"
	"sort"
)

const MaxMetricAgeMs int64 = 120000

type NodeSample struct {
	NodeID, CreatedAt int64
	Name              string
	Status            int
	Timestamp         int64
	CPU, Memory, Disk float64
	TCP, UDP          int64
}

type Alert struct {
	NodeID    int64    `json:"nodeId"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Severity  string   `json:"severity"`
	Value     *float64 `json:"value,omitempty"`
	Threshold *float64 `json:"threshold,omitempty"`
	MetricAt  int64    `json:"metricAt"`
}

type Snapshot struct {
	At         int64           `json:"at"`
	Total      int             `json:"total"`
	Offline    int             `json:"offline"`
	Fresh      int             `json:"fresh"`
	Missing    int             `json:"missing"`
	Alerts     []Alert         `json:"alerts"`
	Thresholds AlertThresholds `json:"thresholds"`
}

// Evaluate is a read-only instantaneous snapshot, not a sustained alarm or a notification.
// Stale/missing telemetry must never be interpreted as zero utilization or recovery.
func Evaluate(samples []NodeSample, now int64) Snapshot {
	return EvaluateWithThresholds(samples, now, DefaultThresholds())
}

func EvaluateWithThresholds(samples []NodeSample, now int64, rules AlertThresholds) Snapshot {
	return EvaluateWithNodeThresholds(samples, now, rules, nil)
}
func EvaluateWithNodeThresholds(samples []NodeSample, now int64, defaults AlertThresholds, overrides NodeThresholds) Snapshot {
	s := Snapshot{At: now, Total: len(samples), Alerts: make([]Alert, 0), Thresholds: defaults}
	for _, n := range samples {
		rules := overrides.For(n, defaults)
		add := func(kind, level string, value, threshold *float64) {
			s.Alerts = append(s.Alerts, Alert{n.NodeID, n.Name, kind, level, value, threshold, n.Timestamp})
		}
		if n.Status != 1 {
			s.Offline++
			add("offline", "critical", nil, nil)
			continue
		}
		if n.Timestamp <= 0 || n.Timestamp > now || now-n.Timestamp > MaxMetricAgeMs {
			s.Missing++
			add("stale", "warning", nil, nil)
			continue
		}
		valid := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 100 }
		if !valid(n.CPU) || !valid(n.Memory) || !valid(n.Disk) || n.TCP < 0 || n.UDP < 0 {
			s.Missing++
			add("invalid", "warning", nil, nil)
			continue
		}
		s.Fresh++
		for _, m := range []struct {
			kind         string
			value, limit float64
		}{{"cpu", n.CPU, float64(rules.CPU)}, {"memory", n.Memory, float64(rules.Memory)}, {"disk", n.Disk, float64(rules.Disk)}} {
			if m.value >= m.limit {
				v, t := m.value, m.limit
				level := "warning"
				if v >= float64(rules.Critical) {
					level = "critical"
				}
				add(m.kind, level, &v, &t)
			}
		}
	}
	sort.SliceStable(s.Alerts, func(i, j int) bool {
		a, b := s.Alerts[i], s.Alerts[j]
		if a.Severity != b.Severity {
			return a.Severity == "critical"
		}
		if a.NodeID != b.NodeID {
			return a.NodeID < b.NodeID
		}
		return a.Kind < b.Kind
	})
	return s
}
