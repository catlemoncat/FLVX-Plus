package contract_test

import (
	"fmt"
	"testing"
)

// Full router + real repository test. Run with the upstream toolchain.
func TestPlusAssetPlanContract(t *testing.T) {
	router, _ := setupContractRouter(t, "plus-assets-contract-secret")
	post := func(path, token string, body interface{}) map[string]interface{} {
		t.Helper()
		return passkeyData(t, passkeyPost(t, router, path, token, body))
	}
	login := post("/api/v1/user/login", "", map[string]string{"username": "admin_user", "password": "admin_user"})
	restricted := login["token"].(string)
	if out := passkeyPost(t, router, "/api/v1/node/asset-plan/get", restricted, map[string]int{"nodeId": 1}); out.Code != 403 {
		t.Fatalf("restricted: %+v", out)
	}
	if out := passkeyPost(t, router, "/api/v1/user/updatePassword", restricted, map[string]string{"newUsername": "asset-admin", "currentPassword": "admin_user", "newPassword": "asset-contract-password", "confirmPassword": "asset-contract-password"}); out.Code != 0 {
		t.Fatalf("change password: %+v", out)
	}
	admin := post("/api/v1/user/login", "", map[string]string{"username": "asset-admin", "password": "asset-contract-password"})["token"].(string)
	if out := passkeyPost(t, router, "/api/v1/node/create", admin, map[string]interface{}{"name": "asset-test-node", "serverIp": "192.0.2.10", "port": "30000-30100"}); out.Code != 0 {
		t.Fatalf("create node: %+v", out)
	}
	nodes := passkeyPost(t, router, "/api/v1/node/list", admin, map[string]string{})
	if nodes.Code != 0 {
		t.Fatal(nodes)
	}
	var id int64
	for _, raw := range nodes.Data.([]interface{}) {
		n := raw.(map[string]interface{})
		if n["name"] == "asset-test-node" {
			id = int64(n["id"].(float64))
		}
	}
	if id <= 0 {
		t.Fatal("missing node")
	}
	saved := post("/api/v1/node/asset-plan/save", admin, map[string]interface{}{"nodeId": id, "plan": map[string]interface{}{"cycleDays": 30, "monthly": "321.30", "quotaGB": "6000", "usedGB": "4000", "daysLeft": "15"}})
	got := post("/api/v1/node/asset-plan/get", admin, map[string]int64{"nodeId": id})
	if saved["savedAt"] != got["savedAt"] || got["plan"].(map[string]interface{})["monthly"] != "321.30" {
		t.Fatal(got)
	}
	if out := passkeyPost(t, router, "/api/v1/config/update-single", admin, map[string]string{"name": "plus_asset_node_1", "value": "invalid"}); out.Code == 0 {
		t.Fatal("generic write accepted")
	}
	// Exercise the real node-bound line inventory with the same fresh SQLite repository.
	getLine := "/api/v1/node/line-pool/get"
	saveLine := "/api/v1/node/line-pool/save"
	if out := passkeyPost(t, router, getLine, "", map[string]int64{"nodeId": id}); out.Code != 401 {
		t.Fatal(out)
	}
	pool := post(getLine, admin, map[string]int64{"nodeId": id})
	if pool["revision"] != float64(0) {
		t.Fatal(pool)
	}
	lineRequest := map[string]interface{}{"nodeId": id, "revision": 0, "entries": []map[string]interface{}{{"label": "IX", "kind": "ix", "mode": "direct", "ip": "192.0.2.10"}}}
	savedLine := post(saveLine, admin, lineRequest)
	if savedLine["revision"] != float64(1) {
		t.Fatal(savedLine)
	}
	if out := passkeyPost(t, router, saveLine, admin, lineRequest); out.Code != 409 {
		t.Fatal(out)
	}
	if out := post(getLine, admin, map[string]int64{"nodeId": id}); out["revision"] != float64(1) {
		t.Fatal(out)
	}
	if out := passkeyPost(t, router, "/api/v1/config/get", admin, map[string]string{"name": fmt.Sprintf("plus_line_node_%d", id)}); out.Code != 403 {
		t.Fatal(out)
	}
	if out := passkeyPost(t, router, "/api/v1/config/update-single", admin, map[string]string{"name": fmt.Sprintf("plus_line_node_%d", id), "value": "bad"}); out.Code == 0 {
		t.Fatal("generic write accepted")
	}

}
