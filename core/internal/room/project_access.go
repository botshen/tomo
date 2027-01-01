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
	if rm.CopyBase != "" {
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
	} else {
		delete(s.projectAccess, expectedDir)
	}
	s.refreshAccessLocked(expectedDir)
	s.saveLocked()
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
	r.ProjectAccess = policy != "" && r.CopyBase == ""
	r.SharedTools = s.sharedToolsLocked(*r)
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
	for id, r := range s.rooms {
		if r.WorkDir != dir || r.CopyBase != "" {
			continue
		}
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
}
