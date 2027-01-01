package room

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
	"tomo.dev/core/internal/terminal"
)

// Approval lives only in memory. SSE contains a count; command text is only
// returned to a local interactive client, never added to a task or transcript.
type Approval struct {
	ID        string    `json:"id"`
	RoomID    string    `json:"room_id"`
	RunID     string    `json:"run_id"`
	Alias     string    `json:"alias"`
	Title     string    `json:"title"`
	Directory string    `json:"directory"`
	Command   string    `json:"command"`
	View      string    `json:"view"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Service) TerminalAsks(room string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.terminalAsk[room]
}
func (s *Service) Approvals() []Approval {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]Approval, 0, len(s.approvals))
	for _, a := range s.approvals {
		list = append(list, a)
	}
	slices.SortFunc(list, func(a, b Approval) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return list
}

func (s *Service) requestCommandLocked(e *execution, title, command, view string) (string, error) {
	// Do not display control sequences or bidirectional overrides as if they
	// were a normal command. The text shown is exactly the text that executes.
	invalid := func(r rune) bool { return unicode.Is(unicode.Cf, r) || unicode.IsControl(r) && r != '\t' && r != '\n' }
	if strings.IndexFunc(command, invalid) >= 0 || strings.IndexFunc(title, invalid) >= 0 || strings.ContainsAny(title, "\t\n") || utf8.RuneCountInString(command) > 8000 || utf8.RuneCountInString(title) > 80 {
		return "", ErrInvalid
	}
	if title = strings.TrimSpace(title); title == "" {
		title = "Shell"
	}
	r := e.run
	dir := s.rooms[r.RoomID].WorkDir
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	a := Approval{ID: newID("approval"), RoomID: r.RoomID, RunID: r.ID, Alias: r.Alias, Title: title, Command: command, Directory: dir, View: view, CreatedAt: time.Now()}
	s.approvals[a.ID] = a
	r.ApprovalCount++
	r.Jobs = append(r.Jobs, model.TerminalJob{ID: a.ID, Title: title, Status: "waiting_approval", ExitCode: -1})
	e.rememberCommand(command)
	data, _ := json.Marshal(map[string]string{"approval_id": a.ID, "status": "waiting_approval", "next": "Awaiting human approval. Finish submitting independent jobs, then end this turn. Do not execute this command another way."})
	s.refreshLocked(e, "等待你确认终端命令")
	s.saveLocked()
	return string(data), nil
}

func (s *Service) wakeAfterApprovalLocked(e *execution) {
	if e.cancel != nil {
		s.refreshLocked(e, "")
		return
	}
	s.advanceLocked(e)
}

// Validate and consume the exact request under the task lock. A duplicate
// click, revoked grant or cancelled assignment can never start a new process.
func (s *Service) ResolveApproval(id string, allow bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.approvals[id]
	if !ok {
		return ErrFinished
	}
	e := s.live[a.RunID]
	if e == nil || e.stopping || e.ctx.Err() != nil || e.run.RoomID != a.RoomID {
		return ErrFinished
	}
	r := e.run
	for i := range r.Jobs {
		j := &r.Jobs[i]
		if j.ID != id || j.Status != "waiting_approval" {
			continue
		}
		if allow {
			if !e.terminalAllowed || !s.canUseTerminalLocked(r) {
				return ErrDenied
			}
			p, err := s.terminals.Start(terminal.Options{RoomID: a.RoomID, OwnerRun: a.RunID, Directory: a.Directory, Title: a.Title, Command: a.Command, API: runtime.LocalAPI()})
			if err != nil {
				return err
			}
			j.ID = p.ID
			j.Status = "running"
			s.terminalEventLocked(a.RoomID, p.ID, a.View)
		} else {
			j.Status = "declined"
		}
		r.ApprovalCount--
		delete(s.approvals, id)
		s.wakeAfterApprovalLocked(e)
		s.saveLocked()
		return nil
	}
	return ErrFinished
}

func (s *Service) dismissApprovalsLocked(e *execution, status string) {
	for i := range e.run.Jobs {
		j := &e.run.Jobs[i]
		if j.Status == "waiting_approval" {
			delete(s.approvals, j.ID)
			j.Status = status
		}
	}
	e.run.ApprovalCount = 0
}
