package room

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

var (
	ErrRoomNotFound   = errors.New("room not found")
	ErrMemberNotFound = errors.New("member not found")
)

type persistedState struct {
	Rooms    []model.Room               `json:"rooms"`
	Messages map[string][]model.Message `json:"messages"`
}

// Service manages rooms, member rosters, routing, parallel streaming, and SSE subscribers.
type Service struct {
	mu       sync.RWMutex
	rooms    map[string]model.Room
	messages map[string][]model.Message
	subs     map[string]map[chan model.StreamEvent]struct{}
	runner   runtime.Runner
	stateDir string
}

// NewService creates a room service backed by an optional stateDir JSON file.
func NewService(stateDir string, runner runtime.Runner) *Service {
	if runner == nil {
		runner = runtime.NewMultiRunner(nil)
	}
	s := &Service{
		rooms:    make(map[string]model.Room),
		messages: make(map[string][]model.Message),
		subs:     make(map[string]map[chan model.StreamEvent]struct{}),
		runner:   runner,
		stateDir: stateDir,
	}
	s.loadLocked()
	if len(s.rooms) == 0 {
		s.seedStarterRoomLocked()
		s.saveLocked()
	}
	return s
}

func (s *Service) seedStarterRoomLocked() {
	now := time.Now()
	m1 := model.Member{
		ID:          newID("mem"),
		Alias:       "tomo-lead",
		Engine:      model.EngineDemo,
		Model:       "tomo-demo-fast",
		Soul:        "Helpful, concise Steward who breaks down work clearly.",
		AvatarColor: "#22C55E",
		AvatarGlyph: "◉",
		IsSteward:   true,
	}
	m2 := model.Member{
		ID:          newID("mem"),
		Alias:       "tomo-spark",
		Engine:      model.EngineDemo,
		Model:       "tomo-demo-creative",
		Soul:        "Creative systems thinker who suggests clean alternatives.",
		AvatarColor: "#3B82F6",
		AvatarGlyph: "✦",
	}
	rm := model.Room{
		ID:          newID("room"),
		Title:       "Welcome Squad",
		Members:     []model.Member{m1, m2},
		StewardID:   m1.ID,
		LastPreview: "Pick @all or any bot below to start chatting!",
		UpdatedAt:   now,
	}
	s.rooms[rm.ID] = rm
	s.messages[rm.ID] = []model.Message{
		{
			ID:         newID("msg"),
			RoomID:     rm.ID,
			AuthorKind: "system",
			AuthorName: "Tomo",
			Content:    "Welcome to Tomo! Try sending a message to @all to see parallel streaming with live tok/s, or click + to invite more bots.",
			Status:     model.StatusDone,
			CreatedAt:  now,
		},
	}
}

// ListRooms returns all rooms sorted by most recently updated.
func (s *Service) ListRooms() []model.Room {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Room, 0, len(s.rooms))
	for _, r := range s.rooms {
		out = append(out, cloneRoom(r))
	}
	slices.SortFunc(out, func(a, b model.Room) int {
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		if a.UpdatedAt.Before(b.UpdatedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// CreateRoom creates a new single-bot or multi-bot room.
func (s *Service) CreateRoom(title string, members []model.Member, workDir string) model.Room {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	cleanMembers := make([]model.Member, 0, len(members))
	stewardID := ""
	for i, m := range members {
		m.ID = cmp.Or(m.ID, newID("mem"))
		m.Alias = sanitizeAlias(cmp.Or(m.Alias, m.Model, "bot"))
		m.AvatarColor = cmp.Or(m.AvatarColor, paletteColor(i))
		m.AvatarGlyph = cmp.Or(m.AvatarGlyph, "◉")
		if i == 0 || m.IsSteward {
			if stewardID == "" || m.IsSteward {
				stewardID = m.ID
			}
		}
		cleanMembers = append(cleanMembers, m)
	}
	for i := range cleanMembers {
		cleanMembers[i].IsSteward = cleanMembers[i].ID == stewardID
	}

	title = strings.TrimSpace(title)
	if title == "" {
		names := make([]string, 0, min(3, len(cleanMembers)))
		for i := 0; i < len(cleanMembers) && i < 3; i++ {
			names = append(names, cleanMembers[i].Alias)
		}
		if len(names) > 0 {
			title = strings.Join(names, "、")
		} else {
			title = "New Room"
		}
	}

	rm := model.Room{
		ID:        newID("room"),
		Title:     title,
		Members:   cleanMembers,
		StewardID: stewardID,
		WorkDir:   strings.TrimSpace(workDir),
		UpdatedAt: now,
	}
	s.rooms[rm.ID] = rm
	s.messages[rm.ID] = nil
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: rm.ID, Room: ptr(cloneRoom(rm))})
	return cloneRoom(rm)
}

// UpdateRoom patches a room's title, steward, handoff budget, or workDir.
func (s *Service) UpdateRoom(roomID string, title *string, stewardID *string, budget *int, workDir *string) (model.Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rm, ok := s.rooms[roomID]
	if !ok {
		return model.Room{}, ErrRoomNotFound
	}
	if title != nil && strings.TrimSpace(*title) != "" {
		rm.Title = strings.TrimSpace(*title)
	}
	if stewardID != nil {
		for i := range rm.Members {
			rm.Members[i].IsSteward = rm.Members[i].ID == *stewardID
		}
		rm.StewardID = *stewardID
	}
	if budget != nil {
		rm.HandoffBudget = *budget
	}
	if workDir != nil {
		rm.WorkDir = strings.TrimSpace(*workDir)
	}
	rm.UpdatedAt = time.Now()
	s.rooms[roomID] = rm
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: roomID, Room: ptr(cloneRoom(rm))})
	return cloneRoom(rm), nil
}

// AddMembers invites one or more members into an existing room.
func (s *Service) AddMembers(roomID string, incoming []model.Member) (model.Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rm, ok := s.rooms[roomID]
	if !ok {
		return model.Room{}, ErrRoomNotFound
	}
	for _, m := range incoming {
		m.ID = cmp.Or(m.ID, newID("mem"))
		m.Alias = sanitizeAlias(cmp.Or(m.Alias, m.Model, "bot"))
		m.AvatarColor = cmp.Or(m.AvatarColor, paletteColor(len(rm.Members)))
		m.AvatarGlyph = cmp.Or(m.AvatarGlyph, "◉")
		if rm.StewardID == "" {
			rm.StewardID = m.ID
			m.IsSteward = true
		}
		rm.Members = append(rm.Members, m)
	}
	rm.UpdatedAt = time.Now()
	s.rooms[roomID] = rm
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: roomID, Room: ptr(cloneRoom(rm))})
	return cloneRoom(rm), nil
}

// UpdateMember updates a member's alias, soul, or steward flag.
func (s *Service) UpdateMember(roomID, memberID string, alias, soul *string, isSteward *bool) (model.Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rm, ok := s.rooms[roomID]
	if !ok {
		return model.Room{}, ErrRoomNotFound
	}
	found := false
	for i := range rm.Members {
		if rm.Members[i].ID == memberID {
			found = true
			if alias != nil && strings.TrimSpace(*alias) != "" {
				rm.Members[i].Alias = sanitizeAlias(*alias)
			}
			if soul != nil {
				rm.Members[i].Soul = strings.TrimSpace(*soul)
			}
			if isSteward != nil && *isSteward {
				rm.StewardID = memberID
			}
		}
	}
	if !found {
		return model.Room{}, ErrMemberNotFound
	}
	for i := range rm.Members {
		rm.Members[i].IsSteward = rm.Members[i].ID == rm.StewardID
	}
	rm.UpdatedAt = time.Now()
	s.rooms[roomID] = rm
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: roomID, Room: ptr(cloneRoom(rm))})
	return cloneRoom(rm), nil
}

// ListMessages returns all messages for a room.
func (s *Service) ListMessages(roomID string) ([]model.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.rooms[roomID]; !ok {
		return nil, ErrRoomNotFound
	}
	return slices.Clone(s.messages[roomID]), nil
}

// SendMessage appends the user's message and fans out responses concurrently
// to all targeted bots (explicit @all/@所有人, @mentions, or default Steward).
func (s *Service) SendMessage(ctx context.Context, roomID, text, target string) (model.Message, []model.Message, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return model.Message{}, nil, errors.New("empty message")
	}

	s.mu.Lock()
	rm, ok := s.rooms[roomID]
	if !ok {
		s.mu.Unlock()
		return model.Message{}, nil, ErrRoomNotFound
	}

	now := time.Now()
	userMsg := model.Message{
		ID:         newID("msg"),
		RoomID:     roomID,
		AuthorKind: "user",
		AuthorName: "You",
		Content:    text,
		Status:     model.StatusDone,
		CreatedAt:  now,
	}
	s.messages[roomID] = append(s.messages[roomID], userMsg)
	rm.LastPreview = text
	rm.UpdatedAt = now
	s.rooms[roomID] = rm
	s.broadcastLocked(model.StreamEvent{Type: "message_upsert", RoomID: roomID, Message: ptr(userMsg)})

	targets := resolveTargets(rm, text, target)
	botPlaceholders := make([]model.Message, 0, len(targets))
	for _, m := range targets {
		bm := model.Message{
			ID:          newID("msg"),
			RoomID:      roomID,
			AuthorKind:  "bot",
			MemberID:    m.ID,
			AuthorName:  m.Alias,
			AvatarColor: m.AvatarColor,
			AvatarGlyph: m.AvatarGlyph,
			IsSteward:   m.ID == rm.StewardID,
			Engine:      m.Engine,
			Model:       m.Model,
			Stage:       "Connecting…",
			Status:      model.StatusWaiting,
			CreatedAt:   time.Now(),
		}
		s.messages[roomID] = append(s.messages[roomID], bm)
		botPlaceholders = append(botPlaceholders, bm)
		s.broadcastLocked(model.StreamEvent{Type: "message_upsert", RoomID: roomID, Message: ptr(bm)})
	}
	history := slices.Clone(s.messages[roomID])
	roomSnap := cloneRoom(rm)
	s.saveLocked()
	s.mu.Unlock()

	// Execute all targeted bots concurrently in parallel goroutines!
	for i, m := range targets {
		member := m
		msgID := botPlaceholders[i].ID
		go s.executeBotTurn(ctx, roomSnap, member, msgID, history, text)
	}

	return userMsg, botPlaceholders, nil
}

func (s *Service) executeBotTurn(ctx context.Context, rm model.Room, m model.Member, msgID string, history []model.Message, prompt string) {
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	res, err := s.runner.Run(runCtx, runtime.Request{
		Room:    rm,
		Member:  m,
		History: history,
		Prompt:  prompt,
	}, func(ch runtime.Chunk) {
		s.updateMessage(rm.ID, msgID, func(msg *model.Message) {
			if ch.Stage != "" {
				msg.Stage = ch.Stage
			}
			if ch.ThinkingDelta != "" {
				msg.Thinking += ch.ThinkingDelta
				msg.Status = model.StatusStreaming
			}
			if ch.TextDelta != "" {
				msg.Content += ch.TextDelta
				msg.Status = model.StatusStreaming
			}
			if ch.CompletionTokens > 0 {
				msg.CompletionTokens = ch.CompletionTokens
			}
		}, false)
	})

	s.updateMessage(rm.ID, msgID, func(msg *model.Message) {
		msg.Stage = ""
		msg.ElapsedMS = res.ElapsedMS
		if res.CompletionTokens > 0 {
			msg.CompletionTokens = res.CompletionTokens
		}
		msg.TPS = res.TPS
		if err != nil {
			msg.Status = model.StatusError
			msg.Error = err.Error()
		} else {
			msg.Status = model.StatusDone
		}
	}, true)
}

func (s *Service) updateMessage(roomID, msgID string, mutate func(*model.Message), persist bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.messages[roomID]
	for i := range list {
		if list[i].ID == msgID {
			mutate(&list[i])
			updated := list[i]
			if persist {
				if rm, ok := s.rooms[roomID]; ok {
					if strings.TrimSpace(updated.Content) != "" {
						rm.LastPreview = updated.AuthorName + ": " + updated.Content
					}
					rm.UpdatedAt = time.Now()
					s.rooms[roomID] = rm
					s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: roomID, Room: ptr(cloneRoom(rm))})
				}
				s.saveLocked()
			}
			s.broadcastLocked(model.StreamEvent{Type: "message_upsert", RoomID: roomID, Message: ptr(updated)})
			return
		}
	}
}

// Subscribe registers an SSE subscriber for a room (or "*" for all rooms).
func (s *Service) Subscribe(roomID string) (<-chan model.StreamEvent, func()) {
	ch := make(chan model.StreamEvent, 64)
	s.mu.Lock()
	if s.subs[roomID] == nil {
		s.subs[roomID] = make(map[chan model.StreamEvent]struct{})
	}
	s.subs[roomID][ch] = struct{}{}
	s.mu.Unlock()

	cancel := func() {
		s.mu.Lock()
		if m := s.subs[roomID]; m != nil {
			delete(m, ch)
		}
		s.mu.Unlock()
	}
	return ch, cancel
}

func (s *Service) broadcastLocked(ev model.StreamEvent) {
	for _, key := range []string{ev.RoomID, "*"} {
		for ch := range s.subs[key] {
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

func resolveTargets(rm model.Room, text, explicitTarget string) []model.Member {
	if len(rm.Members) == 0 {
		return nil
	}
	lower := strings.ToLower(text)
	if explicitTarget == "all" || strings.Contains(lower, "@all") || strings.Contains(text, "@所有人") {
		return slices.Clone(rm.Members)
	}
	var mentioned []model.Member
	for _, m := range rm.Members {
		if strings.Contains(lower, "@"+strings.ToLower(m.Alias)) {
			mentioned = append(mentioned, m)
		}
	}
	if len(mentioned) > 0 {
		return mentioned
	}
	if explicitTarget != "" {
		for _, m := range rm.Members {
			if m.ID == explicitTarget {
				return []model.Member{m}
			}
		}
	}
	for _, m := range rm.Members {
		if m.ID == rm.StewardID {
			return []model.Member{m}
		}
	}
	return []model.Member{rm.Members[0]}
}

func (s *Service) loadLocked() {
	if s.stateDir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.stateDir, "state.json"))
	if err != nil {
		return
	}
	var ps persistedState
	if err := json.Unmarshal(raw, &ps); err != nil {
		return
	}
	for _, r := range ps.Rooms {
		s.rooms[r.ID] = r
	}
	for k, v := range ps.Messages {
		s.messages[k] = v
	}
}

func (s *Service) saveLocked() {
	if s.stateDir == "" {
		return
	}
	_ = os.MkdirAll(s.stateDir, 0o755)
	ps := persistedState{
		Rooms:    make([]model.Room, 0, len(s.rooms)),
		Messages: s.messages,
	}
	for _, r := range s.rooms {
		ps.Rooms = append(ps.Rooms, r)
	}
	raw, err := json.MarshalIndent(ps, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(s.stateDir, "state.json"), raw, 0o600)
}

func cloneRoom(r model.Room) model.Room {
	r.Members = slices.Clone(r.Members)
	return r
}

func sanitizeAlias(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.ReplaceAll(raw, " ", "-")
	r := []rune(raw)
	if len(r) > 26 {
		raw = string(r[:26])
	}
	return cmp.Or(raw, "bot")
}

func paletteColor(i int) string {
	colors := []string{"#22C55E", "#3B82F6", "#F97316", "#8B5CF6", "#EC4899", "#0EA5E9", "#14B8A6"}
	return colors[i%len(colors)]
}

func newID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func ptr[T any](v T) *T { return &v }
