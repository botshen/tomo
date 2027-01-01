package room

import (
	"slices"

	"tomo.dev/core/internal/model"
)

func clearAddress(rm *model.Room) {
	rm.FollowMemberID, rm.FollowRunID = "", ""
}

// Called only for an accepted user message, while its run and target are
// known. Completion, tool results, cross-room relays and activity pulses
// never override a later human choice.
func (s *Service) addressLocked(m model.Message) {
	rm, ok := s.rooms[m.RoomID]
	if !ok || m.CallerAlias != "" || m.SourceRoomID != "" {
		return
	}
	if len(m.Deliveries) > 1 {
		clearAddress(&rm)
		for id := range m.Deliveries {
			if r := s.runs[id]; r != nil && r.RoomID == rm.ID && r.ParentID == "" {
				rm.Temporary = false
			}
		}
	} else {
		r := s.runs[m.RunID]
		if r == nil || r.RoomID != rm.ID {
			return
		}
		if r.ParentID == "" {
			// A standalone human turn keeps this conversation in the list.
			// Answering an assignment's question doesn't change its lifetime.
			rm.Temporary = false
			if r.InputID == m.ID && r.ResumedFrom == "" && rm.FollowMemberID == r.MemberID && rm.FollowRunID != r.ID {
				if prev := s.runs[rm.FollowRunID]; prev != nil && prev.Status == model.RunDone && prev.RoomID == rm.ID && prev.ProjectDir == rm.WorkDir {
					r.FollowsID = prev.ID
				}
			}
		}
		rm.FollowMemberID, rm.FollowRunID = r.MemberID, r.ID
	}
	s.rooms[rm.ID] = rm
}

// Older snapshots have no direct-address cursor or assignment visibility
// flag. Migrate only positively identified assignments. A manually created
// branch can also be delegated for permission purposes, so that bit alone
// is insufficient to hide it.
func (s *Service) restoreConversationsLocked(version int) {
	for id, room := range s.rooms {
		if version == 0 {
			automatic, kept := false, false
			for _, m := range s.messages[id] {
				r := s.runs[m.RunID]
				if m.AuthorKind == "user" && len(m.Deliveries) > 1 {
					clearAddress(&room)
					kept = true
					continue
				}
				if r == nil || r.RoomID != id {
					continue
				}
				if r.ParentID != "" && m.ID == r.InputID && r.CallerRoomID == room.ParentID && (r.Fresh || m.AuthorKind == "relay" && m.SourceRunID == r.ParentID) {
					automatic = true
					if r.Title != room.Title && r.Fresh {
						kept = true
					}
					if room.FollowRunID == "" {
						room.FollowMemberID, room.FollowRunID = r.MemberID, r.ID
					}
				}
				if m.AuthorKind != "user" || m.CallerAlias != "" || m.SourceRoomID != "" || m.Delivery == "cancelled" {
					continue
				}
				if r.ParentID == "" {
					kept = true
				}
				if room.StewardID != "" || len(room.Members) == 1 {
					room.FollowMemberID, room.FollowRunID = r.MemberID, r.ID
				}
			}
			room.Temporary = room.Delegated && automatic && !kept && room.CopyBase == "" && len(room.LinkedRoomIDs) == 0
		}
		if r := s.runs[room.FollowRunID]; r == nil || r.RoomID != id || r.MemberID != room.FollowMemberID ||
			!slices.ContainsFunc(room.Members, func(m model.Member) bool { return m.ID == room.FollowMemberID }) {
			clearAddress(&room)
		}
		s.rooms[id] = room
	}
}
