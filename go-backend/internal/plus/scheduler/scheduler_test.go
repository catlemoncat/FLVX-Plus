package scheduler

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func nodes() []Node {
	return []Node{{ID: "IX", Enabled: true, Healthy: true, Weight: 5, QuotaKnown: true, RemainingBytes: 500, Connections: 9, LatencyKnown: true, Latency: 5 * time.Millisecond}, {ID: "IEPL", Enabled: true, Healthy: true, Weight: 2, QuotaKnown: true, RemainingBytes: 200, Connections: 2, LatencyKnown: true, Latency: 3 * time.Millisecond}}
}
func TestWeighted(t *testing.T) {
	s := Scheduler{}
	c := map[string]int{}
	for i := 0; i < 700; i++ {
		n, e := s.Choose(Weighted, nodes(), time.Now())
		if e != nil {
			t.Fatal(e)
		}
		c[n.ID]++
	}
	if c["IX"] != 500 || c["IEPL"] != 200 {
		t.Fatal(c)
	}
}
func TestStrategies(t *testing.T) {
	n := nodes()
	now := time.Now()
	n[0].ResetAt = now.Add(10 * time.Hour)
	n[1].ResetAt = now.Add(time.Hour)
	for _, p := range []struct {
		p    Policy
		want string
	}{{Fixed, "IX"}, {Failover, "IX"}, {LeastConnections, "IEPL"}, {LowestLatency, "IEPL"}, {RemainingQuota, "IX"}, {ResetPriority, "IEPL"}} {
		s := Scheduler{}
		got, e := s.Choose(p.p, n, now)
		if e != nil || got.ID != p.want {
			t.Fatalf("%s: %v %v", p.p, got, e)
		}
	}
}
func TestRound(t *testing.T) {
	s := Scheduler{}
	for i, w := range []string{"IX", "IEPL", "IX", "IEPL"} {
		n, e := s.Choose(Round, nodes(), time.Now())
		if e != nil || n.ID != w {
			t.Fatal(i, n, e)
		}
	}
}
func TestFailureAndQuota(t *testing.T) {
	s := Scheduler{}
	n := nodes()
	n[0].Healthy = false
	got, e := s.Choose(Failover, n, time.Now())
	if e != nil || got.ID != "IEPL" {
		t.Fatal(got, e)
	}
	if _, e = s.Choose(Fixed, n, time.Now()); !errors.Is(e, ErrNoDestination) {
		t.Fatal(e)
	}
	n[1].RemainingBytes = 0
	if _, e = s.Choose(Weighted, n, time.Now()); !errors.Is(e, ErrNoDestination) {
		t.Fatal(e)
	}
}
func TestUnknownMetrics(t *testing.T) {
	s := Scheduler{}
	n := nodes()
	n[0].QuotaKnown = false
	n[1].QuotaKnown = false
	if _, e := s.Choose(RemainingQuota, n, time.Now()); !errors.Is(e, ErrNoDestination) {
		t.Fatal(e)
	}
	if _, e := s.Choose(Policy("bad"), n, time.Now()); !errors.Is(e, ErrPolicy) {
		t.Fatal(e)
	}
}
func TestBadInput(t *testing.T) {
	s := Scheduler{}
	n := nodes()
	n[1].ID = n[0].ID
	if _, e := s.Choose(Round, n, time.Now()); e == nil {
		t.Fatal("duplicate accepted")
	}
}
func TestConcurrent(t *testing.T) {
	s := Scheduler{}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := s.Choose(Weighted, nodes(), time.Now()); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
}
