package room

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
)

// Only a failed, read-only model step may be replayed without a human or
// caller. Never reissue tools or jobs, or treat a refusal as a transient error.
func (s *Service) recoverStepLocked(e *execution, reason string) bool {
	r := e.run
	r.Issue = diagnosis(reason)
	milestone(r, "failed_step", r.Issue)
	if !r.AnalysisOnly || r.ExternalAction || e.interacted || r.Recoveries > 0 || r.RetryOf != "" || e.ctx.Err() != nil || e.interrupt || e.stopping ||
		len(r.Jobs)+len(r.Children) > 0 || r.AwaitingPeer != "" || r.Question != "" || r.Unanswered != "" || r.Phase != "" || e.claim != "" || e.transfer != nil {
		return false
	}
	if !slices.Contains([]string{"transport", "timeout", "empty", "missing", "capacity"}, r.Issue) {
		return false
	}
	root := s.runs[r.RootID]
	if root.Used >= root.Budget {
		return false
	}
	if r.Fallback != "" {
		m, err := s.transferMemberLocked(e, r.Fallback)
		if err != nil || s.memberBusyLocked(r.RoomID, m.ID) {
			return false
		}
		e.transfer = &transfer{to: m, message: "前一位成员暂时无法完成。只读接手，核对已有工作并补齐缺失的结果。"}
	} else if r.Issue == "missing" || r.Issue == "capacity" {
		return false
	}
	root.Used++
	r.Recoveries++
	milestone(r, "retry", r.Issue)
	r.Issue = ""
	if e.transfer != nil {
		s.switchMemberLocked(e)
	} else {
		s.continueLocked(e, "上次只读分析暂时中断。保留已有进度，只补未完成项。"+s.recoveryContextLocked(r))
	}
	return true
}

func failed(r *model.Run) bool {
	return r != nil && (r.Status == model.RunError || r.Status == model.RunInterrupted)
}

func (s *Service) ownBatchLocked(caller, prior *model.Run) bool {
	return prior != nil && caller.ParentID == "" && prior.ParentID == "" && prior.RoomID == caller.RoomID &&
		prior.MemberID == caller.MemberID && prior.Status.Terminal() && prior.CreatedAt.Before(caller.CreatedAt)
}

func (s *Service) priorBatchLocked(caller *model.Run) *model.Run {
	var latest *model.Run
	for _, old := range s.runs {
		if s.ownBatchLocked(caller, old) && (len(old.Children) > 0 || failed(old)) && (latest == nil || latest.CreatedAt.Before(old.CreatedAt)) {
			latest = old
		}
	}
	return latest
}

// Recheck authorization for each attempt. A human decision or a project
// boundary on one branch must not be interpreted as a transient failure.
func (s *Service) retryBarrierLocked(room model.Room, old *model.Run) string {
	prev, ok := s.rooms[old.RoomID]
	switch {
	case !ok || old.RoomID != room.ID && (prev.ParentID != room.ID || prev.WorkDir != room.WorkDir || !prev.Delegated || prev.TeamMode == "off") ||
		prev.CopyBase != "" || old.ProjectDir != "" && old.ProjectDir != room.WorkDir:
		return "项目或授权范围已变更"
	case old.Phase != "":
		return "需重新独立复核"
	case old.Issue == "permission" || old.Issue == "auth":
		return "请先处理权限或登录问题"
	case old.Unanswered != "" || old.ApprovalCount > 0:
		return "等待用户决定"
	case slices.ContainsFunc(old.Jobs, func(j model.TerminalJob) bool {
		return j.Status == "declined" || j.Status == "waiting_approval" || j.Status == "interrupted" || j.Status == "running" || j.Status == "cancelled"
	}):
		return "需先核实命令状态"
	}
	return ""
}

// A failed batch may include both a safe branch and a blocked subgraph.
// Compute a closed set before dispatch, independent of the original ordering.
func (s *Service) recoverableLocked(room model.Room, targets []*model.Run) ([]*model.Run, map[string]bool, []string) {
	keys := make(map[string]bool, len(targets))
	var held []string
	for _, old := range targets {
		if reason := s.retryBarrierLocked(room, old); reason != "" {
			held = append(held, old.ID+" "+reason)
			continue
		}
		keys[old.ID] = true
	}
	for {
		before := len(keys)
		for _, old := range targets {
			if !keys[old.ID] {
				continue
			}
			for _, dep := range old.Dependencies {
				pr := s.runs[dep]
				if pr == nil || pr.ParentID != old.ParentID || !keys[dep] && pr.Status != model.RunDone {
					delete(keys, old.ID)
					held = append(held, old.ID+" 前置任务未完成")
					break
				}
			}
		}
		if len(keys) == before {
			break
		}
	}
	return slices.DeleteFunc(targets, func(r *model.Run) bool { return !keys[r.ID] }), keys, held
}

// An explicit retry is a new, traceable attempt under the current caller.
// The original result and all successful siblings remain immutable. Restore
// only the missing part of the requested wave, with the old dependency edges.
func (s *Service) retryLocked(e *execution, raw json.RawMessage) (any, error) {
	var in struct {
		RunID   string `json:"run_id"`
		Member  string `json:"member"`
		Message string `json:"message"`
	}
	if err := decodeArgs(raw, &in); err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(in.Message) > 2000 {
		return nil, ErrInvalid
	}
	caller := e.run
	room := s.rooms[caller.RoomID]
	if room.TeamMode == "off" || room.CopyBase != "" || caller.Phase != "" {
		return nil, ErrDenied
	}
	from := s.runs[in.RunID]
	if in.RunID == "" || in.RunID == "last" {
		from = s.priorBatchLocked(caller)
	}
	if from == nil {
		return nil, ErrRunNotFound
	}
	group := s.ownBatchLocked(caller, from)
	if !group && from.ParentID != caller.ID && !s.ownBatchLocked(caller, s.runs[from.ParentID]) {
		return nil, ErrDenied
	}
	if from.ReplacedBy != "" {
		return nil, fmt.Errorf("%w: already retried as %s", ErrFinished, from.ReplacedBy)
	}
	repairs := s.repairsLocked()
	if repairs.resolution(from) != "" {
		return nil, fmt.Errorf("%w: already resumed", ErrFinished)
	}
	var targets []*model.Run
	if group {
		for _, id := range from.Children {
			if prior := s.runs[id]; failed(prior) && prior.ReplacedBy == "" && repairs.resolution(prior) == "" {
				targets = append(targets, prior)
			}
		}
	}
	if len(targets) == 0 && len(from.Children) == 0 && failed(from) {
		targets = []*model.Run{from}
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("%w: nothing failed; use tomo_tasks results", ErrFinished)
	}
	targets, keys, held := s.recoverableLocked(room, targets)
	if len(targets) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrDenied, strings.Join(held, ", "))
	}
	if len(targets) > maxBatch {
		return nil, ErrLimit
	}
	plan := model.Plan{Continue: "根据本次恢复的结果继续原目标。不要重复已经成功的分工。"}
	if len(held) > 0 {
		plan.Continue += "\n以下任务没有恢复，必须说明未解决项，不能代为决定或绕过限制：" + truncateRunes(strings.Join(held, "，"), 480)
	}
	original := from
	if !group {
		original = s.runs[from.ParentID]
	}
	if original != nil && original.ID != caller.ID {
		var kept []string
		for _, id := range original.Children {
			if done := s.runs[id]; done != nil && done.Status == model.RunDone {
				kept = append(kept, id)
			}
		}
		plan.Continue += "\n原目标：" + truncateRunes(original.Goal, 900) + "\n沿用的成功结果：" + truncateRunes(s.resultsLocked(kept), 2400)
	}
	for _, old := range targets {
		prev := s.rooms[old.RoomID]
		m, err := pickMember(prev.Members, old.MemberID)
		if err != nil {
			return nil, err
		}
		member := in.Member
		if member == "" {
			for _, a := range s.scopedTeamLocked(room, e) {
				if sameProfile(a, m) {
					member = a.ID
					break
				}
			}
			if member == "" {
				return nil, ErrDenied
			}
		}
		prompt := old.Goal
		if in.Message != "" {
			prompt += "\n恢复要求：" + in.Message
		}
		spec := model.Assignment{Key: old.ID, Member: member, Title: old.Title, ReadOnly: true, Context: "empty"}
		// Keep a private, idle assignment in one conversation when the
		// exact same profile resumes. Never merge into later or linked work.
		if prev.ID != room.ID && prev.ParentID == room.ID && prev.LastRunID == old.ID && s.active[prev.ID] == 0 && len(prev.Members) == 1 && (old.Fresh || old.RetryOf != "") {
			chosen, err := pickMember(s.scopedTeamLocked(room, e), member)
			if err == nil && sameProfile(chosen, m) {
				spec.RoomID = prev.ID
			}
		}
		for _, dep := range old.Dependencies {
			if keys[dep] {
				spec.After = append(spec.After, dep)
			} else if pr := s.runs[dep]; pr != nil && pr.ParentID == old.ParentID && pr.Status == model.RunDone {
				prompt += "\n沿用的前置结果：" + truncateRunes(pr.Result, 2400)
			}
		}
		spec.Prompt = prompt
		plan.Tasks = append(plan.Tasks, spec)
	}
	jobs, err := s.prepareLocked(room, plan, e)
	if err != nil {
		return nil, err
	}
	for i, old := range targets {
		jobs[i].retryOf = old.ID
		if old.Fresh && old.RoomID != room.ID {
			jobs[i].refs = slices.Clone(s.references[old.RoomID])
		}
	}
	tasks := s.dispatchLocked(e, plan, jobs)
	return map[string]any{"tasks": tasks, "skipped": held, "next": "Only unfinished work is being recovered. Yield now. Prior successes are kept. Report any skipped work as unresolved."}, nil
}

func (s *Service) failedHintLocked(ids []string) string {
	var hints []string
	for _, id := range ids {
		r := s.runs[id]
		if !failed(r) || r.ReplacedBy != "" || s.retryBarrierLocked(s.rooms[r.CallerRoomID], r) != "" {
			continue
		}
		hints = append(hints, fmt.Sprintf("%s (%s)", r.ID, cmp.Or(r.Issue, "unknown")))
	}
	if len(hints) == 0 {
		return ""
	}
	return "\n未完成项：" + strings.Join(hints, ", ") + "。仅在确有帮助时用 tomo_retry 恢复可安全补查的只读分工。不要绕过拒绝、重跑命令或重做成功项，明确说明未验证的部分。"
}
