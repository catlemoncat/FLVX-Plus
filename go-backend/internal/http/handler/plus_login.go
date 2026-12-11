package handler

import (
	"net/http"
	"strconv"
	"time"

	"go-backend/internal/http/response"
)

// Preserve the existing JSON response contract (including HTTP status handling).
func writeLoginRateLimited(w http.ResponseWriter, wait time.Duration) {
	seconds := int((wait + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	response.WriteJSON(w, response.Err(429, "登录尝试过多，请稍后重试（"+strconv.Itoa(seconds)+" 秒）"))
}

func (h *Handler) protectLogin(next http.HandlerFunc, maxBody int64) http.HandlerFunc {
	return h.loginGuard.ProtectHTTP(next, maxBody, writeLoginRateLimited)
}
