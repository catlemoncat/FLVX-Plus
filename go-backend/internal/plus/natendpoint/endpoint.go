// Package natendpoint separates a provisioned external mapping from its local listener.
// It does not create NAT rules on the provider's network.
package natendpoint

import (
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

type Config struct {
	DialIP   string
	DialPort int
	ListenIP string
}

func (c Config) Enabled() bool { return c.DialIP != "" || c.DialPort != 0 || c.ListenIP != "" }
func validIP(s string) bool {
	a, err := netip.ParseAddr(s)
	return err == nil && a.Zone() == "" && a.IsGlobalUnicast() && !a.IsLoopback() && !a.IsLinkLocalUnicast() && !a.Is4In6()
}
func (c Config) Validate(legacyIP string, port int) error {
	if !c.Enabled() {
		return nil
	}
	if strings.TrimSpace(legacyIP) != "" {
		return errors.New("NAT 专线不能同时设置旧版连接 IP")
	}
	if !validIP(c.DialIP) || !validIP(c.ListenIP) || c.DialPort < 1 || c.DialPort > 65535 || port < 1 || port > 65535 {
		return errors.New("NAT 专线必须填写有效拨号 IP、外部端口、监听 IP 和内部端口")
	}
	return nil
}
func (c Config) Host(legacy string) string {
	if c.Enabled() {
		return c.DialIP
	}
	return legacy
}
func (c Config) Port(legacy int) int {
	if c.Enabled() {
		return c.DialPort
	}
	return legacy
}
func (c Config) Listener(legacy, fallback string) string {
	if c.Enabled() {
		return c.ListenIP
	}
	if strings.TrimSpace(legacy) != "" {
		return strings.TrimSpace(legacy)
	}
	return fallback
}

// Join correctly brackets IPv6 even when an appended numeric port forms a valid IPv6 literal.
func Join(host string, port int) string {
	return net.JoinHostPort(strings.Trim(strings.TrimSpace(host), "[]"), strconv.Itoa(port))
}
