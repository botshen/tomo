package room

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tomo.dev/core/internal/drafts"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/observer"
	"tomo.dev/core/internal/runtime"
	"tomo.dev/core/internal/terminal"
)

var (
	ErrRoomNotFound   = errors.New("room not found")
	ErrMemberNotFound = errors.New("member not found")
	ErrRoomBusy       = errors.New("room is currently processing a turn")
)

type persistedState struct {
	StorageVersion      int                          `json:"storage_version,omitempty"`
	Generation          uint64                       `json:"generation,omitempty"`
	DangerMode          *bool                        `json:"danger_mode,omitempty"`
	Observer            observer.Store               `json:"observer,omitempty"`
	ConversationVersion int                          `json:"conversation_version,omitempty"`
	ProjectAccess       map[string]terminalPolicy    `json:"project_access,omitempty"`
	Waiters             map[string]checkpoint        `json:"waiters,omitempty"`
	Rooms               []model.Room                 `json:"rooms"`
	RoomShards          map[string]string            `json:"room_shards,omitempty"`
	RunBuckets          map[string]string            `json:"run_buckets,omitempty"`
	Runs                map[string]*model.Run        `json:"runs,omitempty"`
	References          map[string][]model.Reference `json:"references,omitempty"`
	Messages            map[string][]model.Message   `json:"messages,omitempty"`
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
	CallerID   string
	MemberID   string
	Alias      string
	Engine     model.EngineKind
	EndpointID string
	Model      string
	Soul       string
	Title      string
	Prompt     string
	Context    string
	Cutoff     string
	References []string
	AutoResume bool
	draftBase  string // set only after checking the caller’s permission in prepareLocked
	workDir    string // optional read-only review directory override (e.g. isolated Git copy)
}

// Service manages the unified Session tree (direct chats, groups, child sub-threads),
// parallel bot execution, cross-agent waking, and live SSE broadcasts.
type Service struct {
	pricing         priceBook
	observations    observer.Store
	checks          map[string]*observation
	observerNotices map[string]string
	checkSlots      chan struct{}
	dangerMode      bool
	projectAccess   map[string]terminalPolicy
	terminalAsk     map[string]bool
	approvals       map[string]Approval
	terminals       *terminal.Manager
	mu              sync.RWMutex
	workers         sync.WaitGroup
	closing         bool
	rooms           map[string]model.Room
	messages        map[string][]model.Message
	subs            map[chan model.StreamEvent]subscription
	throughput      outputThroughput
	active          map[string]int // in-flight bot turns per room
	runner          runtime.Runner
	idleLimit       time.Duration
	stateDir        string
	store           stateStore
	writer          *snapshotWriter
	dirty           dirtyState
	runBuckets      [runBucketCount]map[string]*model.Run
	storageIssue    string // "" (ok), "pending" (save failed) or "unreadable" (protect original file)
	storageIssueSeq uint64
	issueActive     atomic.Bool
	runs            map[string]*model.Run
	live            map[string]*execution
	references      map[string][]model.Reference
	roomErrors      map[string]bool
	slots           chan struct{}
	retrySlots      map[providerKey]time.Time
	changed         chan struct{}
	roster          func() []model.Member
	nowFn           func() time.Time
	afterFn         func(time.Duration, func()) *time.Timer
	lockProf        *lockProfiler
	persistMetrics  *persistenceMetrics
	artifacts       *ArtifactStore
	contextPacks    *ContextPackStore
}

func (s *Service) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

func (s *Service) afterFunc(d time.Duration, fn func()) *time.Timer {
	if s.afterFn != nil {
		return s.afterFn(d, fn)
	}
	return time.AfterFunc(d, fn)
}

// NewService creates a room service backed by an optional stateDir JSON file.
func NewService(stateDir string, runner runtime.Runner) *Service {
	if runner == nil {
		runner = runtime.NewMultiRunner(nil)
	}
	s := &Service{
		pricing:    loadPrices(stateDir),
		dangerMode: true,
		checks:     make(map[string]*observation), checkSlots: make(chan struct{}, 1),
		observerNotices: make(map[string]string),
		projectAccess:   map[string]terminalPolicy{},
		terminalAsk:     map[string]bool{}, approvals: map[string]Approval{},
		terminals:  terminal.New(),
		rooms:      make(map[string]model.Room),
		messages:   make(map[string][]model.Message),
		subs:       make(map[chan model.StreamEvent]subscription),
		active:     make(map[string]int),
		runner:     runner,
		idleLimit:  stepIdle,
		stateDir:   stateDir,
		runs:       make(map[string]*model.Run),
		live:       make(map[string]*execution),
		references: make(map[string][]model.Reference),
		roomErrors: make(map[string]bool),
		slots:      make(chan struct{}, 8),
		changed:    make(chan struct{}),
		dirty:      newDirtyState(),
	}
	s.artifacts = newArtifactStore(stateDir, s.now)
	s.contextPacks = newContextPackStore(stateDir, s.now)
	s.terminals.SetOnExit(s.terminalExited)
	s.loadLocked()
	return s
}

// ListRooms returns rooms (all if parentFilter == "", or only children of parentFilter).
func (s *Service) ListRooms(parentFilter string) []model.Room {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.listRoomsLocked(parentFilter)
}

func (s *Service) listRoomsLocked(parentFilter string) []model.Room {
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

// Member IDs address in-flight work. A duplicate must never overwrite another
// member's scheduled step, even in a room imported from an older client.
func uniqueMemberID(id string, seen map[string]bool) string {
	id = strings.TrimSpace(id)
	for id == "" || id == "all" || seen[id] {
		id = newID("mem")
	}
	seen[id] = true
	return id
}

// CreateRoom creates a new top-level single-bot direct chat or multi-bot group chat.
func (s *Service) CreateRoom(title string, members []model.Member, workDir string) model.Room {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	cleanMembers := make([]model.Member, 0, len(members))
	stewardID := ""
	seen := map[string]bool{}
	for i, m := range members {
		m.ID = uniqueMemberID(m.ID, seen)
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
	s.applyAccessLocked(&rm)
	s.rooms[rm.ID] = rm
	s.messages[rm.ID] = nil
	s.markRoomDirtyLocked(rm.ID)
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: rm.ID, Room: ptr(cloneRoom(rm))})
	return cloneRoom(rm)
}

// SpawnSubthread creates an independent single-agent child session under parentID,
// posts a live sub-thread card into the parent room, and optionally wakes the agent
// immediately with req.Prompt.
func (s *Service) SpawnSubthread(ctx context.Context, parentID string, req SpawnSubthreadRequest) (model.Room, model.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return model.Room{}, model.Message{}, context.Canceled
	}
	parent, ok := s.rooms[parentID]
	if !ok {
		return model.Room{}, model.Message{}, ErrRoomNotFound
	}
	if len([]rune(req.Prompt)) > maxPrompt {
		return model.Room{}, model.Message{}, ErrInvalid
	}
	refs, err := s.contextLocked(parent.ID, req.Context, req.Cutoff, req.References)
	if err != nil {
		return model.Room{}, model.Message{}, err
	}
	var chosen model.Member
	found := false
	if req.MemberID != "" || req.Alias != "" {
		m, e := pickMember(parent.Members, cmp.Or(req.MemberID, req.Alias))
		if e == nil {
			chosen, found = m, true
		} else if req.Engine == "" || req.MemberID != "" {
			return model.Room{}, model.Message{}, e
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
	// Follow the author of the selected message when possible. Never pick
	// an arbitrary non-default member based on list order.
	if !found {
		key := defaultRecipient(parent)
		if source := s.messageLocked(parent.ID, req.Cutoff); req.Cutoff != "" && source != nil && source.AuthorKind == "bot" && source.MemberID != "" {
			key = source.MemberID
		}
		m, err := pickMember(parent.Members, key)
		if err == nil {
			chosen, found = m, true
		}
	}
	if !found {
		return model.Room{}, model.Message{}, ErrMemberNotFound
	}

	if strings.TrimSpace(req.Soul) != "" {
		chosen.Soul = strings.TrimSpace(req.Soul)
	}
	var caller model.Member
	if req.AutoResume && strings.TrimSpace(req.Prompt) != "" {
		if caller, err = pickMember(parent.Members, cmp.Or(req.CallerID, defaultRecipient(parent))); err != nil {
			return model.Room{}, model.Message{}, err
		}
		if s.memberBusyLocked(parentID, caller.ID) {
			return model.Room{}, model.Message{}, ErrRoomBusy
		}
	}
	child := s.childLocked(parent, chosen, req, refs, false)
	var card model.Message
	if prompt := strings.TrimSpace(req.Prompt); prompt != "" {
		var leader *execution
		if req.AutoResume && len(parent.Members) > 0 {
			leader = s.newRunLocked(ctx, parent, caller, prompt, prompt, "", nil)
			leader.run.Used++
		}
		e := s.childRunLocked(ctx, leader, child, child.Members[0], prompt, child.Title)
		card = s.postCardLocked(parent, child, child.Members[0], child.Title, prompt, e.run.ID, e.run.ParentID)
		s.scheduleLocked(e, prompt, e.run.InputID)
		if leader != nil {
			s.holdLocked(leader)
		}
		child = cloneRoom(s.rooms[child.ID])
	} else {
		card = s.postCardLocked(parent, child, child.Members[0], child.Title, "", "", "")
	}
	s.saveLocked()
	return child, card, nil
}

func (s *Service) childLocked(parent model.Room, chosen model.Member, req SpawnSubthreadRequest, refs []model.Reference, delegated bool) model.Room {
	parentID := parent.ID
	childMember := chosen
	childMember.ID = newID("mem")
	childMember.IsSteward = true

	title := strings.TrimSpace(req.Title)
	if title == "" {
		if p := strings.TrimSpace(req.Prompt); p != "" {
			title = chosen.Alias + " · " + truncateRunes(p, 20)
		} else {
			title = chosen.Alias + " · 新会话"
		}
	}

	now := time.Now()
	// Access to every profile is granted per room, never copied into a permanent child.
	mode := parent.TeamMode
	if mode == "roster" {
		mode = "invited"
	}
	workDir := parent.WorkDir
	if req.workDir != "" {
		workDir = req.workDir
	}
	child := model.Room{
		ID:            newID("sub"),
		Kind:          model.RoomKindSubthread,
		ParentID:      parentID,
		OwnerMemberID: childMember.ID,
		Title:         title,
		Members:       []model.Member{childMember},
		StewardID:     childMember.ID,
		WorkDir:       workDir,
		BudgetProfile: parent.BudgetProfile, HandoffBudget: parent.HandoffBudget,
		ContextMode:   cmp.Or(req.Context, "relevant"),
		ContextCount:  len(refs),
		ContextCutoff: req.Cutoff,
		Delegated:     delegated || parent.Delegated,
		Temporary:     delegated && req.draftBase == "",
		TeamMode:      mode,
		Status:        "idle",
		LastPreview:   strings.TrimSpace(req.Prompt),
		UpdatedAt:     now,
	}
	// A manual branch can inherit a restriction, never an explicit write grant.
	if child.Delegated || parent.CodexSandbox == "read-only" || parent.CodexSandbox == "workspace-write" {
		child.CodexSandbox = "read-only"
	}
	// Publish the isolated path even in the first sidebar update, before checkout.
	if req.draftBase != "" {
		child.CopyBase = req.draftBase
		child.WorkDir = drafts.Path(s.stateDir, child.ID)
	}
	s.applyAccessLocked(&child)
	s.rooms[child.ID] = child
	s.references[child.ID] = refs
	s.messages[child.ID] = []model.Message{
		{
			ID:         newID("msg"),
			RoomID:     child.ID,
			AuthorKind: "system",
			AuthorName: "Tomo",
			Content:    fmt.Sprintf("来自「%s」 · %s", parent.Title, child.Title),
			Status:     model.StatusDone,
			CreatedAt:  now,
		},
	}

	if strings.TrimSpace(req.Prompt) != "" {
		child.Status = "working"
		s.rooms[child.ID] = child
	}
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: child.ID, Room: ptr(cloneRoom(child))})
	return cloneRoom(child)
}

// Every assignment gets its own immutable attachment to the parent timeline.
// Reusing a room keeps its history without repurposing an earlier task's card.
func (s *Service) postCardLocked(parent, child model.Room, childMember model.Member, title, prompt, runID, callerID string) model.Message {
	now := time.Now()
	parentID := parent.ID
	cardStatus := "idle"
	cardPreview := "已带入所选上下文，可继续聊天"
	if strings.TrimSpace(prompt) != "" {
		cardStatus = "working"
		cardPreview = "任务：" + truncateRunes(strings.TrimSpace(prompt), 100)
	}
	cardMsg := model.Message{
		ID:          newID("msg"),
		RoomID:      parentID,
		AuthorKind:  "subthread",
		MemberID:    childMember.ID,
		AuthorName:  childMember.Alias,
		AvatarColor: childMember.AvatarColor,
		AvatarGlyph: childMember.AvatarGlyph,
		Engine:      childMember.Engine,
		Model:       childMember.Model,
		Content:     cardPreview,
		Status:      model.StatusDone,
		SubthreadID: child.ID,
		RunID:       runID, SourceRunID: callerID,
		SubthreadTitle:  title,
		SubthreadStatus: cardStatus,
		CreatedAt:       now,
	}
	if run := s.runs[runID]; run != nil {
		cardMsg.TaskRetryOf = run.RetryOf
	}
	if caller := s.runs[callerID]; caller != nil {
		cardMsg.CallerAlias = caller.Alias
	}
	s.messages[parentID] = append(s.messages[parentID], cardMsg)
	s.markRoomDirtyLocked(parentID)
	parent.LastPreview = fmt.Sprintf("%s · %s", childMember.Alias, title)
	parent.UpdatedAt = now
	s.rooms[parentID] = parent
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: parentID, Room: ptr(cloneRoom(parent))})
	s.broadcastLocked(model.StreamEvent{Type: "message_upsert", RoomID: parentID, Message: ptr(cloneMessage(cardMsg))})
	return cardMsg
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
	s.markRoomDirtyLocked(roomID)
	rm.LastPreview = authorName + ": " + truncateRunes(content, 80)
	rm.UpdatedAt = now
	s.rooms[roomID] = rm
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "message_upsert", RoomID: roomID, Message: ptr(cloneMessage(msg))})
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: roomID, Room: ptr(cloneRoom(rm))})
	return msg, nil
}

// WaitRoom blocks until the room has no in-flight bot turns or ctx expires.
func (s *Service) WaitRoom(ctx context.Context, roomID string) (model.Room, error) {
	rm, _, err := s.WaitRoomFor(ctx, roomID, false)
	return rm, err
}

func (s *Service) WaitRoomFor(ctx context.Context, roomID string, untilInput bool) (model.Room, *model.Run, error) {
	for {
		s.mu.RLock()
		rm, ok := s.rooms[roomID]
		busy, changed := s.active[roomID] > 0, s.changed
		out := cloneRoom(rm)
		var question *model.Run
		if untilInput {
			for _, summary := range rm.ActiveRuns {
				if q := s.questionLocked(s.runs[summary.ID]); q != nil {
					question = ptr(cloneRun(q))
					break
				}
			}
		}
		s.mu.RUnlock()
		if !ok {
			return model.Room{}, nil, ErrRoomNotFound
		}
		if !busy || question != nil {
			return out, question, nil
		}
		select {
		case <-ctx.Done():
			return out, nil, ctx.Err()
		case <-changed:
		}
	}
}

// UpdateRoom patches a room's title, steward, handoff budget, or workDir.
func (s *Service) UpdateRoom(roomID string, title *string, stewardID *string, budget *int, workDir *string, codexWrite *bool, profile ...*string) (model.Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rm, ok := s.rooms[roomID]
	if !ok {
		return model.Room{}, ErrRoomNotFound
	}
	rm = cloneRoom(rm)
	if title != nil && strings.TrimSpace(*title) != "" {
		if rm.Title != strings.TrimSpace(*title) {
			rm.Temporary = false
		}
		rm.Title = strings.TrimSpace(*title)
	}
	if stewardID != nil {
		if *stewardID != "" && !slices.ContainsFunc(rm.Members, func(m model.Member) bool { return m.ID == *stewardID }) {
			return model.Room{}, ErrMemberNotFound
		}
		for i := range rm.Members {
			rm.Members[i].IsSteward = rm.Members[i].ID == *stewardID
		}
		if rm.StewardID != *stewardID {
			clearAddress(&rm)
		}
		rm.StewardID = *stewardID
	}
	if len(profile) > 0 && profile[0] != nil {
		if s.active[roomID] > 0 {
			return model.Room{}, ErrRoomBusy
		}
		if _, ok := presets[*profile[0]]; !ok {
			return model.Room{}, ErrInvalid
		}
		rm.BudgetProfile = *profile[0]
		rm.HandoffBudget = 0
	}
	if budget != nil {
		if s.active[roomID] > 0 {
			return model.Room{}, ErrRoomBusy
		}
		if *budget < 0 || *budget > maxBudget {
			return model.Room{}, ErrLimit
		}
		rm.HandoffBudget = *budget
	}
	previousDir := rm.WorkDir
	if workDir != nil || codexWrite != nil {
		if rm.CopyBase != "" {
			return model.Room{}, ErrDenied
		}
		if s.active[roomID] > 0 {
			return model.Room{}, ErrRoomBusy
		}
		if workDir != nil {
			if rm.WorkDir != strings.TrimSpace(*workDir) {
				if rm.ProjectAccess && s.projectBusyLocked(rm.WorkDir) {
					return model.Room{}, ErrRoomBusy
				}
				s.unlinkAllLocked(&rm)
				s.resetObservationLocked(roomID)
				if previousDir != "" {
					s.artifacts.InvalidateDir(previousDir)
					s.contextPacks.InvalidateDir(previousDir)
				}
				clearAddress(&rm)
				rm.Temporary = false
				rm.CopyGrant = ""
				if rm.CodexSandbox == "workspace-write" {
					rm.CodexSandbox = "read-only"
				}
				s.terminals.Allow(roomID, false)
				delete(s.terminalAsk, roomID)
				s.terminalEventLocked(roomID, "", "")
			}
			rm.WorkDir = strings.TrimSpace(*workDir)
			s.applyAccessLocked(&rm)
		}
		rm.CodexWrite = (!rm.Delegated || rm.SharedTools) && (rm.CodexSandbox == "" || rm.CodexSandbox == "full" || rm.CodexSandbox == "workspace-write")
	}
	rm.UpdatedAt = time.Now()
	s.rooms[roomID] = rm
	if previousDir != rm.WorkDir && s.projectAccess[previousDir] != "" {
		s.refreshAccessLocked(previousDir)
	}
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
	rm = cloneRoom(rm)
	seen := map[string]bool{}
	for _, member := range rm.Members {
		seen[member.ID] = true
	}
	for _, m := range incoming {
		m.ID = uniqueMemberID(m.ID, seen)
		m.IsSteward = false
		m.Alias = sanitizeAlias(cmp.Or(m.Alias, m.Model, "bot"))
		m.AvatarColor = cmp.Or(m.AvatarColor, paletteColor(len(rm.Members)))
		m.AvatarGlyph = cmp.Or(m.AvatarGlyph, "◉")
		if len(rm.Members) == 0 {
			rm.StewardID = m.ID
			m.IsSteward = true
		}
		rm.Members = append(rm.Members, m)
	}
	if len(rm.Members) > 1 && rm.Kind == model.RoomKindDirect {
		rm.Kind = model.RoomKindGroup
	}
	if len(incoming) > 0 {
		rm.Temporary = false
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
	rm = cloneRoom(rm)
	found := false
	for i := range rm.Members {
		if rm.Members[i].ID == memberID {
			found = true
			before := s.readerKey(rm.Members[i], rm.WorkDir)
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
			if s.readerKey(rm.Members[i], rm.WorkDir) != before {
				s.resetObservationLocked(roomID)
			}
			if patch.IsSteward != nil {
				if *patch.IsSteward || rm.StewardID == memberID {
					clearAddress(&rm)
				}
				if *patch.IsSteward {
					rm.StewardID = memberID
				} else if rm.StewardID == memberID {
					rm.StewardID = ""
				}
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
	return s.viewMessagesLocked(roomID), nil
}

// The task ID, not a conversation's latest activity, owns a progress card.
// An independent message or a different caller must never change an old card.
func (s *Service) syncParentSubthreadCardLocked(child model.Room, status, preview string) {
	source := child.ParentID
	if run := s.runs[child.LastRunID]; run != nil && run.RoomID == child.ID {
		if run.CallerRoomID != "" {
			source = run.CallerRoomID
		}
		if run.Status.Terminal() || run.Status == model.RunInput || run.Status == model.RunChildren || run.Status == model.RunBlocked {
			status = string(run.Status)
		} else if run.ApprovalCount > 0 {
			status = "waiting_approval"
		} else {
			status = "working"
		}
	}
	if source == "" {
		return
	}
	msgs := s.messages[source]
	for i := len(msgs) - 1; i >= 0; i-- {
		card := &msgs[i]
		if card.AuthorKind != "subthread" || card.SubthreadID != child.ID || card.RunID != child.LastRunID {
			continue
		}
		changed := false
		if r := s.runs[card.RunID]; r != nil {
			liveMsg := s.messageLocked(r.RoomID, r.MessageID)
			startedAt, liveTokens, liveElapsed, liveTPS, toolCalls, overview := subthreadLiveMetrics(r, liveMsg)
			changed = syncOutputSample(card, liveMsg) || card.TPS != liveTPS ||
				card.TaskActivityAt != r.ActivityAt || card.TaskVerdict != r.Verdict || card.TaskIssue != r.Issue ||
				card.AuthorName != r.Alias || card.TaskForwarded != (r.NextPhaseID != "") ||
				card.CompletionTokens != liveTokens || card.TaskToolCalls != toolCalls ||
				card.TaskOverview != overview || card.ElapsedMS != liveElapsed
			card.TaskActivity, card.TaskActivityAt = r.Activity, r.ActivityAt
			card.TaskStartedAt = startedAt
			card.CompletionTokens = liveTokens
			card.ElapsedMS, card.TPS = liveElapsed, liveTPS
			card.TaskToolCalls, card.TaskOverview = toolCalls, overview
			card.TaskPhase, card.TaskRound, card.TaskVerdict = r.Phase, r.Round, r.Verdict
			card.TaskIssue = r.Issue
			card.TaskNoAnswer = r.Status == model.RunDone && strings.TrimSpace(r.Result) == ""
			card.PriorAlias, card.TaskRecoveries = r.PriorAlias, r.Recoveries
			card.TaskForwarded = r.NextPhaseID != ""
			if owner := s.live[r.ID]; owner != nil && card.MemberID != owner.member.ID {
				m := owner.member
				card.MemberID, card.AuthorName, card.Engine, card.Model = m.ID, m.Alias, m.Engine, m.Model
				card.AvatarColor, card.AvatarGlyph = m.AvatarColor, m.AvatarGlyph
			}
		}
		if !changed && (status == "" || status == card.SubthreadStatus) && (preview == "" || preview == card.Content) {
			return
		}
		if status != "" {
			card.SubthreadStatus = status
		}
		if preview != "" {
			card.Content = preview
		}
		s.emitMessageLocked(*card)
		return
	}
}

type subscription struct {
	secondary map[string]bool
	roomID    string
	view      bool
}

// Subscribe keeps the original room and wildcard stream contracts.
func (s *Service) Subscribe(roomID string) (<-chan model.StreamEvent, func()) {
	return s.subscribe(subscription{roomID: roomID})
}

// SubscribeView snapshots the sidebar and selected history under the same lock
// as registration, so events cannot slip between the two.
func (s *Service) SubscribeView(roomID string) (<-chan model.StreamEvent, func()) {
	return s.SubscribeViews(roomID, nil)
}

// Views multiplex exactly the requested histories over one SSE connection.
// A sidebar-only subscriber never receives unrelated room transcripts.
func (s *Service) SubscribeViews(roomID string, additional []string) (<-chan model.StreamEvent, func()) {
	ids := map[string]bool{}
	for _, id := range additional {
		if id != "" && id != roomID && len(ids) < 24 {
			ids[id] = true
		}
	}
	return s.subscribe(subscription{roomID: roomID, view: true, secondary: ids})
}

func validView(view string) bool {
	return view == "side" || view == "window" || view == "main" || view == "tiles"
}

func (s *Service) ShowRoom(id, view string) error {
	return s.ShowMessage(id, view, "")
}

func (s *Service) ShowMessage(id, view, messageID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.rooms[id]; !ok {
		return ErrRoomNotFound
	}
	if !validView(view) || messageID != "" && s.messageLocked(id, messageID) == nil {
		return ErrInvalid
	}
	s.broadcastLocked(model.StreamEvent{Type: "open_room", RoomID: id, View: view, MessageID: messageID})
	return nil
}

// ShowRooms accepts related or explicitly linked rooms from local commands.
// Task tools instead validate each run's ownership, including nested tasks
// under a linked conversation whose creation history belongs elsewhere.
func (s *Service) ShowRooms(root, view string, ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.showRoomsLocked(root, view, ids, false)
}

func (s *Service) showRoomsLocked(root, view string, ids []string, ownedTasks bool) error {
	if _, ok := s.rooms[root]; !ok {
		return ErrRoomNotFound
	}
	if len(ids) == 0 || len(ids) > maxBatch || (view != "tiles" && view != "window") {
		return ErrInvalid
	}
	seen := map[string]bool{root: true}
	for _, id := range ids {
		if seen[id] {
			return ErrInvalid
		}
		item, ok := s.rooms[id]
		if !ok {
			return ErrRoomNotFound
		}
		seen[id] = true
		if ownedTasks {
			continue
		}
		for i := 0; i < maxDepth && item.ParentID != "" && item.ParentID != root; i++ {
			item = s.rooms[item.ParentID]
		}
		if item.ParentID != root && !linked(s.rooms[root], s.rooms[id]) {
			return ErrDenied
		}
	}
	s.broadcastLocked(model.StreamEvent{Type: "open_rooms", RoomID: root, View: view, RoomIDs: slices.Clone(ids)})
	return nil
}

func (s *Service) subscribe(sub subscription) (<-chan model.StreamEvent, func()) {
	ch := make(chan model.StreamEvent, 64)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subs[ch] = sub
	if sub.view {
		histories := make(map[string][]model.Message, len(sub.secondary))
		for id := range sub.secondary {
			histories[id] = s.viewMessagesLocked(id)
		}
		ch <- model.StreamEvent{Type: "snapshot", Storage: s.storageIssue, RoomID: sub.roomID, Rooms: s.listRoomsLocked(""), Messages: s.viewMessagesLocked(sub.roomID), Histories: histories, ObserverRooms: s.visibleNotesLocked(sub)}
	}
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

func (s *Service) broadcastLocked(ev model.StreamEvent) {
	for ch, sub := range s.subs {
		allRooms := !sub.view && sub.roomID == "*"
		sidebar := sub.view && (ev.Room != nil || ev.Type == "open_room" || ev.Type == "open_rooms" || ev.Type == "terminal_changed" || ev.Type == "storage_changed")
		if ev.RoomID != sub.roomID && !sub.secondary[ev.RoomID] && !allRooms && !sidebar {
			continue
		}
		select {
		case ch <- ev:
		default:
			// Reconnect with a fresh snapshot instead of silently losing a final reply.
			delete(s.subs, ch)
			close(ch)
		}
	}
}

// Do not address members from quoted terminal output or fenced/inline
// code. Keep the original text intact for display and the selected recipient.
func addressableText(text string) string {
	var out strings.Builder
	fence := ""
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, ">") {
			continue
		}
		if fence != "" {
			if strings.HasPrefix(line, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:3]
			continue
		}
		for i, part := range strings.Split(line, "`") {
			if i%2 == 0 {
				out.WriteString(part)
			} else {
				out.WriteByte(' ')
			}
		}
		out.WriteByte('\n')
	}
	return out.String()
}

// Respect complete handles and skip e-mail addresses. Non-ASCII characters
// can immediately precede or follow a handle in a Chinese sentence.
func mentionedTargets(rm model.Room, text string) []model.Member {
	if !strings.Contains(text, "@") {
		return nil
	}
	ascii := func(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' }
	lower := strings.ToLower(addressableText(text))
	hits := make(map[string]bool)
	for pos, r := range lower {
		if r != '@' || pos > 0 && (ascii(lower[pos-1]) || lower[pos-1] == '.' || lower[pos-1] == '+') {
			continue
		}
		tail := lower[pos+1:]
		match := func(name string) bool {
			if name == "" || !strings.HasPrefix(tail, name) {
				return false
			}
			n := len(name)
			return len(tail) == n || !ascii(tail[n]) && !(tail[n] == '.' && len(tail) > n+1 && ascii(tail[n+1]))
		}
		best := ""
		for _, m := range rm.Members {
			name := strings.ToLower(m.Alias)
			if len(name) > len(best) && match(name) {
				best = name
			}
		}
		if match("all") || match("所有人") {
			return slices.Clone(rm.Members)
		}
		if best != "" {
			hits[best] = true
		}
	}
	var out []model.Member
	for _, m := range rm.Members {
		if hits[strings.ToLower(m.Alias)] {
			out = append(out, m)
		}
	}
	return out
}

func fallbackTargets(rm model.Room, all bool) []model.Member {
	if len(rm.Members) == 0 {
		return nil
	}
	if all {
		return slices.Clone(rm.Members)
	}
	for _, m := range rm.Members {
		if m.ID == rm.FollowMemberID {
			return []model.Member{m}
		}
	}
	for _, m := range rm.Members {
		if m.ID == rm.StewardID {
			return []model.Member{m}
		}
	}
	if len(rm.Members) == 1 {
		return []model.Member{rm.Members[0]}
	}
	return nil
}

func defaultRecipient(rm model.Room) string {
	if len(rm.Members) == 1 {
		return rm.Members[0].ID
	}
	return cmp.Or(rm.FollowMemberID, rm.StewardID)
}

func (s *Service) loadLocked() {
	if s.stateDir == "" {
		return
	}
	if s.store == nil {
		s.store = newShardedFileStore(s.stateDir)
	}
	loaded, migrated, err := s.store.Load()
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil || loaded == nil {
		// Leave unreadable history untouched until the owner repairs it.
		s.dangerMode = false
		s.storageIssue = "unreadable"
		return
	}
	ps := *loaded
	recovered := migrated
	for _, r := range ps.Rooms {
		r.CopyGrant = ""
		if r.Kind == "" {
			if r.ParentID != "" {
				r.Kind = model.RoomKindSubthread
			} else if len(r.Members) <= 1 {
				r.Kind = model.RoomKindDirect
			} else {
				r.Kind = model.RoomKindGroup
			}
		}
		seen := map[string]bool{}
		for i, m := range r.Members {
			r.Members[i].ID = uniqueMemberID(m.ID, seen)
		}
		if len(r.Members) > 0 && r.StewardID != "" && !seen[r.StewardID] {
			r.StewardID = r.Members[0].ID
		}
		for i := range r.Members {
			r.Members[i].IsSteward = r.Members[i].ID == r.StewardID
		}
		r.ActiveRuns = nil
		if r.Status == "waiting_approval" || r.Status == "waiting_input" || r.Status == "waiting_children" || r.Status == "queued" || r.Status == "waiting_dependencies" {
			r.Status = "working"
		}
		if r.Status == "working" {
			recovered = true
		}
		if r.Status == "" || r.Status == "working" {
			r.Status = "idle"
		}
		s.rooms[r.ID] = r
	}
	if ps.DangerMode != nil {
		s.dangerMode = *ps.DangerMode
	}
	for dir, policy := range ps.ProjectAccess {
		if filepath.IsAbs(dir) && (policy == terminalFull || policy == terminalAsk || policy == terminalOff) {
			s.projectAccess[dir] = policy
		}
	}
	for id, r := range s.rooms {
		s.applyAccessLocked(&r)
		s.rooms[id] = r
	}
	if ps.References != nil {
		s.references = ps.References
	}
	if ps.Runs != nil {
		s.runs = ps.Runs
		// Old snapshots stored only the error string. Recover the category
		// before restoring waiters or considering retries. Don't synthesize
		// events, change timestamps, or force a write of the old snapshot.
		for _, r := range s.runs {
			if r != nil && r.Status == model.RunError && r.Issue == "" && r.Error != "" {
				r.Issue = diagnosis(r.Error)
			}
		}
	}
	if ps.Messages != nil {
		s.messages = ps.Messages
	}
	s.observations = ps.Observer
	s.restoreConversationsLocked(ps.ConversationVersion)
	s.restoreWaitersLocked(ps.Waiters)
	// Provider processes never survive a daemon restart. Inspect all history, even in idle
	// rooms: a previous version could reset the room but leave pending replies.
	const interrupted = "服务重启，任务已中断。可在对话里要求继续未完成的部分。"
	for id, msgs := range ps.Messages {
		for i := range msgs {
			m := &msgs[i]
			// Upgrade attribution from the original run, never from today's
			// default recipient or the room in which this chat was created.
			if m.CallerAlias == "" && m.RunID != "" {
				if r := s.runs[m.RunID]; r != nil && r.ParentID != "" && (m.ID == r.InputID || m.AuthorKind == "subthread") {
					if caller := s.runs[r.ParentID]; caller != nil {
						m.CallerAlias = caller.Alias
						if m.ID == r.InputID {
							m.SourceRoomID, m.SourceRunID = caller.RoomID, caller.ID
						}
					}
				}
			}
			if m.Delivery == "queued" && len(m.Deliveries) > 0 {
				for id, state := range m.Deliveries {
					if state == "queued" && s.live[id] == nil {
						m.Deliveries[id] = "cancelled"
						recovered = true
					}
				}
				m.Delivery = deliveryStatus(m.Deliveries)
			} else if m.Delivery == "queued" && s.live[m.RunID] == nil {
				m.Delivery = "cancelled"
				recovered = true
			}
			if m.AuthorKind != "bot" || (m.Status != model.StatusWaiting && m.Status != model.StatusStreaming) {
				continue
			}
			m.Status, m.Stage, m.Error = model.StatusError, "", interrupted
			recovered = true
			if r, ok := s.rooms[id]; ok && r.Status == "idle" {
				r.Status, r.LastPreview = "error", interrupted
				s.rooms[id] = r
			}
		}
		s.messages[id] = msgs
	}
	for _, run := range s.runs {
		if run == nil || run.Status.Terminal() || s.live[run.ID] != nil {
			continue
		}
		now := time.Now()
		clearPeerWait(run)
		run.BudgetChoice = ""
		run.Status, run.Error, run.FinishedAt, run.UpdatedAt = model.RunInterrupted, interrupted, &now, now
		run.Issue = "interrupted"
		milestone(run, "interrupted", "interrupted")
		run.Unanswered = run.Question
		run.Pending, run.Remaining, run.JobCount, run.ApprovalCount, run.Question = 0, 0, 0, 0, ""
		for i, job := range run.Jobs {
			if job.Status == "running" || job.Status == "waiting_approval" {
				run.Jobs[i].Status = "interrupted"
				run.Jobs[i].ExitCode = -1
			}
		}
		if rm, ok := s.rooms[run.RoomID]; ok {
			rm.Status, rm.LastPreview = "error", interrupted
			s.rooms[rm.ID] = rm
			rm.LastRunID = run.ID
			s.syncParentSubthreadCardLocked(rm, "error", interrupted)
		}
		recovered = true
	}
	// Reconcile cards after both parent and child histories have loaded.
	for _, msgs := range s.messages {
		for i := range msgs {
			card := &msgs[i]
			if card.AuthorKind == "subthread" {
				if run := s.runs[card.RunID]; run != nil {
					card.TaskRetryOf = run.RetryOf
					card.TaskIssue = run.Issue
					card.TaskForwarded = run.NextPhaseID != ""
				}
			}
			if card.AuthorKind != "subthread" || card.SubthreadStatus != "working" || s.live[card.RunID] != nil {
				continue
			}
			card.SubthreadStatus = "error"
			if child, ok := s.rooms[card.SubthreadID]; ok && child.Status == "done" {
				card.SubthreadStatus = "done"
			}
			recovered = true
		}
	}
	s.syncRepairsLocked()
	s.rebuildRunBucketsLocked()
	for id, msgs := range s.messages {
		s.dirty.knownRooms[id] = len(msgs)
	}
	for id := range s.rooms {
		if _, ok := s.dirty.knownRooms[id]; !ok {
			s.dirty.knownRooms[id] = len(s.messages[id])
		}
	}
	if migrated {
		s.dirty.needsFull = true
	}
	if recovered {
		if !migrated {
			s.markAllDirtyLocked()
		}
		s.saveLocked()
	}
}

func cloneRoom(r model.Room) model.Room {
	r.Members = slices.Clone(r.Members)
	r.LinkedRoomIDs = slices.Clone(r.LinkedRoomIDs)
	if len(r.ActiveRuns) > 0 {
		runs := make([]model.RunSummary, len(r.ActiveRuns))
		for i, rs := range r.ActiveRuns {
			rs.ActivityAt = cloneTimePtr(rs.ActivityAt)
			rs.WaitingSince = cloneTimePtr(rs.WaitingSince)
			runs[i] = rs
		}
		r.ActiveRuns = runs
	}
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
	if len(s) <= maxLen {
		return s
	}
	for i := range s {
		if maxLen == 0 {
			return s[:i] + "…"
		}
		maxLen--
	}
	return s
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
