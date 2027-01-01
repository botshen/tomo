// Package localfile writes private Tomo data alongside the last good version.
package localfile

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// WriteJSON publishes a complete snapshot or leaves the previous one in place.
// Callers serialize updates and supply a fixed filename, not a user path.
func WriteJSON(dir, name string, value any, indent string) error {
	if dir == "" {
		return nil // In-memory store.
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+name+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	enc := json.NewEncoder(tmp)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err = enc.Encode(value); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}
