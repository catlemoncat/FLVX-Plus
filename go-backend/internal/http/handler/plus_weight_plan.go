package handler

import (
	"net/http"

	"go-backend/internal/plus/assetplan"
	"go-backend/internal/plus/weightplan"
)

func (h *Handler) plusWeightPlan() http.HandlerFunc {
	return weightplan.HTTP(h.loadPlusWeightSamples, isAdminRequest)
}
func (h *Handler) loadPlusWeightSamples(members []weightplan.Member) (map[int64]weightplan.Sample, error) {
	samples := make(map[int64]weightplan.Sample, len(members))
	assets := assetplan.Service{Store: assetPlanStore{repo: h.repo}}
	for _, member := range members {
		id := member.NodeID
		n, err := h.repo.GetNodeByID(id)
		if err != nil {
			return nil, err
		}
		if n == nil {
			continue
		}
		s := weightplan.Sample{Name: n.Name, Available: n.IsRemote == 0 && n.Status == 1 && (n.ForwardMode == "" || n.ForwardMode == "agent")}
		if !s.Available {
			samples[id] = s
			continue
		}
		plan, err := assets.Get(id)
		if err != nil {
			return nil, err
		}
		s.QuotaAt = plan.SavedAt
		// Empty is not a measurement of zero. Only use a complete saved snapshot.
		p := plan.Plan
		q, qok := assetplan.ValidNumber(p.QuotaGB, true)
		u, uok := assetplan.ValidNumber(p.UsedGB, false)
		d, dok := assetplan.ValidNumber(p.DaysLeft, false)
		if qok && uok && dok && p.QuotaGB != "" && p.UsedGB != "" && p.DaysLeft != "" {
			s.QuotaGB = q
			s.UsedGB = u
			s.DaysLeft = d
		}
		gb, gok := assetplan.ValidNumber(p.ExtraGB, true)
		cost, cok := assetplan.ValidNumber(p.ExtraCost, false)
		if gok && cok && p.ExtraGB != "" && p.ExtraCost != "" {
			s.ExtraGB = gb
			s.ExtraCost = cost
			s.CostKnown = true
		}
		metric, err := h.repo.GetLatestNodeMetric(id)
		if err != nil {
			return nil, err
		}
		if metric != nil && metric.Timestamp >= n.CreatedTime {
			s.MetricAt = metric.Timestamp
			s.CPU = metric.CPUUsage
			s.Memory = metric.MemUsage
			s.NetIn = metric.NetInSpeed
			s.NetOut = metric.NetOutSpeed
		}
		samples[id] = s
	}
	return samples, nil
}
