package handler

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/store/repo"
)

// 链路画布（/topology）的后端接口。
//
//   POST /api/v1/topology/graph        画布数据：管理员拿全部，普通用户只拿自己的规则及其经过的隧道/节点
//   POST /api/v1/topology/layout/get   读取画布布局（管理员共享一份，普通用户各自一份）
//   POST /api/v1/topology/layout/save  保存画布布局
//
// 这些路径不在 requiresAdmin 前缀里，权限在这里按角色判断。

const (
	topologyLayoutAdminKey      = repo.PlusTopologyLayoutKeyPrefix + "admin"
	topologyLayoutUserKeyPrefix = repo.PlusTopologyLayoutKeyPrefix + "user:"
	topologyLayoutMaxEntries    = 2000
	topologyLayoutMaxKeyLen     = 300
	topologyLayoutMaxCoordinate = 1_000_000
)

type topologyPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type topologyLayoutPayload struct {
	Positions map[string]topologyPoint `json:"positions"`
}

func topologyLayoutKey(userID int64, roleID int) string {
	if roleID == 0 {
		return topologyLayoutAdminKey
	}
	return topologyLayoutUserKeyPrefix + strconv.FormatInt(userID, 10)
}

// validateTopologyLayout 只接受「节点 key → 有限坐标」，并限制条数和 key 长度。
func validateTopologyLayout(positions map[string]topologyPoint) (map[string]topologyPoint, string) {
	if positions == nil {
		return map[string]topologyPoint{}, ""
	}
	if len(positions) > topologyLayoutMaxEntries {
		return nil, "布局条目过多"
	}
	out := make(map[string]topologyPoint, len(positions))
	for key, p := range positions {
		key = strings.TrimSpace(key)
		if key == "" || len(key) > topologyLayoutMaxKeyLen {
			return nil, "布局 key 无效"
		}
		if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) ||
			math.Abs(p.X) > topologyLayoutMaxCoordinate || math.Abs(p.Y) > topologyLayoutMaxCoordinate {
			return nil, "布局坐标无效"
		}
		out[key] = topologyPoint{X: math.Round(p.X*10) / 10, Y: math.Round(p.Y*10) / 10}
	}
	return out, ""
}

func (h *Handler) topologyLayoutGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	userID, roleID, err := userRoleFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.Err(401, "未登录或token已过期"))
		return
	}
	cfg, err := h.repo.GetConfigByName(topologyLayoutKey(userID, roleID))
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	result := map[string]interface{}{
		"positions":   map[string]topologyPoint{},
		"updatedTime": int64(0),
		"shared":      roleID == 0,
	}
	if cfg != nil && strings.TrimSpace(cfg.Value) != "" {
		var stored topologyLayoutPayload
		if json.Unmarshal([]byte(cfg.Value), &stored) == nil && stored.Positions != nil {
			result["positions"] = stored.Positions
		}
		result["updatedTime"] = cfg.Time
	}
	response.WriteJSON(w, response.OK(result))
}

func (h *Handler) topologyLayoutSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	userID, roleID, err := userRoleFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.Err(401, "未登录或token已过期"))
		return
	}
	var req topologyLayoutPayload
	r.Body = http.MaxBytesReader(w, r.Body, 512*1024)
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	positions, msg := validateTopologyLayout(req.Positions)
	if msg != "" {
		response.WriteJSON(w, response.ErrDefault(msg))
		return
	}
	raw, err := json.Marshal(topologyLayoutPayload{Positions: positions})
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	now := time.Now().UnixMilli()
	if err := h.repo.UpsertConfig(topologyLayoutKey(userID, roleID), string(raw), now); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"updatedTime": now,
		"count":       len(positions),
		"shared":      roleID == 0,
	}))
}

// topologyGraph 一次返回画布需要的四类数据。
func (h *Handler) topologyGraph(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	userID, roleID, err := userRoleFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.Err(401, "未登录或token已过期"))
		return
	}

	forwards, err := h.repo.ListForwards()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	tunnels, err := h.repo.ListTunnels()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	nodes, err := h.repo.ListNodes()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	quality := h.tunnelQualitySnapshots()

	if roleID == 0 {
		h.syncRemoteNodeStatuses(nodes)
		response.WriteJSON(w, response.OK(map[string]interface{}{
			"scope":    "all",
			"forwards": forwards,
			"tunnels":  tunnels,
			"nodes":    nodes,
			"quality":  quality,
		}))
		return
	}

	response.WriteJSON(w, response.OK(filterTopologyForUser(userID, forwards, tunnels, nodes, quality)))
}

// filterTopologyForUser 只保留该用户自己的规则，以及这些规则经过的隧道和节点；
// 隧道和节点只暴露画图需要的字段（不含 IP、端口、密钥、版本等）。
func filterTopologyForUser(
	userID int64,
	forwards []map[string]interface{},
	tunnels []map[string]interface{},
	nodes []map[string]interface{},
	quality []tunnelQualitySnapshot,
) map[string]interface{} {
	ownForwards := make([]map[string]interface{}, 0)
	tunnelIDs := map[int64]bool{}
	for _, f := range forwards {
		if asInt64(f["userId"], 0) != userID {
			continue
		}
		ownForwards = append(ownForwards, f)
		tunnelIDs[asInt64(f["tunnelId"], 0)] = true
	}

	nodeIDs := map[int64]bool{}
	ownTunnels := make([]map[string]interface{}, 0)
	for _, t := range tunnels {
		id := asInt64(t["id"], 0)
		if !tunnelIDs[id] {
			continue
		}
		inNodes := sanitizeTopologyMembers(t["inNodeId"], nodeIDs)
		outNodes := sanitizeTopologyMembers(t["outNodeId"], nodeIDs)
		chain := make([][]map[string]interface{}, 0)
		if hops, ok := t["chainNodes"].([][]map[string]interface{}); ok {
			for _, hop := range hops {
				chain = append(chain, sanitizeTopologyMembers(hop, nodeIDs))
			}
		}
		ownTunnels = append(ownTunnels, map[string]interface{}{
			"id":         id,
			"name":       t["name"],
			"type":       t["type"],
			"status":     t["status"],
			"inNodeId":   inNodes,
			"outNodeId":  outNodes,
			"chainNodes": chain,
		})
	}

	ownNodes := make([]map[string]interface{}, 0)
	for _, n := range nodes {
		id := asInt64(n["id"], 0)
		if !nodeIDs[id] {
			continue
		}
		ownNodes = append(ownNodes, map[string]interface{}{
			"id":     id,
			"name":   n["name"],
			"status": n["status"],
		})
	}

	ownQuality := make([]tunnelQualitySnapshot, 0)
	for _, q := range quality {
		if !tunnelIDs[q.TunnelID] {
			continue
		}
		ownQuality = append(ownQuality, sanitizeQualityForUser(q))
	}

	return map[string]interface{}{
		"scope":    "own",
		"forwards": ownForwards,
		"tunnels":  ownTunnels,
		"nodes":    ownNodes,
		"quality":  ownQuality,
	}
}

func sanitizeTopologyMembers(raw interface{}, seen map[int64]bool) []map[string]interface{} {
	out := make([]map[string]interface{}, 0)
	list, ok := raw.([]map[string]interface{})
	if !ok {
		return out
	}
	for _, item := range list {
		id := asInt64(item["nodeId"], 0)
		if id <= 0 {
			continue
		}
		seen[id] = true
		out = append(out, map[string]interface{}{
			"nodeId":    id,
			"chainType": item["chainType"],
			"inx":       item["inx"],
		})
	}
	return out
}

// sanitizeQualityForUser 去掉逐跳探测里的节点 IP 和原始错误信息，只留延迟/丢包。
func sanitizeQualityForUser(q tunnelQualitySnapshot) tunnelQualitySnapshot {
	out := tunnelQualitySnapshot{
		TunnelID:           q.TunnelID,
		EntryToExitLatency: q.EntryToExitLatency,
		EntryToExitLoss:    q.EntryToExitLoss,
		Success:            q.Success,
		Timestamp:          q.Timestamp,
	}
	if !q.Success {
		out.ErrorMessage = "探测失败"
	}
	if strings.TrimSpace(q.ChainDetails) == "" {
		return out
	}
	var details tunnelQualityChainDetails
	if json.Unmarshal([]byte(q.ChainDetails), &details) != nil {
		return out
	}
	clean := tunnelQualityChainDetails{}
	for _, hop := range details.PrimaryPath {
		clean.PrimaryPath = append(clean.PrimaryPath, sanitizeHop(hop, false))
	}
	for _, hop := range details.CandidateHops {
		toTarget := hop.ToRole == "target"
		c := TunnelQualityCandidateHop{
			TunnelQualityHop: sanitizeHop(hop.TunnelQualityHop, toTarget),
			FromRole:         hop.FromRole,
			ToRole:           hop.ToRole,
			HopIndex:         hop.HopIndex,
			Selected:         hop.Selected,
		}
		if hop.ErrorMessage != "" {
			c.ErrorMessage = "探测失败"
		}
		clean.CandidateHops = append(clean.CandidateHops, c)
	}
	if raw, err := json.Marshal(clean); err == nil {
		out.ChainDetails = string(raw)
	}
	return out
}

func sanitizeHop(hop TunnelQualityHop, keepTarget bool) TunnelQualityHop {
	out := TunnelQualityHop{
		FromNodeID: hop.FromNodeID,
		ToNodeID:   hop.ToNodeID,
		Latency:    hop.Latency,
		Loss:       hop.Loss,
	}
	if keepTarget {
		out.TargetIP = hop.TargetIP
		out.TargetPort = hop.TargetPort
	}
	return out
}
