package room

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/observer"
	"tomo.dev/core/internal/runtime"
)

var ErrNoteChanged = errors.New("提醒已更新，请查看当前内容")

type observation struct {
	cancel context.CancelFunc
	action string
	reader string
	latest string
	old    *observer.Card
}

func (s *Service) readerKey(m model.Member, workspace string) string {
	return runtime.ObservationFor(s.runner, m).Scope(m.ID, workspace)
}

func (s *Service) visibleNotesLocked(sub subscription) []string {
	var ids []string
	add := func(id string) {
		if r := s.observations.Records[id]; s.checks[id] != nil || (r != nil && r.Card != nil) {
			ids = append(ids, id)
		}
	}
	add(sub.roomID)
	for id := range sub.secondary {
		add(id)
	}
	return ids
}

func (s *Service) refreshNoteLocked(id string) {
	s.broadcastLocked(model.StreamEvent{Type: "observer_changed", RoomID: id})
}

func (s *Service) cancelCheckLocked(id string) {
	delete(s.observerNotices, id)
	if job := s.checks[id]; job != nil {
		delete(s.checks, id)
		job.cancel()
		s.refreshNoteLocked(id)
	}
}

func (s *Service) resetObservationLocked(id string) {
	s.cancelCheckLocked(id)
	if r := s.observations.Records[id]; r != nil {
		delete(s.observations.Records, id)
		if r.Card != nil {
			s.refreshNoteLocked(id)
		}
	}
}

// Only human turns count. Corrections, callbacks, relays, and an @all
// broadcast may produce many steps but settle as a single exchange.
func (s *Service) countObservationLocked(m model.Message) {
	if s.closing || m.SourceRoomID != "" || m.CallerAlias != "" {
		return
	}
	s.cancelCheckLocked(m.RoomID)
	if s.observations.Disabled {
		return
	}
	if _, ok := s.runner.(runtime.Observer); !ok {
		return
	}
	s.observations.Record(m.RoomID).InputID = m.ID
}

func (s *Service) observeAfterTurnLocked(id string, status model.RunStatus) {
	r := s.observations.Records[id]
	if r == nil || r.InputID == "" || s.closing {
		return
	}
	input := r.InputID
	r.InputID = ""
	if status == model.RunCancelled || s.observations.Disabled {
		return
	}
	r.Turns = min(r.Turns+1, s.observations.Frequency())
	if r.Turns < s.observations.Frequency() {
		return
	}
	s.startCheckLocked(id, "auto", input)
}

func (s *Service) observationLocked(id string) observer.State {
	st := observer.State{Enabled: !s.observations.Disabled, Every: s.observations.Frequency(), Feedback: s.observations.Feedback, Notice: s.observerNotices[id]}
	if r := s.observations.Records[id]; r != nil {
		st.Turns = r.Turns
		if r.Card != nil {
			c := *r.Card
			st.Card = &c
		}
	}
	if j := s.checks[id]; j != nil {
		st.Busy = j.action
	}
	return st
}

func (s *Service) Observation(id string) (observer.State, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.rooms[id]; !ok {
		return observer.State{}, ErrRoomNotFound
	}
	return s.observationLocked(id), nil
}

func (s *Service) Observe(id string, command observer.Command) (observer.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.rooms[id]; !ok {
		return observer.State{}, ErrRoomNotFound
	}
	if s.closing {
		return observer.State{}, context.Canceled
	}
	store := &s.observations
	r := store.Record(id)
	act := command.Action
	notice := ""
	switch act {
	case "on", "off":
		store.Disabled = act == "off"
		if store.Disabled {
			for other, log := range store.Records {
				if log == nil {
					continue
				}
				s.cancelCheckLocked(other)
				if log.Card != nil {
					log.Clear()
					s.refreshNoteLocked(other)
				}
				log.Turns, log.InputID = 0, ""
			}
		}
	case "every":
		if command.Every < 1 || command.Every > observer.MaxEvery {
			return observer.State{}, ErrInvalid
		}
		store.Every = command.Every
	case "check", "simpler", "less":
		if act != "check" && (r.Card == nil || r.Card.ID != command.CardID) {
			return observer.State{}, ErrNoteChanged
		}
		if s.checks[id] != nil {
			return s.observationLocked(id), nil
		}
		if s.active[id] != 0 {
			notice = "busy"
		} else {
			notice = s.startCheckLocked(id, act, "")
		}
		out := s.observationLocked(id)
		out.Notice = notice
		return out, nil
	case "dismiss", "known", "notrelevant", "nothelpful", "chat", "understood":
		if !store.Rate(r, command.CardID, act) {
			return observer.State{}, ErrNoteChanged
		}
		s.cancelCheckLocked(id)
		s.refreshNoteLocked(id)
	default:
		return observer.State{}, ErrInvalid
	}
	s.saveLocked()
	return s.observationLocked(id), nil
}

// Build an immutable list under the room lock. Truncating, redacting,
// assembling the prompt and all provider I/O happen outside the lock.
// The same ID on a different model or project does not inherit the history.
func (s *Service) observerLinesLocked(rm model.Room, input string) (model.Member, string, []observer.Line) {
	messages := s.messages[rm.ID]
	messages = messages[max(0, len(messages)-160):]
	var addressed *model.Message
	if input != "" {
		addressed = s.messageLocked(rm.ID, input)
		if addressed == nil {
			return model.Member{}, "", nil
		}
	} else {
		// A manual check must never silently fall back to an older speaker
		// after an unsuccessful answer, a transfer, or a workspace change.
		for i := len(messages) - 1; i >= 0; i-- {
			if m := &messages[i]; m.AuthorKind == "user" || m.AuthorKind == "bot" {
				addressed = m
				break
			}
		}
	}
	var selected model.Member
	var key string
	validRuns := map[string]bool{}
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.AuthorKind != "bot" || m.Status != model.StatusDone || m.Content == "" {
			continue
		}
		r := s.runs[m.RunID]
		if r == nil || r.RoomID != rm.ID || r.ProjectDir != rm.WorkDir || r.MemberID != m.MemberID {
			continue
		}
		if key == "" {
			if addressed != nil && !deliveredTo(*addressed, r.ID) {
				continue
			}
			idx := slices.IndexFunc(rm.Members, func(v model.Member) bool { return v.ID == m.MemberID })
			if idx < 0 {
				return model.Member{}, "", nil
			}
			selected = rm.Members[idx]
			key = s.readerKey(selected, rm.WorkDir)
			if !observedBy(m, selected, key) {
				return model.Member{}, "", nil
			}
		}
		if observedBy(m, selected, key) {
			validRuns[m.RunID] = true
		}
	}
	if key == "" {
		return model.Member{}, "", nil
	}
	var lines []observer.Line
	for i := len(messages) - 1; i >= 0 && len(lines) < observer.MaxLines; i-- {
		m := messages[i]
		if m.Status != model.StatusDone || m.Content == "" || m.RoomID != rm.ID {
			continue
		}
		line := observer.Line{ID: m.ID, Text: m.Content}
		switch m.AuthorKind {
		case "bot":
			if !validRuns[m.RunID] || !observedBy(m, selected, key) {
				continue
			}
			line.Role = "assistant"
			if r := s.runs[m.RunID]; r.MessageID == m.ID {
				bad := 0
				for _, j := range r.Jobs {
					if j.Status != "done" || j.ExitCode != 0 {
						bad++
					}
				}
				failedChildren := 0
				for _, child := range r.Children {
					if c := s.runs[child]; c != nil && c.Status == model.RunError && c.ReplacedBy == "" {
						failedChildren++
					}
				}
				line.State = fmt.Sprintf("Tomo status=%s, transfers=%d, tracked jobs=%d (%d unsuccessful), assignments=%d (%d failed)", r.Status, r.Transfers, len(r.Jobs), bad, len(r.Children), failedChildren)
			}
		case "user":
			if m.CallerAlias != "" || m.SourceRoomID != "" {
				continue
			}
			ok := validRuns[m.RunID] && deliveredTo(m, m.RunID)
			for run := range m.Deliveries {
				if validRuns[run] && deliveredTo(m, run) {
					ok = true
					break
				}
			}
			if !ok {
				continue
			}
			line.Role = "human"
		default:
			continue
		}
		lines = append(lines, line)
	}
	s.observations.MarkRecentSources(lines, time.Now())
	return selected, key, lines
}

func deliveredTo(m model.Message, id string) bool {
	if id == "" {
		return false
	}
	state := m.Delivery
	if len(m.Deliveries) > 0 {
		var ok bool
		state, ok = m.Deliveries[id]
		if !ok {
			return false
		}
	} else if m.RunID != id {
		return false
	}
	return state != "queued" && state != "cancelled"
}

func observedBy(m model.Message, member model.Member, key string) bool {
	if m.MemberID != member.ID || m.Engine != member.Engine || m.Model != member.Model {
		return false
	}
	// Legacy records did not carry an endpoint stamp. Never guess which
	// configured remote endpoint should receive these messages.
	return m.ObserverScope == key || m.ObserverScope == "" && member.EndpointID == "" && member.Engine != model.EngineOpenAI
}

func (s *Service) startCheckLocked(id, action, input string) string {
	runner, ok := s.runner.(runtime.Observer)
	if !ok {
		return "unavailable"
	}
	if s.closing || s.checks[id] != nil {
		return "busy"
	}
	rm := s.rooms[id]
	log := s.observations.Record(id)
	var member model.Member
	var lines []observer.Line
	job := &observation{action: action}
	if action == "simpler" || action == "less" {
		if log.Card == nil {
			return "empty"
		}
		idx := slices.IndexFunc(rm.Members, func(m model.Member) bool { return s.readerKey(m, rm.WorkDir) == log.Reader })
		if idx < 0 {
			return "unavailable"
		}
		member = rm.Members[idx]
		job.reader = log.Reader
		job.old = log.Card
	} else {
		member, job.reader, lines = s.observerLinesLocked(rm, input)
		if len(lines) == 0 {
			return "empty"
		}
		job.latest = lines[0].ID
		if action == "auto" && log.LastCheck == job.latest {
			return "seen"
		}
	}
	target := runtime.ObservationFor(s.runner, member)
	if target.Scope(member.ID, rm.WorkDir) != job.reader {
		return "unavailable"
	}
	ctx, cancel := context.WithCancel(context.Background())
	job.cancel = cancel
	s.checks[id] = job
	delete(s.observerNotices, id)
	s.refreshNoteLocked(id)
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		defer cancel()
		select {
		case <-ctx.Done():
			return
		case s.checkSlots <- struct{}{}:
		}
		defer func() { <-s.checkSlots }()
		if ctx.Err() != nil {
			return
		}
		var sample observer.Sample
		var prompt string
		if job.old != nil {
			prompt = observer.Rewrite(*job.old, job.action)
		} else {
			for _, l := range lines {
				if !sample.Add(l) {
					break
				}
			}
			sample.Order()
			prompt = sample.Prompt()
		}
		reqCtx, stop := context.WithTimeout(ctx, 60*time.Second)
		defer stop()
		raw, err := runner.Observe(reqCtx, target, prompt)
		if err == nil {
			err = reqCtx.Err()
		}
		var next *observer.Card
		var topic string
		if err == nil {
			next, topic, err = observer.Parse(raw, sample.Lines, job.old)
		}
		s.finishCheck(id, job, member, next, topic, err)
	}()
	return ""
}

func (s *Service) finishCheck(id string, job *observation, member model.Member, next *observer.Card, topic string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.checks[id] != job {
		return
	}
	delete(s.checks, id)
	defer s.refreshNoteLocked(id)
	rm := s.rooms[id]
	if !slices.ContainsFunc(rm.Members, func(m model.Member) bool { return s.readerKey(m, rm.WorkDir) == job.reader }) {
		return
	}
	r := s.observations.Record(id)
	if job.old != nil && r.Card != job.old {
		return
	}
	if job.old == nil {
		if err == nil && next == nil && r.LastCheck != job.latest {
			// A new exchange may resolve an earlier warning. Never remove a
			// visible card because of a failed request or a rewrite.
			r.Clear()
		}
		r.Turns = 0
		if err == nil {
			r.LastCheck = job.latest
		}
	}
	now := time.Now()
	notice := ""
	switch {
	case err != nil:
		notice = "failed"
	case next == nil:
		notice = "quiet"
	case job.old == nil && s.observations.Suppressed(topic, next.SourceID, now):
		notice = "seen"
	default:
		if job.old == nil {
			r.Topic = topic
			s.observations.MarkShown(topic, next.SourceID, now)
		}
		next.ID, next.Author = newID("note"), member.Alias
		r.Reader, r.Card = job.reader, next
	}
	if job.action != "auto" && notice != "" {
		s.observerNotices[id] = notice
	}
	s.saveLocked()
}
