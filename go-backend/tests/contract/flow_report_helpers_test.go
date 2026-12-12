package contract_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go-backend/internal/security"
)

// encryptedFlowRequest builds a /flow/upload request the way a current agent
// sends it: body sealed with the node secret, a fresh timestamp, and the secret
// in the X-Node-Secret header rather than the query string.
func encryptedFlowRequest(t *testing.T, nodeSecret string, plain []byte) *http.Request {
	t.Helper()
	crypto, err := security.NewAESCrypto(nodeSecret)
	if err != nil {
		t.Fatalf("aes: %v", err)
	}
	sealed, err := crypto.Encrypt(plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	envelope, err := json.Marshal(map[string]interface{}{
		"encrypted": true,
		"data":      sealed,
		"timestamp": time.Now().Unix(),
	})
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/flow/upload", bytes.NewReader(envelope))
	req.Header.Set("X-Node-Secret", nodeSecret)
	return req
}

func TestFlowUploadRejectsPlaintextAndStaleReports(t *testing.T) {
	router, repo := setupContractRouter(t, "monitoring-jwt-secret")
	now := time.Now().UnixMilli()
	nodeSecret := "node-secret-reject"
	if err := repo.DB().Exec(`INSERT INTO node (name, secret, server_ip, port, tcp_listen_addr, udp_listen_addr, created_time, status) VALUES ('n', ?, '127.0.0.1', '10000-10010', '[::]', '[::]', ?, 1)`, nodeSecret, now).Error; err != nil {
		t.Fatalf("seed node: %v", err)
	}
	plain, _ := json.Marshal([]map[string]interface{}{{"n": "1_1_0", "u": 1, "d": 1}})

	// Plaintext body: accepted with 200 (agents must not retry forever) but
	// nothing is recorded and the log explains why.
	req := httptest.NewRequest(http.MethodPost, "/flow/upload", bytes.NewReader(plain))
	req.Header.Set("X-Node-Secret", nodeSecret)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("plaintext: expected 200, got %d", res.Code)
	}

	// Stale encrypted report (replayed from an hour ago) is dropped too.
	crypto, _ := security.NewAESCrypto(nodeSecret)
	sealed, _ := crypto.Encrypt(plain)
	stale, _ := json.Marshal(map[string]interface{}{"encrypted": true, "data": sealed, "timestamp": time.Now().Add(-time.Hour).Unix()})
	req = httptest.NewRequest(http.MethodPost, "/flow/upload", bytes.NewReader(stale))
	req.Header.Set("X-Node-Secret", nodeSecret)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("stale: expected 200, got %d", res.Code)
	}
	var count int64
	if err := repo.DB().Raw(`SELECT COUNT(*) FROM tunnel_metric`).Scan(&count).Error; err == nil && count != 0 {
		t.Fatalf("expected no metrics recorded from rejected reports, got %d", count)
	}
}
