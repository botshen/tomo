package room

import (
	"fmt"
	"slices"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

// Messages are also in flight to subscribers and history readers. Published
// trace snapshots must remain immutable, including their slice backing arrays.
func editTrace(m *model.Message, tools, thoughts bool) *model.TurnTrace {
	var t model.TurnTrace
	if m.Trace != nil {
		t = *m.Trace
	}
	t.Requests = slices.Clone(t.Requests)
	if tools {
		t.Tools = slices.Clone(t.Tools)
	}
	if thoughts {
		t.Thoughts = slices.Clone(t.Thoughts)
	}
	m.Trace = &t
	return &t
}
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}
func durationMS(start, now time.Time) *int64 {
	ms := max(int64(0), now.Sub(start).Milliseconds())
	return &ms
}
func beginTrace(m *model.Message, member model.Member) {
	t := editTrace(m, false, false)
	attempt := 1
	if n := len(t.Requests); n > 0 {
		attempt = t.Requests[n-1].Attempt + 1
	}
	t.Requests = append(t.Requests, model.RequestTrace{Attempt: attempt, Started: time.Now(), Round: 1, Engine: member.Engine, Model: member.Model, Phase: "starting"})
}

func traceChunk(m *model.Message, ch runtime.Chunk) bool {
	if m.Trace == nil || len(m.Trace.Requests) == 0 {
		return false
	}
	last := m.Trace.Requests[len(m.Trace.Requests)-1]
	output := ch.ToolDelta || ch.TextDelta != "" || ch.ThinkingDelta != "" || ch.ProgressDelta != "" || ch.Tool != nil || ch.Snapshot != nil
	hasThought := ch.ThinkingDelta != ""
	hasPlan := len(ch.Plan) > 0
	if ch.Request == nil && ch.Tool == nil && !hasThought && !hasPlan && (!output || last.FirstMS != nil) {
		return false
	}
	t := editTrace(m, ch.Tool != nil, hasThought)
	now := time.Now()
	r := &t.Requests[len(t.Requests)-1]
	if ev := ch.Request; ev != nil {
		if ev.Round < r.Round {
			return false
		}
		switch ev.Phase {
		case "connect":
			if ev.Round > r.Round {
				r.ElapsedMS = durationMS(r.Started, now)
				if r.Status >= 400 {
					r.Issue = "http"
				}
				t.Requests = append(t.Requests, model.RequestTrace{Attempt: r.Attempt, Round: ev.Round, Started: now, Engine: r.Engine})
				r = &t.Requests[len(t.Requests)-1]
			}
			r.Gateway, r.Model, r.Phase = ev.Gateway, ev.Model, "connect"
		case "sent":
			if r.Phase == "connect" {
				r.SentMS = durationMS(r.Started, now)
				r.Phase = "sent"
			}
		case "headers":
			r.HeadersMS = durationMS(r.Started, now)
			r.Status = ev.Status
			r.Phase = "headers"
		}
	}
	if output && r.FirstMS == nil {
		r.FirstMS = durationMS(r.Started, now)
		r.Phase = "output"
	}
	if hasThought {
		cur := utf16Len(m.Thinking)
		delta := utf16Len(ch.ThinkingDelta)
		toolPos := t.Dropped + len(t.Tools)
		if n := len(t.Thoughts); n > 0 && t.Thoughts[n-1].AfterTool == toolPos && t.Thoughts[n-1].End == cur {
			t.Thoughts[n-1].End = cur + delta
		} else if len(t.Thoughts) < 64 {
			t.Thoughts = append(t.Thoughts, model.ThoughtSpan{
				Start:     cur,
				End:       cur + delta,
				AfterTool: toolPos,
				Started:   now,
			})
		} else {
			t.Thoughts[len(t.Thoughts)-1].End = cur + delta
		}
	}
	if hasPlan {
		t.Plan = slices.Clone(ch.Plan)
	}
	if ch.Tool != nil {
		x := *ch.Tool
		idx := -1
		if x.ID != "" {
			idx = slices.IndexFunc(t.Tools, func(v model.ToolRecord) bool { return v.ID == x.ID })
		}
		if idx < 0 {
			if len(t.Tools) >= 512 {
				t.Tools = t.Tools[1:]
				t.Dropped++
			}
			if x.ID == "" {
				x.ID = fmt.Sprintf("event-%d", t.Dropped+len(t.Tools))
			}
			x.Started = now
			t.Tools = append(t.Tools, x)
			recordToolDetail(m.RoomID, m.ID, x.ID, ch.ToolDetail)
		} else {
			v := &t.Tools[idx]
			if x.Name != "" {
				v.Name = x.Name
			}
			if x.Target != "" {
				v.Target = x.Target
			}
			if x.Lines != "" {
				v.Lines = x.Lines
			}
			if x.Added > 0 {
				v.Added = x.Added
			}
			if x.Removed > 0 {
				v.Removed = x.Removed
			}
			if x.HasDetail {
				v.HasDetail = true
			}
			if x.State != "running" {
				v.State = x.State
				v.ElapsedMS = durationMS(v.Started, now)
				v.ResultBytes = x.ResultBytes
				v.ExitCode = x.ExitCode
			}
			recordToolDetail(m.RoomID, m.ID, v.ID, ch.ToolDetail)
		}
	}
	return true
}
func endTrace(m *model.Message, err error) {
	if m == nil || m.Trace == nil || len(m.Trace.Requests) == 0 {
		return
	}
	t := editTrace(m, true, false)
	r := &t.Requests[len(t.Requests)-1]
	r.ElapsedMS = durationMS(r.Started, time.Now())
	r.Issue = runtime.Diagnose(err).Issue
	if err == errStepIdle {
		r.Issue = "idle_timeout"
	}
	if err == errStepLimit {
		r.Issue = "step_limit"
	}
	for i := range t.Tools {
		if t.Tools[i].State == "running" {
			t.Tools[i].State = "unreported"
		}
	}
}
