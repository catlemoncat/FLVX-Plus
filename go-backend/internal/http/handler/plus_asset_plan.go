package handler

import (
	"net/http"

	"go-backend/internal/plus/assetplan"
	"go-backend/internal/store/repo"
)

type assetPlanStore struct{ repo *repo.Repository }

func (s assetPlanStore) NodeIdentity(id int64) (string, error) {
	n, err := s.repo.GetNodeByID(id)
	if err != nil {
		return "", err
	}
	if n == nil || n.IsRemote != 0 {
		return "", nil
	}
	return assetplan.Identity(n.ID, n.CreatedTime, n.Secret), nil
}
func (s assetPlanStore) Read(key string) (string, error) {
	cfg, err := s.repo.GetConfigByName(key)
	if err != nil || cfg == nil {
		return "", err
	}
	return cfg.Value, nil
}
func (s assetPlanStore) Write(key, value string, now int64) error {
	return s.repo.UpsertConfig(key, value, now)
}
func (h *Handler) plusAssetPlan(save bool) http.HandlerFunc {
	return (assetplan.Service{Store: assetPlanStore{repo: h.repo}}).HTTP(save, isAdminRequest)
}
