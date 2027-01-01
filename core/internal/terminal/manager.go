// Package terminal manages process-local PTYs. Scrollback and AI permissions
// are never persisted with chat history or sent through the room event stream.
package terminal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	MaxSessions = 32
	MaxFinished = 32
	MaxHistory  = 512 << 10
	MaxInput    = 64 << 10
)

var (
	ErrMissing = errors.New("terminal not found")
	ErrClosed  = errors.New("terminal already exited")
	ErrLimit   = errors.New("terminal limit reached; close an existing terminal first")
	ErrBusy    = errors.New("terminal input queue full")
	ErrInvalid = errors.New("invalid terminal request")
	ErrDenied  = errors.New("terminal not shared with this assignment")
)

type Session struct {
	ID        string    `json:"id"`
	RoomID    string    `json:"room_id"`
	Title     string    `json:"title"`
	Directory string    `json:"directory"`
	Shell     string    `json:"shell"`
	Cols      int       `json:"cols"`
	Rows      int       `json:"rows"`
	CreatedAt time.Time `json:"created_at"`
	OwnerRun  string    `json:"owner_run,omitempty"`
	Job       bool      `json:"job,omitempty"`
	Stopped   bool      `json:"stopped,omitempty"`
	Ended     bool      `json:"ended"`
	ExitCode  int       `json:"exit_code"`
}

type Options struct {
	RoomID, Directory, Title, API, OwnerRun string
	Command                                 string // one-shot /bin/sh job, never serialized
	Profile                                 bool
	Cols, Rows                              int
}

type Frame struct {
	ID       string `json:"id"`
	From     int64  `json:"from"`
	Next     int64  `json:"next"`
	Data     string `json:"data"`
	Reset    bool   `json:"reset,omitempty"`
	Missing  bool   `json:"missing,omitempty"`
	Ended    bool   `json:"ended"`
	ExitCode int    `json:"exit_code"`
}

type process interface {
	io.ReadWriteCloser
	Resize(int, int) error
	Wait() int
	Stop()
}

type instance struct {
	Session
	proc     process
	data     []byte
	offset   int64
	stopping bool
	done     chan struct{}
	input    chan string
}

type Manager struct {
	mu       sync.Mutex
	sessions map[string]*instance
	finished []string // ended agent jobs in completion order
	allowed  map[string]bool
	changed  chan struct{}
	closed   bool
	onExit   func(Session)
}

func New() *Manager {
	return &Manager{sessions: map[string]*instance{}, allowed: map[string]bool{}, changed: make(chan struct{})}
}

// SetOnExit reports a state change even for parked terminals with no reader.
// The handler receives final metadata only and runs outside the manager lock.
func (m *Manager) SetOnExit(fn func(Session)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onExit = fn
}

func (m *Manager) signalLocked() {
	close(m.changed)
	m.changed = make(chan struct{})
}

func (m *Manager) Allow(room string, enable bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if enable && !m.closed {
		m.allowed[room] = true
	} else {
		delete(m.allowed, room)
	}
}

func (m *Manager) Allowed(room string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.allowed[room]
}

func (m *Manager) List(room string) []Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Session, 0, len(m.sessions))
	for _, p := range m.sessions {
		if room == "" || room == p.RoomID {
			out = append(out, p.Session)
		}
	}
	slices.SortFunc(out, func(a, b Session) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out
}

func (m *Manager) Get(id string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.sessions[id]; p != nil {
		return p.Session, nil
	}
	return Session{}, ErrMissing
}

func validSize(cols, rows int) bool {
	return cols >= 2 && cols <= 1024 && rows >= 1 && rows <= 512
}

func (m *Manager) Start(o Options) (Session, error) {
	if o.Cols == 0 {
		o.Cols = 96
	}
	if o.Rows == 0 {
		o.Rows = 28
	}
	if !validSize(o.Cols, o.Rows) || o.RoomID == "" || utf8.RuneCountInString(o.Title) > 80 || strings.ContainsAny(o.Title, "\r\n\x00\x1b") {
		return Session{}, ErrInvalid
	}
	if o.Command != "" && (o.Profile || len(o.Command) > MaxInput || strings.TrimSpace(o.Command) == "" || strings.ContainsRune(o.Command, '\x00')) {
		return Session{}, ErrInvalid
	}
	if o.Directory == "" {
		o.Directory, _ = os.UserHomeDir()
	}
	if !filepath.IsAbs(o.Directory) {
		return Session{}, ErrInvalid
	}
	info, err := os.Stat(o.Directory)
	if err != nil || !info.IsDir() {
		return Session{}, fmt.Errorf("%w: workspace directory unavailable", ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Session{}, ErrClosed
	}
	if o.OwnerRun != "" && !m.allowed[o.RoomID] {
		return Session{}, ErrDenied
	}
	// Count only active (non-ended) PTYs against MaxSessions and automatically
	// reap oldest ended PTYs beyond MaxFinished so exited sessions never block
	// new work, while running interactive terminals are never discarded.
	activeCount := 0
	for _, s := range m.sessions {
		if !s.Ended {
			activeCount++
		}
	}
	if activeCount >= MaxSessions {
		return Session{}, ErrLimit
	}
	for len(m.finished) > MaxFinished {
		delete(m.sessions, m.finished[0])
		m.finished = m.finished[1:]
	}
	var key [12]byte
	_, _ = rand.Read(key[:])
	p := &instance{Session: Session{
		ID: "term_" + hex.EncodeToString(key[:]), RoomID: o.RoomID, Directory: o.Directory,
		Title: strings.TrimSpace(o.Title), Cols: o.Cols, Rows: o.Rows, OwnerRun: o.OwnerRun, CreatedAt: time.Now(), Job: o.Command != "",
	}, done: make(chan struct{}), input: make(chan string, 64)}
	p.proc, p.Shell, err = startProcess(o, p.ID)
	if err != nil {
		return Session{}, err
	}
	if p.Title == "" {
		for n := 1; ; n++ {
			p.Title = fmt.Sprintf("%s %d", p.Shell, n)
			used := false
			for _, other := range m.sessions {
				if other.RoomID == p.RoomID && other.Title == p.Title {
					used = true
					break
				}
			}
			if !used {
				break
			}
		}
	}
	m.sessions[p.ID] = p
	m.signalLocked()
	go m.run(p)
	return p.Session, nil
}

func (m *Manager) run(p *instance) {
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 16384)
		var tail []byte
		for {
			n, err := p.proc.Read(buf)
			if n > 0 || len(tail) > 0 {
				b := append(tail, buf[:n]...)
				end := len(b)
				if err == nil && end > 0 {
					start := end - 1
					for start > 0 && end-start < utf8.UTFMax && !utf8.RuneStart(b[start]) {
						start--
					}
					if !utf8.FullRune(b[start:]) {
						end = start
					}
				}
				if end > 0 {
					m.record(p, strings.ToValidUTF8(string(b[:end]), "�"))
				}
				tail = append(tail[:0], b[end:]...)
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		for {
			select {
			case <-p.done:
				return
			case data := <-p.input:
				if _, err := io.WriteString(p.proc, data); err != nil {
					return
				}
			}
		}
	}()
	code := p.proc.Wait()
	// Drain the last bytes on normal exit, but do not wait indefinitely for a
	// descendant keeping the slave descriptor open.
	select {
	case <-readDone:
	case <-time.After(350 * time.Millisecond):
	}
	_ = p.proc.Close()
	<-readDone
	m.mu.Lock()
	p.Ended = true
	p.Stopped = p.stopping
	p.ExitCode = code
	// Track all ended sessions in completion order and auto-reap oldest
	// exited PTYs once the bounded output history exceeds MaxFinished.
	m.finished = append(m.finished, p.ID)
	for len(m.finished) > MaxFinished {
		delete(m.sessions, m.finished[0])
		m.finished = m.finished[1:]
	}
	close(p.done)
	m.signalLocked()
	notify := m.onExit
	final := p.Session
	m.mu.Unlock()
	if notify != nil {
		notify(final)
	}
}

// Wait observes process exit and the last PTY read. A timeout only detaches
// the waiter. A simultaneous Close cannot lose the process's true exit code.
func (m *Manager) Wait(ctx context.Context, id string) (Session, error) {
	m.mu.Lock()
	p := m.sessions[id]
	m.mu.Unlock()
	if p == nil {
		return Session{}, ErrMissing
	}
	select {
	case <-ctx.Done():
		return Session{}, ctx.Err()
	case <-p.done:
		m.mu.Lock()
		defer m.mu.Unlock()
		return p.Session, nil
	}
}

func (m *Manager) record(p *instance, text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.data = append(p.data, text...)
	if n := len(p.data) - MaxHistory; n > 0 {
		for n < len(p.data) && !utf8.RuneStart(p.data[n]) {
			n++
		}
		p.offset += int64(n)
		p.data = p.data[n:]
	}
	m.signalLocked()
}

// Offsets count UTF-8 bytes. On reconnection readers resume exactly or get
// an explicit reset if they fell behind the bounded scrollback window.
func (p *instance) frame(since int64) Frame {
	next := p.offset + int64(len(p.data))
	reset := since < p.offset || since > next || since < next && !utf8.RuneStart(p.data[since-p.offset])
	if reset {
		since = p.offset
	}
	return Frame{ID: p.ID, From: since, Next: next, Reset: reset, Data: string(p.data[since-p.offset:]), Ended: p.Ended, ExitCode: p.ExitCode}
}

func (m *Manager) Capture(id string, since int64) (Frame, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.sessions[id]; p != nil {
		return p.frame(since), nil
	}
	return Frame{}, ErrMissing
}

// A window may display multiple terminals. Multiplex their deltas on one
// request, without allocating long-lived subscriptions for hidden panes.
func (m *Manager) Watch(ctx context.Context, cursors map[string]int64) ([]Frame, error) {
	if len(cursors) == 0 || len(cursors) > 2*MaxSessions {
		return nil, ErrInvalid
	}
	for {
		m.mu.Lock()
		frames := make([]Frame, 0, len(cursors))
		for id, since := range cursors {
			p := m.sessions[id]
			if p == nil {
				frames = append(frames, Frame{ID: id, Missing: true, Ended: true})
				continue
			}
			if p.Ended || since != p.offset+int64(len(p.data)) {
				frames = append(frames, p.frame(since))
			}
		}
		changed := m.changed
		m.mu.Unlock()
		if len(frames) > 0 {
			return frames, nil
		}
		select {
		case <-ctx.Done():
			return frames, nil
		case <-changed:
		}
	}
}

func (m *Manager) Input(id, data string) error {
	if len(data) == 0 || len(data) > MaxInput {
		return ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.sessions[id]
	if p == nil {
		return ErrMissing
	}
	if p.Ended || p.stopping {
		return ErrClosed
	}
	select {
	case p.input <- data:
		return nil
	default:
		return ErrBusy
	}
}

func (m *Manager) Resize(id string, cols, rows int) error {
	if !validSize(cols, rows) {
		return ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.sessions[id]
	if p == nil {
		return ErrMissing
	}
	if p.Ended || p.stopping {
		return ErrClosed
	}
	if p.Cols == cols && p.Rows == rows {
		return nil
	}
	if err := p.proc.Resize(cols, rows); err != nil {
		return err
	}
	p.Cols, p.Rows = cols, rows
	return nil
}

// RequestStop never waits for a foreground job while holding the manager lock.
func (m *Manager) RequestStop(id string) (<-chan struct{}, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.sessions[id]
	if p == nil {
		return nil, ErrMissing
	}
	if !p.Ended && !p.stopping {
		p.stopping = true
		go p.proc.Stop()
	}
	return p.done, nil
}

func (m *Manager) Close(ctx context.Context, id string, forget bool) error {
	ch, err := m.RequestStop(id)
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-ch:
	}
	if forget {
		m.mu.Lock()
		delete(m.sessions, id)
		if i := slices.Index(m.finished, id); i >= 0 {
			m.finished = slices.Delete(m.finished, i, i+1)
		}
		m.signalLocked()
		m.mu.Unlock()
	}
	return nil
}

func (m *Manager) Shutdown(ctx context.Context) {
	m.mu.Lock()
	m.closed = true
	clear(m.allowed)
	m.mu.Unlock()
	sessions := m.List("")
	for _, s := range sessions {
		_, _ = m.RequestStop(s.ID)
	}
	for _, s := range sessions {
		_ = m.Close(ctx, s.ID, true)
	}
}
