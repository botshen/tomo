package room

import (
	"cmp"
	"encoding/json"
	"slices"

	"tomo.dev/core/internal/model"
)

// A coordinator can inspect or stop its descendants. A coworker sees only
// identities and states, and can send a note, never control another branch.
func (s *Service) ownsTaskLocked(owner, target *model.Run) bool {
	if target == nil || owner.ID == target.ID || owner.RootID != target.RootID {
		return false
	}
	for depth := 0; target != nil && depth < maxDepth; depth++ {
		if target.ParentID == owner.ID {
			return true
		}
		target = s.runs[target.ParentID]
	}
	return false
}

func (s *Service) taskToolLocked(caller *model.Run, raw json.RawMessage) (string, error) {
	var args struct {
		MessageID  string   `json:"message_id"`
		Action     string   `json:"action"`
		RunID      string   `json:"run_id"`
		RunIDs     []string `json:"run_ids"`
		View       string   `json:"view"`
		AutoResume *bool    `json:"auto_resume"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return "", err
	}
	var reply any
	if args.MessageID != "" && args.Action != "update" {
		return "", ErrInvalid
	}
	if args.Action == "update" {
		if args.MessageID == "" || args.RunID != "" || args.RunIDs != nil || args.View != "" || args.AutoResume != nil {
			return "", ErrInvalid
		}
		// No arbitrary history query. The caller already received this
		// exact message (or its bounded preview) on its own recovery path.
		msg := s.deliveredUpdateLocked(caller, args.MessageID)
		if msg == nil && caller.RetryOf != "" {
			msg = s.deliveredUpdateLocked(s.runs[caller.RetryOf], args.MessageID)
		}
		if msg == nil && caller.ResumedFrom != "" {
			msg = s.deliveredUpdateLocked(s.runs[caller.ResumedFrom], args.MessageID)
		}
		if msg == nil {
			return "", ErrDenied
		}
		reply = map[string]string{"message_id": msg.ID, "content": msg.Content}
	} else if args.Action == "continuation" {
		// A correction from the human can change what the caller should do
		// while its assignments are already in flight. Never change a peer.
		if args.RunID != "" || args.RunIDs != nil || args.View != "" || args.AutoResume == nil {
			return "", ErrInvalid
		}
		e := s.live[caller.ID]
		if len(e.wave) == 0 && len(caller.Jobs) == e.jobStart {
			return "", ErrInvalid
		}
		caller.AutoResume = *args.AutoResume
		e.autoResumeExplicit = true
		s.refreshLocked(e, "")
		s.saveLocked()
		reply = map[string]any{"auto_resume": caller.AutoResume}
	} else if args.AutoResume != nil {
		return "", ErrInvalid
	} else if args.Action == "sources" {
		e := s.live[caller.ID]
		if e == nil || args.RunID != "" || args.RunIDs != nil || args.View != "" || caller.Phase != "" {
			return "", ErrDenied
		}
		// Exactly the immutable per-step selection window, never a room history query.
		previews := slices.Clone(e.sources)
		for i, src := range previews {
			previews[i].RoomID = ""
			previews[i].Text = truncateRunes(src.Text, 120)
			previews[i].Truncated = src.Truncated || src.Text != previews[i].Text
		}
		reply = map[string]any{"sources": previews}
	} else if args.Action == "results" {
		if caller.ParentID != "" || args.RunIDs != nil || args.View != "" {
			return "", ErrDenied
		}
		// Only a directly addressed member can look up its own earlier work.
		// A link, another room, or another profile is not a history grant.
		var previous *model.Run
		for _, r := range s.runs {
			if r == nil || r.ParentID != "" || r.RoomID != caller.RoomID || r.MemberID != caller.MemberID ||
				!r.Status.Terminal() || len(r.Children) == 0 && len(r.Jobs) == 0 ||
				!r.CreatedAt.Before(caller.CreatedAt) || args.RunID != "" && r.ID != args.RunID {
				continue
			}
			if previous == nil || previous.CreatedAt.Before(r.CreatedAt) {
				previous = r
			}
		}
		if previous == nil {
			return "", ErrRunNotFound
		}
		reply = map[string]any{"run_id": previous.ID, "title": previous.Title, "participation": s.participationLocked(previous.Children), "output": s.resultsLocked(previous.Children) + jobResults(previous.Jobs)}
	} else if args.RunIDs != nil {
		if args.Action != "open" || args.RunID != "" || len(args.RunIDs) > maxBatch {
			return "", ErrInvalid
		}
		ids := make([]string, len(args.RunIDs))
		for i, id := range args.RunIDs {
			r := s.runs[id]
			if !s.ownsTaskLocked(caller, r) {
				return "", ErrDenied
			}
			ids[i] = r.RoomID
		}
		if err := s.showRoomsLocked(caller.RoomID, args.View, ids, true); err != nil {
			return "", err
		}
		reply = map[string]any{"room_ids": ids, "requested": args.View}
	} else if args.Action == "sessions" {
		if args.RunID != "" || args.View != "" {
			return "", ErrInvalid
		}
		reply = map[string]any{"sessions": s.sessionsLocked(s.live[caller.ID])}
	} else if args.Action == "list" {
		type task struct {
			ID     string          `json:"run_id"`
			Alias  string          `json:"alias"`
			Status model.RunStatus `json:"status"`
			Title  string          `json:"title,omitempty"`
			Room   string          `json:"room_id,omitempty"`
			Parent string          `json:"parent_id,omitempty"`
			Owned  bool            `json:"can_manage"`
			Send   bool            `json:"can_send"`
			Ask    bool            `json:"can_ask"`
		}
		out := []task{}
		root, from := s.runs[caller.RootID], s.live[caller.ID]
		for _, r := range s.runs {
			if r == nil || r.RootID != caller.RootID {
				continue
			}
			item := task{ID: r.ID, Alias: r.Alias, Status: r.Status, Parent: r.ParentID, Owned: s.ownsTaskLocked(caller, r)}
			if to := s.live[r.ID]; reachablePeer(from, to) {
				// An answer is covered by the question's original credit.
				credit := root.Used < root.Budget && len(to.notes) < maxFeedback
				item.Send = credit || s.peerReplyLocked(from, to) != ""
				item.Ask = credit && s.validatePeerWaitLocked(from, to) == nil
			}
			if item.Owned || r.ID == caller.ID {
				item.Room = r.RoomID
				item.Title = r.Title
			}
			out = append(out, item)
		}
		slices.SortFunc(out, func(a, b task) int { return s.runs[a.ID].CreatedAt.Compare(s.runs[b.ID].CreatedAt) })
		reply = map[string]any{"self": caller.ID, "tasks": out, "remaining": root.Budget - root.Used}
	} else {
		r := s.runs[args.RunID]
		if !s.ownsTaskLocked(caller, r) {
			return "", ErrDenied
		}
		switch args.Action {
		case "stop":
			if e := s.live[r.ID]; e != nil {
				s.abortLocked(e)
				s.saveLocked()
			}
			reply = r.RunSummary
		case "inspect":
			// Only authored, user-visible progress or results. No transcript,
			// references, tool data or model reasoning.
			text := r.Result
			if failed(r) {
				text = taskProblem(r)
			}
			if !r.Status.Terminal() {
				if msg := s.messageLocked(r.RoomID, r.MessageID); msg != nil {
					text = cmp.Or(msg.Content, msg.Progress)
				}
			}
			reply = map[string]any{"run": r.RunSummary, "participation": s.participationLocked([]string{r.ID})[0], "events": r.Events, "checkpoint": r.Checkpoint, "evidence": r.Evidence, "output": truncateRunes(text, 8000), "complete": r.Status.Terminal()}
		case "open":
			if !validView(args.View) {
				return "", ErrInvalid
			}
			s.broadcastLocked(model.StreamEvent{Type: "open_room", RoomID: r.RoomID, View: args.View})
			reply = map[string]any{"room_id": r.RoomID, "requested": args.View}
		default:
			return "", ErrInvalid
		}
	}
	data, err := json.Marshal(reply)
	return string(data), err
}
