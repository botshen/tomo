package room

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadOnlySourceTaskReturnsToCaller(t *testing.T) {
	s, rm, calls := setupTeam(t)
	if err := s.SetDangerMode(true); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.Mkdir(filepath.Join(other, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "main.go"), []byte("package demo\nfunc Example() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	plan, _ := json.Marshal(map[string]any{"synthesize": true, "tasks": []any{map[string]any{"member": "A", "title": "source", "prompt": "Inspect `" + other + "`", "read_only": true, "context": "empty"}}})
	if _, err := lead.Team.Invoke("tomo_delegate", plan); err != nil {
		t.Fatal(err)
	}
	lead.answer("reviewing")
	worker := calls.next(t)
	if worker.Team.CanTerminal {
		t.Fatal("read-only task received a shell")
	}
	call := func(action, path string) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{"action": action, "path": path, "query": "Example", "line": 2})
		return raw
	}
	if got, err := worker.Team.Invoke("tomo_files", call("list", other)); err != nil || got != "main.go\n" {
		t.Fatalf("%q %v", got, err)
	}
	if got, err := s.AgentTool(worker.Team.Grant, "tomo_files", call("search", other)); err != nil || !strings.Contains(got, "main.go:2:func Example") {
		t.Fatalf("%q %v", got, err)
	}
	read := call("read", filepath.Join(other, "main.go"))
	if got, err := worker.Team.Invoke("tomo_files", read); err != nil || got != "2:func Example() {}\n" {
		t.Fatalf("%q %v", got, err)
	}
	worker.answer("main.go:2")
	joined := calls.next(t)
	if !strings.Contains(joined.Prompt, "main.go:2") {
		t.Fatal("missing evidence")
	}
	if _, err := worker.Team.Invoke("tomo_files", read); err == nil {
		t.Fatal("stale call")
	}
	joined.answer("complete")
	awaitRun(t, s, lead.Team.RunID, false)
}

func TestSourceScope(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sample"), []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}
	inspect := func(path string, full bool, goal string) error {
		raw, _ := json.Marshal(map[string]string{"action": "list", "path": path})
		_, err := inspectSource(t.Context(), dir, full, goal, raw)
		return err
	}
	if err := inspect(".", false, ""); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"..", "escape", other, ".git"} {
		if inspect(path, false, other) == nil || inspect(path, true, other+"-else") == nil {
			t.Errorf("allowed %s", path)
		}
	}
	for _, raw := range []string{`{"action":"exec","path":"."}`, `{"action":"read","path":"sample","command":"ls"}`, `{"action":"search","path":"."}`} {
		if _, err := inspectSource(t.Context(), dir, true, "", []byte(raw)); err == nil {
			t.Error(raw)
		}
	}
}
