package room

import (
	"strings"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

// Record every delta under Service.mu. The UI consumes replaceable snapshots,
// so the first characters and final state can bypass intermediate frames.
const streamInterval = 50 * time.Millisecond

type streamBuffer struct {
	answer, progress, thinking strings.Builder
	timer                      *time.Timer
	next                       time.Time
	preview                    bool
	wrote                      bool
}

func (b *streamBuffer) reset() {
	if b.timer != nil {
		b.timer.Stop()
	}
	*b = streamBuffer{}
}

// Builder.String keeps its old prefixes immutable for previously published
// events. After a provider snapshot, seed from that snapshot only if more
// deltas actually arrive.
func appendStream(b *strings.Builder, field *string, delta string) {
	if delta == "" {
		return
	}
	if b.Len() == 0 && *field != "" {
		b.WriteString(*field)
	}
	b.WriteString(delta)
	*field = b.String()
}

func (b *streamBuffer) apply(m *model.Message, c runtime.Chunk) bool {
	changed := false
	if c.Stage != "" && c.Stage != m.Stage {
		m.Stage = c.Stage
		changed = true
	}
	if c.Snapshot != nil {
		if m.Content != c.Snapshot.Answer {
			m.Content = c.Snapshot.Answer
			b.answer.Reset()
			b.preview, changed = true, true
		}
		if m.Progress != c.Snapshot.Progress {
			m.Progress = c.Snapshot.Progress
			b.progress.Reset()
			changed = true
		}
		if m.Status != model.StatusStreaming {
			m.Status = model.StatusStreaming
			changed = true
		}
	}
	if c.TextDelta != "" || c.ProgressDelta != "" || c.ThinkingDelta != "" {
		appendStream(&b.answer, &m.Content, c.TextDelta)
		appendStream(&b.progress, &m.Progress, c.ProgressDelta)
		appendStream(&b.thinking, &m.Thinking, c.ThinkingDelta)
		b.preview = b.preview || c.TextDelta != ""
		m.Status = model.StatusStreaming
		changed = true
	}
	if c.CompletionTokens > 0 && c.CompletionTokens != m.CompletionTokens {
		m.CompletionTokens = c.CompletionTokens
		changed = true
	}
	return changed
}

func (s *Service) queueStreamLocked(e *execution, m *model.Message) {
	b := &e.stream
	if len(s.subs) == 0 && e.run.CallerRoomID == "" && s.rooms[m.RoomID].ParentID == "" {
		return
	}
	now := time.Now()
	if !now.Before(b.next) || !b.wrote && m.Content != "" {
		s.publishStreamLocked(e, m, now)
		return
	}
	if b.timer != nil {
		return
	}
	// Even if the model pauses after a burst, show its last partial text.
	runID, messageID := e.run.ID, m.ID
	var timer *time.Timer
	timer = time.AfterFunc(b.next.Sub(now), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		current := s.live[runID]
		if current == nil || current.run.MessageID != messageID || current.stream.timer != timer {
			return
		}
		current.stream.timer = nil
		if s.closing || current.stopping || current.interrupt || current.run.Status != model.RunRunning {
			return
		}
		if msg := s.messageLocked(current.run.RoomID, messageID); msg != nil && msg.Status != model.StatusDone && msg.Status != model.StatusError {
			s.publishStreamLocked(current, msg, time.Now())
		}
	})
	b.timer = timer
}

func (s *Service) publishStreamLocked(e *execution, m *model.Message, now time.Time) {
	b := &e.stream
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.next = now.Add(streamInterval)
	b.wrote = b.wrote || m.Content != ""
	if b.preview {
		b.preview = false
		if rm := s.rooms[m.RoomID]; rm.ParentID != "" || e.run.CallerRoomID != "" {
			rm.LastRunID = e.run.ID
			s.syncParentSubthreadCardLocked(rm, "working", truncateRunes(strings.TrimSpace(m.Content), 140))
		}
	}
	s.emitMessageLocked(*m)
}
