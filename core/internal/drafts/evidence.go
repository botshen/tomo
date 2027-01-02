package drafts

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
)

// ProofState is deliberately transient. Never keep a copy of the project,
// shell output or file content in Tomo. Git only enumerates names and index
// entries here. No staging, filters, hooks, checkout or diff drivers.
type ProofState struct {
	Head  string
	Sum   [32]byte
	Files int
}

func (p ProofState) Hex() string { return hex.EncodeToString(p.Sum[:]) }

const maxSourceBytes = 256 << 20

func Measure(ctx context.Context, dir string, citations []model.Evidence) (ProofState, error) {
	var state ProofState
	if !filepath.IsAbs(dir) {
		return state, ErrProject
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return state, ErrProject
	}
	top, err := git(ctx, dir, "", 8192, "rev-parse", "--show-toplevel")
	if err != nil || strings.TrimSuffix(string(top), "\n") != dir {
		return state, ErrProject
	}
	// Unborn repositories are reviewable too.
	head, err := git(ctx, dir, "", 128, "rev-parse", "--revs-only", "HEAD")
	if err != nil {
		return state, ErrProject
	}
	state.Head = strings.TrimSpace(string(head))
	index, err := git(ctx, dir, "", 8<<20, "ls-files", "--stage", "-z")
	if err != nil {
		return state, err
	}
	names, err := git(ctx, dir, "", 4<<20, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil {
		return state, err
	}
	paths := strings.Split(strings.TrimSuffix(string(names), "\x00"), "\x00")
	if len(paths) > 40000 {
		return state, ErrLarge
	}
	slices.Sort(paths)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return state, ErrUnavailable
	}
	defer root.Close()
	h := sha256.New()
	fmt.Fprintf(h, "%s:%d:", head, len(index))
	h.Write(index)
	var total int64
	found := 0
	for _, name := range slices.Compact(paths) {
		if ctx.Err() != nil {
			return state, ctx.Err()
		}
		if name == "" {
			continue
		}
		if !filepath.IsLocal(name) || filepath.ToSlash(filepath.Clean(name)) != name {
			return state, ErrUnavailable
		}
		fmt.Fprintf(h, "%d:%s:", len(name), name)
		info, err := root.Lstat(name)
		if os.IsNotExist(err) {
			fmt.Fprint(h, "deleted:")
			continue
		}
		if err != nil {
			return state, ErrUnavailable
		}
		fmt.Fprintf(h, "%d:%d:", info.Mode(), info.Size())
		if info.Mode()&os.ModeSymlink != 0 {
			// Observe the link itself, never its target. A citation through
			// any symlink is ineligible, including a parent directory.
			fmt.Fprintf(h, "link:%d:", info.ModTime().UnixNano())
			continue
		}
		if !info.Mode().IsRegular() {
			return state, ErrUnavailable
		}
		total += info.Size()
		if total > maxSourceBytes {
			return state, ErrLarge
		}
		f, err := root.Open(name)
		if err != nil {
			return state, ErrUnavailable
		}
		opened, err := f.Stat()
		if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
			f.Close()
			return state, ErrUnavailable
		}
		cite := slices.ContainsFunc(citations, func(c model.Evidence) bool { return c.Path == name })
		var content bytes.Buffer
		var writer io.Writer = h
		if cite {
			if info.Size() > 4<<20 || !sourceName(root, name) {
				f.Close()
				return state, ErrUnavailable
			}
			writer = io.MultiWriter(h, &content)
		}
		n, err := io.Copy(writer, io.LimitReader(f, info.Size()+1))
		f.Close()
		if err != nil || n != info.Size() {
			return state, ErrUnavailable
		}
		state.Files++
		if cite {
			data := content.Bytes()
			if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
				return state, ErrUnavailable
			}
			lines := bytes.Split(data, []byte("\n"))
			for _, c := range citations {
				if c.Path == name && c.Line > 0 && c.Line <= len(lines) && c.Contains != "" && bytes.Contains(lines[c.Line-1], []byte(c.Contains)) {
					found++
				}
			}
		}
	}
	copy(state.Sum[:], h.Sum(nil))
	if found != len(citations) {
		return state, ErrEvidence
	}
	return state, nil
}

var ErrEvidence = fmt.Errorf("source citation does not match")

func sourceName(root *os.Root, name string) bool {
	for dir := name; dir != "."; dir = filepath.Dir(dir) {
		base := strings.ToLower(filepath.Base(dir))
		allowedDotDir := dir != name && (base == ".github" || base == ".tomo")
		if (!allowedDotDir && strings.HasPrefix(base, ".")) || strings.Contains(base, "secret") || strings.Contains(base, "credential") || base == "node_modules" || base == "vendor" {
			return false
		}
		info, err := root.Lstat(dir)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	ext := strings.ToLower(filepath.Ext(name))
	return slices.Contains(strings.Fields(".go .ts .tsx .js .jsx .cs .php .mjs .cjs .rs .zig .py .md .txt .swift .c .h .cpp .cc .hpp .rb .java .kt .html .css .scss .vue .svelte .sh .dart .m .mm .sql .mod .proto .scala .lua .ex .erl .r .xml .gradle .toml .yaml .yml .json"), ext) || name == "Makefile" || name == "Dockerfile"
}
