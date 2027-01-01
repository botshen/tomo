package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
)

func TestProviderFailureClassification(t *testing.T) {
	for _, tc := range []struct{ reason, issue string }{
		{"ACP error -32602: Unknown model ID: example-403", "model"},
		{"model 'test' not found", "model"},
		{"model x does not exist", "model"},
		{"API 404: router not found", "unknown"},
		{"model-401-snapshot failed, request_id=503", "unknown"},
		{"unexpected status 401 Unauthorized", "auth"},
		{"Codex 登录验证失败（401）。请确认本机已登录后重试。", "auth"},
		{"请先在本地登录这个 ACP 智能体后重试", "auth"},
		{"HTTP 403 permission denied: model not found", "permission"},
		{"API 429: timeout", "capacity"},
		{"rate_limit_exceeded", "capacity"},
		{"Failed to fetch availableModels: unexpected EOF", "catalog"},
		{"read: EOF", "transport"},
		{"API 503", "transport"},
		{"API 504", "timeout"},
		{"context deadline exceeded", "timeout"},
		{"context_length_exceeded", "limit"},
		{"未找到本地 claude CLI，请先安装或切换其他引擎", "missing"},
		{"当前权限未允许该操作，模型未返回其他结果", "permission"},
	} {
		got := Diagnose(errors.New(tc.reason))
		if got.Issue != tc.issue || got.BeforeWork {
			t.Errorf("%q: %+v, want %s beforeWork=false", tc.reason, got, tc.issue)
		}
	}
	err := fmt.Errorf("connect: %w", SetupError(io.ErrUnexpectedEOF))
	if f := Diagnose(err); f.Issue != "transport" || !f.BeforeWork || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("wrapped error: %+v", f)
	}
}

func TestRemovedEndpointCannotFallThroughToDefaultProvider(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("a named endpoint fell through to an unrelated service")
	}))
	defer server.Close()
	t.Setenv("TOMO_OPENAI_BASE_URL", server.URL)
	t.Setenv("TOMO_OPENAI_API_KEY", "fixture")
	r := new(MultiRunner)
	_, err := r.Run(t.Context(), Request{Member: model.Member{Engine: model.EngineOpenAI, EndpointID: "deleted"}}, func(Chunk) {})
	if f := Diagnose(err); !f.BeforeWork || f.Issue != "model" {
		t.Fatal(f)
	}
	t.Setenv("TOMO_OPENAI_API_KEY", "")
	_, err = r.Run(t.Context(), Request{Member: model.Member{Engine: model.EngineOpenAI}}, func(Chunk) {})
	if f := Diagnose(err); !f.BeforeWork || f.Issue != "auth" {
		t.Fatal(f)
	}
}

func TestHTTPFailureSignals(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	if retryAfter("8", now) != 8*time.Second || retryAfter(now.Add(13*time.Second).Format(http.TimeFormat), now) != 13*time.Second ||
		retryAfter("tomorrow", now) != 0 || retryAfter("99999999", now) < time.Minute {
		t.Fatal("bad retry time")
	}
	for _, tc := range []struct {
		code        int
		body, issue string
	}{
		{401, "invalid api key", "auth"}, {403, "tool timeout", "permission"}, {429, "quota", "capacity"},
		{400, "unknown model ID for tool call", "model"}, {404, "model_not_found", "model"},
		{422, "invalid tool schema", "unknown"}, {400, "tools unsupported", "unknown"},
		{404, "endpoint not found", "unknown"}, {503, "offline", "transport"}, {502, "bad gateway", "transport"},
	} {
		t.Run(fmt.Sprint(tc.code, tc.issue), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "9")
				w.WriteHeader(tc.code)
				fmt.Fprintf(w, `{"error":{"message":"%s private-marker"}}`, tc.body)
			}))
			defer server.Close()
			for _, ollama := range []bool{false, true} {
				_, err := runHTTPChat(t.Context(), Request{Team: &Team{}}, func(Chunk) {}, time.Now(), server.URL, "local", "", ollama)
				if f := Diagnose(err); f.Issue != tc.issue || !f.BeforeWork || f.RetryAfter != 9*time.Second ||
					strings.Contains(err.Error(), "private-marker") {
					t.Fatalf("unexpected status or unsafe body: %+v", f)
				}
			}
		})
	}
	f := Diagnose(chatFailure(httpFailure(503, nil, ""), 1, true))
	if !f.AfterTools || f.BeforeWork {
		t.Fatal("a follow-up request after tools became replayable")
	}
	var stream chatStream
	if err := stream.read(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"unfinished\"}}]}\n\n"), false, func(Chunk) {}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("partial reply accepted: %v", err)
	}
}

// In-memory JSON-RPC only. No subprocess, installed CLI, remote catalogue,
// account or network is used to exercise session negotiation.
type fakeModelRPC struct {
	c         *acpClient
	info      string
	switchErr error
	methods   []string
}

func (*fakeModelRPC) Close() error { return nil }
func (w *fakeModelRPC) Write(data []byte) (int, error) {
	var req struct {
		ID     int64
		Method string
		Params struct{ ConfigID, Value, ModelID string }
	}
	if err := json.Unmarshal(data, &req); err != nil {
		return 0, err
	}
	result := acpRPCResult{Result: json.RawMessage(`{}`)}
	action := req.Method
	switch req.Method {
	case "session/new":
		result.Result = json.RawMessage(w.info)
	case "session/set_config_option":
		action += ":" + req.Params.ConfigID + "=" + req.Params.Value
		result.Err = w.switchErr
	case "session/set_model":
		action += ":" + req.Params.ModelID
		result.Err = w.switchErr
	}
	w.methods = append(w.methods, action)
	w.c.pendingMu.Lock()
	ch := w.c.pending[req.ID]
	delete(w.c.pending, req.ID)
	w.c.pendingMu.Unlock()
	ch <- result
	return len(data), nil
}

func fakeModelClient(registered bool) (*acpClient, *fakeModelRPC) {
	c := newACPClient("no-such-fixture")
	w := &fakeModelRPC{c: c}
	c.started, c.restricted, c.registered, c.stdin = true, true, registered, w
	return c, w
}

func TestModelSessionNegotiationNoProbe(t *testing.T) {
	for _, tc := range []struct {
		name        string
		registered  bool
		info, issue string
		calls       []string
	}{
		{"no catalog", false, `{}`, "catalog", nil},
		{"explicit empty", true, `{"models":{"availableModels":[]}}`, "catalog", nil},
		{"empty config", true, `{"configOptions":[{"id":"model","options":[]}]}`, "catalog", nil},
		{"stale current", false, `{"configOptions":[{"id":"model","currentValue":"blue","options":[]}]}`, "catalog", nil},
		{"unrelated settings", false, `{"configOptions":[{"id":"flags","currentValue":true,"options":[{"value":true}]},{"id":"model","currentValue":"blue"}]}`, "", []string{"session/prompt"}},
		{"absent", false, `{"configOptions":[{"id":"model","currentValue":"other","options":[{"value":"other"}]}]}`, "model", nil},
		{"registered absent", true, `{"models":{"availableModels":[{"modelId":"other"}]}}`, "model", nil},
		{"grouped", true, `{"configOptions":[{"id":"llm","category":"model","options":[{"group":"Provider","options":[{"value":"blue"}]}]}]}`, "", []string{"session/set_config_option:llm=blue", "session/prompt"}},
		{"registered legacy", true, `{}`, "", []string{"session/set_model:blue", "session/prompt"}},
		{"current", false, `{"configOptions":[{"id":"model","currentValue":"blue"}]}`, "", []string{"session/prompt"}},
		{"legacy level", false, `{"models":{"availableModels":[{"modelId":"blue-high"}]}}`, "", []string{"session/set_model:blue-high", "session/prompt"}},
		{"separate level", false, `{"configOptions":[{"id":"model","currentValue":"other","options":[{"value":"blue"}]},{"id":"thought_level","currentValue":"low","options":[{"value":"high"}]}],"models":{"availableModels":[{"modelId":"blue-high"}]}}`, "", []string{"session/set_config_option:model=blue", "session/set_config_option:thought_level=high", "session/prompt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w := fakeModelClient(tc.registered)
			w.info = `{"sessionId":"one","extra":0,` + tc.info[1:]
			if tc.info == "{}" {
				w.info = `{"sessionId":"one"}`
			}
			_, err := c.RunTurn(t.Context(), Request{Member: model.Member{Model: "blue", Effort: "high"}}, func(Chunk) {})
			if f := Diagnose(err); f.Issue != tc.issue || f.BeforeWork != (tc.issue != "") ||
				!slices.Equal(w.methods, append([]string{"session/new"}, tc.calls...)) || (err != nil && len(c.sessions) != 0) {
				t.Fatalf("failure=%+v calls=%v cache=%d", f, w.methods, len(c.sessions))
			}
		})
	}
}

func TestCatalogFailureOnlyRetiresAnIdleConnection(t *testing.T) {
	for _, state := range []string{"idle", "active", "cached"} {
		t.Run(state, func(t *testing.T) {
			c, w := fakeModelClient(false)
			r := &MultiRunner{agyACP: c, agyWorker: c}
			if state == "active" {
				c.inUse++ // another turn still negotiating session/new
			}
			if state == "cached" {
				c.sessions["another"] = &acpSessionState{sessionID: "keep"}
			}
			w.info = `{"sessionId":"broken","configOptions":[]}`
			_, err := r.Run(t.Context(), Request{Member: model.Member{Engine: model.EngineAntigravity, Model: "blue"}}, func(Chunk) {})
			f := Diagnose(err)
			if !f.BeforeWork || f.Issue != "catalog" || c.started != (state != "idle") || !slices.Equal(w.methods, []string{"session/new"}) {
				t.Fatalf("failure=%+v active=%t calls=%v", f, c.started, w.methods)
			}
		})
	}
}

func TestSwitchingSelectorsDoesNotReuseStaleACPModel(t *testing.T) {
	c, w := fakeModelClient(false)
	c.restricted = false
	w.info = `{"sessionId":"one","configOptions":[{"id":"model","currentValue":"blue","options":[{"value":"blue"}]}],"models":{"availableModels":[{"modelId":"red-high"}]}}`
	for _, name := range []string{"blue", "red", "blue", "blue"} {
		req := Request{Member: model.Member{Model: name, Effort: "high"}}
		if _, err := c.RunTurn(t.Context(), req, func(Chunk) {}); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(w.methods, []string{"session/new", "session/prompt", "session/set_model:red-high", "session/prompt",
		"session/set_config_option:model=blue", "session/prompt", "session/prompt"}) {
		t.Fatal(w.methods)
	}
}

func TestBadACPModelSessionIsDiscardedLocally(t *testing.T) {
	c, w := fakeModelClient(false)
	c.sessions["unrelated"] = &acpSessionState{sessionID: "protected"}
	req := Request{Room: model.Room{ID: "r"}, Member: model.Member{ID: "m", Model: "blue"}}
	run := func() error {
		_, err := c.RunTurn(context.Background(), req, func(Chunk) {})
		return err
	}
	w.info = `{"sessionId":"old","configOptions":[{"id":"model","currentValue":"blue","options":[{"value":"red"},{"value":"blue"}]}]}`
	if err := run(); err != nil {
		t.Fatal(err)
	}
	req.Member.Model = "red"
	w.switchErr = errors.New("connection reset by peer")
	if f := Diagnose(run()); f.Issue != "transport" || !f.BeforeWork || len(c.sessions) != 1 || c.sessions["unrelated"] == nil {
		t.Fatal(f)
	}
	w.info = `{"sessionId":"fresh","configOptions":[{"id":"model","currentValue":"red"}]}`
	w.switchErr = nil
	if err := run(); err != nil || c.sessions["r:m"].sessionID != "fresh" ||
		!slices.Equal(w.methods, []string{"session/new", "session/prompt", "session/set_config_option:model=red", "session/new", "session/prompt"}) {
		t.Fatal(err, w.methods)
	}
}
