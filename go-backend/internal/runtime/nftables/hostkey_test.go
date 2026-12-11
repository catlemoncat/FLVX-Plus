package nftables

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func testHostKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestHostKeyCallbackRecordsOnFirstUseAndRejectsChange(t *testing.T) {
	first := testHostKey(t)
	var recorded string
	cb := hostKeyCallback(SSHConfig{OnHostKey: func(key string) error { recorded = key; return nil }})
	if err := cb("node", nil, first); err != nil {
		t.Fatalf("first use must be accepted: %v", err)
	}
	if !strings.HasPrefix(recorded, "ssh-ed25519 ") {
		t.Fatalf("expected authorized_keys format, got %q", recorded)
	}

	pinned := hostKeyCallback(SSHConfig{HostKey: recorded})
	if err := pinned("node", nil, first); err != nil {
		t.Fatalf("same key must be accepted: %v", err)
	}
	if err := pinned("node", nil, testHostKey(t)); err == nil || !strings.Contains(err.Error(), "主机密钥") {
		t.Fatalf("changed key must be rejected, got %v", err)
	}
}

func TestBuildSSHClientConfigNoLongerIgnoresHostKeys(t *testing.T) {
	cfg, err := buildSSHClientConfig(SSHConfig{Host: "h", Username: "u", AuthType: "password", Password: "p", HostKey: "ssh-ed25519 AAAA"})
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.HostKeyCallback("h", nil, testHostKey(t)); err == nil {
		t.Fatal("expected pinned client config to reject an unknown host key")
	}
}
