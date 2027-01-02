package room

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
)

type Batch struct {
	Run   model.Run        `json:"run"`
	Tasks []model.Dispatch `json:"tasks"`
}
type prepared struct {
	files   []model.Attachment
	retryOf string
	check   *verification
	spec    model.Assignment
	member  model.Member
	refs    []model.Reference
	target  model.Room
}

// An agent has one live turn per conversation. Other members of the same
// conversation can keep working, including on independent assignments.
func (s *Service) memberBusyLocked(roomID, memberID string) bool {
	for _, e := range s.live {
		if e.run.RoomID == roomID && (e.run.MemberID == memberID || e.transfer != nil && e.transfer.to.ID == memberID) {
			return true
		}
	}
	return false
}

// Delegate can also be invoked without a model for user-directed fan-out.
func (s *Service) Delegate(ctx context.Context, id, memberID, goal string, plan model.Plan, auto bool) (Batch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return Batch{}, context.Canceled
	}
	rm, ok := s.rooms[id]
	if !ok {
		return Batch{}, ErrRoomNotFound
	}
	if len(rm.Members) == 0 {
		return Batch{}, ErrMemberNotFound
	}
	lead, err := pickMember(rm.Members, cmp.Or(memberID, defaultRecipient(rm)))
	if err != nil {
		return Batch{}, err
	}
	if s.memberBusyLocked(id, lead.ID) {
		return Batch{}, ErrRoomBusy
	}
	goal = cmp.Or(strings.TrimSpace(goal), strings.TrimSpace(plan.Continue), "请按本次分工和用户要求继续处理。")
	if utf8.RuneCountInString(goal) > maxPrompt {
		return Batch{}, ErrInvalid
	}
	jobs, err := s.prepareLocked(rm, plan, nil)
	if err != nil {
		return Batch{}, err
	}
	msg := model.Message{ID: newID("msg"), RoomID: id, AuthorKind: "user", AuthorName: "You", Content: goal, Status: model.StatusDone, CreatedAt: time.Now()}
	e := s.newRunLocked(ctx, rm, lead, goal, goal, msg.ID, nil)
	msg.RunID = e.run.ID
	s.appendLocked(msg)
	e.run.AutoResume = auto
	out := s.dispatchLocked(e, plan, jobs)
	s.holdLocked(e)
	s.saveLocked()
	return Batch{Run: cloneRun(e.run), Tasks: out}, nil
}

func (s *Service) childRunLocked(ctx context.Context, leader *execution, child model.Room, member model.Member, prompt, title string, files ...model.Attachment) *execution {
	msg := model.Message{ID: newID("msg"), RoomID: child.ID, AuthorKind: "user", AuthorName: "You", Content: prompt, Status: model.StatusDone, CreatedAt: time.Now()}
	msg.Attachments = files
	if leader != nil {
		msg.CallerAlias = leader.run.Alias
		msg.SourceRoomID = leader.run.RoomID
		msg.SourceRunID = leader.run.ID
		msg.SourceMessageID = cmp.Or(leader.run.MessageID, leader.run.InputID)
		if leader.run.Step > 0 {
			msg.AuthorKind = "relay"
			msg.AuthorName = leader.member.Alias
		}
	}
	e := s.newRunLocked(ctx, child, member, prompt, title, msg.ID, leader)
	msg.RunID = e.run.ID
	s.appendLocked(msg)
	return e
}

func validPlanShape(plan model.Plan) bool {
	if plan.View != "" && plan.View != "tiles" && plan.View != "window" && plan.View != "side" {
		return false
	}
	if len(plan.Tasks) == 0 || utf8.RuneCountInString(plan.Continue) > 4000 {
		return false
	}
	for _, task := range plan.Tasks {
		if task.View != "" && (plan.View != "" || (task.View != "side" && task.View != "window")) {
			return false
		}
	}
	return true
}

func (s *Service) prepareLocked(rm model.Room, plan model.Plan, e *execution) ([]prepared, error) {
	if !validPlanShape(plan) {
		return nil, ErrInvalid
	}
	left := rm.HandoffBudget
	if left <= 0 {
		left = preset(rm.BudgetProfile).calls
	}
	if e != nil {
		root := s.runs[e.run.RootID]
		left = root.Budget - root.Used
		if e.run.Depth >= maxDepth {
			return nil, ErrLimit
		}
		if reason := s.stopLossReasonLocked(e.run); reason != "" {
			root.BudgetPaused = true
			return nil, fmt.Errorf("%w: %s", ErrStopLoss, reason)
		}
	}
	if len(plan.Tasks) > min(maxBatch, left) {
		return nil, ErrLimit
	}
	team := s.scopedTeamLocked(rm, e)
	if e == nil && rm.TeamMode == "off" {
		team = rm.Members
	}
	jobs := make([]prepared, len(plan.Tasks))
	keys := map[string]int{}
	reuse := map[string]bool{}
	copies := 0
	accessDenied := false
	if e != nil {
		for _, id := range e.run.Children {
			r := s.runs[id]
			if r == nil {
				continue
			}
			if s.rooms[r.RoomID].CopyBase != "" {
				copies++
			}
			// An agent must not work around a denied read-only tool by
			// changing the prompt, omitting read_only or picking a new peer.
			if r.AnalysisOnly && failed(r) && (r.Issue == "permission" || r.Issue == "auth") {
				accessDenied = true
			}
		}
	}
	for i, spec := range plan.Tasks {
		spec.Prompt = strings.TrimSpace(spec.Prompt)
		spec.Title = truncateRunes(strings.TrimSpace(spec.Title), 80)
		if spec.Prompt == "" || utf8.RuneCountInString(spec.Prompt) > maxPrompt || len(spec.After) > maxBatch {
			return nil, ErrInvalid
		}
		if spec.RoomID != "" && (spec.Cutoff != "" || len(spec.References) > 0) || e != nil && spec.Cutoff != "" {
			return nil, ErrDenied
		}
		available := team
		if spec.RoomID != "" {
			dest, ok := s.rooms[spec.RoomID]
			available = reusableMembers(rm, dest, team, e)
			if !ok || reuse[dest.ID] || len(available) == 0 {
				return nil, ErrDenied
			}
			if s.active[dest.ID] > 0 {
				return nil, ErrRoomBusy
			}
			if spec.Context != "" && spec.Context != "empty" {
				return nil, fmt.Errorf("%w: an existing room already has its own history", ErrInvalid)
			}
			reuse[dest.ID] = true
			jobs[i].target = dest
			// Tool descriptions use the caller's member IDs. Map those to the
			// copy in the requested destination, without resolving by name alone.
			for _, original := range team {
				if original.ID != spec.Member {
					continue
				}
				match := ""
				for _, candidate := range available {
					if !sameProfile(original, candidate) {
						continue
					}
					if match != "" {
						return nil, ErrInvalid
					}
					match = candidate.ID
				}
				if match == "" {
					return nil, ErrDenied
				}
				spec.Member = match
				break
			}
			spec.Member = cmp.Or(spec.Member, defaultRecipient(dest))
		}
		m, err := pickMember(available, spec.Member)
		if err != nil {
			return nil, err
		}
		if e != nil {
			for _, id := range e.run.Children {
				old := s.runs[id]
				if !failed(old) {
					continue
				}
				prior, err := pickMember(s.rooms[old.RoomID].Members, old.MemberID)
				if err == nil && unavailableTarget(old, prior, m) {
					return nil, fmt.Errorf("%w: this target failed (%s) in this batch; report the gap or use an authorized alternative", ErrDenied, old.Issue)
				}
			}
		}
		if accessDenied && !spec.ReadOnly && !e.run.AnalysisOnly {
			return nil, fmt.Errorf("%w: read-only access denied in this run; report the blocker. Do not re-delegate with broader permissions", ErrDenied)
		}
		if spec.ReadOnly && spec.Draft {
			return nil, ErrInvalid
		}
		if spec.Fallback != "" {
			other, err := pickMember(team, spec.Fallback)
			if err != nil {
				return nil, err
			}
			if !spec.ReadOnly || spec.RoomID != "" || sameProfile(m, other) || !slices.ContainsFunc(rm.Members, func(a model.Member) bool { return sameProfile(a, other) }) {
				return nil, fmt.Errorf("%w: fallback requires a fresh read-only task and another invited member", ErrInvalid)
			}
			spec.Fallback = other.ID
		}
		if spec.Draft {
			if rm.CopyGrant == "" || rm.Delegated || spec.RoomID != "" || m.Engine != model.EngineCodex || (e != nil && (e.run.AnalysisOnly || e.run.ParentID != "")) {
				return nil, fmt.Errorf("%w: a new Codex assignment and a user-enabled Git copy are required", ErrDenied)
			}
			copies++
			if copies > 4 {
				return nil, ErrLimit
			}
		}
		spec.Key = strings.TrimSpace(spec.Key)
		if spec.Key == "" {
			spec.Key = m.Alias
			if _, ok := keys[spec.Key]; ok {
				spec.Key = fmt.Sprintf("%s-%d", m.Alias, i+1)
			}
		}
		if _, ok := keys[spec.Key]; ok || len(spec.Key) > 160 {
			return nil, fmt.Errorf("%w: duplicate or invalid task key %s", ErrInvalid, spec.Key)
		}
		keys[spec.Key] = i
		spec.Title = cmp.Or(spec.Title, m.Alias+" · "+truncateRunes(spec.Prompt, 20))
		if spec.RoomID == "" {
			var refs []model.Reference
			if e != nil {
				refs, err = agentContext(e.sources, spec.Context, spec.References)
			} else {
				refs, err = s.contextLocked(rm.ID, spec.Context, spec.Cutoff, spec.References)
			}
			if err != nil {
				return nil, err
			}
			jobs[i].refs = refs
		}
		jobs[i].files, err = selectedFiles(e, spec)
		if err != nil {
			return nil, err
		}
		jobs[i].spec, jobs[i].member = spec, m
	}
	// Validate all dependency edges before any room is created.
	visited := make([]uint8, len(jobs))
	var visit func(int) error
	visit = func(i int) error {
		if visited[i] == 2 {
			return nil
		}
		if visited[i] == 1 {
			return fmt.Errorf("%w: cyclic task dependencies", ErrInvalid)
		}
		visited[i] = 1
		for _, ref := range jobs[i].spec.After {
			j, ok := keys[ref]
			if !ok {
				return fmt.Errorf("%w: unknown task key %s", ErrInvalid, ref)
			}
			if err := visit(j); err != nil {
				return err
			}
		}
		visited[i] = 2
		return nil
	}
	for i := range jobs {
		if err := visit(i); err != nil {
			return nil, err
		}
	}
	return jobs, nil
}

// The execution owns this key only while the current wave is pending. A
// later independent wave may deliberately repeat the same work.
func assignmentKey(tasks []model.Assignment) string {
	normalized := slices.Clone(tasks)
	for i := range normalized {
		item := &normalized[i]
		item.View, item.Title = "", ""
		item.Prompt = strings.TrimSpace(item.Prompt)
		item.Member = strings.TrimSpace(item.Member)
		item.Context = cmp.Or(item.Context, "relevant")
	}
	raw, _ := json.Marshal(normalized)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (s *Service) dispatchLocked(parent *execution, plan model.Plan, jobs []prepared) []model.Dispatch {
	ids := map[string]string{}
	tasks := make([]model.Dispatch, 0, len(jobs))
	var windows, tiles []string
	var side string
	s.runs[parent.run.RootID].Used += len(jobs)
	s.markRunDirtyLocked(parent.run.RootID)
	if plan.Continue != "" {
		parent.follow = truncateRunes(strings.TrimSpace(parent.follow+"\n"+plan.Continue), 4000)
	}
	callerRoom := s.rooms[parent.run.RoomID]
	var sharedPack *ContextPack
	if s.contextPacks != nil && callerRoom.CopyBase == "" && len(jobs) >= 2 {
		var roRefs [][]model.Reference
		for _, j := range jobs {
			if (j.spec.ReadOnly || parent.run.AnalysisOnly) && j.target.ID == "" && !j.spec.Draft && len(j.refs) > 0 {
				roRefs = append(roRefs, j.refs)
			}
		}
		if len(roRefs) >= 2 {
			sharedPack = s.contextPacks.BuildSharedRefPack(parent.run.RootID, callerRoom.WorkDir, roRefs)
		}
	}
	for _, j := range jobs {
		child, m := j.target, j.member
		if child.ID == "" {
			caller := s.rooms[parent.run.RoomID]
			req := SpawnSubthreadRequest{Prompt: j.spec.Prompt, Title: j.spec.Title, Context: j.spec.Context, Cutoff: j.spec.Cutoff}
			if j.spec.Draft {
				req.draftBase = caller.CopyGrant
			} else if j.check != nil && j.check.WorkDir != "" && j.check.WorkDir != caller.WorkDir {
				req.workDir = j.check.WorkDir
			}
			child = s.childLocked(caller, m, req, j.refs, true)
			m = child.Members[0]
		}
		e := s.childRunLocked(parent.ctx, parent, child, m, j.spec.Prompt, j.spec.Title, j.files...)
		e.run.Fresh = j.target.ID == ""
		if prior := s.runs[j.retryOf]; prior != nil {
			prior.ReplacedBy = e.run.ID
			s.markRunDirtyLocked(prior.ID)
			e.run.RetryOf = prior.ID
			e.run.Recoveries = prior.Recoveries + 1
			milestone(e.run, "retry", cmp.Or(prior.Issue, string(prior.Status)))
		}
		if j.check != nil {
			e.check = j.check
			e.run.SubjectID, e.run.Phase, e.run.Round = j.check.Subject, j.check.Phase, j.check.Round
			milestone(e.run, j.check.Phase, "")
		}
		e.run.Fallback = j.spec.Fallback
		if j.spec.ReadOnly || parent.run.AnalysisOnly {
			e.run.AnalysisOnly = true
			e.terminalAllowed = false
			e.frozenTerminal = false
			if sharedPack != nil && j.target.ID == "" && !j.spec.Draft && len(j.refs) > 0 {
				e.contextPackID = sharedPack.ID
			}
		}
		s.postCardLocked(s.rooms[parent.run.RoomID], child, m, j.spec.Title, j.spec.Prompt, e.run.ID, parent.run.ID)
		switch cmp.Or(plan.View, j.spec.View) {
		case "window":
			windows = append(windows, child.ID)
		case "tiles":
			tiles = append(tiles, child.ID)
		case "side":
			if side == "" {
				side = child.ID
			}
		}
		ids[j.spec.Key] = e.run.ID
		mode := child.ContextMode
		if j.target.ID != "" {
			mode = "existing" // Destination retains its history, no new import.
		}
		tasks = append(tasks, model.Dispatch{
			RunID: e.run.ID, RoomID: child.ID, Member: m.Alias, Title: j.spec.Title,
			ContextMode: mode, ContextCount: len(j.refs),
		})
	}
	for _, j := range jobs {
		e := s.live[ids[j.spec.Key]]
		r := e.run
		for _, key := range j.spec.After {
			if !slices.Contains(r.Dependencies, ids[key]) {
				r.Dependencies = append(r.Dependencies, ids[key])
			}
		}
		r.Review = j.spec.Review && len(r.Dependencies) > 0
		e.reviewPending = r.Review
		if len(r.Dependencies) > 0 && !r.Review {
			r.Status = model.RunBlocked
			s.refreshLocked(e, "等待协作结果")
		} else {
			s.scheduleLocked(e, r.Goal, r.InputID)
		}
	}
	if parent.waveCalls == nil {
		parent.waveCalls = make(map[string][]model.Dispatch)
	}
	parent.waveCalls[assignmentKey(plan.Tasks)] = slices.Clone(tasks)
	s.refreshLocked(parent, "")
	if slices.ContainsFunc(jobs, func(j prepared) bool { return j.retryOf != "" }) {
		s.syncRepairsLocked()
	}
	// Publish all window IDs in one event. The first new window changes the
	// SSE subscription, so a following per-room notification could be lost.
	if len(windows) > 0 || len(tiles) > 0 || side != "" {
		view := "window"
		selected := windows
		if len(tiles) > 0 {
			view = "tiles"
			selected = tiles
		}
		if side != "" {
			view = "side"
			selected = append([]string{side}, windows...)
		}
		s.broadcastLocked(model.StreamEvent{Type: "open_rooms", RoomID: parent.run.RoomID, RoomIDs: selected, View: view})
	}
	return tasks
}

// Reuse a completed batch once the user requests a manual summary or a retry.
// A new run keeps the previous result and its provenance intact.
func (s *Service) Resume(ctx context.Context, id, instruction string) (model.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return model.Run{}, context.Canceled
	}
	previous := s.runs[id]
	if previous == nil {
		return model.Run{}, ErrRunNotFound
	}
	rm := s.rooms[previous.RoomID]
	if !previous.Status.Terminal() || s.memberBusyLocked(rm.ID, previous.MemberID) {
		return model.Run{}, ErrRoomBusy
	}
	member, err := pickMember(rm.Members, previous.MemberID)
	if err != nil {
		return model.Run{}, err
	}
	text := cmp.Or(strings.TrimSpace(instruction), "基于已有进度继续完成任务。")
	if utf8.RuneCountInString(text) > maxPrompt {
		return model.Run{}, ErrInvalid
	}
	revokedDir := ""
	if previous.ProjectDir != "" && previous.ProjectDir != rm.WorkDir {
		revokedDir = previous.ProjectDir
	}
	redactedGoal := redactRevokedDir(previous.Goal, revokedDir)
	redactedTitle := redactRevokedDir(previous.Title, revokedDir)
	redactedUnanswered := redactRevokedDir(previous.Unanswered, revokedDir)
	note := model.Message{ID: newID("msg"), RoomID: rm.ID, AuthorKind: "user", AuthorName: "You", Content: text, Status: model.StatusDone, SourceRunID: id, CreatedAt: time.Now()}
	e := s.newRunLocked(ctx, rm, member, redactedGoal, redactedTitle, note.ID, nil)
	e.run.ResumedFrom = id
	e.run.AnalysisOnly = e.run.AnalysisOnly || previous.AnalysisOnly || (!e.copyAllowed && !rm.SharedTools && previous.ParentID != "")
	if e.run.AnalysisOnly {
		e.terminalAllowed = false
		e.frozenTerminal = false
	}
	note.RunID = e.run.ID
	s.appendLocked(note)
	if revokedDir != "" {
		e.historyAfter = note.ID
		e.revokedDir = revokedDir
	}
	if failed(previous) {
		s.syncRepairsLocked()
	}
	if previous.Unanswered != "" && strings.TrimSpace(instruction) == "" {
		// A human question is a durable barrier. Recreate it locally without
		// asking the model to guess whether the user has answered.
		e.run.Question = redactedUnanswered
		e.run.Status = model.RunInput
		s.refreshLocked(e, redactedUnanswered)
		s.saveLocked()
		return cloneRun(e.run), nil
	}
	cpText, cpRefs := s.deterministicCheckpointLocked(previous, "")
	prompt := "原任务：" + redactedGoal + "\n用户补充：" + text
	if redactedUnanswered != "" {
		prompt += "\n之前未解决的问题：" + redactedUnanswered
	}
	prompt += "\n" + cpText + s.failedHintLocked(previous.Children)
	if previous.Result != "" {
		if revokedDir != "" {
			prompt += "\n已有结果：原工作区已撤权，相关结果已省略。"
		} else {
			prompt += "\n已有结果：" + truncateRunes(previous.Result, 4000)
		}
	}
	prompt = redactRevokedDir(prompt, revokedDir)
	milestone(e.run, "resume", previous.Alias)
	s.scheduleLocked(e, prompt, note.ID, cpRefs...)
	s.saveLocked()
	return cloneRun(e.run), nil
}
