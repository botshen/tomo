package drafts

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

type File struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary,omitempty"`
}
type Review struct {
	Base           string `json:"base"`
	Directory      string `json:"directory"`
	Files          []File `json:"files"`
	Patch          string `json:"patch,omitempty"`
	PatchFile      string `json:"patch_file,omitempty"`
	PatchTruncated bool   `json:"patch_truncated,omitempty"`
}

// Always compare to the pinned commit, including new non-ignored files. Use
// a throwaway index so a review cannot stage files or undo a worker's changes.
func Inspect(ctx context.Context, state, key, work, sha string, withPatch bool) (Review, error) {
	if !revision.MatchString(sha) || Validate(state, key, work) != nil {
		return Review{}, ErrUnavailable
	}
	dir := filepath.Dir(work)
	tmp, err := os.MkdirTemp(dir, ".review-")
	if err != nil {
		return Review{}, err
	}
	defer os.RemoveAll(tmp)
	index := filepath.Join(tmp, "index")
	run := func(args ...string) ([]byte, error) {
		opts := []string{"--git-dir=" + filepath.Join(dir, "repo"), "--work-tree=" + work}
		return git(ctx, work, index, 2<<20, append(opts, args...)...)
	}
	if _, err := run("read-tree", sha); err != nil {
		return Review{}, err
	}
	if _, err := run("add", "--intent-to-add", "--all", "--", "."); err != nil {
		return Review{}, err
	}
	args := []string{"diff", "--ita-invisible-in-index", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--ignore-submodules=all"}
	stats, err := run(append(args, "--numstat", "-z", sha, "--")...)
	if err != nil {
		return Review{}, err
	}
	result := Review{Base: sha, Directory: work, Files: []File{}}
	for _, row := range bytes.Split(stats, []byte{0}) {
		if len(row) == 0 {
			continue
		}
		fields := strings.SplitN(string(row), "\t", 3)
		if len(fields) != 3 {
			return Review{}, ErrUnavailable
		}
		if len(result.Files) >= 512 {
			return Review{}, ErrLarge
		}
		plus, _ := strconv.Atoi(fields[0])
		minus, _ := strconv.Atoi(fields[1])
		result.Files = append(result.Files, File{Path: fields[2], Added: plus, Removed: minus, Binary: fields[0] == "-"})
	}
	if withPatch && len(result.Files) > 0 {
		patch, err := run(append(args, "--binary", "--full-index", sha, "--")...)
		if err != nil {
			return Review{}, err
		}
		if !utf8.Valid(patch) {
			return Review{}, errors.New("non-UTF-8 patch; inspect the copy directly")
		}
		result.Patch = string(patch)
	}
	return result, nil
}

// InspectWorkspace inspects uncommitted git changes (including untracked files)
// directly in any bound git workspace without touching its real git index.
// It always returns the complete Files list and never dumps binary payloads;
// if the combined patch exceeds the size budget, it degrades cleanly by
// loading the first text file's patch and setting PatchTruncated + PatchFile.
func InspectWorkspace(ctx context.Context, work string, withPatch bool, fileFilter string) (Review, error) {
	if strings.TrimSpace(work) == "" {
		return Review{}, ErrUnavailable
	}
	sha, err := Resolve(ctx, work)
	if err != nil {
		return Review{}, err
	}
	tmp, err := os.MkdirTemp("", "tomo-ws-diff-*")
	if err != nil {
		return Review{}, err
	}
	defer os.RemoveAll(tmp)
	index := filepath.Join(tmp, "index")
	run := func(limit int, args ...string) ([]byte, error) {
		return git(ctx, work, index, limit, args...)
	}
	if _, err := run(2<<20, "read-tree", sha); err != nil {
		return Review{}, err
	}
	if _, err := run(2<<20, "add", "--intent-to-add", "--all", "--", "."); err != nil {
		return Review{}, err
	}
	args := []string{"diff", "--ita-invisible-in-index", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--ignore-submodules=all"}
	stats, err := run(2<<20, append(args, "--numstat", "-z", sha, "--")...)
	if err != nil {
		return Review{}, err
	}
	filter := strings.TrimSpace(fileFilter)
	result := Review{Base: sha, Directory: work, Files: []File{}}
	var matchedPaths []string
	var textPaths []string
	for _, row := range bytes.Split(stats, []byte{0}) {
		if len(row) == 0 {
			continue
		}
		fields := strings.SplitN(string(row), "\t", 3)
		if len(fields) != 3 {
			return Review{}, ErrUnavailable
		}
		p := fields[2]
		if filter != "" && p != filter && !strings.HasSuffix(p, "/"+filter) && filepath.Base(p) != filter {
			continue
		}
		if len(result.Files) >= 512 {
			break
		}
		isBin := fields[0] == "-"
		plus, _ := strconv.Atoi(fields[0])
		minus, _ := strconv.Atoi(fields[1])
		result.Files = append(result.Files, File{Path: p, Added: plus, Removed: minus, Binary: isBin})
		matchedPaths = append(matchedPaths, p)
		if !isBin {
			textPaths = append(textPaths, p)
		}
	}
	if withPatch && len(textPaths) > 0 {
		// Never embed binary blobs in workspace code reviews (omitting --binary
		// keeps git diff strictly text-only). If the combined patch still
		// exceeds 2MB, fall back to the first reviewable text file so the user
		// gets an instant diff plus the full file sidebar.
		patchArgs := make([]string, 0, len(args)+2+len(textPaths))
		patchArgs = append(patchArgs, args...)
		patchArgs = append(patchArgs, sha, "--")
		patchArgs = append(patchArgs, textPaths...)
		patch, err := run(2<<20, patchArgs...)
		if err != nil && errors.Is(err, ErrLarge) && filter == "" {
			result.PatchTruncated = true
			for i := 0; i < len(textPaths) && i < 8; i++ {
				candidate := textPaths[i]
				oneArgs := make([]string, 0, len(args)+3)
				oneArgs = append(oneArgs, args...)
				oneArgs = append(oneArgs, sha, "--", candidate)
				if single, singleErr := run(2<<20, oneArgs...); singleErr == nil && utf8.Valid(single) {
					result.PatchFile = candidate
					result.Patch = string(single)
					break
				}
			}
			return result, nil
		}
		if err != nil {
			return Review{}, err
		}
		if !utf8.Valid(patch) {
			return Review{}, errors.New("non-UTF-8 patch; inspect the workspace directly")
		}
		result.Patch = string(patch)
		if filter != "" && len(textPaths) == 1 {
			result.PatchFile = textPaths[0]
		}
	}
	return result, nil
}
