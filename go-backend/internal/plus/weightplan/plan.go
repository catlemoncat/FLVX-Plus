// Package weightplan computes a read-only recommendation for existing GOST
// positive integer weights. Provider quota and bandwidth are operator inputs;
// current NIC throughput is sampled telemetry, not a guarantee of capacity.
package weightplan

import (
	"errors"
	"math"
	"time"
)

const (
	MaxNodes        = 32
	MaxMetricAge    = 120 * time.Second
	MaxQuotaAge     = 24 * time.Hour
	PreviewLifetime = 60 * time.Second
)

type Policy string

const (
	Quota    Policy = "quota"
	Reset    Policy = "reset"
	Balanced Policy = "balanced"
)

type Member struct {
	NodeID       int64   `json:"nodeId"`
	CapacityMbps float64 `json:"capacityMbps"`
}
type Request struct {
	Policy  Policy   `json:"policy"`
	Members []Member `json:"members"`
}
type Sample struct {
	Name                                          string
	Available                                     bool
	QuotaAt, MetricAt                             int64
	QuotaGB, UsedGB, DaysLeft, ExtraGB, ExtraCost float64
	CostKnown                                     bool
	CPU, Memory                                   float64
	NetIn, NetOut                                 int64 // bytes per second, full duplex
}
type Row struct {
	NodeID         int64    `json:"nodeId"`
	Name           string   `json:"name"`
	CapacityMbps   float64  `json:"capacityMbps"`
	RemainingGB    float64  `json:"remainingGB"`
	DaysLeft       float64  `json:"daysLeft"`
	HeadroomMbps   float64  `json:"headroomMbps"`
	CPU            float64  `json:"cpu"`
	Memory         float64  `json:"memory"`
	QuotaAt        int64    `json:"quotaAt"`
	MetricAt       int64    `json:"metricAt"`
	ExtraCostPerGB *float64 `json:"extraCostPerGB,omitempty"`
	Weight         int      `json:"weight"`
	Share          float64  `json:"share"`
	Problem        string   `json:"problem,omitempty"`
}
type Result struct {
	Policy    Policy `json:"policy"`
	At        int64  `json:"at"`
	ExpiresAt int64  `json:"expiresAt"`
	Ready     bool   `json:"ready"`
	Rows      []Row  `json:"rows"`
}

var ErrInvalid = errors.New("请选择 2–32 个不同节点并填写有效带宽")

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func (r Request) Validate() error {
	if r.Policy != Quota && r.Policy != Reset && r.Policy != Balanced {
		return ErrInvalid
	}
	if len(r.Members) < 2 || len(r.Members) > MaxNodes {
		return ErrInvalid
	}
	seen := map[int64]bool{}
	for _, m := range r.Members {
		if m.NodeID <= 0 || seen[m.NodeID] || !finite(m.CapacityMbps) || m.CapacityMbps < 0.1 || m.CapacityMbps > 100000 {
			return ErrInvalid
		}
		seen[m.NodeID] = true
	}
	return nil
}

// All members must be safe to weight. A blocked member cannot be represented
// by zero (GOST treats zero as default); never silently round it up to one.
func Recommend(req Request, samples map[int64]Sample, now time.Time) (Result, error) {
	if e := req.Validate(); e != nil {
		return Result{}, e
	}
	at := now.UnixMilli()
	out := Result{Policy: req.Policy, At: at, ExpiresAt: at + PreviewLifetime.Milliseconds(), Ready: true, Rows: make([]Row, 0, len(req.Members))}
	maxQuota, maxPace, maxCost := 0.0, 0.0, 0.0
	for _, m := range req.Members {
		s, ok := samples[m.NodeID]
		row := Row{NodeID: m.NodeID, Name: s.Name, CapacityMbps: m.CapacityMbps, QuotaAt: s.QuotaAt, MetricAt: s.MetricAt}
		switch {
		case !ok || !s.Available:
			row.Problem = "节点不可用或不支持本地 Agent"
		case s.QuotaAt <= 0 || s.QuotaAt > at || at-s.QuotaAt > MaxQuotaAge.Milliseconds():
			row.Problem = "流量规划缺失或超过24小时，请更新"
		case !finite(s.QuotaGB) || !finite(s.UsedGB) || !finite(s.DaysLeft) || s.QuotaGB <= 0 || s.QuotaGB > 1e12 || s.UsedGB < 0 || s.UsedGB > 1e12 || s.DaysLeft <= 0 || s.DaysLeft > 366:
			row.Problem = "流量配额、用量或重置周期不完整"
		case s.MetricAt <= 0 || s.MetricAt > at || at-s.MetricAt > MaxMetricAge.Milliseconds():
			row.Problem = "监控数据缺失或超过120秒"
		case !finite(s.CPU) || !finite(s.Memory) || s.CPU < 0 || s.CPU > 100 || s.Memory < 0 || s.Memory > 100 || s.NetIn < 0 || s.NetOut < 0:
			row.Problem = "监控数值异常"
		default:
			row.CPU, row.Memory = s.CPU, s.Memory
			row.RemainingGB = math.Max(0, s.QuotaGB-s.UsedGB)
			row.DaysLeft = s.DaysLeft - float64(at-s.QuotaAt)/float64((24*time.Hour).Milliseconds())
			row.HeadroomMbps = math.Max(0, m.CapacityMbps-math.Max(float64(s.NetIn), float64(s.NetOut))*8/1e6)
			if s.CostKnown && finite(s.ExtraGB) && finite(s.ExtraCost) && s.ExtraGB > 0 && s.ExtraCost >= 0 && s.ExtraCost <= 1e12 && s.ExtraGB >= 0.000001 {
				v := s.ExtraCost / s.ExtraGB
				row.ExtraCostPerGB = &v
			}
			switch {
			case row.RemainingGB <= 0:
				row.Problem = "配额已耗尽，请人工处理"
			case row.DaysLeft <= 0:
				row.DaysLeft = 0
				row.Problem = "已到重置时间，请更新配额"
			case row.HeadroomMbps <= 0:
				row.Problem = "当前网卡速率已达录入带宽"
			case s.CPU >= 95 || s.Memory >= 95:
				row.Problem = "资源使用率达到95%，请先排查"
			case req.Policy == Balanced && row.ExtraCostPerGB == nil:
				row.Problem = "综合成本策略需要额外流量包价格"
			}
		}
		if row.Problem != "" {
			out.Ready = false
		} else {
			maxQuota = math.Max(maxQuota, row.RemainingGB)
			maxPace = math.Max(maxPace, row.RemainingGB/math.Max(row.DaysLeft, 1.0/24))
			if row.ExtraCostPerGB != nil {
				maxCost = math.Max(maxCost, *row.ExtraCostPerGB)
			}
		}
		out.Rows = append(out.Rows, row)
	}
	if !out.Ready {
		return out, nil
	}
	scores := make([]float64, len(out.Rows))
	largest := 0.0
	for i, row := range out.Rows {
		quotaFactor := row.RemainingGB / maxQuota
		if req.Policy == Reset {
			quotaFactor = (row.RemainingGB / math.Max(row.DaysLeft, 1.0/24)) / maxPace
		}
		// Available rate, provider quota and host headroom all influence the score.
		// Balanced adds a bounded marginal-cost discount (at most 2x); this is a
		// heuristic, not a guaranteed cheapest purchasing plan.
		score := row.HeadroomMbps * quotaFactor * (1 - math.Max(row.CPU, row.Memory)/100)
		if req.Policy == Balanced && maxCost > 0 {
			score /= 1 + *row.ExtraCostPerGB/maxCost
		}
		scores[i] = score
		largest = math.Max(largest, score)
	}
	if largest <= 0 || !finite(largest) {
		out.Ready = false
		return out, nil
	}
	sum := 0
	for i, score := range scores {
		w := int(math.Round(1000 * score / largest))
		if w < 1 {
			w = 1
		}
		out.Rows[i].Weight = w
		sum += w
	}
	for i := range out.Rows {
		out.Rows[i].Share = float64(out.Rows[i].Weight) / float64(sum)
	}
	return out, nil
}
