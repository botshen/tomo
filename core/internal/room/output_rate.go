package room

import (
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

const (
	outputWindowSpan = 3 * time.Second
	outputInterval   = 100 * time.Millisecond
)

type outputSample struct {
	at     time.Time
	tokens int
}

// A turn owns one bounded window. Sample before SSE coalescing so the main
// message and its parent card use the same pace regardless of refresh rate.
type outputWindow struct {
	points   []outputSample
	reported bool
}

func (w *outputWindow) reset() { w.points = w.points[:0] }

func (w *outputWindow) add(now time.Time, tokens int, reported bool) float64 {
	p := w.points
	if len(p) > 0 && (reported != w.reported || now.Before(p[len(p)-1].at) || tokens < p[len(p)-1].tokens) {
		p = p[:0] // provider reconciliation, new request or a revised BPE boundary
	}
	w.reported = reported
	for len(p) > 0 && now.Sub(p[0].at) > outputWindowSpan {
		p = p[1:]
	}
	// At most 31 samples even if hundreds of chunks arrive per second.
	if len(p) == 0 || now.Sub(p[len(p)-1].at) >= outputInterval {
		p = append(p, outputSample{now, tokens})
	}
	w.points = p
	age := now.Sub(p[0].at)
	if age < 2*time.Second || tokens <= p[0].tokens {
		return 0
	}
	return float64(tokens-p[0].tokens) / age.Seconds()
}

func hasOutput(c runtime.Chunk) bool {
	return c.CompletionTokens > 0 && (c.ThinkingDelta != "" || c.TextDelta != "" || c.ProgressDelta != "" || c.ToolDelta)
}

func (b *streamBuffer) updateRate(m *model.Message, c runtime.Chunk, now time.Time) bool {
	before, stamp := m.LiveTPS, m.LiveAtMS
	switch {
	case c.Tool != nil || c.Request != nil && c.Request.Phase == "connect":
		b.rate.reset()
		m.LiveTPS, m.LiveAtMS = 0, 0
		// Do not leave the parent displaying an old speed during a tool call.
		b.forceCard = true
	case c.ToolDelta && m.Trace != nil && len(m.Trace.Tools) > 0 && m.Trace.Tools[len(m.Trace.Tools)-1].State == "running":
		// Some CLIs mark a tool running before streaming its arguments.
		// Keep counting those arguments without resuming the card's timer.
		return false
	case hasOutput(c):
		m.LiveTPS = b.rate.add(now, c.CompletionTokens, c.ReportedOutput)
		if m.LiveTPS > 10000 {
			m.LiveTPS = 0
		}
		m.LiveAtMS = 0
		if m.LiveTPS > 0 {
			m.LiveAtMS = now.UnixMilli()
		}
	}
	return before != m.LiveTPS || stamp != m.LiveAtMS
}

type outputThroughput struct {
	window outputWindow
	total  int
	bucket time.Time
	next   time.Time
}

// Use only complete intervals. If two streams flush at nearly the same
// instant, swapping the order of their frames must not move one of them
// across the measurement boundary. Center the first batch in its interval.
func (g *outputThroughput) add(now time.Time, delta int) float64 {
	if g.bucket.IsZero() || now.Before(g.bucket) || now.Sub(g.bucket) > outputWindowSpan {
		*g = outputThroughput{bucket: now.Add(-outputInterval / 2), total: delta}
		g.window.add(g.bucket, 0, false)
		return 0
	}
	advance := now.Sub(g.bucket).Truncate(outputInterval)
	if advance == 0 {
		g.total += delta
		return 0
	}
	g.bucket = g.bucket.Add(advance)
	rate := g.window.add(g.bucket, g.total, false)
	g.total += delta
	if rate <= 0 || g.bucket.Before(g.next) {
		return 0
	}
	g.next = g.bucket.Add(time.Second)
	return rate
}

// Only original runtime deltas enter this service-wide window, once each.
// Parent card upserts, reconnects, tool results and final usage corrections
// cannot create a second copy of the output. No idle timer or history scan.
func (s *Service) recordOutputLocked(m *model.Message, b *streamBuffer, c runtime.Chunk, now time.Time) {
	if !hasOutput(c) || c.CompletionTokens <= m.CompletionTokens ||
		len(b.rate.points) != 0 && b.rate.reported != c.ReportedOutput {
		return
	}
	rate := s.throughput.add(now, c.CompletionTokens-m.CompletionTokens)
	if rate <= 0 {
		return
	}
	ev := model.StreamEvent{Type: "output_rate", OutputTPS: rate, OutputAtMS: now.UnixMilli()}
	for ch, sub := range s.subs {
		if sub.view {
			// An optional rate sample should never evict a slow subscriber.
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

// Share only numeric output telemetry. A card must not inherit the child
// transcript, tool arguments, budget or model context.
func syncOutputSample(card, reply *model.Message) bool {
	var speed float64
	var stamp int64
	var output *int
	if reply != nil {
		speed, stamp = reply.LiveTPS, reply.LiveAtMS
		if reply.Usage != nil {
			output = reply.Usage.OutputTokens
		}
	}
	changed := card.LiveTPS != speed || card.LiveAtMS != stamp
	card.LiveTPS, card.LiveAtMS = speed, stamp
	if output == nil {
		changed = changed || card.Usage != nil
		card.Usage = nil
	} else if card.Usage == nil || card.Usage.OutputTokens == nil || *card.Usage.OutputTokens != *output {
		card.Usage = &model.ModelUsage{OutputTokens: cloneIntPtr(output)}
		changed = true
	}
	return changed
}

// Old releases saved a different numerator (and sometimes a different time
// window) in tps. Repair the view only, without rewriting stored history.
func (s *Service) viewMessagesLocked(roomID string) []model.Message {
	rows := cloneMessages(s.messages[roomID])
	for i := range rows {
		m := &rows[i]
		switch m.AuthorKind {
		case "subthread":
			if m.SubthreadStatus == "working" || m.Usage != nil && m.Usage.OutputTokens != nil {
				break
			}
			r := s.runs[m.RunID]
			if r != nil && r.RoomID == m.SubthreadID && r.MessageID != "" {
				if child := s.messageLocked(r.RoomID, r.MessageID); child != nil && child.RunID == r.ID && child.AuthorKind == "bot" {
					syncOutputSample(m, child)
					m.ElapsedMS, m.CompletionTokens = child.ElapsedMS, child.CompletionTokens
				}
			}
		case "bot":
		default:
			continue
		}
		m.CompletionTokens = m.Usage.OutputCount(m.CompletionTokens)
		m.TPS = model.OutputTPS(m.CompletionTokens, m.ElapsedMS)
	}
	return rows
}
