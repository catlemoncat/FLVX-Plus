// Package localconfig updates the agent's panel-integration file
// (config.json) without losing keys it does not know about and without
// leaving a truncated file behind when the process dies mid-write.
package localconfig

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// DefaultPath is the panel-integration config file, relative to the agent's
// working directory (the installer runs the agent from its install dir).
const DefaultPath = "config.json"

// Read returns the file's top-level object. A missing file yields an empty
// map; a file that exists but does not parse is an error so that a later
// Update cannot silently replace it.
func Read(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	values := map[string]any{}
	if len(data) == 0 {
		return values, nil
	}
	if err := json.Unmarshal(data, &values); err != nil {
		return nil, fmt.Errorf("解析 %s 失败: %w", path, err)
	}
	return values, nil
}

// Update merges changes into the file's top-level object and writes the
// result atomically: temp file in the same directory, 0600, fsync, rename.
// Keys not named in changes are preserved verbatim.
func Update(path string, changes map[string]any) error {
	values, err := Read(path)
	if err != nil {
		return err
	}
	for k, v := range changes {
		values[k] = v
	}
	data, err := json.MarshalIndent(values, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	committed = true
	return nil
}
