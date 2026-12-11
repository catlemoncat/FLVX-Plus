// Package loginshield provides a bounded, in-memory request budget for authentication.
// It is deliberately independent of account existence, storage and token validation.
package loginshield

import (
	"crypto/sha256"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

const Window = time.Minute
const PeerBudget = 120
const AccountBudget = 10
const maxEntries = 16384

type counter struct {
	count int
	until time.Time
}
type Guard struct {
	mu        sync.Mutex
	entries   map[string]counter
	nextSweep time.Time
}

// Peer uses the actual transport peer, not caller-controlled forwarding headers.
// Deployments behind a shared reverse proxy therefore share a peer budget.
func Peer(remote string) string {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return "unknown"
	}
	return ip.String()
}

func (g *Guard) AllowPeer(remote string, now time.Time) (bool, time.Duration) {
	return g.allow("p:"+Peer(remote), PeerBudget, now)
}
func (g *Guard) AllowAccount(remote, username string, now time.Time) (bool, time.Duration) {
	digest := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(username))))
	return g.allow(fmt.Sprintf("a:%s:%x", Peer(remote), digest), AccountBudget, now)
}

// Factor attempts are limited per account across transport peers after primary authentication.
func (g *Guard) AllowFactor(userID int64, now time.Time) (bool, time.Duration) {
	return g.allow(fmt.Sprintf("factor:%d", userID), AccountBudget, now)
}
func (g *Guard) allow(key string, limit int, now time.Time) (bool, time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.entries == nil {
		g.entries = make(map[string]counter)
	}
	if !now.Before(g.nextSweep) {
		for k, c := range g.entries {
			if !now.Before(c.until) {
				delete(g.entries, k)
			}
		}
		g.nextSweep = now.Add(Window)
	}
	c, exists := g.entries[key]
	if !exists {
		if len(g.entries) >= maxEntries {
			// Full: sweep expired entries now rather than waiting for the next
			// window; if still full, evict one arbitrary entry. Refusing every new
			// key instead would let a flood of distinct peers lock everyone out.
			for k, old := range g.entries {
				if !now.Before(old.until) {
					delete(g.entries, k)
				}
			}
			if len(g.entries) >= maxEntries {
				for k := range g.entries {
					delete(g.entries, k)
					break
				}
			}
		}
		c = counter{until: now.Add(Window)}
	} else if !now.Before(c.until) {
		c = counter{until: now.Add(Window)}
	}
	if c.count >= limit {
		return false, c.until.Sub(now)
	}
	c.count++
	g.entries[key] = c
	return true, 0
}
