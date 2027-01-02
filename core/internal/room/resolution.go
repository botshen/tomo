package room

import "tomo.dev/core/internal/model"

const (
	recovering = "recovering"
	recovered  = "recovered"
)

// A run is an immutable attempt. Only an explicit retry or continuation
// can resolve it. Never infer success from a later message in the room.
// Build the index for one read under the service lock, never in storage.
type repairIndex struct {
	runs    map[string]*model.Run
	resumed map[string][]*model.Run
	memo    map[string]string
	counts  map[string]outcomeCounts
}

func (s *Service) repairsLocked() *repairIndex {
	return &repairIndex{runs: s.runs, memo: make(map[string]string)}
}

func (idx *repairIndex) resumes() map[string][]*model.Run {
	if idx.resumed == nil {
		idx.resumed = map[string][]*model.Run{}
		for _, r := range idx.runs {
			if r != nil && r.ResumedFrom != "" {
				idx.resumed[r.ResumedFrom] = append(idx.resumed[r.ResumedFrom], r)
			}
		}
	}
	return idx.resumed
}

func unresolvedReview(r *model.Run) bool {
	return r.Verdict == "blocked" || r.Verdict == "revise" && r.NextPhaseID == ""
}

// Empty means an attempt is still unresolved. The in-progress case has
// its own value: it must never be shown as a successful repair.
func (idx *repairIndex) attempt(r *model.Run) string {
	if r == nil {
		return ""
	}
	if result, ok := idx.memo[r.ID]; ok {
		return result
	}
	idx.memo[r.ID] = "" // malformed/cyclic historical link
	result := idx.evaluate(r)
	idx.memo[r.ID] = result
	return result
}

func (idx *repairIndex) evaluate(r *model.Run) string {
	if !r.Status.Terminal() {
		return recovering
	}
	if r.Status == model.RunCancelled || unresolvedReview(r) {
		return ""
	}
	for _, j := range r.Jobs {
		if j.Status != "done" || j.ExitCode != 0 {
			return ""
		}
	}
	if failed(r) {
		if next := idx.runs[r.ReplacedBy]; next != nil && next.RetryOf == r.ID {
			return idx.attempt(next)
		}
		// A resume of a finished summary alone cannot clear failed
		// assignments. The source and its successor must be linked.
		if len(r.Children) == 0 {
			state := ""
			for _, next := range idx.resumes()[r.ID] {
				if next.RoomID != r.RoomID || next.ParentID != "" {
					continue
				}
				switch idx.attempt(next) {
				case recovered:
					return recovered
				case recovering:
					state = recovering
				}
			}
			return state
		}
		if r.Status != model.RunInterrupted || r.Unanswered != "" || r.ApprovalCount != 0 {
			return ""
		}
	}
	state := recovered
	rejoined := false
	for _, id := range r.Children {
		child := idx.runs[id]
		if child == nil || child.ParentID != r.ID {
			return ""
		}
		switch idx.attempt(child) {
		case "":
			return ""
		case recovering:
			state = recovering
		}
		if !failed(r) || !failed(child) {
			continue
		}
		// A service shutdown can interrupt both a branch and the
		// original join. Resolve the join only when the replacement
		// actually returns to a new caller in the same conversation.
		next := idx.runs[child.ReplacedBy]
		if next == nil || next.RetryOf != child.ID {
			return ""
		}
		caller := idx.runs[next.ParentID]
		if caller == nil || caller.RoomID != r.RoomID || caller.ID == r.ID {
			return ""
		}
		switch idx.attempt(caller) {
		case "":
			return ""
		case recovering:
			state = recovering
		}
		rejoined = true
	}
	if failed(r) && !rejoined {
		return ""
	}
	return state
}

func (idx *repairIndex) resolution(r *model.Run) string {
	if !failed(r) {
		return ""
	}
	return idx.attempt(r)
}

func (idx *repairIndex) badges(r *model.Run) (string, int) {
	if r.Status.Terminal() && r.ID == r.RootID && (len(r.Children) > 0 || len(r.Jobs) > 0) {
		n, state := idx.summarize(r, idx.groups()[r.ID])
		return state, n.failures
	}
	return idx.resolution(r), 0
}

func (idx *repairIndex) snapshot(r *model.Run) model.Run {
	out := cloneRun(r)
	out.Resolution, out.Failures = idx.badges(r)
	if out.Status.Terminal() {
		out.HostOutcome = adjudicateOutcome(r, idx)
	}
	return out
}

// Publish only the derived badges when a recovery starts or ends. Don't
// bump recency, replace a conversation preview, or send the new report
// to a different conversation. Rebuild on load, including legacy records.
func (s *Service) syncRepairsLocked() {
	idx := s.repairsLocked()
	for id, room := range s.rooms {
		if run := s.runs[room.LastRunID]; run != nil && run.RoomID == id {
			if state := idx.resolution(run); state != room.Resolution {
				room.Resolution = state
				s.rooms[id] = room
				s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: id, Room: ptr(cloneRoom(room))})
			}
		}
	}
	for roomID, msgs := range s.messages {
		for i := range msgs {
			m := &msgs[i]
			if m.AuthorKind != "subthread" || m.RunID == "" {
				continue
			}
			r := s.runs[m.RunID]
			if r == nil || r.RoomID != m.SubthreadID || r.CallerRoomID != roomID {
				continue
			}
			state := idx.resolution(r)
			if state == "" && failed(r) && r.ReplacedBy != "" {
				state = "unresolved"
			}
			if state != m.TaskResolution {
				m.TaskResolution = state
				s.emitMessageLocked(*m)
			}
		}
	}
}
