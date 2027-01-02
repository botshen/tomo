package room

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

// Only this ephemeral part of a run owns process handles or credentials.
// All transitions (including the last-child join) happen under Service.mu.
// Network I/O and provider callbacks always run outside the lock.
type execution struct {
	activeSince        time.Time
	activeTime         time.Duration
	lastBatch          string
	pendingPhases      []pendingVerification
	summarizing        bool
	historyAfter       string
	revokedDir         string
	stream             streamBuffer
	check              *verification
	report             *verifyRequest
	transfer           *transfer
	claim              string
	reported           model.RunStatus
	reportedStep       int
	run                *model.Run
	member             model.Member
	ctx                context.Context
	cancel             context.CancelFunc
	unwatch            func() bool
	stopping           bool
	interrupt          bool
	steering           chan runtime.Steering
	progress           func()
	grant              string
	sealed             bool
	interacted         bool
	terminalAllowed    bool
	terminalAsk        bool
	frozenTerminal     bool
	copyAllowed        bool
	wave               []string
	waveCalls          map[string][]model.Dispatch // repeat protection until this batch returns
	jobCalls           map[commandKey]int          // exec receipts, in memory only
	protectedJobs      int                         // command outcomes inherited by a handoff or interrupted step
	jobStart           int                         // first terminal job not yet delivered to the model
	sources            []model.Reference
	files              []model.Attachment
	notes              []model.Message
	admitted           []model.Message // updates in this turn, until prompt submission is known
	backoff            bool
	readyNotes         int // prefix to attach to the next available step
	restartedNotes     int // of that prefix, updates which ended an active step
	follow             string
	reviewPending      bool
	autoResumeExplicit bool
	pendingAnswer      string
	contextPackID      string
	// Only a targeted human reply submitted after the question can answer it.
	answered bool
	calls    map[string]string
}

func (s *Service) emitMessageLocked(m model.Message) {
	s.markRoomDirtyLocked(m.RoomID)
	s.broadcastLocked(model.StreamEvent{Type: "message_upsert", RoomID: m.RoomID, Message: ptr(cloneMessage(m))})
}

func (s *Service) appendLocked(m model.Message) {
	if m.AuthorKind == "user" {
		s.addressLocked(m)
		s.countObservationLocked(m)
	}
	s.messages[m.RoomID] = append(s.messages[m.RoomID], m)
	s.markRoomDirtyLocked(m.RoomID)
	s.emitMessageLocked(m)
}

func (s *Service) messageLocked(roomID, id string) *model.Message {
	ms := s.messages[roomID]
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i].ID == id {
			return &ms[i]
		}
	}
	return nil
}

func (s *Service) refreshLocked(e *execution, preview string) {
	r := e.run
	rm := s.rooms[r.RoomID]
	r.UpdatedAt = time.Now()
	s.updateClockLocked(r.RootID, r.UpdatedAt)
	if r.Status != model.RunInput && r.ApprovalCount == 0 {
		r.WaitingSince = nil
	} else if r.WaitingSince == nil {
		since := r.UpdatedAt
		r.WaitingSince = &since
	}
	rm.UpdatedAt = r.UpdatedAt
	rm.LastRunID = r.ID
	if rm.FollowRunID == r.ID || rm.Temporary && r.ParentID != "" {
		rm.FollowMemberID, rm.FollowRunID = r.MemberID, r.ID
	}
	rm.Resolution = ""
	if preview != "" {
		rm.LastPreview = truncateRunes(preview, 100)
	}
	r.Pending = len(e.notes)
	r.Remaining = e.pendingJobs()
	for _, id := range e.wave {
		if s.live[id] != nil {
			r.Remaining++
		}
	}
	r.JobCount = len(r.Jobs) - e.jobStart
	r.Total = len(e.wave) + r.JobCount
	trackStatus(e)
	if r.Status == model.RunQueued && e.backoff {
		// A queued correction or peer question is an event, not a reconnect.
		r.Activity = "retry"
	}
	rm.ActiveRuns = nil
	rm.Status = "done"
	if s.roomErrors[rm.ID] {
		rm.Status = "error"
	} else if r.Status == model.RunCancelled {
		rm.Status = "cancelled"
	}
	for _, item := range s.live {
		if item.run.RoomID != rm.ID {
			continue
		}
		rm.ActiveRuns = append(rm.ActiveRuns, item.run.RunSummary)
		if rm.Status != "waiting_input" && rm.Status != "waiting_approval" {
			if item.run.ApprovalCount > 0 {
				rm.Status = "waiting_approval"
				continue
			}
			if item.run.Status == model.RunInput {
				rm.Status = "waiting_input"
			} else if item.run.Status == model.RunChildren && rm.Status != "working" {
				rm.Status = "waiting_children"
			} else if item.run.Status == model.RunBlocked && rm.Status != "working" {
				rm.Status = "waiting_dependencies"
			} else {
				rm.Status = "working"
			}
		}
	}
	slices.SortFunc(rm.ActiveRuns, func(a, b model.RunSummary) int { return strings.Compare(a.ID, b.ID) })
	s.rooms[rm.ID] = rm
	s.markRunDirtyLocked(r.ID)
	s.markRunDirtyLocked(r.RootID)
	s.markRoomDirtyLocked(rm.ID)
	s.syncParentSubthreadCardLocked(rm, rm.Status, truncateRunes(preview, 140))
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: rm.ID, Room: ptr(cloneRoom(rm))})
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Service) newRunLocked(ctx context.Context, rm model.Room, m model.Member, goal, title, inputID string, parent *execution) *execution {
	now := time.Now()
	id := newID("run")
	r := &model.Run{RunSummary: model.RunSummary{
		ID: id, RootID: id, RoomID: rm.ID, MemberID: m.ID, Alias: m.Alias, Title: truncateRunes(title, 100),
		Status: model.RunQueued, AutoResume: true,
	}, ProjectDir: rm.WorkDir, Goal: goal, InputID: inputID, CreatedAt: now, UpdatedAt: now, Budget: rm.HandoffBudget}
	shared := rm.SharedTools
	if parent != nil {
		source := s.rooms[parent.run.RoomID]
		shared = shared && source.SharedTools && source.WorkDir == rm.WorkDir && !parent.run.AnalysisOnly
	}
	r.AnalysisOnly = (parent != nil || rm.Delegated) && !shared && !s.copyAllowedLocked(rm, m)
	if parent != nil && parent.run.AnalysisOnly {
		r.AnalysisOnly = true
	}
	r.BudgetProfile = rm.BudgetProfile
	if parent != nil {
		r.BudgetProfile = parent.run.BudgetProfile
	}
	p := preset(r.BudgetProfile)
	r.BudgetProfile = p.name
	if r.Budget <= 0 {
		r.Budget = p.calls
	}
	if parent == nil {
		r.TokenLimit, r.DurationLimitMS = p.tokens, p.duration.Milliseconds()
		r.CostLimitUSD = s.pricing.Limits[p.name]
	}
	r.Budget = min(maxBudget, r.Budget)
	if parent != nil {
		r.ParentID, r.RootID, r.Depth, r.Budget = parent.run.ID, parent.run.RootID, parent.run.Depth+1, parent.run.Budget
		r.CallerRoomID, r.CallerAlias = parent.run.RoomID, parent.run.Alias
		parent.wave = append(parent.wave, id)
		parent.run.Children = append(parent.run.Children, id)
	}
	if s.active[rm.ID] == 0 {
		s.roomErrors[rm.ID] = false
	}
	s.active[rm.ID]++
	canTerm := s.canUseTerminalLocked(r)
	e := &execution{run: r, member: m, ctx: ctx, terminalAllowed: canTerm, terminalAsk: s.terminalAsk[rm.ID], frozenTerminal: canTerm, copyAllowed: s.copyAllowedLocked(rm, m)}
	s.runs[id], s.live[id] = r, e
	s.markRunDirtyLocked(id)
	if parent != nil {
		s.markRunDirtyLocked(parent.run.ID)
	}
	if ctx.Done() != nil {
		e.unwatch = context.AfterFunc(ctx, func() { _, _ = s.Stop(id) })
	}
	return e
}

// SendMessage retains the original strict admission contract for legacy clients.
// Submit also accepts explicit 'queue' and 'steer' modes for busy conversations.
func (s *Service) SendMessage(ctx context.Context, id, text, target string) (model.Message, []model.Message, error) {
	return s.Submit(ctx, id, text, target, "", "")
}

func (s *Service) Submit(ctx context.Context, id, text, target, mode, runID string) (model.Message, []model.Message, error) {
	return s.submit(ctx, id, text, target, mode, runID, nil, nil)
}

// Reply ties a human response to one question, even if multiple windows are
// open and the agent has already moved on to its next question.
func (s *Service) Reply(ctx context.Context, runID string, step int, text string) (model.Message, []model.Message, error) {
	return s.submit(ctx, "", text, "", "steer", runID, &step, nil)
}

func (s *Service) submit(ctx context.Context, id, text, target, mode, runID string, questionStep *int, files []model.Attachment) (model.Message, []model.Message, error) {
	text = strings.TrimSpace(text)
	if text == "" && len(files) == 0 || utf8.RuneCountInString(text) > maxPrompt || (mode != "" && mode != "queue" && mode != "steer") {
		return model.Message{}, nil, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return model.Message{}, nil, context.Canceled
	}
	if questionStep != nil {
		e := s.live[runID]
		if e == nil || e.run.Status != model.RunInput || e.run.Step != *questionStep || e.hasUserReply() {
			return model.Message{}, nil, ErrQuestionChanged
		}
		id = e.run.RoomID
	}
	rm, ok := s.rooms[id]
	if !ok {
		return model.Message{}, nil, ErrRoomNotFound
	}
	if len(rm.Members) == 0 {
		return model.Message{}, nil, ErrMemberNotFound
	}
	if s.active[id] > 0 && mode == "" {
		return model.Message{}, nil, ErrRoomBusy
	}
	var targets []model.Member
	mentions := mentionedTargets(rm, text)
	if runID != "" {
		x := s.live[runID]
		if x == nil || x.run.RoomID != id {
			return model.Message{}, nil, ErrFinished
		}
		targets = []model.Member{x.member}
	} else if len(mentions) > 0 {
		targets = mentions
	} else if target != "" && target != "all" {
		m, err := pickMember(rm.Members, target)
		if err != nil {
			return model.Message{}, nil, err
		}
		targets = []model.Member{m}
	} else {
		targets = fallbackTargets(rm, target == "all")
	}
	busy := map[string]*execution{}
	active := 0
	for _, e := range s.live {
		if e.run.RoomID == id {
			busy[e.member.ID] = e
			active++
			if e.transfer != nil && e.transfer.requester == "" {
				busy[e.transfer.to.ID] = e
			}
		}
	}
	// Exactly one live turn takes priority over a previous addressee.
	if runID == "" && target == "" && active == 1 && len(mentions) == 0 {
		for _, e := range busy {
			targets = []model.Member{e.member}
		}
	}
	// While a member changes, both names temporarily address the same run.
	// An @all update must reach that run only once.
	if len(targets) > 1 {
		seen := map[*execution]bool{}
		targets = slices.DeleteFunc(slices.Clone(targets), func(m model.Member) bool {
			x := busy[m.ID]
			if x == nil {
				return false
			}
			if seen[x] {
				return true
			}
			seen[x] = true
			return false
		})
	}
	if len(targets) == 0 {
		return model.Message{}, nil, fmt.Errorf("%w: @ a member or select a recipient", ErrInvalid)
	}
	for _, m := range targets {
		if x := busy[m.ID]; x != nil {
			// Keep an answer path available even if other updates filled the queue.
			answering := len(targets) == 1 && x.run.Question != "" && !x.answered
			if !x.stopping && (len(x.notes) < maxFeedback || answering) {
				continue
			}
			return model.Message{}, nil, ErrRoomBusy
		}
	}
	user := model.Message{ID: newID("msg"), RoomID: id, AuthorKind: "user", AuthorName: "You", Content: text, Attachments: files, Status: model.StatusDone, CreatedAt: time.Now()}
	if text == "" {
		text = "请查看随消息发送的附件。"
	}
	fresh := map[string]*execution{}
	delivery := map[string]string{}
	for _, member := range targets {
		x := busy[member.ID]
		if x == nil {
			x = s.newRunLocked(ctx, rm, member, text, text, user.ID, nil)
			fresh[member.ID] = x
			delivery[x.run.ID] = "delivered"
		} else {
			user.Delivery = "queued"
			delivery[x.run.ID] = "queued"
		}
		if len(targets) == 1 {
			user.RunID = x.run.ID
		} else {
			user.DeliveryTargets = append(user.DeliveryTargets, model.DeliveryTarget{RunID: x.run.ID, Alias: member.Alias})
		}
	}
	if len(targets) > 1 {
		user.Deliveries = delivery
	}
	s.appendLocked(user)
	bots := make([]model.Message, 0, len(targets))
	for _, member := range targets {
		if x := busy[member.ID]; x != nil {
			if msg := s.interjectLocked(x, user, mode == "steer"); msg.ID != "" {
				bots = append(bots, msg)
			}
		} else {
			e := fresh[member.ID]
			bots = append(bots, s.scheduleLocked(e, text, user.ID))
		}
	}
	s.saveLocked()
	return *s.messageLocked(id, user.ID), bots, nil
}

func (s *Service) scheduleLocked(e *execution, prompt, inputID string, included ...string) model.Message {
	return s.scheduleTurnLocked(e, prompt, inputID, nil, included...)
}
func (s *Service) scheduleTurnLocked(e *execution, prompt, inputID string, resume *runtime.Continuation, included ...string) model.Message {
	r, m := e.run, e.member
	s.cancelCheckLocked(r.RoomID)
	e.stream.reset()
	r.Step++
	if r.Step == 1 && r.RetryOf != "" {
		// Recovery material is system-provided context, separate from the
		// original assignment. Do not nest old prompts with every new attempt.
		if old := s.runs[r.RetryOf]; old != nil {
			prompt = "只读恢复中断或失败的工作。先核对现场，不要重复运行命令或已完成的步骤。已有材料仅作参考。\n原分工：" + prompt + s.recoveryContextLocked(old)
		}
	}
	e.sealed, e.interacted = false, false
	r.Status = model.RunQueued
	r.Question = ""
	e.answered = false
	r.MessageID = newID("msg")
	e.readyNotes = len(e.notes)
	e.restartedNotes = 0
	if e.interrupt {
		e.restartedNotes = e.readyNotes
	}
	e.interrupt = false
	e.calls = make(map[string]string)
	msg := model.Message{ID: r.MessageID, RunID: r.ID, Step: r.Step, RoomID: r.RoomID, AuthorKind: "bot",
		ObserverScope: s.readerKey(m, r.ProjectDir),
		MemberID:      m.ID, AuthorName: m.Alias, AvatarColor: m.AvatarColor, AvatarGlyph: m.AvatarGlyph, IsSteward: m.IsSteward,
		Engine: m.Engine, Model: m.Model, Stage: "正在排队…", Status: model.StatusWaiting, CreatedAt: time.Now()}
	// Snapshot the inputs before adding this turn's placeholder. Parallel
	// placeholders are never a valid high-water mark for a warm conversation.
	repoPolicy := LoadRepoPolicy(s.rooms[r.RoomID].WorkDir)
	history := slices.Clone(s.messages[r.RoomID])
	refs := slices.Clone(s.references[r.RoomID])
	if e.historyAfter != "" {
		if idx := slices.IndexFunc(history, func(m model.Message) bool { return m.ID == e.historyAfter }); idx >= 0 {
			history = slices.Clone(history[idx:])
		} else {
			history = nil
		}
		if e.revokedDir != "" {
			for i := range history {
				history[i].Content = redactRevokedDir(history[i].Content, e.revokedDir)
			}
		}
		refs = nil
		e.contextPackID = ""
	}
	sharedContext := ""
	rmCur := s.rooms[r.RoomID]
	if e.revokedDir == "" && e.contextPackID != "" && s.contextPacks != nil && rmCur.CopyBase == "" && rmCur.WorkDir == r.ProjectDir {
		allowed := make(map[string]bool, len(refs))
		for _, ref := range refs {
			if ref.RoomID != "" && ref.MessageID != "" {
				allowed[ref.RoomID+":"+ref.MessageID] = true
			}
		}
		sharedContext = s.contextPacks.RenderForConsumer(e.contextPackID, r.RootID, r.ProjectDir, e.revokedDir, allowed)
		if sharedContext != "" && strings.Contains(sharedContext, "Tier A inline core") {
			// Remove references already inlined in the shared Tier A block so
			// identical peers do not duplicate the same text twice.
			var remaining []model.Reference
			for _, ref := range refs {
				if !strings.Contains(sharedContext, fmt.Sprintf("[pack %s/%s]", ref.RoomID, ref.MessageID)) {
					remaining = append(remaining, ref)
				}
			}
			refs = remaining
		}
	}
	req := runtime.Request{Room: cloneRoom(rmCur), Member: m, History: history,
		Prompt: prompt, Continuation: resume, InputID: inputID, Included: included, References: refs,
		SharedContext: sharedContext,
		PolicyRules:   repoPolicy.PromptRules(), PolicyMaxRepeatSteps: repoPolicy.MaxRepeatSteps}
	if prev := s.runs[r.FollowsID]; prev != nil && prev.RoomID == r.RoomID && prev.MemberID == m.ID && prev.Status == model.RunDone && prev.ProjectDir == r.ProjectDir {
		req.Following = []string{prev.InputID, prev.MessageID}
	}
	if prior := s.runs[r.RetryOf]; prior != nil && prior.RoomID == r.RoomID && r.Step == 1 {
		// These exact messages are already in the recovery envelope.
		req.Included = append(req.Included, prior.InputID, prior.MessageID)
		req.Included = append(req.Included, prior.CorrectionIDs...)
	}
	req.Room.Delegated = req.Room.Delegated || r.ParentID != "" || r.AnalysisOnly
	req.Room.SharedTools = req.Room.SharedTools && !r.AnalysisOnly
	req.Room.DangerMode = req.Room.DangerMode && !r.AnalysisOnly
	if req.Room.DangerMode {
		req.Room.CodexSandbox, req.Room.CodexWrite = "full", true
	}
	req.WritableCopy = e.copyAllowed && !r.AnalysisOnly && s.copyAllowedLocked(req.Room, m)
	s.bindAttemptLocked(e, &req, msg)
	ctx, cancel := context.WithCancel(e.ctx)
	e.cancel = cancel
	// Reserve immediately when possible, but never wait under Service.mu.
	reserved := false
	if ctx.Err() == nil {
		select {
		case s.slots <- struct{}{}:
			reserved = true
			s.attachNotesLocked(e, &req)
		default:
		}
	}
	s.appendLocked(msg)
	preview := cmp.Or(r.Title, "处理中…")
	if r.Step > 1 {
		preview = "继续处理 · " + preview
	}
	s.refreshLocked(e, preview)
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		s.execute(ctx, req, msg, reserved)
	}()
	return msg
}

// Attempts reuse one visible message, but never reuse a callback capability.
func (s *Service) bindAttemptLocked(e *execution, req *runtime.Request, msg model.Message) {
	ch := make(chan runtime.Steering, maxFeedback)
	e.steering = ch
	req.Steering = ch
	req.OnSteered = func(id string) { s.ackSteer(msg.RunID, msg.ID, id, ch) }
}

func (s *Service) execute(ctx context.Context, req runtime.Request, msg model.Message, reserved bool) {
	if !reserved {
		select {
		case <-ctx.Done():
			s.finishStep(msg, runtime.Result{}, ctx.Err())
			return
		case s.slots <- struct{}{}:
		}
	}
	stepCtx, cancel := context.WithTimeoutCause(ctx, stepLimit, errStepLimit)
	defer cancel()
	for retry := false; ; retry = true {
		attemptCtx, progress, stop := stepContext(stepCtx, s.idleLimit, stepLimit)
		result, err := s.attempt(attemptCtx, &req, msg, progress, retry)
		if cause := context.Cause(attemptCtx); cause != nil {
			err = cause
		}
		stop()
		s.mu.Lock()
		endTrace(s.messageLocked(msg.RoomID, msg.ID), err)
		s.mu.Unlock()
		<-s.slots
		if cause := context.Cause(stepCtx); cause != nil {
			s.finishStep(msg, result, cause)
			return
		}
		var wait time.Duration
		if err != nil {
			wait = s.retryDelay(msg, err)
		}
		if wait == 0 {
			s.finishStep(msg, result, err)
			return
		}
		select {
		case <-stepCtx.Done():
			s.finishStep(msg, runtime.Result{}, context.Cause(stepCtx))
			return
		case <-time.After(wait):
		}
		select {
		case <-stepCtx.Done():
			s.finishStep(msg, runtime.Result{}, context.Cause(stepCtx))
			return
		case s.slots <- struct{}{}:
		}
	}
}

func (s *Service) attempt(ctx context.Context, req *runtime.Request, msg model.Message, progress func(), retry bool) (runtime.Result, error) {
	s.mu.Lock()
	e := s.live[msg.RunID]
	if e == nil || e.run.MessageID != msg.ID || ctx.Err() != nil {
		s.mu.Unlock()
		return runtime.Result{}, context.Canceled
	}
	if retry {
		e.sealed, e.backoff = false, false
		e.readyNotes = len(e.notes)
		s.bindAttemptLocked(e, req, msg)
		for _, note := range e.admitted {
			s.markDeliveryLocked(e.run.ID, note, note.Delivery)
		}
		m := s.messageLocked(msg.RoomID, msg.ID)
		if e.readyNotes != 0 {
			// The empty placeholder predates messages that will be included
			// in this answer. Keep one ID and the same order after reload.
			rows := s.messages[msg.RoomID]
			if i := slices.IndexFunc(rows, func(row model.Message) bool { return row.ID == msg.ID }); i >= 0 && i < len(rows)-1 {
				next := *m
				next.CreatedAt = time.Now()
				copy(rows[i:], rows[i+1:])
				rows[len(rows)-1] = next
				m = &rows[len(rows)-1]
			}
		}
		m.Stage = "正在重新连接…"
		s.emitMessageLocked(*m)
	}
	beginTrace(s.messageLocked(msg.RoomID, msg.ID), e.member)
	e.progress = progress
	e.run.Status = model.RunRunning
	attached := e.readyNotes > 0
	s.attachNotesLocked(e, req)
	req.Attachments, req.OmittedFiles = nil, 0
	files, prior := turnAttachments(req, e.run, s.runs[cmp.Or(e.run.ResumedFrom, e.run.RetryOf)])
	e.files, req.PreviousFiles = files, prior
	e.sources = runtime.DelegationSources(*req)
	req.Team = s.toolsLocked(e)
	sourceReview := e.check != nil && e.check.Phase == "review" && e.check.Basis == "source"
	preview := ""
	if retry {
		preview = "正在重新连接…"
	}
	s.refreshLocked(e, preview)
	if attached {
		s.saveHotLocked()
	}
	s.mu.Unlock()

	if err := s.prepareCopy(ctx, req, msg); err != nil {
		return runtime.Result{}, runtime.SetupError(err)
	}
	if err := s.prepareAttachments(req, files); err != nil {
		return runtime.Result{}, runtime.SetupError(err)
	}
	return s.checkedRun(ctx, *req, msg, sourceReview)
}

func (s *Service) streamChunk(key model.Message, attempt <-chan runtime.Steering, ch runtime.Chunk) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.live[key.RunID]
	if e == nil || e.sealed || e.steering != attempt || e.run.MessageID != key.ID || e.run.Status != model.RunRunning || e.stopping || e.interrupt || e.transfer != nil && e.transfer.requester == "" {
		return
	}
	m := s.messageLocked(key.RoomID, key.ID)
	if m == nil {
		return
	}
	traced := traceChunk(m, ch)
	if ch.ExternalAction && !e.run.ExternalAction {
		e.run.ExternalAction = true
		milestone(e.run, "engine_action", "")
		s.refreshLocked(e, "")
	}
	if e.progress != nil && (ch.ToolDelta || ch.Tool != nil || ch.TextDelta != "" || ch.ThinkingDelta != "" || ch.ProgressDelta != "" ||
		ch.Stage != "" && ch.Stage != m.Stage ||
		ch.Snapshot != nil && (m.Progress != ch.Snapshot.Progress || m.Content != ch.Snapshot.Answer)) {
		e.progress()
		kind := "thinking"
		if ch.TextDelta != "" || ch.Snapshot != nil && ch.Snapshot.Answer != "" {
			kind = "writing"
		} else if ch.ProgressDelta != "" || ch.Stage != "" && !strings.Contains(ch.Stage, "思考") {
			kind = "working"
		}
		s.pulseLocked(e, kind)
	}
	now := s.now()
	s.recordOutputLocked(m, &e.stream, ch, now)
	if e.stream.applyAt(m, ch, now) || traced {
		s.queueStreamLocked(e, m)
	}
}

func (s *Service) finishStep(key model.Message, result runtime.Result, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.live[key.RunID]
	if e == nil || e.run.MessageID != key.ID || e.cancel == nil {
		return
	}
	failure := runtime.Diagnose(err)
	if failure.BeforeWork || e.backoff {
		// Revoke provisional delivery when the turn never started. A safe
		// handoff will attach these notes, otherwise completion cancels them.
		for _, note := range e.admitted {
			s.markDeliveryLocked(e.run.ID, note, "queued")
		}
		e.notes = append(e.admitted, e.notes...)
	} else if err == nil {
		// A prompt assembled locally is not proof that a peer's reply
		// reached the model. Only acknowledge a completed delivery.
		for _, note := range e.admitted {
			if note.AuthorKind == "relay" && note.InReplyTo != "" {
				milestone(e.run, "peer_reply", note.AuthorName)
			}
		}
	}
	e.admitted, e.backoff = nil, false
	e.stream.reset()
	e.cancel()
	e.cancel = nil
	e.progress = nil
	e.grant = ""
	m := s.messageLocked(key.RoomID, key.ID)
	m.Stage = ""
	receiptOnly := false
	m.LiveTPS, m.LiveAtMS = 0, 0
	m.ElapsedMS = result.ElapsedMS
	m.Usage = result.Usage
	if result.CompletionTokens > 0 {
		m.CompletionTokens = result.CompletionTokens
	}
	m.CompletionTokens = m.Usage.OutputCount(m.CompletionTokens)
	m.TPS = model.OutputTPS(m.CompletionTokens, m.ElapsedMS)
	s.updateClockLocked(e.run.RootID, time.Now())
	if root := s.runs[e.run.RootID]; root != nil {
		if result.Usage != nil {
			// Keep provider-owned metering immutable while adding local cost estimates.
			u := *result.Usage
			result.Usage = &u
			m.Usage = result.Usage
		}
		s.recordUsage(root, e.member, result)
		if root != e.run {
			s.recordUsage(e.run, e.member, result)
			e.run.ElapsedMS += result.ElapsedMS
		}
		if reason := s.stopLossReasonLocked(root); reason != "" && !root.BudgetPaused {
			root.BudgetPaused = true
			root.BudgetReason = reason
			milestone(root, "stop_loss", reason)
		}
	}
	switch {
	case e.claim != "":
		text := s.finishClaimLocked(e, e.stopping || err != nil || e.interrupt)
		// Switching an idle worker can append to this same room's message slice.
		m = s.messageLocked(key.RoomID, key.ID)
		if e.stopping || e.interrupt || e.transfer != nil && e.transfer.requester == "" {
			m.Status = model.StatusCancelled
		} else if err != nil {
			m.Status, m.Error = model.StatusError, err.Error()
		} else {
			m.Status, m.Content = model.StatusDone, text
		}
	case e.transfer != nil && e.transfer.requester == "" && !e.stopping:
		m.Status = model.StatusDone
		if strings.TrimSpace(m.Content) == "" {
			m.Content = "已交给 " + e.transfer.to.Alias + " 继续。"
		}
	case e.stopping || e.interrupt || errors.Is(err, context.Canceled):
		m.Status = model.StatusCancelled
		if e.interrupt && !e.stopping {
			m.Stage = "已按补充要求中断"
		} else {
			m.Stage = "已停止"
		}
	case e.run.Phase == "review":
		if e.report != nil && err == nil {
			in := e.report
			e.run.Verdict, e.run.Finding = in.Verdict, in.Summary
			e.run.Evidence = slices.Clone(in.Evidence)
			m.Status, m.Content = model.StatusDone, in.Summary
			milestone(e.run, "verified", in.Verdict)
			if in.Verdict == "blocked" {
				m.Status, m.Error = model.StatusError, in.Summary
				e.run.Issue = "evidence"
			}
		} else {
			problem := "没有收到结构化复核意见和依据，无法确认结果。"
			if err != nil {
				problem = err.Error()
			}
			m.Status, m.Error = model.StatusError, problem
			e.run.Issue = "evidence"
			if failure.Issue != "" && failure.Issue != "unknown" {
				e.run.Issue = failure.Issue
			}
			e.run.Verdict = "blocked"
		}
	case err != nil:
		m.Status, m.Error = model.StatusError, err.Error()
	default:
		m.Status = model.StatusDone
		if q := e.run.Question; q != "" && !strings.Contains(m.Content, q) {
			// The public tool question is authoritative. Avoid appending it to
			// the provider's duplicate "I asked you" receipt.
			if extra := strings.TrimSpace(m.Content); extra != "" {
				m.Progress = strings.TrimSpace(m.Progress + "\n" + extra)
			}
			m.Content = q
		}
		if m.Content == "" && e.run.ApprovalCount > 0 {
			m.Content = "命令已提交，请在协作中心确认。"
		}
		if m.Content == "" && len(e.run.Jobs) > e.jobStart {
			m.Content = "已启动终端任务，将在命令结束后继续。"
		}
		if m.Content == "" && len(e.wave) > 0 {
			m.Content = fmt.Sprintf("已发出 %d 项协作请求。", len(e.wave))
		}
		if m.Content == "" && len(e.calls) > 0 {
			receiptOnly = true
			m.Content = "已发送协作消息。"
		}
		if strings.TrimSpace(m.Content) == "" {
			m.Status, m.Error = model.StatusError, "模型没有返回可用的回复"
		}
	}
	if m.Status == model.StatusError {
		if failure.Issue == "" {
			failure.Issue = diagnosis(m.Error)
		}
		m.TaskIssue = failure.Issue
	}
	s.emitMessageLocked(*m)
	r := e.run
	if e.interrupt {
		e.report = nil
		e.protectedJobs = len(e.run.Jobs)
		// Carry only the provider's public output. A second correction can
		// arrive before the restarted turn has produced any new text.
		e.pendingAnswer = cmp.Or(strings.TrimSpace(m.Progress+"\n"+m.Content), e.pendingAnswer)
	} else if receiptOnly {
		e.pendingAnswer = ""
	} else {
		e.pendingAnswer = m.Content
	}
	switch {
	case e.stopping:
		s.finishStopLocked(e)
	case e.transfer != nil && e.transfer.requester == "":
		s.switchMemberLocked(e)
	case e.interrupt:
		s.continueLocked(e, "执行期间收到了补充消息。前一轮已中断，请核对当前进度，避免重复执行。")
	case r.Phase == "review" && m.Status == model.StatusError && (errors.Is(err, errCitation) || err == nil && e.report == nil) && r.Recoveries == 0 && s.runs[r.RootID].Used < s.runs[r.RootID].Budget && s.stopLossReasonLocked(r) == "":
		s.runs[r.RootID].Used++
		r.Recoveries++
		milestone(r, "retry", "evidence")
		r.Verdict, r.Issue = "", ""
		e.report = nil
		s.continueLocked(e, "上一次复核证据缺失或引用不匹配。请重新核对相对路径、从 1 开始的行号和同一行的连续片段。必须用 tomo_verify 的 report 提交，不确定则用 blocked。")
	case r.Phase == "review" && m.Status == model.StatusError:
		s.completeLocked(e, model.RunError, "", m.Error)
	case m.Status == model.StatusCancelled:
		s.abortLocked(e)
	case m.Status == model.StatusError && len(e.wave) == 0 && len(r.Jobs) == e.jobStart && r.Question == "" && r.AwaitingPeer == "":
		// A queued peer question is not a request to repeat a failed call.
		// Completion cancels undelivered notes and wakes waiting peers.
		if !s.recoverStepLocked(e, failure) {
			s.completeLocked(e, model.RunError, "", m.Error)
		}
	case r.Question != "" && e.answered:
		// A reply may arrive between the tool call and the provider yielding.
		s.continueLocked(e, "请根据用户的答复继续执行。")
	case r.Question != "":
		r.Status = model.RunInput
		s.refreshLocked(e, r.Question)
	default:
		s.advanceLocked(e)
	}
	if r.Status.Terminal() || r.Status == model.RunInput || r.Status == model.RunBlocked || r.Status == model.RunChildren || r.ApprovalCount > 0 || r.BudgetPaused {
		s.saveLocked()
	} else {
		s.saveHotLocked()
	}
}
