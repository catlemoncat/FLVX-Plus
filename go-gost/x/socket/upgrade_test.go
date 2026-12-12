package socket

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const abcSHA256 = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"

// exerciseUpgrade runs one UpgradeAgent command whose binary download yields
// "abc". data is merged into the command payload; a nil checksums entry means
// the key is omitted entirely. All writes are confined to TempDir; the restart
// callback never starts a process.
func exerciseUpgrade(t *testing.T, data map[string]any, valid bool, wantDownload bool) string {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "flux_agent")
	for path, body := range map[string]string{binary: "old binary", binary + ".old": "prior backup"} {
		if err := os.WriteFile(path, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	downloads := 0
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/binary-"+runtime.GOARCH {
			downloads++
			fmt.Fprint(w, "abc")
			return
		}
		t.Errorf("unexpected request: %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer fixture.Close()

	payload := map[string]any{"downloadUrl": fixture.URL + "/binary-{ARCH}"}
	for k, v := range data {
		if v == nil {
			delete(payload, k)
			continue
		}
		payload[k] = v
	}

	peer := make(chan *websocket.Conn, 1)
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		peer <- c
	}))
	defer ws.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(ws.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	reader := <-peer
	defer reader.Close()
	restarted := false
	reporter := &WebSocketReporter{ctx: context.Background(), conn: conn, connected: true, upgradeBinaryPath: binary,
		startUpgradeRestart: func(staged, destination string) error {
			restarted = true
			if destination != binary {
				t.Errorf("wrong restart destination: %s", destination)
			}
			b, e := os.ReadFile(staged)
			if e != nil || string(b) != "abc" {
				t.Errorf("staged binary = %q, %v", b, e)
			}
			return nil
		},
	}
	reporter.routeCommand(CommandMessage{Type: "UpgradeAgent", RequestId: "upgrade-test-request", Data: payload})
	reader.SetReadDeadline(time.Now().Add(2 * time.Second))
	verified, installing := false, false
	message := ""
	for {
		var response CommandResponse
		if err := reader.ReadJSON(&response); err != nil {
			t.Fatal(err)
		}
		if response.Type == "UpgradeAgentResponse" {
			if response.RequestId != "upgrade-test-request" {
				t.Errorf("response request ID = %q", response.RequestId)
			}
			if response.Success != valid {
				t.Errorf("success = %v, want %v: %s", response.Success, valid, response.Message)
			}
			message = response.Message
			break
		}
		if response.Type == "UpgradeProgress" {
			data := response.Data.(map[string]interface{})
			if data["stage"] == "verifying" && data["percent"] == float64(100) {
				verified = true
			}
			if data["stage"] == "installing" {
				installing = true
			}
		}
	}
	if restarted != valid || verified != valid || installing != valid {
		t.Errorf("restart=%v verified=%v installing=%v, want %v", restarted, verified, installing, valid)
	}
	b, e := os.ReadFile(binary)
	if e != nil || string(b) != "old binary" {
		t.Errorf("old binary changed: %q %v", b, e)
	}
	if !valid {
		b, e = os.ReadFile(binary + ".old")
		if e != nil || string(b) != "prior backup" {
			t.Errorf("backup changed: %q %v", b, e)
		}
		if _, err := os.Stat(binary + ".new"); !os.IsNotExist(err) {
			t.Errorf("staged binary remains: %v", err)
		}
	}
	if wantDownload && downloads == 0 {
		t.Errorf("binary was not downloaded")
	}
	if !wantDownload && downloads != 0 {
		t.Errorf("binary downloaded although the command had to be refused up front")
	}
	return message
}

func archChecksums(record string) map[string]string {
	return map[string]string{runtime.GOARCH: record}
}

func TestUpgradeAgentRefusesWithoutChecksums(t *testing.T) {
	msg := exerciseUpgrade(t, map[string]any{"checksums": nil}, false, false)
	if !strings.Contains(msg, "checksums") {
		t.Fatalf("expected the refusal to name the missing checksums, got %q", msg)
	}
}

func TestUpgradeAgentRefusesEmptyChecksums(t *testing.T) {
	exerciseUpgrade(t, map[string]any{"checksums": map[string]string{}}, false, false)
}

func TestUpgradeAgentRefusesChecksumsWithoutRunningArch(t *testing.T) {
	other := "amd64"
	if runtime.GOARCH == "amd64" {
		other = "arm64"
	}
	msg := exerciseUpgrade(t, map[string]any{"checksums": map[string]string{other: abcSHA256}}, false, false)
	if !strings.Contains(msg, runtime.GOARCH) {
		t.Fatalf("expected the refusal to name the running arch, got %q", msg)
	}
}

// The legacy checksumUrl is no longer a substitute for inline checksums and is
// never fetched.
func TestUpgradeAgentIgnoresChecksumURLWithoutChecksums(t *testing.T) {
	exerciseUpgrade(t, map[string]any{"checksumUrl": "http://127.0.0.1:9/checksum", "checksums": nil}, false, false)
}

func TestUpgradeAgentRefusesNonHTTPDownloadURL(t *testing.T) {
	for _, bad := range []string{"file:///etc/passwd", "ftp://example.com/agent", "", "   "} {
		exerciseUpgrade(t, map[string]any{"downloadUrl": bad, "checksums": archChecksums(abcSHA256)}, false, false)
	}
}

func TestUpgradeAgentChecksumRecords(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"bare", abcSHA256, true},
		{"GNU text", abcSHA256 + "  gost-arm64\n", true},
		{"GNU binary", abcSHA256 + " *gost-arm64\n", true},
		{"uppercase CRLF surrounding whitespace", " \t" + strings.ToUpper(abcSHA256) + "  gost-arm64\r\n", true},
		{"bare surrounding whitespace", "\r\n\t" + abcSHA256 + " \r\n", true},
		{"empty", "", false},
		{"whitespace", " \r\n\t", false},
		{"truncated", abcSHA256[:63], false},
		{"nonhex", "z" + abcSHA256[1:], false},
		{"mismatch", strings.Repeat("0", 64), false},
		{"missing GNU marker", abcSHA256 + " gost-arm64", false},
		{"invalid GNU marker", abcSHA256 + " ?gost-arm64", false},
		{"missing filename", abcSHA256 + " *", false},
		{"appended garbage", abcSHA256 + "garbage", false},
		{"embedded CR", abcSHA256 + "  gost\rarm64", false},
		{"NUL", abcSHA256 + "  gost\x00arm64", false},
		{"two bare digests", abcSHA256 + "\n" + abcSHA256, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A malformed record is refused before the download; only a well-formed
			// digest that does not match ("mismatch") is detected after it.
			wantDownload := tc.valid || tc.name == "mismatch"
			exerciseUpgrade(t, map[string]any{"checksums": archChecksums(tc.body)}, tc.valid, wantDownload)
		})
	}
}

// Nothing is fetched from checksumUrl even when it is present: the inline
// checksums are authoritative.
func TestUpgradeAgentNeverFetchesChecksumURL(t *testing.T) {
	fetched := false
	checksumServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched = true
		http.NotFound(w, r)
	}))
	defer checksumServer.Close()
	exerciseUpgrade(t, map[string]any{"checksumUrl": checksumServer.URL + "/checksum-{ARCH}", "checksums": archChecksums(abcSHA256)}, true, true)
	exerciseUpgrade(t, map[string]any{"checksumUrl": checksumServer.URL + "/checksum-{ARCH}", "checksums": archChecksums(strings.Repeat("00", 32))}, false, true)
	if fetched {
		t.Fatal("checksumUrl must never be fetched")
	}
}
