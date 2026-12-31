package room

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	ErrRoomBusy       = errors.New("room is currently processing a turn")
)

type persistedState struct {
	Rooms    []model.Room               `json:"rooms"`
	Messages map[string][]model.Message `json:"messages"`
}

// MemberPatch selectively updates a member's profile, soul, thinking effort, avatar, or model.
type MemberPatch struct {
	Alias       *string
	Soul        *string
	Effort      *string
	AvatarColor *string
	AvatarGlyph *string
	Engine      *model.EngineKind
	EndpointID  *string
	Model       *string
	IsSteward   *bool
}

// SpawnSubthreadRequest configures a new child direct session under a parent room.
type SpawnSubthreadRequest struct {
	MemberID   string
	Alias      string
	Engine     model.EngineKind
	EndpointID string
	Model      string
	Soul       string
	Title      string
	Prompt     string
}

// Service manages the unified Session tree (direct chats, groups, child sub-threads),
// parallel bot execution, cross-agent waking, and live SSE broadcasts.
type Service struct {
	mu       sync.RWMutex
	rooms    map[string]model.Room
	messages map[string][]model.Message
	subs     map[string]map[chan model.StreamEvent]struct{}
	active   map[string]int // in-flight bot turns per room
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
		active:   make(map[string]int),
		runner:   runner,
		stateDir: stateDir,
	}
	s.loadLocked()
	return s
}

func (s *Service) seedStarterRoomLocked() {
	now := time.Now()
	m1 := model.Member{
		ID:          newID("mem"),
		Alias:       "tomo-lead",
		Engine:      model.EngineDemo,
		Model:       "tomo-demo-fast",
		Soul:        "友好简洁的群总管，擅长拆解任务并唤起子区交给成员执行。",
		AvatarColor: "#22C55E",
		AvatarGlyph: "◉",
		IsSteward:   true,
	}
	m2 := model.Member{
		ID:          newID("mem"),
		Alias:       "tomo-spark",
		Engine:      model.EngineDemo,
		Model:       "tomo-demo-creative",
		Soul:        "富有创意的系统架构师，负责深入调研和方案设计。",
		AvatarColor: "#3B82F6",
		AvatarGlyph: "✦",
	}
	rm := model.Room{
		ID:          newID("room"),
		Kind:        model.RoomKindGroup,
		Title:       "欢迎小队",
		Members:     []model.Member{m1, m2},
		StewardID:   m1.ID,
		Status:      "idle",
		LastPreview: "试试 @所有人 并发群聊，或点击成员「唤起子区」开启独立单聊！",
		UpdatedAt:   now,
	}
	s.rooms[rm.ID] = rm
	s.messages[rm.ID] = []model.Message{
		{
			ID:         newID("msg"),
			RoomID:     rm.ID,
			AuthorKind: "system",
			AuthorName: "Tomo",
			Content:    "欢迎使用 Tomo！点左上角「+ 新建群聊」拉入本机真实 Codex / Claude / Pi / Antigravity / OpenAI 模型，或点下方成员旁的「⚡ 子区」为任意 Agent 唤起独立子区单聊。",
			Status:     model.StatusDone,
			CreatedAt:  now,
		},
	}
}

// ListRooms returns rooms (all if parentFilter == "", or only children of parentFilter).
func (s *Service) ListRooms(parentFilter string) []model.Room {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Room, 0, len(s.rooms))
	for _, r := range s.rooms {
		if parentFilter != "" && r.ParentID != parentFilter {
			continue
		}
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

// GetRoom returns a single room by ID.
func (s *Service) GetRoom(roomID string) (model.Room, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rm, ok := s.rooms[roomID]
	if !ok {
		return model.Room{}, false
	}
	return cloneRoom(rm), true
}

// CreateRoom creates a new top-level single-bot direct chat or multi-bot group chat.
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
			title = "新会话"
		}
	}

	kind := model.RoomKindGroup
	if len(cleanMembers) <= 1 {
		kind = model.RoomKindDirect
	}

	rm := model.Room{
		ID:        newID("room"),
		Kind:      kind,
		Title:     title,
		Members:   cleanMembers,
		StewardID: stewardID,
		WorkDir:   strings.TrimSpace(workDir),
		Status:    "idle",
		UpdatedAt: now,
	}
	s.rooms[rm.ID] = rm
	s.messages[rm.ID] = nil
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: rm.ID, Room: ptr(cloneRoom(rm))})
	return cloneRoom(rm)
}

// SpawnSubthread creates an independent single-agent child session under parentID,
// posts a live sub-thread card into the parent room, and optionally wakes the agent
// immediately with req.Prompt.
func (s *Service) SpawnSubthread(ctx context.Context, parentID string, req SpawnSubthreadRequest) (model.Room, model.Message, error) {
	s.mu.Lock()
	parent, ok := s.rooms[parentID]
	if !ok {
		s.mu.Unlock()
		return model.Room{}, model.Message{}, ErrRoomNotFound
	}

	var chosen model.Member
	found := false
	for _, m := range parent.Members {
		if req.MemberID != "" && m.ID == req.MemberID {
			chosen, found = m, true
			break
		}
		if req.Alias != "" && strings.EqualFold(m.Alias, strings.TrimSpace(req.Alias)) {
			chosen, found = m, true
			break
		}
	}
	if !found && req.Engine != "" {
		chosen = model.Member{
			ID:          newID("mem"),
			Alias:       sanitizeAlias(cmp.Or(req.Alias, req.Model, string(req.Engine))),
			Engine:      req.Engine,
			EndpointID:  req.EndpointID,
			Model:       req.Model,
			Soul:        strings.TrimSpace(req.Soul),
			AvatarColor: paletteColor(len(parent.Members)),
			AvatarGlyph: "◈",
			IsSteward:   true,
		}
		found = true
	}
	if !found && len(parent.Members) > 0 {
		// Default to first non-steward member if available, otherwise steward.
		chosen = parent.Members[0]
		for _, m := range parent.Members {
			if m.ID != parent.StewardID {
				chosen = m
				break
			}
		}
		found = true
	}
	if !found {
		s.mu.Unlock()
		return model.Room{}, model.Message{}, ErrMemberNotFound
	}

	if strings.TrimSpace(req.Soul) != "" {
		chosen.Soul = strings.TrimSpace(req.Soul)
	}
	childMember := chosen
	childMember.ID = newID("mem")
	childMember.IsSteward = true

	title := strings.TrimSpace(req.Title)
	if title == "" {
		if p := strings.TrimSpace(req.Prompt); p != "" {
			title = chosen.Alias + " · " + truncateRunes(p, 20)
		} else {
			title = chosen.Alias + " 子区"
		}
	}

	now := time.Now()
	child := model.Room{
		ID:            newID("sub"),
		Kind:          model.RoomKindSubthread,
		ParentID:      parentID,
		OwnerMemberID: childMember.ID,
		Title:         title,
		Members:       []model.Member{childMember},
		StewardID:     childMember.ID,
		WorkDir:       parent.WorkDir,
		Status:        "idle",
		LastPreview:   strings.TrimSpace(req.Prompt),
		UpdatedAt:     now,
	}
	s.rooms[child.ID] = child
	s.messages[child.ID] = []model.Message{
		{
			ID:         newID("msg"),
			RoomID:     child.ID,
			AuthorKind: "system",
			AuthorName: "Tomo",
			Content:    fmt.Sprintf("由主群「%s」唤起的 %s 独立子区单聊，可随时直接插话或接管。", parent.Title, childMember.Alias),
			Status:     model.StatusDone,
			CreatedAt:  now,
		},
	}

	// Post a live sub-thread card into the parent group timeline!
	cardStatus := "idle"
	cardPreview := "子区已就绪，点击进入独立单聊"
	if strings.TrimSpace(req.Prompt) != "" {
		cardStatus = "working"
		cardPreview = "任务：" + truncateRunes(strings.TrimSpace(req.Prompt), 100)
		child.Status = "working"
		s.rooms[child.ID] = child
	}
	cardMsg := model.Message{
		ID:              newID("msg"),
		RoomID:          parentID,
		AuthorKind:      "subthread",
		MemberID:        childMember.ID,
		AuthorName:      childMember.Alias,
		AvatarColor:     childMember.AvatarColor,
		AvatarGlyph:     childMember.AvatarGlyph,
		Engine:          childMember.Engine,
		Model:           childMember.Model,
		Content:         cardPreview,
		Status:          model.StatusDone,
		SubthreadID:     child.ID,
		SubthreadTitle:  child.Title,
		SubthreadStatus: cardStatus,
		CreatedAt:       now,
	}
	s.messages[parentID] = append(s.messages[parentID], cardMsg)
	parent.LastPreview = fmt.Sprintf("[子区] %s: %s", childMember.Alias, child.Title)
	parent.UpdatedAt = now
	s.rooms[parentID] = parent
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: child.ID, Room: ptr(cloneRoom(child))})
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: parentID, Room: ptr(cloneRoom(parent))})
	s.broadcastLocked(model.StreamEvent{Type: "message_upsert", RoomID: parentID, Message: ptr(cardMsg)})
	s.mu.Unlock()

	if strings.TrimSpace(req.Prompt) != "" {
		_, _, _ = s.SendMessage(ctx, child.ID, req.Prompt, childMember.ID)
	}

	return cloneRoom(child), cardMsg, nil
}

// PostCrossAgentMessage appends a report or message posted via `tomo post` into a room.
func (s *Service) PostCrossAgentMessage(roomID, authorName, content string) (model.Message, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return model.Message{}, errors.New("empty content")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rm, ok := s.rooms[roomID]
	if !ok {
		return model.Message{}, ErrRoomNotFound
	}
	authorName = cmp.Or(strings.TrimSpace(authorName), "Agent")
	color, glyph := "#6366F1", "◈"
	for _, m := range rm.Members {
		if strings.EqualFold(m.Alias, authorName) {
			color, glyph = m.AvatarColor, m.AvatarGlyph
			break
		}
	}
	now := time.Now()
	msg := model.Message{
		ID:          newID("msg"),
		RoomID:      roomID,
		AuthorKind:  "bot",
		AuthorName:  authorName,
		AvatarColor: color,
		AvatarGlyph: glyph,
		Content:     content,
		Status:      model.StatusDone,
		CreatedAt:   now,
	}
	s.messages[roomID] = append(s.messages[roomID], msg)
	rm.LastPreview = authorName + ": " + truncateRunes(content, 80)
	rm.UpdatedAt = now
	s.rooms[roomID] = rm
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "message_upsert", RoomID: roomID, Message: ptr(msg)})
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: roomID, Room: ptr(cloneRoom(rm))})
	return msg, nil
}

// WaitRoom blocks until the room has no in-flight bot turns or ctx expires.
func (s *Service) WaitRoom(ctx context.Context, roomID string) (model.Room, error) {
	ticker := time.NewTicker(60 * time.Millisecond)
	defer ticker.Stop()
	for {
		s.mu.RLock()
		rm, ok := s.rooms[roomID]
		busy := s.active[roomID] > 0
		s.mu.RUnlock()
		if !ok {
			return model.Room{}, ErrRoomNotFound
		}
		if !busy {
			return cloneRoom(rm), nil
		}
		select {
		case <-ctx.Done():
			return cloneRoom(rm), ctx.Err()
		case <-ticker.C:
		}
	}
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
	if len(rm.Members) > 1 && rm.Kind == model.RoomKindDirect {
		rm.Kind = model.RoomKindGroup
	}
	rm.UpdatedAt = time.Now()
	s.rooms[roomID] = rm
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: roomID, Room: ptr(cloneRoom(rm))})
	return cloneRoom(rm), nil
}

// UpdateMember updates a member's alias, soul, effort, avatar, engine/model, or steward flag.
func (s *Service) UpdateMember(roomID, memberID string, patch MemberPatch) (model.Room, error) {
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
			if patch.Alias != nil && strings.TrimSpace(*patch.Alias) != "" {
				rm.Members[i].Alias = sanitizeAlias(*patch.Alias)
			}
			if patch.Soul != nil {
				rm.Members[i].Soul = strings.TrimSpace(*patch.Soul)
			}
			if patch.Effort != nil {
				rm.Members[i].Effort = strings.TrimSpace(*patch.Effort)
			}
			if patch.AvatarColor != nil && strings.TrimSpace(*patch.AvatarColor) != "" {
				rm.Members[i].AvatarColor = strings.TrimSpace(*patch.AvatarColor)
			}
			if patch.AvatarGlyph != nil && strings.TrimSpace(*patch.AvatarGlyph) != "" {
				rm.Members[i].AvatarGlyph = strings.TrimSpace(*patch.AvatarGlyph)
			}
			if patch.Engine != nil && *patch.Engine != "" {
				rm.Members[i].Engine = *patch.Engine
			}
			if patch.EndpointID != nil {
				rm.Members[i].EndpointID = strings.TrimSpace(*patch.EndpointID)
			}
			if patch.Model != nil {
				rm.Members[i].Model = strings.TrimSpace(*patch.Model)
			}
			if patch.IsSteward != nil && *patch.IsSteward {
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
	if s.active[roomID] > 0 {
		s.mu.Unlock()
		return model.Message{}, nil, ErrRoomBusy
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

	targets := resolveTargets(rm, text, target)
	botPlaceholders := make([]model.Message, 0, len(targets))
	if len(targets) > 0 {
		rm.Status = "working"
		s.active[roomID] += len(targets)
	}
	s.rooms[roomID] = rm
	s.syncParentSubthreadCardLocked(rm, "working", "处理中…")
	s.broadcastLocked(model.StreamEvent{Type: "message_upsert", RoomID: roomID, Message: ptr(userMsg)})
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: roomID, Room: ptr(cloneRoom(rm))})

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
			Stage:       "正在连接…",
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
		}, false, false)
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
	}, true, true)
}

func (s *Service) updateMessage(roomID, msgID string, mutate func(*model.Message), persist bool, finishTurn bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.messages[roomID]
	for i := range list {
		if list[i].ID == msgID {
			mutate(&list[i])
			updated := list[i]
			if finishTurn && s.active[roomID] > 0 {
				s.active[roomID]--
			}
			if rm, ok := s.rooms[roomID]; ok {
				if finishTurn && s.active[roomID] == 0 {
					if updated.Status == model.StatusError {
						rm.Status = "error"
					} else {
						rm.Status = "done"
					}
				}
				if persist {
					if strings.TrimSpace(updated.Content) != "" {
						rm.LastPreview = updated.AuthorName + ": " + truncateRunes(strings.TrimSpace(updated.Content), 80)
					} else if updated.Error != "" {
						rm.LastPreview = updated.AuthorName + ": " + truncateRunes(updated.Error, 80)
					}
					rm.UpdatedAt = time.Now()
					s.rooms[roomID] = rm
					preview := strings.TrimSpace(updated.Content)
					if preview == "" {
						preview = updated.Error
					}
					s.syncParentSubthreadCardLocked(rm, rm.Status, truncateRunes(preview, 140))
					s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: roomID, Room: ptr(cloneRoom(rm))})
					s.saveLocked()
				} else {
					s.rooms[roomID] = rm
					if strings.TrimSpace(updated.Content) != "" {
						s.syncParentSubthreadCardLocked(rm, "working", truncateRunes(strings.TrimSpace(updated.Content), 140))
					}
				}
			}
			s.broadcastLocked(model.StreamEvent{Type: "message_upsert", RoomID: roomID, Message: ptr(updated)})
			return
		}
	}
}

// syncParentSubthreadCardLocked keeps the live sub-thread card in the parent room
// synchronized with the child session's status and latest output snippet.
func (s *Service) syncParentSubthreadCardLocked(child model.Room, status, preview string) {
	if child.ParentID == "" {
		return
	}
	parentMsgs := s.messages[child.ParentID]
	for i := len(parentMsgs) - 1; i >= 0; i-- {
		if parentMsgs[i].AuthorKind == "subthread" && parentMsgs[i].SubthreadID == child.ID {
			if status != "" {
				parentMsgs[i].SubthreadStatus = status
			}
			if preview != "" {
				parentMsgs[i].Content = preview
			}
			s.broadcastLocked(model.StreamEvent{
				Type:    "message_upsert",
				RoomID:  child.ParentID,
				Message: ptr(parentMsgs[i]),
			})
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
		if r.Kind == "" {
			if r.ParentID != "" {
				r.Kind = model.RoomKindSubthread
			} else if len(r.Members) <= 1 {
				r.Kind = model.RoomKindDirect
			} else {
				r.Kind = model.RoomKindGroup
			}
		}
		if r.Status == "" || r.Status == "working" {
			r.Status = "idle"
		}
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

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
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
