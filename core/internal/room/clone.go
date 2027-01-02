package room

import (
	"maps"
	"slices"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/observer"
)

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := *t
	return &v
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneTurnTrace(tr *model.TurnTrace) *model.TurnTrace {
	if tr == nil {
		return nil
	}
	out := &model.TurnTrace{
		Dropped:  tr.Dropped,
		Thoughts: slices.Clone(tr.Thoughts),
		Plan:     slices.Clone(tr.Plan),
	}
	if len(tr.Requests) > 0 {
		out.Requests = make([]model.RequestTrace, len(tr.Requests))
		for i, r := range tr.Requests {
			r.SentMS = cloneInt64Ptr(r.SentMS)
			r.HeadersMS = cloneInt64Ptr(r.HeadersMS)
			r.FirstMS = cloneInt64Ptr(r.FirstMS)
			r.ElapsedMS = cloneInt64Ptr(r.ElapsedMS)
			out.Requests[i] = r
		}
	}
	if len(tr.Tools) > 0 {
		out.Tools = make([]model.ToolRecord, len(tr.Tools))
		for i, t := range tr.Tools {
			t.ElapsedMS = cloneInt64Ptr(t.ElapsedMS)
			t.ResultBytes = cloneIntPtr(t.ResultBytes)
			t.ExitCode = cloneIntPtr(t.ExitCode)
			out.Tools[i] = t
		}
	}
	return out
}

func cloneModelUsage(u *model.ModelUsage) *model.ModelUsage {
	if u == nil {
		return nil
	}
	out := &model.ModelUsage{
		EstimatedUSD:       u.EstimatedUSD,
		PromptBytes:        u.PromptBytes,
		InputTokens:        cloneIntPtr(u.InputTokens),
		OutputTokens:       cloneIntPtr(u.OutputTokens),
		ReasoningTokens:    cloneIntPtr(u.ReasoningTokens),
		CacheReadTokens:    cloneIntPtr(u.CacheReadTokens),
		CacheWriteTokens:   cloneIntPtr(u.CacheWriteTokens),
		ContextUsed:        cloneIntPtr(u.ContextUsed),
		FirstTextMS:        cloneInt64Ptr(u.FirstTextMS),
		FirstOutputMS:      cloneInt64Ptr(u.FirstOutputMS),
		GenerationTPS:      u.GenerationTPS,
		GenerationSource:   u.GenerationSource,
		GenerationSamples:  u.GenerationSamples,
		GenerationRequests: u.GenerationRequests,
		ToolCalls:          cloneIntPtr(u.ToolCalls),
		Compactions:        cloneIntPtr(u.Compactions),
	}
	if u.Conditions != nil {
		c := *u.Conditions
		c.Tools = slices.Clone(c.Tools)
		out.Conditions = &c
	}
	return out
}

// cloneMessage produces a fully independent copy of m so SSE encoders and
// out-of-lock persistence writers can read it without racing Service.mu.
func cloneMessage(m model.Message) model.Message {
	m.Attachments = slices.Clone(m.Attachments)
	m.Trace = cloneTurnTrace(m.Trace)
	m.Usage = cloneModelUsage(m.Usage)
	if m.Deliveries != nil {
		m.Deliveries = maps.Clone(m.Deliveries)
	}
	m.DeliveryTargets = slices.Clone(m.DeliveryTargets)
	m.TaskActivityAt = cloneTimePtr(m.TaskActivityAt)
	m.TaskStartedAt = cloneTimePtr(m.TaskStartedAt)
	return m
}

func cloneMessages(msgs []model.Message) []model.Message {
	if msgs == nil {
		return nil
	}
	out := make([]model.Message, len(msgs))
	for i, m := range msgs {
		out[i] = cloneMessage(m)
	}
	return out
}

func cloneRunDeep(r *model.Run) *model.Run {
	if r == nil {
		return nil
	}
	out := *r
	out.Events = slices.Clone(r.Events)
	if r.Checkpoint != nil {
		cp := *r.Checkpoint
		out.Checkpoint = &cp
	}
	out.Evidence = slices.Clone(r.Evidence)
	out.CorrectionIDs = slices.Clone(r.CorrectionIDs)
	out.Children = slices.Clone(r.Children)
	out.Jobs = slices.Clone(r.Jobs)
	out.Dependencies = slices.Clone(r.Dependencies)
	out.ActivityAt = cloneTimePtr(r.ActivityAt)
	out.WaitingSince = cloneTimePtr(r.WaitingSince)
	out.FinishedAt = cloneTimePtr(r.FinishedAt)
	return &out
}

func cloneCheckpoint(cp checkpoint) checkpoint {
	out := cp
	if cp.Check != nil {
		v := *cp.Check
		out.Check = &v
	}
	if cp.WaveCalls != nil {
		out.WaveCalls = make(map[string][]model.Dispatch, len(cp.WaveCalls))
		for k, v := range cp.WaveCalls {
			out.WaveCalls[k] = slices.Clone(v)
		}
	}
	out.Wave = slices.Clone(cp.Wave)
	out.Notes = slices.Clone(cp.Notes)
	out.PendingPhases = slices.Clone(cp.PendingPhases)
	return out
}

func cloneWaiters(m map[string]checkpoint) map[string]checkpoint {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]checkpoint, len(m))
	for k, v := range m {
		out[k] = cloneCheckpoint(v)
	}
	return out
}

func cloneObserverStore(st observer.Store) observer.Store {
	out := st
	out.Seen = slices.Clone(st.Seen)
	out.Known = slices.Clone(st.Known)
	if len(st.Records) > 0 {
		out.Records = make(map[string]*observer.Record, len(st.Records))
		for k, rec := range st.Records {
			if rec == nil {
				continue
			}
			r := *rec
			if rec.Card != nil {
				c := *rec.Card
				r.Card = &c
			}
			out.Records[k] = &r
		}
	}
	return out
}

func cloneReferences(m map[string][]model.Reference) map[string][]model.Reference {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string][]model.Reference, len(m))
	for k, v := range m {
		out[k] = slices.Clone(v)
	}
	return out
}
