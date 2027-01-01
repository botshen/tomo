package server

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type dirEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsGit bool   `json:"is_git,omitempty"`
}

// handleListDirs lists subdirectories under ?path= (defaulting to user's home or ~/code)
// plus quick shortcut roots so the client can browse folders directly inside Tomo.
func (s *Server) handleListDirs(w http.ResponseWriter, r *http.Request) {
	home, _ := os.UserHomeDir()
	reqPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if reqPath == "" {
		reqPath = home
	} else if reqPath == "~" {
		reqPath = home
	} else if strings.HasPrefix(reqPath, "~/") {
		reqPath = filepath.Join(home, reqPath[2:])
	}
	abs, err := filepath.Abs(reqPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		writeErr(w, http.StatusNotFound, "directory not found")
		return
	}

	rawEntries, err := os.ReadDir(abs)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}

	dirs := make([]dirEntry, 0, len(rawEntries))
	for _, ent := range rawEntries {
		name := ent.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if !ent.IsDir() {
			continue
		}
		full := filepath.Join(abs, name)
		_, gitErr := os.Stat(filepath.Join(full, ".git"))
		dirs = append(dirs, dirEntry{
			Name:  name,
			Path:  full,
			IsGit: gitErr == nil,
		})
	}
	slices.SortFunc(dirs, func(a, b dirEntry) int {
		if a.IsGit != b.IsGit {
			if a.IsGit {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	parent := filepath.Dir(abs)
	if parent == abs {
		parent = ""
	}

	shortcuts := make([]dirEntry, 0, 5)
	for _, cand := range []struct {
		name string
		path string
	}{
		{"Home", home},
		{"code", filepath.Join(home, "code")},
		{"Code", filepath.Join(home, "Code")},
		{"Developer", filepath.Join(home, "Developer")},
		{"Projects", filepath.Join(home, "Projects")},
		{"Desktop", filepath.Join(home, "Desktop")},
	} {
		if cand.path == "" {
			continue
		}
		if st, err := os.Stat(cand.path); err == nil && st.IsDir() {
			// Avoid duplicate case-insensitive entries on macOS APFS
			dup := false
			for _, ex := range shortcuts {
				if strings.EqualFold(ex.Path, cand.path) {
					dup = true
					break
				}
			}
			if !dup {
				shortcuts = append(shortcuts, dirEntry{Name: cand.name, Path: cand.path})
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"path":      abs,
		"parent":    parent,
		"dirs":      dirs,
		"shortcuts": shortcuts,
	})
}

// handlePickDir opens the OS native folder selection dialog (macOS Finder via osascript).
func (s *Server) handlePickDir(w http.ResponseWriter, r *http.Request) {
	if runtime.GOOS != "darwin" {
		writeErr(w, http.StatusNotImplemented, "native folder picker is currently supported on macOS")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	script := `try
set chosenFolder to choose folder with prompt "选择工作目录"
return POSIX path of chosenFolder
on error number -128
return "__CANCELLED__"
end try`

	out, err := exec.CommandContext(ctx, "osascript", "-e", script).Output()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	picked := strings.TrimSpace(string(out))
	if picked == "" || picked == "__CANCELLED__" {
		writeJSON(w, http.StatusOK, map[string]any{"cancelled": true, "path": ""})
		return
	}
	picked = filepath.Clean(picked)
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": false, "path": picked})
}
