package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
)

func TestHTTPChatGracefulWrapUp(t *testing.T) {
	origMax := chatSourceMaxRounds
	chatSourceMaxRounds = 6
	t.Cleanup(func() { chatSourceMaxRounds = origMax })

	var rounds atomic.Int32
	var sawBudgetHint atomic.Bool
	var sawWrapUp atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := rounds.Add(1)
		var body struct {
			ToolChoice any `json:"tool_choice"`
			Messages   []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		for _, m := range body.Messages {
			if m.Role == "user" && strings.Contains(m.Content, "系统提示：") {
				sawBudgetHint.Store(true)
			}
			if m.Role == "tool" && strings.Contains(m.Content, "系统提示：") {
				t.Errorf("budgetHint must never be appended to tool message content")
			}
		}
		if body.ToolChoice == "none" {
			sawWrapUp.Store(true)
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"final review verdict"}}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c%d","function":{"name":"tomo_files","arguments":"{\"action\":\"read\",\"path\":\"file%d.go\"}"}}]}}]}`+"\n\ndata: [DONE]\n\n", n, n)
	}))
	defer srv.Close()

	req := Request{
		Room: model.Room{WorkDir: t.TempDir(), Delegated: true},
		Team: &Team{ParentID: "parent", Call: func(name string, raw json.RawMessage) (string, error) {
			return "1:package main", nil
		}},
	}
	var reply string
	_, err := runHTTPChat(t.Context(), req, func(c Chunk) { reply += c.TextDelta }, time.Now(), srv.URL, "deepseek", "", false)
	if err != nil {
		t.Fatalf("expected graceful wrap-up success, got err: %v", err)
	}
	if reply != "final review verdict" {
		t.Fatalf("unexpected reply: %q", reply)
	}
	if !sawBudgetHint.Load() || !sawWrapUp.Load() {
		t.Fatalf("expected budget hint (%v) and wrap-up (%v)", sawBudgetHint.Load(), sawWrapUp.Load())
	}
	if rounds.Load() != 7 {
		t.Fatalf("expected 6 tool rounds + 1 wrap-up round, got %d", rounds.Load())
	}
}

func TestHTTPChatStreamIdleTimeoutAndRetry(t *testing.T) {
	origIdle := chatStreamIdleTimeout
	origBackoff := chatRetryBackoff
	chatStreamIdleTimeout = 80 * time.Millisecond
	chatRetryBackoff = 10 * time.Millisecond
	t.Cleanup(func() {
		chatStreamIdleTimeout = origIdle
		chatRetryBackoff = origBackoff
	})

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if n == 1 {
			// Hang silently until idle timeout closes the connection.
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			return
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"recovered"}}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	var reply string
	_, err := runHTTPChat(t.Context(), Request{}, func(c Chunk) { reply += c.TextDelta }, time.Now(), srv.URL, "deepseek", "", false)
	if err != nil || reply != "recovered" {
		t.Fatalf("expected retry recovery, got err=%v reply=%q calls=%d", err, reply, calls.Load())
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 attempts, got %d", calls.Load())
	}
}

func TestHTTPChatEndpointConcurrencyLimit(t *testing.T) {
	origLimit := chatEndpointConcurrency
	chatEndpointConcurrency = 2
	t.Cleanup(func() { chatEndpointConcurrency = origLimit })

	var inFlight, maxInFlight atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(60 * time.Millisecond)
		inFlight.Add(-1)
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"ok"}}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := runHTTPChat(t.Context(), Request{}, func(Chunk) {}, time.Now(), srv.URL, "deepseek", "", false)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if maxInFlight.Load() > 2 {
		t.Fatalf("endpoint concurrency exceeded limit 2: got %d", maxInFlight.Load())
	}
}

func TestRepairToolCallArgs(t *testing.T) {
	repaired := repairToolCallArgs("tomo_files", "```json\n{\"action\":\"read\",\"file_path\":\"core/main.go\",\"start_line\":\"42\",\"end_line\":80,\"limit\":50}\n```")
	var got map[string]any
	if err := json.Unmarshal([]byte(repaired), &got); err != nil {
		t.Fatal(err)
	}
	if got["path"] != "core/main.go" || got["line"] != float64(42) || got["limit"] != float64(50) {
		t.Fatalf("unexpected repaired args: %#v", got)
	}
	if _, ok := got["end_line"]; ok {
		t.Fatalf("expected benign end_line stripped: %#v", got)
	}

	// end_line without explicit limit derives limit = end_line - line + 1.
	spanRepaired := repairToolCallArgs("tomo_files", `{"action":"read","file_path":"a.go","start_line":10,"end_line":29}`)
	var gotSpan map[string]any
	if err := json.Unmarshal([]byte(spanRepaired), &gotSpan); err != nil {
		t.Fatal(err)
	}
	if gotSpan["line"] != float64(10) || gotSpan["limit"] != float64(20) {
		t.Fatalf("expected derived limit=20 from end_line=29, got %#v", gotSpan)
	}

	// Default path "." for search with pattern alias.
	searchRepaired := repairToolCallArgs("tomo_files", `{"action":"search","pattern":"runHTTPChat"}`)
	var gotSearch map[string]any
	if err := json.Unmarshal([]byte(searchRepaired), &gotSearch); err != nil {
		t.Fatal(err)
	}
	if gotSearch["path"] != "." || gotSearch["query"] != "runHTTPChat" {
		t.Fatalf("unexpected search repair: %#v", gotSearch)
	}

	// Never strip non-benign unknown fields like command.
	unsafe := repairToolCallArgs("tomo_files", `{"action":"read","path":"sample","command":"ls"}`)
	if !strings.Contains(unsafe, `"command"`) {
		t.Fatalf("unexpectedly stripped non-benign field: %s", unsafe)
	}
}

func TestHTTPChatDoomLoopBreaksToWrapUp(t *testing.T) {
	origMax := chatSourceMaxRounds
	origErrLimit := chatDoomErrorLimit
	chatSourceMaxRounds = 20
	chatDoomErrorLimit = 3
	t.Cleanup(func() {
		chatSourceMaxRounds = origMax
		chatDoomErrorLimit = origErrLimit
	})

	var rounds atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := rounds.Add(1)
		var body struct {
			ToolChoice any `json:"tool_choice"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.ToolChoice == "none" {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"wrapped after errors"}}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"e%d","function":{"name":"tomo_files","arguments":"{\"action\":\"read\",\"path\":\"bad%d.go\"}"}}]}}]}`+"\n\ndata: [DONE]\n\n", n, n)
	}))
	defer srv.Close()

	req := Request{
		Room: model.Room{WorkDir: t.TempDir(), Delegated: true},
		Team: &Team{ParentID: "parent", Call: func(name string, raw json.RawMessage) (string, error) {
			return "", fmt.Errorf("missing file")
		}},
	}
	var reply string
	_, err := runHTTPChat(t.Context(), req, func(c Chunk) { reply += c.TextDelta }, time.Now(), srv.URL, "deepseek", "", false)
	if err != nil || reply != "wrapped after errors" {
		t.Fatalf("expected doom-loop wrap-up, got err=%v reply=%q", err, reply)
	}
	if rounds.Load() != 4 {
		t.Fatalf("expected 3 failing rounds + 1 wrap-up = 4 rounds, got %d", rounds.Load())
	}
}

func TestHTTPChatContextCompactionAndTokenBudget(t *testing.T) {
	origCompact := chatContextCompactChars
	origKeep := chatKeepRecentToolMsgs
	origBudget := chatTurnTokenBudget
	chatContextCompactChars = 3000
	chatKeepRecentToolMsgs = 1
	chatTurnTokenBudget = 10000
	t.Cleanup(func() {
		chatContextCompactChars = origCompact
		chatKeepRecentToolMsgs = origKeep
		chatTurnTokenBudget = origBudget
	})

	var sawFolded atomic.Bool
	var rounds atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := rounds.Add(1)
		var body struct {
			ToolChoice any `json:"tool_choice"`
			Messages   []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, m := range body.Messages {
			if m.Role == "tool" && strings.Contains(m.Content, "已折叠较早工具输出") {
				sawFolded.Store(true)
			}
		}
		if body.ToolChoice == "none" {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"budget wrap-up"}}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		// Emit usage that crosses the 10k token budget on round 3.
		fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"b%d","function":{"name":"tomo_files","arguments":"{\"action\":\"read\",\"path\":\"f%d.go\"}"}}]}}],"usage":{"prompt_tokens":3500,"completion_tokens":500}}`+"\n\ndata: [DONE]\n\n", n, n)
	}))
	defer srv.Close()

	largeBody := strings.Repeat("x", 2500)
	req := Request{
		Room: model.Room{WorkDir: t.TempDir(), Delegated: true},
		Team: &Team{ParentID: "parent", Call: func(name string, raw json.RawMessage) (string, error) {
			return largeBody, nil
		}},
	}
	var reply string
	res, err := runHTTPChat(t.Context(), req, func(c Chunk) { reply += c.TextDelta }, time.Now(), srv.URL, "deepseek", "", false)
	if err != nil || reply != "budget wrap-up" {
		t.Fatalf("expected token budget wrap-up, got err=%v reply=%q", err, reply)
	}
	if !sawFolded.Load() {
		t.Fatal("expected earlier large tool output to be compacted before later rounds")
	}
	if res.Usage == nil || res.Usage.Compactions == nil || *res.Usage.Compactions < 1 {
		t.Fatalf("expected compaction counter recorded, got usage=%+v", res.Usage)
	}
	if rounds.Load() != 4 {
		t.Fatalf("expected 3 rounds (12k >= 10k budget) + 1 wrap-up = 4 rounds, got %d", rounds.Load())
	}
}

func TestHTTPChatReasoningEmitsLiveTokensAndFreshConns(t *testing.T) {
	var addrsMu sync.Mutex
	var remoteAddrs []string
	var rounds atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addrsMu.Lock()
		remoteAddrs = append(remoteAddrs, r.RemoteAddr)
		addrsMu.Unlock()
		if rounds.Add(1) == 1 {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning_content":"deep step-by-step analysis of policy.go","tool_calls":[{"index":0,"id":"c1","function":{"name":"tomo_files","arguments":"{\"action\":\"read\",\"path\":\"a.go\"}"}}]}}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"VERDICT: APPROVE"}}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	var maxLiveTokens int
	var sawWaitingStage bool
	req := Request{
		Room: model.Room{WorkDir: t.TempDir(), Delegated: true},
		Team: &Team{ParentID: "parent", Call: func(name string, raw json.RawMessage) (string, error) {
			return "ok", nil
		}},
	}
	_, err := runHTTPChat(t.Context(), req, func(c Chunk) {
		if strings.Contains(c.Stage, "正在等待模型响应") {
			sawWaitingStage = true
		}
		if c.CompletionTokens > maxLiveTokens {
			maxLiveTokens = c.CompletionTokens
		}
	}, time.Now(), srv.URL, "deepseek", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(remoteAddrs) != 2 || remoteAddrs[0] == remoteAddrs[1] {
		t.Fatalf("expected fresh TCP connection per SSE round to prevent stale keep-alive hangs, got addrs=%v", remoteAddrs)
	}
	if !sawWaitingStage {
		t.Fatal("expected waiting stage emitted before request")
	}
	if maxLiveTokens <= 0 {
		t.Fatalf("expected live completion tokens emitted during reasoning/content, got %d", maxLiveTokens)
	}
}

func TestChatLoopGuardMaxRepeatStepsSemantics(t *testing.T) {
	// max_repeat_steps=1 must NOT trip on the very first distinct tool call,
	// and must trip on the 2nd identical consecutive tool call (> 1).
	g1 := newChatLoopGuard(10, 1)
	m := &usageMeter{}
	c1 := []chatCall{{name: "tomo_files", args: `{"action":"read","path":"a.go"}`}}
	g1.recordRound(c1, false)
	if _, _, stop := g1.stopReason(0, m, 0); stop {
		t.Fatal("max_repeat_steps=1 tripped on first normal tool call")
	}
	g1.recordRound(c1, false)
	if _, _, stop := g1.stopReason(1, m, 0); !stop {
		t.Fatal("max_repeat_steps=1 did not trip on 2nd consecutive identical call")
	}

	// max_repeat_steps=3 allows 3 consecutive identical calls and trips on the 4th.
	g3 := newChatLoopGuard(10, 3)
	for i := range 3 {
		g3.recordRound(c1, false)
		if _, _, stop := g3.stopReason(i, m, 0); stop {
			t.Fatalf("max_repeat_steps=3 tripped early on round %d", i+1)
		}
	}
	g3.recordRound(c1, false)
	if _, _, stop := g3.stopReason(3, m, 0); !stop {
		t.Fatal("max_repeat_steps=3 did not trip on 4th consecutive identical call")
	}
}
