package room

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

func TestSilentReadOnlyReviewReconnectsAndPersistsTrace(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Messages []struct{ Content string } }
		if json.NewDecoder(r.Body).Decode(&payload) != nil {
			t.Error("invalid request")
			return
		}
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		case 2:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"private-id","function":{"name":"tomo_files","arguments":"{\"action\":\"read\",\"path\":\"sample.go\"}"}}]}}]}`+"\n\ndata: [DONE]\n\n")
			return
		case 3:
			if len(payload.Messages) < 4 || !strings.Contains(payload.Messages[3].Content, "1:marker-not-for-logs") {
				t.Error("source unavailable")
			}
		case 4:
			if !strings.Contains(payload.Messages[1].Content, "evidence returned") {
				t.Error("missing handback")
			}
		default:
			t.Error("unexpected replay")
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"evidence returned"}}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("TOMO_OPENAI_BASE_URL", srv.URL+"/private-route")
	t.Setenv("TOMO_OPENAI_API_KEY", "private-key")
	dir, repo := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "sample.go"), []byte("marker-not-for-logs"), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewService(dir, nil)
	s.idleLimit = 300 * time.Millisecond
	rm := s.CreateRoom("test", []model.Member{{Alias: "Lead", Engine: model.EngineOpenAI, Model: "test", IsSteward: true}, {Alias: "A", Engine: model.EngineOpenAI, Model: "review"}}, repo)
	batch, err := s.Delegate(t.Context(), rm.ID, "", "join", model.Plan{Tasks: []model.Assignment{{Member: "A", Prompt: "review", ReadOnly: true}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	parent := awaitRun(t, s, batch.Run.ID, false)
	if calls.Load() != 4 || parent.Status != model.RunDone {
		t.Fatalf("requests %d, status %s", calls.Load(), parent.Status)
	}
	restored := NewService(dir, nil)
	child, err := restored.GetRun(parent.Children[0])
	if err != nil || child.Recoveries != 1 {
		t.Fatalf("recovery %d %v", child.Recoveries, err)
	}
	rows, _ := restored.ListMessages(child.RoomID)
	for _, m := range rows {
		if m.AuthorKind != "bot" {
			continue
		}
		tr := m.Trace
		if tr == nil || len(tr.Requests) != 3 || len(tr.Tools) != 1 {
			t.Fatalf("missing records %+v", tr)
		}
		if tr.Requests[0].Issue != "idle_timeout" || tr.Requests[0].Phase != "headers" || tr.Requests[1].Attempt != 2 || tr.Requests[2].FirstMS == nil || tr.Requests[2].Status != 200 {
			t.Fatalf("requests %+v", tr.Requests)
		}
		if tr.Tools[0].Target != "read sample.go" || tr.Tools[0].State != "completed" || tr.Tools[0].ElapsedMS == nil {
			t.Fatal(tr.Tools)
		}
		data, _ := json.Marshal(tr)
		if strings.Contains(string(data), "private-") || strings.Contains(string(data), "marker-not-for-logs") {
			t.Fatal("sensitive trace")
		}
		return
	}
	t.Fatal("no persisted reviewer message")
}

func TestIdleCannotReplayActivity(t *testing.T) {
	for _, chunk := range []runtime.Chunk{{ThinkingDelta: "partial"}, {Tool: &model.ToolRecord{Name: "read", State: "running"}}, {ExternalAction: true}} {
		s, rm, calls := setupTeam(t)
		lead := sendLead(t, s, rm, calls)
		_, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","title":"review","prompt":"read","context":"empty","read_only":true}]}`))
		if err != nil {
			t.Fatal(err)
		}
		lead.answer("")
		child := calls.next(t)
		child.emit(chunk)
		child.finish <- errStepIdle
		next := calls.next(t)
		if next.Team.RunID != lead.Team.RunID {
			t.Fatal("replayed a non-silent request")
		}
		next.answer("review unavailable")
		awaitRun(t, s, lead.Team.RunID, false)
	}
}

func TestTraceInterleavedThoughtsPlanAndToolDetails(t *testing.T) {
	m := &model.Message{ID: "m1", RoomID: "rm1"}
	beginTrace(m, model.Member{Engine: model.EnginePi, Model: "deepseek"})

	// Pass 1 thinking (with emoji to verify UTF-16 code-unit offsets)
	d1 := "先看🔍代码"
	traceChunk(m, runtime.Chunk{ThinkingDelta: d1})
	m.Thinking += d1
	d2 := "再检查测试"
	traceChunk(m, runtime.Chunk{ThinkingDelta: d2})
	m.Thinking += d2

	// Tool 1 with ephemeral detail
	tool1 := &model.ToolRecord{ID: "t1", Name: "edit", Target: "bridge.go", Added: 5, Removed: 2, HasDetail: true, State: "running"}
	traceChunk(m, runtime.Chunk{
		Tool:       tool1,
		ToolDetail: &model.ToolDetail{Kind: "diff", Diff: "- old\n+ new"},
		Plan:       []model.PlanStep{{Label: "Fix bridge", Status: "completed"}, {Label: "Add UI", Status: "in_progress"}},
	})
	traceChunk(m, runtime.Chunk{
		Tool: &model.ToolRecord{ID: "t1", Name: "edit", State: "completed"},
	})

	// Pass 2 thinking after tool 1
	d3 := "修改完成，准备验证"
	traceChunk(m, runtime.Chunk{ThinkingDelta: d3})
	m.Thinking += d3

	if m.Trace == nil || len(m.Trace.Thoughts) != 2 {
		t.Fatalf("expected 2 interleaved thought spans, got %+v", m.Trace)
	}
	if m.Trace.Thoughts[0].Start != 0 || m.Trace.Thoughts[0].End != utf16Len(d1+d2) || m.Trace.Thoughts[0].AfterTool != 0 {
		t.Fatalf("bad span 0: %+v", m.Trace.Thoughts[0])
	}
	if m.Trace.Thoughts[1].Start != utf16Len(d1+d2) || m.Trace.Thoughts[1].End != utf16Len(d1+d2+d3) || m.Trace.Thoughts[1].AfterTool != 1 {
		t.Fatalf("bad span 1: %+v", m.Trace.Thoughts[1])
	}
	if len(m.Trace.Plan) != 2 || m.Trace.Plan[0].Status != "completed" {
		t.Fatalf("missing plan steps: %+v", m.Trace.Plan)
	}
	// TurnTrace JSON must not contain ephemeral diff content.
	raw, _ := json.Marshal(m.Trace)
	if strings.Contains(string(raw), "+ new") {
		t.Fatalf("ephemeral diff leaked into TurnTrace JSON: %s", raw)
	}
	// Service.ToolDetail returns the in-memory diff on demand.
	var svc *Service
	det, ok := svc.ToolDetail("rm1", "m1", "t1")
	if !ok || det.Diff != "- old\n+ new" {
		t.Fatalf("expected in-memory tool detail, got ok=%v det=%+v", ok, det)
	}
}

func TestSubthreadLiveMetricsExtractsSafeOverview(t *testing.T) {
	started := time.Now().Add(-30 * time.Second)
	r := &model.Run{RunSummary: model.RunSummary{ID: "run_1", Status: model.RunRunning}, CreatedAt: started}
	m := &model.Message{
		ID:               "msg_1",
		CreatedAt:        started,
		CompletionTokens: 9100,
		Thinking:         "private reasoning must never leak",
		Trace: &model.TurnTrace{
			Tools: []model.ToolRecord{
				{ID: "1", Name: "read", Target: "read api.ts", State: "completed"},
				{ID: "2", Name: "edit", Target: "bridge.go", Added: 12, Removed: 3, State: "running"},
			},
		},
	}
	ts, toks, _, _, tools, overview := subthreadLiveMetrics(r, m)
	if ts == nil || toks != 9100 || tools != 2 {
		t.Fatalf("unexpected live metrics: ts=%v toks=%d tools=%d", ts, toks, tools)
	}
	if overview != "正在修改 bridge.go +12 -3" || strings.Contains(overview, "private") {
		t.Fatalf("unexpected overview: %q", overview)
	}
}
