package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Only full-access tasks may inspect a second checkout. Anchor reads to the
// named directory, never to a common ancestor of the two projects.
func sourcePath(dir, path, goal string, full bool) (string, string, error) {
	if !filepath.IsAbs(dir) || path == "" || strings.ContainsRune(path, 0) {
		return "", "", ErrDenied
	}
	path = filepath.Clean(path)
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(dir, path)
		if err == nil && filepath.IsLocal(rel) {
			path = rel
		} else {
			if !full {
				return "", "", ErrDenied
			}
			named := ""
			for _, token := range strings.FieldsFunc(goal, func(r rune) bool { return strings.ContainsRune(" \t\n\r\x60\"'()[]，。；：（）「」", r) }) {
				if !filepath.IsAbs(token) {
					continue
				}
				candidate := filepath.Clean(token)
				if filepath.Dir(candidate) == candidate || len(candidate) <= len(named) {
					continue
				}
				if rel, err := filepath.Rel(candidate, path); err == nil && filepath.IsLocal(rel) {
					named = candidate
				}
			}
			if named == "" {
				return "", "", ErrDenied
			}
			dir = named
			path, _ = filepath.Rel(dir, path)
		}
	}
	if !filepath.IsLocal(path) {
		return "", "", ErrDenied
	}
	return dir, filepath.ToSlash(path), nil
}

func inspectSource(ctx context.Context, dir string, full bool, goal string, raw json.RawMessage) (string, error) {
	var a struct {
		Action     string `json:"action"`
		Path       string `json:"path"`
		Query      string `json:"query"`
		Line       int    `json:"line"`
		Limit      int    `json:"limit"`
		ArtifactID string `json:"artifact_id"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return "", err
	}
	if a.Action != "search" && a.Action != "read" && a.Action != "list" {
		return "", fmt.Errorf("%w: tomo_files action must be read, list, or search", ErrInvalid)
	}
	if a.Path == "" {
		return "", fmt.Errorf("%w: tomo_files requires path (use \".\" for project root)", ErrInvalid)
	}
	if a.Line < 0 || a.Limit < 0 {
		return "", fmt.Errorf("%w: tomo_files line and limit must be >= 0", ErrInvalid)
	}
	if a.Limit > artifactMaxLimit {
		a.Limit = artifactMaxLimit
	}
	if len(a.Query) > 512 {
		return "", fmt.Errorf("%w: tomo_files query must be <= 512 bytes", ErrInvalid)
	}
	if a.Action == "search" && a.Query == "" {
		return "", fmt.Errorf("%w: tomo_files search requires a non-empty query", ErrInvalid)
	}
	project := dir
	dir, path, err := sourcePath(dir, a.Path, goal, full)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", errors.New("cannot open project directory")
	}
	defer root.Close()
	if dir != project {
		marker, err := root.Lstat(".git")
		if err != nil || !(marker.IsDir() || marker.Mode().IsRegular()) {
			return "", errors.New("outside the workspace, specify a Git checkout root in the assignment")
		}
	}
	for prefix := path; prefix != "."; prefix = filepath.ToSlash(filepath.Dir(prefix)) {
		info, err := root.Lstat(filepath.FromSlash(prefix))
		if err != nil || info.Mode()&os.ModeSymlink != 0 || strings.HasPrefix(info.Name(), ".") {
			return "", errors.New("use an existing non-hidden source path, without symlinks")
		}
	}
	var out strings.Builder
	remaining, entries := 16<<20, 5000
	const fileLimit = 2 << 20
	err = fs.WalkDir(root.FS(), path, func(name string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries--
		if entries < 0 || out.Len() >= 16000 {
			return fs.SkipAll
		}
		if walkErr != nil {
			if name == path {
				return walkErr
			}
			return nil
		}
		if name != path && (strings.HasPrefix(d.Name(), ".") || d.Type()&os.ModeSymlink != 0 || d.Name() == "node_modules") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if a.Action == "list" {
			if name == path {
				if !d.IsDir() {
					return errors.New("list requires a directory")
				}
				return nil
			}
			out.WriteString(d.Name())
			if d.IsDir() {
				out.WriteString("/\n")
				return fs.SkipDir
			}
			out.WriteByte('\n')
			return nil
		}
		if d.IsDir() {
			if a.Action == "read" {
				return errors.New("read requires a file")
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		f, err := root.Open(filepath.FromSlash(name))
		if err != nil {
			if name == path {
				return err
			}
			return nil
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > fileLimit {
			if name == path {
				return errors.New("expected a regular text file up to 2 MiB")
			}
			return nil
		}
		data, err := io.ReadAll(io.LimitReader(f, fileLimit+1))
		remaining -= len(data)
		if remaining < 0 {
			return fs.SkipAll
		}
		if err != nil || len(data) > fileLimit || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			if name == path {
				return errors.New("cannot read as UTF-8 text")
			}
			return nil
		}
		readLines := 0
		limitHit := false
		for n := 1; len(data) > 0; n++ {
			line, rest, _ := bytes.Cut(data, []byte("\n"))
			data = rest
			if a.Action == "read" && n < a.Line || a.Action == "search" && !bytes.Contains(line, []byte(a.Query)) {
				continue
			}
			if a.Action == "search" {
				fmt.Fprintf(&out, "%s:", name)
			}
			if len(line) > 1200 {
				line = []byte(strings.ToValidUTF8(string(line[:1200]), "") + "…")
			}
			fmt.Fprintf(&out, "%d:%s\n", n, line)
			readLines++
			if a.Action == "read" && a.Limit > 0 && readLines >= a.Limit {
				if len(data) > 0 {
					limitHit = true
				}
				return fs.SkipAll
			}
			if out.Len() >= 16000 {
				return fs.SkipAll
			}
		}
		if limitHit {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if remaining < 0 || entries < 0 || out.Len() >= 16000 {
		out.WriteString("[truncated: narrow the path or continue with line and limit]\n")
	}
	if out.Len() == 0 {
		return "(no results)", nil
	}
	return out.String(), nil
}
