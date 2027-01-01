// Package instance defines the two local Tomo profiles. The UI, CLI, daemon,
// model tools and terminal must agree about the profile, even for nested starts.
package instance

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const (
	Dev  = "dev"
	Work = "work"
)

var ErrLocked = errors.New("Tomo directory is already in use")

type Profile struct {
	Name, Addr, Data, Runtime string
}

func New(home, name string) (Profile, error) {
	if !filepath.IsAbs(home) {
		return Profile{}, errors.New("Tomo requires an absolute home directory")
	}
	p := Profile{Name: name, Runtime: filepath.Join(home, ".tomo-runtime", name)}
	switch name {
	case Dev:
		p.Addr, p.Data = "127.0.0.1:4790", filepath.Join(home, ".tomo-dev")
	case Work:
		p.Addr, p.Data = "127.0.0.1:4789", filepath.Join(home, ".tomo")
	default:
		return Profile{}, errors.New("unknown Tomo profile")
	}
	return p, nil
}

func (p Profile) URL() string    { return "http://" + p.Addr }
func (p Profile) Socket() string { return filepath.Join(p.Runtime, "control.sock") }

// A symlink to the other profile defeats data isolation even on separate ports.
func (p Profile) Prepare() error {
	for _, dir := range []string{filepath.Dir(p.Runtime), p.Runtime, p.Data} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return errors.New("Tomo requires separate, non-symlink profile directories")
		}
		if dir != p.Data && info.Mode().Perm()&0077 != 0 {
			return errors.New("Tomo runtime directory must be private (mode 0700)")
		}
	}
	return nil
}

// Remove the caller's grant, model tool spec, session and routing information.
// A daemon started by an agent must not become an extension of the caller.
func (p Profile) Environment(env []string) []string {
	out := make([]string, 0, len(env)+3)
	for _, v := range env {
		if !strings.HasPrefix(v, "TOMO_") {
			out = append(out, v)
		}
	}
	return append(out, "TOMO_ADDR="+p.Addr, "TOMO_API_URL="+p.URL(), "TOMO_DATA_DIR="+p.Data)
}
