package loginshield

import (
	"net"
	"net/http"
	"strings"
	"time"
)

// ProtectHTTP protects a login endpoint using the client peer budget. The
// response callback preserves the caller's established API response format.
// GET endpoints (the subscription API) apply their own account budget inside
// the handler, so only the body limit and cache header are applied here.
func (g *Guard) ProtectHTTP(next http.HandlerFunc, maxBody int64, limited func(http.ResponseWriter, time.Duration)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodPost {
			if ok, wait := g.AllowPeer(ClientAddr(r), time.Now()); !ok {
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

// ClientAddr returns the address the budget should be keyed on. When the
// transport peer is a loopback, private or link-local address the request came
// through the bundled nginx (or another reverse proxy on the same host or LAN)
// and every client shares that peer, so the proxy's X-Real-IP identifies the
// real client. Only X-Real-IP is used: nginx overwrites it with $remote_addr,
// whereas X-Forwarded-For is appended to whatever the client sent and a direct
// client could use it to reset its own budget. The header is ignored entirely
// when the peer is a public address.
func ClientAddr(r *http.Request) string {
	if r == nil {
		return ""
	}
	peer := Peer(r.RemoteAddr)
	ip := net.ParseIP(peer)
	if ip == nil || !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()) {
		return r.RemoteAddr
	}
	if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
		if parsed := net.ParseIP(strings.Trim(v, "[]")); parsed != nil {
			return parsed.String()
		}
	}
	return r.RemoteAddr
}
