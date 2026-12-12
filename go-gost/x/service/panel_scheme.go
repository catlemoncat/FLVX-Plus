package service

import (
	"fmt"
	"strings"
	"sync"

	"github.com/go-gost/x/internal/util/localconfig"
)

// PanelScheme decides whether the agent talks to the panel over TLS
// (https/wss) or plain (http/ws). One instance is shared by the WebSocket
// reporter and the HTTP traffic reporter so both always use the same family.
//
// Rules:
//   - An address with an explicit scheme (http/https/ws/wss) uses only that
//     family. Nothing is ever tried on the other one.
//   - Without an explicit scheme the first successful connection decides: TLS
//     is tried first, then plain. The winner is pinned in config.json
//     ("scheme") and used exclusively from then on, including after restarts.
//     A pinned TLS scheme is never downgraded to plain.
type PanelScheme struct {
	mu      sync.Mutex
	pinned  string // "https" | "http" | ""
	persist func(scheme string) error
}

const (
	schemeHTTPS = "https"
	schemeHTTP  = "http"
)

// PlainSchemeWarning is logged whenever the agent settles on a plain-text
// scheme for a panel address that did not ask for one explicitly.
const PlainSchemeWarning = "⚠️ 面板地址未启用 TLS，节点密钥将明文传输；如面板支持 HTTPS 请改用 https:// 地址"

var (
	panelSchemeOnce sync.Once
	panelScheme     *PanelScheme
)

// GlobalPanelScheme returns the process-wide resolver that persists its pin
// into the agent's config.json.
func GlobalPanelScheme() *PanelScheme {
	panelSchemeOnce.Do(func() {
		panelScheme = &PanelScheme{persist: persistPanelScheme}
	})
	return panelScheme
}

// persistPanelScheme writes the decided scheme into config.json so the next
// start does not probe again (and can never be downgraded by a failing TLS
// handshake).
var persistPanelScheme = func(scheme string) error {
	return localconfig.Update(localconfig.DefaultPath, map[string]any{"scheme": scheme})
}

// NormalizeHTTPScheme maps any accepted scheme spelling to "https"/"http".
// Unknown or empty input yields "".
func NormalizeHTTPScheme(scheme string) string {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "https", "wss":
		return schemeHTTPS
	case "http", "ws":
		return schemeHTTP
	default:
		return ""
	}
}

// Pinned returns the pinned scheme ("https"/"http") or "".
func (p *PanelScheme) Pinned() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pinned
}

// SetPinned installs a pin loaded from persistent configuration without
// writing it back. Invalid values are ignored.
func (p *PanelScheme) SetPinned(scheme string) {
	if p == nil {
		return
	}
	normalized := NormalizeHTTPScheme(scheme)
	if normalized == "" {
		return
	}
	p.mu.Lock()
	p.pinned = normalized
	p.mu.Unlock()
}

// Candidates returns the HTTP scheme families to try, in order, for an
// address whose explicit scheme is explicitScheme ("" when absent).
func (p *PanelScheme) Candidates(explicitScheme string) []string {
	if explicit := NormalizeHTTPScheme(explicitScheme); explicit != "" {
		return []string{explicit}
	}
	if pinned := p.Pinned(); pinned != "" {
		return []string{pinned}
	}
	return []string{schemeHTTPS, schemeHTTP}
}

// Pin records the scheme family that just produced a successful connection
// to an address without an explicit scheme. It is a no-op when the address
// is explicit or a pin already exists. It reports whether a new pin was made.
func (p *PanelScheme) Pin(explicitScheme string, usedScheme string) bool {
	if p == nil || NormalizeHTTPScheme(explicitScheme) != "" {
		return false
	}
	used := NormalizeHTTPScheme(usedScheme)
	if used == "" {
		return false
	}
	p.mu.Lock()
	if p.pinned != "" {
		p.mu.Unlock()
		return false
	}
	p.pinned = used
	persist := p.persist
	p.mu.Unlock()

	if used == schemeHTTP {
		fmt.Println(PlainSchemeWarning)
	}
	fmt.Printf("📌 已固定面板连接协议为 %s（写入 config.json），后续连接不再切换协议\n", used)
	if persist != nil {
		if err := persist(used); err != nil {
			fmt.Printf("⚠️ 保存面板协议到 config.json 失败: %v\n", err)
		}
	}
	return true
}
