// Package totp implements RFC 6238 SHA-1 / 6 digit / 30 second codes and
// purpose-bound authenticated encryption for enrollment and stored secrets.
package totp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"
)

var ErrInvalid = errors.New("invalid TOTP data")
var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func NewSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return b32.EncodeToString(b), nil
}
func Code(secret string, step int64) (string, error) {
	key, err := b32.DecodeString(secret)
	if err != nil || len(key) != 20 || step < 0 {
		return "", ErrInvalid
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	h := hmac.New(sha1.New, key)
	h.Write(msg[:])
	sum := h.Sum(nil)
	off := int(sum[len(sum)-1] & 15)
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000), nil
}

// Verify returns the newest matching counter in the +/- one step window.
// The caller MUST atomically compare and persist it before issuing a session.
func Verify(secret, code string, now time.Time, last int64) (int64, error) {
	if len(code) != 6 {
		return 0, ErrInvalid
	}
	for i := range code {
		if code[i] < '0' || code[i] > '9' {
			return 0, ErrInvalid
		}
	}
	step := now.Unix() / 30
	for _, s := range []int64{step + 1, step, step - 1} {
		if s <= last {
			continue
		}
		want, err := Code(secret, s)
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return s, nil
		}
	}
	return 0, ErrInvalid
}
func aead(encodedKey string) (cipher.AEAD, error) {
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil || len(key) != 32 {
		return nil, ErrInvalid
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}
func KeyValid(key string) bool { _, err := aead(key); return err == nil }
func Seal(key, purpose string, plain []byte) (string, error) {
	a, err := aead(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(a.Seal(nonce, nonce, plain, []byte(purpose))), nil
}
func Open(key, purpose, sealed string) ([]byte, error) {
	a, err := aead(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) > 4096 {
		return nil, ErrInvalid
	}
	b, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil || len(b) < a.NonceSize()+a.Overhead() {
		return nil, ErrInvalid
	}
	return a.Open(nil, b[:a.NonceSize()], b[a.NonceSize():], []byte(purpose))
}
