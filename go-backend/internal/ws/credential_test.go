package ws

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-backend/internal/auth"
	"go-backend/internal/store/repo"

	"github.com/gorilla/websocket"
)

func TestWSCredentialPrefersHeadersOverQuery(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/system-info?type=1&secret=from-query", nil)
	if got := wsCredential(req); got != "from-query" {
		t.Fatalf("legacy query fallback = %q", got)
	}

	req.Header.Set("Sec-WebSocket-Protocol", "flvx-auth, flvx-token.from-subprotocol")
	if got := wsCredential(req); got != "from-subprotocol" {
		t.Fatalf("subprotocol token = %q", got)
	}

	req.Header.Set("Authorization", "Bearer from-authorization")
	if got := wsCredential(req); got != "from-authorization" {
		t.Fatalf("authorization header = %q", got)
	}

	req.Header.Set(wsNodeSecretHeader, "from-node-header")
	if got := wsCredential(req); got != "from-node-header" {
		t.Fatalf("node secret header = %q", got)
	}
}

func TestWSResponseHeaderEchoesAuthSubprotocolOnlyWhenOffered(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/system-info?type=0", nil)
	if h := wsResponseHeader(req); h != nil {
		t.Fatalf("no subprotocol offered, got %v", h)
	}
	req.Header.Set("Sec-WebSocket-Protocol", "flvx-token.abc, flvx-auth")
	if h := wsResponseHeader(req); h.Get("Sec-WebSocket-Protocol") != wsAuthSubprotocol {
		t.Fatalf("expected %s to be selected, got %v", wsAuthSubprotocol, h)
	}
}

// A browser client authenticates through the subprotocol and the handshake
// completes with the server selecting "flvx-auth".
func TestServeHTTPAcceptsMonitorTokenViaSubprotocol(t *testing.T) {
	secret := "unit-test-secret"
	token, err := auth.GenerateToken(2, "normal_user", 1, secret)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	r, err := repo.Open(t.TempDir() + "/monitor.db")
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	defer r.Close()
	if err := r.InsertMonitorPermission(2, 123); err != nil {
		t.Fatalf("insert permission: %v", err)
	}

	server := NewServer(r, secret)
	server.SetUserAuthStateLookup(func(userID int64) (*auth.UserAuthState, error) {
		return &auth.UserAuthState{ID: userID, RoleID: 1, Status: 1, PasswordChangedAt: 0}, nil
	})

	ts := httptest.NewServer(server)
	defer ts.Close()

	dialer := *websocket.DefaultDialer
	dialer.Subprotocols = []string{wsAuthSubprotocol, wsTokenSubprotocolPrefix + token}
	conn, resp, err := dialer.Dial("ws"+strings.TrimPrefix(ts.URL, "http")+"/system-info?type=0", nil)
	if err != nil {
		if resp != nil {
			t.Fatalf("dial websocket error = %v, status=%d", err, resp.StatusCode)
		}
		t.Fatalf("dial websocket error = %v", err)
	}
	defer conn.Close()
	if conn.Subprotocol() != wsAuthSubprotocol {
		t.Fatalf("server selected subprotocol %q, want %q", conn.Subprotocol(), wsAuthSubprotocol)
	}

	// Without any credential the handshake must still be refused.
	_, resp, err = websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(ts.URL, "http")+"/system-info?type=0", nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected forbidden without credential, err=%v resp=%v", err, resp)
	}
}
