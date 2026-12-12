package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlusAgentArtifactPattern(t *testing.T) {
	for _, ok := range []string{"install.sh", "VERSION", "gost-amd64", "gost-arm64.sha256", "gost-mips64le"} {
		if !plusAgentArtifactPattern.MatchString(ok) {
			t.Fatalf("%q should be served", ok)
		}
	}
	for _, bad := range []string{"", "../VERSION", "gost-", "gost-AMD64", "gost-amd64.sha512", "config.json", "install.sh/x", "gost-amd64/..", "VERSION.bak"} {
		if plusAgentArtifactPattern.MatchString(bad) {
			t.Fatalf("%q must not be served", bad)
		}
	}
}

func TestPublicAgentArtifactServesOnlyWhitelistedFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "VERSION"), []byte("plus-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gost-amd64"), []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(plusAgentDirEnv, dir)
	h := &Handler{}

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.publicAgentArtifact(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	if rec := get(plusAgentPublicPath + "gost-amd64"); rec.Code != http.StatusOK || rec.Body.String() != "binary" || rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("binary: code=%d body=%q type=%q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
	}
	if rec := get(plusAgentPublicPath + "VERSION"); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "plus-1" {
		t.Fatalf("VERSION: code=%d body=%q", rec.Code, rec.Body.String())
	}
	for _, denied := range []string{plusAgentPublicPath + "secret.txt", plusAgentPublicPath + "gost-arm64", plusAgentPublicPath + "../VERSION", plusAgentPublicPath} {
		if rec := get(denied); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: expected 404, got %d", denied, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.publicAgentArtifact(rec, httptest.NewRequest(http.MethodPost, plusAgentPublicPath+"VERSION", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST must be refused, got %d", rec.Code)
	}

	t.Setenv(plusAgentDirEnv, "")
	if rec := get(plusAgentPublicPath + "VERSION"); rec.Code != http.StatusNotFound {
		t.Fatalf("unconfigured dir must 404, got %d", rec.Code)
	}
}

func TestPlusAgentReleaseVersionRejectsUnsafeValues(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(plusAgentDirEnv, dir)
	t.Setenv(plusAgentVersionEnv, "")
	if v := plusAgentReleaseVersion(); v != "" {
		t.Fatalf("missing VERSION must yield empty, got %q", v)
	}
	_ = os.WriteFile(filepath.Join(dir, "VERSION"), []byte("v1; rm -rf /\n"), 0o644)
	if v := plusAgentReleaseVersion(); v != "" {
		t.Fatalf("shell metacharacters must be rejected, got %q", v)
	}
	_ = os.WriteFile(filepath.Join(dir, "VERSION"), []byte("  2.4.0-plus.1 \n"), 0o644)
	if v := plusAgentReleaseVersion(); v != "2.4.0-plus.1" {
		t.Fatalf("unexpected version %q", v)
	}
	if items := plusAgentReleaseItems("dev"); len(items) != 1 || items[0].Version != "2.4.0-plus.1" || !items[0].Prerelease {
		t.Fatalf("unexpected release items: %+v", items)
	}
}

func TestPlusAgentInstallCommandPointsAtPanel(t *testing.T) {
	cmd := plusAgentInstallCommand("https://panel.example.com/", "2.4.0", "panel.example.com:443", "s3cret")
	for _, want := range []string{
		"curl -fsSL https://panel.example.com/api/v1/public/agent/install.sh -o ./install.sh && { head -c 2 ./install.sh | grep -q '^#!' || { echo '" + plusAgentNotScriptMessage + "' >&2; head -c 200 ./install.sh >&2; echo >&2; false; }; } && chmod +x ./install.sh",
		"PROXY_ENABLED=false",
		"DOWNLOAD_BASE_URL=https://panel.example.com/api/v1/public/agent",
		"VERSION=2.4.0",
		"./install.sh -a panel.example.com:443 -s s3cret",
	} {
		if !strings.Contains(cmd, want) {
			t.Fatalf("install command missing %q: %s", want, cmd)
		}
	}
	if strings.Contains(cmd, "github.com") || strings.Contains(cmd, "hostcentral") {
		t.Fatalf("self-hosted command must not reference upstream sources: %s", cmd)
	}
}

func TestPlusAgentBaseURLFromEnv(t *testing.T) {
	t.Setenv(plusAgentBaseURLEnv, "https://panel.example.com/")
	h := &Handler{}
	base, err := h.plusAgentBaseURL()
	if err != nil || base != "https://panel.example.com" {
		t.Fatalf("base=%q err=%v", base, err)
	}
	t.Setenv(plusAgentBaseURLEnv, "panel.example.com")
	if _, err := h.plusAgentBaseURL(); err == nil {
		t.Fatal("scheme-less base URL must be rejected")
	}
}

func TestResolveAgentUpgradeTargetSelfHosted(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(plusAgentDirEnv, dir)
	t.Setenv(plusAgentBaseURLEnv, "http://10.0.0.1:18080")
	h := &Handler{}
	if _, err := h.resolveAgentUpgradeTarget("stable", ""); err == nil {
		t.Fatal("unpublished artifacts must be reported")
	}
	_ = os.WriteFile(filepath.Join(dir, "VERSION"), []byte("plus-7"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "gost-amd64.sha256"), []byte("ABCDEF0123456789abcdef0123456789abcdef0123456789abcdef0123456789  gost-amd64\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "gost-arm64.sha256"), []byte("not a checksum"), 0o644)

	target, err := h.resolveAgentUpgradeTarget("stable", "")
	if err != nil {
		t.Fatal(err)
	}
	if target.Version != "plus-7" || target.DownloadURL != "http://10.0.0.1:18080/api/v1/public/agent/gost-{ARCH}" || target.ChecksumURL != "http://10.0.0.1:18080/api/v1/public/agent/gost-{ARCH}.sha256" {
		t.Fatalf("unexpected target: %+v", target)
	}
	if target.Checksums["amd64"] != "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789" {
		t.Fatalf("expected normalized amd64 checksum, got %+v", target.Checksums)
	}
	if _, ok := target.Checksums["arm64"]; ok {
		t.Fatal("malformed checksum file must be ignored")
	}
	payload := target.commandPayload()
	if payload["checksums"] == nil || payload["downloadUrl"] != target.DownloadURL {
		t.Fatalf("unexpected payload: %+v", payload)
	}
	if _, err := h.resolveAgentUpgradeTarget("stable", "other"); err == nil {
		t.Fatal("foreign version must be refused on a self-hosted instance")
	}
}

func TestNormalizeChecksumRecord(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	for _, ok := range []string{digest, digest + "  gost-amd64", digest + " *gost-amd64", " " + strings.ToUpper(digest) + "\n"} {
		if got, valid := normalizeChecksumRecord(ok); !valid || got != digest {
			t.Fatalf("%q: valid=%v got=%q", ok, valid, got)
		}
	}
	for _, bad := range []string{"", digest[:63], digest + "x", digest + "\n" + digest, digest + " gost", "zz" + digest[2:]} {
		if _, valid := normalizeChecksumRecord(bad); valid {
			t.Fatalf("%q must be rejected", bad)
		}
	}
}
