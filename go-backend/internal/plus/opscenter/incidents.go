package opscenter

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
)

const IncidentKey = "plus_ops_incidents_v1"
const MaxEvents = 300
const MaxTracked = 4096
const confirmation = 3
const maxPollGap int64 = 90000

// Delivery lifecycle: pending -> attempted -> sent | retry -> attempted ... -> failed.
//
//   - "attempted" is persisted before the network call. If the process dies
//     between the send and the second write, the next poll that runs more than
//     AttemptTimeout after the claim marks the event "retry" (or "failed" once
//     MaxDeliveryAttempts is reached) instead of leaving it stuck forever.
//   - "retry" events are re-claimed once now >= RetryAt, with exponential
//     backoff (1, 4, 16 minutes).
//   - "failed" is terminal after MaxDeliveryAttempts.
const MaxDeliveryAttempts = 4
const AttemptTimeout int64 = 5 * 60 * 1000

var retryBackoffMs = [...]int64{60 * 1000, 4 * 60 * 1000, 16 * 60 * 1000}

type IncidentEvent struct {
	ID         uint64 `json:"id"`
	At         int64  `json:"at"`
	Alert      Alert  `json:"alert"`
	Transition string `json:"transition"`
	Delivery   string `json:"delivery"`
	// Attempts counts claims so far; ClaimedAt is the time of the last claim.
	// RetryAt is the earliest time a "retry" event may be claimed again.
	Attempts  int   `json:"attempts,omitempty"`
	ClaimedAt int64 `json:"claimedAt,omitempty"`
	RetryAt   int64 `json:"retryAt,omitempty"`
}
type Track struct {
	Alert      Alert `json:"alert"`
	Active     bool  `json:"active"`
	Bad, Good  int
	LastMetric int64
}
type IncidentState struct {
	Version    int              `json:"version"`
	LastPoll   int64            `json:"lastPoll"`
	Sequence   uint64           `json:"sequence"`
	Tracked    map[string]Track `json:"tracked"`
	Events     []IncidentEvent  `json:"events"`
	Thresholds *AlertThresholds `json:"thresholds,omitempty"`
	Overrides  NodeThresholds   `json:"overrides,omitempty"`
}

func ParseIncidents(raw string) (IncidentState, error) {
	s := IncidentState{Version: 1, Tracked: map[string]Track{}, Events: []IncidentEvent{}}
	if raw == "" {
		return s, nil
	}
	if len(raw) > 8*1024*1024 {
		return s, errors.New("incident state too large")
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return s, err
	}
	if s.Version != 1 || s.Tracked == nil || len(s.Tracked) > MaxTracked || len(s.Events) > MaxEvents {
		return s, errors.New("invalid incident state")
	}
	if !s.Overrides.Valid() || (s.Thresholds != nil && !s.Thresholds.Valid()) {
		return s, errors.New("invalid persisted alert thresholds")
	}
	if s.Events == nil {
		s.Events = []IncidentEvent{}
	}
	return s, nil
}
func trackKey(n NodeSample, kind string) string {
	return fmt.Sprintf("%d:%d:%s", n.NodeID, n.CreatedAt, kind)
}
func isResource(kind string) bool { return kind == "cpu" || kind == "memory" || kind == "disk" }

// Advance consumes successful complete snapshots only. Missing telemetry is unknown,
// not resource recovery. Resource confirmations require different metric timestamps.
// A deleted/recreated node is retired without reporting a false recovery.
func (s *IncidentState) Advance(samples []NodeSample, now int64, notify bool) error {
	return s.AdvanceWithThresholds(samples, now, notify, DefaultThresholds())
}

func (s *IncidentState) AdvanceWithThresholds(samples []NodeSample, now int64, notify bool, rules AlertThresholds) error {
	return s.AdvanceWithNodeThresholds(samples, now, notify, rules, nil)
}
func (s *IncidentState) AdvanceWithNodeThresholds(samples []NodeSample, now int64, notify bool, rules AlertThresholds, overrides NodeThresholds) error {
	if !rules.Valid() || !overrides.Valid() {
		return errors.New("invalid alert thresholds")
	}
	if now <= s.LastPoll {
		return errors.New("non-increasing poll time")
	}
	if len(samples) > MaxTracked/6 {
		return errors.New("too many monitored nodes")
	}
	if s.Tracked == nil {
		s.Tracked = map[string]Track{}
	}
	gap := s.LastPoll == 0 || now-s.LastPoll > maxPollGap
	seen := map[string]bool{}
	prior := DefaultThresholds()
	if s.Thresholds != nil {
		prior = *s.Thresholds
	}
	if prior != rules || !maps.Equal(s.Overrides, overrides) {
		// Do not reuse confirmations made under the previous thresholds.
		// Keep active incidents and the last metric timestamp; recovery still
		// requires distinct fresh samples under the new policy.
		for key, t := range s.Tracked {
			if isResource(t.Alert.Kind) {
				t.Bad = 0
				t.Good = 0
				s.Tracked[key] = t
			}
		}
	}
	s.Thresholds = &rules
	s.Overrides = maps.Clone(overrides)
	fresh := EvaluateWithNodeThresholds(samples, now, rules, overrides)
	byNode := map[int64]map[string]Alert{}
	for _, a := range fresh.Alerts {
		if byNode[a.NodeID] == nil {
			byNode[a.NodeID] = map[string]Alert{}
		}
		byNode[a.NodeID][a.Kind] = a
	}
	kinds := []string{"offline", "stale", "invalid", "cpu", "memory", "disk"}
	for _, n := range samples {
		if n.NodeID <= 0 {
			continue
		}
		alerts := byNode[n.NodeID]
		_, stale := alerts["stale"]
		_, invalid := alerts["invalid"]
		for _, kind := range kinds {
			key := trackKey(n, kind)
			seen[key] = true
			t, exists := s.Tracked[key]
			a, bad := alerts[kind]
			if !exists && !bad {
				continue
			}
			if gap {
				t.Bad = 0
				t.Good = 0
			}
			unknown := (kind != "offline" && n.Status != 1) || (isResource(kind) && (stale || invalid)) || (kind == "invalid" && stale)
			if unknown {
				t.Bad = 0
				t.Good = 0
				if t.Active {
					s.Tracked[key] = t
				} else {
					delete(s.Tracked, key)
				}
				continue
			}
			if isResource(kind) && n.Timestamp <= t.LastMetric {
				s.Tracked[key] = t
				continue
			}
			t.LastMetric = n.Timestamp
			if bad {
				t.Good = 0
				t.Bad++
				t.Alert = a
				if t.Bad >= confirmation && !t.Active {
					t.Active = true
					s.add(now, a, "opened", notify)
				}
				if t.Bad > confirmation {
					t.Bad = confirmation
				}
			}
			if !bad {
				t.Bad = 0
				t.Good++
				if !t.Active {
					delete(s.Tracked, key)
					continue
				}
				if t.Good >= confirmation {
					t.Alert.Name = n.Name
					s.add(now, t.Alert, "recovered", notify)
					delete(s.Tracked, key)
					continue
				}
			}
			s.Tracked[key] = t
		}
	}
	for key, t := range s.Tracked {
		if !seen[key] {
			if t.Active {
				s.add(now, t.Alert, "retired", false)
			}
			delete(s.Tracked, key)
		}
	}
	s.LastPoll = now
	return nil
}
func (s *IncidentState) add(now int64, a Alert, transition string, notify bool) {
	s.Sequence++
	delivery := "disabled"
	if notify {
		delivery = "pending"
	}
	s.Events = append(s.Events, IncidentEvent{ID: s.Sequence, At: now, Alert: a, Transition: transition, Delivery: delivery})
	if len(s.Events) > MaxEvents {
		s.Events = append([]IncidentEvent(nil), s.Events[len(s.Events)-MaxEvents:]...)
	}
}

// Claim marks at most ten events before attempting delivery. Persist the claim
// before sending: a restart never blindly resends an ambiguous request.
//
// It also reaps claims that never finished (process crashed between the send
// and the second persist) and re-claims "retry" events whose backoff elapsed.
func (s *IncidentState) Claim(now int64) []IncidentEvent {
	s.reapStaleAttempts(now)
	out := []IncidentEvent{}
	for i := range s.Events {
		e := &s.Events[i]
		if len(out) >= 10 {
			break
		}
		claimable := e.Delivery == "pending" || (e.Delivery == "retry" && now >= e.RetryAt)
		if !claimable {
			continue
		}
		e.Delivery = "attempted"
		e.Attempts++
		e.ClaimedAt = now
		e.RetryAt = 0
		out = append(out, *e)
	}
	return out
}

// reapStaleAttempts resolves "attempted" claims older than AttemptTimeout: the
// outcome of that send is unknown, so it is treated like a failure and goes
// back into the retry schedule (or becomes terminal).
func (s *IncidentState) reapStaleAttempts(now int64) {
	for i := range s.Events {
		e := &s.Events[i]
		if e.Delivery != "attempted" {
			continue
		}
		if e.ClaimedAt == 0 {
			// Claimed by a release that did not record ClaimedAt; stamp it now
			// so it times out on a later poll instead of immediately.
			e.ClaimedAt = now
			continue
		}
		if now-e.ClaimedAt > AttemptTimeout {
			e.scheduleRetry(now)
		}
	}
}

func (e *IncidentEvent) scheduleRetry(now int64) {
	if e.Attempts >= MaxDeliveryAttempts {
		e.Delivery = "failed"
		e.RetryAt = 0
		return
	}
	idx := e.Attempts - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(retryBackoffMs) {
		idx = len(retryBackoffMs) - 1
	}
	e.Delivery = "retry"
	e.RetryAt = now + retryBackoffMs[idx]
}

// Finish records the outcome of a delivery attempt. A failed attempt is
// rescheduled with backoff until MaxDeliveryAttempts, then marked "failed".
func (s *IncidentState) Finish(events []IncidentEvent, ok bool, now int64) {
	ids := map[uint64]bool{}
	for _, e := range events {
		ids[e.ID] = true
	}
	for i := range s.Events {
		e := &s.Events[i]
		if !ids[e.ID] || e.Delivery != "attempted" {
			continue
		}
		if ok {
			e.Delivery = "sent"
			e.RetryAt = 0
			continue
		}
		e.scheduleRetry(now)
	}
}
func (s *IncidentState) DisablePending() {
	for i := range s.Events {
		if s.Events[i].Delivery == "pending" || s.Events[i].Delivery == "retry" {
			s.Events[i].Delivery = "disabled"
			s.Events[i].RetryAt = 0
		}
	}
}

type IncidentView struct {
	LastPoll int64           `json:"lastPoll"`
	Active   []Alert         `json:"active"`
	Events   []IncidentEvent `json:"events"`
	Telegram bool            `json:"telegram"`
}

func (s IncidentState) View(telegram bool) IncidentView {
	v := IncidentView{s.LastPoll, []Alert{}, []IncidentEvent{}, telegram}
	for _, t := range s.Tracked {
		if t.Active {
			v.Active = append(v.Active, t.Alert)
		}
	}
	sort.Slice(v.Active, func(i, j int) bool {
		a, b := v.Active[i], v.Active[j]
		if a.NodeID != b.NodeID {
			return a.NodeID < b.NodeID
		}
		return a.Kind < b.Kind
	})
	for i := len(s.Events) - 1; i >= 0; i-- {
		v.Events = append(v.Events, s.Events[i])
	}
	return v
}
