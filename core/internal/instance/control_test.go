package instance

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProfileIsolation(t *testing.T) {
	home := t.TempDir()
	dev, _ := New(home, Dev)
	work, _ := New(home, Work)
	if dev.Data == work.Data || dev.Addr == work.Addr || dev.Socket() == work.Socket() {
		t.Fatal("shared profile resources")
	}
	env := dev.Environment([]string{"KEEP=1", "TOMO_API_URL=" + work.URL(), "TOMO_SESSION_ID=leak", "TOMO_GRANT=leak", "TOMO_DATA_DIR=" + work.Data, "TOMO_MANAGED=work"})
	if !slices.Equal(env, []string{"KEEP=1", "TOMO_ADDR=" + dev.Addr, "TOMO_API_URL=" + dev.URL(), "TOMO_DATA_DIR=" + dev.Data}) {
		t.Fatal("unsafe profile inheritance")
	}
	if err := work.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(work.Data, dev.Data); err != nil {
		t.Skip("symlinks not available")
	}
	if dev.Prepare() == nil {
		t.Fatal("accepted shared data symlink")
	}
	if _, err := New(home, "staging"); err == nil {
		t.Fatal("unknown profile silently accepted")
	}
}

func TestDirectoryLock(t *testing.T) {
	dir := t.TempDir()
	lock, err := Lock(dir, "service.lock")
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Lock(dir, "service.lock"); err == nil {
		second.Close()
		t.Fatal("second service acquired same directory")
	} else if !errors.Is(err, ErrLocked) {
		t.Fatal("lock contention must be distinguishable from IO failure")
	}
	lock.Close()
	if next, err := Lock(dir, "service.lock"); err != nil {
		t.Fatal(err)
	} else {
		next.Close()
	}
}

func TestStopIsAtomicWithActiveWritesAndWork(t *testing.T) {
	p, _ := New(t.TempDir(), Dev)
	for _, busy := range []Status{{Tasks: 1}, {Terminals: 1}, {Checks: 1}, {Storage: "pending"}, {Storage: "unreadable"}} {
		g := NewGate(p, "test", func() Status { return busy })
		if _, ok := g.inspect(true); ok {
			t.Fatal("stopped active work")
		}
	}
	g := NewGate(p, "test", func() Status { return Status{} })
	started, done, released := make(chan struct{}), make(chan struct{}), make(chan struct{})
	api := g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-done
	}))
	go func() {
		defer close(released)
		api.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/start", nil))
	}()
	<-started
	if s, ok := g.inspect(true); ok || s.Writes != 1 {
		t.Error("stopped an in-flight request")
	}
	close(done)
	<-released
	if _, ok := g.inspect(true); !ok {
		t.Fatal("idle service did not drain")
	}
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, httptest.NewRequest("POST", "/another", nil))
	if rec.Code != 503 {
		t.Fatal("new write while draining")
	}
}

func TestPrivateControlDoesNotStopAnotherProfile(t *testing.T) {
	// macOS caps Unix-domain socket paths at 104 bytes.
	root, err := os.MkdirTemp("/tmp", "tomo-ctl-")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(root)
	p, _ := New(root, Dev)
	if err = p.Prepare(); err != nil {
		t.Fatal(err)
	}
	g := NewGate(p, "test", func() Status { return Status{Tasks: 1} })
	ln, err := g.Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if s, err := p.Query(true); !errors.Is(err, ErrBusy) || s.Tasks != 1 {
		t.Fatal("missing busy refusal")
	}
	other := p
	other.Name = Work
	if _, err := other.Query(true); err == nil {
		t.Fatal("mismatched stop authorized")
	}
	select {
	case <-g.Stop():
		t.Fatal("unexpected shutdown")
	default:
	}
	if filepath.Dir(p.Socket()) != p.Runtime || !strings.Contains(p.Runtime, ".tomo-runtime") {
		t.Fatal("unsafe socket path")
	}
}
