package handler

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func TestSSHSecretRoundTripWithKey(t *testing.T) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLVX_PLUS_NOTIFICATION_KEY", base64.StdEncoding.EncodeToString(raw))

	sealed, err := sealSSHSecret("-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n")
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if !strings.HasPrefix(sealed, sshSecretPrefix) || strings.Contains(sealed, "BEGIN OPENSSH") {
		t.Fatalf("expected sealed value, got %q", sealed)
	}
	again, err := sealSSHSecret(sealed)
	if err != nil || again != sealed {
		t.Fatalf("sealing twice must be a no-op, got %q err=%v", again, err)
	}
	plain, err := openSSHSecret(sealed)
	if err != nil || plain != "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n" {
		t.Fatalf("open: %q err=%v", plain, err)
	}
	if got, err := openSSHSecret("legacy-plaintext"); err != nil || got != "legacy-plaintext" {
		t.Fatalf("legacy plaintext must pass through, got %q err=%v", got, err)
	}
}

func TestSSHSecretWithoutKeyStaysPlaintextAndRefusesSealed(t *testing.T) {
	t.Setenv("FLVX_PLUS_NOTIFICATION_KEY", "")
	if got, err := sealSSHSecret("pw"); err != nil || got != "pw" {
		t.Fatalf("expected plaintext passthrough, got %q err=%v", got, err)
	}
	if _, err := openSSHSecret(sshSecretPrefix + "AAAA"); err == nil {
		t.Fatal("expected error opening a sealed value without a key")
	}
}
