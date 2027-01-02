package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
	"tomo.dev/core/internal/runtime"
)

// Native clients normally omit Origin. A website opened in a browser must
// not be able to drive a local agent or read its transcript.
func allowOrigin(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || !(u.Scheme == "nsh" || (u.Scheme == "http" || u.Scheme == "https") &&
		(u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())) {
		writeErr(w, http.StatusForbidden, "untrusted origin")
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Add("Vary", "Origin")
	return true
}

func collaborationError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, room.ErrRoomNotFound), errors.Is(err, room.ErrMemberNotFound), errors.Is(err, room.ErrRunNotFound):
		status = http.StatusNotFound
	case errors.Is(err, room.ErrRoomBusy), errors.Is(err, room.ErrFinished), errors.Is(err, room.ErrNoteChanged), errors.Is(err, room.ErrQuestionChanged):
		status = http.StatusConflict
	case errors.Is(err, room.ErrDenied):
		status = http.StatusForbidden
	case errors.Is(err, room.ErrLimit):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusGatewayTimeout
	}
	writeErr(w, status, err.Error())
}

func readInput(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil || d.Decode(&struct{}{}) != io.EOF {
		writeErr(w, http.StatusBadRequest, "invalid JSON request")
		return false
	}
	return true
}

func (s *Server) collaborationRoutes() {
	s.mux.HandleFunc("GET /api/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		rm, ok := s.rooms.GetRoom(r.PathValue("id"))
		if !ok {
			collaborationError(w, room.ErrRoomNotFound)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})
	s.mux.HandleFunc("POST /api/rooms/{id}/open", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			View      string   `json:"view"`
			MessageID string   `json:"message_id"`
			RoomIDs   []string `json:"room_ids"`
		}
		if !readInput(w, r, &input) {
			return
		}
		var err error
		switch {
		case input.RoomIDs == nil:
			err = s.rooms.ShowMessage(r.PathValue("id"), input.View, input.MessageID)
		case input.MessageID != "":
			err = room.ErrInvalid
		default:
			err = s.rooms.ShowRooms(r.PathValue("id"), input.View, input.RoomIDs)
		}
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"requested": input.View})
	})
	s.mux.HandleFunc("GET /api/rooms/{id}/context", func(w http.ResponseWriter, r *http.Request) {
		refs, err := s.rooms.References(r.PathValue("id"))
		if err != nil {
			collaborationError(w, err)
			return
		}
		if refs == nil {
			refs = []model.Reference{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"references": refs})
	})
	s.mux.HandleFunc("GET /api/rooms/{id}/workflows", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.rooms.RoomWorkflows(r.PathValue("id"))
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"workflows": items})
	})
	s.mux.HandleFunc("GET /api/rooms/{id}/policy", func(w http.ResponseWriter, r *http.Request) {
		policy, err := s.rooms.RoomPolicy(r.PathValue("id"))
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"policy": policy})
	})
	s.mux.HandleFunc("PATCH /api/rooms/{id}/team", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Mode string `json:"mode"`
		}
		if !readInput(w, r, &input) {
			return
		}
		rm, err := s.rooms.SetTeamMode(r.PathValue("id"), input.Mode)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})
	s.mux.HandleFunc("POST /api/rooms/{id}/delegate", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			model.Plan
			MemberID   string `json:"member_id"`
			Goal       string `json:"goal"`
			AutoResume *bool  `json:"auto_resume"`
		}
		if !readInput(w, r, &input) {
			return
		}
		batch, err := s.rooms.Delegate(context.Background(), r.PathValue("id"), input.MemberID, input.Goal, input.Plan, input.AutoResume == nil || *input.AutoResume)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, batch)
	})
	s.mux.HandleFunc("GET /api/runs", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("view") == "history" {
			if q.Get("room_id") == "" || q.Has("root_id") || q.Has("active") {
				collaborationError(w, room.ErrInvalid)
				return
			}
			rows, err := s.rooms.RunHistory(q.Get("room_id"))
			if err != nil {
				collaborationError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"runs": rows})
			return
		}
		runs := s.rooms.Runs(q.Get("room_id"), q.Get("root_id"), q.Get("active") == "true")
		writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
	})
	s.mux.HandleFunc("GET /api/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		x, err := s.rooms.GetRun(r.PathValue("id"))
		runResponse(w, x, err)
	})
	s.mux.HandleFunc("GET /api/runs/{id}/result", func(w http.ResponseWriter, r *http.Request) {
		x, err := s.rooms.Aggregate(r.PathValue("id"))
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"result": x})
	})
	s.mux.HandleFunc("GET /api/runs/{id}/wait", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if until := q.Get("until"); until != "" && until != "done" && until != "waiting_input" {
			collaborationError(w, room.ErrInvalid)
			return
		}
		timeout := 120
		if raw := q.Get("timeout"); raw != "" {
			t, err := strconv.Atoi(raw)
			if err != nil || t < 1 || t > 600 {
				collaborationError(w, room.ErrInvalid)
				return
			}
			timeout = t
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeout)*time.Second)
		defer cancel()
		x, err := s.rooms.WaitRun(ctx, r.PathValue("id"), q.Get("until") == "waiting_input")
		runResponse(w, x, err)
	})
	s.mux.HandleFunc("POST /api/runs/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		x, err := s.rooms.Stop(r.PathValue("id"))
		runResponse(w, x, err)
	})
	s.mux.HandleFunc("POST /api/runs/{id}/budget", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Step   int    `json:"step"`
			Choice string `json:"choice"`
			Action string `json:"action"`
		}
		if !readInput(w, r, &input) {
			return
		}
		x, err := s.rooms.ResolveBudget(r.PathValue("id"), input.Step, input.Choice, input.Action)
		runResponse(w, x, err)
	})
	s.mux.HandleFunc("POST /api/runs/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Instruction string `json:"instruction"`
		}
		if !readInput(w, r, &input) {
			return
		}
		x, err := s.rooms.Resume(context.Background(), r.PathValue("id"), input.Instruction)
		runResponse(w, x, err)
	})
	s.mux.HandleFunc("PATCH /api/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			AutoResume *bool `json:"auto_resume"`
		}
		if !readInput(w, r, &input) {
			return
		}
		if input.AutoResume == nil {
			collaborationError(w, room.ErrInvalid)
			return
		}
		x, err := s.rooms.SetAutoResume(r.PathValue("id"), *input.AutoResume)
		runResponse(w, x, err)
	})
	s.mux.HandleFunc("POST /api/runs/{id}/reply", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Content string `json:"content"`
			Step    *int   `json:"step"`
		}
		files, ok := messageBody(w, r, &input)
		if !ok {
			return
		}
		if input.Step == nil || *input.Step < 0 {
			collaborationError(w, room.ErrInvalid)
			return
		}
		user, bots, err := s.rooms.SubmitFiles(context.Background(), "", input.Content, "", "steer", r.PathValue("id"), input.Step, files)
		if errors.Is(err, room.ErrQuestionChanged) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"user_message": user, "bot_messages": bots})
	})
	s.mux.HandleFunc("POST /api/runs/{id}/steer", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Content string `json:"content"`
			Queue   bool   `json:"queue"`
		}
		if !readInput(w, r, &input) {
			return
		}
		x, err := s.rooms.GetRun(r.PathValue("id"))
		if err != nil {
			collaborationError(w, err)
			return
		}
		mode := "steer"
		if input.Queue {
			mode = "queue"
		}
		user, bots, err := s.rooms.Submit(context.Background(), x.RoomID, input.Content, "", mode, x.ID)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"user_message": user, "bot_messages": bots})
	})
	s.mux.HandleFunc("POST /api/agent/tools", func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" {
			collaborationError(w, room.ErrDenied)
			return
		}
		var input struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if !readInput(w, r, &input) {
			return
		}
		res, err := s.rooms.AgentTool(token, input.Name, input.Arguments)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, json.RawMessage(res))
	})
	// Loopback credential bridge for coding harnesses driving a saved
	// OpenAI-compatible account. Each request carries a single-turn token.
	bridge := runtime.BridgeHandler()
	s.mux.Handle("POST /api/bridge/{host}/v1/chat/completions", bridge)
	s.mux.Handle("GET /api/bridge/{host}/v1/models", bridge)
	s.mux.HandleFunc("GET /api/rooms/{id}/messages/{mid}/tools/{tid}", func(w http.ResponseWriter, r *http.Request) {
		detail, ok := s.rooms.ToolDetail(r.PathValue("id"), r.PathValue("mid"), r.PathValue("tid"))
		if !ok {
			writeErr(w, http.StatusNotFound, "tool detail unavailable")
			return
		}
		writeJSON(w, http.StatusOK, detail)
	})
}

func runResponse(w http.ResponseWriter, x model.Run, err error) {
	if err != nil {
		collaborationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": x})
}
