package dnspublish

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

func (s Service) HTTP(apply bool, admin func(*http.Request) bool, protectedName ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		reply := func(code int, msg string, data any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "msg": msg, "data": data, "ts": time.Now().UnixMilli()})
		}
		if admin == nil || !admin(r) {
			reply(403, "仅管理员可操作", nil)
			return
		}
		if r.Method != "POST" {
			reply(-1, "请求方法错误", nil)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
		defer r.Body.Close()
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		var q Request
		if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || (!apply && (q.Confirm != "" || q.Fingerprint != "")) {
			reply(-1, "请求参数错误", nil)
			return
		}
		if apply && len(protectedName) > 0 && protectedName[0] != "" && domain(q.Name) == protectedName[0] {
			reply(-1, "该域名由自动健康检查管理，请先停用自动模式", nil)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		var p Plan
		var e error
		if apply {
			p, e = s.Apply(ctx, q)
		} else {
			p, e = s.Preview(ctx, q)
		}
		if e != nil {
			reply(-1, e.Error(), p)
			return
		}
		reply(0, "操作成功", p)
	}
}
