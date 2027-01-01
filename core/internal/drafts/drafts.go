// Package drafts builds private Git copies for explicitly enabled coding
// assignments. No command checks out, stages or applies a change in the source.
package drafts

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	ErrProject     = errors.New("choose the root directory of a local Git project with a commit")
	ErrUnavailable = errors.New("the isolated copy is unavailable")
	ErrLarge       = errors.New("changes exceed the review limit; inspect the copy directly")
	revision       = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	keyPattern     = regexp.MustCompile(`^sub_[0-9a-f]{12}$`)
)

// Always pass the directory as an argument, never as a shell expression.
// Ignore inherited repository variables, user filters and hooks. File transport
// alone is needed to read the local commit. Never fetch a missing remote object.
func git(ctx context.Context, dir, index string, limit int, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	base := []string{"--no-pager", "--no-optional-locks", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "core.quotepath=false", "-c", "submodule.recurse=false", "-C", dir}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	cmd.WaitDelay = 2 * time.Second
	for _, item := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(item), "GIT_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_ALLOW_PROTOCOL=file", "GIT_NO_LAZY_FETCH=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	buf := &bounded{n: limit}
	cmd.Stdout = buf
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if buf.exceeded {
			return nil, ErrLarge
		}
		return nil, fmt.Errorf("local git %s failed: %w", args[0], err)
	}
	return buf.data.Bytes(), nil
}

type bounded struct {
	n        int
	data     bytes.Buffer
	exceeded bool
}

func (b *bounded) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > b.n {
		b.exceeded = true
		return 0, ErrLarge
	}
	return b.data.Write(p)
}

func Resolve(ctx context.Context, dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", ErrProject
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", ErrProject
	}
	out, err := git(ctx, root, "", 8192, "rev-parse", "--show-toplevel")
	if err != nil || strings.TrimSuffix(string(out), "\n") != root {
		return "", ErrProject
	}
	head, err := git(ctx, root, "", 128, "rev-parse", "--verify", "HEAD^{commit}")
	sha := strings.TrimSpace(string(head))
	if err != nil || !revision.MatchString(sha) {
		return "", ErrProject
	}
	return sha, nil
}

// Store Git metadata outside the writable checkout. A task cannot use an
// edited .git pointer to redirect review commands to a different repository.
func directory(state, key string) (string, error) {
	if state == "" || !keyPattern.MatchString(key) {
		return "", ErrUnavailable
	}
	base, err := filepath.Abs(filepath.Join(state, "drafts"))
	if err != nil {
		return "", err
	}
	return filepath.Join(base, key), nil
}

func Path(state, key string) string {
	dir, err := directory(state, key)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "work")
}

func Create(ctx context.Context, state, key, source, sha string) (string, error) {
	dir, err := directory(state, key)
	if err != nil || !revision.MatchString(sha) || !filepath.IsAbs(source) {
		return "", ErrProject
	}
	if current, err := Resolve(ctx, source); err != nil || current != sha {
		return "", errors.New("project HEAD changed; re-enable isolated copies for this revision")
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return "", err
	}
	if info, err := os.Lstat(filepath.Dir(dir)); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", ErrUnavailable
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	// Only discard a copy we just made and never exposed to a worker.
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(dir)
		}
	}()
	repo, work := filepath.Join(dir, "repo"), filepath.Join(dir, "work")
	args := []string{"init", "--quiet", "--template=", "--separate-git-dir=" + repo}
	if len(sha) == 64 {
		args = append(args, "--object-format=sha256")
	}
	if _, err := git(ctx, dir, "", 8192, append(args, work)...); err != nil {
		return "", err
	}
	if _, err := git(ctx, work, "", 8192, "fetch", "--quiet", "--depth=1", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--", source, sha); err != nil {
		return "", err
	}
	if _, err := git(ctx, work, "", 8192, "checkout", "--quiet", "--detach", sha); err != nil {
		return "", err
	}
	published = true
	return work, nil
}

func Validate(state, key, work string) error {
	dir, err := directory(state, key)
	if err != nil || Path(state, key) != work {
		return ErrUnavailable
	}
	for _, x := range []string{filepath.Dir(dir), dir, work, filepath.Join(dir, "repo")} {
		info, err := os.Lstat(x)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return ErrUnavailable
		}
	}
	return nil
}
