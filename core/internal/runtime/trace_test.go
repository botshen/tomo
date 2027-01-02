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

func TestToolDiffRedactionAndPlanExtraction(t *testing.T) {
	// Edit diff counts only actual changed lines after stripping common context.
	ch := Chunk{Tool: toolEvent("e1", "edit", "running")}
	ch.toolInput(json.RawMessage(`{"path":"core/runner.go","oldText":"line1\noldA\noldB\nline4","newText":"line1\nnewA\nline4"}`))
	if ch.Tool.Added != 1 || ch.Tool.Removed != 2 || !ch.Tool.HasDetail || ch.ToolDetail == nil || ch.ToolDetail.Kind != "diff" {
		t.Fatalf("unexpected edit diff stats: tool=%+v detail=%+v", ch.Tool, ch.ToolDetail)
	}
	if !strings.Contains(ch.ToolDetail.Diff, "- oldA") || !strings.Contains(ch.ToolDetail.Diff, "+ newA") {
		t.Fatalf("missing diff lines: %q", ch.ToolDetail.Diff)
	}
	// JSON-marshaled ToolRecord must never include raw source/secrets.
	rawTool, _ := json.Marshal(ch.Tool)
	if strings.Contains(string(rawTool), "oldA") || strings.Contains(string(rawTool), "newA") {
		t.Fatalf("ToolRecord leaked diff text: %s", rawTool)
	}

	// Command redaction strips Bearer tokens, sk- keys, and env assignments.
	cmd := Chunk{Tool: toolEvent("c1", "bash", "running")}
	cmd.toolInput(json.RawMessage(`{"command":"API_KEY=supersecret curl -H 'Authorization: Bearer my-secret-token-1234' https://user:pass@api.test/v1 sk-1234567890abcdef"}`))
	if cmd.ToolDetail == nil || strings.Contains(cmd.ToolDetail.Summary, "supersecret") ||
		strings.Contains(cmd.ToolDetail.Summary, "my-secret-token-1234") ||
		strings.Contains(cmd.ToolDetail.Summary, "1234567890abcdef") ||
		strings.Contains(cmd.ToolDetail.Summary, "user:pass") {
		t.Fatalf("command redaction leaked secret: %+v", cmd.ToolDetail)
	}

	// Command results keep bounded redacted output; read results never do.
	bashRes := toolResultWithOutput("c1", "bash", false, []byte(`{"content":[{"type":"text","text":"ok\nPASS\nBearer secret-99999999"}]}`))
	if bashRes.ToolDetail == nil || !strings.Contains(bashRes.ToolDetail.Output, "PASS") || strings.Contains(bashRes.ToolDetail.Output, "secret-99999999") {
		t.Fatalf("unexpected bash output detail: %+v", bashRes.ToolDetail)
	}
	readRes := toolResultWithOutput("r1", "read", false, []byte(`{"content":[{"type":"text","text":"secret-file-body"}]}`))
	if readRes.ToolDetail != nil || readRes.Tool.HasDetail {
		t.Fatalf("read tool must never capture file body into ToolDetail: %+v", readRes.ToolDetail)
	}

	// TodoWrite extracts structured plan steps.
	planCh := Chunk{Tool: toolEvent("p1", "TodoWrite", "running")}
	planCh.toolInput(json.RawMessage(`{"todos":[{"content":"Inspect bridge","status":"completed"},{"content":"Add tests","status":"in_progress"}]}`))
	if len(planCh.Plan) != 2 || planCh.Plan[0].Status != "completed" || planCh.Plan[1].Status != "in_progress" {
		t.Fatalf("unexpected plan steps: %+v", planCh.Plan)
	}

	// ACP diff content & TargetContent/ReplacementContent formats extract +/- and diff preview.
	var acpChunks []Chunk
	a := newACPClient("fake")
	a.turns["t1"] = &acpTurnState{emit: func(ch Chunk) { acpChunks = append(acpChunks, ch) }}
	a.handleSessionUpdate([]byte(`{"sessionId":"t1","update":{"sessionUpdate":"tool_call_update","kind":"edit","toolCallId":"id1","status":"completed","locations":[{"path":"/repo/checkpoint.go"}],"content":[{"type":"diff","path":"/repo/checkpoint.go","oldText":"a\nb","newText":"a\nc\nd"}]}}`))
	if len(acpChunks) != 1 || acpChunks[0].Tool.Added != 2 || acpChunks[0].Tool.Removed != 1 || !acpChunks[0].Tool.HasDetail || acpChunks[0].ToolDetail == nil || !strings.Contains(acpChunks[0].ToolDetail.Diff, "+ c") {
		t.Fatalf("ACP diff content not extracted: %+v", acpChunks)
	}
	acpRaw := Chunk{Tool: toolEvent("id2", "edit", "running")}
	acpRaw.toolInput(json.RawMessage(`{"TargetFile":"/repo/verify.go","ReplacementChunks":[{"TargetContent":"oldLine","ReplacementContent":"newLine1\nnewLine2"}]}`))
	if acpRaw.Tool.Target != "verify.go" || acpRaw.Tool.Added != 2 || acpRaw.Tool.Removed != 1 || acpRaw.ToolDetail == nil {
		t.Fatalf("ACP ReplacementChunks not extracted: tool=%+v det=%+v", acpRaw.Tool, acpRaw.ToolDetail)
	}
}

func TestComputeDiffPreviewLCS(t *testing.T) {
	// Mirror the real stream.go edit: 3 changed lines separated by 20 unchanged lines.
	oldText := strings.Join([]string{
		"func q() {",
		"\tnow := time.Now()",
		"\ta()", "\tb()", "\tc()", "\td()", "\te()", "\tf()", "\tg()", "\th()",
		"\ttimer = time.AfterFunc(d, func() {",
		"\t\ti()", "\t\tj()", "\t\tk()", "\t\tl()", "\t\tm()", "\t\tn()",
		"\t\tpublish(time.Now())",
		"\t})",
		"}",
	}, "\n")
	newText := strings.Join([]string{
		"func q() {",
		"\tnow := s.now()",
		"\ta()", "\tb()", "\tc()", "\td()", "\te()", "\tf()", "\tg()", "\th()",
		"\ttimer = s.afterFunc(d, func() {",
		"\t\ti()", "\t\tj()", "\t\tk()", "\t\tl()", "\t\tm()", "\t\tn()",
		"\t\tpublish(s.now())",
		"\t})",
		"}",
	}, "\n")
	add, rem, prev := computeDiffPreview(oldText, newText)
	if add != 3 || rem != 3 {
		t.Fatalf("expected exact +3 -3 from LCS diff, got +%d -%d\n%s", add, rem, prev)
	}
	for _, want := range []string{"- \tnow := time.Now()", "+ \tnow := s.now()", "- \t\tpublish(time.Now())", "+ \t\tpublish(s.now())", "@@ … @@"} {
		if !strings.Contains(prev, want) {
			t.Fatalf("missing expected hunk piece %q in:\n%s", want, prev)
		}
	}
}
