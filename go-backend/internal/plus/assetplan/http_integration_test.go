package assetplan

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/http/middleware"
)

func TestAssetPlanRealHTTPWithJWT(t *testing.T) {
	st := &diskStore{t.TempDir(), Identity(1, 1, "dummy")}
	service := Service{st}
	admin := func(r *http.Request) bool {
		c, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
		return ok && c.RoleID == 0
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/node/asset-plan/get", service.HTTP(false, admin))
	mux.HandleFunc("/api/v1/node/asset-plan/save", service.HTTP(true, admin))
	secret := "isolated-secret-not-for-production"
	now := time.Now()
	token, _ := auth.GenerateTokenAt(1, "admin", 0, secret, now)
	normal, _ := auth.GenerateTokenAt(2, "user", 1, secret, now)
	restricted, _ := auth.GenerateLoginTokenAt(1, "admin", 0, secret, now, true)
	server := httptest.NewServer(middleware.JWT(middleware.AuthOptions{JWTSecret: secret, GetUserAuthState: func(id int64) (*auth.UserAuthState, error) {
		role := 0
		if id == 2 {
			role = 1
		}
		return &auth.UserAuthState{ID: id, RoleID: role, Status: 1}, nil
	}})(mux))
	defer server.Close()
	call := func(path, token, body string, code int) envelope {
		t.Helper()
		r, e := http.NewRequest("POST", server.URL+"/api/v1/node/asset-plan/"+path, bytes.NewBufferString(body))
		if e != nil {
			t.Fatal(e)
		}
		r.Header.Set("Authorization", token)
		res, e := server.Client().Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		var v envelope
		if e = json.NewDecoder(res.Body).Decode(&v); e != nil || v.Code != code {
			t.Fatalf("%s: %v %#v want %d", path, e, v, code)
		}
		return v
	}
	get := `{"nodeId":1}`
	save := `{"nodeId":1,"plan":{"monthly":"321.30","cycleDays":30,"quotaGB":"6000","usedGB":"4000","daysLeft":"15"}}`
	call("get", "", get, 401)
	call("get", normal, get, 403)
	call("save", restricted, save, 403)
	call("save", normal, save, 403)
	if r := call("get", token, get, 0); r.Data.SavedAt != 0 {
		t.Fatal(r)
	}
	call("get", token, `{"nodeId":999}`, -1)
	call("get", token, get+`{}`, -1)
	call("get", token, get+strings.Repeat(" ", 17000), -1)
	call("save", token, `{"nodeId":1,"plan":{"cycleDays":0}}`, -1)
	saved := call("save", token, save, 0)
	got := call("get", token, get, 0)
	if *saved.Data != *got.Data || got.Data.Plan.Monthly != "321.30" {
		t.Fatal(got)
	}
	// Invalid update must not overwrite the successful saved value.
	call("save", token, `{"nodeId":1,"plan":{"cycleDays":30,"monthly":"-99"}}`, -1)
	if again := call("get", token, get, 0); *again.Data != *got.Data {
		t.Fatal(again)
	}
	t.Log("13 real loopback HTTP requests through production JWT middleware and asset handler; disk-backed test store, not GORM")
}
