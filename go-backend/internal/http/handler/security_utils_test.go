package handler

import (
	"strings"
	"testing"
)

// Found in the RC17 end-to-end run: a normal user could forward to 0.0.0.0
// (local host on Linux), 169.254.169.254 (cloud metadata), [::], link-local,
// CGNAT and multicast targets because only loopback/RFC1918 were blocked.
func TestIsSafeRemoteAddrRejectsLocalAndReservedTargets(t *testing.T) {
	for _, addr := range []string{
		"127.0.0.1:22", "10.0.0.5:22", "172.16.0.1:80", "192.168.1.1:80",
		"0.0.0.0:22", "0.1.2.3:22", "169.254.169.254:80", "100.64.0.1:80",
		"224.0.0.1:80", "255.255.255.255:9",
		"[::]:22", "[::1]:22", "[fe80::1]:22", "[fc00::1]:22", "[ff02::1]:22",
		"[::ffff:127.0.0.1]:22", "[::ffff:169.254.169.254]:80",
		"169.254.169.254", "[::1]",
		"198.51.100.7:443\n127.0.0.1:22",
	} {
		t.Run(addr, func(t *testing.T) {
			err := IsSafeRemoteAddr(addr)
			if err == nil {
				t.Fatalf("expected %q to be rejected", addr)
			}
			if !strings.Contains(err.Error(), "内部") {
				t.Fatalf("expected a localized internal-network message, got %q", err)
			}
		})
	}
}

func TestIsSafeRemoteAddrAllowsPublicTargets(t *testing.T) {
	for _, addr := range []string{
		"198.51.100.7:443", "203.0.113.10:80", "8.8.8.8:53", "[2001:4860:4860::8888]:53",
		"198.51.100.7:443,203.0.113.10:443",
	} {
		t.Run(addr, func(t *testing.T) {
			if err := IsSafeRemoteAddr(addr); err != nil {
				t.Fatalf("expected %q to be allowed: %v", addr, err)
			}
		})
	}
}

func TestIssue515IsValidNodeAddressAcceptsBareIPv6(t *testing.T) {
	for _, addr := range []string{
		"2001:db8::1",
		"::1",
		"fe80::1%eth0",
	} {
		t.Run(addr, func(t *testing.T) {
			if err := IsValidNodeAddress(addr); err != nil {
				t.Fatalf("expected bare IPv6 address %q to be accepted: %v", addr, err)
			}
		})
	}
}

func TestIsValidNodeAddressKeepsExistingAddressForms(t *testing.T) {
	for _, addr := range []string{
		"203.0.113.10",
		"node.example.com",
		"node.example.com:6365",
		"[2001:db8::1]:6365",
	} {
		t.Run(addr, func(t *testing.T) {
			if err := IsValidNodeAddress(addr); err != nil {
				t.Fatalf("expected node address %q to be accepted: %v", addr, err)
			}
		})
	}
}

func TestIsValidNodeAddressRejectsURLComponents(t *testing.T) {
	for _, addr := range []string{
		"https://node.example.com",
		"node.example.com/path",
		"node.example.com?transport=tcp",
	} {
		t.Run(addr, func(t *testing.T) {
			if err := IsValidNodeAddress(addr); err == nil {
				t.Fatalf("expected node address %q to be rejected", addr)
			}
		})
	}
}
