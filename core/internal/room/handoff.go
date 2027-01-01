package room

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
)

// A transfer reserves the recipient. It never starts a second model until the
// current provider has returned and its old tools are no longer callable.
type transfer struct {
	to        model.Member
	message   string
	inputID   string
	requester string // for a direct, human-addressed takeover in the same chat
}

func (s *Service) transferMemberLocked(e *execution, key string) (model.Member, error) {
	r := e.run
	room := s.rooms[r.RoomID]
	allowed := s.scopedTeamLocked(room, e)
	m, err := pickMember(allowed, key)
	if err != nil {
		return model.Member{}, err
	}
	if sameProfile(m, e.member) {
		return model.Member{}, fmt.Errorf("%w: already assigned to that member", ErrInvalid)
	}
	for _, a := range room.Members {
		if sameProfile(m, a) {
			return a, nil
		}
	}
	// Only a newly created assignment can admit another already-invited
	// teammate. Never add a roster-only profile to a private or reused chat.
	if !r.Fresh || r.ParentID == "" || r.CallerRoomID != room.ParentID || room.CopyBase != "" {
		return model.Member{}, fmt.Errorf("%w: use a participant in this conversation", ErrDenied)
	}
	caller := s.rooms[r.CallerRoomID]
	if !slices.ContainsFunc(caller.Members, func(a model.Member) bool { return sameProfile(a, m) }) {
		return model.Member{}, ErrDenied
	}
	m.ID = newID("mem")
	m.IsSteward = false
	return m, nil
}

func (s *Service) canTransferLocked(e *execution) bool {
	if e == nil || e.sealed && e.cancel != nil || e.stopping || e.interrupt || e.transfer != nil || e.claim != "" || e.ctx.Err() != nil {
		return false
	}
	r := e.run
	if r.Phase != "" || r.Question != "" || r.AwaitingPeer != "" || r.ApprovalCount > 0 || r.Status == model.RunBlocked || e.pendingJobs() > 0 || e.copyAllowed || s.rooms[r.RoomID].CopyBase != "" {
		return false
	}
	for _, p := range s.terminals.List(r.RoomID) {
		if p.OwnerRun == r.ID && !p.Ended {
			return false
		}
	}
	return true
}

func (s *Service) handoffLocked(caller *execution, raw json.RawMessage) (any, error) {
	var in struct {
		RunID   string `json:"run_id"`
		Member  string `json:"member"`
		From    string `json:"from"`
		Message string `json:"message"`
	}
	if err := decodeArgs(raw, &in); err != nil {
		return nil, err
	}
	in.Message = strings.TrimSpace(in.Message)
	if utf8.RuneCountInString(in.Message) > 2400 {
		return nil, ErrInvalid
	}
	src := caller
	claim := in.From != ""
	if claim {
		// A new user message addressed to one participant may ask it to
		// take over another participant's older root in that same chat.
		r := caller.run
		input := s.messageLocked(r.RoomID, r.InputID)
		if in.RunID != "" || r.Step != 1 || r.ParentID != "" || input == nil || input.AuthorKind != "user" || input.RunID != r.ID ||
			len(r.Jobs)+len(r.Children)+len(caller.notes) > 0 || caller.claim != "" || (in.Member != "" && in.Member != r.Alias && in.Member != r.MemberID) {
			return nil, ErrDenied
		}
		from, err := pickMember(s.rooms[r.RoomID].Members, in.From)
		if err != nil {
			return nil, err
		}
		src = nil
		for _, work := range s.live {
			if work.run.MemberID == from.ID && work.run.RoomID == r.RoomID && work.run.ParentID == "" && work.run.CreatedAt.Before(r.CreatedAt) {
				src = work
				break
			}
		}
		in.Member = r.MemberID
		in.Message = "用户交接要求：" + input.Content + "\n" + in.Message
	} else if in.RunID != "" && in.RunID != caller.run.ID {
		src = s.live[in.RunID]
		if src == nil || src.run.ParentID != caller.run.ID {
			return nil, ErrDenied
		}
	}
	if src == nil {
		return nil, ErrFinished
	}
	if !s.canTransferLocked(src) {
		return nil, fmt.Errorf("%w: cannot transfer during a question, approval, verification or active command", ErrRoomBusy)
	}
	r := src.run
	root := s.runs[r.RootID]
	if root.Used >= root.Budget || r.Transfers >= 3 {
		return nil, ErrLimit
	}
	to, err := s.transferMemberLocked(src, in.Member)
	if err != nil {
		return nil, err
	}
	if !claim && s.memberBusyLocked(r.RoomID, to.ID) {
		return nil, ErrRoomBusy
	}
	root.Used++
	src.transfer = &transfer{to: to, message: in.Message}
	if claim {
		caller.claim = r.ID
		src.transfer.requester = caller.run.ID
		src.transfer.inputID = caller.run.InputID
	}
	milestone(r, "handoff_pending", to.Alias)
	s.refreshLocked(src, "")
	if src != caller && !claim {
		s.releaseForTransferLocked(src)
	}
	return map[string]any{"run_id": r.ID, "member": to.Alias, "next": "Transfer accepted. Yield now. The work keeps its caller, pending updates and task ID."}, nil
}

func (s *Service) releaseForTransferLocked(e *execution) {
	if e.cancel != nil {
		e.grant = ""
		e.cancel()
		return
	}
	s.switchMemberLocked(e)
}

func (s *Service) switchMemberLocked(e *execution) {
	move := e.transfer
	r := e.run
	e.transfer = nil
	rm := s.rooms[r.RoomID]
	next := move.to
	if !slices.ContainsFunc(rm.Members, func(m model.Member) bool { return m.ID == next.ID }) {
		rm.Members = append(slices.Clone(rm.Members), next)
		s.rooms[rm.ID] = rm
	}
	r.PriorAlias = r.Alias
	r.MemberID, r.Alias = next.ID, next.Alias
	r.Transfers++
	e.protectedJobs = len(r.Jobs)
	e.member = next
	r.Fallback = ""
	milestone(r, "handoff", r.PriorAlias)
	for _, id := range e.wave {
		if child := s.live[id]; child != nil {
			child.run.CallerAlias = r.Alias
			s.refreshLocked(child, "")
		}
	}
	s.appendLocked(model.Message{ID: newID("msg"), RoomID: r.RoomID, RunID: r.ID, AuthorKind: "system", AuthorName: "Tomo", Status: model.StatusDone,
		Content: fmt.Sprintf("%s 已接手 %s 的工作", next.Alias, r.PriorAlias), CreatedAt: *r.ActivityAt})
	context := fmt.Sprintf("你已接手 %s 的任务。保留原目标和用户约束，先核对已有成果、文件与执行状态，不得重复执行已开始的操作。交接说明仅供参考：%s", r.PriorAlias, cmp.Or(move.message, "沿用已有进度。"))
	// The next provider may not see the full transcript. Explicitly carry
	// delivered updates and omit those same messages from its quoted history.
	var referenced []string
	if move.inputID != "" {
		referenced = append(referenced, move.inputID)
	}
	var updates strings.Builder
	referenced = append(referenced, s.writeUpdatesLocked(&updates, r)...)
	context += updates.String()
	s.continueLocked(e, context+s.recoveryContextLocked(r), referenced...)
}

// Wait for the requesting turn to yield too. A natural completion that wins
// the race is kept. A stopped requester must not take over somebody else's work.
func (s *Service) finishClaimLocked(e *execution, stopped bool) string {
	src := s.live[e.claim]
	e.claim = ""
	if src == nil || src.transfer == nil || src.transfer.requester != e.run.ID || src.stopping {
		return "原任务已经结束，未重复启动。"
	}
	if stopped {
		src.transfer = nil
		s.runs[src.run.RootID].Used--
		s.refreshLocked(src, "")
		return ""
	}
	if rm := s.rooms[src.run.RoomID]; rm.FollowRunID == e.run.ID {
		rm.FollowRunID = src.run.ID
		s.rooms[rm.ID] = rm
	}
	src.transfer.requester = ""
	s.releaseForTransferLocked(src)
	return "已接手，沿用原任务。"
}
