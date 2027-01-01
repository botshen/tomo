package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
)

func TestChatAPIFunctionsAndStreamIntegrity(t *testing.T) {
	for _, style := range []string{"sse", "ndjson", "partial", "rejected"} {
		t.Run(style, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Messages []struct{ Content string }
					Tools    []any
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 2 {
					t.Error("invalid payload")
					return
				}
				prompt := body.Messages[1].Content
				if !strings.Contains(prompt, "latest") || !strings.Contains(prompt, "transferred") || strings.Contains(prompt, "PRIVATE") {
					t.Error("prompt contents")
				}
				if style == "rejected" {
					if len(body.Tools) > 0 {
						http.Error(w, "tools unsupported", 400)
						return
					}
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"plain\"}}]}\n\ndata: [DONE]\n\n")
					return
				}
				if len(body.Tools) == 0 {
					t.Error("no functions")
				}
				if style == "ndjson" {
					fmt.Fprintln(w, `{"message":{"tool_calls":[{"function":{"name":"tomo_ask_user","arguments":{"question":"color?"}}}]},"done":true}`)
					return
				}
				for _, p := range []string{`{"question"`, `:"color?"}`} {
					fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"x","function":{"name":"tomo_ask_user","arguments":%q}}]}}]}`+"\n\n", p)
				}
				if style != "partial" {
					fmt.Fprint(w, "data: [DONE]\n\n")
				}
			}))
			defer srv.Close()
			called := 0
			req := Request{Prompt: "latest", History: []model.Message{{Status: model.StatusDone, AuthorKind: "bot", Thinking: "PRIVATE"}}, References: []model.Reference{{Text: "transferred"}},
				Team: &Team{Grant: "PRIVATE", CanDelegate: true, Call: func(name string, raw json.RawMessage) (string, error) {
					called++
					if name != "tomo_ask_user" || string(raw) != `{"question":"color?"}` {
						t.Fatal(name, string(raw))
					}
					return "{}", nil
				}}}
			var reply string
			_, err := runHTTPChat(t.Context(), req, func(c Chunk) { reply += c.TextDelta }, time.Now(), srv.URL, "local", "", style == "ndjson")
			if style == "partial" {
				if err == nil || called != 0 {
					t.Fatal("partial tool call executed")
				}
			} else if style == "rejected" {
				if err != nil || called != 0 || reply != "plain" {
					t.Fatal("lost fallback", err)
				}
			} else if err != nil || called != 1 {
				t.Fatal("wrong tool callbacks", err, called)
			}
		})
	}
}

func TestPromptPreservesParallelUpdatesAndHidesSkippedContent(t *testing.T) {
	req := Request{InputID: "current", Prompt: "my request", Member: model.Member{ID: "m"}, History: []model.Message{
		{ID: "cursor", Status: model.StatusDone, AuthorKind: "user", Content: "old"},
		{ID: "mine", Status: model.StatusDone, AuthorKind: "bot", MemberID: "m", Content: "own"},
		{ID: "other", Status: model.StatusDone, AuthorKind: "bot", MemberID: "peer", AuthorName: "Alice", Content: "completed after fanout"},
		{ID: "pending", Status: model.StatusDone, AuthorKind: "user", Content: "pending", Delivery: "queued"},
		{ID: "current", Status: model.StatusDone, AuthorKind: "user", Content: "my request"},
		{ID: "placeholder", Status: model.StatusWaiting, AuthorKind: "bot", Content: "stale"},
	}}
	text := buildACPPrompt(req, false, "cursor")
	if deliveredCursor(req, "cursor") != "current" || strings.Count(text, "my request") != 1 || !strings.Contains(text, "Alice: completed after fanout") {
		t.Fatal(text)
	}
	for _, forbidden := range []string{"old", "own", "pending", "stale"} {
		if strings.Contains(text, forbidden) {
			t.Fatal(text)
		}
	}
}

func TestCodexDynamicCallsAreBoundToLiveTurnAndDeclineWorkerWrites(t *testing.T) {
	c := newCodexAppClient()
	invoked := 0
	team := &Team{CanDelegate: true, ParentID: "parent", Call: func(name string, raw json.RawMessage) (string, error) {
		invoked++
		if name != "tomo_delegate" || string(raw) != "{}" {
			t.Error("bad args")
		}
		return "accepted", nil
	}}
	c.turns["thread"] = &codexTurnState{turnID: "one", team: team, restricted: true}
	for _, turn := range []string{"two", "one"} {
		w := new(rpcBuffer)
		c.stdin = w
		c.handleServerRequest(json.RawMessage(`"q"`), "item/tool/call", []byte(fmt.Sprintf(`{"threadId":"thread","turnId":%q,"callId":"call","tool":"tomo_delegate","arguments":{}}`, turn)))
		if strings.Contains(w.String(), "accepted") != (turn == "one") {
			t.Fatal(w.String())
		}
	}
	if invoked != 1 {
		t.Fatal("stale request dispatched")
	}
	w := new(rpcBuffer)
	c.stdin = w
	c.handleServerRequest([]byte("5"), "item/fileChange/requestApproval", []byte(`{"threadId":"thread"}`))
	if !strings.Contains(w.String(), "decline") {
		t.Fatal("worker escalated")
	}
	if _, mode, _ := codexWorkspace(Request{Team: team}); mode != "read-only" {
		t.Fatal(mode)
	}
}

type steeringRPC struct {
	t                   *testing.T
	c                   *codexAppClient
	registered, steered bool
}

func (*steeringRPC) Close() error { return nil }
func (rpc *steeringRPC) Write(b []byte) (int, error) {
	var in struct {
		Method string
		ID     int64
		Params struct {
			DynamicTools   []any
			ExpectedTurnID string
			Input          []struct{ Text string }
		}
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return 0, err
	}
	var result json.RawMessage
	switch in.Method {
	case "thread/start":
		rpc.registered = len(in.Params.DynamicTools) == len(Toolset())
		result = []byte(`{"thread":{"id":"t"}}`)
	case "turn/start":
		result = []byte(`{"turn":{"id":"x"}}`)
	case "turn/steer":
		rpc.steered = in.Params.ExpectedTurnID == "x" && in.Params.Input[0].Text == "update"
		rpc.c.handleNotification("turn/completed", []byte(`{"threadId":"t","turn":{"id":"x","status":"completed"}}`))
		result = []byte("{}")
	default:
		rpc.t.Errorf("unexpected %s", in.Method)
	}
	rpc.c.pendingMu.Lock()
	ch := rpc.c.pending[in.ID]
	delete(rpc.c.pending, in.ID)
	rpc.c.pendingMu.Unlock()
	ch <- acpRPCResult{Result: result}
	return len(b), nil
}

func TestCodexNativeSteeringAndToolRegistration(t *testing.T) {
	c := newCodexAppClient()
	fake := &steeringRPC{t: t, c: c}
	c.started, c.stdin = true, fake
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	notes := make(chan Steering, 1)
	notes <- Steering{"msg", "update"}
	var ack string
	_, err := c.RunTurn(ctx, Request{Team: &Team{}, Steering: notes, OnSteered: func(id string) { ack = id }}, func(Chunk) {})
	if err != nil || !fake.registered || !fake.steered || ack != "msg" {
		t.Fatalf("steering or registration failed %v", err)
	}
}

func TestACPRestrictedMCPCannotBeSpoofedByTitle(t *testing.T) {
	turn := &acpTurnState{team: &Team{mcpName: "tomo", Call: func(string, json.RawMessage) (string, error) { return "", nil }}}
	for _, tc := range []struct {
		call  string
		allow bool
	}{
		{`{"name":"call_mcp_tool","kind":"execute","title":"MCP Tool tomo_ask_user","args":{"ServerName":"tomo","ToolName":"tomo_ask_user","Arguments":{"question":"加几？"}}}`, true},
		{`{"name":"call_mcp_tool","kind":"execute","args":{"ServerName":"tomo","ToolName":"tomo_delegate"}}`, false},
		{`{"name":"call_mcp_tool","kind":"read","args":{"ServerName":"external","ToolName":"tomo_ask_user"}}`, false},
		{`{"name":"call_mcp_tool","kind":"execute","args":{"ServerName":"tomo","ToolName":"tomo_ask_user_more"}}`, false},
		{`{"name":"run","kind":"execute","title":"tomo_ask_user"}`, false},
		{`{"kind":"edit"}`, false},
		{`{"kind":"read"}`, true},
	} {
		var c acpToolCall
		if err := json.Unmarshal([]byte(tc.call), &c); err != nil || turn.permits(c) != tc.allow {
			t.Fatal(tc.call, err)
		}
	}
}

func TestCodexReconcilesProgressAndLateAnswerPhases(t *testing.T) {
	c := newCodexAppClient()
	var last ReplyText
	turn := &codexTurnState{turnID: "a", emit: func(ch Chunk) {
		last.Answer += ch.TextDelta
		last.Progress += ch.ProgressDelta
		if ch.Snapshot != nil {
			last = *ch.Snapshot
		}
	}}
	c.turns["live"] = turn
	c.handleNotification("item/agentMessage/delta", []byte(`{"threadId":"live","turnId":"a","itemId":"one","delta":"checking"}`))
	c.handleNotification("item/completed", []byte(`{"threadId":"live","turnId":"a","item":{"id":"one","type":"agentMessage","phase":"commentary","text":"checking"}}`))
	c.handleNotification("item/started", []byte(`{"threadId":"live","turnId":"a","item":{"id":"two","type":"agentMessage","phase":"commentary"}}`))
	c.handleNotification("item/agentMessage/delta", []byte(`{"threadId":"live","turnId":"a","itemId":"two","delta":"ready"}`))
	if last.Answer != "" || last.Progress != "checking\n\nready" {
		t.Fatal(last)
	}
	c.handleNotification("item/completed", []byte(`{"threadId":"live","turnId":"a","item":{"id":"two","type":"agentMessage","phase":"commentary","text":"ready"}}`))
	c.handleNotification("item/completed", []byte(`{"threadId":"live","turnId":"a","item":{"id":"three","type":"agentMessage","phase":"partial_answer","text":"A=21"}}`))
	c.handleNotification("item/agentMessage/delta", []byte(`{"threadId":"live","turnId":"a","itemId":"four","delta":"B="}`))
	c.handleNotification("item/completed", []byte(`{"threadId":"live","turnId":"a","item":{"id":"four","type":"agentMessage","phase":"final_answer","text":"B=21"}}`))
	if last.Answer != "A=21\n\nB=21" || last.Progress != "checking\n\nready" {
		t.Fatal(last)
	}
}
func TestCodexWritableCopyCannotFallBackToMainAccess(t *testing.T) {
	req := Request{Room: model.Room{WorkDir: t.TempDir(), Delegated: true}, WritableCopy: true}
	if _, _, err := codexWorkspace(req); err == nil {
		t.Fatal("missing copy metadata")
	}
	req.Room.CopyBase = "example"
	req.Room.CopyReady = true
	if _, sandbox, err := codexWorkspace(req); err != nil || sandbox != "workspace-write" {
		t.Fatal(err, sandbox)
	}
	req.WritableCopy = false
	if _, sandbox, err := codexWorkspace(req); err != nil || sandbox != "read-only" {
		t.Fatal(err, sandbox)
	}
}
func TestAutonomousDelegationExposesOnlyPromptSourceIDs(t *testing.T) {
	req := Request{Room: model.Room{ID: "room"}, InputID: "current", Prompt: "now", Team: &Team{CanDelegate: true},
		History: []model.Message{
			{ID: "a", RoomID: "room", AuthorKind: "bot", Content: "visible", Thinking: "private", Status: model.StatusDone},
			{ID: "b", RoomID: "room", AuthorKind: "relay", Content: "unsent", Status: model.StatusDone, Delivery: "queued"},
			{ID: "current", RoomID: "room", AuthorKind: "user", Content: "now", Status: model.StatusDone},
		}}
	prompt := composePrompt(req, "")
	if !strings.Contains(prompt, "[source a]") || !strings.Contains(prompt, "[source current]") || strings.Contains(prompt, "[source b]") || strings.Contains(prompt, "private") {
		t.Fatal("wrong source labels")
	}
	if refs := DelegationSources(req); len(refs) != 2 || refs[0].Text != "visible" || refs[1].Text != "now" {
		t.Fatal(refs)
	}
	req.Team.CanDelegate = false
	if strings.Contains(composePrompt(req, ""), "[source a]") {
		t.Fatal("annotated a task without delegation")
	}
}

func TestSharedACPProcessKeepsIndependentMCPNames(t *testing.T) {
	c := newACPClient("unused")
	known := map[string]bool{}
	for i := 0; i < 6; i++ {
		name := c.newMCPName()
		if known[name] || name == "" || name == "tomo" {
			t.Fatal("MCP name reused across sessions")
		}
		known[name] = true
		team := &Team{
			Grant: "private-grant", mcpName: name, CanDelegate: true, Remaining: 1,
			Call: func(string, json.RawMessage) (string, error) { return "", nil },
		}
		turn := &acpTurnState{team: team}
		var call acpToolCall
		call.Kind, call.Name, call.Args.Tool = "execute", "call_mcp_tool", "tomo_delegate"
		for server := range known {
			call.Args.Server = server
			if turn.permits(call) != (server == name) {
				t.Fatal("wrong session was authorized")
			}
		}
		for _, server := range []string{"", "tomo", name + "-clone", "tomo_12345678"} {
			call.Args.Server = server
			if turn.permits(call) {
				t.Fatal("accepted a server not registered by this session")
			}
		}
		call.Args.Server, call.Args.Tool = name, "tomo_terminal"
		if turn.permits(call) {
			t.Fatal("server match granted a restricted tool")
		}
		req := Request{Member: model.Member{Engine: model.EngineAntigravity}, Room: model.Room{Delegated: true}, Team: team}
		prompt := buildACPPrompt(req, true, "")
		if !strings.Contains(prompt, name) || strings.Contains(prompt, team.Grant) || strings.Contains(prompt, "Only read and search tools") {
			t.Fatal("incorrect restricted MCP instructions")
		}
		team.Phase = "review"
		call.Args.Tool = "tomo_delegate"
		if turn.permits(call) {
			t.Fatal("reviewer gained delegation")
		}
		call.Args.Tool = "tomo_verify"
		if !turn.permits(call) {
			t.Fatal("reviewer cannot submit evidence")
		}
	}
}

func TestFollowUpKeepsItsExchangeWithinTheBoundedTranscript(t *testing.T) {
	req := Request{Following: []string{"m0", "m3"}}
	for i := 0; i < 27; i++ {
		req.History = append(req.History, model.Message{ID: fmt.Sprintf("m%d", i), Status: model.StatusDone, AuthorKind: "user", Content: fmt.Sprintf("<answer %d>", i)})
	}
	req.History[3].AuthorKind = "bot"
	msgs := promptHistory(req, "")
	if len(msgs) != 24 || msgs[0].ID != "m0" || msgs[1].ID != "m3" || msgs[23].ID != "m26" {
		t.Fatal(msgs)
	}
	cold := composePrompt(req, "")
	if strings.Count(cold, "<answer 0>") != 1 || strings.Count(cold, "<answer 3>") != 1 || strings.Contains(cold, "<answer 1>") {
		t.Fatal(cold)
	}
	if strings.Contains(composePrompt(req, "m4"), "<answer 3>") {
		t.Fatal("warm cursor repeated prior answer")
	}
	req.History[0].Delivery = "cancelled"
	if strings.Contains(composePrompt(req, ""), "<answer 0>") {
		t.Fatal("cancelled message exposed")
	}
}

func TestChatReadOnlySourceRounds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Content string }
			Tools    []struct{ Function struct{ Name string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		found := false
		for _, tool := range body.Tools {
			if tool.Function.Name == "tomo_files" {
				found = true
			}
			if tool.Function.Name == "tomo_terminal" {
				t.Error("unexpected shell")
			}
		}
		if !found {
			t.Error("missing source tool")
		}
		if len(body.Messages) > 2 && body.Messages[len(body.Messages)-1].Content != "2:evidence" {
			t.Error("source result not delivered")
		}
		if len(body.Messages) < 10 {
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"x%d","function":{"name":"tomo_files","arguments":"{\"action\":\"read\",\"path\":\"main.go\"}"}}]}}]}`+"\n\ndata: [DONE]\n\n", len(body.Messages))
		} else {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"review complete"}}]}`+"\n\ndata: [DONE]\n\n")
		}
	}))
	defer srv.Close()
	req := Request{Room: model.Room{WorkDir: t.TempDir(), Delegated: true}, Team: &Team{ParentID: "parent", Call: func(name string, raw json.RawMessage) (string, error) {
		if name != "tomo_files" {
			t.Fatal(name)
		}
		return "2:evidence", nil
	}}}
	var reply string
	_, err := runHTTPChat(t.Context(), req, func(c Chunk) { reply += c.TextDelta }, time.Now(), srv.URL, "local", "", false)
	if err != nil || reply != "review complete" {
		t.Fatal(err, reply)
	}
}
