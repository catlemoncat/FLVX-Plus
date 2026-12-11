package opscenter

import (
	"sync"
	"time"
)

const HistoryCapacity = 2048
const HistoryRetention = 7 * 24 * time.Hour
const UserHistoryLimit = 30

type Identity struct{ ID, CreatedAt int64 }
type LoginEvent struct {
	At     int64  `json:"at"`
	Method string `json:"method"`
}
type entry struct {
	identity Identity
	event    LoginEvent
}

// History is process-local and bounded. Never stores credentials, IPs or token material.
type History struct {
	mu          sync.Mutex
	ring        [HistoryCapacity]entry
	next, count int
}

func validSecurityMethod(method string) bool {
	switch method {
	case "password", "passkey", "password-recovery", "passkey-recovery", "recovery-reset", "recovery-rotate", "totp-enable", "totp-disable":
		return true
	}
	return false
}
func (h *History) Record(id Identity, method string, now time.Time) {
	if id.ID <= 0 || !validSecurityMethod(method) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ring[h.next] = entry{id, LoginEvent{now.UnixMilli(), method}}
	h.next = (h.next + 1) % HistoryCapacity
	if h.count < HistoryCapacity {
		h.count++
	}
}
func (h *History) List(id Identity, now time.Time) []LoginEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	result := make([]LoginEvent, 0)
	cutoff := now.Add(-HistoryRetention).UnixMilli()
	for i := 0; i < h.count && len(result) < UserHistoryLimit; i++ {
		e := h.ring[(h.next-1-i+HistoryCapacity)%HistoryCapacity]
		if e.identity == id && e.event.At >= cutoff && e.event.At <= now.UnixMilli() {
			result = append(result, e.event)
		}
	}
	return result
}
