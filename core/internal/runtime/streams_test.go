package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"time"
	"tomo.dev/core/internal/model"
)

func TestOpenAIStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"思考\",\"content\":\"回答\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"usage\":{\"completion_tokens\":12}}\n\n")
		w.(http.Flusher).Flush()
		if r.URL.Path == "/cancel/chat/completions" {
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("TOMO_OPENAI_API_KEY", "test-only")
	for _, path := range []string{"", "/cancel"} {
		t.Setenv("TOMO_OPENAI_BASE_URL", srv.URL+path)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		var text, thought string
		res, err := new(MultiRunner).runOpenAI(ctx, Request{}, func(ch Chunk) {
			thought += ch.ThinkingDelta
			text += ch.TextDelta
			if path != "" && text != "" {
				cancel()
			}
		})
		cancel()
		if text != "回答" || thought != "思考" {
			t.Fatal("incorrect stream")
		}
		if path == "" && (err != nil || res.CompletionTokens != 12) {
			t.Fatalf("bad metrics: %+v %v", res, err)
		}
		if path != "" && !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation ignored: %v", err)
		}
	}
}

func TestACPStreamIsolation(t *testing.T) {
	c := newACPClient("test")
	var text, thought string
	c.turns["active"] = &acpTurnState{emit: func(ch Chunk) { text += ch.TextDelta; thought += ch.ThinkingDelta }}
	for _, s := range []string{"other", "active"} {
		for _, kind := range []string{"agent_thought_chunk", "agent_message_chunk"} {
			c.handleSessionUpdate([]byte(fmt.Sprintf(`{"sessionId":"%s","update":{"sessionUpdate":"%s","content":{"type":"text","text":"%s"}}}`, s, kind, kind)))
		}
	}
	if text != "agent_message_chunk" || thought != "agent_thought_chunk" {
		t.Fatal("mixed ACP sessions or channels")
	}
}

func TestCLIStreams(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for engine, events := range map[model.EngineKind]string{
		model.EnginePi: `{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"plan"}}
{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"answer"}}
{"type":"message_end","message":{"role":"assistant","usage":{"output":17}}}`,
		model.EngineClaude: `{"type":"stream_event","event":{"delta":{"thinking":"plan"}}}
{"type":"stream_event","event":{"delta":{"text":"answer"}}}
{"type":"result","result":"answer","usage":{"output_tokens":17}}`,
	} {
		name := string(engine)
		bin := filepath.Join(dir, name)
		script := "#!/bin/sh\n[ \"$TOMO_SESSION_ID\" = room ] || exit 1\nprintf '%s\\n' '" + events + "'\n"
		if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		if found, err := exec.LookPath(name); err != nil || found != bin {
			t.Fatal("mock unavailable")
		}
		var thought, text string
		req := Request{Room: model.Room{ID: "room", WorkDir: dir}, Member: model.Member{Engine: engine}}
		res, err := new(MultiRunner).Run(t.Context(), req, func(ch Chunk) { thought += ch.ThinkingDelta; text += ch.TextDelta })
		if err != nil || thought != "plan" || text != "answer" || res.CompletionTokens != 17 {
			t.Fatalf("%s: %q %q %+v %v", name, thought, text, res, err)
		}
	}
}

func TestOllamaStream(t *testing.T) {
	var text string
	res, err := readOllamaStream(strings.NewReader(`{"message":{"content":"one"}}
{"message":{"content":"two"}}
{"done":true,"eval_count":19}`), time.Now(), func(ch Chunk) { text += ch.TextDelta })
	if err != nil || text != "onetwo" || res.CompletionTokens != 19 {
		t.Fatalf("unexpected result %s %+v %v", text, res, err)
	}
	if _, err := readOllamaStream(strings.NewReader(`{"error":"missing model"}`), time.Now(), func(Chunk) {}); err == nil {
		t.Fatal("expected Ollama error")
	}
}
