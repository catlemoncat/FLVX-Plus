package scheduler

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// Real loopback endpoints; no production network or external services.
func echoTCP(t *testing.T, label string) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(5 * time.Second))
				s := bufio.NewScanner(c)
				for s.Scan() {
					if _, e := fmt.Fprintf(c, "%s:%s\n", label, s.Text()); e != nil {
						return
					}
				}
			}()
		}
	}()
	return l
}
func roundTripTCP(t *testing.T, addr string, payload string) string {
	t.Helper()
	c, e := net.DialTimeout("tcp4", addr, time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	if _, e = fmt.Fprintln(c, payload); e != nil {
		t.Fatal(e)
	}
	line, e := bufio.NewReader(c).ReadString('\n')
	if e != nil {
		t.Fatal(e)
	}
	return strings.TrimSpace(line)
}
func TestTCPRealLoopbackWeightedAndFailover(t *testing.T) {
	a, b := echoTCP(t, "IX"), echoTCP(t, "IEPL")
	targets := map[string]string{"IX": a.Addr().String(), "IEPL": b.Addr().String()}
	ns := nodes()
	s := Scheduler{}
	counts := map[string]int{}
	for i := 0; i < 70; i++ {
		n, e := s.Choose(Weighted, ns, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		got := roundTripTCP(t, targets[n.ID], "hello")
		if got != n.ID+":hello" {
			t.Fatal(got)
		}
		counts[n.ID]++
	}
	if counts["IX"] != 50 || counts["IEPL"] != 20 {
		t.Fatal(counts)
	}
	t.Logf("70 real TCP connections: %v", counts)
	// A pre-existing connection remains on A when the scheduling snapshot changes.
	old, e := net.DialTimeout("tcp4", targets["IX"], time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer old.Close()
	old.SetDeadline(time.Now().Add(3 * time.Second))
	ns[0].Healthy = false
	for i := 0; i < 10; i++ {
		n, e := s.Choose(Failover, ns, time.Now())
		if e != nil || n.ID != "IEPL" {
			t.Fatal(n, e)
		}
		if got := roundTripTCP(t, targets[n.ID], "new"); got != "IEPL:new" {
			t.Fatal(got)
		}
	}
	fmt.Fprintln(old, "existing")
	line, e := bufio.NewReader(old).ReadString('\n')
	if e != nil || strings.TrimSpace(line) != "IX:existing" {
		t.Fatal(line, e)
	}
	// Listener closed to exercise a real connection failure, then external health snapshot updated.
	a.Close()
	if c, e := net.DialTimeout("tcp4", targets["IX"], time.Second); e == nil {
		c.Close()
		t.Fatal("closed listener unexpectedly reachable")
	}
	ns[0].Healthy = false
	n, e := s.Choose(Weighted, ns, time.Now())
	if e != nil || n.ID != "IEPL" {
		t.Fatal(n, e)
	}
	t.Log("10 new connections rerouted; existing TCP session stayed on its original target; closed endpoint detected by dial")
}
func echoUDP(t *testing.T, label string) *net.UDPConn {
	t.Helper()
	c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 1024)
		for {
			n, addr, e := c.ReadFromUDP(buf)
			if e != nil {
				return
			}
			c.WriteToUDP(append([]byte(label+":"), buf[:n]...), addr)
		}
	}()
	return c
}
func TestUDPRealLoopbackRound(t *testing.T) {
	a, b := echoUDP(t, "IX"), echoUDP(t, "IEPL")
	targets := map[string]*net.UDPAddr{"IX": a.LocalAddr().(*net.UDPAddr), "IEPL": b.LocalAddr().(*net.UDPAddr)}
	s := Scheduler{}
	ns := nodes()
	counts := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, e := s.Choose(Round, ns, time.Now())
			if e != nil {
				t.Error(e)
				return
			}
			c, e := net.DialUDP("udp4", nil, targets[n.ID])
			if e != nil {
				t.Error(e)
				return
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(2 * time.Second))
			if _, e = c.Write([]byte("hello")); e != nil {
				t.Error(e)
				return
			}
			buf := make([]byte, 128)
			m, e := c.Read(buf)
			if e != nil || string(buf[:m]) != n.ID+":hello" {
				t.Error(string(buf[:m]), e)
				return
			}
			mu.Lock()
			counts[n.ID]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if counts["IX"] != 10 || counts["IEPL"] != 10 {
		t.Fatal(counts)
	}
	t.Logf("20 concurrent UDP socket exchanges: %v", counts)
}
