package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"tomo.dev/core/internal/model"
)

func TestNativeToolRecords(t *testing.T) {
	var events []model.ToolRecord
	emit := func(ch Chunk) {
		if ch.Tool != nil {
			events = append(events, *ch.Tool)
		}
	}
	a := newACPClient("fake")
	a.turns["one"] = &acpTurnState{emit: emit}
	a.handleSessionUpdate([]byte(`{"sessionId":"one","update":{"sessionUpdate":"tool_call","kind":"edit","toolCallId":"private","locations":[{"path":"/private/main.go"}]}}`))
	a.handleSessionUpdate([]byte(`{"sessionId":"one","update":{"sessionUpdate":"tool_call_update","toolCallId":"private","status":"completed","rawOutput":"private"}}`))
	c := newCodexAppClient()
	c.turns["one"] = &codexTurnState{emit: emit}
	for _, method := range []string{"item/started", "item/completed"} {
		c.handleNotification(method, []byte(`{"threadId":"one","item":{"id":"private","type":"commandExecution","command":"go test private","exitCode":1}}`))
	}
	if len(events) != 4 || events[0].Target != "main.go" || events[0].ID != events[1].ID || events[1].State != "completed" || events[2].Target != "go test" || events[3].State != "failed" {
		t.Fatal(events)
	}
	b, _ := json.Marshal(events)
	if strings.Contains(string(b), "private") || gatewayHost("https://user:private@gw.example.org/private?key=private") != "gw.example.org" {
		t.Fatal("leak")
	}
}

func TestCompoundCommandLabel(t *testing.T) {
	cases := map[string]string{
		`export PATH="$HOME/.local/go/bin:$PATH" && cd /secret/repo/core && go vet ./... && go test -race ./internal/room/...`: "go test",
		`cd /secret/dir && nsh check && echo done`: "nsh check",
		`FOO=secret_token git diff --stat`:         "git diff",
		`bash -c "cd app && nsh test"`:             "nsh test",
		`curl https://example.com/?token=secret`:   "",
		`cd /private && echo secret`:               "",
	}
	for cmd, want := range cases {
		if got := commandLabel(cmd); got != want {
			t.Fatalf("commandLabel(%q) = %q, want %q", cmd, got, want)
		}
	}
}

func TestCLITraceDetails(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for engine, events := range map[model.EngineKind]string{
		model.EnginePi: `{"type":"tool_execution_start","toolCallId":"a","toolName":"read","args":{"path":"src/main.go"}}
{"type":"tool_execution_end","toolCallId":"a","toolName":"read","result":"value"}
{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"answer"}}`,
		model.EngineClaude: `{"type":"stream_event","event":{"type":"content_block_start","content_block":{"id":"a","name":"Read","type":"tool_use"}}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"value"}]}}
{"type":"result","result":"answer"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, string(engine)), []byte("#!/bin/sh\nprintf '%s\\n' '"+events+"'\n"), 0700); err != nil {
			t.Fatal(err)
		}
		var seen []model.ToolRecord
		_, err := new(MultiRunner).Run(t.Context(), Request{Room: model.Room{WorkDir: dir}, Member: model.Member{Engine: engine}}, func(ch Chunk) {
			if ch.Tool != nil {
				seen = append(seen, *ch.Tool)
			}
		})
		if err != nil || len(seen) != 2 || seen[0].ID != seen[1].ID || seen[1].State != "completed" {
			t.Fatal(engine, seen, err)
		}
	}
}
