// Package scheduler selects a healthy destination for a NEW connection.
// It never migrates established connections or performs network I/O.
package scheduler

import (
	"errors"
	"math"
	"sync"
	"time"
)

type Policy string

const (
	Fixed            Policy = "fixed"
	Round            Policy = "round"
	Weighted         Policy = "weighted"
	LeastConnections Policy = "least_connections"
	RemainingQuota   Policy = "remaining_quota"
	ResetPriority    Policy = "reset_priority"
	LowestLatency    Policy = "lowest_latency"
	Failover         Policy = "failover"
)

var ErrNoDestination = errors.New("no eligible destination")
var ErrPolicy = errors.New("unknown policy")

type Node struct {
	ID               string
	Enabled, Healthy bool
	Weight           int // 1..1000; zero means default 1
	Connections      uint64
	QuotaKnown       bool
	RemainingBytes   uint64
	ResetAt          time.Time
	Latency          time.Duration
	LatencyKnown     bool
}

type Scheduler struct {
	mu        sync.Mutex
	cursor    uint64
	current   map[string]float64
	signature string
}

// One Scheduler per group and policy. The input is a consistent snapshot in
// configured priority order; health and connection counts come from the caller.
func (s *Scheduler) Choose(policy Policy, nodes []Node, now time.Time) (Node, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if policy != Fixed && policy != Round && policy != Weighted && policy != LeastConnections && policy != RemainingQuota && policy != ResetPriority && policy != LowestLatency && policy != Failover {
		return Node{}, ErrPolicy
	}
	seen := map[string]bool{}
	eligible := make([]Node, 0, len(nodes))
	for i, n := range nodes {
		if n.ID == "" || seen[n.ID] {
			return Node{}, errors.New("empty or duplicate node ID")
		}
		seen[n.ID] = true
		if n.Weight < 0 || n.Weight > 1000 {
			return Node{}, errors.New("invalid weight")
		}
		if n.LatencyKnown && n.Latency < 0 {
			return Node{}, errors.New("invalid latency")
		}
		if policy == Fixed && i > 0 {
			continue
		}
		if !n.Enabled || !n.Healthy || (n.QuotaKnown && n.RemainingBytes == 0) {
			continue
		}
		if (policy == RemainingQuota || policy == ResetPriority) && !n.QuotaKnown {
			continue
		}
		if policy == ResetPriority && !n.ResetAt.After(now) {
			continue
		}
		if policy == LowestLatency && !n.LatencyKnown {
			continue
		}
		eligible = append(eligible, n)
	}
	if len(eligible) == 0 {
		return Node{}, ErrNoDestination
	}
	if policy == Fixed || policy == Failover {
		return eligible[0], nil
	}
	if policy == Round {
		i := s.cursor % uint64(len(eligible))
		s.cursor++
		return eligible[i], nil
	}
	if policy == LeastConnections || policy == LowestLatency {
		best := eligible[0]
		for _, n := range eligible[1:] {
			if (policy == LeastConnections && n.Connections < best.Connections) || (policy == LowestLatency && n.Latency < best.Latency) {
				best = n
			}
		}
		return best, nil
	}
	// Smooth weighted round robin; quota weights are normalized so no large integer multiplication.
	weights := make([]float64, len(eligible))
	max := float64(0)
	sig := string(policy)
	for i, n := range eligible {
		w := float64(n.Weight)
		if w == 0 {
			w = 1
		}
		switch policy {
		case RemainingQuota:
			w = float64(n.RemainingBytes)
		case ResetPriority:
			w = float64(n.RemainingBytes) / math.Max(1, n.ResetAt.Sub(now).Hours())
		}
		weights[i] = w
		if w > max {
			max = w
		}
		sig += "\x00" + n.ID
	}
	if s.current == nil || s.signature != sig {
		s.current = map[string]float64{}
		s.signature = sig
	}
	total := 0.0
	best := 0
	for i, n := range eligible {
		w := weights[i] / max
		total += w
		s.current[n.ID] += w
		if s.current[n.ID] > s.current[eligible[best].ID] {
			best = i
		}
	}
	s.current[eligible[best].ID] -= total
	return eligible[best], nil
}
