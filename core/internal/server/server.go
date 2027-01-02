package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"tomo.dev/core/internal/agents"
	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/discover"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
)

// Server exposes Tomo's REST and SSE HTTP API for both the NSH client and the `tomo` CLI.
type Server struct {
	profile string
	rooms   *room.Service
	agents  *agents.Store
	cfg     *config.Store
	mux     *http.ServeMux
}

func New(rooms *room.Service, agentStore *agents.Store, cfg *config.Store) *Server {
	return NewWithProfile(rooms, agentStore, cfg, "work")
}

func NewWithProfile(rooms *room.Service, agentStore *agents.Store, cfg *config.Store, profile string) *Server {
	if profile == "" {
		profile = "work"
	}
	s := &Server{
		profile: profile,
		rooms:   rooms,
		agents:  agentStore,
		cfg:     cfg,
		mux:     http.NewServeMux(),
	}
	if agentStore != nil {
		rooms.SetRoster(func() []model.Member {
			var result []model.Member
			for _, a := range agentStore.List() {
				m := agentToMember(a, false)
				m.ID = a.ID
				result = append(result, m)
			}
			return result
		})
	}
	s.routes()
	s.collaborationRoutes()
	s.terminalRoutes()
	s.localRoutes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !allowOrigin(w, r) {
		return
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Tomo-Profile")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if requested := r.Header.Get("X-Tomo-Profile"); requested != "" && requested != s.profile {
		writeErr(w, http.StatusConflict, "Tomo profile mismatch")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && s.rooms.StorageIssue() == "unreadable" {
		writeErr(w, http.StatusServiceUnavailable, "local history could not be loaded. Resolve the storage issue and restart tomod")
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"service": "tomod",
			"profile": s.profile,
			"version": "0.6.0",
			"storage": s.rooms.StorageIssue(),
		})
	})

	s.mux.HandleFunc("POST /api/storage/retry", func(w http.ResponseWriter, r *http.Request) {
		if !s.rooms.RetrySave() {
			writeErr(w, http.StatusServiceUnavailable, "local history has not been saved")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
	})

	// --- Local filesystem directory browser & native picker ---
	s.mux.HandleFunc("GET /api/fs/dirs", s.handleListDirs)
	s.mux.HandleFunc("POST /api/fs/pick-dir", s.handlePickDir)

	// --- User-created Agents (Roster) ---
	s.mux.HandleFunc("GET /api/agents", func(w http.ResponseWriter, r *http.Request) {
		var list []model.AgentProfile
		if s.agents != nil {
			list = s.agents.List()
		}
		if list == nil {
			list = []model.AgentProfile{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"agents": list})
	})

	s.mux.HandleFunc("POST /api/agents", func(w http.ResponseWriter, r *http.Request) {
		if s.agents == nil {
			writeErr(w, http.StatusInternalServerError, "agent store unavailable")
			return
		}
		var in model.AgentProfile
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		created, err := s.agents.Create(in)
		if err != nil {
			writeAgentError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"agent": created})
	})

	s.mux.HandleFunc("PATCH /api/agents/{id}", func(w http.ResponseWriter, r *http.Request) {
		if s.agents == nil {
			writeErr(w, http.StatusInternalServerError, "agent store unavailable")
			return
		}
		var in model.AgentProfile
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		updated, err := s.agents.Update(r.PathValue("id"), in)
		if err != nil {
			writeAgentError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"agent": updated})
	})

	s.mux.HandleFunc("DELETE /api/agents/{id}", func(w http.ResponseWriter, r *http.Request) {
		if s.agents == nil {
			writeErr(w, http.StatusInternalServerError, "agent store unavailable")
			return
		}
		if err := s.agents.Delete(r.PathValue("id")); err != nil {
			writeAgentError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// --- Model Providers & Local CLI Discovery ---
	s.mux.HandleFunc("GET /api/clis", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"clis": discover.ProbeCLIs()})
	})

	s.mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		var cur model.LocalConfig
		if s.cfg != nil {
			cur = s.cfg.Get()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"config":        cur,
			"clis":          discover.ProbeCLIs(),
			"locale_update": s.cfg != nil,
		})
	})

	s.mux.HandleFunc("PUT /api/config/locale", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Locale string `json:"locale"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || (body.Locale != "zh" && body.Locale != "en") {
			writeErr(w, http.StatusBadRequest, "expected zh or en")
			return
		}
		if s.cfg == nil || s.cfg.SetLocale(body.Locale) != nil {
			writeErr(w, http.StatusInternalServerError, "could not save language")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"locale": body.Locale})
	})

	s.mux.HandleFunc("PUT /api/config", func(w http.ResponseWriter, r *http.Request) {
		var next model.LocalConfig
		if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		if s.cfg != nil {
			if err := s.cfg.Save(next); err != nil {
				writeErr(w, http.StatusInternalServerError, "could not save local configuration")
				return
			}
			next = s.cfg.Get()
		}
		// Catalog always builds provider entries from next. Only explicit
		// refreshes need to invalidate discovery of local CLI models.
		writeJSON(w, http.StatusOK, map[string]any{
			"config": next,
			"items":  s.catalog(next),
		})
	})

	// Probe an OpenAI-compatible /models endpoint so users can auto-detect models.
	s.mux.HandleFunc("POST /api/providers/probe", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			BaseURL string `json:"base_url"`
			APIKey  string `json:"api_key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		base := strings.TrimRight(strings.TrimSpace(body.BaseURL), "/")
		if base == "" {
			writeErr(w, http.StatusBadRequest, "base_url is required")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if key := strings.TrimSpace(body.APIKey); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		if resp.StatusCode >= 300 {
			writeErr(w, http.StatusBadGateway, fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw))))
			return
		}
		var parsed struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			writeErr(w, http.StatusBadGateway, "unexpected /models response")
			return
		}
		models := make([]string, 0, len(parsed.Data))
		for _, m := range parsed.Data {
			if m.ID != "" {
				models = append(models, m.ID)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "models": models})
	})

	s.mux.HandleFunc("GET /api/catalog", func(w http.ResponseWriter, r *http.Request) {
		var cur model.LocalConfig
		if s.cfg != nil {
			cur = s.cfg.Get()
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": s.catalog(cur)})
	})

	s.mux.HandleFunc("POST /api/catalog/refresh", func(w http.ResponseWriter, r *http.Request) {
		discover.InvalidateCache()
		var cur model.LocalConfig
		if s.cfg != nil {
			cur = s.cfg.Get()
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": s.catalog(cur)})
	})

	// --- Rooms & Child Sub-threads ---
	s.mux.HandleFunc("GET /api/rooms", func(w http.ResponseWriter, r *http.Request) {
		parentID := strings.TrimSpace(r.URL.Query().Get("parent_id"))
		rooms := s.rooms.ListRooms(parentID)
		if rooms == nil {
			rooms = []model.Room{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"rooms": rooms})
	})

	s.mux.HandleFunc("POST /api/rooms", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Title    string         `json:"title"`
			AgentIDs []string       `json:"agent_ids"`
			Members  []model.Member `json:"members"`
			WorkDir  string         `json:"work_dir"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		members := body.Members
		if len(body.AgentIDs) > 0 && s.agents != nil {
			for i, aid := range body.AgentIDs {
				if ag, ok := s.agents.Get(aid); ok {
					members = append(members, agentToMember(ag, i == 0 && len(members) == 0))
				}
			}
		}
		rm := s.rooms.CreateRoom(body.Title, members, body.WorkDir)
		writeJSON(w, http.StatusCreated, map[string]any{"room": rm})
	})

	s.mux.HandleFunc("PATCH /api/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var body struct {
			Title         *string `json:"title"`
			StewardID     *string `json:"steward_id"`
			BudgetProfile *string `json:"budget_profile"`
			HandoffBudget *int    `json:"handoff_budget"`
			CodexWrite    *bool   `json:"codex_write"`
			WorkDir       *string `json:"work_dir"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		rm, err := s.rooms.UpdateRoom(id, body.Title, body.StewardID, body.HandoffBudget, body.WorkDir, body.CodexWrite, body.BudgetProfile)
		if errors.Is(err, room.ErrRoomNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if errors.Is(err, room.ErrRoomBusy) {
			writeErr(w, http.StatusConflict, err.Error())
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
			AgentIDs []string       `json:"agent_ids"`
			Members  []model.Member `json:"members"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		members := body.Members
		if len(body.AgentIDs) > 0 && s.agents != nil {
			for _, aid := range body.AgentIDs {
				if ag, ok := s.agents.Get(aid); ok {
					members = append(members, agentToMember(ag, false))
				}
			}
		}
		rm, err := s.rooms.AddMembers(id, members)
		if errors.Is(err, room.ErrRoomNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if errors.Is(err, room.ErrRoomBusy) {
			writeErr(w, http.StatusConflict, err.Error())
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

	s.mux.HandleFunc("POST /api/rooms/{id}/subthreads", func(w http.ResponseWriter, r *http.Request) {
		parentID := r.PathValue("id")
		var body struct {
			CallerID   string           `json:"caller_id"`
			MemberID   string           `json:"member_id"`
			Alias      string           `json:"alias"`
			Engine     model.EngineKind `json:"engine"`
			EndpointID string           `json:"endpoint_id"`
			Model      string           `json:"model"`
			Soul       string           `json:"soul"`
			Title      string           `json:"title"`
			Prompt     string           `json:"prompt"`
			Context    string           `json:"context"`
			Cutoff     string           `json:"cutoff"`
			References []string         `json:"references"`
			AutoResume bool             `json:"auto_resume"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		child, card, err := s.rooms.SpawnSubthread(context.Background(), parentID, room.SpawnSubthreadRequest{
			CallerID:   body.CallerID,
			MemberID:   body.MemberID,
			Alias:      body.Alias,
			Engine:     body.Engine,
			EndpointID: body.EndpointID,
			Model:      body.Model,
			Soul:       body.Soul,
			Title:      body.Title,
			Prompt:     body.Prompt,
			Context:    body.Context, Cutoff: body.Cutoff, References: body.References, AutoResume: body.AutoResume,
		})
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"subthread": child,
			"card":      card,
		})
	})

	s.mux.HandleFunc("GET /api/rooms/{id}/wait", func(w http.ResponseWriter, r *http.Request) {
		until := r.URL.Query().Get("until")
		if until != "" && until != "done" && until != "waiting_input" {
			collaborationError(w, room.ErrInvalid)
			return
		}
		sec := 120
		if raw := r.URL.Query().Get("timeout"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 600 {
				sec = n
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Duration(sec)*time.Second)
		defer cancel()
		rm, q, err := s.rooms.WaitRoomFor(ctx, r.PathValue("id"), until == "waiting_input")
		if errors.Is(err, room.ErrRoomNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if errors.Is(err, room.ErrRoomBusy) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			writeErr(w, http.StatusGatewayTimeout, err.Error())
			return
		}
		out := map[string]any{"room": rm}
		if q != nil {
			out["question"] = q
		}
		writeJSON(w, http.StatusOK, out)
	})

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
		if errors.Is(err, room.ErrRoomBusy) {
			writeErr(w, http.StatusConflict, err.Error())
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
		if errors.Is(err, room.ErrRoomBusy) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		if msgs == nil {
			msgs = []model.Message{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
	})

	s.mux.HandleFunc("POST /api/rooms/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Content string `json:"content"`
			Mode    string `json:"mode"`
			RunID   string `json:"run_id"`
			Target  string `json:"target"` // "" | "all" | member_id
		}
		files, ok := messageBody(w, r, &body)
		if !ok {
			return
		}
		userMsg, botMsgs, err := s.rooms.SubmitFiles(context.Background(), r.PathValue("id"), body.Content, strings.TrimSpace(body.Target), body.Mode, body.RunID, nil, files)
		if err != nil {
			collaborationError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"user_message": userMsg,
			"bot_messages": botMsgs,
		})
	})

	s.mux.HandleFunc("GET /api/events", s.handleSSE)
	s.mux.HandleFunc("GET /api/rooms/{id}/events", s.handleSSE)
}

func agentToMember(a model.AgentProfile, steward bool) model.Member {
	return model.Member{
		AgentID:     a.ID,
		Alias:       a.Name,
		Engine:      a.Engine,
		EndpointID:  a.EndpointID,
		Model:       a.Model,
		Effort:      a.Effort,
		Soul:        a.Soul,
		AvatarColor: a.AvatarColor,
		AvatarGlyph: a.AvatarGlyph,
		IsSteward:   steward,
	}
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

	var ch <-chan model.StreamEvent
	var cancel func()
	if id := r.PathValue("id"); id != "" {
		ch, cancel = s.rooms.Subscribe(id)
	} else {
		ch, cancel = s.rooms.SubscribeViews(r.URL.Query().Get("room"), r.URL.Query()["also"])
	}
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
		case ev, open := <-ch:
			if !open {
				return
			}
			raw, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// Catalog reads, refreshes and settings changes must expose the same providers.
func (s *Server) catalog(cfg model.LocalConfig) []model.CatalogItem {
	items := append(discover.Catalog(cfg), s.cfg.ACPCatalog()...)
	if items == nil {
		return []model.CatalogItem{}
	}
	return items
}

func writeAgentError(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	switch {
	case errors.Is(err, agents.ErrAgentNotFound):
		code = http.StatusNotFound
	case errors.Is(err, agents.ErrSave):
		code = http.StatusInternalServerError
	}
	writeErr(w, code, err.Error())
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
