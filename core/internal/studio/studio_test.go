//go:build darwin || linux

package studio

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/instance"
)

// Re-exec this test executable as a tiny service on a private, ephemeral
// loopback port. No live Tomo directory or reserved profile port is touched.
func TestMain(m *testing.M) {
	if os.Getenv("STUDIO_TEST_SERVICE") == "yes" && filepath.Base(os.Args[0]) == "tomod" {
		p, _ := instance.New(os.Getenv("HOME"), os.Getenv("TOMO_MANAGED"))
		p.Addr = os.Getenv("TOMO_ADDR")
		if serve(p) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func serve(p instance.Profile) error {
	ln, err := net.Listen("tcp", p.Addr)
	if err != nil {
		return err
	}
	lock, err := instance.Lock(p.Data, "service.lock")
	if err != nil {
		return err
	}
	defer lock.Close()
	defer ln.Close()
	g := instance.NewGate(p, os.Getenv("TOMO_RELEASE"), func() instance.Status { return instance.Status{} })
	control, err := g.Listen()
	if err != nil {
		return err
	}
	defer control.Close()
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"profile": p.Name, "service": "tomod", "ok": os.Getenv("TOMO_RELEASE") != "build-unhealthy"})
	}))
	select {
	case <-g.Stop():
	case <-time.After(20 * time.Second):
	}
	return nil
}

func isolated(t *testing.T, name string) instance.Profile {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "tomo-studio-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("STUDIO_TEST_SERVICE", "yes")
	p, _ := instance.New(home, name)
	if err = p.Prepare(); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal("local listener unavailable")
	}
	p.Addr = ln.Addr().String()
	ln.Close()
	return p
}

func TestNativeChecksNeverFallBackToVisibleWindows(t *testing.T) {
	p := isolated(t, instance.Dev)
	root := t.TempDir()
	for _, dir := range []string{"app", "core"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Stub both tools. Even a regression here must not open a real window.
	for name, script := range map[string]string{
		"go": "exit 0",
		"nsh": `printf '%s\n' "$*" >> "$HOME/checks"
case "$*" in *--headless*) exit 2 ;; esac`,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", root)
	if err := checkSource(p, root, false); err != nil {
		t.Fatal(err)
	}
	if err := checkSource(p, root, true); err == nil {
		t.Fatal("native check ignored a rejected --headless flag")
	}
	got, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "checks"))
	if err != nil {
		t.Fatal(err)
	}
	base := "check --offline .\ntest --offline\n"
	if string(got) != base+base+"test --offline --target macos --headless\n" {
		t.Fatalf("unexpected NSH checks:\n%s", got)
	}
}

func TestPromoteRollbackAndFailedHealth(t *testing.T) {
	p := isolated(t, instance.Work)
	exe, _ := os.Executable()
	for _, release := range []string{"build-a", "build-b", "build-broken", "build-unhealthy"} {
		dir := filepath.Join(p.Runtime, release)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(dir, "tomod")
		var err error
		if release == "build-broken" {
			err = os.WriteFile(dest, []byte("#!/bin/sh\nexit 1\n"), 0700)
		} else {
			err = os.Symlink(exe, dest)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	defer func() { _, _ = manage(p, "stop", 0, false) }()
	v := releases{Candidate: "build-a"}
	activate := func(action, want string) {
		t.Helper()
		var err error
		if v, err = manage(p, action, 0, false); err != nil {
			t.Fatal(err)
		}
		if v.Current != want || !p.Healthy() {
			t.Fatal("wrong current release")
		}
		if name, err := os.Readlink(filepath.Join(p.Runtime, "current")); err != nil || name != want {
			t.Fatal("installed controller did not follow active release")
		}
	}
	if err := v.save(p); err != nil {
		t.Fatal(err)
	}
	activate("promote", "build-a")
	v.Candidate = "build-b"
	if err := v.save(p); err != nil {
		t.Fatal(err)
	}
	activate("promote", "build-b")
	activate("rollback", "build-a")
	for _, failed := range []string{"build-broken", "build-unhealthy"} {
		v.Candidate = failed
		if err := v.save(p); err != nil {
			t.Fatal(err)
		}
		if _, err := manage(p, "promote", 0, false); err == nil || !strings.Contains(err.Error(), "restored") {
			t.Fatalf("expected automatic restore: %v", err)
		}
		s, online, err := running(p)
		if err != nil || !online || s.Release != "build-a" {
			t.Fatal("rollback unhealthy")
		}
		if disk, err := load(p); err != nil || disk != v {
			t.Fatal("failed upgrade changed active release")
		}
		if name, _ := os.Readlink(filepath.Join(p.Runtime, "current")); name != "build-a" {
			t.Fatal("failed upgrade replaced the installed controller")
		}
	}
}

func TestLinkWorkRefusesUnknownFile(t *testing.T) {
	p := isolated(t, instance.Work)
	dst := filepath.Join(p.Runtime, "current")
	if err := os.WriteFile(dst, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := linkWork(p, "build-next"); err == nil {
		t.Fatal("replaced an unknown file")
	}
	if data, _ := os.ReadFile(dst); string(data) != "keep" {
		t.Fatal("unknown file changed")
	}
}

func TestModelImportAfterEmptyShutdown(t *testing.T) {
	p := isolated(t, instance.Dev)
	src, _ := instance.New(os.Getenv("HOME"), instance.Work)
	if err := src.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src.Data, "agents.json"), []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.Data, "state.json")
	for _, invalid := range []string{"{}", "{", `{"rooms":null}`, `{"rooms":[{"id":"existing"}]}`} {
		if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if err := copyModels(p); err == nil {
			t.Fatal("imported into unreadable or used profile")
		}
	}
	const empty = `{"rooms":[],"messages":{}}`
	if err := os.WriteFile(path, []byte(empty), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyModels(p); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != empty {
		t.Fatal("lost the empty shutdown snapshot")
	}
	if data, _ := os.ReadFile(filepath.Join(p.Data, "agents.json")); string(data) != "[]" {
		t.Fatal("model import failed")
	}
}

func TestUnmanagedAndAgentRefusals(t *testing.T) {
	p := isolated(t, instance.Dev)
	ln, err := net.Listen("tcp", p.Addr)
	if err != nil {
		t.Fatal("listener unavailable")
	}
	defer ln.Close()
	if _, err = manage(p, "stop", 0, false); !errors.Is(err, errOccupied) {
		t.Fatal("expected refusal")
	}
	t.Setenv("TOMO_GRANT", "scoped")
	t.Setenv("TOMO_TERMINAL_ENABLED", "true")
	for _, cmd := range []string{"promote", "rollback", "exec", "import"} {
		if authorized(cmd) {
			t.Fatal("agent should not have permission for " + cmd)
		}
	}
	if !authorized("restart") {
		t.Fatal("missing developer capability")
	}
	t.Setenv("TOMO_TERMINAL_ENABLED", "false")
	if authorized("restart") {
		t.Fatal("read-only agent could restart")
	}
}

func TestModelImportNeverCopiesHistoryOrReplacesData(t *testing.T) {
	p := isolated(t, instance.Dev)
	src, _ := instance.New(os.Getenv("HOME"), instance.Work)
	if err := src.Prepare(); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"agents.json", "config.json", "state.json"} {
		if err := os.WriteFile(filepath.Join(src.Data, filename), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := copyModels(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.Data, "state.json")); !os.IsNotExist(err) {
		t.Fatal("copied conversations")
	}
	if err := copyModels(p); err == nil {
		t.Fatal("overwrote profile")
	}
	if err := copyModels(src); err == nil {
		t.Fatal("allowed import into work")
	}
}

func TestSelfRestartOnlySwitchesOriginalDevService(t *testing.T) {
	p := isolated(t, instance.Dev)
	t.Setenv("TOMO_API_URL", p.URL())
	t.Setenv("TOMO_TERMINAL_ID", "test")
	if !selfRestart(p) {
		t.Fatal("dev terminal would wait on itself")
	}
	work, _ := instance.New(os.Getenv("HOME"), instance.Work)
	t.Setenv("TOMO_API_URL", work.URL())
	if selfRestart(p) || selfRestart(work) {
		t.Fatal("ordinary or work restart became deferred")
	}
	exe, _ := os.Executable()
	for _, name := range []string{"build-before", "build-after"} {
		dir := filepath.Join(p.Runtime, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(exe, filepath.Join(dir, "tomod")); err != nil {
			t.Fatal(err)
		}
	}
	if err := (releases{Current: "build-before"}).save(p); err != nil {
		t.Fatal(err)
	}
	if err := launch(p, "build-before"); err != nil {
		t.Fatal(err)
	}
	defer stop(p, 0)
	before, err := p.Query(false)
	if err != nil {
		t.Fatal(err)
	}
	stale := before
	stale.PID++
	if activateIdle(p, stale, "build-after") == nil {
		t.Fatal("stale restart replaced a different process")
	}
	if err := activateIdle(p, before, "build-after"); err != nil {
		t.Fatal(err)
	}
	after, err := p.Query(false)
	if err != nil || after.PID == before.PID || after.Release != "build-after" {
		t.Fatal("expected new release", err)
	}
}
