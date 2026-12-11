package handler

import (
	"go-backend/internal/plus/natendpoint"
	"io"
	"net"
	"testing"
	"time"
)

func natFixture() tunnelRuntimeNode {
	return tunnelRuntimeNode{NodeID: 2, ChainType: 3, Protocol: "tls", Strategy: "w:5", Port: 30000, NAT: natendpoint.Config{DialIP: "192.0.2.10", DialPort: 31000, ListenIP: "10.20.150.37"}}
}
func TestNATGeneratedConfigs(t *testing.T) {
	n := natFixture()
	nodes := map[int64]*nodeRecord{1: {ID: 1, ServerIP: "10.0.0.1"}, 2: {ID: 2, ServerIP: "10.20.150.37", TCPListenAddr: "0.0.0.0"}, 3: {ID: 3, ServerIP: "10.0.0.3"}}
	c, e := buildTunnelChainConfig(42, 1, []tunnelRuntimeNode{n, {NodeID: 3, Port: 30001, Strategy: "w:2"}}, nodes, "")
	if e != nil {
		t.Fatal(e)
	}
	entries := c["hops"].([]map[string]interface{})[0]["nodes"].([]map[string]interface{})
	if entries[0]["addr"] != "192.0.2.10:31000" || entries[1]["addr"] != "10.0.0.3:30001" {
		t.Fatal(entries)
	}
	if got := buildTunnelChainServiceConfig(42, n, nodes[2], 1)[0]["addr"]; got != "10.20.150.37:30000" {
		t.Fatal(got)
	}
	n.NAT = natendpoint.Config{}
	n.ConnectIP = "10.0.0.9"
	if got := buildTunnelChainServiceConfig(42, n, nodes[2], 1)[0]["addr"]; got != "10.0.0.9:30000" {
		t.Fatal(got)
	}
}
func TestNATRuntimeGuards(t *testing.T) {
	n := natFixture()
	n.Strategy = "round"
	s := &tunnelCreateState{Type: 2, OutNodes: []tunnelRuntimeNode{n}, Nodes: map[int64]*nodeRecord{1: {ID: 1}, 2: {ID: 2, PortRange: "30000-30010"}}}
	if e := validateNATRuntime(s); e != nil {
		t.Fatal(e)
	}
	s.Nodes[1].IsRemote = 1
	if validateNATRuntime(s) == nil {
		t.Fatal("remote accepted")
	}
	s.Nodes[1].IsRemote = 0
	s.Nodes[1].ForwardMode = "nftables"
	if validateNATRuntime(s) == nil {
		t.Fatal("nft accepted")
	}
	s.Nodes[1].ForwardMode = "agent"
	s.OutNodes[0].Port = 40000
	if validateNATRuntime(s) == nil {
		t.Fatal("out of range accepted")
	}
}
func TestNATRequestAndUpdate(t *testing.T) {
	item := map[string]interface{}{"nodeId": float64(2), "dialIp": "192.0.2.10", "dialPort": float64(31000), "listenIp": "10.20.150.37", "port": float64(30000)}
	req := map[string]interface{}{"type": float64(2), "outNodeId": []interface{}{item}}
	if err := validateNATRequest(req); err != nil {
		t.Fatal(err)
	}
	old := []chainNodeRecord{{NodeID: 2, NAT: natFixture().NAT}}
	if err := protectNATUpdate(req, old); err != nil {
		t.Fatal(err)
	}
	delete(item, "listenIp")
	if validateNATRequest(req) == nil || protectNATUpdate(req, old) == nil {
		t.Fatal("partial mapping accepted")
	}
	item["listenIp"] = ""
	item["dialIp"] = ""
	item["dialPort"] = float64(0)
	item["port"] = float64(0)
	if validateNATRequest(req) != nil || protectNATUpdate(req, old) != nil {
		t.Fatal("explicit clear refused")
	}
}

// Local socket harness uses exact generated addresses, not a compiled GOST Agent.
func TestNATLocalSocketMapping(t *testing.T) {
	interfaces, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	host := ""
	for _, a := range interfaces {
		ip, _, _ := net.ParseCIDR(a.String())
		if ip != nil && ip.To4() != nil && ip.IsGlobalUnicast() {
			host = ip.String()
			break
		}
	}
	if host == "" {
		t.Skip("no non-loopback IPv4 interface")
	}
	local, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	external, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	defer external.Close()
	n := natFixture()
	n.Port = local.Addr().(*net.TCPAddr).Port
	n.NAT = natendpoint.Config{DialIP: host, DialPort: external.Addr().(*net.TCPAddr).Port, ListenIP: host}
	n.Strategy = "round"
	if err := n.NAT.Validate("", n.Port); err != nil {
		t.Fatal(err)
	}
	nodes := map[int64]*nodeRecord{1: {ID: 1, ServerIP: host}, 2: {ID: 2, ServerIP: host}}
	cfg, err := buildTunnelChainConfig(5, 1, []tunnelRuntimeNode{n}, nodes, "")
	if err != nil {
		t.Fatal(err)
	}
	dial := cfg["hops"].([]map[string]interface{})[0]["nodes"].([]map[string]interface{})[0]["addr"].(string)
	listen := buildTunnelChainServiceConfig(5, n, nodes[2], 1)[0]["addr"].(string)
	if dial == listen || dial != external.Addr().String() || listen != local.Addr().String() {
		t.Fatalf("dial %s listen %s", dial, listen)
	}
	done := make(chan error, 2)
	go func() {
		c, e := local.Accept()
		if e != nil {
			done <- e
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		b := make([]byte, 4)
		_, e = io.ReadFull(c, b)
		if e == nil {
			_, e = c.Write(b)
		}
		done <- e
	}()
	go func() {
		c, e := external.Accept()
		if e != nil {
			done <- e
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		d, e := net.DialTimeout("tcp", listen, time.Second)
		if e != nil {
			done <- e
			return
		}
		defer d.Close()
		d.SetDeadline(time.Now().Add(3 * time.Second))
		b := make([]byte, 4)
		_, e = io.ReadFull(c, b)
		if e == nil {
			_, e = d.Write(b)
		}
		if e == nil {
			_, e = io.ReadFull(d, b)
		}
		if e == nil {
			_, e = c.Write(b)
		}
		done <- e
	}()
	c, err := net.DialTimeout("tcp", dial, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err = c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 4)
	if _, err = io.ReadFull(c, b); err != nil || string(b) != "ping" {
		t.Fatalf("echo %q %v", b, err)
	}
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("real TCP echo through two distinct ports: %s -> %s", dial, listen)
}
