package linepool

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

type request struct {
	NodeID   int64    `json:"nodeId"`
	Revision *int64   `json:"revision,omitempty"`
	Entries  *[]Entry `json:"entries,omitempty"`
}
type envelope struct {
	Code int     `json:"code"`
	Msg  string  `json:"msg"`
	TS   int64   `json:"ts"`
	Data *Result `json:"data,omitempty"`
}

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
		r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
		defer r.Body.Close()
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		var q request
		if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || q.NodeID <= 0 || (save && (q.Entries == nil || q.Revision == nil)) || (!save && (q.Entries != nil || q.Revision != nil)) {
			reply(-1, "请求参数错误", nil)
			return
		}
		var out Result
		var err error
		if save {
			out, err = s.Save(q.NodeID, *q.Revision, *q.Entries)
		} else {
			out, err = s.Get(q.NodeID)
		}
		switch {
		case errors.Is(err, ErrConflict):
			reply(409, err.Error(), nil)
		case errors.Is(err, ErrInvalid) || errors.Is(err, ErrMissing):
			reply(-1, err.Error(), nil)
		case err != nil:
			reply(-2, "专线配置读写失败", nil)
		default:
			reply(0, "操作成功", &out)
		}
	}
}
