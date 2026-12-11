package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go-backend/internal/auth"
	"go-backend/internal/http/response"
)

// adminOnlyPaths lists every route that must never be reachable with a
// non-admin token. Add a path here when registering a new admin endpoint: the
// quota-reset route was once registered without being listed in requiresAdmin,
// which let any logged-in user wipe their own usage.
var adminOnlyPaths = []string{
	"/api/v1/user/quota/reset",
	"/api/v1/user/reset",
	"/api/v1/user/create",
	"/api/v1/user/update",
	"/api/v1/user/delete",
	"/api/v1/user/list",
	"/api/v1/user/update-order",
	"/api/v1/config/update",
	"/api/v1/config/update-single",
	"/api/v1/license/activate",
	"/api/v1/announcement/update",
	"/api/v1/system/upgrade",
	"/api/v1/system/version",
	"/api/v1/node/list",
	"/api/v1/node/install",
	"/api/v1/group/list",
	"/api/v1/speed-limit/list",
	"/api/v1/backup/export",
	"/api/v1/backup/import",
	"/api/v1/tunnel/list",
	"/api/v1/federation/share/list",
	"/api/v1/federation/node/list",
	"/api/v1/monitor/alerts/thresholds",
	"/api/v1/monitor/permission/grant",
}

func TestAdminOnlyPathsRequireAdmin(t *testing.T) {
	for _, path := range adminOnlyPaths {
		if !requiresAdmin(path) {
			t.Errorf("%s must require admin", path)
		}
	}
	for _, path := range []string{"/api/v1/tunnel/user/tunnel", "/api/v1/user/package", "/api/v1/forward/list", "/api/v1/user/groups"} {
		if requiresAdmin(path) {
			t.Errorf("%s must stay available to normal users", path)
		}
	}
}

func TestJWTRejectsNonAdminOnEveryAdminRoute(t *testing.T) {
	secret := "unit-test-secret"
	token, err := auth.GenerateToken(2, "regular_user", 1, secret)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	claims, err := auth.ParseClaims(token, secret)
	if err != nil {
		t.Fatalf("parse claims: %v", err)
	}
	wrapped := JWT(AuthOptions{
		JWTSecret: secret,
		GetUserAuthState: func(userID int64) (*auth.UserAuthState, error) {
			return &auth.UserAuthState{ID: userID, RoleID: 1, Status: 1, PasswordChangedAt: claims.IatMs - 1}, nil
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response.WriteJSON(w, response.OK("pass"))
	}))

	for _, path := range adminOnlyPaths {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Authorization", token)
		res := httptest.NewRecorder()
		wrapped.ServeHTTP(res, req)
		assertCodeMsg(t, res, 403, "权限不足，仅管理员可操作")
	}
}
