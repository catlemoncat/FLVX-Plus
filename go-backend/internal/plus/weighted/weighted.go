// Package weighted encodes opt-in destination weights in the existing forward
// strategy field. Legacy strategies pass through unchanged.
package weighted

import (
	"fmt"
	"strconv"
	"strings"
)

const Prefix = "weighted:"

func IsWeighted(strategy string) bool { return strings.HasPrefix(strings.TrimSpace(strategy), Prefix) }

// Parse checks the database column limit and positional correspondence with
// the ordered target list. Positive weights match GOST's native random selector.
func Parse(strategy string, count int) ([]int, error) {
	strategy = strings.TrimSpace(strategy)
	if !IsWeighted(strategy) {
		return nil, nil
	}
	if len(strategy) > 100 || count < 2 {
		return nil, fmt.Errorf("加权策略需要至少两个目标，且策略长度不能超过100字符")
	}
	parts := strings.Split(strings.TrimPrefix(strategy, Prefix), ",")
	if len(parts) != count {
		return nil, fmt.Errorf("权重数量必须与目标地址数量相同")
	}
	weights := make([]int, count)
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || strings.Trim(part, "0123456789") != "" {
			return nil, fmt.Errorf("第%d个权重必须是1至1000的整数", i+1)
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 1 || n > 1000 {
			return nil, fmt.Errorf("第%d个权重必须是1至1000的整数", i+1)
		}
		weights[i] = n
	}
	return weights, nil
}

// Apply writes the native GOST metadata, without replicating targets or changing
// addresses. Callers validate before persisting or deploying a rule.
func Apply(strategy string, nodes []map[string]interface{}) (string, error) {
	weights, err := Parse(strategy, len(nodes))
	if err != nil {
		return "", err
	}
	if weights == nil {
		return strategy, nil
	}
	for i, node := range nodes {
		md, _ := node["metadata"].(map[string]interface{})
		if md == nil {
			md = map[string]interface{}{}
		}
		md["weight"] = weights[i]
		node["metadata"] = md
	}
	return "rand", nil
}

// Hop weights use a short per-member encoding compatible with the existing
// chain_tunnel.strategy varchar(10) column. Membership changes preserve weights
// by node ID rather than position. A group is either entirely weighted or legacy.
const HopPrefix = "w:"

func IsHopWeight(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), HopPrefix) }
func HopWeights(strategies []string) ([]int, error) {
	active := false
	for _, s := range strategies {
		if IsHopWeight(s) {
			active = true
		}
	}
	if !active {
		return nil, nil
	}
	out := make([]int, len(strategies))
	for i, s := range strategies {
		s = strings.TrimSpace(s)
		if !IsHopWeight(s) {
			return nil, fmt.Errorf("同一跳所有节点必须使用相同类型的加权策略")
		}
		part := strings.TrimPrefix(s, HopPrefix)
		if len(s) > 10 || part == "" || strings.Trim(part, "0123456789") != "" {
			return nil, fmt.Errorf("节点权重必须是1至1000的整数")
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 1 || n > 1000 {
			return nil, fmt.Errorf("节点权重必须是1至1000的整数")
		}
		out[i] = n
	}
	return out, nil
}
