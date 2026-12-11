package middleware

import (
	"encoding/json"
	"go-backend/internal/auth"
	"go-backend/internal/http/response"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestPlusSessionRevocationCutoffHTTP(t *testing.T) {
	now := time.Now().Add(-time.Second)
	secret := "test-secret"
	var cutoff atomic.Int64
	cutoff.Store(now.UnixMilli() - 1)
	handler := JWT(AuthOptions{JWTSecret: secret, GetUserAuthState: func(id int64) (*auth.UserAuthState, error) {
		return &auth.UserAuthState{ID: id, Status: 1, RoleID: 1, PasswordChangedAt: cutoff.Load()}, nil
	}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { response.WriteJSON(w, response.OKEmpty()) }))
	srv := httptest.NewServer(handler)
	defer srv.Close()
	token, _ := auth.GenerateTokenAt(1, "test", 1, secret, now)
	restricted, _ := auth.GenerateLoginTokenAt(1, "test", 1, secret, now, true)
	check := func(token string, expected int) {
		t.Helper()
		r, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/user/sessions/revoke-all", nil)
		r.Header.Set("Authorization", token)
		res, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var payload response.R
		if err = json.NewDecoder(res.Body).Decode(&payload); err != nil || payload.Code != expected {
			t.Fatalf("code=%d want=%d err=%v", payload.Code, expected, err)
		}
	}
	check("", 401)
	check(restricted, 403)
	check(token, 0)
	cutoff.Store(now.UnixMilli())
	check(token, 401)
	newer, _ := auth.GenerateTokenAt(1, "test", 1, secret, now.Add(time.Millisecond))
	check(newer, 0)
}
