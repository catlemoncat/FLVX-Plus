package loginshield

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAccountBudget(t *testing.T) {
	var g Guard
	now := time.Now()
	for i := 0; i < AccountBudget; i++ {
		if ok, _ := g.AllowAccount("127.0.0.1:123", "Admin", now); !ok {
			t.Fatal(i)
		}
	}
	if ok, wait := g.AllowAccount("127.0.0.1:456", " admin ", now); ok || wait != Window {
		t.Fatal(ok, wait)
	}
	if ok, _ := g.AllowAccount("127.0.0.2:456", "admin", now); !ok {
		t.Fatal("different source blocked")
	}
	if ok, _ := g.AllowAccount("127.0.0.1:456", "other", now); !ok {
		t.Fatal("different account blocked")
	}
	if ok, _ := g.AllowAccount("127.0.0.1:456", "admin", now.Add(Window)); !ok {
		t.Fatal("window not reset")
	}
}
func TestPeerBudgetConcurrent(t *testing.T) {
	var g Guard
	now := time.Now()
	var count atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < PeerBudget*2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := g.AllowPeer("[::ffff:127.0.0.1]:99", now); ok {
				count.Add(1)
			}
		}()
	}
	wg.Wait()
	if count.Load() != PeerBudget {
		t.Fatal(count.Load())
	}
	if ok, _ := g.AllowPeer("127.0.0.1:12", now); ok {
		t.Fatal("mapped address bypass")
	}
}
func TestBoundedAndExpiry(t *testing.T) {
	var g Guard
	now := time.Now()
	for i := 0; i < maxEntries; i++ {
		if ok, _ := g.AllowAccount("127.0.0.1:1", fmt.Sprint(i), now); !ok {
			t.Fatal(i)
		}
	}
	// A full table evicts instead of refusing: a flood of distinct accounts must
	// not lock every real user out, and the table must still stay bounded.
	if ok, _ := g.AllowAccount("127.0.0.1:1", "overflow", now); !ok {
		t.Fatal("new key refused while table full")
	}
	g.mu.Lock()
	size := len(g.entries)
	g.mu.Unlock()
	if size > maxEntries {
		t.Fatalf("unbounded map: %d entries", size)
	}
	if ok, _ := g.AllowAccount("127.0.0.1:1", "overflow", now.Add(Window)); !ok {
		t.Fatal("expired entries not removed")
	}
}
func TestPeerNormalization(t *testing.T) {
	if Peer("[2001:db8::1]:42") != "2001:db8::1" || Peer("invalid") != "unknown" {
		t.Fatal("peer normalization")
	}
}

func TestFactorAccountBudget(t *testing.T) {
	var g Guard
	now := time.Now()
	for i := 0; i < AccountBudget; i++ {
		if ok, _ := g.AllowFactor(42, now); !ok {
			t.Fatal("early block")
		}
	}
	if ok, _ := g.AllowFactor(42, now); ok {
		t.Fatal("budget exceeded")
	}
	if ok, _ := g.AllowFactor(43, now); !ok {
		t.Fatal("account isolation")
	}
	if ok, _ := g.AllowFactor(42, now.Add(Window)); !ok {
		t.Fatal("window reset")
	}
}
