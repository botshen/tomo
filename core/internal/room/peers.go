package room

import (
	"fmt"
	"time"

	"tomo.dev/core/internal/model"
)

// Routing a question grants no right to inspect, interrupt or stop the
// other branch. A review is deliberately isolated, even inside this root.
func reachablePeer(from, to *execution) bool {
	return from != nil && to != nil && from != to && !from.stopping && !to.stopping &&
		from.run.RootID == to.run.RootID && from.run.Phase == "" && to.run.Phase == ""
}

// A caller implicitly joins all its pending assignments. Include those
// edges even while it is running, as well as pending reviews and questions.
func (s *Service) validatePeerWaitLocked(from, to *execution) error {
	if !reachablePeer(from, to) || s.ownsTaskLocked(to.run, from.run) {
		return fmt.Errorf("%w: choose an active peer outside your caller chain; send updates without wait", ErrDenied)
	}
	if from.run.AwaitingPeer != "" {
		return fmt.Errorf("%w: already waiting for a peer", ErrInvalid)
	}
	seen := map[string]bool{}
	var depends func(string) bool
	depends = func(id string) bool {
		if id == from.run.ID {
			return true
		}
		e := s.live[id]
		if e == nil || seen[id] {
			return false
		}
		seen[id] = true
		if e.run.AwaitingPeer != "" && depends(e.run.AwaitingPeer) {
			return true
		}
		for _, child := range e.wave {
			if depends(child) {
				return true
			}
		}
		if e.reviewPending || e.run.Step == 0 {
			for _, dep := range e.run.Dependencies {
				if depends(dep) {
					return true
				}
			}
		}
		return false
	}
	if depends(to.run.ID) {
		return fmt.Errorf("%w: this peer is waiting on your result, send a note without wait", ErrInvalid)
	}
	return nil
}

func clearPeerWait(r *model.Run) {
	r.AwaitingPeer, r.AwaitingMessage, r.PeerLabel = "", "", ""
}

// The receiver must have actually been given the question. A message already
// in flight from a parallel worker is an update, never an answer. A reply is
// part of the original request, even when it spent the last handoff.
func (s *Service) peerReplyLocked(sender, recipient *execution) string {
	r := recipient.run
	if r.AwaitingPeer != sender.run.ID || r.AwaitingMessage == "" {
		return ""
	}
	ask := s.messageLocked(sender.run.RoomID, r.AwaitingMessage)
	if ask == nil || ask.SourceRunID != r.ID || ask.RunID != sender.run.ID || !ask.PeerQuestion ||
		(ask.Delivery != "delivered" && ask.Delivery != "steered" && ask.Delivery != "restarted") {
		return ""
	}
	return ask.ID
}

// Never expose a peer's final report, discussion, or human answer just
// because another worker asked it a question.
func (s *Service) peerFinishedLocked(requester *execution, peer *model.Run) {
	r := requester.run
	note := model.Message{ID: newID("msg"), RoomID: r.RoomID, RunID: r.ID, SourceRoomID: peer.RoomID, SourceRunID: peer.ID,
		AuthorKind: "system", AuthorName: "Tomo", InReplyTo: r.AwaitingMessage, Delivery: "queued", Status: model.StatusDone, CreatedAt: time.Now(),
		Content: fmt.Sprintf("同伴 %s 的任务已结束（%s），没有单独回复。请根据现有资料继续。", peer.Alias, peer.Status)}
	clearPeerWait(r)
	s.appendLocked(note)
	s.interjectLocked(requester, note, false)
}

// Completion can cross a branch boundary. Snapshot only the affected
// waiters: advancing one may synchronously finish a task or its caller.
func (s *Service) notifyPeerWaitersLocked(done *model.Run) {
	var waiting []*execution
	for _, other := range s.live {
		if other.run.RootID == done.RootID && other.run.AwaitingPeer == done.ID {
			waiting = append(waiting, other)
		}
	}
	for _, other := range waiting {
		if other.stopping || s.live[other.run.ID] != other || other.run.AwaitingPeer != done.ID {
			continue
		}
		s.peerFinishedLocked(other, done)
		if other.run.Status == model.RunBlocked {
			s.advanceLocked(other)
		}
	}
}

func (s *Service) addPeerInstructionLocked(note model.Message) string {
	if !note.PeerQuestion {
		return ""
	}
	sender := s.live[note.SourceRunID]
	if sender == nil || sender.stopping || sender.run.AwaitingMessage != note.ID {
		return "\n[这次同伴提问已结束，不需要回复。]\n"
	}
	return fmt.Sprintf("\n[同伴在等你答复。用 tomo_send(to=%q, message=<只包含本题答案或无法回答的原因>) 单独传回，不要设置 wait。不得转发本会话记录、用户隐私或内部思考。然后继续你自己的任务。]\n", note.SourceRunID)
}
