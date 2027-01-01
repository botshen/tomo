package studio

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"tomo.dev/core/internal/instance"
)

// An exec job cannot synchronously drain its own daemon. Build while the
// caller can still see failures, then let an independent controller switch.
func selfRestart(p instance.Profile) bool {
	return p.Name == instance.Dev && os.Getenv("TOMO_API_URL") == p.URL() &&
		(os.Getenv("TOMO_TERMINAL_ID") != "" || os.Getenv("TOMO_GRANT") != "")
}

func identity(s instance.Status) string { return fmt.Sprintf("%d/%s", s.PID, s.Release) }

func queueSelfRestart(p instance.Profile, s instance.Status, next string, wait time.Duration) error {
	if wait == 0 {
		wait = 2 * time.Minute
	}
	log, err := os.OpenFile(filepath.Join(p.Runtime, "tomod.log"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(filepath.Join(p.Runtime, next, "tomo"), "dev", "restart", "--wait", wait.String())
	cmd.Env = append(p.Environment(os.Environ()), "TOMO_AFTER_DEV="+identity(s))
	cmd.Stdout, cmd.Stderr = log, log
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	fmt.Printf("开发版已构建 %s，尚未切换。请结束当前任务，空闲后自动重启，最多等待 %s。请勿重复请求。稍后可用 tomo dev status 核对版本。\n", next, wait)
	return nil
}

func finishSelfRestart(p instance.Profile, wait time.Duration) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	next := filepath.Base(filepath.Dir(exe))
	if !strings.HasPrefix(next, "build-") || !sameDirectory(filepath.Dir(exe), filepath.Join(p.Runtime, next)) {
		return errors.New("expected a staged development controller")
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		time.Sleep(250 * time.Millisecond)
		s, err := p.Query(false)
		if err != nil || identity(s) != os.Getenv("TOMO_AFTER_DEV") || s.Draining || s.Storage != "" {
			return errors.New("deferred restart cancelled: original development service changed or unhealthy")
		}
		if s.Busy() {
			continue
		}
		err = activateIdle(p, s, next)
		if !errors.Is(err, instance.ErrLocked) && !errors.Is(err, instance.ErrBusy) {
			return err
		}
	}
	return errors.New("deferred development restart timed out; running service left intact")
}

func sameDirectory(a, b string) bool {
	x, err := os.Stat(a)
	y, other := os.Stat(b)
	return err == nil && other == nil && os.SameFile(x, y)
}

func activateIdle(p instance.Profile, expected instance.Status, next string) error {
	lock, err := instance.Lock(p.Runtime, "manager.lock")
	if err != nil {
		return err
	}
	defer lock.Close()
	v, err := load(p)
	if err != nil {
		return err
	}
	s, err := p.Query(false)
	if err != nil || identity(s) != identity(expected) || v.Current != s.Release || v.Current == next || v.Previous == next {
		return errors.New("development release changed before activation")
	}
	older := v.Previous
	v.Previous, v.Current = v.Current, next
	if err := switchTo(p, v.Previous, next, 0, func() error { return v.save(p) }); err != nil {
		return err
	}
	prune(p, v, older)
	fmt.Println("dev ready:", next)
	return nil
}
