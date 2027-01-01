//go:build darwin || linux

package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

type localPTY struct {
	*os.File
	cmd *exec.Cmd
}

func startProcess(o Options, id string) (process, string, error) {
	shell := os.Getenv("SHELL")
	if !filepath.IsAbs(shell) {
		shell = "/bin/sh"
	}
	args := []string{"-i"}
	if o.Command != "" {
		shell, args = "/bin/sh", []string{"-c", o.Command}
	} else if o.Profile {
		args = []string{"-l", "-i"}
	} else {
		switch filepath.Base(shell) {
		case "zsh":
			args = []string{"-f", "-i"}
		case "bash":
			args = []string{"--noprofile", "--norc", "-i"}
		case "fish":
			args = []string{"--no-config", "-i"}
		default:
			shell = "/bin/sh"
		}
	}
	cmd := exec.Command(shell, args...)
	cmd.Dir = o.Directory
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "TOMO_") || strings.HasPrefix(kv, "PWD=") {
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if info, err := os.Stat(filepath.Join(dir, "tomo")); err == nil && !info.IsDir() {
			cmd.Env = append(cmd.Env, "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		}
	}
	if !o.Profile {
		cmd.Env = append(cmd.Env, "ENV=/dev/null", "HISTFILE=/dev/null", "PS1=tomo > ", "PROMPT=tomo > ", "PROMPT_EOL_MARK=")
	}
	cmd.Env = append(cmd.Env, "SHELL="+shell, "PWD="+o.Directory, "TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=Tomo",
		"TOMO_SESSION_ID="+o.RoomID, "TOMO_TERMINAL_ID="+id, "TOMO_API_URL="+o.API)
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(o.Cols), Rows: uint16(o.Rows)})
	if err != nil {
		return nil, "", err
	}
	// A pollable descriptor makes Close wake both the reader and a blocked
	// writer, including when a terminal program stops consuming input.
	fd, err := unix.Dup(int(f.Fd()))
	_ = f.Close()
	if err == nil {
		unix.CloseOnExec(fd)
		err = unix.SetNonblock(fd, true)
		if err != nil {
			_ = unix.Close(fd)
		}
	}
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, "", err
	}
	file := os.NewFile(uintptr(fd), "tomo-pty")
	return &localPTY{file, cmd}, filepath.Base(shell), nil
}

func (p *localPTY) Resize(cols, rows int) error {
	c, err := p.SyscallConn()
	if err != nil {
		return err
	}
	var inner error
	if err := c.Control(func(fd uintptr) {
		inner = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(cols), Row: uint16(rows)})
	}); err != nil {
		return err
	}
	return inner
}

func (p *localPTY) Wait() int {
	_ = p.cmd.Wait()
	if p.cmd.ProcessState == nil {
		return -1
	}
	return p.cmd.ProcessState.ExitCode()
}

func (p *localPTY) Stop() {
	// Hang up the terminal, including the foreground process group. A shell
	// ignoring SIGHUP is still reaped even when it refuses a normal exit.
	_ = p.Close()
	_ = p.cmd.Process.Signal(unix.SIGHUP)
	time.AfterFunc(750*time.Millisecond, func() { _ = p.cmd.Process.Kill() })
}
