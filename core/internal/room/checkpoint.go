package room

import (
	"context"
	"slices"

	"tomo.dev/core/internal/model"
)

// A waiting checkpoint contains just enough information to continue after the
// next human message. No process handles, provider credentials, or tool grants.
type checkpoint struct {
	Check *verification `json:"check,omitempty"`
	// Preserve the old permission ceiling, never an executable capability.
	// Restoration intersects it with the current project policy.
	TerminalAllowed bool                        `json:"terminal_allowed,omitempty"`
	TerminalAsk     bool                        `json:"terminal_ask,omitempty"`
	WaveCalls       map[string][]model.Dispatch `json:"wave_calls,omitempty"`
	JobStart        int                         `json:"job_start,omitempty"`
	Wave            []string                    `json:"wave,omitempty"`
	Notes           []string                    `json:"notes,omitempty"`
	Follow          string                      `json:"follow,omitempty"`
	ReviewPending   bool                        `json:"review_pending,omitempty"`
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
		cp := checkpoint{Check: e.check, TerminalAllowed: e.terminalAllowed, TerminalAsk: e.terminalAsk, JobStart: e.jobStart, Wave: e.wave, WaveCalls: e.waveCalls, Follow: e.follow, ReviewPending: e.reviewPending}
		for _, m := range e.notes {
			cp.Notes = append(cp.Notes, m.ID)
		}
		out[id] = cp
	}
	return out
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
			e := &execution{run: r, check: cp.Check, jobStart: cp.JobStart, member: member, ctx: context.Background(), wave: cp.Wave, waveCalls: cp.WaveCalls, follow: cp.Follow, reviewPending: cp.ReviewPending}
			e.terminalAllowed = cp.TerminalAllowed && rm.SharedTools && s.canUseTerminalLocked(r)
			e.terminalAsk = cp.TerminalAsk || s.terminalAsk[r.RoomID]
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
