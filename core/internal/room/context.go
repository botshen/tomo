package room

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
)

const (
	maxDepth             = 4
	maxBudget            = 32
	dailyBudget          = 8
	maxBatch             = 8
	maxPrompt            = 24000
	maxFeedback          = 16
	dailyTokenLimit      = 400000
	dailyDurationLimitMS = int64(20 * time.Minute / time.Millisecond)
)

var (
	ErrRunNotFound     = errors.New("task not found")
	ErrQuestionChanged = errors.New("question already answered or no longer current")
	ErrFinished        = errors.New("task is no longer active")
	ErrLimit           = errors.New("delegation budget, depth or queue limit exceeded")
	ErrStopLoss        = errors.New("task tree token or duration stop-loss reached; pause new dispatches and summarize current progress for the user")
	ErrDenied          = errors.New("operation outside this task's scope")
	ErrInvalid         = errors.New("invalid collaboration request")
)

func (s *Service) stopLossReasonLocked(r *model.Run) string {
	if r == nil {
		return ""
	}
	root := s.runs[r.RootID]
	if root == nil {
		root = r
	}
	if e := s.live[root.ID]; e != nil && e.summarizing {
		return root.BudgetReason
	}
	if root.CostLimitUSD > 0 && root.EstimatedUSD >= root.CostLimitUSD {
		return fmt.Sprintf("任务树预估费用达到上限 ($%.4f/$%.4f)", root.EstimatedUSD, root.CostLimitUSD)
	}
	tokLimit := root.TokenLimit
	if tokLimit <= 0 {
		tokLimit = preset(root.BudgetProfile).tokens
	}
	if root.TokensUsed >= tokLimit {
		return fmt.Sprintf("任务树累计 Token 已达止损线 (%d/%d)", root.TokensUsed, tokLimit)
	}
	durLimit := root.DurationLimitMS
	if durLimit <= 0 {
		durLimit = preset(root.BudgetProfile).duration.Milliseconds()
	}
	elapsed := s.elapsedLocked(root, time.Now())
	if elapsed >= durLimit {
		return fmt.Sprintf("任务树累计耗时已达止损线 (%ds/%ds)", elapsed/1000, durLimit/1000)
	}
	return ""
}

// SetRunStopLoss overrides the token and duration stop-loss thresholds on a
// task tree's root run. Stop-loss only pauses new autonomous dispatches and
// never blocks human input.
func (s *Service) SetRunStopLoss(runID string, tokenLimit int, durationLimitMS int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.runs[runID]
	if r == nil {
		return ErrRunNotFound
	}
	root := s.runs[r.RootID]
	if root == nil {
		root = r
	}
	if tokenLimit < 0 || durationLimitMS < 0 {
		return ErrInvalid
	}
	root.TokenLimit = tokenLimit
	root.DurationLimitMS = durationLimitMS
	root.BudgetReason = s.stopLossReasonLocked(root)
	root.BudgetPaused = root.BudgetReason != ""
	if !root.BudgetPaused {
		var toAdvance []*execution
		for _, liveExec := range s.live {
			if liveExec.run.RootID == root.ID && liveExec.run.BudgetChoice != "" && liveExec.run.Status == model.RunInput {
				liveExec.run.BudgetChoice, liveExec.run.Question, liveExec.run.BudgetReason, liveExec.run.BudgetPaused = "", "", "", false
				toAdvance = append(toAdvance, liveExec)
			}
		}
		for _, liveExec := range toAdvance {
			if s.live[liveExec.run.ID] == liveExec {
				s.advanceLocked(liveExec)
			}
		}
	}
	s.saveLocked()
	return nil
}

func (s *Service) SetRoster(fn func() []model.Member) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roster = fn
}

func (s *Service) SetTeamMode(id, mode string) (model.Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rm, ok := s.rooms[id]
	if !ok {
		return model.Room{}, ErrRoomNotFound
	}
	if mode != "off" && mode != "invited" && mode != "roster" {
		return model.Room{}, ErrInvalid
	}
	if s.active[id] > 0 {
		return model.Room{}, ErrRoomBusy
	}
	if mode == "off" {
		s.unlinkAllLocked(&rm)
		s.terminals.Allow(id, false)
		delete(s.terminalAsk, id)
		s.terminalEventLocked(id, "", "")
		rm.CopyGrant = ""
	}
	rm.TeamMode = mode
	s.applyAccessLocked(&rm)
	s.rooms[id] = rm
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: id, Room: ptr(cloneRoom(rm))})
	s.saveLocked()
	return cloneRoom(rm), nil
}

// Agent IDs identify profiles. Member IDs identify a specific room participant.
// Never silently send a mistyped or ambiguous assignment to someone else.
func pickMember(members []model.Member, key string) (model.Member, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return model.Member{}, ErrMemberNotFound
	}
	for _, m := range members {
		if m.ID == key {
			return m, nil
		}
	}
	var found *model.Member
	for i, m := range members {
		if m.AgentID == key || strings.EqualFold(m.Alias, strings.TrimPrefix(key, "@")) {
			if found != nil {
				return model.Member{}, fmt.Errorf("%w: ambiguous alias %q, use member ID", ErrInvalid, key)
			}
			found = &members[i]
		}
	}
	if found == nil {
		return model.Member{}, fmt.Errorf("%w: %s", ErrMemberNotFound, key)
	}
	return *found, nil
}

// Invited identities are the default. A room can explicitly opt in to the roster.
// Descendants see the team of their own task tree, never unrelated room history.
func (s *Service) teamLocked(rm model.Room) []model.Member {
	if rm.TeamMode == "off" {
		return nil
	}
	var out []model.Member
	seen := map[string]bool{}
	appendTeam := func(members []model.Member) {
		for _, m := range members {
			key := m.AgentID
			if key == "" {
				key = string(m.Engine) + "/" + m.Model + "/" + strings.ToLower(m.Alias)
			}
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, m)
		}
	}
	// Creation history does not consume a new task's delegation depth.
	visited := make(map[string]bool)
	current := rm
	for current.ID != "" && !visited[current.ID] {
		visited[current.ID] = true
		if current.TeamMode == "off" {
			break
		}
		appendTeam(current.Members)
		if current.ParentID == "" {
			break
		}
		current = s.rooms[current.ParentID]
	}
	if rm.TeamMode == "roster" && s.roster != nil {
		appendTeam(s.roster())
	}
	return out
}

// Context is an immutable, bounded selection of authored chat messages.
// Cards, system notices, errors, partial answers and private thinking are excluded.
func (s *Service) contextLocked(id, mode, cutoff string, ids []string) ([]model.Reference, error) {
	if mode == "" {
		mode = "relevant"
	}
	if mode == "empty" {
		return nil, nil
	}
	limit, chars, per := 10, 8000, 1600
	switch mode {
	case "relevant":
	case "snapshot", "fork":
		limit, chars, per = 100, 48000, 10000
	case "selected":
		if len(ids) == 0 || len(ids) > 24 {
			return nil, ErrInvalid
		}
		limit, chars, per = 24, 24000, 6000
	default:
		return nil, fmt.Errorf("%w: unknown context mode", ErrInvalid)
	}
	items := s.messages[id]
	if cutoff != "" {
		at := slices.IndexFunc(items, func(m model.Message) bool { return m.ID == cutoff })
		if at < 0 || items[at].Status != model.StatusDone {
			return nil, fmt.Errorf("%w: unknown or incomplete checkpoint", ErrInvalid)
		}
		items = items[:at+1]
	}
	var refs []model.Reference
	for i := len(items) - 1; i >= 0 && len(refs) < limit && chars > 0; i-- {
		m := items[i]
		if !searchable(m) || (mode == "selected" && !slices.Contains(ids, m.ID)) {
			continue
		}
		raw := strings.TrimSpace(m.Content)
		if raw == "" {
			continue
		}
		text := truncateRunes(raw, min(per, chars))
		chars -= utf8.RuneCountInString(text)
		refs = append(refs, model.Reference{RoomID: id, MessageID: m.ID, Author: m.AuthorName, Kind: m.AuthorKind, Text: text, Truncated: text != raw})
	}
	if mode == "selected" && len(refs) != len(ids) {
		return nil, fmt.Errorf("%w: selected messages unavailable or exceed context limit", ErrInvalid)
	}
	slices.Reverse(refs)
	return refs, nil
}

func (s *Service) References(id string) ([]model.Reference, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.rooms[id]; !ok {
		return nil, ErrRoomNotFound
	}
	return slices.Clone(s.references[id]), nil
}

// A member ID changes when a profile is invited to another room. Never treat
// an unrelated profile or endpoint with the same display name as that member.
func sameProfile(a, b model.Member) bool {
	if a.Engine != b.Engine || a.EndpointID != b.EndpointID || a.Model != b.Model {
		return false
	}
	if a.AgentID != "" || b.AgentID != "" {
		return a.AgentID != "" && a.AgentID == b.AgentID
	}
	return strings.EqualFold(a.Alias, b.Alias)
}

// Reusing a room must not allow the next level to expand the caller's team.
// Explicit user delegation still uses the full team of the selected room.
func (s *Service) scopedTeamLocked(rm model.Room, e *execution) []model.Member {
	team := s.teamLocked(rm)
	if e == nil || e.run.ParentID == "" {
		return team
	}
	parentID := e.run.ParentID
	for depth := 0; parentID != ""; depth++ {
		parent := s.runs[parentID]
		if parent == nil || depth >= maxDepth {
			return nil // a missing or cyclic ancestor grants no additional access
		}
		parentID = parent.ParentID
		allowed := s.teamLocked(s.rooms[parent.RoomID])
		team = slices.DeleteFunc(team, func(m model.Member) bool {
			return !slices.ContainsFunc(allowed, func(a model.Member) bool { return sameProfile(a, m) })
		})
		if len(team) == 0 || parent.ParentID == "" {
			break
		}
	}
	return team
}

// An autonomous assignment can narrow the caller's snapshot, never widen
// it by naming an arbitrary message, room or cutoff. Keep source ordering.
func agentContext(sources []model.Reference, mode string, ids []string) ([]model.Reference, error) {
	if mode == "selected" {
		if len(ids) == 0 || len(ids) > 10 {
			return nil, fmt.Errorf("%w: choose 1–10 visible source IDs", ErrInvalid)
		}
	} else if len(ids) > 0 {
		return nil, ErrDenied
	}
	switch mode {
	case "", "empty":
		return nil, nil
	case "relevant", "selected":
	default:
		return nil, ErrDenied
	}
	left := 8000
	var refs []model.Reference
	for i := len(sources) - 1; i >= 0 && len(refs) < 10 && left > 0; i-- {
		ref := sources[i]
		if mode == "selected" && !slices.Contains(ids, ref.MessageID) {
			continue
		}
		if utf8.RuneCountInString(ref.Text) > left {
			if mode == "selected" {
				return nil, fmt.Errorf("%w: selected excerpts exceed 8000 characters", ErrLimit)
			}
			ref.Text = truncateRunes(ref.Text, left-1)
			ref.Truncated = true
		}
		left -= utf8.RuneCountInString(ref.Text)
		refs = append(refs, ref)
	}
	if mode == "selected" && len(refs) != len(ids) {
		return nil, fmt.Errorf("%w: name distinct source IDs from this step's conversation", ErrDenied)
	}
	slices.Reverse(refs)
	return refs, nil
}
