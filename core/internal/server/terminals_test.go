package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
	"tomo.dev/core/internal/terminal"
)

func TestNativeTerminalBoundary(t *testing.T) {
	calls := make(bridge, 8)
	svc := room.NewService("", calls)
	if err := svc.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	rm := svc.CreateRoom("Local", []model.Member{{Alias: "A"}}, t.TempDir())
	api := New(svc, nil, nil)
	makeRequest := func(method, path, body string) *http.Request {
		r := httptest.NewRequest(method, "http://localhost/api/terminals"+path, strings.NewReader(body))
		r.RemoteAddr = net.JoinHostPort(net.IPv6loopback.String(), "3000")
		r.Header.Set("X-Tomo-Terminal", "interactive")
		return r
	}
	for _, edit := range []func(*http.Request){
		func(r *http.Request) { r.Header.Del("X-Tomo-Terminal") },
		func(r *http.Request) { r.Header.Set("Origin", "http://localhost:3000") },
		func(r *http.Request) { r.Header.Set("Origin", "https://example.org") },
		func(r *http.Request) { r.Header.Set("Authorization", "Bearer other") },
		func(r *http.Request) { r.Host = "example.org" },
		func(r *http.Request) { r.RemoteAddr = "external:1" },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
	} {
		r := makeRequest("GET", "", "")
		edit(r)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Errorf("wrong status for non-native request %d", w.Code)
		}
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip()
	}
	t.Setenv("SHELL", "/bin/sh")
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	defer svc.Terminals().Shutdown(ctx)
	call := func(method, path, body string, status int, dst any) {
		t.Helper()
		r := makeRequest(method, path, body)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(method, path, w.Code)
		}
		if dst != nil && json.Unmarshal(w.Body.Bytes(), dst) != nil {
			t.Fatal("malformed response")
		}
	}
	call("POST", "", `{"room_id":"`+rm.ID+`","command":"forbidden"}`, 400, nil)
	call("POST", "/exec", `{"room_id":"`+rm.ID+`"}`, 400, nil)
	var job struct{ Terminal terminal.Session }
	call("POST", "/exec", `{"room_id":"`+rm.ID+`","command":"printf result; exit 9"}`, 201, &job)
	jobID := job.Terminal.ID
	call("GET", "/"+jobID+"/wait?timeout=0", "", 400, nil)
	call("GET", "/"+jobID+"/wait?timeout=3", "", 200, &job)
	if !job.Terminal.Job || !job.Terminal.Ended || job.Terminal.ExitCode != 9 || job.Terminal.Stopped {
		t.Fatal("incorrect job exit status")
	}
	call("DELETE", "/"+jobID, "", 200, nil)
	var out struct{ Terminal terminal.Session }
	stream, unsub := svc.SubscribeViews("different-room", nil)
	defer unsub()
	<-stream
	call("POST", "", `{"room_id":"`+rm.ID+`","view":"window"}`, 201, &out)
	select {
	case ev := <-stream:
		if ev.Type != "terminal_changed" || ev.TerminalID != out.Terminal.ID || ev.View != "window" {
			t.Fatal("missing window request")
		}
	case <-ctx.Done():
		t.Fatal("timeout")
	}
	path := "/" + out.Terminal.ID
	call("POST", path+"/resize", `{"cols":0,"rows":0}`, 400, nil)
	call("POST", path+"/input", `{"data":"printf 'terminal-%d\\n' 21; exit 0\r"}`, 202, nil)
	var frame terminal.Frame
	for {
		call("GET", path+"/capture", "", 200, &frame)
		if frame.Ended {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("terminal did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(frame.Data, "terminal-21") || frame.ExitCode != 0 {
		t.Fatal("missing output")
	}
	call("DELETE", path, "", 200, nil)
	call("GET", path+"/capture", "", 404, nil)
	call("PATCH", "/access", `{"room_id":"`+rm.ID+`","enabled":true}`, 200, nil)
	if !svc.Terminals().Allowed(rm.ID) {
		t.Fatal("missing permission")
	}
}
func TestDraftControlsRequireLocalInteractiveRequest(t *testing.T) {
	svc := room.NewService(t.TempDir(), nil)
	rm := svc.CreateRoom("review", []model.Member{{Alias: "A"}}, t.TempDir())
	api := New(svc, nil, nil)
	for _, allowed := range []bool{false, true} {
		for _, endpoint := range []string{"changes", "copies"} {
			method := "PATCH"
			if endpoint == "changes" {
				method = "GET"
			}
			r := httptest.NewRequest(method, "http://localhost/api/rooms/"+rm.ID+"/"+endpoint, strings.NewReader("{\"enabled\":false}"))
			r.RemoteAddr = net.JoinHostPort(net.IPv6loopback.String(), "3070")
			r.Header.Set("X-Tomo-Local", "interactive")
			if !allowed {
				r.Header.Set("Authorization", "Bearer test")
			}
			w := httptest.NewRecorder()
			api.ServeHTTP(w, r)
			if (w.Code == 403) == allowed {
				t.Fatal(endpoint, allowed, w.Code)
			}
		}
	}
}

func TestLocalSearchRejectsBrowserAndAgentAccess(t *testing.T) {
	svc := room.NewService("", nil)
	rm := svc.CreateRoom("QA", []model.Member{{Alias: "A"}}, "")
	if _, err := svc.PostCrossAgentMessage(rm.ID, "A", "local-only"); err != nil {
		t.Fatal(err)
	}
	api := New(svc, nil, nil)
	for _, kind := range []string{"missing", "agent", "browser", "desktop"} {
		r := httptest.NewRequest("POST", "http://localhost/api/search", strings.NewReader(`{"query":"local"}`))
		r.RemoteAddr = net.JoinHostPort(net.IPv6loopback.String(), "3070")
		if kind != "missing" {
			r.Header.Set("X-Tomo-Local", "interactive")
		}
		if kind == "agent" {
			r.Header.Set("Authorization", "Bearer test")
		}
		if kind == "browser" {
			r.Header.Set("Origin", "http://localhost")
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if kind == "desktop" {
			if w.Code != 200 || !strings.Contains(w.Body.String(), "local-only") || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal(kind, w.Code)
			}
		} else if w.Code != 403 || strings.Contains(w.Body.String(), "local-only") {
			t.Fatal(kind, w.Code)
		}
	}
}
