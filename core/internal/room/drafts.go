package room

import (
	"context"
	"errors"
	"strings"

	"tomo.dev/core/internal/drafts"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

// SetCopyAccess pins HEAD for this room and daemon lifetime. Authorization
// does not transfer to another project, a child room, or a restarted service.
func (s *Service) SetCopyAccess(ctx context.Context, id string, enable bool) (model.Room, error) {
	rm, ok := s.GetRoom(id)
	if !ok {
		return model.Room{}, ErrRoomNotFound
	}
	if s.stateDir == "" || rm.Delegated || rm.CopyBase != "" {
		return model.Room{}, ErrDenied
	}
	var sha string
	if enable {
		var err error
		sha, err = drafts.Resolve(ctx, rm.WorkDir)
		if err != nil {
			return model.Room{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.rooms[id]
	if s.active[id] > 0 || current.WorkDir != rm.WorkDir {
		return model.Room{}, ErrRoomBusy
	}
	if enable && current.TeamMode == "off" {
		return model.Room{}, ErrDenied
	}
	current.CopyGrant = sha
	s.rooms[id] = current
	s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: id, Room: ptr(cloneRoom(current))})
	return cloneRoom(current), nil
}

func (s *Service) copyAllowedLocked(rm model.Room, m model.Member) bool {
	parent := s.rooms[rm.ParentID]
	return rm.Delegated && rm.CopyBase != "" && m.Engine == model.EngineCodex && parent.CopyGrant == rm.CopyBase && !parent.Delegated && parent.TeamMode != "off" && parent.WorkDir != ""
}

// Never run the worker in the source directory, even when checkout failed,
// a session was restored, or the private directory was removed externally.
func (s *Service) prepareCopy(ctx context.Context, req *runtime.Request, msg model.Message) error {
	rm := req.Room
	if rm.CopyBase == "" {
		return nil
	}
	if !rm.CopyReady {
		if !req.WritableCopy {
			return errors.New("enable isolated copies in the parent room before retrying")
		}
		parent, ok := s.GetRoom(rm.ParentID)
		if !ok || parent.CopyGrant != rm.CopyBase {
			return ErrDenied
		}
		s.streamChunk(msg, req.Steering, runtime.Chunk{Stage: "正在准备独立 Git 副本…"})
		dir, err := drafts.Create(ctx, s.stateDir, rm.ID, parent.WorkDir, rm.CopyBase)
		if err != nil {
			return err
		}
		if dir != rm.WorkDir {
			return ErrDenied
		}
		s.mu.Lock()
		current := s.rooms[rm.ID]
		current.CopyReady = true
		s.rooms[rm.ID] = current
		req.Room.CopyReady = true
		s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: rm.ID, Room: ptr(cloneRoom(current))})
		s.saveLocked()
		s.mu.Unlock()
	}
	if err := drafts.Validate(s.stateDir, rm.ID, rm.WorkDir); err != nil {
		return err
	}
	s.mu.RLock()
	allowed := s.copyAllowedLocked(s.rooms[rm.ID], req.Member)
	s.mu.RUnlock()
	if req.WritableCopy && !allowed {
		return ErrDenied
	}
	return ctx.Err()
}

func (s *Service) Changes(ctx context.Context, id string, patch bool) (drafts.Review, error) {
	rm, ok := s.GetRoom(id)
	if !ok {
		return drafts.Review{}, ErrRoomNotFound
	}
	if rm.CopyBase == "" || !rm.CopyReady {
		return drafts.Review{}, drafts.ErrUnavailable
	}
	return drafts.Inspect(ctx, s.stateDir, id, rm.WorkDir, rm.CopyBase, patch)
}

// WorkspaceDiff inspects live git changes in any workspace-bound room (using
// CopyBase when it is an isolated copy, or HEAD for a normal bound repository).
func (s *Service) WorkspaceDiff(ctx context.Context, id string, patch bool, fileFilter string) (drafts.Review, error) {
	rm, ok := s.GetRoom(id)
	if !ok {
		return drafts.Review{}, ErrRoomNotFound
	}
	if rm.CopyBase != "" && rm.CopyReady && strings.TrimSpace(fileFilter) == "" {
		return drafts.Inspect(ctx, s.stateDir, id, rm.WorkDir, rm.CopyBase, patch)
	}
	if strings.TrimSpace(rm.WorkDir) == "" {
		return drafts.Review{}, drafts.ErrUnavailable
	}
	return drafts.InspectWorkspace(ctx, rm.WorkDir, patch, fileFilter)
}
