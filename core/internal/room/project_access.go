package room

import (
	"os"
	"path/filepath"

	"tomo.dev/core/internal/model"
)

// Only the local interactive client can trust a particular saved working
// directory. The value also records its visible, run-owned terminal policy.
// A project's key is a scope for approval, not a filesystem sandbox.
type terminalPolicy string

const (
	terminalFull terminalPolicy = "full"
	terminalAsk  terminalPolicy = "ask"
	terminalOff  terminalPolicy = "off"
)

func (s *Service) SetProjectAccess(id, expectedDir string, enable bool) (model.Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rm, ok := s.rooms[id]
	if !ok {
		return model.Room{}, ErrRoomNotFound
	}
	if rm.DangerMode || rm.CopyBase != "" {
		return model.Room{}, ErrDenied
	}
	if expectedDir != rm.WorkDir || !filepath.IsAbs(expectedDir) {
		return model.Room{}, ErrInvalid
	}
	if enable {
		info, err := os.Stat(expectedDir)
		if err != nil || !info.IsDir() {
			return model.Room{}, ErrInvalid
		}
	}
	if rm.ProjectAccess == enable {
		return cloneRoom(rm), nil
	}
	if s.storageIssue == "unreadable" {
		return model.Room{}, os.ErrPermission
	}
	if s.projectBusyLocked(expectedDir) {
		return model.Room{}, ErrRoomBusy
	}
	if enable {
		policy := terminalFull
		for _, r := range s.rooms {
			if r.WorkDir == expectedDir && s.terminalAsk[r.ID] {
				policy = terminalAsk
				break
			}
		}
		s.projectAccess[expectedDir] = policy
		s.markMetaDirtyLocked()
		if err := s.writeSnapshotLocked(); err != nil {
			delete(s.projectAccess, expectedDir)
			if s.writer != nil {
				s.writer.ReplacePendingIndex(s.buildFrozenIndexLocked())
			}
			s.applyWriteResultLocked(writeResult{Seq: s.dirty.seq, Err: err})
			return model.Room{}, err
		}
		s.applyWriteResultLocked(writeResult{Seq: s.dirty.seq, Err: nil})
		s.refreshAccessLocked(expectedDir)
		return cloneRoom(s.rooms[id]), nil
	}
	// Revocation: deny access in memory immediately before attempting disk
	// barrier. If persistence fails, keep memory denial intact and surface error.
	delete(s.projectAccess, expectedDir)
	s.artifacts.InvalidateDir(expectedDir)
	s.contextPacks.InvalidateDir(expectedDir)
	s.refreshAccessLocked(expectedDir)
	s.markMetaDirtyLocked()
	if err := s.writeSnapshotLocked(); err != nil {
		s.applyWriteResultLocked(writeResult{Seq: s.dirty.seq, Err: err})
		return cloneRoom(s.rooms[id]), err
	}
	s.applyWriteResultLocked(writeResult{Seq: s.dirty.seq, Err: nil})
	return cloneRoom(s.rooms[id]), nil
}

func (s *Service) projectBusyLocked(dir string) bool {
	for id, count := range s.active {
		if count > 0 && s.rooms[id].WorkDir == dir {
			return true
		}
	}
	return false
}

// Old delegated conversations store an automatic read-only flag. Only
// directly configurable rooms can hold a user-selected sandbox. Respect
// those restrictions, including after an ancestor moves or disappears.
func (s *Service) sharedToolsLocked(r model.Room) bool {
	if !r.ProjectAccess || r.CopyBase != "" {
		return false
	}
	dir := r.WorkDir
	for depth := 0; r.Delegated; depth++ {
		if depth >= len(s.rooms) {
			return false
		}
		parent, ok := s.rooms[r.ParentID]
		if !ok || parent.WorkDir != dir || parent.CopyBase != "" {
			return false
		}
		r = parent
	}
	return r.CodexSandbox == "" || r.CodexSandbox == "full"
}

func (s *Service) applyAccessLocked(r *model.Room) {
	policy := s.projectAccess[r.WorkDir]
	r.DangerMode = s.dangerMode && r.CopyBase == ""
	if r.DangerMode {
		policy = terminalFull
	}
	r.ProjectAccess = policy != "" && r.CopyBase == ""
	r.SharedTools = r.DangerMode || s.sharedToolsLocked(*r)
	if r.ProjectAccess {
		enable := r.SharedTools && policy != terminalOff && r.TeamMode != "off"
		s.terminals.Allow(r.ID, enable)
		if enable && policy == terminalAsk {
			s.terminalAsk[r.ID] = true
		} else {
			delete(s.terminalAsk, r.ID)
		}
	}
}

func (s *Service) refreshAccessLocked(dir string) {
	for _, r := range s.rooms {
		if r.WorkDir != dir || r.CopyBase != "" {
			continue
		}
		s.refreshRoomAccessLocked(r)
	}
}

func (s *Service) refreshRoomAccessLocked(r model.Room) {
	id := r.ID
	wasShared := r.ProjectAccess
	s.applyAccessLocked(&r)
	if wasShared && !r.ProjectAccess {
		s.terminals.Allow(id, false)
		delete(s.terminalAsk, id)
	}
	s.rooms[id] = r
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: id, Room: ptr(cloneRoom(r))})
	s.terminalEventLocked(id, "", "")
}

func (s *Service) DangerMode() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dangerMode
}

// Keep project policies intact under the global override. Native engine
// permissions cannot be revoked in the middle of a turn.
func (s *Service) SetDangerMode(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if enabled == s.dangerMode {
		return nil
	}
	if len(s.live) != 0 || s.closing {
		return ErrRoomBusy
	}
	if s.storageIssue == "unreadable" {
		return os.ErrPermission
	}
	s.dangerMode = enabled
	s.markMetaDirtyLocked()
	if s.stateDir != "" {
		if err := s.writeSnapshotLocked(); err != nil {
			s.dangerMode = !enabled
			if s.writer != nil {
				s.writer.ReplacePendingIndex(s.buildFrozenIndexLocked())
			}
			return err
		}
	}
	for _, r := range s.rooms {
		if r.CopyBase == "" {
			s.refreshRoomAccessLocked(r)
		}
	}
	return nil
}
