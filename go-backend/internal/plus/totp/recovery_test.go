package totp

import (
	"encoding/base64"
	"strings"
	"testing"
)

func recoveryTestKey() string {
	return base64.StdEncoding.EncodeToString([]byte(strings.Repeat("R", 32)))
}
func TestRecoveryGenerationAndOneUse(t *testing.T) {
	key := recoveryTestKey()
	codes, stored, err := NewRecovery(key, "account:1")
	if err != nil || len(codes) != 10 {
		t.Fatal(err, len(codes))
	}
	seen := map[string]bool{}
	for i, c := range codes {
		if len(c) != 39 || seen[c] || strings.Contains(stored, c) || strings.Contains(stored, strings.ToLower(strings.ReplaceAll(c, "-", ""))) {
			t.Fatal("unsafe code storage or duplicate")
		}
		seen[c] = true
		if n, e := RemainingRecovery(stored); n != 10-i || e != nil {
			t.Fatal(n, e)
		}
		next, e := ConsumeRecovery(key, "account:1", stored, strings.ToLower(c))
		if e != nil {
			t.Fatal(e)
		}
		if _, e := ConsumeRecovery(key, "account:1", next, c); e == nil {
			t.Fatal("replay accepted")
		}
		stored = next
	}
	if n, e := RemainingRecovery(stored); n != 0 || e != nil {
		t.Fatal(n, e)
	}
}
func TestRecoveryAccountAndKeyBinding(t *testing.T) {
	key := recoveryTestKey()
	codes, stored, e := NewRecovery(key, "account:1")
	if e != nil {
		t.Fatal(e)
	}
	for _, pair := range [][2]string{{key, "account:2"}, {base64.StdEncoding.EncodeToString(make([]byte, 32)), "account:1"}, {"bad", "account:1"}} {
		if _, e := ConsumeRecovery(pair[0], pair[1], stored, codes[0]); e == nil {
			t.Fatal("wrong context/key accepted")
		}
	}
	if _, _, e := NewRecovery("bad", "account:1"); e == nil {
		t.Fatal("invalid key accepted")
	}
}
func TestRecoveryRotateAndLegacy(t *testing.T) {
	key := recoveryTestKey()
	old, _, e := NewRecovery(key, "a")
	if e != nil {
		t.Fatal(e)
	}
	fresh, stored, e := NewRecovery(key, "a")
	if e != nil {
		t.Fatal(e)
	}
	for _, c := range old {
		if _, e := ConsumeRecovery(key, "a", stored, c); e == nil {
			t.Fatal("old code accepted")
		}
	}
	if _, e := ConsumeRecovery(key, "a", stored, strings.ReplaceAll(fresh[0], "-", "")); e != nil {
		t.Fatal(e)
	}
	if n, e := RemainingRecovery(""); n != 0 || e != nil {
		t.Fatal("legacy", n, e)
	}
	if _, e := ConsumeRecovery(key, "a", "", fresh[0]); e == nil {
		t.Fatal("legacy no recovery accepted")
	}
}
func TestRecoveryRejectMalformed(t *testing.T) {
	key := recoveryTestKey()
	codes, stored, e := NewRecovery(key, "a")
	if e != nil {
		t.Fatal(e)
	}
	for _, c := range []string{"", "123456", strings.Repeat("x", 32), codes[0] + "-", strings.Replace(codes[0], "-", "_", 1)} {
		if _, e := ConsumeRecovery(key, "a", stored, c); e == nil {
			t.Fatal("malformed accepted")
		}
	}
	for _, s := range []string{"null", "[1]", "[\"abc\"]", strings.Repeat("x", 1025)} {
		if _, e := RemainingRecovery(s); e == nil {
			t.Fatal("bad stored data accepted")
		}
	}
}
