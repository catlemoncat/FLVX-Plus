package socket

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestReplayGuardRejectsDuplicateRequestID(t *testing.T) {
	g := &replayGuard{maxSkew: time.Minute}
	now := time.Now()
	if reason := g.check("req-1", now.UnixMilli(), now); reason != "" {
		t.Fatalf("first delivery must pass, got %q", reason)
	}
	if reason := g.check("req-1", now.UnixMilli(), now.Add(time.Second)); reason == "" {
		t.Fatal("replayed requestId must be rejected")
	}
	if reason := g.check("req-2", now.UnixMilli(), now.Add(time.Second)); reason != "" {
		t.Fatalf("different requestId must pass, got %q", reason)
	}
}

func TestReplayGuardRejectsStaleAndFutureTimestamps(t *testing.T) {
	g := &replayGuard{maxSkew: time.Minute}
	now := time.Now()
	if reason := g.check("old", now.Add(-2*time.Minute).UnixMilli(), now); reason == "" || !strings.Contains(reason, "时间同步") {
		t.Fatalf("stale command must be rejected with a clock hint, got %q", reason)
	}
	if reason := g.check("future", now.Add(2*time.Minute).UnixMilli(), now); reason == "" {
		t.Fatal("future-dated command must be rejected")
	}
	if reason := g.check("fresh", now.Add(-30*time.Second).UnixMilli(), now); reason != "" {
		t.Fatalf("command inside the skew window must pass, got %q", reason)
	}
}

// The panel always sends ts and requestId inside the encrypted payload; a
// command without them cannot be checked for replay and is refused.
func TestReplayGuardFailsClosedWithoutTimestampOrRequestID(t *testing.T) {
	g := &replayGuard{maxSkew: time.Minute}
	now := time.Now()
	if reason := g.check("no-ts", 0, now); reason == "" || !strings.Contains(reason, "ts") {
		t.Fatalf("command without ts must be rejected with a clear message, got %q", reason)
	}
	if reason := g.check("negative-ts", -5, now); reason == "" {
		t.Fatal("command with a negative ts must be rejected")
	}
	if reason := g.check("", now.UnixMilli(), now); reason == "" || !strings.Contains(reason, "requestId") {
		t.Fatalf("command without requestId must be rejected with a clear message, got %q", reason)
	}
	if reason := g.check("   ", now.UnixMilli(), now); reason == "" {
		t.Fatal("blank requestId must be rejected")
	}
	// A rejected command must not consume its requestId.
	if reason := g.check("no-ts", now.UnixMilli(), now); reason != "" {
		t.Fatalf("requestId of a rejected command must still be usable, got %q", reason)
	}
}

func TestReplayGuardForgetsRequestIDsAfterMemoryWindow(t *testing.T) {
	g := &replayGuard{maxSkew: time.Minute}
	now := time.Now()
	g.check("req", now.UnixMilli(), now)
	later := now.Add(3 * time.Minute)
	if reason := g.check("req", later.UnixMilli(), later); reason != "" {
		t.Fatalf("requestId older than the memory window must be forgotten, got %q", reason)
	}
}

// A replayed envelope must produce a failure response instead of re-running
// the mutation.
func TestRejectReplayedCommandSendsFailureResponse(t *testing.T) {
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

	reporter := &WebSocketReporter{ctx: context.Background(), conn: conn, connected: true}
	reporter.replay.maxSkew = time.Minute
	message, _ := json.Marshal(map[string]any{"type": "DeleteService", "requestId": "7_1", "ts": time.Now().UnixMilli(), "data": []string{"svc"}})

	if reporter.rejectReplayedCommand(message) {
		t.Fatal("first delivery must not be rejected")
	}
	if !reporter.rejectReplayedCommand(message) {
		t.Fatal("second delivery of the same envelope must be rejected")
	}

	reader.SetReadDeadline(time.Now().Add(2 * time.Second))
	var response CommandResponse
	if err := reader.ReadJSON(&response); err != nil {
		t.Fatal(err)
	}
	if response.Type != "DeleteServiceResponse" || response.Success || response.RequestId != "7_1" {
		t.Fatalf("unexpected rejection response: %+v", response)
	}

	// A command without ts is refused up front with a failure response.
	legacy, _ := json.Marshal(map[string]any{"type": "DeleteService", "requestId": "legacy", "data": []string{"svc"}})
	if !reporter.rejectReplayedCommand(legacy) {
		t.Fatal("command without ts must be rejected")
	}
	if err := reader.ReadJSON(&response); err != nil {
		t.Fatal(err)
	}
	if response.Success || response.RequestId != "legacy" || !strings.Contains(response.Message, "ts") {
		t.Fatalf("unexpected rejection response: %+v", response)
	}
}
