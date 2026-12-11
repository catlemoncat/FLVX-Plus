package handler

import (
	"go-backend/internal/plus/linepool"
	"net/http"
)

func (h *Handler) plusLinePool(save bool) http.HandlerFunc {
	return (linepool.Service{Store: assetPlanStore{repo: h.repo}}).HTTP(save, isAdminRequest)
}
