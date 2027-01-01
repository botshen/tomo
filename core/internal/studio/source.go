package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// buildSource takes the working tree as it is, including new files that
// have not been staged. Only the Go and NSH inputs are copied. The checkout,
// its Git index and the two services' data directories stay untouched.
func buildSource(root string, includeUI bool, run func(dir, digest string) error) error {
	tmp, err := os.MkdirTemp("", "tomo-source-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	sum, err := sourceDigest(root, tmp, includeUI)
	if err != nil {
		return err
	}
	// Edits during the short copy could have made a mixed snapshot.
	// Later edits are fine: compilers read the verified private copy.
	check, err := sourceDigest(root, "", includeUI)
	if err != nil {
		return err
	}
	if sum != check {
		return errors.New("source changed while preparing the build; retry after saving")
	}
	return run(tmp, sum)
}

func sourceDigest(root, destination string, includeUI bool) (string, error) {
	hash := sha256.New()
	parts := []string{"core"}
	if includeUI {
		parts = append(parts, "app")
	}
	for _, part := range parts {
		err := filepath.WalkDir(filepath.Join(root, part), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "dist" {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if destination != "" {
					return os.Mkdir(filepath.Join(destination, rel), 0700)
				}
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("expected regular source file at %s", rel)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(hash, "%s\x00%d\x00", filepath.ToSlash(rel), len(data))
			hash.Write(data)
			if destination != "" {
				return os.WriteFile(filepath.Join(destination, rel), data, 0600)
			}
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// The short hash in status can be compared with the one printed by dev test.
// Allow older installations that predate source fingerprints.
func sourceLabel(runtime, release string) string {
	if release == "" {
		return ""
	}
	sum, err := os.ReadFile(filepath.Join(runtime, release, "source.sha256"))
	if err != nil || len(sum) < 12 {
		return ""
	}
	if _, err := hex.DecodeString(string(sum[:12])); err != nil {
		return ""
	}
	return string(sum[:12])
}
