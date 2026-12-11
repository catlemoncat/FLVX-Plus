package handler

import (
	"encoding/json"
	"fmt"
	"go-backend/internal/auth"
	"go-backend/internal/http/middleware"
	"go-backend/internal/http/response"
	"go-backend/internal/plus/loginshield"
	"go-backend/internal/plus/totp"
	"go-backend/internal/security"
	"go-backend/internal/store/repo"
	"net/http"
	"os"
	"time"
)

func plusTOTPKey() string             { return os.Getenv("FLVX_PLUS_TOTP_KEY") }
func totpContext(u *repo.User) string { return fmt.Sprintf("flvx-totp-v1:%d:%d", u.ID, u.CreatedTime) }
func enrollmentContext(u *repo.User) string {
	return fmt.Sprintf("%s:enroll:%d", totpContext(u), u.PasswordChangedAt)
}

type totpEnrollment struct {
	Secret  string `json:"secret"`
	Expires int64  `json:"expires"`
}

func (h *Handler) plusTOTPLogin(u *repo.User, code string) bool {
	if u.PlusTOTPSecret == "" {
		return true
	}
	if ok, _ := h.loginGuard.AllowFactor(u.ID, time.Now()); !ok {
		return false
	}
	if len(code) != 6 {
		remaining, err := totp.ConsumeRecovery(plusTOTPKey(), totpContext(u), u.PlusRecoveryCodes, code)
		if err != nil {
			return false
		}
		ok, err := h.repo.PlusConsumeRecovery(u, remaining)
		return err == nil && ok
	}
	plain, err := totp.Open(plusTOTPKey(), totpContext(u), u.PlusTOTPSecret)
	if err != nil {
		return false
	}
	step, err := totp.Verify(string(plain), code, time.Now(), u.PlusTOTPStep)
	if err != nil {
		return false
	}
	ok, err := h.repo.PlusConsumeTOTP(u, step)
	return err == nil && ok
}
func (h *Handler) plusTOTPAccount(w http.ResponseWriter, r *http.Request) (*repo.User, auth.Claims, bool) {
	w.Header().Set("Cache-Control", "no-store")
	claims, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
	id, err := userIDFromRequest(r)
	if !ok || err != nil || claims.MustChangePassword {
		response.WriteJSON(w, response.Err(401, "未登录或token已过期"))
		return nil, claims, false
	}
	u, err := h.repo.GetUserByID(id)
	if err != nil || u == nil || u.Status != 1 || u.RoleID != claims.RoleID || claims.IatMs <= u.PasswordChangedAt {
		response.WriteJSON(w, response.Err(401, "无效的token或token已过期"))
		return nil, claims, false
	}
	return u, claims, true
}
func (h *Handler) plusTOTPStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	u, _, ok := h.plusTOTPAccount(w, r)
	if !ok {
		return
	}
	count, err := totp.RemainingRecovery(u.PlusRecoveryCodes)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("恢复码存储异常，请联系管理员"))
		return
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{"enabled": u.PlusTOTPSecret != "", "configured": totp.KeyValid(plusTOTPKey()), "recoveryRemaining": count}))
}
func (h *Handler) plusTOTPChange(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			response.WriteJSON(w, response.ErrDefault("请求失败"))
			return
		}
		u, claims, ok := h.plusTOTPAccount(w, r)
		if !ok {
			return
		}
		var req struct {
			Password   string `json:"password"`
			Code       string `json:"code"`
			Enrollment string `json:"enrollment"`
		}
		if err := loginshield.DecodeJSON(r.Body, &req); err != nil || req.Password == "" || len(req.Password) > 1024 {
			response.WriteJSON(w, response.ErrDefault("请输入当前密码"))
			return
		}
		if allowed, wait := h.loginGuard.AllowAccount(r.RemoteAddr, claims.User, time.Now()); !allowed {
			writeLoginRateLimited(w, wait)
			return
		}
		match, legacy := security.VerifyPassword(u.Pwd, req.Password)
		if !match || legacy {
			response.WriteJSON(w, response.ErrDefault("密码验证失败或需要先更新旧密码"))
			return
		}
		key := plusTOTPKey()
		if !totp.KeyValid(key) {
			response.WriteJSON(w, response.ErrDefault("服务端未配置有效的 TOTP 加密密钥"))
			return
		}
		now := time.Now()
		if action != "begin" {
			if allowed, wait := h.loginGuard.AllowFactor(u.ID, now); !allowed {
				writeLoginRateLimited(w, wait)
				return
			}
		}
		switch action {
		case "begin":
			if u.PlusTOTPSecret != "" {
				response.WriteJSON(w, response.ErrDefault("已启用两步验证"))
				return
			}
			secret, err := totp.NewSecret()
			if err != nil {
				response.WriteJSON(w, response.ErrDefault("生成密钥失败"))
				return
			}
			raw, _ := json.Marshal(totpEnrollment{secret, now.Add(5 * time.Minute).Unix()})
			sealed, err := totp.Seal(key, enrollmentContext(u), raw)
			if err != nil {
				response.WriteJSON(w, response.ErrDefault("生成配置失败"))
				return
			}
			response.WriteJSON(w, response.OK(map[string]interface{}{"secret": secret, "enrollment": sealed, "expiresIn": 300}))
			return
		case "enable":
			if u.PlusTOTPSecret != "" {
				response.WriteJSON(w, response.ErrDefault("已启用两步验证"))
				return
			}
			raw, err := totp.Open(key, enrollmentContext(u), req.Enrollment)
			var pending totpEnrollment
			if err != nil || json.Unmarshal(raw, &pending) != nil || pending.Expires <= now.Unix() {
				response.WriteJSON(w, response.ErrDefault("配置已过期，请重新生成"))
				return
			}
			step, err := totp.Verify(pending.Secret, req.Code, now, 0)
			if err != nil {
				response.WriteJSON(w, response.ErrDefault("动态验证码无效"))
				return
			}
			sealed, err := totp.Seal(key, totpContext(u), []byte(pending.Secret))
			if err != nil {
				response.WriteJSON(w, response.ErrDefault("保存失败"))
				return
			}
			codes, stored, err := totp.NewRecovery(key, totpContext(u))
			if err != nil {
				response.WriteJSON(w, response.ErrDefault("生成恢复码失败"))
				return
			}
			changed, err := h.repo.PlusSetTOTP(u, sealed, step, now.UnixMilli(), stored)
			if err != nil || !changed {
				response.WriteJSON(w, response.ErrDefault("账号状态已变化，请重新登录"))
				return
			}
			h.recordPlusLogin(u, "totp-enable")
			response.WriteJSON(w, response.OK(map[string]interface{}{"changed": true, "recoveryCodes": codes}))
			return
		case "rotate":
			plain, err := totp.Open(key, totpContext(u), u.PlusTOTPSecret)
			if err != nil {
				response.WriteJSON(w, response.ErrDefault("两步验证不可用"))
				return
			}
			step, err := totp.Verify(string(plain), req.Code, now, u.PlusTOTPStep)
			if err != nil {
				response.WriteJSON(w, response.ErrDefault("动态验证码无效或已使用"))
				return
			}
			codes, stored, err := totp.NewRecovery(key, totpContext(u))
			if err != nil {
				response.WriteJSON(w, response.ErrDefault("生成恢复码失败"))
				return
			}
			changed, err := h.repo.PlusRotateRecovery(u, step, now.UnixMilli(), stored)
			if err != nil || !changed {
				response.WriteJSON(w, response.ErrDefault("账号状态已变化，请重新登录"))
				return
			}
			h.recordPlusLogin(u, "recovery-rotate")
			response.WriteJSON(w, response.OK(map[string]interface{}{"changed": true, "recoveryCodes": codes}))
			return
		case "disable":
			plain, err := totp.Open(key, totpContext(u), u.PlusTOTPSecret)
			if err != nil {
				response.WriteJSON(w, response.ErrDefault("两步验证不可用"))
				return
			}
			step, err := totp.Verify(string(plain), req.Code, now, u.PlusTOTPStep)
			if err != nil {
				response.WriteJSON(w, response.ErrDefault("动态验证码无效或已使用"))
				return
			}
			changed, err := h.repo.PlusSetTOTP(u, "", step, now.UnixMilli(), "")
			if err != nil || !changed {
				response.WriteJSON(w, response.ErrDefault("账号状态已变化，请重新登录"))
				return
			}
		default:
			response.WriteJSON(w, response.ErrDefault("请求失败"))
			return
		}
		h.recordPlusLogin(u, "totp-disable")
		response.WriteJSON(w, response.OK(map[string]bool{"changed": true}))
	}
}

// Invoked only after the password and configured human-verification checks.
// Reset returns no login token; the user must authenticate again. now is the
// caller's cutoff-safe timestamp (strictly after u.PasswordChangedAt).
func (h *Handler) plusRecoveryReset(u *repo.User, code string, now time.Time) bool {
	if u == nil || u.PlusTOTPSecret == "" || u.Status != 1 || now.UnixMilli() <= u.PasswordChangedAt {
		return false
	}
	if ok, _ := h.loginGuard.AllowFactor(u.ID, now); !ok {
		return false
	}
	if _, err := totp.ConsumeRecovery(plusTOTPKey(), totpContext(u), u.PlusRecoveryCodes, code); err != nil {
		return false
	}
	ok, err := h.repo.PlusResetRecovery(u, now.UnixMilli())
	return err == nil && ok
}
