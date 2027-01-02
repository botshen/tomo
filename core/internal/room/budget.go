package room

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

type budgetPreset struct {
	name                  string
	tokens, calls, rounds int
	duration              time.Duration
}

var presets = map[string]budgetPreset{
	"daily":  {"daily", dailyTokenLimit, dailyBudget, 2, time.Duration(dailyDurationLimitMS) * time.Millisecond},
	"coding": {"coding", 15_000_000, 24, 5, 90 * time.Minute},
	"deep":   {"deep", 50_000_000, maxBudget, 10, 4 * time.Hour},
}

func preset(name string) budgetPreset {
	if p, ok := presets[name]; ok {
		return p
	}
	return presets["coding"]
}

// Count the union of active intervals. A waiting parent contributes no time
// of its own. A sibling still working keeps the clock running.
func (s *Service) updateClockLocked(id string, now time.Time) {
	e := s.live[id]
	if e == nil {
		return
	}
	if persisted := time.Duration(e.run.ElapsedMS) * time.Millisecond; persisted > e.activeTime {
		e.activeTime = persisted
	}
	if !e.activeSince.IsZero() {
		e.activeTime += now.Sub(e.activeSince)
		e.activeSince = time.Time{}
	}
	e.run.ElapsedMS = e.activeTime.Milliseconds()
	s.markRunDirtyLocked(id)
	for _, other := range s.live {
		if other.run.RootID != id {
			continue
		}
		if other.run.Status == model.RunRunning || other.pendingJobs() > other.run.ApprovalCount {
			e.activeSince = now
			return
		}
	}
}

func (s *Service) elapsedLocked(root *model.Run, now time.Time) int64 {
	if e := s.live[root.ID]; e != nil && !e.activeSince.IsZero() {
		return (e.activeTime + now.Sub(e.activeSince)).Milliseconds()
	}
	return root.ElapsedMS
}

// Only trust local, endpoint-specific prices, never prices from a project.
type priceBook struct {
	Limits map[string]float64
	Models map[string]struct{ Input, Output, Read, Write *float64 }
}

func loadPrices(dir string) priceBook {
	var p priceBook
	if dir == "" {
		return p
	}
	data, err := os.ReadFile(filepath.Join(dir, "budget-prices.json"))
	if err != nil || json.Unmarshal(data, &p) != nil {
		return priceBook{}
	}
	return p
}
func (s *Service) recordUsage(r *model.Run, m model.Member, result runtime.Result) {
	delta := priceResult(result, m, s.pricing)
	r.InputTokens += delta.InputTokens
	r.OutputTokens += delta.OutputTokens
	r.CacheReadTokens += delta.CacheReadTokens
	r.CacheWriteTokens += delta.CacheWriteTokens
	r.TokensUsed += delta.TotalTokens
	s.markRunDirtyLocked(r.ID)
	if r.RootID != "" && r.RootID != r.ID {
		s.markRunDirtyLocked(r.RootID)
	}
	if delta.Unpriced {
		r.Unpriced = true
		return
	}
	r.EstimatedUSD += delta.EstimatedUSD
	if result.Usage != nil {
		result.Usage.EstimatedUSD = delta.EstimatedUSD
	}
}

func (s *Service) budgetStateLocked(r, root *model.Run) string {
	p := preset(root.BudgetProfile)
	limit, ms := root.TokenLimit, root.DurationLimitMS
	if limit <= 0 {
		limit = p.tokens
	}
	if ms <= 0 {
		ms = p.duration.Milliseconds()
	}
	return FormatStableBudgetState(
		p.name,
		root.Budget-root.Used,
		root.Budget,
		root.TokensUsed,
		limit,
		s.elapsedLocked(root, s.now()),
		ms,
		p.rounds,
		r.Round,
		root.CostLimitUSD,
		root.EstimatedUSD,
		root.Unpriced,
		s.stopLossReasonLocked(root),
	)
}

func (s *Service) resumePendingPhasesLocked(e *execution, p budgetPreset, profileChanged bool) bool {
	if len(e.pendingPhases) == 0 {
		return false
	}
	pending := e.pendingPhases
	e.pendingPhases = nil
	root := s.runs[e.run.RootID]
	if root == nil {
		root = e.run
	}
	dispatched := false
	for i, item := range pending {
		prev := s.runs[item.FromID]
		if prev == nil || prev.NextPhaseID != "" {
			continue
		}
		flow := item.Flow
		if profileChanged {
			maxRev := max(0, p.rounds-1)
			if !flow.ExplicitRevisions {
				flow.Revisions = maxRev
			} else if flow.Revisions > maxRev {
				flow.Revisions = maxRev
			}
			if (flow.Phase == "revision" && flow.Round > flow.Revisions) || (flow.Phase == "review" && flow.Round > flow.Revisions+1) {
				stopReview(prev, fmt.Sprintf("切换至 %s 档后已达复核轮数上限 (%d 轮)，已停止继续复核。", p.name, p.rounds))
				continue
			}
		}
		if s.stopLossReasonLocked(root) != "" || root.Used >= root.Budget {
			e.pendingPhases = append(e.pendingPhases, pending[i:]...)
			break
		}
		next, err := s.sendPhaseLocked(e, flow)
		if err != nil {
			stopReview(prev, "无法恢复复核："+err.Error())
		} else {
			prev.NextPhaseID = next.RunID
			dispatched = true
		}
	}
	return dispatched
}

// Pause at the join barrier, while the completed wave and pending verification
// are still available. No provider slot is held while the user decides.
func (s *Service) pauseBudgetLocked(e *execution) bool {
	r := e.run
	root := s.runs[r.RootID]
	if root == nil {
		root = r
	}
	hasPending := len(e.pendingPhases) > 0
	if (r.ParentID != "" && !hasPending) || (!r.AutoResume && !hasPending) || e.summarizing {
		return false
	}
	why := s.stopLossReasonLocked(root)
	// Joining completed work does not consume a dispatch. Only a pending
	// verification phase needs another credit before the coordinator can resume.
	if why == "" && root.Used >= root.Budget && hasPending {
		why = fmt.Sprintf("派发额度已用完 (%d/%d)", root.Used, root.Budget)
	}
	if r.ParentID == "" && preset(root.BudgetProfile).name != "daily" && len(e.wave) > 0 && !hasPending {
		var batch string
		for _, id := range e.wave {
			child := s.runs[id]
			if child == nil || child.Phase != "" || child.Status != model.RunDone || !child.AnalysisOnly {
				batch = ""
				break
			}
			batch += fmt.Sprintf("%q %q %q\n", child.Alias, child.Goal, child.Result)
		}
		if batch != "" && batch == e.lastBatch && why == "" {
			why = "连续两批只读任务和结果相同，未检测到进展"
		}
		e.lastBatch = batch
	}
	if why == "" {
		if hasPending && s.resumePendingPhasesLocked(e, preset(root.BudgetProfile), true) {
			r.Status = model.RunChildren
			s.refreshLocked(e, "等待协作结果")
			return true
		}
		return false
	}
	if e.hasUserReply() {
		// Deliver queued instructions without granting a new budget or silently discarding a phase.
		for _, pv := range e.pendingPhases {
			if prev := s.runs[pv.FromID]; prev != nil && prev.NextPhaseID == "" {
				stopReview(prev, "收到新指令，已停止待恢复复核。")
			}
		}
		e.pendingPhases = nil
		e.summarizing = true
		r.BudgetPaused, r.BudgetReason = true, why
		if root != r {
			root.BudgetPaused, root.BudgetReason = true, why
		}
		return false
	}
	r.BudgetPaused, r.BudgetChoice, r.BudgetReason = true, newID("budget"), why
	r.Question = "自主协作已暂停 · " + why
	r.Status = model.RunInput
	milestone(r, "stop_loss", why)
	s.refreshLocked(e, r.Question)
	return true
}

// ResolveBudget requires a matching live question. A repeated click from an
// older window cannot grant another window of autonomous work.
func (s *Service) ResolveBudget(id string, step int, choice, action string) (model.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.live[id]
	if s.closing || e == nil || e.stopping || choice == "" || e.run.BudgetChoice != choice || e.run.Step != step || e.run.Status != model.RunInput {
		return model.Run{}, ErrQuestionChanged
	}
	r := e.run
	root := s.runs[r.RootID]
	if root == nil {
		root = r
	}
	if action == "finish" {
		summary := "协作已结束 · " + r.BudgetReason + "。以下为已有结果，未继续执行。\n" + s.resultsLocked(e.wave) + jobResults(r.Jobs[e.jobStart:])
		r.BudgetChoice = ""
		e.pendingPhases = nil
		s.appendLocked(model.Message{ID: newID("msg"), RoomID: r.RoomID, RunID: r.ID, Step: r.Step, AuthorKind: "system", AuthorName: "协作回执", Content: summary, Status: model.StatusDone, CreatedAt: time.Now()})
		s.completeLocked(e, model.RunDone, summary, "")
	} else {
		limits, err := ExtendBudgetLimits(root.TokensUsed, s.elapsedLocked(root, s.now()), root.Used, root.EstimatedUSD, root.CostLimitUSD, action, s.pricing)
		if err != nil {
			return model.Run{}, err
		}
		p := presets[limits.Profile]
		root.BudgetProfile = limits.Profile
		root.TokenLimit = limits.TokenLimit
		root.DurationLimitMS = limits.DurationLimitMS
		root.Budget = limits.Budget
		if limits.HasCostLimit {
			root.CostLimitUSD = limits.CostLimitUSD
		}
		root.BudgetReason, root.BudgetPaused = "", false
		if r != root {
			r.BudgetProfile = p.name
		}
		r.Question, r.BudgetReason, r.BudgetChoice, r.BudgetPaused = "", "", "", false
		e.lastBatch = ""
		milestone(r, "update", "budget")
		s.resumePendingPhasesLocked(e, p, true)
		s.advanceLocked(e)
	}
	s.saveLocked()
	return cloneRun(r), nil
}
