package room

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tomo.dev/core/internal/model"
)

type pendingVerification struct {
	FromID string       `json:"from_id"`
	Flow   verification `json:"flow"`
}

// A waiting checkpoint contains just enough information to continue after the
// next human message. No process handles, provider credentials, or tool grants.
type checkpoint struct {
	Check *verification `json:"check,omitempty"`
	// Preserve the old permission ceiling, never an executable capability.
	// Restoration intersects it with the current project policy.
	TerminalAllowed    bool                        `json:"terminal_allowed,omitempty"`
	TerminalAsk        bool                        `json:"terminal_ask,omitempty"`
	FrozenTerminal     bool                        `json:"frozen_terminal,omitempty"`
	AutoResumeExplicit bool                        `json:"auto_resume_explicit,omitempty"`
	WaveCalls          map[string][]model.Dispatch `json:"wave_calls,omitempty"`
	JobStart           int                         `json:"job_start,omitempty"`
	Wave               []string                    `json:"wave,omitempty"`
	Notes              []string                    `json:"notes,omitempty"`
	Follow             string                      `json:"follow,omitempty"`
	ReviewPending      bool                        `json:"review_pending,omitempty"`
	PendingPhases      []pendingVerification       `json:"pending_phases,omitempty"`
	Summarizing        bool                        `json:"summarizing,omitempty"`
	LastBatch          string                      `json:"last_batch,omitempty"`
	HistoryAfter       string                      `json:"history_after,omitempty"`
	RevokedDir         string                      `json:"revoked_dir,omitempty"`
}

func (s *Service) checkpointsLocked() map[string]checkpoint {
	var out map[string]checkpoint
	for id, e := range s.live {
		if e.stopping || e.cancel != nil || e.pendingJobs() > 0 {
			continue
		}
		if out == nil {
			out = make(map[string]checkpoint)
		}
		cp := checkpoint{
			Check: e.check, TerminalAllowed: e.terminalAllowed, TerminalAsk: e.terminalAsk,
			FrozenTerminal:     e.frozenTerminal,
			AutoResumeExplicit: e.autoResumeExplicit, JobStart: e.jobStart, Wave: e.wave,
			WaveCalls: e.waveCalls, Follow: e.follow, ReviewPending: e.reviewPending,
			PendingPhases: slices.Clone(e.pendingPhases), Summarizing: e.summarizing,
			LastBatch: e.lastBatch, HistoryAfter: e.historyAfter, RevokedDir: e.revokedDir,
		}
		for _, m := range e.notes {
			cp.Notes = append(cp.Notes, m.ID)
		}
		out[id] = cp
	}
	return out
}

// redactRevokedDir replaces raw, cleaned, and symlink-resolved forms of a
// revoked workspace path so handoff/resume prompts never leak revoked paths.
func redactRevokedDir(text, revokedDir string) string {
	if revokedDir == "" || text == "" {
		return text
	}
	variants := []string{revokedDir}
	if cleaned := filepath.Clean(revokedDir); cleaned != "" && !slices.Contains(variants, cleaned) {
		variants = append(variants, cleaned)
	}
	if resolved, err := filepath.EvalSymlinks(revokedDir); err == nil && resolved != "" && !slices.Contains(variants, resolved) {
		variants = append(variants, resolved)
	}
	slices.SortFunc(variants, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	out := text
	for _, v := range variants {
		out = strings.ReplaceAll(out, v, "[已撤权工作区]")
	}
	return out
}

// deterministicCheckpointLocked builds a zero-LLM-cost, store-derived handoff
// packet directly from persisted room/run/approval state, filtering out any
// revoked workspace directories and never exposing private reasoning.
func (s *Service) deterministicCheckpointLocked(r *model.Run, handoffNote string) (string, []string) {
	rm := s.rooms[r.RoomID]
	revokedDir := ""
	if r.ProjectDir != "" && r.ProjectDir != rm.WorkDir {
		revokedDir = r.ProjectDir
	}
	redact := func(text string) string {
		return redactRevokedDir(text, revokedDir)
	}
	var b strings.Builder
	b.WriteString("[确定性状态快照 · 零模型摘要交接]\n")
	if note := strings.TrimSpace(handoffNote); note != "" {
		fmt.Fprintf(&b, "交接说明（仅供参考）：%s\n", redact(note))
	}
	if revokedDir != "" {
		b.WriteString("权限变更：原工作区已撤权或切换，涉及原目录的内容已脱敏过滤。\n")
	}
	if c := r.Checkpoint; c != nil {
		fmt.Fprintf(&b, "最近公开进度：%s\n", redact(c.Summary))
		if c.Next != "" {
			fmt.Fprintf(&b, "未完成事项：%s\n", redact(c.Next))
		}
	}
	if q := cmp.Or(r.Question, r.Unanswered); q != "" {
		fmt.Fprintf(&b, "待决问题：%s\n", redact(q))
	}
	// Pending approvals owned by this run (titles/IDs only, never raw commands).
	var pendingApprovals []string
	for _, a := range s.approvals {
		if a.RunID == r.ID {
			pendingApprovals = append(pendingApprovals, fmt.Sprintf("%s (%s)", redact(a.Title), a.ID))
		}
	}
	slices.Sort(pendingApprovals)
	if len(pendingApprovals) > 0 {
		fmt.Fprintf(&b, "待批决策：%s\n", strings.Join(pendingApprovals, "、"))
	}
	// Active and completed children, filtered by current workspace authorization.
	if len(r.Children) > 0 {
		var allowedChildren []string
		var activeLines []string
		for _, cid := range r.Children {
			child := s.runs[cid]
			if child == nil {
				continue
			}
			childRoom := s.rooms[child.RoomID]
			if child.ProjectDir != "" && child.ProjectDir != rm.WorkDir && !childRoom.CopyReady {
				continue
			}
			if !child.Status.Terminal() {
				activeLines = append(activeLines, fmt.Sprintf("- %s · %s · %s · %s", child.Alias, child.ID, child.Status, redact(child.Title)))
			} else {
				allowedChildren = append(allowedChildren, cid)
			}
		}
		if len(activeLines) > 0 {
			b.WriteString("活跃子任务（请勿重复派发）：\n" + strings.Join(activeLines, "\n") + "\n")
		}
		if len(allowedChildren) > 0 {
			b.WriteString("已完成子任务，完成项不要重做：" + redact(truncateRunes(s.resultsLocked(allowedChildren), 8000)) + "\n")
		}
	}
	if len(r.Jobs) > 0 {
		b.WriteString(redact(jobResults(r.Jobs)))
	}
	if r.ExternalAction {
		b.WriteString("之前的引擎已报告工具操作，结果可能不完整。先核对现场，不得重复执行。\n")
	}
	// Include last public output when resuming a terminal run (live runs carry
	// pendingAnswer directly in continueLocked), unless the workspace was revoked.
	if m := s.messageLocked(r.RoomID, r.MessageID); r.Status.Terminal() && m != nil && m.AuthorKind == "bot" {
		if text := strings.TrimSpace(m.Content); text != "" && text != r.Result {
			if revokedDir != "" {
				b.WriteString("此前在已撤权工作区的公开回复已省略。\n")
			} else {
				fmt.Fprintf(&b, "此前尚未完成的公开回复（仅作参考）：%s\n", redact(truncateRunes(text, 2400)))
			}
		}
	}
	var updates strings.Builder
	referenced := s.writeUpdatesLocked(&updates, r)
	if updates.Len() > 0 {
		b.WriteString(redact(updates.String()) + "\n")
	}
	return redact(b.String()), referenced
}

// Reattach only complete, quiescent trees with at least one pending question.
// A partially running tree is marked interrupted as a unit; restarting tomod
// never launches a model, reruns a command, or replays a tool call.
func (s *Service) restoreWaitersLocked(waiters map[string]checkpoint) {
	if len(waiters) == 0 {
		return
	}
	groups := map[string][]*model.Run{}
	for _, r := range s.runs {
		if r != nil && !r.Status.Terminal() {
			groups[r.RootID] = append(groups[r.RootID], r)
		}
	}
	for rootID, group := range groups {
		root := s.runs[rootID]
		if root == nil || root.RootID != rootID || root.ParentID != "" || root.Status.Terminal() {
			continue
		}
		pending := make(map[string]*execution, len(group))
		hasQuestion := false
		for _, r := range group {
			cp, ok := waiters[r.ID]
			if !ok || r.ApprovalCount > 0 || len(cp.Wave) > maxBudget || len(cp.Notes) > maxFeedback+2 || cp.JobStart < 0 || cp.JobStart > len(r.Jobs) || slices.ContainsFunc(r.Jobs, func(j model.TerminalJob) bool { return j.Status == "running" }) {
				break
			}
			rm, ok := s.rooms[r.RoomID]
			if !ok {
				break
			}
			member, err := pickMember(rm.Members, r.MemberID)
			if err != nil {
				break
			}
			validPending := true
			for _, pv := range cp.PendingPhases {
				prev := s.runs[pv.FromID]
				if pv.FromID == "" || !slices.Contains(cp.Wave, pv.FromID) || prev == nil || prev.ParentID != r.ID || !prev.Status.Terminal() || prev.NextPhaseID != "" || s.runs[pv.Flow.Subject] == nil {
					validPending = false
					break
				}
			}
			if !validPending {
				break
			}
			var activeTime time.Duration
			if r.ParentID == "" && r.ElapsedMS > 0 {
				activeTime = time.Duration(r.ElapsedMS) * time.Millisecond
			}
			e := &execution{
				run: r, check: cp.Check, jobStart: cp.JobStart, member: member, ctx: context.Background(),
				wave: cp.Wave, waveCalls: cp.WaveCalls, follow: cp.Follow, reviewPending: cp.ReviewPending,
				autoResumeExplicit: cp.AutoResumeExplicit, activeTime: activeTime,
				pendingPhases: slices.Clone(cp.PendingPhases), summarizing: cp.Summarizing,
				lastBatch: cp.LastBatch, historyAfter: cp.HistoryAfter, revokedDir: cp.RevokedDir,
			}
			e.terminalAllowed = cp.TerminalAllowed && rm.SharedTools && s.canUseTerminalLocked(r)
			e.terminalAsk = cp.TerminalAsk || s.terminalAsk[r.RoomID]
			e.frozenTerminal = cp.FrozenTerminal && !r.AnalysisOnly && r.Phase != "review"
			for _, mid := range cp.Notes {
				m := s.messageLocked(r.RoomID, mid)
				if m == nil || m.AuthorKind != "user" && m.AuthorKind != "relay" && !(m.AuthorKind == "system" && m.InReplyTo != "") {
					break
				}
				e.notes = append(e.notes, *m)
			}
			if len(e.notes) != len(cp.Notes) {
				break
			}
			if m := s.messageLocked(r.RoomID, r.MessageID); m != nil && m.Status == model.StatusDone {
				e.pendingAnswer = m.Content
			}
			if r.Status == model.RunInput && r.Question != "" && !e.hasUserReply() {
				hasQuestion = true
			} else if r.Status != model.RunChildren && r.Status != model.RunBlocked {
				break
			}
			pending[r.ID] = e
		}
		if !hasQuestion || len(pending) != len(group) || !s.validWaitersLocked(pending) {
			continue
		}
		for id, e := range pending {
			s.live[id] = e
			s.active[e.run.RoomID]++
		}
	}
	for _, e := range s.live {
		s.refreshLocked(e, "")
	}
}

// Verify the wait graph terminates in user prompts. Broken links or cycles
// in a stale snapshot must not permanently lock a room.
func (s *Service) validWaitersLocked(pending map[string]*execution) bool {
	visited := map[string]uint8{}
	var check func(string) bool
	check = func(id string) bool {
		if visited[id] != 0 {
			return visited[id] == 2
		}
		visited[id] = 1
		e := pending[id]
		if e == nil {
			return false
		}
		r := e.run
		if r.ParentID != "" {
			parent := pending[r.ParentID]
			if parent == nil || !slices.Contains(parent.wave, id) || r.Depth != parent.run.Depth+1 {
				return false
			}
		} else if r.ID != r.RootID {
			return false
		}
		childPending, depPending := false, false
		for _, childID := range e.wave {
			c := s.runs[childID]
			if c == nil || c.ParentID != id {
				return false
			}
			if !c.Status.Terminal() {
				if !check(childID) {
					return false
				}
				childPending = true
			}
		}
		if r.AwaitingPeer != "" {
			peer := pending[r.AwaitingPeer]
			if !reachablePeer(e, peer) || !check(r.AwaitingPeer) {
				return false
			}
			ask := s.messageLocked(peer.run.RoomID, r.AwaitingMessage)
			if ask == nil || !ask.PeerQuestion || ask.SourceRunID != r.ID || ask.RunID != peer.run.ID {
				return false
			}
			depPending = true
		}
		if e.reviewPending || r.Step == 0 {
			for _, peerID := range r.Dependencies {
				peer := s.runs[peerID]
				if peer == nil || peer.ParentID != r.ParentID {
					return false
				}
				if !peer.Status.Terminal() {
					if !check(peerID) {
						return false
					}
					depPending = true
				}
			}
		}
		if r.Status == model.RunBlocked && !depPending || r.Status == model.RunChildren && !childPending {
			return false
		}
		visited[id] = 2
		return true
	}
	for id := range pending {
		if !check(id) {
			return false
		}
	}
	return true
}
