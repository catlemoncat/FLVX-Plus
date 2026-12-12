package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-gost/x/config"
)

// isolatePanelScheme swaps the process-wide resolver for a fresh one that does
// not persist, and restores it afterwards.
func isolatePanelScheme(t *testing.T) *PanelScheme {
	t.Helper()
	GlobalPanelScheme()
	previous := panelScheme
	fresh := &PanelScheme{}
	panelScheme = fresh
	t.Cleanup(func() { panelScheme = previous })
	return fresh
}

func setReportTarget(t *testing.T, addr, secret string) {
	t.Helper()
	reportMu.Lock()
	prevHost, prevScheme, prevSecret, prevCrypto := reportHost, reportExplicitScheme, reportSecret, httpAESCrypto
	reportMu.Unlock()
	t.Cleanup(func() {
		reportMu.Lock()
		reportHost, reportExplicitScheme, reportSecret, httpAESCrypto = prevHost, prevScheme, prevSecret, prevCrypto
		reportMu.Unlock()
	})
	SetHTTPReportURL(addr, secret)
}

func TestReportURLsUndecidedAddressTriesHTTPSThenHTTP(t *testing.T) {
	isolatePanelScheme(t)
	host, explicit := normalizeReportAddress("panel.example.com:443")
	upload := reportURLs(host, explicit, flowUploadPath)
	if len(upload) != 2 || upload[0] != "https://panel.example.com:443/flow/upload" || upload[1] != "http://panel.example.com:443/flow/upload" {
		t.Fatalf("unexpected upload candidates: %#v", upload)
	}
	for _, u := range upload {
		if strings.Contains(u, "secret") {
			t.Fatalf("secret must not be part of the URL: %s", u)
		}
	}
}

func TestReportURLsExplicitSchemeUsesOnlyThatFamily(t *testing.T) {
	isolatePanelScheme(t)
	for addr, want := range map[string]string{
		"https://panel.example.com:8443/path": "https://panel.example.com:8443/flow/config",
		"http://panel.example.com:8080":       "http://panel.example.com:8080/flow/config",
		"wss://panel.example.com":             "https://panel.example.com/flow/config",
	} {
		host, explicit := normalizeReportAddress(addr)
		urls := reportURLs(host, explicit, flowConfigPath)
		if len(urls) != 1 || urls[0] != want {
			t.Fatalf("%s: expected only %s, got %#v", addr, want, urls)
		}
	}
}

func TestReportURLsPinnedSchemeNeverOffersTheOther(t *testing.T) {
	scheme := isolatePanelScheme(t)
	scheme.SetPinned("https")
	host, explicit := normalizeReportAddress("panel.example.com:443")
	urls := reportURLs(host, explicit, flowUploadPath)
	if len(urls) != 1 || urls[0] != "https://panel.example.com:443/flow/upload" {
		t.Fatalf("pinned https must yield only the https URL, got %#v", urls)
	}
}

// First success on an undecided address pins the family; the next upload
// does not probe the other one.
func TestPostJSONPinsWinningSchemeAndStopsProbing(t *testing.T) {
	scheme := isolatePanelScheme(t)
	setReportTarget(t, "panel.example.com:443", "abc")
	orig := reportDo
	defer func() { reportDo = orig }()

	var calls []string
	reportDo = func(_ context.Context, req *http.Request, _ time.Duration) (*http.Response, error) {
		calls = append(calls, req.URL.String())
		if strings.HasPrefix(req.URL.String(), "https://") {
			return nil, errors.New("tls handshake failed")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	}

	host, explicit, _, _ := reportTarget()
	ok, err := postJSONWithFallback(context.Background(), reportURLs(host, explicit, flowUploadPath), explicit, []byte(`[]`), "ua", time.Second, nil)
	if !ok || err != nil {
		t.Fatalf("expected fallback success, ok=%v err=%v", ok, err)
	}
	if len(calls) != 2 || !strings.HasPrefix(calls[0], "https://") || !strings.HasPrefix(calls[1], "http://") {
		t.Fatalf("expected https then http, got %#v", calls)
	}
	if scheme.Pinned() != "http" {
		t.Fatalf("plain family must be pinned after it succeeded, got %q", scheme.Pinned())
	}

	calls = nil
	ok, err = postJSONWithFallback(context.Background(), reportURLs(host, explicit, flowUploadPath), explicit, []byte(`[]`), "ua", time.Second, nil)
	if !ok || err != nil {
		t.Fatalf("expected pinned success, ok=%v err=%v", ok, err)
	}
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "http://") {
		t.Fatalf("after the pin only http may be used, got %#v", calls)
	}
}

// A pinned https is never downgraded, even when every TLS request fails.
func TestPostJSONPinnedHTTPSNeverFallsBackToHTTP(t *testing.T) {
	scheme := isolatePanelScheme(t)
	scheme.SetPinned("https")
	setReportTarget(t, "panel.example.com:443", "abc")
	orig := reportDo
	defer func() { reportDo = orig }()

	var calls []string
	reportDo = func(_ context.Context, req *http.Request, _ time.Duration) (*http.Response, error) {
		calls = append(calls, req.URL.String())
		return nil, errors.New("tls handshake failed")
	}

	host, explicit, _, _ := reportTarget()
	ok, err := postJSONWithFallback(context.Background(), reportURLs(host, explicit, flowUploadPath), explicit, []byte(`[]`), "ua", time.Second, nil)
	if ok || err == nil {
		t.Fatal("expected failure without downgrade")
	}
	for _, c := range calls {
		if !strings.HasPrefix(c, "https://") {
			t.Fatalf("pinned https must never request %s", c)
		}
	}
	if scheme.Pinned() != "https" {
		t.Fatalf("pin must survive failures, got %q", scheme.Pinned())
	}
}

// The node secret travels in X-Node-Secret, never in the URL.
func TestPostJSONSendsSecretHeaderNotQuery(t *testing.T) {
	isolatePanelScheme(t)
	setReportTarget(t, "https://panel.example.com", "node-secret")
	orig := reportDo
	defer func() { reportDo = orig }()

	var seen *http.Request
	reportDo = func(_ context.Context, req *http.Request, _ time.Duration) (*http.Response, error) {
		seen = req
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	}

	ok, err := sendBatchTrafficReport(context.Background(), "batch-1", []TrafficReportItem{{N: "svc", U: 1, D: 2}})
	if !ok || err != nil {
		t.Fatalf("upload failed: ok=%v err=%v", ok, err)
	}
	if seen == nil {
		t.Fatal("no request sent")
	}
	if seen.Header.Get(NodeSecretHeader) != "node-secret" {
		t.Fatalf("expected %s header, got %q", NodeSecretHeader, seen.Header.Get(NodeSecretHeader))
	}
	if seen.URL.String() != "https://panel.example.com/flow/upload" {
		t.Fatalf("unexpected URL %s", seen.URL)
	}
	if seen.Header.Get(trafficBatchIDHeader) != "batch-1" {
		t.Fatalf("batch header lost: %q", seen.Header.Get(trafficBatchIDHeader))
	}
	body, _ := io.ReadAll(seen.Body)
	if !bytes.Contains(body, []byte(`"encrypted":true`)) {
		t.Fatalf("upload body must be encrypted, got %s", body)
	}
}

// HTTP 2xx with a body other than "ok" is a definitive panel answer; it is
// reported as a rejection and the other family is not probed.
func TestPostJSONReportsPanelRejection(t *testing.T) {
	isolatePanelScheme(t)
	setReportTarget(t, "panel.example.com:443", "abc")
	orig := reportDo
	defer func() { reportDo = orig }()

	calls := 0
	reportDo = func(_ context.Context, req *http.Request, _ time.Duration) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("invalid batch"))}, nil
	}
	host, explicit, _, _ := reportTarget()
	ok, err := postJSONWithFallback(context.Background(), reportURLs(host, explicit, flowUploadPath), explicit, []byte(`[]`), "ua", time.Second, nil)
	if ok || !IsPanelRejection(err) {
		t.Fatalf("expected a panel rejection, ok=%v err=%v", ok, err)
	}
	if calls != 1 {
		t.Fatalf("a definitive panel answer must not be retried on the other family, got %d calls", calls)
	}

	// Transport failures are not rejections.
	reportDo = func(_ context.Context, req *http.Request, _ time.Duration) (*http.Response, error) {
		return nil, errors.New("connection refused")
	}
	_, err = postJSONWithFallback(context.Background(), reportURLs(host, explicit, flowUploadPath), explicit, []byte(`[]`), "ua", time.Second, nil)
	if err == nil || IsPanelRejection(err) {
		t.Fatalf("transport failure must not count as a panel rejection: %v", err)
	}
}

func TestConfigReportDoesNotPersistStaleRuntime(t *testing.T) {
	previous, path := config.Global(), config.PersistPath()
	defer config.Set(previous)
	defer config.SetPersistPath(path)
	config.Set(&config.Config{Services: []*config.ServiceConfig{{Name: "old-runtime"}}})
	filename := filepath.Join(t.TempDir(), "gost.json")
	candidate := []byte(`{"services":[{"name":"new-on-disk"}]}`)
	if err := os.WriteFile(filename, candidate, 0600); err != nil {
		t.Fatal(err)
	}
	config.SetPersistPath(filename)
	config.EnablePersist()
	report, err := getConfigData()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(report, []byte("old-runtime")) {
		t.Fatalf("unexpected report: %s", report)
	}
	saved, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, candidate) {
		t.Fatalf("report overwrote candidate config: %s", saved)
	}
}

func TestPanelSchemePinOnlyOnceAndNeverForExplicitAddress(t *testing.T) {
	persisted := []string{}
	scheme := &PanelScheme{persist: func(s string) error { persisted = append(persisted, s); return nil }}
	if scheme.Pin("https", "http") {
		t.Fatal("explicit address must never be pinned")
	}
	if !scheme.Pin("", "wss") || scheme.Pinned() != "https" {
		t.Fatalf("first success must pin, got %q", scheme.Pinned())
	}
	if scheme.Pin("", "http") || scheme.Pinned() != "https" {
		t.Fatal("an existing TLS pin must never be downgraded")
	}
	if len(persisted) != 1 || persisted[0] != "https" {
		t.Fatalf("pin must be persisted exactly once, got %#v", persisted)
	}
	if got := scheme.Candidates(""); len(got) != 1 || got[0] != "https" {
		t.Fatalf("pinned candidates = %#v", got)
	}
	if got := scheme.Candidates("ws"); len(got) != 1 || got[0] != "http" {
		t.Fatalf("explicit scheme must win over the pin, got %#v", got)
	}
}
