package contract_test

import (
	"testing"
	"time"

	"go-backend/internal/security"
	"go-backend/internal/store/repo"
)

// seedCutoffUser inserts a bcrypt admin whose revocation cutoff
// (password_changed_at) is offset from now, emulating a password change or
// session revocation that landed in the same clock tick as the login.
func seedCutoffUser(t *testing.T, r *repo.Repository, id int64, username, password string, cutoffOffset time.Duration) {
	t.Helper()
	hash, err := security.HashPassword(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	now := time.Now().UnixMilli()
	cutoff := time.Now().Add(cutoffOffset).UnixMilli()
	if err := r.DB().Exec(`
		INSERT INTO user(id, user, pwd, role_id, exp_time, flow, in_flow, out_flow, flow_reset_time, num, max_conn, created_time, updated_time, status, password_changed_at)
		VALUES(?, ?, ?, 0, 2727251700000, 99999, 0, 0, 1, 99999, 0, ?, ?, 1, ?)
	`, id, username, hash, now, now, cutoff).Error; err != nil {
		t.Fatalf("seed cutoff user %s: %v", username, err)
	}
}

// Regression: a login arriving in the same millisecond as a password change (or
// on a coarse clock) used to fail with a TOTP error, or mint a token whose
// iat_ms did not exceed password_changed_at and was rejected by the middleware.
func TestLoginRightAfterPasswordChangeIssuesUsableToken(t *testing.T) {
	router, r := setupContractRouter(t, "plus-cutoff-contract-secret")
	seedCutoffUser(t, r, 9501, "cutoff-admin", "cutoff-password", 40*time.Millisecond)

	login := passkeyData(t, passkeyPost(t, router, "/api/v1/user/login", "", map[string]string{"username": "cutoff-admin", "password": "cutoff-password"}))
	token, _ := login["token"].(string)
	if token == "" {
		t.Fatalf("missing token: %v", login)
	}
	if out := passkeyPost(t, router, "/api/v1/node/list", token, map[string]string{}); out.Code != 0 {
		t.Fatalf("token issued at the cutoff was rejected: code=%d msg=%s", out.Code, out.Msg)
	}

	// Real flow: change the password and log in again immediately.
	if out := passkeyPost(t, router, "/api/v1/user/updatePassword", token, map[string]string{"newUsername": "cutoff-admin-2", "currentPassword": "cutoff-password", "newPassword": "cutoff-password-2", "confirmPassword": "cutoff-password-2"}); out.Code != 0 {
		t.Fatalf("change password: code=%d msg=%s", out.Code, out.Msg)
	}
	again := passkeyData(t, passkeyPost(t, router, "/api/v1/user/login", "", map[string]string{"username": "cutoff-admin-2", "password": "cutoff-password-2"}))
	fresh, _ := again["token"].(string)
	if out := passkeyPost(t, router, "/api/v1/node/list", fresh, map[string]string{}); out.Code != 0 {
		t.Fatalf("token after password change was rejected: code=%d msg=%s", out.Code, out.Msg)
	}
	if out := passkeyPost(t, router, "/api/v1/node/list", token, map[string]string{}); out.Code == 0 {
		t.Fatal("pre-change token must stay revoked")
	}
}

func TestLoginFailsClosedWhenCutoffIsFarInTheFuture(t *testing.T) {
	router, r := setupContractRouter(t, "plus-cutoff-contract-secret")
	seedCutoffUser(t, r, 9502, "skewed-admin", "skewed-password", 30*time.Second)

	started := time.Now()
	out := passkeyPost(t, router, "/api/v1/user/login", "", map[string]string{"username": "skewed-admin", "password": "skewed-password"})
	if out.Code == 0 {
		t.Fatal("login must not succeed while the cutoff is ahead of the clock")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("login must not wait for a skewed cutoff, took %v", elapsed)
	}
}
