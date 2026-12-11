package handler

import (
	"encoding/json"
	"go-backend/internal/http/response"
	"go-backend/internal/plus/loginshield"
	"go-backend/internal/plus/opscenter"
	"net/http"
	"time"
)

func (h *Handler) readPlusAlertThresholds() (opscenter.AlertThresholds, error) {
	c, e := h.repo.GetConfigByName(opscenter.ThresholdsKey)
	if e != nil {
		return opscenter.AlertThresholds{}, e
	}
	if c == nil {
		return opscenter.DefaultThresholds(), nil
	}
	return opscenter.ParseThresholds(c.Value)
}
func (h *Handler) plusAlertThresholds(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isAdminRequest(r) {
		response.WriteJSON(w, response.Err(403, "权限不足，仅管理员可操作"))
		return
	}
	switch r.Method {
	case http.MethodGet:
		v, e := h.readPlusAlertThresholds()
		if e != nil {
			response.WriteJSON(w, response.ErrDefault("读取阈值失败"))
			return
		}
		response.WriteJSON(w, response.OK(v))
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		var v opscenter.AlertThresholds
		if e := loginshield.DecodeJSON(r.Body, &v); e != nil || !v.Valid() {
			response.WriteJSON(w, response.ErrDefault("阈值须为1–100的整数，严重阈值不低于任一警告阈值"))
			return
		}
		raw, e := json.Marshal(v)
		if e != nil {
			response.WriteJSON(w, response.ErrDefault("保存阈值失败"))
			return
		}
		if e = h.repo.UpsertConfig(opscenter.ThresholdsKey, string(raw), time.Now().UnixMilli()); e != nil {
			response.WriteJSON(w, response.ErrDefault("保存阈值失败"))
			return
		}
		response.WriteJSON(w, response.OK(v))
	default:
		response.WriteJSON(w, response.ErrDefault("请求失败"))
	}
}
