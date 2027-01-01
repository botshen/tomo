package room

import (
	"slices"
	"strings"

	"tomo.dev/core/internal/model"
)

// Linking is a reciprocal, explicit user choice. It allows a new assignment
// to a member of the other conversation. It does not grant history access,
// write access, or authority to traverse a chain of links.
func compatible(a, b model.Room) bool {
	return a.ID != "" && b.ID != "" && a.ID != b.ID &&
		a.WorkDir == b.WorkDir && a.CopyBase == "" && b.CopyBase == "" &&
		a.TeamMode != "off" && b.TeamMode != "off"
}

func linked(a, b model.Room) bool {
	return compatible(a, b) && slices.Contains(a.LinkedRoomIDs, b.ID) && slices.Contains(b.LinkedRoomIDs, a.ID)
}

func (s *Service) SetLink(id, other string, enabled bool) (model.Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.rooms[id]
	b, found := s.rooms[other]
	if !ok || !found {
		return model.Room{}, ErrRoomNotFound
	}
	if id == other {
		return model.Room{}, ErrInvalid
	}
	if enabled {
		if !compatible(a, b) {
			return model.Room{}, ErrDenied
		}
		if linked(a, b) {
			return cloneRoom(a), nil
		}
		if s.active[id] > 0 || s.active[other] > 0 {
			return model.Room{}, ErrRoomBusy
		}
	}
	s.updateLinkLocked(&a, &b, enabled)
	s.saveLocked()
	return cloneRoom(a), nil
}

func (s *Service) updateLinkLocked(a, b *model.Room, enabled bool) {
	for _, pair := range [][2]*model.Room{{a, b}, {b, a}} {
		rm, other := pair[0], pair[1]
		ids := slices.Clone(rm.LinkedRoomIDs)
		ids = slices.DeleteFunc(ids, func(id string) bool { return id == other.ID })
		if enabled {
			ids = append(ids, other.ID)
		}
		rm.LinkedRoomIDs = ids
		s.rooms[rm.ID] = *rm
	}
	for _, rm := range []*model.Room{a, b} {
		s.broadcastLocked(model.StreamEvent{Type: "room_updated", RoomID: rm.ID, Room: ptr(cloneRoom(*rm))})
	}
}

// Changing directories or disabling collaboration permanently drops links.
// Moving back to an old directory must not silently reactivate a grant.
func (s *Service) unlinkAllLocked(rm *model.Room) {
	for _, id := range rm.LinkedRoomIDs {
		if other, ok := s.rooms[id]; ok && id != rm.ID {
			s.updateLinkLocked(rm, &other, false)
		}
	}
	rm.LinkedRoomIDs = nil
}

type sessionMember struct {
	ID    string `json:"id"`
	Alias string `json:"alias"`
}

type sessionInfo struct {
	ID      string          `json:"room_id"`
	Title   string          `json:"title"`
	Members []sessionMember `json:"members"`
	Busy    bool            `json:"busy"`
}

// The same check governs disclosure to the model and dispatch. Links are
// available to local initiators only. At deeper levels work is confined to
// the initiator's intersection of invited members, including on reuse.
func reusableMembers(rm, dest model.Room, team []model.Member, e *execution) []model.Member {
	if rm.ID == dest.ID || rm.WorkDir != dest.WorkDir || dest.CopyBase != "" {
		return nil
	}
	if (e == nil || e.run.ParentID == "") && linked(rm, dest) {
		return dest.Members
	}
	if dest.ParentID != rm.ID {
		return nil
	}
	if e == nil {
		return dest.Members
	}
	if !dest.Delegated || dest.TeamMode == "off" || rm.TeamMode == "off" {
		return nil
	}
	var permitted []model.Member
	for _, m := range dest.Members {
		if slices.ContainsFunc(team, func(a model.Member) bool { return sameProfile(a, m) }) {
			permitted = append(permitted, m)
		}
	}
	return permitted
}

func (s *Service) sessionsLocked(e *execution) []sessionInfo {
	rm := s.rooms[e.run.RoomID]
	team := s.scopedTeamLocked(rm, e)
	out := []sessionInfo{}
	if rm.TeamMode == "off" {
		return out
	}
	// Inspect only eligible destinations. Avoid cloning every profile, soul
	// and active run in the user's workspace to produce a short directory.
	for _, dest := range s.rooms {
		if dest.ParentID != rm.ID && !slices.Contains(rm.LinkedRoomIDs, dest.ID) {
			continue
		}
		members := reusableMembers(rm, dest, team, e)
		if len(members) == 0 {
			continue
		}
		item := sessionInfo{ID: dest.ID, Title: truncateRunes(dest.Title, 80), Busy: s.active[dest.ID] > 0}
		for _, m := range members {
			item.Members = append(item.Members, sessionMember{ID: m.ID, Alias: m.Alias})
		}
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b sessionInfo) int {
		if c := s.rooms[b.ID].UpdatedAt.Compare(s.rooms[a.ID].UpdatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}
