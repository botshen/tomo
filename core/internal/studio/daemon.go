// Package studio builds and switches Tomo releases without stopping the app
// that is doing the development. No control command signals a PID or takes
// over an existing TCP listener.
package studio

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"tomo.dev/core/internal/instance"
)

var errOccupied = errors.New("port occupied by an unmanaged service; leave it running and close it yourself when idle")

// Check both identities. An older Tomo, a disconnected manager, or a
// different program on this port must never be stopped or reused.
func running(p instance.Profile) (instance.Status, bool, error) {
	status, err := p.Query(false)
	if err == nil {
		if !p.Healthy() {
			return status, true, errors.New("managed service is unhealthy; inspect its logs and storage")
		}
		return status, true, nil
	}
	ln, err := net.Listen("tcp", p.Addr)
	if err != nil {
		return status, false, errOccupied
	}
	ln.Close()
	return status, false, nil
}

func stop(p instance.Profile, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	for {
		s, err := p.Query(true)
		if err == nil {
			break
		}
		if !errors.Is(err, instance.ErrBusy) || time.Now().After(deadline) || s.Storage != "" {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
	// Wait for the database lock to be released, not just the TCP port.
	deadline = time.Now().Add(9 * time.Second)
	for time.Now().Before(deadline) {
		if lock, err := instance.Lock(p.Data, "service.lock"); err == nil {
			lock.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("service has not finished saving; no replacement started")
}

func launch(p instance.Profile, release string) error {
	exe := filepath.Join(p.Runtime, release, "tomod")
	log, err := os.OpenFile(filepath.Join(p.Runtime, "tomod.log"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.Env = append(p.Environment(os.Environ()), "TOMO_MANAGED="+p.Name, "TOMO_RELEASE="+release)
	detach(cmd)
	if err = cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	deadline := time.Now().Add(15 * time.Second)
	failedChecks := 0
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return errors.New("service failed to start; see tomo " + p.Name + " logs")
		case <-time.After(60 * time.Millisecond):
		}
		s, err := p.Query(false)
		if err == nil && s.PID == cmd.Process.Pid && s.Release == release {
			if p.Healthy() {
				return nil
			}
			// The control socket can precede HTTP readiness by a few ms.
			// Ask this managed candidate to drain before rolling back.
			failedChecks++
			if failedChecks >= 8 {
				if err := stop(p, 0); err != nil {
					return fmt.Errorf("candidate health check failed, cannot drain: %w", err)
				}
				return errors.New("candidate health check failed")
			}
		}
	}
	// An unresponsive process is not safe to kill by PID. A rollback will
	// only succeed if the port and data lock are once again available.
	return errors.New("new service did not pass its health check")
}

func switchTo(p instance.Profile, previous, next string, wait time.Duration, save func() error) error {
	if _, err := os.Stat(filepath.Join(p.Runtime, next, "tomod")); err != nil {
		return err
	}
	status, online, err := running(p)
	if err != nil {
		return err
	}
	if online {
		if previous != status.Release {
			return errors.New("running release differs from the recorded version; refusing to replace it")
		}
		if err := stop(p, wait); err != nil {
			return err
		}
	}
	if err = launch(p, next); err == nil {
		if err = save(); err == nil {
			return nil
		}
		if stopErr := stop(p, 0); stopErr != nil {
			return errors.Join(err, stopErr)
		}
	}
	if previous != "" {
		if restore := launch(p, previous); restore != nil {
			return errors.Join(err, fmt.Errorf("restore failed: %w", restore))
		}
		return fmt.Errorf("previous release restored: %w", err)
	}
	return err
}
