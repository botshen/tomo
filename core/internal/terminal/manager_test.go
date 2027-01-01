package terminal

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestFramesAreBoundedAndUTF8Aligned(t *testing.T) {
	m := New()
	p := &instance{Session: Session{ID: "t"}}
	m.sessions[p.ID] = p
	m.record(p, strings.Repeat("桥", MaxHistory/3+1))
	f, _ := m.Capture("t", 0)
	if !f.Reset || len(f.Data) > MaxHistory || !utf8.ValidString(f.Data) || f.From != 3 || f.Next-f.From != int64(len(f.Data)) {
		t.Fatal("incorrect history reset", f.From, f.Next)
	}
	bad, _ := m.Capture("t", f.From+1)
	if !bad.Reset || bad.Data != f.Data {
		t.Fatal("split UTF-8 sequence")
	}
	m.record(p, "x")
	a, _ := m.Capture("t", f.Next)
	if a.Reset || a.Data != "x" || a.Next != f.Next+1 {
		t.Fatal("unexpected replay")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if frames, err := m.Watch(ctx, map[string]int64{"t": a.Next}); err != nil || len(frames) != 0 {
		t.Fatal("cannot cancel long poll")
	}
}

func readUntil(t *testing.T, m *Manager, id, key string) (string, int64) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	var text string
	var offset int64
	for {
		frames, err := m.Watch(ctx, map[string]int64{id: offset})
		if err != nil || len(frames) != 1 {
			t.Fatalf("timeout waiting for %q", key)
		}
		f := frames[0]
		text += f.Data
		offset = f.Next
		if strings.Contains(text, key) {
			return text, offset
		}
		if f.Ended {
			t.Fatalf("process ended before %q", key)
		}
	}
}

func TestPTYInteractionAndShutdown(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip()
	}
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("TOMO_GRANT", "not-shared")
	m := New()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	defer m.Shutdown(ctx)
	opts := Options{RoomID: "example-room", Directory: t.TempDir()}
	a, err := m.Start(opts)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Start(opts)
	if err != nil || a.ID == b.ID || a.Title == b.Title || len(m.List(opts.RoomID)) != 2 {
		t.Fatal(err)
	}
	if err := m.Resize(a.ID, 83, 21); err != nil {
		t.Fatal(err)
	}
	if err := m.Input(a.ID, `printf '%s:%s:%s\n' "$TOMO_SESSION_ID" "$TOMO_GRANT" '星桥'; stty size`+"\r"); err != nil {
		t.Fatal(err)
	}
	text, n := readUntil(t, m, a.ID, "21 83")
	if !strings.Contains(text, "example-room::星桥") || strings.Contains(text, "not-shared") {
		t.Fatal("incorrect PTY environment")
	}
	if f, _ := m.Capture(b.ID, 0); strings.Contains(f.Data, "星桥") {
		t.Fatal("cross terminal output")
	}
	if err := m.Input(a.ID, "printf 'done-%d\\n' 42; exit 7\r"); err != nil {
		t.Fatal(err)
	}
	var tail string
	for {
		frames, err := m.Watch(ctx, map[string]int64{a.ID: n})
		if err != nil || len(frames) != 1 {
			t.Fatal("terminal did not exit", err)
		}
		f := frames[0]
		if f.From != n || f.Reset {
			t.Fatal("invalid offset")
		}
		n = f.Next
		tail += f.Data
		if f.Ended {
			if f.ExitCode != 7 || !strings.Contains(tail, "done-42") {
				t.Fatal("lost exit status or output")
			}
			break
		}
	}
	if err := m.Input(a.ID, "x"); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	if err := m.Close(ctx, a.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(a.ID); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
	if err := m.Input(b.ID, "PS1=READY$((9+6)); /bin/sh -c 'printf \"running-%d\\n\" 3; exec sleep 10'\r"); err != nil {
		t.Fatal(err)
	}
	readUntil(t, m, b.ID, "running-3")
	if err := m.Input(b.ID, "\x03"); err != nil {
		t.Fatal(err)
	}
	readUntil(t, m, b.ID, "READY15")
	if err := m.Input(b.ID, "printf 'recovered-%d\\n' 5\r"); err != nil {
		t.Fatal(err)
	}
	readUntil(t, m, b.ID, "recovered-5")
	m.Shutdown(ctx)
	if len(m.List("")) != 0 {
		t.Fatal("terminal leaked")
	}
	if _, err := m.Start(opts); !errors.Is(err, ErrClosed) {
		t.Fatal("reopened after shutdown")
	}
}

func TestAutoReapEndedPTYsDoesNotBlockNewSessions(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip()
	}
	t.Setenv("SHELL", "/bin/sh")
	m := New()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	defer m.Shutdown(ctx)

	dir := t.TempDir()
	// Start and finish more jobs than MaxSessions to ensure exited PTYs are
	// reaped automatically and never block subsequent sessions.
	total := MaxFinished + 4
	for i := 0; i < total; i++ {
		s, err := m.Start(Options{RoomID: "room", Directory: dir, Command: "exit 0"})
		if err != nil {
			t.Fatalf("job %d failed to start: %v", i, err)
		}
		if _, err := m.Wait(ctx, s.ID); err != nil {
			t.Fatalf("job %d wait failed: %v", i, err)
		}
	}
	if n := len(m.List("room")); n > MaxFinished {
		t.Fatalf("ended PTYs not reaped: got %d > %d", n, MaxFinished)
	}
	// Active session still starts cleanly.
	live, err := m.Start(Options{RoomID: "room", Directory: dir})
	if err != nil || live.Ended {
		t.Fatalf("live interactive shell failed after reaping: %v", err)
	}
}
