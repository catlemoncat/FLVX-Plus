package workspacebrand

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"strings"
	"unicode"
	"unicode/utf8"
)

const Key = "plus_shared_workspace_v1"
const prefix = "data:image/png;base64,"

type Brand struct {
	Name   string `json:"name"`
	Emblem string `json:"emblem"`
}

func Normalize(b Brand) (Brand, error) {
	b.Name = strings.TrimSpace(b.Name)
	if !utf8.ValidString(b.Name) || utf8.RuneCountInString(b.Name) > 40 {
		return Brand{}, errors.New("invalid workspace name")
	}
	for _, r := range b.Name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return Brand{}, errors.New("invalid workspace name")
		}
	}
	if b.Emblem == "" {
		return b, nil
	}
	if b.Name == "" || len(b.Emblem) > 220000 || !strings.HasPrefix(b.Emblem, prefix) {
		return Brand{}, errors.New("invalid workspace emblem")
	}
	data, e := base64.StdEncoding.DecodeString(strings.TrimPrefix(b.Emblem, prefix))
	if e != nil {
		return Brand{}, e
	}
	cfg, e := png.DecodeConfig(bytes.NewReader(data))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 128 || cfg.Height > 128 {
		return Brand{}, errors.New("invalid emblem dimensions")
	}
	im, e := png.Decode(bytes.NewReader(data))
	if e != nil {
		return Brand{}, e
	}
	var out bytes.Buffer
	if png.Encode(&out, im) != nil {
		return Brand{}, errors.New("invalid emblem")
	}
	b.Emblem = prefix + base64.StdEncoding.EncodeToString(out.Bytes())
	if len(b.Emblem) > 220000 {
		return Brand{}, errors.New("emblem too large")
	}
	return b, nil
}
func Parse(raw string) (Brand, error) {
	if raw == "" {
		return Brand{}, nil
	}
	if len(raw) > 224000 {
		return Brand{}, errors.New("workspace too large")
	}
	var b Brand
	if e := json.Unmarshal([]byte(raw), &b); e != nil {
		return Brand{}, e
	}
	return Normalize(b)
}
