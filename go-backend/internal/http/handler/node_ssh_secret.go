package handler

import (
	"errors"
	"strings"

	"go-backend/internal/plus/totp"
	"go-backend/internal/security"
)

// SSH credentials for nftables nodes used to be stored in clear text. When the
// operator has set FLVX_PLUS_NOTIFICATION_KEY (the same key that protects the
// notification bot token) they are now sealed with AES-GCM before they reach
// the database. Values without the prefix are legacy plaintext and still load,
// so enabling the key never locks an existing deployment out of its nodes.
const (
	sshSecretPrefix  = "sealed:v1:"
	sshSecretPurpose = "flvx-node-ssh-secret"
)

func sshSecretKey() string { return notificationKey() }

func sshSecretCrypto() (*security.AESCrypto, bool) {
	key := strings.TrimSpace(sshSecretKey())
	if key == "" || !totp.KeyValid(key) {
		return nil, false
	}
	// The purpose string keeps this key stream separate from the other
	// consumers of the same environment variable.
	c, err := security.NewAESCrypto(sshSecretPurpose + ":" + key)
	if err != nil {
		return nil, false
	}
	return c, true
}

// sealSSHSecret encrypts a credential for storage. Empty values and values
// that are already sealed pass through unchanged; without a configured key the
// plaintext is returned, matching the previous behaviour.
func sealSSHSecret(plain string) (string, error) {
	if plain == "" || strings.HasPrefix(plain, sshSecretPrefix) {
		return plain, nil
	}
	c, ok := sshSecretCrypto()
	if !ok {
		return plain, nil
	}
	sealed, err := c.Encrypt([]byte(plain))
	if err != nil {
		return "", err
	}
	return sshSecretPrefix + sealed, nil
}

// openSSHSecret reverses sealSSHSecret. A sealed value with no usable key is
// an error rather than a silently wrong credential.
func openSSHSecret(stored string) (string, error) {
	if !strings.HasPrefix(stored, sshSecretPrefix) {
		return stored, nil
	}
	c, ok := sshSecretCrypto()
	if !ok {
		return "", errors.New("凭据已加密，但当前未设置有效的 FLVX_PLUS_NOTIFICATION_KEY")
	}
	plain, err := c.Decrypt(strings.TrimPrefix(stored, sshSecretPrefix))
	if err != nil {
		return "", errors.New("凭据解密失败，FLVX_PLUS_NOTIFICATION_KEY 可能已更换")
	}
	return string(plain), nil
}
