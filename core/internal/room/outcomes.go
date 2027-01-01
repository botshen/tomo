package room

import (
	"cmp"
	"slices"
	"time"

	"tomo.dev/core/internal/model"
)

// Outcomes groups nested work by root, including failures that the caller
// handled and summarized successfully. A declined command is a user decision.
func (s *Service) Outcomes(roomID string, issues bool, limit int) ([]model.Outcome, error) {
	if limit < 0 || limit > 100 {
		return nil, ErrInvalid
	}
	if limit == 0 {
		limit = 30
	}
	s.mu.RLock()
	if _, ok := s.rooms[roomID]; roomID != "" && !ok {
		s.mu.RUnlock()
		return nil, ErrRoomNotFound
	}
	repairs := s.repairsLocked()
	groups := repairs.groups()
	result := make([]model.Outcome, 0, min(len(groups), limit))
	for id, n := range groups {
		r := s.runs[id]
		if roomID != "" && r.RoomID != roomID {
			continue
		}
		n, resolution := repairs.summarize(r, n)
		if issues && n.failures == 0 {
			continue
		}
		finished := r.UpdatedAt
		if r.FinishedAt != nil {
			finished = *r.FinishedAt
		}
		// Keep a bounded top-N under the lock. Slice the preview only for
		// selected rows after releasing it, even for very large model results.
		i, _ := slices.BinarySearchFunc(result, finished, func(x model.Outcome, when time.Time) int {
			if cmp := when.Compare(x.FinishedAt); cmp != 0 {
				return cmp
			}
			return cmp.Compare(x.ID, id)
		})
		if i >= limit {
			continue
		}
		if len(result) == limit {
			result = result[:limit-1]
		}
		row := model.Outcome{
			ID: id, RoomID: r.RoomID, MessageID: r.MessageID, MemberID: r.MemberID, Alias: r.Alias,
			Title: r.Title, Status: r.Status, FinishedAt: finished, Preview: cmp.Or(r.Error, r.Result, r.Unanswered),
			Tasks: n.tasks, Jobs: n.jobs, Failures: n.failures, Declined: n.declined,
		}
		row.Recovered, row.Recovering = n.repaired, n.pending
		row.Resolution = resolution
		result = slices.Insert(result, i, row)
	}
	s.mu.RUnlock()
	for i := range result {
		result[i].Preview = truncateRunes(result[i].Preview, 360)
	}
	return result, nil
}

type outcomeCounts struct{ tasks, jobs, failures, declined, repaired, pending int }

// One aggregation per read. Task history and the recent results filter must
// agree about a successful caller whose children or commands failed.
func (idx *repairIndex) groups() map[string]outcomeCounts {
	if idx.counts != nil {
		return idx.counts
	}
	groups := make(map[string]outcomeCounts)
	for _, r := range idx.runs {
		if r == nil || !r.Status.Terminal() {
			continue
		}
		root := idx.runs[r.RootID]
		if root == nil || !root.Status.Terminal() {
			continue
		}
		n := groups[r.RootID]
		if r.ID != r.RootID {
			n.tasks++
		}
		if failed(r) || unresolvedReview(r) {
			// Don't count an interrupted join as another failed task when
			// its failed branches are already counted below.
			container := r.ID == r.RootID && r.Status == model.RunInterrupted && r.Unanswered == "" && r.ApprovalCount == 0 &&
				slices.ContainsFunc(r.Children, func(id string) bool { return failed(idx.runs[id]) })
			if !container {
				switch idx.resolution(r) {
				case recovered:
					n.repaired++
				case recovering:
					n.pending++
				default:
					n.failures++
				}
			}
		}
		for _, job := range r.Jobs {
			n.jobs++
			switch {
			case job.Status == "error" || job.Status == "interrupted" || (job.Status == "done" && job.ExitCode != 0):
				n.failures++
			case job.Status == "declined":
				n.declined++
			}
		}
		groups[r.RootID] = n
	}

	idx.counts = groups
	return groups
}

func (idx *repairIndex) summarize(r *model.Run, n outcomeCounts) (outcomeCounts, string) {
	state := idx.resolution(r)
	if failed(r) && state == "" && n.failures == 0 {
		n.failures++
	}
	if n.failures > 0 || r.Status == model.RunCancelled {
		return n, ""
	}
	if state == recovering || n.pending > 0 {
		return n, recovering
	}
	if state == recovered || n.repaired > 0 {
		return n, recovered
	}
	return n, ""
}
