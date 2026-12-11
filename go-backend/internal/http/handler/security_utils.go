package handler

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"
)

// DisableSafeRemoteAddrCheckForTesting allows bypassing the safety check during integration tests.
var DisableSafeRemoteAddrCheckForTesting = false

// remoteAddrLookupTimeout bounds the DNS lookup done while validating a
// forward target so a slow or broken resolver cannot stall the request handler.
const remoteAddrLookupTimeout = 3 * time.Second

// IsSafeRemoteAddr checks if a given address is safe to connect to (prevents SSRF/Open Proxy).
// Hostnames are resolved at submission time and rejected when any answer points
// at an internal or reserved network. This lowers, but does not eliminate, the
// DNS-rebinding risk: the agent resolves the name again when it dials, and that
// later answer is not re-checked here.
// Supports multiple addresses separated by commas or newlines (one per line).
func IsSafeRemoteAddr(addr string) error {
	if DisableSafeRemoteAddrCheckForTesting {
		return nil
	}

	for _, part := range splitRemoteParts(addr) {
		if err := checkSingleRemoteAddr(part); err != nil {
			return err
		}
	}
	return nil
}

// splitRemoteParts splits a multi-address string by commas and newlines.
func splitRemoteParts(addr string) []string {
	addr = strings.ReplaceAll(addr, "\n", ",")
	addr = strings.ReplaceAll(addr, "\r", ",")
	parts := strings.Split(addr, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// Ranges that net.IP.IsPrivate/IsLoopback do not cover but that still reach the
// node itself or provider-internal services: "this network" (0.0.0.0/8, which
// Linux routes to the local host), carrier-grade NAT, and limited broadcast.
var internalPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("255.255.255.255/32"),
}

// isInternalIP reports whether ip must never be a target for a non-admin forward.
// Link-local covers 169.254.0.0/16 (cloud metadata) and fe80::/10; unspecified
// covers 0.0.0.0 and ::, which connect to the local host.
func isInternalIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return true
	}
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	a = a.Unmap()
	for _, p := range internalPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// checkSingleRemoteAddr validates a single address. Messages are shown to
// panel users as-is; contract tests match "内部".
func checkSingleRemoteAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		if strings.Contains(err.Error(), "missing port in address") {
			host = addr
		} else {
			return fmt.Errorf("目标地址格式错误：%s", addr)
		}
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")

	// IP literals need no resolver round trip.
	if literal, err := netip.ParseAddr(host); err == nil {
		if isInternalIP(net.IP(literal.AsSlice())) {
			return fmt.Errorf("目标地址 %s 指向内部或保留网络（%s），普通用户不允许转发到该地址", addr, literal.String())
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), remoteAddrLookupTimeout)
	defer cancel()
	ipAddrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ipAddrs) == 0 {
		return fmt.Errorf("无法解析目标地址：%s", addr)
	}

	for _, ipAddr := range ipAddrs {
		if isInternalIP(ipAddr.IP) {
			return fmt.Errorf("目标地址 %s 指向内部或保留网络（%s），普通用户不允许转发到该地址", addr, ipAddr.IP.String())
		}
	}

	return nil
}

// IsValidNodeAddress ensures the address is strictly a host or host:port.
// It explicitly denies schemes (http://, https://), paths (/...), and query params (?).
func IsValidNodeAddress(addr string) error {
	addr = strings.TrimSpace(addr)
	if strings.Contains(addr, "://") {
		return fmt.Errorf("address must not contain scheme (e.g. http://)")
	}
	if strings.ContainsAny(addr, "/?") {
		return fmt.Errorf("address must not contain path or query parameters")
	}
	// A bare IPv6 literal contains multiple colons, so net.SplitHostPort treats
	// it as a malformed host:port pair. Accept IP literals before attempting
	// host:port parsing; netip also handles scoped IPv6 addresses.
	if _, err := netip.ParseAddr(addr); err == nil {
		return nil
	}

	_, _, err := net.SplitHostPort(addr)
	if err != nil {
		if !strings.Contains(err.Error(), "missing port in address") {
			return fmt.Errorf("invalid address format")
		}
	}
	return nil
}
