// Package assetplan stores manually maintained node cost assumptions, separately
// from forwarding configuration and provider-reported usage.
package assetplan

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const KeyPrefix = "plus_asset_node_"

var ErrNodeMissing = errors.New("本地节点不存在")
var ErrInvalid = errors.New("资产规划参数无效")
var decimal = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,6})?$`)

type Plan struct {
	Monthly   string `json:"monthly"`
	QuotaGB   string `json:"quotaGB"`
	UsedGB    string `json:"usedGB"`
	DaysLeft  string `json:"daysLeft"`
	ExtraGB   string `json:"extraGB"`
	ExtraCost string `json:"extraCost"`
	CycleDays int    `json:"cycleDays"`
}

type Result struct {
	Plan    Plan  `json:"plan"`
	SavedAt int64 `json:"savedAt"`
}
type record struct {
	Identity string `json:"identity"`
	Result
}

func Blank() Plan         { return Plan{CycleDays: 30} }
func Key(id int64) string { return KeyPrefix + strconv.FormatInt(id, 10) }

// Never return the node's registration secret to the client. The identity binds
// a saved record to the specific node, not merely an ID that may be reused.
func Identity(id, created int64, secret string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s", id, created, secret))))
}
func ValidNumber(s string, positive bool) (float64, bool) {
	if s == "" {
		return 0, true
	}
	if len(s) > 24 || !decimal.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) && n >= 0 && n <= 1e12 && (!positive || n > 0)
}
func (p Plan) Normalize() (Plan, error) {
	if p.CycleDays < 1 || p.CycleDays > 366 {
		return p, ErrInvalid
	}
	fields := []struct {
		v        *string
		positive bool
	}{{&p.Monthly, false}, {&p.QuotaGB, true}, {&p.UsedGB, false}, {&p.DaysLeft, false}, {&p.ExtraGB, true}, {&p.ExtraCost, false}}
	for _, f := range fields {
		*f.v = strings.TrimSpace(*f.v)
		n, ok := ValidNumber(*f.v, f.positive)
		if !ok || (f.v == &p.DaysLeft && n > float64(p.CycleDays)) {
			return p, ErrInvalid
		}
	}
	return p, nil
}

type Store interface {
	NodeIdentity(id int64) (string, error)
	Read(key string) (string, error)
	Write(key, value string, now int64) error
}
type Service struct{ Store Store }

func (s Service) Get(id int64) (Result, error) {
	if id <= 0 {
		return Result{}, ErrInvalid
	}
	identity, err := s.Store.NodeIdentity(id)
	if err != nil {
		return Result{}, err
	}
	if identity == "" {
		return Result{}, ErrNodeMissing
	}
	raw, err := s.Store.Read(Key(id))
	if err != nil {
		return Result{}, err
	}
	if raw == "" {
		return Result{Plan: Blank()}, nil
	}
	var r record
	if err = json.Unmarshal([]byte(raw), &r); err != nil {
		return Result{}, err
	}
	if r.Identity != identity {
		return Result{Plan: Blank()}, nil
	}
	if _, err = r.Plan.Normalize(); err != nil {
		return Result{}, err
	}
	return r.Result, nil
}
func (s Service) Save(id int64, p Plan) (Result, error) {
	if id <= 0 {
		return Result{}, ErrInvalid
	}
	p, err := p.Normalize()
	if err != nil {
		return Result{}, err
	}
	identity, err := s.Store.NodeIdentity(id)
	if err != nil {
		return Result{}, err
	}
	if identity == "" {
		return Result{}, ErrNodeMissing
	}
	result := Result{Plan: p, SavedAt: time.Now().UnixMilli()}
	raw, err := json.Marshal(record{Identity: identity, Result: result})
	if err != nil {
		return Result{}, err
	}
	if err = s.Store.Write(Key(id), string(raw), result.SavedAt); err != nil {
		return Result{}, err
	}
	return result, nil
}
