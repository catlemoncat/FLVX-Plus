package weightplan

import (
	"encoding/json"
	"io"
	"net/http"
	"time"
)

type Loader func([]Member) (map[int64]Sample, error)

// HTTP has no write method or deployment operation. Caller wraps JWT as usual.
func HTTP(load Loader, admin func(*http.Request) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		reply := func(code int, msg string, data *Result) {
			_ = json.NewEncoder(w).Encode(struct {
				Code int     `json:"code"`
				Msg  string  `json:"msg"`
				TS   int64   `json:"ts"`
				Data *Result `json:"data,omitempty"`
			}{code, msg, time.Now().UnixMilli(), data})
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
		var req Request
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF || req.Validate() != nil {
			reply(-1, ErrInvalid.Error(), nil)
			return
		}
		samples, err := load(req.Members)
		if err != nil {
			reply(-2, "读取节点规划或监控失败", nil)
			return
		}
		out, err := Recommend(req, samples, time.Now())
		if err != nil {
			reply(-1, ErrInvalid.Error(), nil)
			return
		}
		reply(0, "操作成功", &out)
	}
}
