package handler

import "testing"

func TestPlusWeightedForwardServiceConfigs(t *testing.T) {
	f := &forwardRecord{RemoteAddr: "192.0.2.1:443,192.0.2.2:443", Strategy: "weighted:5,2"}
	n := &nodeRecord{TCPListenAddr: "0.0.0.0", UDPListenAddr: "0.0.0.0"}
	services := mustBuildForwardServiceConfigs(t, "weighted_test", f, nil, n, 30000, "", forwardRuntimeLimiters{})
	if len(services) != 2 {
		t.Fatalf("services: %v", services)
	}
	for _, service := range services {
		fw := service["forwarder"].(map[string]interface{})
		if fw["selector"].(map[string]interface{})["strategy"] != "rand" {
			t.Fatal(fw)
		}
		nodes := fw["nodes"].([]map[string]interface{})
		if len(nodes) != 2 || nodes[0]["metadata"].(map[string]interface{})["weight"] != 5 || nodes[1]["metadata"].(map[string]interface{})["weight"] != 2 {
			t.Fatal(nodes)
		}
	}
}

func TestPlusWeightedTunnelChain(t *testing.T) {
	nodes := map[int64]*nodeRecord{1: {ID: 1, ServerIP: "10.0.0.1"}, 2: {ID: 2, ServerIP: "10.0.0.2"}, 3: {ID: 3, ServerIP: "10.0.0.3"}}
	targets := []tunnelRuntimeNode{{NodeID: 2, Port: 30001, Strategy: "w:5", ConnectIP: "10.1.0.2"}, {NodeID: 3, Port: 30002, Strategy: "w:2", ConnectIP: "10.1.0.3"}}
	chain, err := buildTunnelChainConfig(1, 1, targets, nodes, "")
	if err != nil {
		t.Fatal(err)
	}
	hop := chain["hops"].([]map[string]interface{})[0]
	if hop["selector"].(map[string]interface{})["strategy"] != "rand" {
		t.Fatal(hop)
	}
	entries := hop["nodes"].([]map[string]interface{})
	if entries[0]["addr"] != "10.1.0.2:30001" || entries[0]["metadata"].(map[string]interface{})["weight"] != 5 || entries[1]["metadata"].(map[string]interface{})["weight"] != 2 {
		t.Fatal(entries)
	}
	targets[1].Strategy = "round"
	if _, err := buildTunnelChainConfig(1, 1, targets, nodes, ""); err == nil {
		t.Fatal("mixed strategy accepted")
	}
	targets[1].Strategy = "w:2"
	nodes[3].IsRemote = 1
	if _, err := buildTunnelChainConfig(1, 1, targets, nodes, ""); err == nil {
		t.Fatal("remote weighted node accepted")
	}
}
