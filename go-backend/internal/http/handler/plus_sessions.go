package handler

import (
	"log"
	"net/http"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/http/middleware"
	"go-backend/internal/http/response"
	"go-backend/internal/plus/loginshield"
	"go-backend/internal/plus/opscenter"
	"go-backend/internal/security"
	"go-backend/internal/store/repo"
)

type loginHistoryStore struct{ repo *repo.Repository }

func (s loginHistoryStore) Read() (string, error) {
	cfg, err := s.repo.GetConfigByName(opscenter.LoginHistoryKey)
	if err != nil || cfg == nil {
		return "", err
	}
	return cfg.Value, nil
}
func (s loginHistoryStore) Write(value string, now int64) error {
	return s.repo.UpsertConfig(opscenter.LoginHistoryKey, value, now)
}
func (h *Handler) recordPlusLogin(user *repo.User, method string) {
	if err := h.loginHistory.Record(loginHistoryStore{h.repo}, opscenter.Identity{ID: user.ID, CreatedAt: user.CreatedTime}, method, time.Now()); err != nil {
		log.Printf("plus login history: save failed user_id=%d", user.ID)
	}
}

// Revoke all panel JWTs using the existing password-change cutoff. No password,
// role, user status, quota or data-plane credential is changed.
func (h *Handler) plusRevokeAllSessions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	claims, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
	id, err := userIDFromRequest(r)
	if !ok || err != nil || claims.MustChangePassword {
		response.WriteJSON(w, response.Err(401, "未登录或token已过期"))
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := loginshield.DecodeJSON(r.Body, &req); err != nil || req.Password == "" || len(req.Password) > 1024 {
		response.WriteJSON(w, response.ErrDefault("请输入当前密码"))
		return
	}
	if allowed, wait := h.loginGuard.AllowAccount(r.RemoteAddr, claims.User, time.Now()); !allowed {
		writeLoginRateLimited(w, wait)
		return
	}
	user, err := h.repo.GetUserByID(id)
	if err != nil || user == nil || user.Status != 1 || user.RoleID != claims.RoleID || claims.IatMs <= user.PasswordChangedAt {
		response.WriteJSON(w, response.Err(401, "无效的token或token已过期"))
		return
	}
	matched, _ := security.VerifyPassword(user.Pwd, req.Password)
	if !matched {
		response.WriteJSON(w, response.ErrDefault("当前密码错误"))
		return
	}
	changed, err := h.repo.PlusRevokeSessions(user, claims.IatMs, time.Now().UnixMilli())
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("会话撤销失败"))
		return
	}
	if !changed {
		response.WriteJSON(w, response.Err(401, "无效的token或token已过期"))
		return
	}
	response.WriteJSON(w, response.OK(map[string]bool{"revoked": true}))
}
