package handler

import (
	"context"
	"go-backend/internal/http/response"
	"go-backend/internal/plus/weightplan"
	"net/http"
	"os"
	"time"
)

func (h *Handler) runPlusShadowWeight(ctx context.Context) {
	defer h.jobsWG.Done()
	cfg, e := weightplan.ParseShadow(os.Getenv("FLVX_PLUS_WEIGHT_OBSERVE"))
	if e != nil {
		h.plusShadowMu.Lock()
		h.plusShadowView = weightplan.ShadowView{Mode: "invalid"}
		h.plusShadowMu.Unlock()
		return
	}
	if len(cfg.Groups) == 0 {
		return
	}
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			v := weightplan.Observe(cfg, h.loadPlusWeightSamples, time.Now())
			h.plusShadowMu.Lock()
			h.plusShadowView = v
			h.plusShadowMu.Unlock()
		}
	}
}
func (h *Handler) plusShadowStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isAdminRequest(r) || r.Method != http.MethodGet {
		response.WriteJSON(w, response.Err(403, "仅管理员可读取"))
		return
	}
	h.plusShadowMu.RLock()
	v := h.plusShadowView
	h.plusShadowMu.RUnlock()
	if v.Mode == "" {
		v.Mode = "off"
		if os.Getenv("FLVX_PLUS_WEIGHT_OBSERVE") != "" {
			v.Mode = "waiting"
		}
	}
	response.WriteJSON(w, response.OK(v))
}
