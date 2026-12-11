package totp

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

const vector = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestRFC6238(t *testing.T) {
	for _, v := range []struct {
		sec  int64
		want string
	}{{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"}, {1234567890, "005924"}, {2000000000, "279037"}, {20000000000, "353130"}} {
		got, e := Code(vector, v.sec/30)
		if e != nil || got != v.want {
			t.Fatalf("%v %s %v", v, got, e)
		}
	}
}
func TestWindowReplay(t *testing.T) {
	now := time.Unix(3000, 0)
	for _, s := range []int64{99, 100, 101} {
		c, _ := Code(vector, s)
		got, e := Verify(vector, c, now, 98)
		if e != nil || got != s {
			t.Fatal(s, got, e)
		}
		if _, e = Verify(vector, c, now, s); e == nil {
			t.Fatal("replay")
		}
	}
	c, _ := Code(vector, 97)
	if _, e := Verify(vector, c, now, 0); e == nil {
		t.Fatal("old code")
	}
}
func TestInvalid(t *testing.T) {
	for _, c := range []string{"", "12345", "1234567", "１２３４５６", "abc123"} {
		if _, e := Verify(vector, c, time.Now(), 0); e == nil {
			t.Fatal(c)
		}
	}
	if _, e := Code("bad", 1); e == nil {
		t.Fatal("bad key")
	}
}
func TestSeal(t *testing.T) {
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	s, e := Seal(key, "secret:1", []byte(vector))
	if e != nil {
		t.Fatal(e)
	}
	s2, _ := Seal(key, "secret:1", []byte(vector))
	if s == s2 {
		t.Fatal("nonce reuse")
	}
	b, e := Open(key, "secret:1", s)
	if e != nil || string(b) != vector {
		t.Fatal(e)
	}
	for _, p := range []string{"secret:2", "enroll:1"} {
		if _, e = Open(key, p, s); e == nil {
			t.Fatal("wrong context")
		}
	}
	if _, e = Open(key, "secret:1", s[:len(s)-3]+"AAA"); e == nil {
		t.Fatal("tampered")
	}
	if KeyValid("") {
		t.Fatal("empty key")
	}
}
func TestNewSecret(t *testing.T) {
	a, e := NewSecret()
	b, _ := NewSecret()
	if e != nil || len(a) != 32 || a == b {
		t.Fatal("random secret")
	}
}
