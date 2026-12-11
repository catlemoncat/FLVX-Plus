package weightplan

import (
	"bytes"
	"encoding/json"
	"go-backend/internal/auth"
	"go-backend/internal/http/middleware"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPreviewHTTPRealJWT(t *testing.T) {
	const path = "/api/v1/tunnel/weight-plan/preview"
	var calls atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc(path, HTTP(func(m []Member) (map[int64]Sample, error) {
		calls.Add(1)
		_, s := fixture()
		for id, x := range s {
			x.QuotaAt = time.Now().UnixMilli()
			x.MetricAt = x.QuotaAt
			s[id] = x
		}
		return s, nil
	}, func(r *http.Request) bool {
		c, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
		return ok && c.RoleID == 0
	}))
	secret := "isolated-secret-not-for-production"
	at := time.Now()
	admin, _ := auth.GenerateTokenAt(1, "admin", 0, secret, at)
	user, _ := auth.GenerateTokenAt(2, "user", 1, secret, at)
	restricted, _ := auth.GenerateLoginTokenAt(1, "admin", 0, secret, at, true)
	server := httptest.NewServer(middleware.JWT(middleware.AuthOptions{JWTSecret: secret, GetUserAuthState: func(id int64) (*auth.UserAuthState, error) {
		role := 0
		if id == 2 {
			role = 1
		}
		return &auth.UserAuthState{ID: id, RoleID: role, Status: 1}, nil
	}})(mux))
	defer server.Close()
	body := `{"policy":"quota","members":[{"nodeId":1,"capacityMbps":500},{"nodeId":2,"capacityMbps":200}]}`
	call := func(token, raw string, want int) {
		t.Helper()
		r, e := http.NewRequest("POST", server.URL+path, bytes.NewBufferString(raw))
		if e != nil {
			t.Fatal(e)
		}
		r.Header.Set("Authorization", token)
		res, e := server.Client().Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		var out struct {
			Code int     `json:"code"`
			Data *Result `json:"data"`
		}
		if e = json.NewDecoder(res.Body).Decode(&out); e != nil || out.Code != want {
			t.Fatalf("%v %+v want %d", e, out, want)
		}
		if want == 0 && (out.Data == nil || !out.Data.Ready || out.Data.Rows[1].Weight != 400 || res.Header.Get("Cache-Control") != "no-store") {
			t.Fatal(out)
		}
	}
	call("", body, 401)
	call(user, body, 403)
	call(restricted, body, 403)
	call(admin, body+`{}`, -1)
	call(admin, body+strings.Repeat(" ", 17000), -1)
	call(admin, strings.Replace(body, `"nodeId":2`, `"nodeId":1`, 1), -1)
	call(admin, body, 0)
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}
