package handler

import (
	"net/http"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/plus/opscenter"
)

func (h *Handler) plusAlertSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	if !h.ensureMonitoringAccess(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	samples, err := h.plusMonitorSamples()
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("读取监控数据失败"))
		return
	}
	rules, err := h.readPlusAlertThresholds()
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("读取告警阈值失败"))
		return
	}
	overrides, err := h.readPlusNodeThresholds()
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("读取节点告警规则失败"))
		return
	}
	response.WriteJSON(w, response.OK(opscenter.EvaluateWithNodeThresholds(samples, time.Now().UnixMilli(), rules, overrides)))
}

func (h *Handler) plusLoginHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	id, err := userIDFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.Err(401, "未登录或token已过期"))
		return
	}
	user, err := h.repo.GetUserByID(id)
	if err != nil || user == nil || user.Status != 1 {
		response.WriteJSON(w, response.ErrDefault("账号不可用"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	events, err := h.loginHistory.List(loginHistoryStore{h.repo}, opscenter.Identity{ID: user.ID, CreatedAt: user.CreatedTime}, time.Now())
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("读取登录记录失败"))
		return
	}
	response.WriteJSON(w, response.OK(events))
}
