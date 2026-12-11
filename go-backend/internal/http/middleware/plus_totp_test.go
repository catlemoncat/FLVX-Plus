package middleware

import (
	"encoding/json"
	"go-backend/internal/auth"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTOTPProtectedEndpoints(t *testing.T) {
	secret := "test-only-secret"
	now := time.Now()
	normal, _ := auth.GenerateLoginTokenAt(1, "user", 1, secret, now, false)
	restricted, _ := auth.GenerateLoginTokenAt(1, "user", 1, secret, now, true)
	handler := JWT(AuthOptions{JWTSecret: secret, GetUserAuthState: func(id int64) (*auth.UserAuthState, error) {
		return &auth.UserAuthState{ID: id, RoleID: 1, Status: 1}, nil
	}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"code":0}`)) }))
	for _, path := range []string{"status", "begin", "enable", "disable", "rotate"} {
		for _, c := range []struct {
			token string
			code  int
		}{{"", 401}, {restricted, 403}, {normal, 0}} {
			r := httptest.NewRequest("POST", "/api/v1/user/totp/"+path, nil)
			r.Header.Set("Authorization", c.token)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			var data struct{ Code int }
			if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || data.Code != c.code {
				t.Fatalf("%s want %d got %s", path, c.code, w.Body.String())
			}
		}
	}
}

func TestAlertThresholdsAdminOnly(t *testing.T) {
	secret := "test-only-secret"
	now := time.Now()
	for _, c := range []struct {
		role       int
		restricted bool
		code       int
	}{{1, false, 403}, {0, true, 403}, {0, false, 0}} {
		token, _ := auth.GenerateLoginTokenAt(1, "user", c.role, secret, now, c.restricted)
		handler := JWT(AuthOptions{JWTSecret: secret, GetUserAuthState: func(id int64) (*auth.UserAuthState, error) {
			return &auth.UserAuthState{ID: id, RoleID: c.role, Status: 1}, nil
		}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"code":0}`)) }))
		for _, method := range []string{"GET", "POST"} {
			r := httptest.NewRequest(method, "/api/v1/monitor/alerts/thresholds", nil)
			r.Header.Set("Authorization", token)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			var out struct{ Code int }
			if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil || out.Code != c.code {
				t.Fatal(w.Body.String())
			}
		}
	}
}
