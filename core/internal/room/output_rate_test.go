package room

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

func TestOutputStreamReconciliationSurvivesRestart(t *testing.T) {
	// Hold the next frame until the consumer has observed the first one.
	// No dependency on a locally configured model, tokens or network timing.
	next := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"reasoning_content":"this is deliberately longer than the final usage"}}]}`)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			return
		case <-next:
		}
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"ready"}}]}`)
		fmt.Fprintln(w, `data: {"usage":{"prompt_tokens":700,"completion_tokens":7,"completion_tokens_details":{"reasoning_tokens":4}}}`)
		fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	t.Setenv("TOMO_OPENAI_HARNESS", "chat")
	t.Setenv("TOMO_OPENAI_BASE_URL", server.URL)
	t.Setenv("TOMO_OPENAI_API_KEY", "local-fixture")
	dir := t.TempDir()
	s := NewService(dir, nil)
	defer s.Shutdown(context.Background())
	rm := s.CreateRoom("metrics", []model.Member{{Alias: "worker", Engine: model.EngineOpenAI, Model: "metrics-fixture"}}, "")
	events, cancel := s.SubscribeView(rm.ID)
	defer cancel()
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	if _, _, err := s.SendMessage(ctx, rm.ID, "go", "worker"); err != nil {
		t.Fatal(err)
	}
read:
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("stream closed")
			}
			if ev.Message != nil && ev.Message.Status == model.StatusStreaming && ev.Message.CompletionTokens > 7 {
				// Produce a measurable two-chunk response without relying on scheduling.
				time.Sleep(150 * time.Millisecond)
				close(next)
				break read
			}
		case <-ctx.Done():
			t.Fatal("no estimate before final usage")
		}
	}
	if _, err := s.WaitRoom(ctx, rm.ID); err != nil {
		t.Fatal(err)
	}
	check := func(s *Service) {
		t.Helper()
		rows, err := s.ListMessages(rm.ID)
		if err != nil || len(rows) < 2 {
			t.Fatal("reply unavailable")
		}
		m := rows[len(rows)-1]
		if m.Content != "ready" || m.Status != model.StatusDone || m.CompletionTokens != 7 || m.TPS != model.OutputTPS(7, m.ElapsedMS) || m.LiveTPS != 0 || m.LiveAtMS != 0 {
			t.Fatalf("unexpected completed metrics count=%d speed=%f", m.CompletionTokens, m.TPS)
		}
		u := m.Usage
		if u == nil || u.OutputTokens == nil || *u.OutputTokens != 7 || u.ReasoningTokens == nil || *u.ReasoningTokens != 4 || u.FirstOutputMS == nil || u.FirstTextMS == nil || *u.FirstOutputMS >= *u.FirstTextMS || u.GenerationTPS <= 0 || u.GenerationSource != "stream" {
			t.Fatal("generation telemetry lost")
		}
	}
	check(s)
	if err := s.ShutdownWithError(ctx); err != nil {
		t.Fatal(err)
	}
	restored := NewService(dir, nil)
	defer restored.Shutdown(context.Background())
	check(restored)
}

func TestOutputWindowTracksOnlyRecentOutput(t *testing.T) {
	start := time.Unix(100, 0)
	var w outputWindow
	for i := range 5001 {
		n := i
		if i > 2000 {
			n = 2000 + (i-2000)*2
		}
		speed := w.add(start.Add(time.Duration(i)*time.Millisecond), n, false)
		if i < 2000 && speed != 0 {
			t.Fatal("rate before warm-up", speed)
		}
		if i == 5000 && math.Abs(speed-2000) > 0.01 {
			t.Fatalf("wanted only the last 3 seconds, got %f", speed)
		}
		if len(w.points) > 31 {
			t.Fatal("unbounded delta history")
		}
	}
	if w.add(start.Add(6*time.Second), 30, true) != 0 {
		t.Fatal("usage correction counted as live output")
	}
	if w.add(start.Add(12*time.Second), 1020, true) != 0 {
		t.Fatal("stream silence consumed as a measurement")
	}
}

func TestSharedThroughputCountsEachRuntimeOnce(t *testing.T) {
	events := make(chan model.StreamEvent, 8)
	slow := make(chan model.StreamEvent)
	s := &Service{subs: map[chan model.StreamEvent]subscription{events: {view: true}, slow: {view: true}}}
	var messages [2]model.Message
	var streams [2]streamBuffer
	start := time.Unix(900, 0)
	for tick := range 31 {
		now := start.Add(time.Duration(tick) * 100 * time.Millisecond)
		for i, step := range []int{10, 20} {
			c := runtime.Chunk{CompletionTokens: (tick + 1) * step, ThinkingDelta: "private"}
			m := &messages[i]
			s.recordOutputLocked(m, &streams[i], c, now)
			streams[i].updateRate(m, c, now)
			m.CompletionTokens = c.CompletionTokens
			s.recordOutputLocked(m, &streams[i], c, now) // replayed snapshot
		}
	}
	if len(events) != 2 || len(s.subs) != 2 {
		t.Fatalf("unexpected sampling or eviction %d %d", len(events), len(s.subs))
	}
	for len(events) > 0 {
		ev := <-events
		if ev.Type != "output_rate" || ev.Message != nil || ev.RoomID != "" || ev.OutputTPS != 300 {
			t.Fatalf("wrong rate or unsafe payload %+v", ev)
		}
	}
}

func TestSharedThroughputIgnoresArrivalOrderWithinABatch(t *testing.T) {
	var g outputThroughput
	start := time.Unix(900, 0)
	samples := 0
	for i := range 81 {
		now := start.Add(time.Duration(i) * 100 * time.Millisecond)
		a, b := 10, 20
		if i%3 == 0 {
			a, b = b, a
		}
		if rate := g.add(now, a); rate != 0 {
			samples++
			if rate != 300 {
				t.Fatalf("partial batch rate %f", rate)
			}
		}
		if g.add(now.Add(2*time.Millisecond), b) != 0 {
			t.Fatal("published an unfinished batch")
		}
	}
	if samples != 7 || g.add(start.Add(time.Minute), 123) != 0 {
		t.Fatal("incorrect sampling after a gap")
	}
}

func TestOutputRatePausesForToolsAndNewRequests(t *testing.T) {
	var b streamBuffer
	now := time.Unix(100, 0)
	msg := model.Message{Content: "private", Thinking: "private"}
	for i := range 4 {
		b.updateRate(&msg, runtime.Chunk{CompletionTokens: 40 * (i + 1), ThinkingDelta: "x"}, now.Add(time.Duration(i)*time.Second))
	}
	card := model.Message{}
	if msg.LiveTPS != 40 || !syncOutputSample(&card, &msg) || card.LiveTPS != msg.LiveTPS || card.LiveAtMS != msg.LiveAtMS || card.Thinking != "" || card.Content != "" {
		t.Fatal("live card and reply disagree or contain private data")
	}
	b.updateRate(&msg, runtime.Chunk{Tool: &model.ToolRecord{State: "running"}}, now.Add(4*time.Second))
	if !b.forceCard || msg.LiveTPS != 0 || msg.LiveAtMS != 0 || !syncOutputSample(&card, &msg) || card.LiveTPS != 0 {
		t.Fatal("started tool should immediately clear the card")
	}
	msg.Trace = &model.TurnTrace{Tools: []model.ToolRecord{{State: "running"}}}
	b.applyAt(&msg, runtime.Chunk{ToolDelta: true, CompletionTokens: 200}, now.Add(4500*time.Millisecond))
	if msg.CompletionTokens != 200 || len(b.rate.points) != 0 {
		t.Fatal("streamed tool arguments should update the count without restarting the window")
	}
	msg.Trace.Tools[0].State = "completed"
	b.updateRate(&msg, runtime.Chunk{CompletionTokens: 4000, TextDelta: "x"}, now.Add(5*time.Second))
	if msg.LiveTPS != 0 || len(b.rate.points) != 1 {
		t.Fatal("tool wait retained in speed")
	}
	b.updateRate(&msg, runtime.Chunk{Request: &runtime.RequestEvent{Phase: "connect"}}, now.Add(6*time.Second))
	if len(b.rate.points) != 0 {
		t.Fatal("new request kept the previous output")
	}
}

func TestOutputHistoryRepairsOldTelemetryWithoutMutation(t *testing.T) {
	out, in := 41457, 123456
	child := model.Message{ID: "reply", RunID: "work", RoomID: "task", AuthorKind: "bot", Status: model.StatusDone,
		CompletionTokens: 77136, TPS: 372.05, ElapsedMS: 207329, Thinking: "private", Usage: &model.ModelUsage{OutputTokens: &out, InputTokens: &in}}
	card := model.Message{ID: "card", RoomID: "main", SubthreadID: "task", SubthreadStatus: "done", RunID: "work", AuthorKind: "subthread",
		CompletionTokens: 77136, TPS: 372.05, ElapsedMS: 207329}
	run := &model.Run{RunSummary: model.RunSummary{ID: "work", RoomID: "task", Status: model.RunDone, TokensUsed: in + out}, MessageID: child.ID}
	s := &Service{rooms: map[string]model.Room{"main": {ID: "main"}, "task": {ID: "task"}}, messages: map[string][]model.Message{"main": {card}, "task": {child}}, runs: map[string]*model.Run{"work": run}}
	reply, err := s.ListMessages("task")
	if err != nil {
		t.Fatal(err)
	}
	history, err := s.ListMessages("main")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []model.Message{history[0], reply[0]} {
		if m.TPS != model.OutputTPS(out, 207329) || m.CompletionTokens != out || m.Usage == nil || *m.Usage.OutputTokens != out {
			t.Fatalf("wrong old metrics %+v", m)
		}
	}
	if history[0].Usage.InputTokens != nil || history[0].Thinking != "" {
		t.Fatal("parent inherited private detail")
	}
	*history[0].Usage.OutputTokens = 1
	if out != 41457 || s.messages["main"][0].Usage != nil || s.messages["task"][0].CompletionTokens != 77136 {
		t.Fatal("read repaired the stored history in place")
	}
	_, tokens, _, speed, _, _ := subthreadLiveMetrics(run, nil)
	if tokens != 0 || speed != 0 {
		t.Fatal("used a task budget as generated output")
	}
}

func TestOutputHistoryHonorsZeroAndOnlyMatchesOwningTask(t *testing.T) {
	zero := 0
	m := model.Message{AuthorKind: "bot", RunID: "different", ID: "msg", CompletionTokens: 446, TPS: 299.73, ElapsedMS: 24818, Usage: &model.ModelUsage{OutputTokens: &zero}}
	card := model.Message{AuthorKind: "subthread", RunID: "r", SubthreadID: "child", SubthreadStatus: "done", CompletionTokens: 100, ElapsedMS: 10000}
	s := &Service{messages: map[string][]model.Message{"child": {m}, "root": {card}}, runs: map[string]*model.Run{"r": {RunSummary: model.RunSummary{ID: "r", RoomID: "child"}, MessageID: "msg"}}}
	if got := s.viewMessagesLocked("child")[0]; got.CompletionTokens != 0 || got.TPS != 0 {
		t.Fatal("zero overwritten with an estimate")
	}
	if got := s.viewMessagesLocked("root")[0]; got.Usage != nil || got.CompletionTokens != 100 || got.TPS != 10 {
		t.Fatal("unrelated run supplied card usage")
	}
}
