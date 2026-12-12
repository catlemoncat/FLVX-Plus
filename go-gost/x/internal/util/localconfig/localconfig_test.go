package localconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestUpdatePreservesUnknownKeysAndWritesAtomically(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	original := `{"addr":"panel.example.com:443","secret":"s","http":1,"tls":0,"socks":1,"custom":{"keep":true}}`
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}

	if err := Update(path, map[string]any{"http": 0, "scheme": "https"}); err != nil {
		t.Fatal(err)
	}

	values, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if values["addr"] != "panel.example.com:443" || values["secret"] != "s" {
		t.Fatalf("known keys lost: %#v", values)
	}
	if values["http"] != float64(0) || values["tls"] != float64(0) || values["socks"] != float64(1) {
		t.Fatalf("protocol switches wrong: %#v", values)
	}
	if values["scheme"] != "https" {
		t.Fatalf("new key missing: %#v", values)
	}
	custom, ok := values["custom"].(map[string]any)
	if !ok || custom["keep"] != true {
		t.Fatalf("unknown key dropped: %#v", values)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}

func TestUpdateCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := Update(path, map[string]any{"scheme": "http"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]any
	if err := json.Unmarshal(data, &values); err != nil || values["scheme"] != "http" {
		t.Fatalf("unexpected file contents %s: %v", data, err)
	}
}

func TestUpdateRefusesToReplaceCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Update(path, map[string]any{"scheme": "http"}); err == nil {
		t.Fatal("corrupt config must not be overwritten")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "{not json" {
		t.Fatalf("corrupt file was modified: %q", data)
	}
}
