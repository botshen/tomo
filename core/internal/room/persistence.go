package room

import (
	"context"

	"tomo.dev/core/internal/localfile"
	"tomo.dev/core/internal/model"
)

// StorageIssue never includes file paths, chat content, or OS diagnostics.
func (s *Service) StorageIssue() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.storageIssue
}

// Workload includes turns waiting for another agent or human input. A managed
// update never cancels these, even if a checkpoint could restore some of them.
func (s *Service) Workload() (tasks, checks, terminals int, storage string) {
	s.mu.RLock()
	tasks, checks, storage = len(s.live), len(s.checks), s.storageIssue
	s.mu.RUnlock()
	for _, t := range s.terminals.List("") {
		if !t.Ended {
			terminals++
		}
	}
	return
}

// RetrySave persists the current snapshot without reissuing a message, tool
// call or turn. Unreadable source data must not be replaced by an empty state.
func (s *Service) RetrySave() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.storageIssue == "pending" {
		s.saveLocked()
	}
	return s.storageIssue == ""
}

func (s *Service) saveLocked() {
	if s.closing || s.stateDir == "" || s.storageIssue == "unreadable" {
		return
	}
	next := ""
	if err := s.writeSnapshotLocked(); err != nil {
		next = "pending"
	}
	if next != s.storageIssue {
		s.storageIssue = next
		s.broadcastLocked(model.StreamEvent{Type: "storage_changed", Storage: next})
	}
}

func (s *Service) writeSnapshotLocked() error {
	ps := persistedState{
		DangerMode:          &s.dangerMode,
		Observer:            s.observations,
		ConversationVersion: 1,
		ProjectAccess:       s.projectAccess,
		Waiters:             s.checkpointsLocked(),
		Rooms:               make([]model.Room, 0, len(s.rooms)),
		Messages:            s.messages, Runs: s.runs, References: s.references,
	}
	for _, r := range s.rooms {
		r.CopyGrant = ""
		r.DangerMode = false
		r.ProjectAccess, r.SharedTools = false, false
		ps.Rooms = append(ps.Rooms, r)
	}
	return localfile.WriteJSON(s.stateDir, "state.json", ps, "")
}

// Shutdown is called after the daemon stops accepting requests. Save a single
// consistent cut *before* cancellation. A running step is interrupted on load,
// a human decision stays pending, and no cancellation callback can reschedule
// another provider or replace the snapshot with a user-initiated stop.
func (s *Service) Shutdown(ctx context.Context) {
	s.mu.Lock()
	if !s.closing {
		s.saveLocked()
		s.closing = true
		for id := range s.checks {
			s.cancelCheckLocked(id)
		}
		for _, e := range s.live {
			e.grant = ""
			if e.unwatch != nil {
				e.unwatch()
			}
			if e.cancel != nil {
				e.cancel()
			}
		}
		clear(s.live)
		clear(s.approvals)
	}
	s.mu.Unlock()
	s.terminals.Shutdown(ctx)
	done := make(chan struct{})
	go func() { s.workers.Wait(); close(done) }()
	select {
	case <-ctx.Done():
	case <-done:
	}
}
