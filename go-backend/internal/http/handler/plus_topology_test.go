package handler

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestTopologyLayoutKeyByRole(t *testing.T) {
	if got := topologyLayoutKey(1, 0); got != topologyLayoutAdminKey {
		t.Fatalf("admin key = %q", got)
	}
	if got := topologyLayoutKey(42, 1); got != "plus_topology_layout:user:42" {
		t.Fatalf("user key = %q", got)
	}
}

func TestValidateTopologyLayout(t *testing.T) {
	out, msg := validateTopologyLayout(map[string]topologyPoint{"n:1": {X: 10.04, Y: -3.26}})
	if msg != "" || out["n:1"].X != 10 || out["n:1"].Y != -3.3 {
		t.Fatalf("unexpected result %v %q", out, msg)
	}
	if _, msg := validateTopologyLayout(map[string]topologyPoint{"n:1": {X: math.NaN()}}); msg == "" {
		t.Fatal("NaN must be rejected")
	}
	if _, msg := validateTopologyLayout(map[string]topologyPoint{"n:1": {X: 2e6}}); msg == "" {
		t.Fatal("huge coordinate must be rejected")
	}
	if _, msg := validateTopologyLayout(map[string]topologyPoint{" ": {}}); msg == "" {
		t.Fatal("blank key must be rejected")
	}
	big := map[string]topologyPoint{}
	for i := 0; i <= topologyLayoutMaxEntries; i++ {
		big[strings.Repeat("k", 1)+string(rune('a'+i%26))+jsonInt(i)] = topologyPoint{}
	}
	if _, msg := validateTopologyLayout(big); msg == "" {
		t.Fatal("too many entries must be rejected")
	}
}

func jsonInt(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

func TestFilterTopologyForUserHidesOthers(t *testing.T) {
	forwards := []map[string]interface{}{
		{"id": int64(1), "userId": int64(7), "tunnelId": int64(10), "name": "mine"},
		{"id": int64(2), "userId": int64(8), "tunnelId": int64(11), "name": "theirs"},
	}
	tunnels := []map[string]interface{}{
		{
			"id": int64(10), "name": "t-mine", "type": 2, "status": 1, "inIp": "1.2.3.4",
			"inNodeId":   []map[string]interface{}{{"nodeId": int64(100), "chainType": 1, "inx": int64(0), "connectIp": "9.9.9.9"}},
			"outNodeId":  []map[string]interface{}{{"nodeId": int64(102), "chainType": 3, "inx": int64(0)}},
			"chainNodes": [][]map[string]interface{}{{{"nodeId": int64(101), "chainType": 2, "inx": int64(1)}}},
		},
		{
			"id": int64(11), "name": "t-theirs", "type": 1, "status": 1,
			"inNodeId":   []map[string]interface{}{{"nodeId": int64(200)}},
			"outNodeId":  []map[string]interface{}{},
			"chainNodes": [][]map[string]interface{}{},
		},
	}
	nodes := []map[string]interface{}{
		{"id": int64(100), "name": "entry", "status": 1, "serverIp": "1.2.3.4", "version": "x"},
		{"id": int64(101), "name": "relay", "status": 1, "serverIp": "5.6.7.8"},
		{"id": int64(102), "name": "exit", "status": 0, "serverIp": "8.8.8.8"},
		{"id": int64(200), "name": "other", "status": 1, "serverIp": "4.4.4.4"},
	}
	details, _ := json.Marshal(tunnelQualityChainDetails{
		CandidateHops: []TunnelQualityCandidateHop{{
			TunnelQualityHop: TunnelQualityHop{FromNodeID: 100, FromNodeName: "entry", ToNodeID: 101, Latency: 12, TargetIP: "5.6.7.8"},
			ToRole:           "relay",
			ErrorMessage:     "dial 5.6.7.8 failed",
		}},
	})
	quality := []tunnelQualitySnapshot{
		{TunnelID: 10, Success: true, EntryToExitLatency: 20, ChainDetails: string(details), ProbeTargetHost: "secret.example"},
		{TunnelID: 11, Success: true},
	}

	got := filterTopologyForUser(7, forwards, tunnels, nodes, quality)
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, leak := range []string{"theirs", "other", "1.2.3.4", "5.6.7.8", "9.9.9.9", "8.8.8.8", "secret.example", "\"version\""} {
		if strings.Contains(text, leak) {
			t.Fatalf("response leaks %q: %s", leak, text)
		}
	}
	if len(got["forwards"].([]map[string]interface{})) != 1 {
		t.Fatalf("expected 1 forward: %s", text)
	}
	if len(got["nodes"].([]map[string]interface{})) != 3 {
		t.Fatalf("expected 3 nodes on the path: %s", text)
	}
	q := got["quality"].([]tunnelQualitySnapshot)
	if len(q) != 1 || !strings.Contains(q[0].ChainDetails, "\"latency\":12") {
		t.Fatalf("quality should keep latency: %+v", q)
	}
}
