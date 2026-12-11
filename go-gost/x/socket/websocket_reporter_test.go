package socket

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-gost/x/internal/util/crypto"
	"github.com/go-gost/x/service"
	"github.com/gorilla/websocket"
)

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("create stdout pipe: %v", err)
	}
	os.Stdout = w
	defer func() {
		os.Stdout = orig
		_ = w.Close()
		_ = r.Close()
	}()

	fn()

	_ = w.Close()

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	return buf.String()
}

// freshScheme returns an isolated resolver that never writes config.json.
func freshScheme() *service.PanelScheme { return &service.PanelScheme{} }

func TestBuildWebSocketCandidatesUndecidedTriesSecureThenPlain(t *testing.T) {
	candidates := buildWebSocketCandidates("panel.example.com:443", "2.0.2", 1, 0, 1, freshScheme())

	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}
	if !strings.HasPrefix(candidates[0], "wss://") {
		t.Fatalf("expected first candidate to start with wss://, got %s", candidates[0])
	}
	if !strings.HasPrefix(candidates[1], "ws://") {
		t.Fatalf("expected second candidate to start with ws://, got %s", candidates[1])
	}
}

func TestBuildWebSocketCandidatesExplicitSchemeUsesOnlyThatFamily(t *testing.T) {
	for addr, want := range map[string]string{
		"https://panel.example.com:443/path?q=1": "wss://panel.example.com:443/",
		"wss://panel.example.com":                "wss://panel.example.com/",
		"http://panel.example.com:8080":          "ws://panel.example.com:8080/",
		"ws://panel.example.com:8080":            "ws://panel.example.com:8080/",
	} {
		candidates := buildWebSocketCandidates(addr, "2.0.2", 0, 0, 0, freshScheme())
		if len(candidates) != 1 {
			t.Fatalf("%s: explicit scheme must yield exactly one candidate, got %#v", addr, candidates)
		}
		if !strings.HasPrefix(candidates[0], want) {
			t.Fatalf("%s: expected %s..., got %s", addr, want, candidates[0])
		}
	}
}

func TestBuildWebSocketCandidatesPinnedSchemeNeverOffersTheOther(t *testing.T) {
	pinned := freshScheme()
	pinned.SetPinned("https")
	candidates := buildWebSocketCandidates("panel.example.com:443", "2.0.2", 0, 0, 0, pinned)
	if len(candidates) != 1 || !strings.HasPrefix(candidates[0], "wss://") {
		t.Fatalf("pinned https must yield a single wss candidate, got %#v", candidates)
	}

	plain := freshScheme()
	plain.SetPinned("http")
	candidates = buildWebSocketCandidates("panel.example.com:443", "2.0.2", 0, 0, 0, plain)
	if len(candidates) != 1 || !strings.HasPrefix(candidates[0], "ws://") {
		t.Fatalf("pinned http must yield a single ws candidate, got %#v", candidates)
	}
}

// First successful connection on an undecided address pins the family; the
// next attempt only tries that family.
func TestDialFallbackPinsWinningSchemeForUndecidedAddress(t *testing.T) {
	orig := wsDial
	defer func() { wsDial = orig }()

	var attempts []string
	wsDial = func(_ *websocket.Dialer, rawURL string, _ http.Header) (*websocket.Conn, *http.Response, error) {
		attempts = append(attempts, rawURL)
		if strings.HasPrefix(rawURL, "wss://") {
			return nil, nil, errors.New("tls failed")
		}
		return &websocket.Conn{}, nil, nil
	}

	scheme := freshScheme()
	candidates := buildWebSocketCandidates("panel.example.com:443", "2.0.2", 0, 0, 0, scheme)
	_, usedURL, err := dialWebSocketWithFallback(&websocket.Dialer{}, candidates, nil)
	if err != nil {
		t.Fatalf("expected fallback success, got err=%v", err)
	}
	if !strings.HasPrefix(usedURL, "ws://") || len(attempts) != 2 {
		t.Fatalf("expected wss then ws attempts, got %#v (used %s)", attempts, usedURL)
	}
	if !scheme.Pin("", detectWebSocketScheme(usedURL)) || scheme.Pinned() != "http" {
		t.Fatalf("winning plain scheme must be pinned, got %q", scheme.Pinned())
	}

	attempts = nil
	candidates = buildWebSocketCandidates("panel.example.com:443", "2.0.2", 0, 0, 0, scheme)
	if len(candidates) != 1 || !strings.HasPrefix(candidates[0], "ws://") {
		t.Fatalf("after the pin only the plain family may be offered, got %#v", candidates)
	}
}

// A pinned wss must never fall back to ws, whatever happens to the TLS dial.
func TestConnectWithPinnedWSSNeverFallsBackToWS(t *testing.T) {
	orig := wsDial
	defer func() { wsDial = orig }()

	var urls []string
	wsDial = func(_ *websocket.Dialer, rawURL string, _ http.Header) (*websocket.Conn, *http.Response, error) {
		urls = append(urls, rawURL)
		return nil, nil, errors.New("tls handshake failed")
	}

	scheme := freshScheme()
	scheme.SetPinned("https")
	reporter := NewWebSocketReporter("wss://panel.example.com/system-info?type=1", "node-secret")
	reporter.addr = "panel.example.com:443"
	reporter.secret = "node-secret"
	reporter.version = "2.0.2"
	reporter.scheme = scheme
	if err := reporter.connect(); err == nil {
		t.Fatal("expected connect to fail")
	}
	if len(urls) == 0 {
		t.Fatal("expected at least one dial attempt")
	}
	for _, u := range urls {
		if !strings.HasPrefix(u, "wss://") {
			t.Fatalf("pinned wss must never dial %s", u)
		}
	}
	if scheme.Pinned() != "https" {
		t.Fatalf("pin must survive a failed dial, got %q", scheme.Pinned())
	}
}

// An explicit https:// address is never probed over ws:// either.
func TestConnectWithExplicitHTTPSAddressNeverDialsPlain(t *testing.T) {
	orig := wsDial
	defer func() { wsDial = orig }()

	var urls []string
	wsDial = func(_ *websocket.Dialer, rawURL string, _ http.Header) (*websocket.Conn, *http.Response, error) {
		urls = append(urls, rawURL)
		return nil, nil, errors.New("connection refused")
	}

	reporter := NewWebSocketReporter("wss://panel.example.com/system-info?type=1", "node-secret")
	reporter.addr = "https://panel.example.com"
	reporter.secret = "node-secret"
	reporter.version = "2.0.2"
	reporter.scheme = freshScheme()
	_ = reporter.connect()
	if len(urls) != 1 || !strings.HasPrefix(urls[0], "wss://panel.example.com/") {
		t.Fatalf("explicit https must dial exactly one wss URL, got %#v", urls)
	}
}

func TestDetectWebSocketScheme(t *testing.T) {
	if detectWebSocketScheme("wss://panel.example.com/system-info") != "wss" {
		t.Fatalf("expected wss detection")
	}
	if detectWebSocketScheme("ws://panel.example.com/system-info") != "ws" {
		t.Fatalf("expected ws detection")
	}
	if detectWebSocketScheme("http://panel.example.com/system-info") != "" {
		t.Fatalf("expected empty detection for non-websocket scheme")
	}
}

func TestSanitizeWebSocketURL(t *testing.T) {
	raw := "wss://panel.example.com/system-info?type=1&secret=abc&version=2.0.2"
	sanitized := sanitizeWebSocketURL(raw)

	if strings.Contains(sanitized, "secret=abc") {
		t.Fatalf("expected secret to be masked, got %s", sanitized)
	}
	if !strings.Contains(sanitized, "secret=%2A%2A%2A") {
		t.Fatalf("expected masked secret in url, got %s", sanitized)
	}
}

func TestNewWebSocketReporterUsesReducedMetricInterval(t *testing.T) {
	reporter := NewWebSocketReporter("panel.example.com:443", "abc")

	if reporter.pingInterval != defaultMetricReportInterval {
		t.Fatalf("expected metric interval %s, got %s", defaultMetricReportInterval, reporter.pingInterval)
	}
}

func TestWebSocketReporterLimitsConcurrentTCPPings(t *testing.T) {
	reporter := &WebSocketReporter{tcpPingSem: make(chan struct{}, maxConcurrentTCPPings)}
	for i := 0; i < maxConcurrentTCPPings; i++ {
		if !reporter.tryAcquireTCPPingSlot() {
			t.Fatalf("expected TCP ping slot %d to be available", i)
		}
	}
	if reporter.tryAcquireTCPPingSlot() {
		t.Fatalf("expected TCP ping concurrency limit at %d", maxConcurrentTCPPings)
	}
	for i := 0; i < maxConcurrentTCPPings; i++ {
		reporter.releaseTCPPingSlot()
	}
	if !reporter.tryAcquireTCPPingSlot() {
		t.Fatalf("expected released TCP ping slot to be reusable")
	}
	reporter.releaseTCPPingSlot()
}

func TestClampProbeParams(t *testing.T) {
	count, timeout := clampProbeParams(0, 0)
	if count != 4 || timeout != 5000 {
		t.Fatalf("defaults: got count=%d timeout=%d", count, timeout)
	}
	count, timeout = clampProbeParams(1000, 600000)
	if count != maxProbeCount || timeout != int(maxProbeTimeout/time.Millisecond) {
		t.Fatalf("caps: got count=%d timeout=%d", count, timeout)
	}
	count, timeout = clampProbeParams(3, 1500)
	if count != 3 || timeout != 1500 {
		t.Fatalf("in-range values must be kept, got count=%d timeout=%d", count, timeout)
	}
}

func TestFormatWebSocketDialErrorIncludesHTTPStatus(t *testing.T) {
	err := errors.New("websocket: bad handshake")
	resp := &http.Response{
		Status: "403 Forbidden",
		Body:   io.NopCloser(strings.NewReader("forbidden")),
	}

	msg := formatWebSocketDialError(err, resp)
	if !strings.Contains(msg, "HTTP 403 Forbidden") {
		t.Fatalf("expected status in message, got %s", msg)
	}
	if !strings.Contains(msg, "forbidden") {
		t.Fatalf("expected response body in message, got %s", msg)
	}
}

// The restart helper replaces only the agent's own binary and service. It
// must not remove unrelated software (a standalone gost installation).
func TestAgentUpgradeRestartScriptTouchesOnlyFluxAgent(t *testing.T) {
	script := buildAgentRestartScript("/tmp/flux_agent.new", "/etc/flux_agent/flux_agent")

	if !strings.Contains(script, "'systemctl' stop flux_agent") {
		t.Fatalf("expected script to stop flux_agent, got %s", script)
	}
	if !strings.Contains(script, "mv -f -- '/tmp/flux_agent.new' '/etc/flux_agent/flux_agent'") {
		t.Fatalf("expected script to replace the flux_agent binary, got %s", script)
	}
	if !strings.Contains(script, "'systemctl' start flux_agent") {
		t.Fatalf("expected script to restart flux_agent, got %s", script)
	}
	for _, forbidden := range []string{"/usr/local/bin/gost", "gost.service", "stop gost", "disable gost", "/etc/gost"} {
		if strings.Contains(script, forbidden) {
			t.Fatalf("restart script must not touch unrelated software (%s): %s", forbidden, script)
		}
	}
	// Post-upgrade health: several is-active checks spread over time, then revert.
	if !strings.Contains(script, "is-active --quiet flux_agent") || !strings.Contains(script, "-lt 3") || !strings.Contains(script, "sleep 5") {
		t.Fatalf("expected repeated health checks before declaring success, got %s", script)
	}
	if !strings.Contains(script, "mv -f -- '/etc/flux_agent/flux_agent.old' '/etc/flux_agent/flux_agent'") {
		t.Fatalf("expected automatic revert to the .old backup, got %s", script)
	}
}

func TestStartWebSocketReporterWithConfigPreservesProtocolDefaultsWithoutConfigFile(t *testing.T) {
	origDial := wsDial
	defer func() { wsDial = origDial }()

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	// TempDir first: its RemoveAll cleanup must run after we have left the dir.
	dir := t.TempDir()
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("change working directory: %v", err)
	}

	urls := make(chan string, 1)
	wsDial = func(_ *websocket.Dialer, rawURL string, _ http.Header) (*websocket.Conn, *http.Response, error) {
		select {
		case urls <- rawURL:
		default:
		}
		return nil, nil, errors.New("dial failed")
	}

	reporter := StartWebSocketReporterWithConfig("panel.example.com:443", "abc", 1, 0, 1, "2.0.2")
	defer reporter.Stop()

	select {
	case rawURL := <-urls:
		if !strings.Contains(rawURL, "http=1&tls=0&socks=1") {
			t.Fatalf("expected reconnect URL to preserve startup protocol values, got %s", rawURL)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for websocket dial")
	}
}

func TestStartWebSocketReporterWithConfigLogsSanitizedURL(t *testing.T) {
	origDial := wsDial
	defer func() { wsDial = origDial }()

	ready := make(chan struct{}, 1)
	wsDial = func(_ *websocket.Dialer, rawURL string, _ http.Header) (*websocket.Conn, *http.Response, error) {
		select {
		case ready <- struct{}{}:
		default:
		}
		// An old panel refuses the header-only handshake with 401, which is the
		// one case where the legacy ?secret= URL is tried (and logged).
		return nil, &http.Response{StatusCode: http.StatusUnauthorized, Status: "401 Unauthorized"}, errors.New("bad handshake")
	}

	output := captureStdout(t, func() {
		reporter := StartWebSocketReporterWithConfig("panel.example.com:443", "abc123", 1, 0, 1, "2.0.2")
		select {
		case <-ready:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for websocket dial")
		}
		reporter.Stop()
	})

	if strings.Contains(output, "secret=abc123") {
		t.Fatalf("expected logged websocket URL to mask the node secret, got %s", output)
	}
	if !strings.Contains(output, "secret=%2A%2A%2A") {
		t.Fatalf("expected logged websocket URL to include masked secret, got %s", output)
	}
}

func TestBuildWebSocketCandidatesKeepSecretOutOfURL(t *testing.T) {
	for _, candidate := range buildWebSocketCandidates("panel.example.com:443", "2.0.2", 1, 0, 1, freshScheme()) {
		if strings.Contains(candidate, "secret=") {
			t.Fatalf("header-authenticated URL must not carry the secret: %s", candidate)
		}
		if !strings.Contains(candidate, "type=1&version=2.0.2&http=1&tls=0&socks=1") {
			t.Fatalf("unexpected query in %s", candidate)
		}
	}
	legacy := buildLegacyWebSocketCandidates("panel.example.com:443", "abc", "2.0.2", 1, 0, 1, freshScheme())
	if len(legacy) != 2 || !strings.Contains(legacy[0], "secret=abc") {
		t.Fatalf("legacy candidates must keep the query secret for old panels: %#v", legacy)
	}
}

// The agent sends X-Node-Secret first and only falls back to the legacy query
// form when the panel itself refuses header authentication (HTTP 4xx).
func TestConnectSendsSecretHeaderBeforeLegacyQueryFallback(t *testing.T) {
	orig := wsDial
	defer func() { wsDial = orig }()

	type attempt struct {
		url    string
		header string
	}
	var attempts []attempt
	wsDial = func(_ *websocket.Dialer, rawURL string, header http.Header) (*websocket.Conn, *http.Response, error) {
		attempts = append(attempts, attempt{url: rawURL, header: header.Get(wsNodeSecretHeader)})
		if header.Get(wsNodeSecretHeader) != "" {
			// Old panel: it does not know the header and rejects the handshake.
			return nil, &http.Response{StatusCode: http.StatusUnauthorized, Status: "401 Unauthorized"}, errors.New("bad handshake")
		}
		return nil, nil, errors.New("refused")
	}

	reporter := NewWebSocketReporter("wss://panel.example.com/system-info?type=1", "node-secret")
	reporter.addr = "panel.example.com:443"
	reporter.secret = "node-secret"
	reporter.version = "2.0.2"
	reporter.scheme = freshScheme()
	if err := reporter.connect(); err == nil {
		t.Fatal("expected connect to fail when every dial is refused")
	}
	if len(attempts) != 4 {
		t.Fatalf("expected 2 header attempts followed by 2 legacy attempts, got %d: %#v", len(attempts), attempts)
	}
	for _, a := range attempts[:2] {
		if a.header != "node-secret" || strings.Contains(a.url, "secret=") {
			t.Fatalf("header attempt must carry the secret only in the header: %#v", a)
		}
	}
	for _, a := range attempts[2:] {
		if a.header != "" || !strings.Contains(a.url, "secret=node-secret") {
			t.Fatalf("legacy attempt must carry the secret only in the query: %#v", a)
		}
	}
}

// A network-level failure (DNS, refused, timeout, TLS) is not a reason to put
// the secret into the URL: nothing on the panel side rejected the header, and
// whatever is answering on the way would otherwise see the secret in a request
// line.
func TestConnectDoesNotFallBackToQuerySecretOnNetworkErrors(t *testing.T) {
	orig := wsDial
	defer func() { wsDial = orig }()

	var urls []string
	wsDial = func(_ *websocket.Dialer, rawURL string, header http.Header) (*websocket.Conn, *http.Response, error) {
		urls = append(urls, rawURL)
		return nil, nil, errors.New("connection refused")
	}

	reporter := NewWebSocketReporter("wss://panel.example.com/system-info?type=1", "node-secret")
	reporter.addr = "panel.example.com:443"
	reporter.secret = "node-secret"
	reporter.version = "2.0.2"
	reporter.scheme = freshScheme()
	if err := reporter.connect(); err == nil {
		t.Fatal("expected connect to fail")
	}
	if len(urls) != 2 {
		t.Fatalf("expected only the 2 header attempts, got %d: %#v", len(urls), urls)
	}
	for _, u := range urls {
		if strings.Contains(u, "secret=") {
			t.Fatalf("secret must not be placed in the URL after a network error: %s", u)
		}
	}
}

// A 5xx from a reverse proxy in front of the panel is not an authentication
// decision either.
func TestConnectDoesNotFallBackToQuerySecretOnServerErrors(t *testing.T) {
	orig := wsDial
	defer func() { wsDial = orig }()

	var urls []string
	wsDial = func(_ *websocket.Dialer, rawURL string, header http.Header) (*websocket.Conn, *http.Response, error) {
		urls = append(urls, rawURL)
		return nil, &http.Response{StatusCode: http.StatusBadGateway, Status: "502 Bad Gateway"}, errors.New("bad handshake")
	}

	reporter := NewWebSocketReporter("wss://panel.example.com/system-info?type=1", "node-secret")
	reporter.addr = "panel.example.com:443"
	reporter.secret = "node-secret"
	reporter.version = "2.0.2"
	reporter.scheme = freshScheme()
	_ = reporter.connect()
	if len(urls) != 2 {
		t.Fatalf("expected only the 2 header attempts, got %d: %#v", len(urls), urls)
	}
}

// wsPair returns a client connection the reporter writes on and the server
// side the test reads from.
func wsPair(t *testing.T) (*websocket.Conn, *websocket.Conn) {
	t.Helper()
	peer := make(chan *websocket.Conn, 1)
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		peer <- c
	}))
	t.Cleanup(ws.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(ws.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	reader := <-peer
	t.Cleanup(func() { reader.Close() })
	return conn, reader
}

func decryptResponse(t *testing.T, aesCrypto *crypto.AESCrypto, reader *websocket.Conn) CommandResponse {
	t.Helper()
	reader.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, payload, err := reader.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var envelope encryptedEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil || !envelope.Encrypted {
		t.Fatalf("response must be encrypted, got %s", payload)
	}
	plain, err := aesCrypto.Decrypt(envelope.Data)
	if err != nil {
		t.Fatal(err)
	}
	var response CommandResponse
	if err := json.Unmarshal(plain, &response); err != nil {
		t.Fatal(err)
	}
	return response
}

// With a secret configured, a plaintext command frame must be refused and
// never dispatched, even though it parses as a valid command.
func TestHandleReceivedMessageRejectsPlaintextCommandWhenSecretConfigured(t *testing.T) {
	conn, reader := wsPair(t)
	aesCrypto, err := crypto.NewAESCrypto("node-secret")
	if err != nil {
		t.Fatal(err)
	}
	reporter := &WebSocketReporter{
		ctx:           context.Background(),
		conn:          conn,
		connected:     true,
		aesCrypto:     aesCrypto,
		mutationQueue: make(chan CommandMessage, maxQueuedMutationCommands),
	}
	reporter.replay.maxSkew = time.Minute

	plaintext, _ := json.Marshal(map[string]any{
		"type": "DeleteService", "requestId": "inject-1", "ts": time.Now().UnixMilli(),
		"data": map[string]any{"services": []string{"svc"}},
	})
	output := captureStdout(t, func() {
		reporter.handleReceivedMessage(websocket.TextMessage, plaintext)
	})
	if len(reporter.mutationQueue) != 0 {
		t.Fatal("plaintext command must not be dispatched")
	}
	if !strings.Contains(output, "未加密") {
		t.Fatalf("expected a log line about the rejected plaintext frame, got %q", output)
	}
	response := decryptResponse(t, aesCrypto, reader)
	if response.Success || response.Type != "DeleteServiceResponse" || response.RequestId != "inject-1" {
		t.Fatalf("unexpected rejection response: %+v", response)
	}

	// The same command inside a proper envelope is dispatched.
	encrypted, err := aesCrypto.Encrypt(plaintext)
	if err != nil {
		t.Fatal(err)
	}
	envelope, _ := json.Marshal(map[string]any{"encrypted": true, "data": encrypted, "timestamp": time.Now().Unix()})
	reporter.handleReceivedMessage(websocket.TextMessage, envelope)
	if len(reporter.mutationQueue) != 1 {
		t.Fatalf("encrypted command must be queued, queue length %d", len(reporter.mutationQueue))
	}
}

// Without a secret (legacy mode) plaintext commands are still accepted.
func TestHandleReceivedMessageAcceptsPlaintextWithoutSecret(t *testing.T) {
	reporter := &WebSocketReporter{ctx: context.Background(), mutationQueue: make(chan CommandMessage, maxQueuedMutationCommands)}
	reporter.replay.maxSkew = time.Minute
	plaintext, _ := json.Marshal(map[string]any{"type": "DeleteService", "requestId": "legacy-1", "ts": time.Now().UnixMilli(), "data": map[string]any{}})
	reporter.handleReceivedMessage(websocket.TextMessage, plaintext)
	if len(reporter.mutationQueue) != 1 {
		t.Fatalf("legacy plaintext command must be queued, queue length %d", len(reporter.mutationQueue))
	}
}

// A response produced while the connection is down is delivered after the next
// connect instead of being dropped, so the panel does not re-run the mutation.
func TestSendResponseBuffersWhileDisconnectedAndFlushesOnConnect(t *testing.T) {
	reporter := &WebSocketReporter{ctx: context.Background()}
	for i := 0; i < maxPendingResponses+3; i++ {
		reporter.sendResponse(CommandResponse{Type: "AddServiceResponse", Success: true, RequestId: "r" + string(rune('A'+i%26)) + string(rune('a'+i/26))})
	}
	reporter.sendResponse(CommandResponse{Type: "UpgradeProgress", Success: true})
	if len(reporter.pendingResponses) != maxPendingResponses {
		t.Fatalf("buffer must be capped at %d, got %d", maxPendingResponses, len(reporter.pendingResponses))
	}
	if reporter.pendingResponses[0].RequestId != "rDa" {
		t.Fatalf("oldest responses must be dropped first, got %q", reporter.pendingResponses[0].RequestId)
	}

	conn, reader := wsPair(t)
	reporter.connMutex.Lock()
	reporter.conn = conn
	reporter.connected = true
	reporter.flushPendingResponsesLocked()
	reporter.connMutex.Unlock()
	if len(reporter.pendingResponses) != 0 {
		t.Fatalf("buffer must be empty after flush, %d left", len(reporter.pendingResponses))
	}

	reader.SetReadDeadline(time.Now().Add(2 * time.Second))
	var first CommandResponse
	if err := reader.ReadJSON(&first); err != nil {
		t.Fatal(err)
	}
	if first.RequestId != "rDa" || first.Type != "AddServiceResponse" {
		t.Fatalf("unexpected first flushed response: %+v", first)
	}
	for i := 1; i < maxPendingResponses; i++ {
		var response CommandResponse
		if err := reader.ReadJSON(&response); err != nil {
			t.Fatalf("response %d: %v", i, err)
		}
		if response.Type == "UpgradeProgress" {
			t.Fatal("progress notifications must not be buffered")
		}
	}
}

// A reader left over from an earlier connection must not mark the current
// connection as disconnected.
func TestMarkDisconnectedIgnoresStaleGeneration(t *testing.T) {
	reporter := &WebSocketReporter{connected: true, connGen: 2}
	reporter.markDisconnected(1)
	if !reporter.connected {
		t.Fatal("stale generation must not clear the connected flag")
	}
	reporter.markDisconnected(2)
	if reporter.connected {
		t.Fatal("current generation must clear the connected flag")
	}
}

func TestValidateUpgradeURLAcceptsOnlyHTTP(t *testing.T) {
	for _, ok := range []string{"https://example.com/agent", "http://127.0.0.1:8080/agent-amd64"} {
		if _, err := validateUpgradeURL(ok); err != nil {
			t.Fatalf("%s must be accepted: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "file:///etc/passwd", "ftp://example.com/agent", "data:text/plain,abc", "/relative/path", "https:///nohost"} {
		if _, err := validateUpgradeURL(bad); err == nil {
			t.Fatalf("%q must be rejected", bad)
		}
	}
}

func TestUpdateLocalConfigJSONPreservesOtherKeys(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// TempDir first: its RemoveAll cleanup must run after we have left the dir.
	dir := t.TempDir()
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("config.json", []byte(`{"addr":"panel:443","secret":"s","http":1,"tls":1,"socks":1,"scheme":"https","extra":"x"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := updateLocalConfigJSON(0, 1, 0); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("config.json")
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]any
	if err := json.Unmarshal(data, &values); err != nil {
		t.Fatal(err)
	}
	if values["http"] != float64(0) || values["tls"] != float64(1) || values["socks"] != float64(0) {
		t.Fatalf("switches not updated: %#v", values)
	}
	if values["scheme"] != "https" || values["extra"] != "x" || values["addr"] != "panel:443" || values["secret"] != "s" {
		t.Fatalf("unrelated keys must be preserved: %#v", values)
	}
}
