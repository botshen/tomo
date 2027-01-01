package room

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"tomo.dev/core/internal/model"
)

// CodexSandbox affects the built-in tools of a user-started Codex session.
// Autonomous child sessions cannot modify their execution policy.
func (s *Service) SetCodexSandbox(ctx context.Context, id, mode, expectedDir string) (model.Room, error) {
	rm, ok := s.GetRoom(id)
	if !ok {
		return model.Room{}, ErrRoomNotFound
	}
	if rm.Delegated || rm.CopyBase != "" {
		return model.Room{}, ErrDenied
	}
	switch mode {
	case "full", "read-only":
	case "workspace-write":
		if rm.WorkDir == "" || !filepath.IsAbs(rm.WorkDir) || expectedDir != rm.WorkDir {
			return model.Room{}, ErrInvalid
		}
		info, err := os.Stat(rm.WorkDir)
		if err != nil || !info.IsDir() {
			return model.Room{}, ErrInvalid
		}
	default:
		return model.Room{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return model.Room{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.rooms[id]
	if current.DangerMode {
		return model.Room{}, ErrDenied
	}
	if s.active[id] > 0 || current.WorkDir != rm.WorkDir || current.ProjectAccess && s.projectBusyLocked(rm.WorkDir) {
		return model.Room{}, ErrRoomBusy
	}
	current.CodexSandbox = mode
	current.CodexWrite = mode != "read-only"
	current.UpdatedAt = time.Now()
	s.rooms[id] = current
	if current.ProjectAccess {
		s.refreshAccessLocked(rm.WorkDir)
		current = s.rooms[id]
	}
	s.saveLocked()
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: id, Room: ptr(cloneRoom(current))})
	return cloneRoom(current), nil
}
