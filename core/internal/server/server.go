package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/discover"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
)

// Server exposes Tomo's REST and SSE HTTP API for both the NSH client and the `tomo` CLI.
type Server struct {
	rooms *room.Service
	cfg   *config.Store
	mux   *http.ServeMux
}

func New(rooms *room.Service, cfg *config.Store) *Server {
	s := &Server{
		rooms: rooms,
		cfg:   cfg,
		mux:   http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"service": "tomod",
			"version": "0.2.0",
		})
	})

	s.mux.HandleFunc("GET /api/clis", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"clis": discover.ProbeCLIs(),
		})
	})

	s.mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		var cur model.LocalConfig
		if s.cfg != nil {
			cur = s.cfg.Get()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"config": cur,
			"clis":   discover.ProbeCLIs(),
		})
	})

	s.mux.HandleFunc("PUT /api/config", func(w http.ResponseWriter, r *http.Request) {
		var next model.LocalConfig
		if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		if s.cfg != nil {
			if err := s.cfg.Save(next); err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			next = s.cfg.Get()
		}
		discover.InvalidateCache()
		writeJSON(w, http.StatusOK, map[string]any{
			"config": next,
			"items":  discover.Catalog(next),
		})
	})

	s.mux.HandleFunc("POST /api/catalog/refresh", func(w http.ResponseWriter, r *http.Request) {
		discover.InvalidateCache()
		var cur model.LocalConfig
		if s.cfg != nil {
			cur = s.cfg.Get()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"items": discover.Catalog(cur),
		})
	})

	s.mux.HandleFunc("GET /api/catalog", func(w http.ResponseWriter, r *http.Request) {
		var cur model.LocalConfig
		if s.cfg != nil {
			cur = s.cfg.Get()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"items": discover.Catalog(cur),
		})
	})

	s.mux.HandleFunc("GET /api/rooms", func(w http.ResponseWriter, r *http.Request) {
		parentID := strings.TrimSpace(r.URL.Query().Get("parent_id"))
		writeJSON(w, http.StatusOK, map[string]any{
			"rooms": s.rooms.ListRooms(parentID),
		})
	})

	s.mux.HandleFunc("POST /api/rooms", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Title   string         `json:"title"`
			Members []model.Member `json:"members"`
			WorkDir string         `json:"work_dir"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		rm := s.rooms.CreateRoom(body.Title, body.Members, body.WorkDir)
		writeJSON(w, http.StatusCreated, map[string]any{"room": rm})
	})

	s.mux.HandleFunc("PATCH /api/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var body struct {
			Title         *string `json:"title"`
			StewardID     *string `json:"steward_id"`
			HandoffBudget *int    `json:"handoff_budget"`
			WorkDir       *string `json:"work_dir"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		rm, err := s.rooms.UpdateRoom(id, body.Title, body.StewardID, body.HandoffBudget, body.WorkDir)
		if errors.Is(err, room.ErrRoomNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})

	s.mux.HandleFunc("POST /api/rooms/{id}/members", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var body struct {
			Members []model.Member `json:"members"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		rm, err := s.rooms.AddMembers(id, body.Members)
		if errors.Is(err, room.ErrRoomNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})

	s.mux.HandleFunc("PATCH /api/rooms/{id}/members/{mid}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		mid := r.PathValue("mid")
		var body struct {
			Alias       *string           `json:"alias"`
			Soul        *string           `json:"soul"`
			Effort      *string           `json:"effort"`
			AvatarColor *string           `json:"avatar_color"`
			AvatarGlyph *string           `json:"avatar_glyph"`
			Engine      *model.EngineKind `json:"engine"`
			EndpointID  *string           `json:"endpoint_id"`
			Model       *string           `json:"model"`
			IsSteward   *bool             `json:"is_steward"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		rm, err := s.rooms.UpdateMember(id, mid, room.MemberPatch{
			Alias:       body.Alias,
			Soul:        body.Soul,
			Effort:      body.Effort,
			AvatarColor: body.AvatarColor,
			AvatarGlyph: body.AvatarGlyph,
			Engine:      body.Engine,
			EndpointID:  body.EndpointID,
			Model:       body.Model,
			IsSteward:   body.IsSteward,
		})
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})

	// Spawn a child sub-thread (independent single-agent direct session) under room {id}.
	s.mux.HandleFunc("POST /api/rooms/{id}/subthreads", func(w http.ResponseWriter, r *http.Request) {
		parentID := r.PathValue("id")
		var body struct {
			MemberID   string           `json:"member_id"`
			Alias      string           `json:"alias"`
			Engine     model.EngineKind `json:"engine"`
			EndpointID string           `json:"endpoint_id"`
			Model      string           `json:"model"`
			Soul       string           `json:"soul"`
			Title      string           `json:"title"`
			Prompt     string           `json:"prompt"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		child, card, err := s.rooms.SpawnSubthread(context.Background(), parentID, room.SpawnSubthreadRequest{
			MemberID:   body.MemberID,
			Alias:      body.Alias,
			Engine:     body.Engine,
			EndpointID: body.EndpointID,
			Model:      body.Model,
			Soul:       body.Soul,
			Title:      body.Title,
			Prompt:     body.Prompt,
		})
		if errors.Is(err, room.ErrRoomNotFound) || errors.Is(err, room.ErrMemberNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"subthread": child,
			"card":      card,
		})
	})

	// Block until room {id} finishes all in-flight turns (used by `tomo wait <id>`).
	s.mux.HandleFunc("GET /api/rooms/{id}/wait", func(w http.ResponseWriter, r *http.Request) {
		sec := 120
		if raw := r.URL.Query().Get("timeout"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 600 {
				sec = n
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Duration(sec)*time.Second)
		defer cancel()
		rm, err := s.rooms.WaitRoom(ctx, r.PathValue("id"))
		if errors.Is(err, room.ErrRoomNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			writeErr(w, http.StatusGatewayTimeout, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})

	// Cross-agent post into a room (used by `tomo post <room_id> "..."`).
	s.mux.HandleFunc("POST /api/rooms/{id}/post", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Author  string `json:"author"`
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		msg, err := s.rooms.PostCrossAgentMessage(r.PathValue("id"), body.Author, body.Content)
		if errors.Is(err, room.ErrRoomNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"message": msg})
	})

	s.mux.HandleFunc("GET /api/rooms/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		msgs, err := s.rooms.ListMessages(r.PathValue("id"))
		if errors.Is(err, room.ErrRoomNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
	})

	s.mux.HandleFunc("POST /api/rooms/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Content string `json:"content"`
			Target  string `json:"target"` // "" | "all" | member_id
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		userMsg, botMsgs, err := s.rooms.SendMessage(context.Background(), r.PathValue("id"), body.Content, strings.TrimSpace(body.Target))
		if errors.Is(err, room.ErrRoomNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"user_message": userMsg,
			"bot_messages": botMsgs,
		})
	})

	s.mux.HandleFunc("GET /api/rooms/{id}/events", s.handleSSE)
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, cancel := s.rooms.Subscribe(r.PathValue("id"))
	defer cancel()

	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev := <-ch:
			raw, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "data: %s\n\n", raw)
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
