package handler

import (
	"encoding/json"
	"go-backend/internal/http/response"
	"go-backend/internal/plus/loginshield"
	"go-backend/internal/plus/workspacebrand"
	"net/http"
	"time"
)

func (h *Handler) plusWorkspaceBrand(public bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !public && !isAdminRequest(r) {
			response.WriteJSON(w, response.Err(403, "仅管理员可操作"))
			return
		}
		if r.Method == http.MethodGet {
			c, e := h.repo.GetConfigByName(workspacebrand.Key)
			if e != nil {
				response.WriteJSON(w, response.ErrDefault("读取工作区失败"))
				return
			}
			var raw string
			if c != nil {
				raw = c.Value
			}
			b, e := workspacebrand.Parse(raw)
			if e != nil {
				response.WriteJSON(w, response.ErrDefault("读取工作区失败"))
				return
			}
			response.WriteJSON(w, response.OK(b))
			return
		}
		if public || r.Method != http.MethodPost {
			response.WriteJSON(w, response.ErrDefault("请求方法错误"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 224000)
		defer r.Body.Close()
		var b workspacebrand.Brand
		if loginshield.DecodeJSON(r.Body, &b) != nil {
			response.WriteJSON(w, response.ErrDefault("参数无效"))
			return
		}
		b, e := workspacebrand.Normalize(b)
		if e != nil {
			response.WriteJSON(w, response.ErrDefault("名称或图标无效"))
			return
		}
		raw, e := json.Marshal(b)
		if e != nil || h.repo.UpsertConfig(workspacebrand.Key, string(raw), time.Now().UnixMilli()) != nil {
			response.WriteJSON(w, response.ErrDefault("保存失败"))
			return
		}
		response.WriteJSON(w, response.OK(b))
	}
}
