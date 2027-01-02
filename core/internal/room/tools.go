package room

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

func (s *Service) toolsLocked(e *execution) *runtime.Team {
	r := e.run
	rm := s.rooms[r.RoomID]
	if rm.TeamMode == "off" && r.ParentID == "" {
		return nil
	}
	root := s.runs[r.RootID]
	var token [24]byte
	_, _ = rand.Read(token[:])
	e.grant = hex.EncodeToString(token[:])
	runID, stepID, attempt := r.ID, r.MessageID, e.steering
	team := &runtime.Team{
		RunID: r.ID, ParentID: r.ParentID, CallerRoomID: r.CallerRoomID, RootID: r.RootID, Grant: e.grant, Remaining: root.Budget - root.Used,
		CanDraft:    rm.CopyGrant != "" && !rm.Delegated && !r.AnalysisOnly && r.ParentID == "",
		CanTerminal: e.terminalAllowed && s.canUseTerminalLocked(r), FrozenTerminal: e.frozenTerminal && !r.AnalysisOnly && r.Phase != "review", TerminalAsk: e.terminalAsk,
		Continue: r.Step > 1 || len(r.Children) > 0 || r.ResumedFrom != "", ReviewPending: e.reviewPending,
		// ACP keeps an MCP client alive for the duration of a warm session.
		// Only bind it while this exact room/member turn is current.
		BindSession: func(grant string) bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			if len(grant) != 48 || e.steering != attempt || s.live[runID] != e || e.run.MessageID != stepID || e.sealed || e.cancel == nil || e.member.Engine != model.EngineAntigravity {
				return false
			}
			e.grant = grant
			return true
		},
		Call: func(name string, raw json.RawMessage) (string, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if e.steering != attempt {
				return "", ErrFinished
			}
			return s.invokeLocked(runID, stepID, name, raw)
		},
	}
	members := s.scopedTeamLocked(rm, e)
	counts := map[string]int{}
	for _, m := range members {
		counts[strings.ToLower(m.Alias)]++
	}
	for _, m := range members {
		label := m.Alias
		if counts[strings.ToLower(m.Alias)] > 1 {
			label += " (" + m.ID + ")"
		}
		team.Members = append(team.Members, label)
	}
	p := preset(root.BudgetProfile)
	team.MultiRound = p.name != "daily"
	team.BudgetState = s.budgetStateLocked(r, root)
	if team.MultiRound {
		limit := root.TokenLimit
		if limit <= 0 {
			limit = p.tokens
		}
		team.TurnTokens = max(1, min(p.tokens/p.rounds, limit-root.TokensUsed))
	}
	team.Phase = r.Phase
	if e.check != nil {
		team.Basis = e.check.Basis
	}
	// Freeze the canonical toolset profile by session role so prompt caches
	// remain byte-stable across turns regardless of runtime budget/peer flips.
	switch {
	case r.Phase == "review":
		team.ToolProfile = "verify_review"
	case r.Phase == "revision":
		team.ToolProfile = "verify_revision"
	case r.ParentID != "" && r.AnalysisOnly:
		team.ToolProfile = "worker_readonly"
	case r.ParentID != "":
		team.ToolProfile = "worker_rw"
	default:
		team.ToolProfile = "coordinator"
	}
	team.CanDelegate = r.Phase == "" && team.Remaining > 0 && r.Depth < maxDepth && len(team.Members) > 0 && s.stopLossReasonLocked(r) == ""
	for _, p := range s.live {
		if reachablePeer(e, p) {
			team.Peers = append(team.Peers, fmt.Sprintf("%s (%s)", p.run.Alias, p.run.ID))
		}
	}
	slices.Sort(team.Peers)
	hasOtherMember := slices.ContainsFunc(members, func(m model.Member) bool { return !sameProfile(m, e.member) })
	hasFailedChild := slices.ContainsFunc(r.Children, func(id string) bool { return failed(s.runs[id]) })
	priorBatch := s.priorBatchLocked(r)
	team.MinimalTools = true
	team.HasWorkDir = rm.WorkDir != "" && rm.WorkDir == r.ProjectDir
	team.CanVerify = r.Phase == "review" || (r.Phase == "" && rm.TeamMode != "off" && rm.CopyBase == "" && hasOtherMember)
	team.CanRetry = r.Phase == "" && rm.TeamMode != "off" && rm.CopyBase == "" && (hasFailedChild || priorBatch != nil)
	team.CanHandoff = r.Phase == "" && rm.CopyBase == "" && hasOtherMember
	team.HasPeers = len(team.Peers) > 0 || r.ParentID != "" || len(r.Children) > 0 || (team.CanDelegate && hasOtherMember)
	team.HasTasks = team.CanDelegate || team.Continue || r.ParentID != "" || len(r.Children) > 0 || len(team.Peers) > 0 || priorBatch != nil
	team.HasCheckpoint = r.Phase != "" || r.ParentID != "" || r.Step > 1 || len(r.Children) > 0 || hasOtherMember
	return team
}

// AgentTool is the local bridge used by a child CLI/MCP server. A grant only
// authorizes the current call of a single member. The client never selects
// the caller, parent, room, filesystem permissions, or execution engine.
func (s *Service) AgentTool(grant, name string, raw json.RawMessage) (string, error) {
	if len(grant) != 48 {
		return "", ErrDenied
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.live {
		if subtle.ConstantTimeCompare([]byte(e.grant), []byte(grant)) == 1 {
			return s.invokeLocked(e.run.ID, e.run.MessageID, name, raw)
		}
	}
	return "", ErrDenied
}

func decodeArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || len(raw) > 512<<10 {
		return ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return ErrInvalid
	}
	return nil
}

func (s *Service) invokeLocked(runID, stepID, name string, raw json.RawMessage) (string, error) {
	e := s.live[runID]
	if e == nil || e.sealed || e.stopping || e.interrupt || e.cancel == nil || e.ctx.Err() != nil || e.run.Status != model.RunRunning || e.run.MessageID != stepID {
		return "", ErrFinished
	}
	if e.progress != nil {
		e.progress()
	}
	r := e.run
	var args any
	if err := decodeArgs(raw, &args); err != nil {
		return "", err
	}
	canonical, _ := json.Marshal(args)
	key := name + string(canonical)
	if receipt, ok := e.calls[key]; ok && name != "tomo_terminal" && name != "tomo_tasks" {
		if len(receipt) > 512 {
			return `{"deduplicated":true,"note":"identical tool call already returned earlier in this turn"}`, nil
		}
		return receipt, nil
	}
	if e.transfer != nil || e.claim != "" {
		return "", fmt.Errorf("%w: handoff pending, end this turn", ErrFinished)
	}
	if r.Question != "" {
		return "", fmt.Errorf("%w: already waiting for user input", ErrInvalid)
	}
	rm := s.rooms[r.RoomID]
	root := s.runs[r.RootID]
	var result any
	if e.report != nil {
		return "", fmt.Errorf("%w: review submitted, end turn", ErrFinished)
	}
	if name == "tomo_files" {
		var fileArgs struct {
			Action     string `json:"action"`
			Path       string `json:"path"`
			Query      string `json:"query"`
			Line       int    `json:"line"`
			Limit      int    `json:"limit"`
			ArtifactID string `json:"artifact_id"`
		}
		if err := decodeArgs(raw, &fileArgs); err != nil {
			return "", err
		}
		if fileArgs.ArtifactID != "" {
			if fileArgs.Action != "read" || fileArgs.Line < 0 || fileArgs.Limit < 0 {
				return "", ErrInvalid
			}
			// Verify workspace authorization has not been revoked before reading artifact.
			if r.ProjectDir != "" && rm.WorkDir != r.ProjectDir {
				return "", ErrDenied
			}
			return s.artifacts.Read(fileArgs.ArtifactID, r.RootID, r.ProjectDir, fileArgs.Line, fileArgs.Limit)
		}
		if r.Phase == "review" && (e.check == nil || e.check.Basis != "source") || rm.WorkDir == "" || rm.WorkDir != r.ProjectDir {
			return "", ErrDenied
		}
		// Never hold the room service lock while traversing a source tree.
		grant, ctx, goal := e.grant, e.ctx, r.Goal
		workDir, projectDir, rootID, roomID := rm.WorkDir, r.ProjectDir, r.RootID, r.RoomID
		danger := rm.DangerMode && rm.CopyBase == ""
		s.mu.Unlock()
		data, err := inspectSource(ctx, workDir, danger, goal, raw)
		s.mu.Lock()
		if s.live[runID] != e || e.grant != grant || e.run.MessageID != stepID || e.stopping || e.interrupt || e.sealed || ctx.Err() != nil {
			return "", ErrFinished
		}
		curRoom, ok := s.rooms[r.RoomID]
		if !ok || curRoom.WorkDir == "" || curRoom.WorkDir != workDir || curRoom.WorkDir != projectDir || (danger && !(curRoom.DangerMode && curRoom.CopyBase == "")) {
			return "", ErrDenied
		}
		if err == nil && len(data) > artifactInlineThreshold && s.artifacts != nil {
			stub, _, stored := s.artifacts.Put(rootID, roomID, projectDir, "tomo_files", data, false)
			if stored {
				return stub, nil
			}
		}
		return data, err
	}
	if r.Phase != "" && name == "tomo_tasks" {
		if params, ok := args.(map[string]any); !ok || params["action"] != "update" {
			return "", ErrDenied
		}
		return s.taskToolLocked(r, raw)
	}
	if r.Phase != "" && name != "tomo_checkpoint" && !(r.Phase == "review" && name == "tomo_verify") && !(r.Phase == "revision" && (name == "tomo_terminal" || name == "tomo_ask_user")) {
		return "", ErrDenied
	}
	switch name {
	case "tomo_verify":
		receipt, err := s.verifyLocked(e, raw)
		if err != nil {
			return "", err
		}
		result = receipt
	case "tomo_retry":
		receipt, err := s.retryLocked(e, raw)
		if err != nil {
			return "", err
		}
		result = receipt
	case "tomo_handoff":
		receipt, err := s.handoffLocked(e, raw)
		if err != nil {
			return "", err
		}
		result = receipt
	case "tomo_checkpoint":
		saved, err := saveProgress(e, raw)
		if err != nil {
			return "", err
		}
		s.refreshLocked(e, r.Checkpoint.Summary)
		result = saved
	case "tomo_tasks":
		return s.taskToolLocked(r, raw)
	case "tomo_terminal":
		if !e.terminalAllowed || !s.canUseTerminalLocked(r) {
			return "", ErrDenied
		}
		out, err := s.agentTerminalLocked(e, raw)
		if err == nil && len(out) > artifactInlineThreshold && s.artifacts != nil {
			stub, _, stored := s.artifacts.Put(r.RootID, r.RoomID, r.ProjectDir, "tomo_terminal", out, true)
			if stored {
				return stub, nil
			}
		}
		return out, err
	case "tomo_delegate":
		if rm.TeamMode == "off" {
			return "", ErrDenied
		}
		var input struct {
			model.Plan
			AutoResume *bool `json:"auto_resume,omitempty"`
			Synthesize *bool `json:"synthesize,omitempty"`
		}
		if err := decodeArgs(raw, &input); err != nil {
			return "", err
		}
		// Tool adapters can omit fields. Never treat an omission as permission
		// to copy recent messages. Normalize before replay detection so that
		// explicit empty and omitted have the same identity.
		for i := range input.Tasks {
			task := &input.Tasks[i]
			task.Context = cmp.Or(task.Context, "empty")
		}
		// A provider may replay tool calls after interruption under a fresh
		// grant. Reuse the accepted batch even when its title or view changed.
		batchKey := assignmentKey(input.Tasks)
		if accepted := e.waveCalls[batchKey]; len(accepted) > 0 && validPlanShape(input.Plan) {
			data, _ := json.Marshal(map[string]any{"tasks": accepted, "reused": true, "remaining": root.Budget - root.Used, "auto_resume": r.AutoResume, "next": "These assignments already exist. End this turn, or use tomo_send for updates."})
			return string(data), nil
		}
		jobs, err := s.prepareLocked(rm, input.Plan, e)
		if err != nil {
			return "", err
		}
		switch {
		case input.Synthesize != nil:
			r.AutoResume = *input.Synthesize
			e.autoResumeExplicit = true
		case input.AutoResume != nil:
			r.AutoResume = *input.AutoResume
			e.autoResumeExplicit = true
		case strings.TrimSpace(input.Continue) != "":
			r.AutoResume = true
			e.autoResumeExplicit = true
		default:
			// Routine pure read-only batches with no dependency/review graph
			// skip the extra lead-model synthesis turn by default unless a
			// child fails or needs host verification.
			routineReadOnly := len(input.Tasks) > 0
			for _, task := range input.Tasks {
				if !task.ReadOnly || len(task.After) > 0 || task.Review || task.Draft {
					routineReadOnly = false
					break
				}
			}
			if preset(root.BudgetProfile).name != "daily" && r.ParentID == "" && !e.autoResumeExplicit {
				r.AutoResume = true
			} else if routineReadOnly && len(e.wave) == 0 {
				r.AutoResume = false
				e.autoResumeExplicit = false
			} else if !routineReadOnly && !e.autoResumeExplicit {
				r.AutoResume = true
			}
		}
		tasks := s.dispatchLocked(e, input.Plan, jobs)
		next := "End this turn. Tomo will return the results to you."
		if !r.AutoResume {
			next = "End this turn. Tomo will post host-adjudicated structured receipts directly without another model turn."
		}
		result = map[string]any{"tasks": tasks, "remaining": root.Budget - root.Used, "auto_resume": r.AutoResume, "synthesize": r.AutoResume, "next": next}
	case "tomo_send":
		var args struct {
			To      string `json:"to"`
			Steer   bool   `json:"steer,omitempty"`
			Wait    bool   `json:"wait,omitempty"`
			Message string `json:"message"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return "", err
		}
		args.To, args.Message = strings.TrimSpace(args.To), strings.TrimSpace(args.Message)
		if args.To == "" || args.Message == "" || utf8.RuneCountInString(args.Message) > 8000 {
			return "", ErrInvalid
		}
		to := args.To
		if to == "parent" {
			to = r.ParentID
		}
		// An exact run ID always wins over any colliding profile alias.
		dest := s.live[to]
		if dest == nil && args.To != "parent" {
			for _, p := range s.live {
				if !reachablePeer(e, p) || !strings.EqualFold(p.run.Alias, strings.TrimPrefix(to, "@")) {
					continue
				}
				if dest != nil {
					return "", fmt.Errorf("%w: ambiguous recipient, use tomo_tasks list and pick the run ID by parent_id", ErrInvalid)
				}
				dest = p
			}
		}
		if !reachablePeer(e, dest) {
			return "", fmt.Errorf("%w: no active recipient in this task tree", ErrDenied)
		}
		if args.Steer && (!s.ownsTaskLocked(r, dest.run) || dest.run.Question != "") {
			return "", ErrDenied
		}
		if args.Wait {
			if args.Steer {
				return "", ErrInvalid
			}
			if err := s.validatePeerWaitLocked(e, dest); err != nil {
				return "", err
			}
		}
		replyTo := s.peerReplyLocked(e, dest)
		if replyTo == "" && s.stopLossReasonLocked(root) != "" {
			return "", ErrStopLoss
		}
		if replyTo == "" && (root.Used >= root.Budget || len(dest.notes) >= maxFeedback) {
			return "", ErrLimit
		}
		if replyTo == "" {
			root.Used++
		}
		msg := model.Message{ID: newID("msg"), RoomID: dest.run.RoomID, RunID: dest.run.ID, AuthorKind: "relay",
			AuthorName: r.Alias, AvatarColor: e.member.AvatarColor, AvatarGlyph: e.member.AvatarGlyph, SourceRoomID: r.RoomID, SourceRunID: r.ID,
			PeerQuestion: args.Wait, InReplyTo: replyTo, SourceMessageID: r.MessageID, Content: args.Message, Delivery: "queued", Status: model.StatusDone, CreatedAt: time.Now()}
		if replyTo != "" && s.ownsTaskLocked(r, dest.run) {
			msg.AnsweredBy = r.Alias
			msg.MachineAnswered = true
		}
		receipt := map[string]string{"sent_to": dest.run.ID, "message_id": msg.ID}
		if args.Wait {
			label := dest.run.Alias
			if s.ownsTaskLocked(r, dest.run) {
				label += " · " + dest.run.Title
			}
			r.AwaitingPeer, r.AwaitingMessage, r.PeerLabel = dest.run.ID, msg.ID, truncateRunes(label, 50)
			receipt["next"] = "End this turn. Tomo will resume you with the peer's explicit reply or a notice that their work ended."
			s.refreshLocked(e, "")
		}
		if replyTo != "" {
			if ask := s.messageLocked(r.RoomID, replyTo); ask != nil {
				ask.ReplyMessageID = msg.ID
				s.emitMessageLocked(*ask)
			}
			clearPeerWait(dest.run)
		}
		milestone(r, "sent", dest.run.Alias)
		milestone(dest.run, "received", r.Alias)
		s.refreshLocked(e, "")
		s.appendLocked(msg)
		s.interjectLocked(dest, msg, args.Steer)
		if replyTo != "" && dest.run.Status == model.RunBlocked {
			s.advanceLocked(dest)
		}
		result = receipt
	case "tomo_ask_user":
		var args struct {
			Question string `json:"question"`
			Scope    string `json:"scope,omitempty"`
		}
		if err := decodeArgs(raw, &args); err != nil {
			return "", err
		}
		q := strings.TrimSpace(args.Question)
		scope := cmp.Or(strings.TrimSpace(args.Scope), "decision")
		if q == "" || utf8.RuneCountInString(q) > 4000 || (scope != "decision" && scope != "technical" && scope != "approval") {
			return "", ErrInvalid
		}
		// Routine technical questions from a child worker are routed to the live
		// parent coordinator first (with machine-answered tagging, never granting
		// user authorization). Human decisions and high-risk approvals always go
		// directly to the user.
		if scope == "technical" && r.ParentID != "" && r.Phase == "" && r.AwaitingPeer == "" {
			if parent := s.live[r.ParentID]; parent != nil && !parent.stopping && parent.run.Phase == "" && parent.run.Question == "" && parent.run.ApprovalCount == 0 {
				askMsg := model.Message{
					ID: newID("msg"), RoomID: parent.run.RoomID, RunID: parent.run.ID, AuthorKind: "relay",
					AuthorName: r.Alias, AvatarColor: e.member.AvatarColor, AvatarGlyph: e.member.AvatarGlyph,
					SourceRoomID: r.RoomID, SourceRunID: r.ID, PeerQuestion: true,
					SourceMessageID: r.MessageID, Content: "[子任务技术提问，如不涉及用户授权或高危操作请直接代答] " + q,
					Delivery: "queued", Status: model.StatusDone, CreatedAt: time.Now(),
				}
				r.AwaitingPeer, r.AwaitingMessage, r.PeerLabel = parent.run.ID, askMsg.ID, truncateRunes(parent.run.Alias+" (主控代答)", 50)
				milestone(r, "sent", parent.run.Alias)
				milestone(parent.run, "received", r.Alias)
				s.refreshLocked(e, "")
				s.appendLocked(askMsg)
				s.interjectLocked(parent, askMsg, true)
				result = map[string]any{"routed_to": parent.run.ID, "scope": "technical", "message_id": askMsg.ID, "next": "Routed to your coordinator for a technical answer (machine-tagged, never user authorization). Yield now."}
				break
			}
		}
		r.Question = q
		s.refreshLocked(e, q)
		result = map[string]string{"scope": scope, "next": "End this turn now. Tomo will resume you with the human's answer. Do not guess."}
	default:
		return "", ErrDenied
	}
	if name == "tomo_send" || name == "tomo_ask_user" {
		e.interacted = true
	}
	data, _ := json.Marshal(result)
	e.calls[key] = string(data)
	s.saveLocked()
	return string(data), nil
}

func (s *Service) SetAutoResume(id string, enabled bool) (model.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.live[id]
	if e == nil {
		return model.Run{}, ErrFinished
	}
	e.run.AutoResume = enabled
	e.autoResumeExplicit = true
	s.refreshLocked(e, "")
	s.saveLocked()
	return cloneRun(e.run), nil
}

// Aggregate returns the human-readable result with links to the originating
// assignments without exposing intermediate model reasoning.
func (s *Service) Aggregate(id string) (string, error) {
	s.mu.RLock()
	var checkIDs []string
	if r := s.runs[id]; r != nil {
		checkIDs = append(checkIDs, id)
		checkIDs = append(checkIDs, r.Children...)
	}
	s.mu.RUnlock()
	s.refreshFreshness(checkIDs...)
	s.mu.RLock()
	defer s.mu.RUnlock()
	r := s.runs[id]
	if r == nil {
		return "", ErrRunNotFound
	}
	return cmp.Or(r.Result, r.Error, s.resultsLocked(r.Children)), nil
}
