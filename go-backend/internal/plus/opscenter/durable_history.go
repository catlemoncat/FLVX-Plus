package opscenter

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

const LoginHistoryKey = "plus_login_history_v1"
const maxHistoryBytes = 512 * 1024

type HistoryStore interface {
	Read() (string, error)
	Write(value string, now int64) error
}
type storedLogin struct {
	Identity Identity   `json:"identity"`
	Event    LoginEvent `json:"event"`
}
type historyState struct {
	Version int           `json:"version"`
	Events  []storedLogin `json:"events"`
}

// DurableHistory serializes read/modify/write for a single primary panel.
// Store failures never overwrite unreadable state; callers decide whether login may proceed.
type DurableHistory struct{ mu sync.Mutex }

func loadHistory(s HistoryStore, now time.Time) (historyState, error) {
	state := historyState{Version: 1, Events: []storedLogin{}}
	raw, err := s.Read()
	if err != nil {
		return state, err
	}
	if raw == "" {
		return state, nil
	}
	if len(raw) > maxHistoryBytes {
		return state, errors.New("login history too large")
	}
	if err = json.Unmarshal([]byte(raw), &state); err != nil {
		return state, err
	}
	if state.Version != 1 || len(state.Events) > HistoryCapacity {
		return state, errors.New("invalid login history")
	}
	cutoff := now.Add(-HistoryRetention).UnixMilli()
	kept := make([]storedLogin, 0, len(state.Events))
	for _, e := range state.Events {
		if e.Identity.ID <= 0 || !validSecurityMethod(e.Event.Method) || e.Event.At <= 0 {
			return state, errors.New("invalid login event")
		}
		if e.Event.At >= cutoff {
			kept = append(kept, e)
		}
	}
	state.Events = kept
	return state, nil
}
func (h *DurableHistory) Record(s HistoryStore, id Identity, method string, now time.Time) error {
	if id.ID <= 0 || now.UnixMilli() <= 0 || !validSecurityMethod(method) {
		return errors.New("invalid login event")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := loadHistory(s, now)
	if err != nil {
		return err
	}
	state.Events = append(state.Events, storedLogin{id, LoginEvent{now.UnixMilli(), method}})
	sort.SliceStable(state.Events, func(i, j int) bool { return state.Events[i].Event.At < state.Events[j].Event.At })
	if len(state.Events) > HistoryCapacity {
		state.Events = state.Events[len(state.Events)-HistoryCapacity:]
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.Write(string(raw), now.UnixMilli())
}
func (h *DurableHistory) List(s HistoryStore, id Identity, now time.Time) ([]LoginEvent, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := loadHistory(s, now)
	if err != nil {
		return nil, err
	}
	out := make([]LoginEvent, 0)
	for i := len(state.Events) - 1; i >= 0 && len(out) < UserHistoryLimit; i-- {
		e := state.Events[i]
		if e.Identity == id && e.Event.At <= now.UnixMilli() {
			out = append(out, e.Event)
		}
	}
	return out, nil
}
