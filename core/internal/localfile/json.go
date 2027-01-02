// Package localfile writes private Tomo data alongside the last good version.
package localfile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// WriteJSON publishes a complete snapshot or leaves the previous one in place.
// Callers serialize updates and supply a fixed filename, not a user path.
func WriteJSON(dir, name string, value any, indent string) error {
	_, err := WriteJSONMeasured(dir, name, value, indent)
	return err
}

// WriteJSONMeasured writes a JSON snapshot atomically and returns bytes written.
func WriteJSONMeasured(dir, name string, value any, indent string) (int64, error) {
	if dir == "" {
		return 0, nil // In-memory store.
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(dir, "."+name+"-*.tmp")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	cw := &countingWriter{w: tmp}
	enc := json.NewEncoder(cw)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err = enc.Encode(value); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return cw.n, err
	}
	if closeErr != nil {
		return cw.n, closeErr
	}
	return cw.n, os.Rename(tmp.Name(), filepath.Join(dir, name))
}

// SyncDir flushes directory metadata after atomic renames so crash recovery
// observes newly published files on filesystems that support directory fsync.
// Only unsupported-FS errors (EINVAL/ENOTSUP/EOPNOTSUPP/EBADF) are ignored;
// real I/O errors (EIO/ENOSPC) are returned to callers.
func SyncDir(dir string) error {
	if dir == "" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil {
		if errors.Is(syncErr, syscall.EINVAL) || errors.Is(syncErr, syscall.ENOTSUP) || errors.Is(syncErr, syscall.EOPNOTSUPP) || errors.Is(syncErr, syscall.EBADF) {
			return closeErr
		}
		return syncErr
	}
	return closeErr
}

type countingWriter struct {
	w *os.File
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
