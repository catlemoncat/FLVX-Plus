package loginshield

import (
	"net/http"
	"time"
)

// ProtectHTTP protects a login endpoint using the transport peer budget. The
// response callback preserves the caller's established API response format.
func (g *Guard) ProtectHTTP(next http.HandlerFunc, maxBody int64, limited func(http.ResponseWriter, time.Duration)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodPost {
			if ok, wait := g.AllowPeer(r.RemoteAddr, time.Now()); !ok {
				limited(w, wait)
				return
			}
			if maxBody > 0 {
				r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			}
		}
		next(w, r)
	}
}
