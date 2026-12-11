package assetplan

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

type request struct {
	NodeID int64 `json:"nodeId"`
	Plan   *Plan `json:"plan,omitempty"`
}
type envelope struct {
	Code int     `json:"code"`
	Msg  string  `json:"msg"`
	TS   int64   `json:"ts"`
	Data *Result `json:"data,omitempty"`
}

// HTTP preserves FLVX's application-level response codes. The caller must
// provide an authenticated administrator predicate (after JWT middleware).
func (s Service) HTTP(save bool, admin func(*http.Request) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		reply := func(code int, msg string, data *Result) {
			_ = json.NewEncoder(w).Encode(envelope{code, msg, time.Now().UnixMilli(), data})
		}
		if admin == nil || !admin(r) {
			reply(403, "仅管理员可操作", nil)
			return
		}
		if r.Method != http.MethodPost {
			reply(-1, "请求失败", nil)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
		defer r.Body.Close()
		var req request
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF || req.NodeID <= 0 || (save != (req.Plan != nil)) {
			reply(-1, "请求参数错误", nil)
			return
		}
		var result Result
		var err error
		if save {
			result, err = s.Save(req.NodeID, *req.Plan)
		} else {
			result, err = s.Get(req.NodeID)
		}
		if errors.Is(err, ErrInvalid) || errors.Is(err, ErrNodeMissing) {
			reply(-1, err.Error(), nil)
			return
		}
		if err != nil {
			reply(-2, "资产配置读写失败", nil)
			return
		}
		reply(0, "操作成功", &result)
	}
}
