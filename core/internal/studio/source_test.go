package studio

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSourceMatchesBuildAndSurvivesConcurrentEdits(t *testing.T) {
	root := t.TempDir()
	write := func(path, contents string) {
		t.Helper()
		name := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("core/main.go", "one")
	write("app/Dev.tsx", "one")
	write("app/src/new.ts", "unstaged")
	write("app/.nsh/test/generated", "ignored")
	write(".git/HEAD", "ignored")
	var copyDir string
	dev, err := sourceDigest(root, "", false)
	if err != nil {
		t.Fatal(err)
	}
	err = buildSource(root, true, func(dir, sum string) error {
		copyDir = dir
		write("app/Dev.tsx", "two")
		write("app/.nsh/new", "cache")
		if now, _ := sourceDigest(root, "", true); now == sum {
			t.Fatal("new work source has the old digest")
		}
		if now, _ := sourceDigest(root, "", false); now != dev {
			t.Fatal("UI edit invalidated backend-only build")
		}
		write("core/main.go", "two")
		if now, _ := sourceDigest(dir, "", true); now != sum {
			t.Fatal("snapshot changed during compilation")
		}
		for _, file := range []string{"app/.nsh", ".git"} {
			if _, err := os.Stat(filepath.Join(dir, file)); !os.IsNotExist(err) {
				t.Fatal("copied non-source files")
			}
		}
		if data, _ := os.ReadFile(filepath.Join(dir, "app/src/new.ts")); string(data) != "unstaged" {
			t.Fatal("missed a new file")
		}
		return errors.New("build interrupted")
	})
	if err == nil || err.Error() != "build interrupted" {
		t.Fatalf("build error was lost: %v", err)
	}
	if _, err := os.Stat(copyDir); !os.IsNotExist(err) {
		t.Fatal("temporary copy leaked after a failed build")
	}
}
