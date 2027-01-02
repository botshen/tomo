package room

import (
	"strings"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

// Record every delta under Service.mu. The UI consumes replaceable snapshots,
// so the first characters and final state can bypass intermediate frames.
const (
	streamInterval   = 50 * time.Millisecond
	cardSyncInterval = 2 * time.Second
)

type streamBuffer struct {
	answer, progress, thinking strings.Builder
	timer                      *time.Timer
	next                       time.Time
	cardSync                   time.Time
	rate                       outputWindow
	forceCard                  bool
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
	return b.applyAt(m, c, time.Now())
}

func (b *streamBuffer) applyAt(m *model.Message, c runtime.Chunk, now time.Time) bool {
	changed := b.updateRate(m, c, now)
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
	if (c.CompletionTokens > 0 || c.ReportedOutput) && c.CompletionTokens != m.CompletionTokens {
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
	now := s.now()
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
	timer = s.afterFunc(b.next.Sub(now), func() {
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
			s.publishStreamLocked(current, msg, s.now())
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
	syncCard := b.preview || b.forceCard
	if !syncCard && !now.Before(b.cardSync) && (m.CompletionTokens > 0 || (m.Trace != nil && len(m.Trace.Tools) > 0)) {
		syncCard = true
	}
	if syncCard {
		b.preview = false
		b.forceCard = false
		b.cardSync = now.Add(cardSyncInterval)
		if rm := s.rooms[m.RoomID]; rm.ParentID != "" || e.run.CallerRoomID != "" {
			rm.LastRunID = e.run.ID
			s.syncParentSubthreadCardLocked(rm, "working", truncateRunes(strings.TrimSpace(m.Content), 140))
		}
	}
	s.emitMessageLocked(*m)
}

// subthreadLiveMetrics builds safe, compact live telemetry (elapsed anchor,
// tokens, tool count, and latest safe action label) for the parent room's
// CollaborationCard. Never exposes private reasoning text or raw tool output.
func subthreadLiveMetrics(r *model.Run, m *model.Message) (started *time.Time, tokens int, elapsed int64, tps float64, tools int, overview string) {
	if r == nil {
		return
	}
	if m != nil && !m.CreatedAt.IsZero() {
		ts := m.CreatedAt
		started = &ts
	} else if !r.CreatedAt.IsZero() {
		ts := r.CreatedAt
		started = &ts
	}
	if m != nil {
		tokens = m.Usage.OutputCount(m.CompletionTokens)
		elapsed = m.ElapsedMS
		tps = model.OutputTPS(tokens, elapsed)
		if m.Usage != nil && m.Usage.ToolCalls != nil {
			tools = *m.Usage.ToolCalls
		}
		if m.Trace != nil {
			if n := len(m.Trace.Tools) + m.Trace.Dropped; n > tools {
				tools = n
			}
			if len(m.Trace.Tools) > 0 {
				latest := m.Trace.Tools[len(m.Trace.Tools)-1]
				for i := len(m.Trace.Tools) - 1; i >= 0; i-- {
					if m.Trace.Tools[i].State == "running" {
						latest = m.Trace.Tools[i]
						break
					}
				}
				overview = formatSafeToolOverview(latest)
			}
		}
	}
	if m == nil && r.ElapsedMS > 0 {
		elapsed = r.ElapsedMS
	}
	if overview == "" && strings.TrimSpace(r.Progress) != "" {
		overview = truncateRunes(strings.TrimSpace(r.Progress), 72)
	}
	return
}

func formatSafeToolOverview(t model.ToolRecord) string {
	n := strings.ToLower(strings.TrimPrefix(t.Name, "mcp__tomo__"))
	target := strings.TrimSpace(t.Target)
	for _, prefix := range []string{"read ", "search ", "grep ", "find ", "list ", "edit ", "write "} {
		if strings.HasPrefix(strings.ToLower(target), prefix) {
			target = strings.TrimSpace(target[len(prefix):])
			break
		}
	}
	if target == "" {
		target = t.Name
	}
	running := t.State == "running"
	var verb string
	switch n {
	case "read", "tomo_files", "view", "list", "ls":
		if running {
			verb = "正在查看"
		} else {
			verb = "已查看"
		}
	case "grep", "search", "find", "glob", "websearch":
		if running {
			verb = "正在搜索"
		} else {
			verb = "已搜索"
		}
	case "execute", "bash", "shell", "tomo_terminal", "run", "commandexecution":
		if running {
			verb = "正在执行"
		} else {
			verb = "已运行"
		}
	case "edit", "write", "patch", "replace", "filechange", "edit_file", "write_file", "multiedit":
		if running {
			verb = "正在修改"
		} else {
			verb = "已修改"
		}
	default:
		if running {
			verb = "正在调用"
		} else {
			verb = "已调用"
		}
	}
	out := strings.TrimSpace(verb + " " + target)
	if t.Added > 0 || t.Removed > 0 {
		out += " +" + intToStr(t.Added)
		if t.Removed > 0 {
			out += " -" + intToStr(t.Removed)
		}
	}
	return truncateRunes(out, 64)
}

func intToStr(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
