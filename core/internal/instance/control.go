package instance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

// Status deliberately excludes message bodies, command lines and credentials.
type Status struct {
	Profile   string `json:"profile"`
	Release   string `json:"release"`
	PID       int    `json:"pid"`
	Tasks     int    `json:"tasks"`
	Checks    int    `json:"checks"`
	Terminals int    `json:"terminals"`
	Writes    int    `json:"writes"`
	Storage   string `json:"storage,omitempty"`
	Draining  bool   `json:"draining"`
}

func (s Status) Busy() bool {
	return s.Tasks+s.Checks+s.Terminals+s.Writes != 0 || s.Storage != "" || s.Draining
}

func (s Status) Summary() string {
	return fmt.Sprintf("%s %s (pid %d): tasks=%d checks=%d terminals=%d writes=%d storage=%q draining=%t",
		s.Profile, s.Release, s.PID, s.Tasks, s.Checks, s.Terminals, s.Writes, s.Storage, s.Draining)
}

// Gate makes "idle -> shutdown" atomic with respect to accepting new work.
// SSE subscribers and read-only long polls are cancelled on shutdown, not
// counted as jobs. A long-running model is tracked by the room service.
type Gate struct {
	Profile  Profile
	Release  string
	Inspect  func() Status
	stop     chan struct{}
	mu       sync.Mutex
	writes   int
	draining bool
}

func NewGate(p Profile, release string, inspect func() Status) *Gate {
	return &Gate{Profile: p, Release: release, Inspect: inspect, stop: make(chan struct{})}
}

func (g *Gate) Stop() <-chan struct{} { return g.stop }

func (g *Gate) Wrap(api http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
			g.mu.Lock()
			if g.draining {
				g.mu.Unlock()
				http.Error(w, "Tomo is restarting", http.StatusServiceUnavailable)
				return
			}
			g.writes++
			g.mu.Unlock()
			defer func() { g.mu.Lock(); g.writes--; g.mu.Unlock() }()
		}
		api.ServeHTTP(w, r)
	})
}

func (g *Gate) inspect(stop bool) (Status, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.Inspect()
	s.Profile, s.Release, s.PID = g.Profile.Name, g.Release, os.Getpid()
	s.Writes, s.Draining = g.writes, g.draining
	if stop && !s.Busy() {
		g.draining = true
		return s, true
	}
	return s, false
}

// Control is local-only, outside the HTTP API. The lifetime data lock and
// TCP listener must already be held before unlinking a crashed owner's socket.
func (g *Gate) Listen() (net.Listener, error) {
	path := g.Profile.Socket()
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("unexpected file at Tomo control socket")
		}
		if err = os.Remove(path); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		s, _ := g.inspect(false)
		_ = json.NewEncoder(w).Encode(s)
	})
	mux.HandleFunc("POST /stop/"+g.Profile.Name, func(w http.ResponseWriter, r *http.Request) {
		s, ok := g.inspect(true)
		if !ok {
			w.WriteHeader(http.StatusConflict)
		}
		_ = json.NewEncoder(w).Encode(s)
		if ok {
			w.(http.Flusher).Flush()
			close(g.stop)
		}
	})
	srv := http.Server{Handler: mux, ReadHeaderTimeout: time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	return ln, nil
}

var ErrBusy = errors.New("Tomo still has work or unsaved state")

func (p Profile) Query(stop bool) (Status, error) {
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", p.Socket())
	}}
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: noRedirect}
	action, path := "GET", "/status"
	if stop {
		action, path = "POST", "/stop/"+p.Name
	}
	req, err := http.NewRequest(action, "http://tomo"+path, nil)
	if err != nil {
		return Status{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return Status{}, err
	}
	defer resp.Body.Close()
	var s Status
	if json.NewDecoder(resp.Body).Decode(&s) != nil || s.Profile != p.Name || s.PID <= 0 {
		return Status{}, errors.New("Tomo control identity mismatch")
	}
	if resp.StatusCode == http.StatusConflict {
		return s, fmt.Errorf("%w: %s", ErrBusy, s.Summary())
	}
	if resp.StatusCode != http.StatusOK {
		return s, errors.New("Tomo control request failed")
	}
	return s, nil
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (p Profile) Healthy() bool {
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: time.Second, CheckRedirect: noRedirect}
	resp, err := client.Get(p.URL() + "/api/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var result struct {
		OK                        bool
		Profile, Service, Storage string
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&result) == nil &&
		result.OK && result.Profile == p.Name && result.Service == "tomod" && result.Storage == ""
}
