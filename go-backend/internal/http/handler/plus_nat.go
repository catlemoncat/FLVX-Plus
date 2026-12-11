package handler

import "errors"

// Only explicit mappings on local Agent tunnels are supported. The provider must
// already have configured the mapping; this code does not mutate firewall/NAT.
func validateNATRequest(req map[string]interface{}) error {
	for _, n := range asMapSlice(req["inNodeId"]) {
		if natFromItem(n).Enabled() {
			return errors.New("入口不支持 NAT 专线端点")
		}
	}
	groups := [][]map[string]interface{}{asMapSlice(req["outNodeId"])}
	for _, raw := range asAnySlice(req["chainNodes"]) {
		groups = append(groups, asMapSlice(raw))
	}
	for _, g := range groups {
		for _, n := range g {
			c := natFromItem(n)
			if !c.Enabled() {
				continue
			}
			if asInt(req["type"], 1) != 2 {
				return errors.New("NAT 专线仅支持隧道转发")
			}
			if err := c.Validate(asString(n["connectIp"]), asInt(n["port"], 0)); err != nil {
				return err
			}
		}
	}
	return nil
}
func validateNATRuntime(state *tunnelCreateState) error {
	if state == nil {
		return errors.New("隧道状态为空")
	}
	for _, n := range state.InNodes {
		if n.NAT.Enabled() {
			return errors.New("入口不支持 NAT 专线端点")
		}
	}
	active := false
	groups := append(append([][]tunnelRuntimeNode{}, state.ChainHops...), state.OutNodes)
	for _, g := range groups {
		for _, n := range g {
			if !n.NAT.Enabled() {
				continue
			}
			active = true
			if err := n.NAT.Validate(n.ConnectIP, n.Port); err != nil {
				return err
			}
			if node := state.Nodes[n.NodeID]; node == nil {
				return errors.New("节点不存在")
			} else if err := validateLocalNodePort(node, n.Port); err != nil {
				return err
			}
		}
	}
	if active {
		if state.Type != 2 {
			return errors.New("NAT 专线仅支持隧道转发")
		}
		for _, n := range state.Nodes {
			if n == nil || n.IsRemote == 1 || isNftablesForwardMode(n.ForwardMode) {
				return errors.New("NAT 专线暂仅支持本地 Agent 隧道，不支持远程共享或 nftables")
			}
		}
	}
	return nil
}

// Older clients must not accidentally erase a provisioned mapping on a retained node.
// Clearing all three fields explicitly is the opt-in removal operation.
func protectNATUpdate(req map[string]interface{}, old []chainNodeRecord) error {
	groups := [][]map[string]interface{}{asMapSlice(req["outNodeId"])}
	for _, raw := range asAnySlice(req["chainNodes"]) {
		groups = append(groups, asMapSlice(raw))
	}
	for _, r := range old {
		if !r.NAT.Enabled() {
			continue
		}
		for _, g := range groups {
			for _, n := range g {
				if asInt64(n["nodeId"], 0) != r.NodeID {
					continue
				}
				_, hasIP := n["dialIp"]
				_, hasPort := n["dialPort"]
				_, hasListen := n["listenIp"]
				if !hasIP || !hasPort || !hasListen {
					return errors.New("现有 NAT 专线配置缺少更新字段，请使用新版面板编辑")
				}
			}
		}
	}
	return nil
}
