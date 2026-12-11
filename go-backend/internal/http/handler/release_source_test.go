package handler

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestGithubRepoDefaultsToOwnProject(t *testing.T) {
	t.Setenv(releaseRepoEnv, "")
	if got := githubRepo(); got != "catlemoncat/FLVX-Plus" {
		t.Fatalf("default repo = %q", got)
	}
	if strings.Contains(strings.ToLower(githubRepo()), "sagit") {
		t.Fatal("release source must not point at the upstream project")
	}
	t.Setenv(releaseRepoEnv, "someone/Fork")
	if got := githubRepo(); got != "someone/Fork" {
		t.Fatalf("env repo = %q", got)
	}
	t.Setenv(releaseRepoEnv, "../evil")
	if got := githubRepo(); got != "catlemoncat/FLVX-Plus" {
		t.Fatalf("invalid env repo must fall back, got %q", got)
	}
}

func TestGithubProxyDisabledByDefault(t *testing.T) {
	t.Setenv(releaseProxyURLEnv, "")
	t.Setenv(releaseProxyEnabledEnv, "")
	h := &Handler{}
	enabled, proxyURL := h.getGithubProxyConfig()
	if enabled || proxyURL != "" {
		t.Fatalf("proxy must be off by default, got enabled=%v url=%q", enabled, proxyURL)
	}
	if got := h.buildGithubDownloadURL("1.0.0", "gost-amd64"); got != "https://github.com/catlemoncat/FLVX-Plus/releases/download/1.0.0/gost-amd64" {
		t.Fatalf("direct URL = %q", got)
	}
	// Enabled without an address is still direct.
	t.Setenv(releaseProxyEnabledEnv, "true")
	if enabled, _ := h.getGithubProxyConfig(); enabled {
		t.Fatal("proxy without an address must count as disabled")
	}
	t.Setenv(releaseProxyURLEnv, "mirror.example.com/")
	enabled, proxyURL = h.getGithubProxyConfig()
	if !enabled || proxyURL != "https://mirror.example.com" {
		t.Fatalf("env proxy = %v %q", enabled, proxyURL)
	}
	if got := h.buildGithubDownloadURL("1.0.0", "gost-amd64"); !strings.HasPrefix(got, "https://mirror.example.com/https://github.com/catlemoncat/FLVX-Plus/") {
		t.Fatalf("proxied URL = %q", got)
	}
}

func TestPanelAddressScheme(t *testing.T) {
	cases := map[[2]string]string{
		{"https://panel.example.com", "panel.example.com"}:           "https",
		{"https://panel.example.com:8443", "panel.example.com:8443"}: "https",
		{"http://panel.example.com:443", "panel.example.com:443"}:    "http",
		{"panel.example.com:443", "panel.example.com:443"}:           "https",
		{"1.2.3.4:6365", "1.2.3.4:6365"}:                             "http",
		{"panel.example.com", "panel.example.com"}:                   "http",
	}
	for in, want := range cases {
		if got := panelAddressScheme(in[0], in[1]); got != want {
			t.Errorf("panelAddressScheme(%q,%q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestResolveAgentUpgradeTargetRefusesWithoutGithubChecksums(t *testing.T) {
	t.Setenv(plusAgentDirEnv, "")
	t.Setenv(plusAgentVersionEnv, "")
	orig := githubChecksumFetcher
	defer func() { githubChecksumFetcher = orig }()
	githubChecksumFetcher = func(*http.Client, string) (string, error) { return "", errors.New("offline") }
	h := &Handler{}
	if _, err := h.resolveAgentUpgradeTarget("stable", "1.2.3"); err == nil || !strings.Contains(err.Error(), "校验值") {
		t.Fatalf("expected checksum refusal, got %v", err)
	}
	if _, err := h.resolveAgentUpgradeTarget("stable", "../x"); err == nil || !strings.Contains(err.Error(), "版本号") {
		t.Fatalf("expected version validation, got %v", err)
	}
	githubChecksumFetcher = func(_ *http.Client, url string) (string, error) {
		if strings.Contains(url, "catlemoncat/FLVX-Plus/releases/download/1.2.3/gost-") {
			return "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789", nil
		}
		return "", errors.New("unexpected url " + url)
	}
	target, err := h.resolveAgentUpgradeTarget("stable", "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if len(target.Checksums) != len(plusAgentChecksumArches) {
		t.Fatalf("checksums = %+v", target.Checksums)
	}
}
