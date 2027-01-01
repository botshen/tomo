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
func editTrace(m *model.Message, tools bool) *model.TurnTrace {
	var t model.TurnTrace
	if m.Trace != nil {
		t = *m.Trace
	}
	t.Requests = slices.Clone(t.Requests)
	if tools {
		t.Tools = slices.Clone(t.Tools)
	}
	m.Trace = &t
	return &t
}
func durationMS(start, now time.Time) *int64 {
	ms := max(int64(0), now.Sub(start).Milliseconds())
	return &ms
}
func beginTrace(m *model.Message, member model.Member) {
	t := editTrace(m, false)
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
	if ch.Request == nil && ch.Tool == nil && (!output || last.FirstMS != nil) {
		return false
	}
	t := editTrace(m, ch.Tool != nil)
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
		} else {
			v := &t.Tools[idx]
			if x.Name != "" {
				v.Name = x.Name
			}
			if x.Target != "" {
				v.Target = x.Target
			}
			if x.State != "running" {
				v.State = x.State
				v.ElapsedMS = durationMS(v.Started, now)
				v.ResultBytes = x.ResultBytes
				v.ExitCode = x.ExitCode
			}
		}
	}
	return true
}
func endTrace(m *model.Message, err error) {
	if m == nil || m.Trace == nil || len(m.Trace.Requests) == 0 {
		return
	}
	t := editTrace(m, true)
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
