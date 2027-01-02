package room

import (
	"fmt"
	"slices"
	"strings"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

// A task ending, sending a question and actually contributing an answer are
// different facts. Keep attribution scoped to the caller's own assignments.
type participation struct {
	RunID       string          `json:"run_id"`
	Member      string          `json:"member"`
	Status      model.RunStatus `json:"status"`
	Outcome     string          `json:"outcome,omitempty"`
	Returned    bool            `json:"returned"`
	Issue       string          `json:"issue,omitempty"`
	Prior       string          `json:"prior_member,omitempty"`
	Recoveries  int             `json:"recoveries,omitempty"`
	RetryOf     string          `json:"retry_of,omitempty"`
	ReplacedBy  string          `json:"replaced_by,omitempty"`
	RepliesFrom []string        `json:"replies_from,omitempty"`
	Incomplete  bool            `json:"incomplete,omitempty"`
}

// Host-adjudicated terminal outcome: model text is only a candidate; the host
// settles done / failed / needs_verification / cancelled from run state, jobs,
// child runs, and proof freshness.
func adjudicateOutcome(r *model.Run, repairs *repairIndex) string {
	if r == nil || !r.Status.Terminal() {
		return ""
	}
	if r.Status == model.RunCancelled {
		return "cancelled"
	}
	if failed(r) {
		if repairs != nil && repairs.attempt(r) == recovered {
			return "done"
		}
		if r.Status == model.RunInterrupted {
			return "needs_verification"
		}
		return "failed"
	}
	if unresolvedReview(r) || r.ProofStale || strings.TrimSpace(r.Result) == "" {
		return "needs_verification"
	}
	if len(r.Jobs) > 0 {
		for _, j := range r.Jobs {
			if j.Status != "done" && j.Status != "error" {
				return "needs_verification"
			}
		}
		// Allow red->green workflows where an earlier failing test/command was
		// followed by a passing verification command; only downgrade when the
		// latest recorded job ended with a non-zero exit.
		last := r.Jobs[len(r.Jobs)-1]
		if last.Status == "error" || last.ExitCode != 0 {
			return "needs_verification"
		}
	}
	// Only downgrade when synthesis was actually skipped (single-step batch)
	// and an unreplaced child did not finish cleanly under host adjudication.
	if !r.AutoResume && r.Step <= 1 && len(r.Children) > 0 && repairs != nil {
		for _, cid := range r.Children {
			child := repairs.runs[cid]
			if child == nil {
				return "needs_verification"
			}
			if child.ReplacedBy != "" && slices.Contains(r.Children, child.ReplacedBy) {
				if next := repairs.runs[child.ReplacedBy]; next != nil && next.RetryOf == cid {
					continue
				}
			}
			if adjudicateOutcome(child, repairs) != "done" {
				return "needs_verification"
			}
		}
	}
	return "done"
}

func (s *Service) participationLocked(ids []string) []participation {
	receipts := make([]participation, 0, len(ids))
	repairs := s.repairsLocked()
	for _, id := range ids {
		r := s.runs[id]
		if r == nil {
			receipts = append(receipts, participation{RunID: id, Member: id, Outcome: "failed", Issue: "unknown"})
			continue
		}
		// Count work, not attempts. Only collapse a validated replacement
		// in this exact scope, never a later unrelated chat or private run.
		if r.ReplacedBy != "" && slices.Contains(ids, r.ReplacedBy) {
			if next := s.runs[r.ReplacedBy]; next != nil && next.RetryOf == id {
				continue
			}
		}
		outcome := adjudicateOutcome(r, repairs)
		item := participation{RunID: id, Member: r.Alias, Status: r.Status, Outcome: outcome, Issue: r.Issue,
			Prior: r.PriorAlias, Recoveries: r.Recoveries, RetryOf: r.RetryOf, ReplacedBy: r.ReplacedBy,
			Returned: r.Status == model.RunDone && strings.TrimSpace(r.Result) != ""}
		if old := s.runs[r.RetryOf]; old != nil && old.ReplacedBy == id && old.Alias != r.Alias && item.Prior == "" {
			item.Prior = old.Alias
		}
		item.Incomplete = item.Returned && outcome != "done"
		for _, event := range r.Events {
			if event.Kind == "peer_reply" && event.Alias == r.Alias && !slices.Contains(item.RepliesFrom, event.Detail) {
				item.RepliesFrom = append(item.RepliesFrom, event.Detail)
			}
		}
		receipts = append(receipts, item)
	}
	return receipts
}

func (p participation) missingReason() string {
	switch {
	case p.Status == model.RunCancelled:
		return "已停止"
	case p.Status == model.RunDone:
		return "无独立结论"
	case p.Status == model.RunInterrupted:
		return "执行中断"
	case p.Status != "" && !p.Status.Terminal():
		return "尚未结束"
	default:
		return runtime.IssueText(p.Issue)
	}
}

func taskProblem(r *model.Run) string {
	// Tomo's own validation errors are useful to the caller. Adapter errors
	// have a specific issue or "provider" and only share a safe category.
	if r.Issue == "review_stopped" || r.Issue == "unknown" && r.Error != "" {
		return truncateRunes(r.Error, 240)
	}
	return runtime.IssueText(r.Issue)
}

func writeParticipation(out *strings.Builder, batch []participation) {
	if len(batch) == 0 {
		return
	}
	var returned, missing, exchanges []string
	var doneCount, verifyCount, failedCount int
	for _, p := range batch {
		switch p.Outcome {
		case "done":
			doneCount++
		case "needs_verification":
			verifyCount++
		case "failed":
			failedCount++
		}
		name := p.Member
		if p.Prior != "" {
			name += "（接手 " + p.Prior + "）"
		} else if p.Returned && (p.RetryOf != "" || p.Recoveries != 0) {
			name += "（恢复后）"
		}
		if p.Returned {
			if p.Outcome == "failed" {
				name += "（宿主裁定失败）"
			} else if p.Incomplete {
				name += "（待核实）"
			}
			returned = append(returned, name)
		} else {
			missing = append(missing, name+"（"+p.missingReason()+"）")
		}
		for _, who := range p.RepliesFrom {
			exchanges = append(exchanges, who+" → "+p.Member)
		}
	}
	fmt.Fprintf(out, "\n[协作回执 · 收到 %d/%d 份结果 | 宿主裁定：完成 %d / 待核实 %d / 失败 %d]", len(returned), len(batch), doneCount, verifyCount, failedCount)
	if len(returned) != 0 {
		out.WriteString("\n已返回：" + strings.Join(returned, "、"))
	}
	if len(missing) != 0 {
		out.WriteString("\n未返回：" + strings.Join(missing, "、") + "。请说明缺口，不得代为给出意见。")
	}
	if len(exchanges) != 0 {
		out.WriteString("\n已送达的同伴答复：" + strings.Join(exchanges, "、"))
	}
	out.WriteString("\n模型自述仅作候选内容，以宿主裁定、证据与命令退出码为准。独立结果不代表互相讨论或达成共识。仅根据实际答复归属观点。\n")
}
