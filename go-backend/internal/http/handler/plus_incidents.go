package handler

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/plus/opscenter"
	"go-backend/internal/store/repo"
)

type incidentStore struct{ repo *repo.Repository }

func (s incidentStore) Read() (string, error) {
	c, e := s.repo.GetConfigByName(opscenter.IncidentKey)
	if e != nil || c == nil {
		return "", e
	}
	return c.Value, nil
}
func (s incidentStore) Write(v string, now int64) error {
	return s.repo.UpsertConfig(opscenter.IncidentKey, v, now)
}
func (h *Handler) plusMonitorSamples() ([]opscenter.NodeSample, error) {
	rows, err := h.repo.PlusMonitorSamples()
	if err != nil {
		return nil, err
	}
	samples := make([]opscenter.NodeSample, 0, len(rows))
	for _, n := range rows {
		samples = append(samples, opscenter.NodeSample{NodeID: n.NodeID, CreatedAt: n.CreatedAt, Name: n.Name, Status: n.Status, Timestamp: n.Timestamp, CPU: n.CPU, Memory: n.Memory, Disk: n.Disk, TCP: n.TCP, UDP: n.UDP})
	}
	return samples, nil
}
func (h *Handler) plusIncidentHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	if !h.ensureMonitoringAccess(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	state, err := opscenter.ReadIncidents(incidentStore{h.repo})
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("读取持续告警失败"))
		return
	}
	bot, _ := h.plusTelegram()
	enabled := os.Getenv("FLVX_PLUS_ALERTS_MODE") != "off"
	response.WriteJSON(w, response.OK(struct {
		opscenter.IncidentView
		Enabled  bool  `json:"enabled"`
		ServerAt int64 `json:"serverAt"`
	}{state.View(bot != nil && enabled), enabled, time.Now().UnixMilli()}))
}
func (h *Handler) runPlusIncidentLoop(ctx context.Context) {
	defer h.jobsWG.Done()
	if os.Getenv("FLVX_PLUS_ALERTS_MODE") == "off" {
		return
	}
	// Let the existing ingestion and online-state initialization run first.
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			samples, err := h.plusMonitorSamples()
			if err != nil {
				log.Print("plus alerts: monitoring read failed")
				continue
			}
			rules, err := h.readPlusAlertThresholds()
			if err != nil {
				log.Print("plus alerts: threshold read failed; skip poll")
				continue
			}
			bot, err := h.plusTelegram()
			var sender opscenter.IncidentSender
			if err != nil {
				log.Print("plus alerts: notification configuration read failed; history only")
			} else if bot != nil {
				sender = bot
			}
			overrides, err := h.readPlusNodeThresholds()
			if err != nil {
				log.Print("plus alerts: node rule read failed; skip poll")
				continue
			}
			if err := opscenter.PollIncidentsWithNodeThresholds(ctx, incidentStore{h.repo}, samples, time.Now().UnixMilli(), sender, rules, overrides); err != nil {
				log.Print("plus alerts: incident poll or notification failed")
			}
		}
	}
}
