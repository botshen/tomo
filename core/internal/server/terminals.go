package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tomo.dev/core/internal/room"
	"tomo.dev/core/internal/runtime"
	"tomo.dev/core/internal/terminal"
)

// The native app and local CLI can start an interactive shell. Browser clients,
// forwarded requests and bearer tokens intended for AI tools cannot.
func localTerminalClient(r *http.Request) bool {
	return localInteractiveClient(r, "X-Tomo-Terminal")
}

func localInteractiveClient(r *http.Request, header string) bool {
	if r.Header.Get(header) != "interactive" || r.Header.Get("Authorization") != "" ||
		r.Header.Get("Sec-Fetch-Site") != "" || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-For") != "" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "nsh" {
			return false
		}
	}
	client, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(client).IsLoopback() {
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	return strings.EqualFold(host, "localhost") || net.ParseIP(strings.Trim(host, "[]")).IsLoopback()
}

func terminalError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, terminal.ErrMissing):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, terminal.ErrClosed), errors.Is(err, terminal.ErrBusy), errors.Is(err, terminal.ErrLimit):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, terminal.ErrDenied):
		writeErr(w, http.StatusForbidden, err.Error())
	default:
		collaborationError(w, err)
	}
}

func (s *Server) terminalRoutes() {
	m := s.rooms.Terminals()
	route := func(pattern string, f http.HandlerFunc) {
		s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if !localTerminalClient(r) {
				writeErr(w, http.StatusForbidden, "local native terminal clients only")
				return
			}
			f(w, r)
		})
	}
	route("GET /api/terminals", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("room")
		writeJSON(w, http.StatusOK, map[string]any{"terminals": m.List(id), "allowed": m.Allowed(id), "ask": s.rooms.TerminalAsks(id)})
	})
	route("PATCH /api/terminals/access", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Room    string `json:"room_id"`
			Enabled bool   `json:"enabled"`
			Ask     bool   `json:"ask"`
		}
		if !readInput(w, r, &in) {
			return
		}
		if err := s.rooms.SetTerminalPolicy(in.Room, in.Enabled, in.Ask); err != nil {
			terminalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"allowed": in.Enabled, "ask": in.Ask})
	})
	start := func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Room    string `json:"room_id"`
			Title   string `json:"title"`
			Profile bool   `json:"profile"`
			Command string `json:"command"`
			View    string `json:"view"`
			Cols    int    `json:"cols"`
			Rows    int    `json:"rows"`
		}
		if !readInput(w, r, &in) {
			return
		}
		if (r.URL.Path == "/api/terminals/exec") != (in.Command != "") {
			terminalError(w, terminal.ErrInvalid)
			return
		}
		rm, ok := s.rooms.GetRoom(in.Room)
		if !ok {
			terminalError(w, room.ErrRoomNotFound)
			return
		}
		if in.View != "" && in.View != "side" && in.View != "window" {
			terminalError(w, terminal.ErrInvalid)
			return
		}
		p, err := m.Start(terminal.Options{RoomID: rm.ID, Directory: rm.WorkDir, Title: in.Title, Cols: in.Cols, Rows: in.Rows, Profile: in.Profile, Command: in.Command, API: runtime.LocalAPI()})
		if err != nil {
			terminalError(w, err)
			return
		}
		s.rooms.TerminalEvent(rm.ID, p.ID, in.View)
		writeJSON(w, http.StatusCreated, map[string]any{"terminal": p})
	}
	route("POST /api/terminals", start)
	route("POST /api/terminals/exec", start)
	route("POST /api/terminals/watch", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Cursors map[string]int64 `json:"cursors"`
		}
		if !readInput(w, r, &in) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		frames, err := m.Watch(ctx, in.Cursors)
		if err != nil {
			terminalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"frames": frames})
	})
	route("GET /api/terminals/{id}/wait", func(w http.ResponseWriter, r *http.Request) {
		seconds := 600
		if raw := r.URL.Query().Get("timeout"); raw != "" {
			val, err := strconv.Atoi(raw)
			if err != nil || val < 1 || val > 600 {
				terminalError(w, terminal.ErrInvalid)
				return
			}
			seconds = val
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Duration(seconds)*time.Second)
		defer cancel()
		p, err := m.Wait(ctx, r.PathValue("id"))
		if errors.Is(err, context.DeadlineExceeded) {
			writeErr(w, http.StatusGatewayTimeout, "terminal still running. Waiting timed out")
			return
		}
		if err != nil {
			terminalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"terminal": p})
	})
	route("GET /api/terminals/{id}/capture", func(w http.ResponseWriter, r *http.Request) {
		var since int64
		if raw := r.URL.Query().Get("from"); raw != "" {
			val, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || val < 0 {
				terminalError(w, terminal.ErrInvalid)
				return
			}
			since = val
		}
		frame, err := m.Capture(r.PathValue("id"), since)
		if err != nil {
			terminalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, frame)
	})
	route("POST /api/terminals/{id}/input", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Data string `json:"data"`
		}
		if !readInput(w, r, &in) {
			return
		}
		if err := m.Input(r.PathValue("id"), in.Data); err != nil {
			terminalError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	})
	route("POST /api/terminals/{id}/resize", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Cols int `json:"cols"`
			Rows int `json:"rows"`
		}
		if !readInput(w, r, &in) {
			return
		}
		if err := m.Resize(r.PathValue("id"), in.Cols, in.Rows); err != nil {
			terminalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	route("POST /api/terminals/{id}/open", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			View string `json:"view"`
		}
		if !readInput(w, r, &in) {
			return
		}
		if in.View != "side" && in.View != "window" {
			terminalError(w, terminal.ErrInvalid)
			return
		}
		p, err := m.Get(r.PathValue("id"))
		if err != nil {
			terminalError(w, err)
			return
		}
		s.rooms.TerminalEvent(p.RoomID, p.ID, in.View)
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	})
	closeTerminal := func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		p, err := m.Get(id)
		if err != nil {
			terminalError(w, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := m.Close(ctx, id, r.Method == http.MethodDelete); err != nil {
			terminalError(w, err)
			return
		}
		s.rooms.TerminalEvent(p.RoomID, id, "")
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
	route("POST /api/terminals/{id}/stop", closeTerminal)
	route("DELETE /api/terminals/{id}", closeTerminal)
}
