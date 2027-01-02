package server

import (
	"net/http"
	"strconv"

	"tomo.dev/core/internal/observer"
	"tomo.dev/core/internal/room"
)

func (s *Server) localRoutes() {
	route := func(pattern string, handler http.HandlerFunc) {
		s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if !localInteractiveClient(r, "X-Tomo-Local") {
				writeErr(w, http.StatusForbidden, "local desktop or CLI required")
				return
			}
			handler(w, r)
		})
	}
	route("GET /api/danger-mode", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": s.rooms.DangerMode()})
	})
	route("PATCH /api/danger-mode", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Enabled *bool `json:"enabled"`
		}
		if !readInput(w, r, &in) {
			return
		}
		if in.Enabled == nil {
			collaborationError(w, room.ErrInvalid)
			return
		}
		if err := s.rooms.SetDangerMode(*in.Enabled); err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": *in.Enabled})
	})
	route("GET /api/rooms/{id}/messages/{mid}/attachments/{aid}", s.downloadAttachment)
	route("GET /api/rooms/{id}/observer", func(w http.ResponseWriter, r *http.Request) {
		result, err := s.rooms.Observation(r.PathValue("id"))
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	route("POST /api/rooms/{id}/observer", func(w http.ResponseWriter, r *http.Request) {
		var in observer.Command
		if !readInput(w, r, &in) {
			return
		}
		result, err := s.rooms.Observe(r.PathValue("id"), in)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	route("PATCH /api/rooms/{id}/links", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			RoomID  string `json:"room_id"`
			Enabled *bool  `json:"enabled"`
		}
		if !readInput(w, r, &input) {
			return
		}
		if input.Enabled == nil || input.RoomID == "" {
			collaborationError(w, room.ErrInvalid)
			return
		}
		rm, err := s.rooms.SetLink(r.PathValue("id"), input.RoomID, *input.Enabled)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})
	route("GET /api/outcomes", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, err := strconv.Atoi(q.Get("limit"))
		if (err != nil && q.Has("limit")) || q.Has("issues") && q.Get("issues") != "true" && q.Get("issues") != "false" {
			collaborationError(w, room.ErrInvalid)
			return
		}
		outcomes, err := s.rooms.Outcomes(q.Get("room_id"), q.Get("issues") == "true", limit)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"outcomes": outcomes})
	})
	route("PATCH /api/rooms/{id}/project-access", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Enabled *bool  `json:"enabled"`
			WorkDir string `json:"work_dir"`
		}
		if !readInput(w, r, &input) {
			return
		}
		if input.Enabled == nil {
			collaborationError(w, room.ErrInvalid)
			return
		}
		rm, err := s.rooms.SetProjectAccess(r.PathValue("id"), input.WorkDir, *input.Enabled)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})
	route("PATCH /api/rooms/{id}/codex-sandbox", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Mode    string `json:"mode"`
			WorkDir string `json:"work_dir"`
		}
		if !readInput(w, r, &input) {
			return
		}
		rm, err := s.rooms.SetCodexSandbox(r.Context(), r.PathValue("id"), input.Mode, input.WorkDir)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})
	route("GET /api/approvals", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"approvals": s.rooms.Approvals()})
	})
	route("POST /api/approvals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Allow *bool `json:"allow"`
		}
		if !readInput(w, r, &body) {
			return
		}
		if body.Allow == nil {
			collaborationError(w, room.ErrInvalid)
			return
		}
		if err := s.rooms.ResolveApproval(r.PathValue("id"), *body.Allow); err != nil {
			terminalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"resolved": true})
	})
	route("POST /api/search", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			RoomID string `json:"room_id"`
			Query  string `json:"query"`
			Limit  int    `json:"limit"`
		}
		if !readInput(w, r, &body) {
			return
		}
		hits, err := s.rooms.Search(r.Context(), body.RoomID, body.Query, body.Limit)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
	})
	route("PATCH /api/rooms/{id}/copies", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Enabled *bool `json:"enabled"`
		}
		if !readInput(w, r, &input) {
			return
		}
		if input.Enabled == nil {
			collaborationError(w, room.ErrInvalid)
			return
		}
		rm, err := s.rooms.SetCopyAccess(r.Context(), r.PathValue("id"), *input.Enabled)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})
	route("GET /api/rooms/{id}/changes", func(w http.ResponseWriter, r *http.Request) {
		diff, err := s.rooms.Changes(r.Context(), r.PathValue("id"), r.URL.Query().Get("patch") == "true")
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, diff)
	})
	route("GET /api/rooms/{id}/diff", func(w http.ResponseWriter, r *http.Request) {
		diff, err := s.rooms.WorkspaceDiff(
			r.Context(),
			r.PathValue("id"),
			r.URL.Query().Get("patch") != "false",
			r.URL.Query().Get("file"),
		)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, diff)
	})
}
