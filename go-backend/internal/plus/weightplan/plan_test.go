package weightplan

import (
	"math"
	"testing"
	"time"
)

var now = time.Unix(1800000000, 0)

func fixture() (Request, map[int64]Sample) {
	r := Request{Quota, []Member{{1, 500}, {2, 200}}}
	s := Sample{Available: true, QuotaAt: now.UnixMilli(), MetricAt: now.UnixMilli(), QuotaGB: 6000, UsedGB: 1000, DaysLeft: 10, CPU: 10, Memory: 20, ExtraGB: 1000, ExtraCost: 100, CostKnown: true}
	return r, map[int64]Sample{1: s, 2: s}
}
func TestBandwidthAndShares(t *testing.T) {
	r, s := fixture()
	v, e := Recommend(r, s, now)
	if e != nil || !v.Ready || v.Rows[0].Weight != 1000 || v.Rows[1].Weight != 400 || math.Abs(v.Rows[0].Share-5.0/7) > 1e-9 {
		t.Fatal(v, e)
	}
}
func TestQuotaInfluence(t *testing.T) {
	r, s := fixture()
	x := s[1]
	x.UsedGB = 5500
	s[1] = x
	v, e := Recommend(r, s, now)
	if e != nil || !v.Ready || v.Rows[0].Weight >= v.Rows[1].Weight {
		t.Fatal(v, e)
	}
}
func TestResetPriority(t *testing.T) {
	r, s := fixture()
	r.Policy = Reset
	x := s[2]
	x.DaysLeft = 1
	s[2] = x
	v, e := Recommend(r, s, now)
	if e != nil || !v.Ready || v.Rows[1].Weight != 1000 || v.Rows[0].Weight != 250 {
		t.Fatal(v, e)
	}
}
func TestBalancedCost(t *testing.T) {
	r, s := fixture()
	r.Policy = Balanced
	r.Members[0].CapacityMbps = 200
	x := s[1]
	x.ExtraCost = 0
	s[1] = x
	v, e := Recommend(r, s, now)
	if e != nil || !v.Ready || v.Rows[0].Weight != 1000 || v.Rows[1].Weight != 500 {
		t.Fatal(v, e)
	}
	x.CostKnown = false
	s[1] = x
	v, _ = Recommend(r, s, now)
	if v.Ready || v.Rows[0].Weight != 0 {
		t.Fatal(v)
	}
}
func TestTelemetryHeadroom(t *testing.T) {
	r, s := fixture()
	x := s[1]
	x.NetOut = 50_000_000
	s[1] = x
	v, e := Recommend(r, s, now)
	if e != nil || !v.Ready || v.Rows[0].HeadroomMbps != 100 || v.Rows[0].Weight != 500 || v.Rows[1].Weight != 1000 {
		t.Fatal(v, e)
	}
}
func TestUnsafeBlocksWholeGroup(t *testing.T) {
	for name, mut := range map[string]func(*Sample){"offline": func(s *Sample) { s.Available = false }, "stale quota": func(s *Sample) { s.QuotaAt = now.Add(-25 * time.Hour).UnixMilli() }, "stale monitor": func(s *Sample) { s.MetricAt = now.Add(-121 * time.Second).UnixMilli() }, "exhausted": func(s *Sample) { s.UsedGB = s.QuotaGB }, "reset": func(s *Sample) { s.QuotaAt = now.Add(-12 * time.Hour).UnixMilli(); s.DaysLeft = .25 }, "overloaded": func(s *Sample) { s.CPU = 95 }, "saturated": func(s *Sample) { s.NetIn = 25_000_000 }, "nan": func(s *Sample) { s.Memory = math.NaN() }, "future": func(s *Sample) { s.MetricAt = now.Add(time.Second).UnixMilli() }, "missing": func(s *Sample) { s.QuotaGB = 0 }} {
		t.Run(name, func(t *testing.T) {
			r, s := fixture()
			x := s[2]
			mut(&x)
			s[2] = x
			v, e := Recommend(r, s, now)
			if e != nil || v.Ready || v.Rows[1].Problem == "" || v.Rows[0].Weight != 0 || v.Rows[1].Weight != 0 {
				t.Fatal(v, e)
			}
		})
	}
}
func TestInvalidRequest(t *testing.T) {
	for _, r := range []Request{{Quota, []Member{{1, 5}, {1, 2}}}, {Quota, []Member{{1, 0}, {2, 10}}}, {"bad", []Member{{1, 5}, {2, 10}}}, {Quota, []Member{{1, 5}}}, {Quota, []Member{{1, math.Inf(1)}, {2, 10}}}} {
		if r.Validate() == nil {
			t.Fatal(r)
		}
	}
}
func TestAgeAndWeightBoundaries(t *testing.T) {
	r, s := fixture()
	x := s[2]
	x.UsedGB = x.QuotaGB - 0.001
	x.QuotaAt = now.Add(-time.Hour).UnixMilli()
	s[2] = x
	v, e := Recommend(r, s, now)
	if e != nil || !v.Ready || v.Rows[1].Weight != 1 || v.Rows[1].DaysLeft >= 10 || v.ExpiresAt-v.At != 60000 {
		t.Fatal(v, e)
	}
}
