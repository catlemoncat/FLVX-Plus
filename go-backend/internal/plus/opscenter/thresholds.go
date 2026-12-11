package opscenter

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const ThresholdsKey = "plus_alert_thresholds_v1"

type AlertThresholds struct {
	CPU      int `json:"cpu"`
	Memory   int `json:"memory"`
	Disk     int `json:"disk"`
	Critical int `json:"critical"`
}

func DefaultThresholds() AlertThresholds { return AlertThresholds{85, 85, 90, 95} }
func (v AlertThresholds) Valid() bool {
	return v.CPU >= 1 && v.Memory >= 1 && v.Disk >= 1 && v.Critical <= 100 && v.Critical >= v.CPU && v.Critical >= v.Memory && v.Critical >= v.Disk
}
func ParseThresholds(raw string) (AlertThresholds, error) {
	if raw == "" {
		return DefaultThresholds(), nil
	}
	var v AlertThresholds
	if len(raw) > 1024 {
		return v, errors.New("alert thresholds too large")
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return v, err
	}
	var extra interface{}
	if d.Decode(&extra) != io.EOF || !v.Valid() {
		return v, errors.New("invalid alert thresholds")
	}
	return v, nil
}

const NodeThresholdsKey = "plus_node_thresholds_v1"

type NodeThresholds map[string]AlertThresholds

func NodeRuleKey(id, created int64) string { return fmt.Sprintf("%d:%d", id, created) }
func (v NodeThresholds) Valid() bool {
	if len(v) > 512 {
		return false
	}
	for k, r := range v {
		var id, created int64
		if _, e := fmt.Sscanf(k, "%d:%d", &id, &created); e != nil || id <= 0 || created <= 0 || NodeRuleKey(id, created) != k || !r.Valid() {
			return false
		}
	}
	return true
}
func ParseNodeThresholds(raw string) (NodeThresholds, error) {
	v := NodeThresholds{}
	if raw == "" {
		return v, nil
	}
	if len(raw) > 128*1024 {
		return nil, errors.New("node thresholds too large")
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil || d.Decode(new(any)) != io.EOF || v == nil || !v.Valid() {
		return nil, errors.New("invalid node thresholds")
	}
	return v, nil
}
func (v NodeThresholds) For(n NodeSample, fallback AlertThresholds) AlertThresholds {
	if r, ok := v[NodeRuleKey(n.NodeID, n.CreatedAt)]; ok {
		return r
	}
	return fallback
}
