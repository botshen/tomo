package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"tomo.dev/core/internal/instance"
	"tomo.dev/core/internal/localfile"
)

type releases struct {
	Current   string `json:"current"`
	Previous  string `json:"previous,omitempty"`
	Candidate string `json:"candidate,omitempty"`
}

func load(p instance.Profile) (releases, error) {
	var v releases
	b, err := os.ReadFile(filepath.Join(p.Runtime, "releases.json"))
	if errors.Is(err, os.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal(b, &v); err != nil {
		return releases{}, err
	}
	for _, name := range []string{v.Current, v.Previous, v.Candidate} {
		if name != "" && (!strings.HasPrefix(name, "build-") || filepath.Base(name) != name) {
			return releases{}, errors.New("invalid Tomo release name")
		}
	}
	return v, nil
}
func (v releases) save(p instance.Profile) error {
	return localfile.WriteJSON(p.Runtime, "releases.json", v, "  ")
}

// A working copy can be unbuildable for hours during a refactor. Keep the
// installed CLI reachable without compiling or even opening that directory.
// The release manifest remains authoritative if the convenience link fails.
func linkWork(p instance.Profile, release string) error {
	if p.Name != instance.Work || !strings.HasPrefix(release, "build-") || filepath.Base(release) != release {
		return errors.New("invalid work version")
	}
	dst := filepath.Join(p.Runtime, "current")
	if cur, err := os.Readlink(dst); err == nil {
		if cur == release {
			return nil
		}
		if !strings.HasPrefix(cur, "build-") || filepath.Base(cur) != cur {
			return errors.New("unexpected link in the work runtime")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temp, err := os.MkdirTemp(p.Runtime, ".activate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	link := filepath.Join(temp, "current")
	if err := os.Symlink(release, link); err != nil {
		return err
	}
	return os.Rename(link, dst)
}

// Only prune a superseded build recorded in our own manifest. Never scan
// user directories or remove a work app that may still be open in Finder.
func prune(p instance.Profile, v releases, old string) {
	if old == "" || old == v.Current || old == v.Previous || old == v.Candidate ||
		!strings.HasPrefix(old, "build-") || filepath.Base(old) != old {
		return
	}
	if p.Name == instance.Dev {
		_ = os.RemoveAll(filepath.Join(p.Runtime, old))
	}
}

func project() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		mod, err := os.ReadFile(filepath.Join(dir, "core", "go.mod"))
		if err == nil && strings.HasPrefix(string(mod), "module tomo.dev/core\n") {
			if _, err := os.Stat(filepath.Join(dir, "app", "Dev.tsx")); err == nil {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("run from the Tomo source directory")
		}
		dir = parent
	}
}

func command(p instance.Profile, dir, program string, args ...string) error {
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = p.Environment(os.Environ())
	return cmd.Run()
}

func test(p instance.Profile, root string, native bool) error {
	if native && runtime.GOOS != "darwin" {
		return errors.New("offscreen macOS tests require macOS")
	}
	return buildSource(root, true, func(snapshot, digest string) error {
		// The attachment integration test picks a real file outside app/.
		// README is a fixture, not an input to the packaged application.
		readme, err := os.ReadFile(filepath.Join(root, "README.md"))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(snapshot, "README.md"), readme, 0600); err != nil {
			return err
		}
		fmt.Println("Testing work source:", digest[:12])
		return checkSource(p, snapshot, native)
	})
}

func checkSource(p instance.Profile, root string, native bool) error {
	checks := [][]string{
		{"core", "go", "vet", "./..."},
		{"core", "go", "test", "-race", "./..."},
		{"app", "nsh", "check", "--offline", "."},
		{"app", "nsh", "test", "--offline"},
	}
	if native {
		// Even background hosts can put windows over the user's work.
		// Fail on unsupported versions instead of falling back to visible UI.
		checks = append(checks, []string{"app", "nsh", "test", "--offline", "--target", "macos", "--headless"})
	}
	for _, args := range checks {
		if err := command(p, filepath.Join(root, args[0]), args[1], args[2:]...); err != nil {
			return err
		}
	}
	return nil
}

// Build into a fresh directory. The daemon locates the matching CLI beside
// its own executable, so swapping individual files in a live bin/ is unsafe.
func build(p instance.Profile, root string) (string, error) {
	dir, err := os.MkdirTemp(p.Runtime, "build-"+time.Now().UTC().Format("20060102-150405")+"-")
	if err != nil {
		return "", err
	}
	completed := false
	defer func() {
		if !completed {
			_ = os.RemoveAll(dir)
		}
	}()
	err = buildSource(root, p.Name == instance.Work, func(snapshot, digest string) error {
		if err := command(p, filepath.Join(snapshot, "core"), "go", "build", "-o", dir+string(os.PathSeparator), "./cmd/tomo", "./cmd/tomod"); err != nil {
			return err
		}
		if p.Name == instance.Work {
			if err := packageApp(p, snapshot, dir); err != nil {
				return err
			}
		}
		return os.WriteFile(filepath.Join(dir, "source.sha256"), []byte(digest+"\n"), 0600)
	})
	if err != nil {
		return "", err
	}
	completed = true
	return filepath.Base(dir), nil
}

func packageApp(p instance.Profile, root, dir string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("work app packaging currently requires macOS")
	}
	if err := command(p, filepath.Join(root, "app"), "nsh", "check", "--offline", "."); err != nil {
		return err
	}
	if err := command(p, filepath.Join(root, "app"), "nsh", "package", "App.tsx", "--offline", "--target", "macos", "--sign", "-", "-o", dir); err != nil {
		return err
	}
	_, err := os.Stat(filepath.Join(dir, "Tomo.app", "Contents", "Info.plist"))
	return err
}

// The work app is a standalone, signed local bundle. Its process and code
// live entirely outside the source tree and do not use the NSH dev server.
func open(p instance.Profile, v releases, foreground bool) error {
	if p.Name == instance.Work {
		return command(p, p.Runtime, "open", filepath.Join(p.Runtime, v.Current, "Tomo.app"))
	}
	root, err := project()
	if err != nil {
		return err
	}
	// nsh run can replace an existing session if given its port. Refuse
	// that instead of relaunching a developer's other app or work window.
	lock, err := instance.Lock(p.Runtime, "ui.lock")
	if errors.Is(err, instance.ErrLocked) {
		fmt.Println("Tomo Dev is already opening or open. Reuse the existing development window.")
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Close()
	const port = "18790"
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return errors.New("the Dev UI port is occupied; reuse the existing development window")
	}
	listener.Close()
	args := []string{"run", "Dev.tsx", "--port", port, "--offline"}
	if runtime.GOOS == "darwin" {
		args = append(args, "--name", "Tomo Dev")
	}
	fmt.Println("Opening Tomo Dev. Closing this window leaves the development service running.")
	dir := filepath.Join(root, "app")
	if foreground {
		return command(p, dir, "nsh", args...)
	}
	// An agent invoking dev start from a finite terminal job needs its
	// command to finish while the development window remains available.
	cmd := exec.Command("nsh", args...)
	if runtime.GOOS != "windows" {
		// Hold the lock for the NSH host's lifetime, even after the caller
		// exits. The kernel releases it when the host closes or crashes.
		cmd.ExtraFiles = []*os.File{lock}
	}
	cmd.Dir = dir
	cmd.Env = p.Environment(os.Environ())
	log, err := os.OpenFile(filepath.Join(p.Runtime, "client.log"), os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	detach(cmd)
	if err = cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	// The NSH listener exists even on a compile error. On macOS wait for
	// the host to acknowledge a build before handing control to the caller.
	buf := make([]byte, 32*1024)
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		select {
		case <-exited:
			return errors.New("Dev UI exited during startup; inspect client.log")
		case <-time.After(100 * time.Millisecond):
		}
		if runtime.GOOS == "darwin" {
			n, _ := log.ReadAt(buf, 0)
			if bytes.Contains(buf[:n], []byte(" connected, build ")) {
				return nil
			}
			continue
		}
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, time.Second)
		if err == nil {
			_ = conn.Close()
			return nil
		}
	}
	return errors.New("Dev UI readiness not confirmed; inspect client.log before retrying")
}
