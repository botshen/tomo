package room

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

// Include delivery and JSON encoding as well as collecting text. Each run
// uses its own room to hold the history size constant across iterations.
func BenchmarkStreamingReply(b *testing.B) {
	const fragments = 2048
	b.ReportAllocs()
	var bytes, updates int64
	for i := 0; i < b.N; i++ {
		calls := make(controlled, 1)
		s := NewService("", calls)
		rm := s.CreateRoom("bench", []model.Member{{Alias: "dev", Engine: model.EngineDemo}}, "")
		events, closeStream := s.SubscribeView(rm.ID)
		<-events
		if _, _, err := s.SendMessage(b.Context(), rm.ID, "review", "dev"); err != nil {
			b.Fatal(err)
		}
		step := <-calls
		drain := func() {
			for len(events) > 0 {
				ev := <-events
				if ev.Type == "message_upsert" && ev.Message.AuthorKind == "bot" {
					payload, err := json.Marshal(ev)
					if err != nil {
						b.Fatal(err)
					}
					bytes += int64(len(payload))
					updates++
				}
			}
		}
		for j := 0; j < fragments; j++ {
			step.emit(runtime.Chunk{TextDelta: "片段", CompletionTokens: j + 1})
			drain()
		}
		step.answer("")
		r, err := s.WaitRun(b.Context(), step.Team.RunID, false)
		if err != nil || r.Result != strings.Repeat("片段", fragments) {
			b.Fatal("stream lost data", err)
		}
		drain()
		closeStream()
		s.Shutdown(context.Background())
	}
	b.ReportMetric(float64(bytes)/float64(b.N), "json-bytes/op")
	b.ReportMetric(float64(updates)/float64(b.N), "updates/op")
}

func TestStreamingBurstPreservesTheFinalMessage(t *testing.T) {
	s, rm, m := setupTeam(t)
	defer s.Shutdown(context.Background())
	events, cancel := s.SubscribeView(rm.ID)
	defer cancel()
	<-events
	lead := sendLead(t, s, rm, m)
	lead.emit(runtime.Chunk{Stage: "working", ThinkingDelta: "private"})
	lead.emit(runtime.Chunk{TextDelta: "old"})
	lead.emit(runtime.Chunk{Snapshot: &runtime.ReplyText{Progress: "working", Answer: "new "}})
	for i := 0; i < 512; i++ {
		lead.emit(runtime.Chunk{TextDelta: "字", CompletionTokens: i + 1})
	}
	want := "new " + strings.Repeat("字", 512)
	lead.answer("")
	r := awaitRun(t, s, lead.Team.RunID, false)
	if r.Result != want {
		t.Fatal("lost output")
	}
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	var seen int
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("a single burst overflowed the view subscription")
			}
			if ev.Type != "message_upsert" || ev.Message.AuthorKind != "bot" {
				continue
			}
			seen++
			if ev.Message.Status == model.StatusDone {
				if ev.Message.Content != want || ev.Message.Progress != "working" || ev.Message.Thinking != "private" || ev.Message.CompletionTokens != 512 {
					t.Fatal("incomplete final state")
				}
				if seen > 32 {
					t.Fatalf("tiny fragments produced %d redraws", seen)
				}
				return
			}
		case <-timeout.C:
			t.Fatal("final update not delivered")
		}
	}
}

func TestStreamFirstCharactersPauseAndCompletion(t *testing.T) {
	s, rm, m := setupTeam(t)
	defer s.Shutdown(context.Background())
	events, cancel := s.SubscribeView(rm.ID)
	defer cancel()
	<-events
	lead := sendLead(t, s, rm, m)
	first := func(content string) {
		t.Helper()
		for len(events) > 0 {
			ev := <-events
			if ev.Message != nil && ev.Message.AuthorKind == "bot" && ev.Message.Status == model.StatusStreaming && ev.Message.Content == content {
				return
			}
		}
		t.Fatalf("missing immediate partial %q", content)
	}
	lead.emit(runtime.Chunk{ThinkingDelta: "internal"})
	first("")
	lead.emit(runtime.Chunk{TextDelta: "first"})
	first("first")
	lead.emit(runtime.Chunk{TextDelta: " then "})
	lead.emit(runtime.Chunk{TextDelta: "a pause"})
	// Pull reads must not wait for the UI's next frame.
	messages, _ := s.ListMessages(rm.ID)
	if messages[len(messages)-1].Content != "first then a pause" {
		t.Fatal("stale snapshot")
	}
	limit := time.NewTimer(time.Second)
	defer limit.Stop()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("subscription dropped")
			}
			if ev.Message == nil || ev.Message.Content != "first then a pause" {
				continue
			}
			lead.emit(runtime.Chunk{TextDelta: "."})
			lead.answer("")
			awaitRun(t, s, lead.Team.RunID, false)
			if messages[len(messages)-1].Content != "first then a pause" {
				t.Fatal("previously published string mutated")
			}
			s.mu.RLock()
			_, live := s.live[lead.Team.RunID]
			s.mu.RUnlock()
			if live {
				t.Fatal("work remained after completion")
			}
			return
		case <-limit.C:
			t.Fatal("last partial stuck while the provider paused")
		}
	}
}

func TestStreamBuffersResetAtStepBoundaries(t *testing.T) {
	var b streamBuffer
	var msg model.Message
	b.apply(&msg, runtime.Chunk{TextDelta: "a", ThinkingDelta: "t", ProgressDelta: "p"})
	old := msg
	b.apply(&msg, runtime.Chunk{Snapshot: &runtime.ReplyText{Answer: "修订", Progress: "核对"}})
	b.apply(&msg, runtime.Chunk{TextDelta: "好了", ThinkingDelta: "wo", ProgressDelta: "完成"})
	if old.Content != "a" || old.Thinking != "t" || old.Progress != "p" || msg.Content != "修订好了" || msg.Progress != "核对完成" || msg.Thinking != "two" {
		t.Fatal("mixed channels")
	}
	if b.apply(&msg, runtime.Chunk{Snapshot: &runtime.ReplyText{Answer: msg.Content, Progress: msg.Progress}}) {
		t.Fatal("duplicated snapshot")
	}
	b.reset()
	msg = model.Message{}
	b.apply(&msg, runtime.Chunk{TextDelta: "new", ThinkingDelta: "new", ProgressDelta: "new"})
	if msg.Content != "new" || msg.Thinking != "new" || msg.Progress != "new" {
		t.Fatal("cross-step data")
	}
}
