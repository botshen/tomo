package studio

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tomo.dev/core/internal/instance"
)

const Usage = `tomo dev start [--headless|--foreground]  start/reuse the dev service and open the hot-reload UI
tomo dev restart [--wait 30s]       rebuild and replace the dev service only when idle
tomo dev status|logs|stop           inspect or stop when idle
tomo dev test [--native]            run checks, optionally including offscreen macOS tests
tomo dev exec <tomo args...>        run a CLI operation against the dev service
tomo dev import --models            copy roster and model config (includes keys) into an empty dev profile
tomo dev build                      package the work app as a candidate, without switching
tomo dev promote --confirm          activate the candidate when work is idle [--wait 1m]
tomo dev rollback --confirm         restore the previous release when idle [--wait 1m]
tomo work start [--headless]        open the installed work release
tomo work status|logs|stop          inspect or stop an idle work service`

func Run(name string, args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println(Usage)
		return nil
	}
	action := args[0]
	args = args[1:]
	if os.Getenv("TOMO_GRANT") != "" {
		if name != instance.Dev || !authorized(action) {
			return errors.New("this agent may not manage this profile")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if name == instance.Work {
		switch action {
		case "start", "status", "logs", "stop":
		default:
			return errors.New(Usage)
		}
	} else if action == "build" || action == "promote" || action == "rollback" {
		name = instance.Work
	}
	p, err := instance.New(home, name)
	if err != nil {
		return err
	}
	if err = p.Prepare(); err != nil {
		return err
	}
	if action == "exec" {
		if len(args) == 0 || args[0] == "dev" || args[0] == "work" {
			return errors.New("expected a conversation command")
		}
		s, online, err := running(p)
		if err != nil {
			return err
		}
		if !online {
			return errors.New("start the development service first")
		}
		if !strings.HasPrefix(s.Release, "build-") || filepath.Base(s.Release) != s.Release {
			return errors.New("invalid development release")
		}
		return command(p, "", filepath.Join(p.Runtime, s.Release, "tomo"), args...)
	}
	flags := flag.NewFlagSet("tomo "+name+" "+action, flag.ContinueOnError)
	var headless, foreground, confirm, models, native bool
	var wait time.Duration
	switch action {
	case "start":
		flags.BoolVar(&headless, "headless", false, "start the service only")
		if name == instance.Dev {
			flags.BoolVar(&foreground, "foreground", false, "keep the UI attached to this terminal")
		}
	case "import":
		flags.BoolVar(&models, "models", false, "copy model settings including stored API keys and agent profiles")
	case "promote", "rollback":
		flags.BoolVar(&confirm, "confirm", false, "switch the work release")
		fallthrough
	case "restart", "stop":
		flags.DurationVar(&wait, "wait", 0, "wait for idle")
	case "test":
		flags.BoolVar(&native, "native", false, "also run the macOS host offscreen")
	case "build", "logs", "status":
	default:
		return errors.New(Usage)
	}
	if err = flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || wait < 0 || (headless && foreground) {
		return errors.New(Usage)
	}
	if (action == "promote" || action == "rollback") && !confirm {
		return errors.New("work release switches require --confirm")
	}
	if action == "logs" {
		return logs(p)
	}
	if action == "test" {
		root, err := project()
		if err != nil {
			return err
		}
		return test(p, root, native)
	}
	if p.Name == instance.Dev && action == "restart" && os.Getenv("TOMO_AFTER_DEV") != "" {
		return finishSelfRestart(p, wait)
	}
	v, err := manage(p, action, wait, models)
	if err != nil {
		return err
	}
	if action == "start" && !headless {
		return open(p, v, foreground)
	}
	return nil
}

func authorized(action string) bool {
	switch action {
	case "status":
		return true
	case "start", "restart", "test", "logs", "stop", "build":
		return os.Getenv("TOMO_TERMINAL_ENABLED") == "true"
	}
	return false
}

func manage(p instance.Profile, action string, wait time.Duration, models bool) (releases, error) {
	var v releases
	if action != "status" {
		lock, err := instance.Lock(p.Runtime, "manager.lock")
		if err != nil {
			return v, err
		}
		defer lock.Close()
	}
	v, err := load(p)
	if err != nil {
		return v, err
	}
	if action == "build" {
		root, err := project()
		if err != nil {
			return v, err
		}
		v.Candidate, err = build(p, root)
		if err != nil {
			return v, err
		}
		if err = v.save(p); err == nil {
			fmt.Println("Work candidate:", v.Candidate, "source:", sourceLabel(p.Runtime, v.Candidate))
		}
		return v, err
	}
	s, online, err := running(p)
	if action == "status" {
		fmt.Printf("%s current=%q previous=%q candidate=%q\n", p.Name, v.Current, v.Previous, v.Candidate)
		if label := sourceLabel(p.Runtime, v.Current); label != "" {
			fmt.Println("Current source:", label)
		}
		if label := sourceLabel(p.Runtime, v.Candidate); label != "" {
			fmt.Println("Candidate source:", label)
		}
		if online {
			fmt.Println(s.Summary())
		} else if err == nil {
			fmt.Println("stopped")
		}
		return v, err
	}
	if err != nil {
		return v, err
	}
	switch action {
	case "stop":
		if online {
			err = stop(p, wait)
		}
		return v, err
	case "import":
		if !models || online {
			return v, errors.New("use dev import --models only on a stopped, empty dev profile")
		}
		return v, copyModels(p)
	case "start":
		if online {
			fmt.Println(s.Summary())
			return v, nil
		}
		if p.Name == instance.Work {
			if v.Current == "" {
				return v, errors.New("no installed release; use tomo dev build and promote first")
			}
			return v, launch(p, v.Current)
		}
	}
	next := v.Candidate
	if p.Name == instance.Dev {
		self := action == "restart" && online && s.Busy() && selfRestart(p)
		if online && s.Busy() && wait == 0 && !self {
			return v, fmt.Errorf("%w: %s", instance.ErrBusy, s.Summary())
		}
		root, err := project()
		if err != nil {
			return v, err
		}
		next, err = build(p, root)
		if err != nil {
			return v, err
		}
		if self {
			return v, queueSelfRestart(p, s, next, wait)
		}
	} else if action == "rollback" {
		next = v.Previous
	}
	if next == "" {
		return v, errors.New("no release available for " + action)
	}
	if action == "promote" {
		v.Candidate = ""
	}
	older := v.Previous
	v.Previous, v.Current = v.Current, next
	err = switchTo(p, v.Previous, next, wait, func() error { return v.save(p) })
	if err != nil {
		// A competing turn may have started while the Go build was running.
		if p.Name == instance.Dev && errors.Is(err, instance.ErrBusy) {
			_ = os.RemoveAll(filepath.Join(p.Runtime, next))
		}
		return v, err
	}
	prune(p, v, older)
	if p.Name == instance.Work {
		if err := linkWork(p, v.Current); err != nil {
			fmt.Fprintln(os.Stderr, "Use the installed CLI directly at", filepath.Join(p.Runtime, v.Current, "tomo"), "because current could not be updated:", err)
		}
	}
	fmt.Println(p.Name, "ready:", next)
	return v, nil
}

func logs(p instance.Profile) error {
	f, err := os.Open(filepath.Join(p.Runtime, "tomod.log"))
	if err != nil {
		return err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > 8192 {
		_, _ = f.Seek(-8192, io.SeekEnd)
	}
	_, err = io.Copy(os.Stdout, f)
	return err
}

func copyModels(p instance.Profile) error {
	if p.Name != instance.Dev {
		return errors.New("import destination must be dev")
	}
	lock, err := instance.Lock(p.Data, "service.lock")
	if err != nil {
		return err
	}
	defer lock.Close()
	// A clean shutdown saves an empty snapshot even on the very first run.
	// Keep it intact and accept it only when it really contains no rooms.
	if raw, readErr := os.ReadFile(filepath.Join(p.Data, "state.json")); readErr == nil {
		var snapshot struct{ Rooms []json.RawMessage }
		if json.Unmarshal(raw, &snapshot) != nil || snapshot.Rooms == nil || len(snapshot.Rooms) > 0 {
			return errors.New("dev profile is not empty")
		}
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return readErr
	}
	for _, file := range []string{"config.json", "agents.json"} {
		if _, err = os.Lstat(filepath.Join(p.Data, file)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("dev profile is not empty")
		}
	}
	src := filepath.Join(filepath.Dir(p.Data), ".tomo")
	var copied []string
	defer func() {
		if err != nil {
			for _, path := range copied {
				_ = os.Remove(path)
			}
		}
	}()
	for _, file := range []string{"config.json", "agents.json"} {
		var data []byte
		data, err = os.ReadFile(filepath.Join(src, file))
		if errors.Is(err, os.ErrNotExist) {
			err = nil
			continue
		}
		if err != nil {
			return err
		}
		if !json.Valid(data) {
			err = errors.New("invalid model configuration")
			return err
		}
		dst := filepath.Join(p.Data, file)
		var f *os.File
		f, err = os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		copied = append(copied, dst)
		_, err = f.Write(data)
		err = errors.Join(err, f.Close())
		if err != nil {
			return err
		}
	}
	fmt.Printf("Imported %d model configuration files; no conversations or project grants copied.\n", len(copied))
	return nil
}
