package handler

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go-backend/internal/http/response"
)

// Self-hosted agent distribution for dedicated FLVX Plus instances.
//
// Upstream FLVX hands every node an install command that downloads install.sh
// and the gost-<arch> binary from the upstream GitHub release, by default
// through a third-party mirror, and node upgrades fetch the binary and its
// checksum through that same mirror. A dedicated Plus instance must not depend
// on either. When FLVX_PLUS_AGENT_DIR points at a directory produced by
// `release/manage.sh agent` (install.sh, VERSION, gost-<arch>,
// gost-<arch>.sha256) the panel serves those files itself at
// /api/v1/public/agent/<name> and the install / upgrade commands point there.
//
// For panels that still use GitHub releases, the checksum is fetched by the
// panel directly from github.com and handed to the agent inline, so a mirror
// that serves the binary can no longer also serve a matching forged checksum.

const (
	plusAgentDirEnv     = "FLVX_PLUS_AGENT_DIR"
	plusAgentBaseURLEnv = "FLVX_PLUS_AGENT_BASE_URL"
	plusAgentVersionEnv = "FLVX_PLUS_AGENT_VERSION"
	plusAgentPublicPath = "/api/v1/public/agent/"
	plusAgentVersionMax = 64
)

var (
	plusAgentArtifactPattern = regexp.MustCompile(`^(install\.sh|VERSION|gost-[a-z0-9]{1,16}(\.sha256)?)$`)
	plusAgentArchPattern     = regexp.MustCompile(`^gost-([a-z0-9]{1,16})\.sha256$`)
	plusAgentChecksumArches  = []string{"amd64", "arm64"}
	sha256HexPattern         = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

func plusAgentReleaseDir() string {
	return strings.TrimSpace(os.Getenv(plusAgentDirEnv))
}

// plusAgentReleaseManaged reports whether agent artifacts are served by this
// panel instead of the upstream GitHub release.
func plusAgentReleaseManaged() bool {
	return plusAgentReleaseDir() != ""
}

// plusAgentReleaseVersion returns the version of the self-hosted artifacts.
// An empty result means the directory is configured but nothing was published.
func plusAgentReleaseVersion() string {
	dir := plusAgentReleaseDir()
	if dir == "" {
		return ""
	}
	if b, err := os.ReadFile(filepath.Join(dir, "VERSION")); err == nil {
		if v := strings.TrimSpace(string(b)); plusAgentVersionValid(v) {
			return v
		}
	}
	if v := strings.TrimSpace(os.Getenv(plusAgentVersionEnv)); plusAgentVersionValid(v) {
		return v
	}
	return ""
}

// plusAgentVersionPattern is a whitelist: the version is interpolated into an
// unquoted shell fragment (VERSION=<v>), so anything beyond [A-Za-z0-9._-] is
// refused rather than blacklisted. deploy.sh / release/manage.sh enforce the
// same shape when they publish.
var plusAgentVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func plusAgentVersionValid(v string) bool {
	return v != "" && len(v) <= plusAgentVersionMax && plusAgentVersionPattern.MatchString(v)
}

// plusAgentNotScriptMessage is printed by the install command when the panel
// answered with something other than a shell script.
const plusAgentNotScriptMessage = "❌ 面板返回的不是安装脚本（后端版本过旧未放行 /api/v1/public/agent/，或地址/反向代理有误）。请在面板主机执行 bash deploy.sh update 重建后端后重试。面板实际返回："

var errPlusAgentNotPublished = errors.New("独立实例尚未发布 Agent 产物：请先在部署主机执行 release/manage.sh agent，再重新执行 install/update")

// plusAgentBaseURL is the URL nodes use to reach this panel over HTTP(S).
// FLVX_PLUS_AGENT_BASE_URL wins; otherwise it is derived from the panel
// address nodes already use for WebSocket and traffic upload.
func (h *Handler) plusAgentBaseURL() (string, error) {
	if v := strings.TrimSpace(os.Getenv(plusAgentBaseURLEnv)); v != "" {
		if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
			return "", fmt.Errorf("%s 必须以 http:// 或 https:// 开头", plusAgentBaseURLEnv)
		}
		return strings.TrimRight(v, "/"), nil
	}
	if h == nil || h.repo == nil {
		return "", errors.New("面板未初始化")
	}
	panelAddr, err := h.repo.GetViteConfigValue("ip")
	if err != nil {
		if err == sql.ErrNoRows {
			return "", errors.New("请先前往网站配置中设置ip")
		}
		return "", err
	}
	addr := processServerAddress(panelAddr)
	if addr == "" {
		return "", errors.New("面板地址为空")
	}
	return panelAddressScheme(panelAddr, addr) + "://" + addr, nil
}

// panelAddressScheme picks the scheme nodes use to download from the panel. An
// explicit scheme in the configured address wins (https://panel.example.com or
// https://panel.example.com:8443 behind a TLS reverse proxy); otherwise port
// 443 means TLS and anything else plain HTTP. FLVX_PLUS_AGENT_BASE_URL
// overrides all of this.
func panelAddressScheme(raw, hostport string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.HasPrefix(lower, "https://"):
		return "https"
	case strings.HasPrefix(lower, "http://"):
		return "http"
	}
	if _, port, err := net.SplitHostPort(hostport); err == nil && port == "443" {
		return "https"
	}
	return "http"
}

func plusAgentArtifactURL(baseURL, name string) string {
	return strings.TrimRight(baseURL, "/") + plusAgentPublicPath + name
}

// plusAgentInstallCommand builds the node install command for the self-hosted
// distribution. PROXY_ENABLED=false pins install.sh to the panel; the script
// verifies gost-<arch> against gost-<arch>.sha256 served from the same place.
// The shebang check keeps an error body (JSON from an outdated panel, an HTML
// page from a misrouted proxy) from ever being executed as the installer, and
// says so: a silent stop looked like "nothing happened" to operators.
func plusAgentInstallCommand(baseURL, version, serverAddr, secret string) string {
	base := strings.TrimRight(baseURL, "/")
	return fmt.Sprintf("curl -fsSL %s -o ./install.sh && { head -c 2 ./install.sh | grep -q '^#!' || { echo %s >&2; head -c 200 ./install.sh >&2; echo >&2; false; }; } && chmod +x ./install.sh && PROXY_ENABLED=false DOWNLOAD_BASE_URL=%s VERSION=%s ./install.sh -a %s -s %s",
		plusAgentArtifactURL(base, "install.sh"), shellQuote(plusAgentNotScriptMessage), base+strings.TrimRight(plusAgentPublicPath, "/"), version, serverAddr, secret)
}

// nodeInstallSelfHosted answers /api/v1/node/install when artifacts are served
// by this panel. The upstream GitHub API is never contacted.
func (h *Handler) nodeInstallSelfHosted(w http.ResponseWriter, nodeID int64) {
	version := plusAgentReleaseVersion()
	if version == "" {
		response.WriteJSON(w, response.ErrDefault(errPlusAgentNotPublished.Error()))
		return
	}
	secret, err := h.repo.GetNodeSecret(nodeID)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("节点不存在"))
		return
	}
	panelAddr, err := h.repo.GetViteConfigValue("ip")
	if err != nil {
		if err == sql.ErrNoRows {
			response.WriteJSON(w, response.ErrDefault("请先前往网站配置中设置ip"))
			return
		}
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	base, err := h.plusAgentBaseURL()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(plusAgentInstallCommand(base, version, processServerAddress(panelAddr), secret)))
}

// publicAgentArtifact serves install.sh, VERSION, gost-<arch> and
// gost-<arch>.sha256 without authentication: nodes download them before they
// hold any credential. Names are whitelisted, so no path traversal is possible.
func (h *Handler) publicAgentArtifact(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dir := plusAgentReleaseDir()
	name := strings.TrimPrefix(r.URL.Path, plusAgentPublicPath)
	if dir == "" || !plusAgentArtifactPattern.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(dir, name)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if name == "install.sh" || name == "VERSION" || strings.HasSuffix(name, ".sha256") {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		// The binary is tens of MB; the server-wide WriteTimeout (2 min) would cut
		// off a node on a slow cross-border link. Lift it for this response only.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	}
	http.ServeFile(w, r, path)
}

// agentUpgradeTarget is what the UpgradeAgent command needs to know.
type agentUpgradeTarget struct {
	Version     string
	DownloadURL string
	ChecksumURL string
	// Checksums maps GOARCH to a SHA256 record obtained out of band (local file
	// or direct github.com fetch). When present the agent must not trust the
	// checksumUrl, which may sit behind the same mirror as the binary.
	Checksums map[string]string
}

func (t agentUpgradeTarget) commandPayload() map[string]interface{} {
	// checksums is always present: the agent refuses an upgrade command without
	// panel-supplied digests, because the checksumUrl may go through the same
	// mirror as the binary and so proves nothing on its own.
	checksums := t.Checksums
	if checksums == nil {
		checksums = map[string]string{}
	}
	return map[string]interface{}{
		"downloadUrl": t.DownloadURL,
		"checksumUrl": t.ChecksumURL,
		"checksums":   checksums,
	}
}

// resolveAgentUpgradeTarget picks the binary a node should upgrade to.
func (h *Handler) resolveAgentUpgradeTarget(channel, requestedVersion string) (agentUpgradeTarget, error) {
	requestedVersion = strings.TrimSpace(requestedVersion)
	if plusAgentReleaseManaged() {
		version := plusAgentReleaseVersion()
		if version == "" {
			return agentUpgradeTarget{}, errPlusAgentNotPublished
		}
		if requestedVersion != "" && requestedVersion != version {
			return agentUpgradeTarget{}, fmt.Errorf("独立实例只提供本地发布的 Agent 版本 %s，无法升级到 %s", version, requestedVersion)
		}
		base, err := h.plusAgentBaseURL()
		if err != nil {
			return agentUpgradeTarget{}, err
		}
		checksums := plusAgentLocalChecksums()
		if len(checksums) == 0 {
			return agentUpgradeTarget{}, fmt.Errorf("本地 Agent 发布目录缺少 gost-<arch>.sha256 校验文件，已拒绝下发无校验的升级")
		}
		return agentUpgradeTarget{
			Version:     version,
			DownloadURL: plusAgentArtifactURL(base, "gost-{ARCH}"),
			ChecksumURL: plusAgentArtifactURL(base, "gost-{ARCH}.sha256"),
			Checksums:   checksums,
		}, nil
	}

	normalizedChannel := normalizeReleaseChannel(channel)
	version := requestedVersion
	if version == "" {
		var err error
		version, err = resolveLatestReleaseByChannel(normalizedChannel)
		if err != nil {
			return agentUpgradeTarget{}, fmt.Errorf("获取最新%s失败: %v", releaseChannelLabel(normalizedChannel), err)
		}
	}
	if !plusAgentVersionValid(version) {
		return agentUpgradeTarget{}, fmt.Errorf("版本号格式无效: %q", version)
	}
	// The binary may travel through a mirror, so the checksum must come from
	// github.com itself. Without it the agent would have to trust the mirror's
	// checksum file, which can be forged along with the binary: refuse instead.
	checksums, err := fetchGithubAgentChecksums(version)
	if err != nil {
		return agentUpgradeTarget{}, fmt.Errorf("无法从 GitHub 获取 %s 的校验值，已拒绝升级（请检查面板到 github.com 的连接）: %v", version, err)
	}
	return agentUpgradeTarget{
		Version:     version,
		DownloadURL: h.buildGithubDownloadURL(version, "gost-{ARCH}"),
		ChecksumURL: h.buildGithubDownloadURL(version, "gost-{ARCH}.sha256"),
		Checksums:   checksums,
	}, nil
}

// plusAgentLocalChecksums reads gost-<arch>.sha256 files from the artifact dir.
func plusAgentLocalChecksums() map[string]string {
	dir := plusAgentReleaseDir()
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		m := plusAgentArchPattern.FindStringSubmatch(entry.Name())
		if m == nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		if record, ok := normalizeChecksumRecord(string(b)); ok {
			out[m[1]] = record
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// githubChecksumFetcher is swapped by tests; production fetches github.com.
var githubChecksumFetcher = func(client *http.Client, url string) (string, error) {
	return fetchChecksumRecord(client, url)
}

// fetchGithubAgentChecksums fetches gost-<arch>.sha256 for the known
// architectures directly from github.com (never through the configured
// mirror). It fails when any architecture is missing: the caller refuses the
// upgrade rather than letting the agent trust a mirror-served checksum.
func fetchGithubAgentChecksums(version string) (map[string]string, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	out := map[string]string{}
	for _, arch := range plusAgentChecksumArches {
		url := fmt.Sprintf("%s/%s/releases/download/%s/gost-%s.sha256", githubHTMLBase, githubRepo(), version, arch)
		record, err := githubChecksumFetcher(client, url)
		if err != nil {
			return nil, fmt.Errorf("gost-%s.sha256: %w", arch, err)
		}
		out[arch] = record
	}
	return out, nil
}

func fetchChecksumRecord(client *http.Client, url string) (string, error) {
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	record, ok := normalizeChecksumRecord(string(body))
	if !ok {
		return "", errors.New("invalid checksum record")
	}
	return record, nil
}

// normalizeChecksumRecord accepts a bare SHA256 or a single GNU sha256sum line
// and returns the canonical lowercase digest.
func normalizeChecksumRecord(body string) (string, bool) {
	record := strings.TrimSpace(body)
	if strings.ContainsAny(record, "\r\n\x00") || len(record) < 64 {
		return "", false
	}
	digest := record[:64]
	if !sha256HexPattern.MatchString(digest) {
		return "", false
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", false
	}
	if len(record) > 64 && (len(record) < 67 || record[64] != ' ' || (record[65] != ' ' && record[65] != '*') || strings.TrimSpace(record[66:]) == "") {
		return "", false
	}
	return strings.ToLower(digest), true
}

type plusAgentReleaseItem struct {
	Version     string `json:"version"`
	Name        string `json:"name"`
	PublishedAt string `json:"publishedAt"`
	Prerelease  bool   `json:"prerelease"`
	Channel     string `json:"channel"`
}

// plusAgentReleaseItems is the /api/v1/node/releases answer for a self-hosted
// distribution: exactly the locally published version, on every channel, so the
// existing upgrade UI works without contacting GitHub.
func plusAgentReleaseItems(channel string) []plusAgentReleaseItem {
	version := plusAgentReleaseVersion()
	if version == "" {
		return []plusAgentReleaseItem{}
	}
	published := ""
	if info, err := os.Stat(filepath.Join(plusAgentReleaseDir(), "VERSION")); err == nil {
		published = info.ModTime().UTC().Format(time.RFC3339)
	}
	normalized := normalizeReleaseChannel(channel)
	return []plusAgentReleaseItem{{
		Version:     version,
		Name:        "FLVX Plus 自托管 Agent " + version,
		PublishedAt: published,
		Prerelease:  normalized == releaseChannelDev,
		Channel:     normalized,
	}}
}
