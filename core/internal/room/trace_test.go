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
