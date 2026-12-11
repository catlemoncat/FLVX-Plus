package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/http/response"
)

func TestRestrictedLoginOverHTTP(t *testing.T) {
	secret := "isolated-test-secret"
	now := time.Now()
	restricted, e := auth.GenerateLoginTokenAt(1, "admin_user", 0, secret, now, true)
	if e != nil {
		t.Fatal(e)
	}
	normal, e := auth.GenerateTokenAt(1, "admin", 0, secret, now)
	if e != nil {
		t.Fatal(e)
	}
	wrapped := JWT(AuthOptions{JWTSecret: secret, GetUserAuthState: func(id int64) (*auth.UserAuthState, error) {
		return &auth.UserAuthState{ID: id, RoleID: 0, Status: 1, PasswordChangedAt: now.UnixMilli() - 1}, nil
	}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, ok := r.Context().Value(ClaimsContextKey).(auth.Claims)
		if ok {
			response.WriteJSON(w, response.OK("authenticated"))
		} else {
			response.WriteJSON(w, response.OK("public"))
		}
	}))
	server := httptest.NewServer(wrapped)
	defer server.Close()
	for _, tc := range []struct {
		token, method, path string
		code                int
		data                string
	}{{restricted, "POST", "/api/v1/tunnel/list", 403, ""}, {restricted, "POST", "/api/v1/user/updatePassword", 0, "authenticated"}, {restricted, "GET", "/api/v1/user/updatePassword", 403, ""}, {restricted, "POST", "/api/v1/config/get", 0, "public"}, {normal, "POST", "/api/v1/tunnel/list", 0, "authenticated"}, {restricted, "GET", "/api/v1/user/login-history", 403, ""}, {restricted, "GET", "/api/v1/monitor/alerts/snapshot", 403, ""}, {"", "GET", "/api/v1/user/login-history", 401, ""}, {"", "GET", "/api/v1/monitor/alerts/snapshot", 401, ""}, {normal, "GET", "/api/v1/user/login-history", 0, "authenticated"}, {normal, "GET", "/api/v1/monitor/alerts/snapshot", 0, "authenticated"}, {restricted, "GET", "/api/v1/monitor/alerts/history", 403, ""}, {"", "GET", "/api/v1/monitor/alerts/history", 401, ""}, {normal, "GET", "/api/v1/monitor/alerts/history", 0, "authenticated"}} {
		req, e := http.NewRequest(tc.method, server.URL+tc.path, nil)
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Authorization", tc.token)
		res, e := server.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		var body response.R
		e = json.NewDecoder(res.Body).Decode(&body)
		res.Body.Close()
		if e != nil || body.Code != tc.code || (tc.data != "" && body.Data != tc.data) {
			t.Fatalf("%s %s: %#v %v", tc.method, tc.path, body, e)
		}
	}
}
