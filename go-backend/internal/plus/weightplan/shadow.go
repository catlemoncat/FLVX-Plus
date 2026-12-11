package weightplan

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

type ShadowConfig struct {
	Groups []ShadowGroup `json:"groups"`
}
type ShadowGroup struct {
	Name    string  `json:"name"`
	Request Request `json:"request"`
}
type ShadowResult struct {
	Name    string  `json:"name"`
	Result  *Result `json:"result,omitempty"`
	Problem string  `json:"problem,omitempty"`
}
type ShadowView struct {
	Mode   string         `json:"mode"`
	At     int64          `json:"at"`
	Groups []ShadowResult `json:"groups"`
}

func ParseShadow(raw string) (ShadowConfig, error) {
	var c ShadowConfig
	if raw == "" {
		return c, nil
	}
	if len(raw) > 16384 {
		return c, ErrInvalid
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || len(c.Groups) < 1 || len(c.Groups) > 8 {
		return c, ErrInvalid
	}
	seen := map[string]bool{}
	for _, g := range c.Groups {
		if strings.TrimSpace(g.Name) == "" || len(g.Name) > 120 || seen[g.Name] || g.Request.Validate() != nil {
			return c, ErrInvalid
		}
		seen[g.Name] = true
	}
	return c, nil
}

// Observe only: no runtime writer or tunnel update hook is passed to this function.
func Observe(c ShadowConfig, load Loader, now time.Time) ShadowView {
	v := ShadowView{Mode: "observe", At: now.UnixMilli(), Groups: []ShadowResult{}}
	if len(c.Groups) == 0 {
		v.Mode = "off"
		return v
	}
	for _, g := range c.Groups {
		r := ShadowResult{Name: g.Name}
		if load == nil {
			r.Problem = "监控读取不可用"
		} else if s, e := load(g.Request.Members); e != nil {
			r.Problem = "监控读取失败"
		} else if result, e := Recommend(g.Request, s, now); e != nil {
			r.Problem = "推荐失败"
		} else {
			r.Result = &result
		}
		v.Groups = append(v.Groups, r)
	}
	return v
}

var ErrShadowUnsupported = errors.New("automatic live weight updates are not enabled")
