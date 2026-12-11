package handler

import (
	"encoding/json"
	"go-backend/internal/http/response"
	"go-backend/internal/plus/loginshield"
	"go-backend/internal/plus/opscenter"
	"net/http"
	"sync"
	"time"
)

var nodeRuleLock sync.Mutex

func (h *Handler) readPlusNodeThresholds() (opscenter.NodeThresholds, error) {
	c, e := h.repo.GetConfigByName(opscenter.NodeThresholdsKey)
	if e != nil {
		return nil, e
	}
	if c == nil {
		return opscenter.NodeThresholds{}, nil
	}
	return opscenter.ParseNodeThresholds(c.Value)
}
func (h *Handler) plusNodeThresholds(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isAdminRequest(r) {
		response.WriteJSON(w, response.Err(403, "仅管理员可操作"))
		return
	}
	nodeRuleLock.Lock()
	defer nodeRuleLock.Unlock()
	samples, e := h.plusMonitorSamples()
	if e != nil {
		response.WriteJSON(w, response.ErrDefault("读取节点失败"))
		return
	}
	overrides, e := h.readPlusNodeThresholds()
	if e != nil {
		response.WriteJSON(w, response.ErrDefault("读取节点规则失败"))
		return
	}
	defaults, e := h.readPlusAlertThresholds()
	if e != nil {
		response.WriteJSON(w, response.ErrDefault("读取全局规则失败"))
		return
	}
	// Retire rules for removed or recreated nodes, without transferring them to a new identity.
	current := opscenter.NodeThresholds{}
	for _, n := range samples {
		k := opscenter.NodeRuleKey(n.NodeID, n.CreatedAt)
		if v, ok := overrides[k]; ok {
			current[k] = v
		}
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		defer r.Body.Close()
		var q struct {
			NodeID    int64                      `json:"nodeId"`
			CreatedAt int64                      `json:"createdAt"`
			Rules     *opscenter.AlertThresholds `json:"rules"`
		}
		if loginshield.DecodeJSON(r.Body, &q) != nil || q.NodeID <= 0 || q.CreatedAt <= 0 || (q.Rules != nil && !q.Rules.Valid()) {
			response.WriteJSON(w, response.ErrDefault("规则无效"))
			return
		}
		found := false
		for _, n := range samples {
			if n.NodeID == q.NodeID && n.CreatedAt == q.CreatedAt {
				found = true
				break
			}
		}
		if !found {
			response.WriteJSON(w, response.ErrDefault("节点已变化，请刷新"))
			return
		}
		k := opscenter.NodeRuleKey(q.NodeID, q.CreatedAt)
		if q.Rules == nil {
			delete(current, k)
		} else {
			current[k] = *q.Rules
		}
		if !current.Valid() {
			response.WriteJSON(w, response.ErrDefault("节点规则超出限制"))
			return
		}
		raw, e := json.Marshal(current)
		if e != nil || h.repo.UpsertConfig(opscenter.NodeThresholdsKey, string(raw), time.Now().UnixMilli()) != nil {
			response.WriteJSON(w, response.ErrDefault("保存失败"))
			return
		}
	default:
		response.WriteJSON(w, response.ErrDefault("请求方法错误"))
		return
	}
	type item struct {
		NodeID    int64                      `json:"nodeId"`
		CreatedAt int64                      `json:"createdAt"`
		Name      string                     `json:"name"`
		Rules     *opscenter.AlertThresholds `json:"rules"`
	}
	list := []item{}
	for _, n := range samples {
		v := item{NodeID: n.NodeID, CreatedAt: n.CreatedAt, Name: n.Name}
		if rule, ok := current[opscenter.NodeRuleKey(n.NodeID, n.CreatedAt)]; ok {
			v.Rules = &rule
		}
		list = append(list, v)
	}
	response.WriteJSON(w, response.OK(map[string]any{"nodes": list, "defaults": defaults}))
}
