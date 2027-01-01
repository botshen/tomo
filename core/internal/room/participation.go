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
	Returned    bool            `json:"returned"`
	Issue       string          `json:"issue,omitempty"`
	Prior       string          `json:"prior_member,omitempty"`
	Recoveries  int             `json:"recoveries,omitempty"`
	RetryOf     string          `json:"retry_of,omitempty"`
	ReplacedBy  string          `json:"replaced_by,omitempty"`
	RepliesFrom []string        `json:"replies_from,omitempty"`
	Incomplete  bool            `json:"incomplete,omitempty"`
}

func (s *Service) participationLocked(ids []string) []participation {
	receipts := make([]participation, 0, len(ids))
	repairs := s.repairsLocked()
	for _, id := range ids {
		r := s.runs[id]
		if r == nil {
			receipts = append(receipts, participation{RunID: id, Member: id, Issue: "unknown"})
			continue
		}
		// Count work, not attempts. Only collapse a validated replacement
		// in this exact scope, never a later unrelated chat or private run.
		if r.ReplacedBy != "" && slices.Contains(ids, r.ReplacedBy) {
			if next := s.runs[r.ReplacedBy]; next != nil && next.RetryOf == id {
				continue
			}
		}
		item := participation{RunID: id, Member: r.Alias, Status: r.Status, Issue: r.Issue,
			Prior: r.PriorAlias, Recoveries: r.Recoveries, RetryOf: r.RetryOf, ReplacedBy: r.ReplacedBy,
			Returned: r.Status == model.RunDone && strings.TrimSpace(r.Result) != ""}
		if old := s.runs[r.RetryOf]; old != nil && old.ReplacedBy == id && old.Alias != r.Alias && item.Prior == "" {
			item.Prior = old.Alias
		}
		item.Incomplete = item.Returned && repairs.attempt(r) != recovered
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
	for _, p := range batch {
		name := p.Member
		if p.Prior != "" {
			name += "（接手 " + p.Prior + "）"
		} else if p.Returned && (p.RetryOf != "" || p.Recoveries != 0) {
			name += "（恢复后）"
		}
		if p.Returned {
			if p.Incomplete {
				name += "（有未核实项）"
			}
			returned = append(returned, name)
		} else {
			missing = append(missing, name+"（"+p.missingReason()+"）")
		}
		for _, who := range p.RepliesFrom {
			exchanges = append(exchanges, who+" → "+p.Member)
		}
	}
	fmt.Fprintf(out, "\n[协作回执 · 收到 %d/%d 份结果]", len(returned), len(batch))
	if len(returned) != 0 {
		out.WriteString("\n已返回：" + strings.Join(returned, "、"))
	}
	if len(missing) != 0 {
		out.WriteString("\n未返回：" + strings.Join(missing, "、") + "。请说明缺口，不得代为给出意见。")
	}
	if len(exchanges) != 0 {
		out.WriteString("\n已送达的同伴答复：" + strings.Join(exchanges, "、"))
	}
	out.WriteString("\n独立结果不代表互相讨论或达成共识。仅根据实际答复归属观点。\n")
}
