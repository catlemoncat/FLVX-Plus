package workspacebrand

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestBrandValidation(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 128, 128)))
	raw := prefix + base64.StdEncoding.EncodeToString(buf.Bytes())
	b, e := Normalize(Brand{" 网络工作台 ", raw})
	if e != nil || b.Name != "网络工作台" || !strings.HasPrefix(b.Emblem, prefix) {
		t.Fatal(e)
	}
	for _, bad := range []Brand{{"a", "https://example.com/logo"}, {"a", "data:image/svg+xml;base64,AA"}, {"a\n", "invalid"}, {strings.Repeat("网", 41), ""}, {"", raw}} {
		if _, e := Normalize(bad); e == nil {
			t.Fatal("invalid brand accepted")
		}
	}
	buf.Reset()
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 129, 128)))
	if _, e := Normalize(Brand{"a", prefix + base64.StdEncoding.EncodeToString(buf.Bytes())}); e == nil {
		t.Fatal("oversized image accepted")
	}
}
