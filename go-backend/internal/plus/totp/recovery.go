package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
)

const RecoveryCount = 10

// Accept only 128-bit hexadecimal codes in compact or canonical grouped form.
func normalizeRecovery(code string) (string, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) == 39 {
		for i := 4; i < 39; i += 5 {
			if code[i] != '-' {
				return "", ErrInvalid
			}
		}
		code = strings.ReplaceAll(code, "-", "")
	}
	if len(code) != 32 {
		return "", ErrInvalid
	}
	if _, err := hex.DecodeString(code); err != nil {
		return "", ErrInvalid
	}
	return code, nil
}
func recoveryDigest(key, purpose, code string) (string, error) {
	k, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(k) != 32 {
		return "", ErrInvalid
	}
	c, err := normalizeRecovery(code)
	if err != nil {
		return "", err
	}
	h := hmac.New(sha256.New, k)
	h.Write([]byte("flvx-recovery-v1\x00" + purpose + "\x00" + c))
	return hex.EncodeToString(h.Sum(nil)), nil
}
func recoveryList(stored string) ([]string, error) {
	if stored == "" {
		return []string{}, nil
	}
	if len(stored) > 1024 {
		return nil, ErrInvalid
	}
	var list []string
	if json.Unmarshal([]byte(stored), &list) != nil || list == nil || len(list) > RecoveryCount {
		return nil, ErrInvalid
	}
	seen := map[string]bool{}
	for _, d := range list {
		if len(d) != 64 || seen[d] {
			return nil, ErrInvalid
		}
		if _, err := hex.DecodeString(d); err != nil {
			return nil, ErrInvalid
		}
		seen[d] = true
	}
	return list, nil
}
func RemainingRecovery(stored string) (int, error) {
	list, err := recoveryList(stored)
	return len(list), err
}
func NewRecovery(key, purpose string) ([]string, string, error) {
	if !KeyValid(key) || purpose == "" {
		return nil, "", ErrInvalid
	}
	codes := make([]string, 0, RecoveryCount)
	list := make([]string, 0, RecoveryCount)
	seen := map[string]bool{}
	for len(codes) < RecoveryCount {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return nil, "", err
		}
		s := hex.EncodeToString(raw[:])
		if seen[s] {
			continue
		}
		seen[s] = true
		d, err := recoveryDigest(key, purpose, s)
		if err != nil {
			return nil, "", err
		}
		groups := make([]string, 0, 8)
		for i := 0; i < len(s); i += 4 {
			groups = append(groups, s[i:i+4])
		}
		codes = append(codes, strings.ToUpper(strings.Join(groups, "-")))
		list = append(list, d)
	}
	b, err := json.Marshal(list)
	return codes, string(b), err
}

// ConsumeRecovery only computes the new list. The caller MUST CAS the old
// account snapshot and persist the new list before accepting authentication.
func ConsumeRecovery(key, purpose, stored, code string) (string, error) {
	list, err := recoveryList(stored)
	if err != nil {
		return "", err
	}
	digest, err := recoveryDigest(key, purpose, code)
	if err != nil {
		return "", err
	}
	match := -1
	for i, d := range list {
		if subtle.ConstantTimeCompare([]byte(digest), []byte(d)) == 1 {
			match = i
		}
	}
	if match < 0 {
		return "", ErrInvalid
	}
	list = append(list[:match], list[match+1:]...)
	b, err := json.Marshal(list)
	return string(b), err
}
