package handler

import (
	"os"
	"regexp"
	"strings"
)

// FLVX Plus distributes its own releases. Every download the panel hands to a
// node or performs itself (agent binaries, install.sh, compose files) comes
// from the repository below, never from the upstream project, so a deployment
// only ever runs code published by whoever operates this fork.
//
// The repository and the optional download proxy are configurable at runtime:
//
//	FLVX_GITHUB_REPO           owner/name of the release repository
//	FLVX_GITHUB_PROXY_URL      default proxy prefix, e.g. https://mirror.example.com
//	FLVX_GITHUB_PROXY_ENABLED  "true" to turn the proxy on by default
//
// The database settings github_proxy_enabled / github_proxy_url (系统设置 →
// GitHub 加速) override the environment defaults. The proxy is OFF unless the
// operator turns it on: nodes must not depend on a third-party mirror.
const (
	releaseRepoEnv         = "FLVX_GITHUB_REPO"
	releaseProxyURLEnv     = "FLVX_GITHUB_PROXY_URL"
	releaseProxyEnabledEnv = "FLVX_GITHUB_PROXY_ENABLED"

	defaultGithubRepo = "catlemoncat/FLVX-Plus"
	githubAPIBase     = "https://api.github.com"
	githubHTMLBase    = "https://github.com"
)

var githubRepoPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]{0,99})/[A-Za-z0-9._-]{1,100}$`)

// githubRepo returns the owner/name of the release repository.
func githubRepo() string {
	if v := strings.Trim(strings.TrimSpace(os.Getenv(releaseRepoEnv)), "/"); v != "" && githubRepoPattern.MatchString(v) {
		return v
	}
	return defaultGithubRepo
}

// normalizeGithubProxyURL turns "mirror.example.com/" into
// "https://mirror.example.com". An empty result means "no proxy".
func normalizeGithubProxyURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + raw
	}
	return strings.TrimRight(raw, "/")
}

func defaultGithubProxyConfig() (enabled bool, proxyURL string) {
	proxyURL = normalizeGithubProxyURL(os.Getenv(releaseProxyURLEnv))
	switch strings.ToLower(strings.TrimSpace(os.Getenv(releaseProxyEnabledEnv))) {
	case "1", "true", "yes", "on":
		enabled = proxyURL != ""
	}
	return enabled, proxyURL
}
