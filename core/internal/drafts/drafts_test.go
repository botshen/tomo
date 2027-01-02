package drafts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	src := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if _, err := git(t.Context(), src, "", 4000, args...); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q", "--template=")
	for name, data := range map[string]string{"source.txt": "first\n", "remove.txt": "bye\n", ".gitignore": "*.local\n"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("add", ".")
	run("-c", "user.name=TomoTest", "-c", "user.email=tomo@example.invalid", "commit", "-qm", "fixture")
	hash, err := Resolve(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	return src, hash
}

func TestTwoSeparateCopiesAndReadOnlyReview(t *testing.T) {
	src, head := fixture(t)
	root := t.TempDir()
	put := func(dir, name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(src, "source.txt", "uncommitted")
	put(src, "secrets.local", "private")
	var first string
	const key = "sub_1234567890ab"
	for _, id := range []string{key, "sub_fedcba098765"} {
		copy, err := Create(t.Context(), root, id, src, head)
		if err != nil {
			t.Fatal(err)
		}
		if text, _ := os.ReadFile(filepath.Join(copy, "source.txt")); string(text) != "first\n" {
			t.Fatal(string(text))
		}
		if _, err := os.Stat(filepath.Join(copy, "secrets.local")); !os.IsNotExist(err) {
			t.Fatal("local files leaked")
		}
		if remotes, err := git(t.Context(), copy, "", 1000, "remote"); err != nil || len(remotes) != 0 {
			t.Fatal("remote configured")
		}
		if id == key {
			first = copy
			put(copy, "source.txt", "updated\n")
			put(copy, "新文档.md", "new\n")
			put(copy, "cache.local", "not for export")
			if err := os.Remove(filepath.Join(copy, "remove.txt")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := Create(t.Context(), root, key, src, head); err == nil {
		t.Fatal("clobbered copy")
	}
	before, _ := os.ReadFile(filepath.Join(filepath.Dir(first), "repo", "index"))
	got, err := Inspect(t.Context(), root, key, first, head, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 3 || !strings.Contains(got.Patch, "+updated") || !strings.Contains(got.Patch, "+new") || !strings.Contains(got.Patch, "-bye") || strings.Contains(got.Patch, "not for export") {
		t.Fatal(got)
	}
	after, _ := os.ReadFile(filepath.Join(filepath.Dir(first), "repo", "index"))
	if string(before) != string(after) {
		t.Fatal("index modified")
	}
	if text, _ := os.ReadFile(filepath.Join(src, "source.txt")); string(text) != "uncommitted" {
		t.Fatal("source modified")
	}
	if _, err := Inspect(t.Context(), root, key, src, head, true); err == nil {
		t.Fatal("reviewed other project")
	}
	if _, err := Create(t.Context(), root, "../outside", src, head); err == nil {
		t.Fatal("bad key")
	}
	if _, err := Create(t.Context(), root, "sub_abcdef123456", src, strings.Repeat("0", 40)); err == nil {
		t.Fatal("wrong base")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Create(ctx, root, "sub_abcdef123456", src, head); err == nil {
		t.Fatal("no cancellation")
	}
}

func TestInspectWorkspaceAndFileFilter(t *testing.T) {
	src, _ := fixture(t)
	if err := os.WriteFile(filepath.Join(src, "source.txt"), []byte("uncommitted\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "extra.go"), []byte("package main\nfunc hi() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	all, err := InspectWorkspace(t.Context(), src, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Files) != 2 || !strings.Contains(all.Patch, "+uncommitted") || !strings.Contains(all.Patch, "+func hi()") {
		t.Fatalf("expected both uncommitted & new files in workspace diff, got %+v", all)
	}
	only, err := InspectWorkspace(t.Context(), src, true, "extra.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(only.Files) != 1 || only.Files[0].Path != "extra.go" || strings.Contains(only.Patch, "+uncommitted") {
		t.Fatalf("expected filtered diff for extra.go only, got %+v", only)
	}
	// Binary files must never cause InspectWorkspace to fail or bloat the patch.
	bigBin := make([]byte, 3<<20)
	bigBin[0], bigBin[1] = 0, 0xff
	if err := os.WriteFile(filepath.Join(src, "asset.bin"), bigBin, 0644); err != nil {
		t.Fatal(err)
	}
	withBin, err := InspectWorkspace(t.Context(), src, true, "")
	if err != nil || len(withBin.Files) != 3 || !strings.Contains(withBin.Patch, "+func hi()") {
		t.Fatalf("binary file broke workspace inspect: err=%v files=%d", err, len(withBin.Files))
	}
}
