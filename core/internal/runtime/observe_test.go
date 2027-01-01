package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/model"
)

func TestObserverRequestIsSeparateFromChat(t *testing.T) {
	dir := t.TempDir()
	req := observationRequest(ObservationFor(nil, model.Member{ID: "real", Alias: "dev", Engine: model.EngineCodex, Model: "selected", EndpointID: "peer", Soul: "persona", Effort: "high"}), dir, "check-only")
	if !req.ObserverOnly || req.Member.ID == "real" || req.Member.Model != "selected" || req.Member.EndpointID != "peer" || req.Member.Soul != "" || req.Member.Effort != "" ||
		req.Team != nil || req.Room.SharedTools || len(req.History)+len(req.Attachments) > 0 || buildPrompt(req) != "check-only" || !analysisOnly(req) {
		t.Fatal("observation inherited chat context")
	}
	if cwd, mode, err := codexWorkspace(req); err != nil || cwd != dir || mode != "read-only" {
		t.Fatal(mode, err)
	}
	runner := NewMultiRunner(nil)
	if raw, err := runner.Observe(t.Context(), ObservationTarget{Engine: model.EngineDemo}, "sample"); err != nil || raw != `{"silent":true}` {
		t.Fatal(err)
	}
	for _, engine := range []model.EngineKind{model.EngineOpenAI, model.EngineACP, "unknown"} {
		if _, err := runner.Observe(t.Context(), ObservationTarget{Engine: engine, EndpointID: "removed"}, "sample"); err == nil {
			t.Fatalf("%s silently changed provider", engine)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := runner.Observe(ctx, ObservationTarget{Engine: model.EnginePi}, "sample"); err != context.Canceled {
		t.Fatal("cancel ignored")
	}
}

func TestObserverTextOnlyHTTP(t *testing.T) {
	for _, ollama := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Tools    json.RawMessage
				Model    string
				Messages []struct {
					Role    string
					Content string
					Images  []string
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Tools) > 0 || in.Model != "selected" || len(in.Messages) != 2 || in.Messages[1].Content != "check-only" || len(in.Messages[1].Images) != 0 {
				t.Error("expected only private text on the selected transport")
				w.WriteHeader(400)
				return
			}
			if ollama {
				fmt.Fprintln(w, `{"message":{"thinking":"not public","content":"{\"silent\":true}"},"done":true}`)
			} else {
				fmt.Fprintln(w, `data: {"choices":[{"delta":{"reasoning_content":"not public","content":"{\"silent\":"}}]}`)
				fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"true}"},"finish_reason":"stop"}]}`)
				fmt.Fprintln(w, `data: [DONE]`)
			}
		}))
		var output string
		var err error
		m := model.Member{Engine: model.EngineOpenAI, Model: "selected", Soul: "hidden"}
		if ollama {
			m.Engine = model.EngineOllama
			req := observationRequest(ObservationFor(nil, m), t.TempDir(), "check-only")
			_, err = runHTTPChat(t.Context(), req, func(c Chunk) { output += c.TextDelta }, time.Now(), srv.URL, m.Model, "", true)
		} else {
			runner := NewMultiRunner(nil)
			t.Setenv("TOMO_OPENAI_BASE_URL", srv.URL)
			t.Setenv("TOMO_OPENAI_API_KEY", "fake")
			output, err = runner.Observe(t.Context(), ObservationFor(runner, m), "check-only")
		}
		srv.Close()
		if err != nil || output != `{"silent":true}` {
			t.Fatalf("invalid observer answer (ollama %t)", ollama)
		}
	}
}

// The child process implements just enough of each wire protocol to check
// what was actually sent to the CLI. No provider binaries or logins are used.
func TestObserverProcessHelper(t *testing.T) {
	if os.Getenv("OBSERVE_CHILD_TEST") != "1" {
		t.Skip("subprocess only")
	}
	args := strings.Join(os.Args[2:], " ")
	cwd, _ := os.Getwd()
	if os.Getenv("TOMO_GRANT") != "" || os.Getenv("TOMO_API_URL") != "" || !strings.HasPrefix(filepath.Base(cwd), "tomo-observer-") ||
		strings.Contains(args, "check-only") || strings.Contains(args, "skip-permissions") {
		os.Exit(2)
	}
	require := func(items ...string) {
		for _, item := range items {
			if !strings.Contains(args, item) {
				os.Exit(3)
			}
		}
	}
	if strings.Contains(args, "--no-session ") {
		require("--no-tools", "--no-mcp", "--no-extensions", "--no-context-files", "--model selected")
		b, _ := io.ReadAll(os.Stdin)
		if string(b) != "check-only" {
			os.Exit(4)
		}
		fmt.Println(`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"private"}}`)
		fmt.Println(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"ok"}}`)
		os.Exit(0)
	}
	if strings.Contains(args, "--input-format") {
		require("--tools  ", "--permission-mode dontAsk", "--strict-mcp-config", "--no-session-persistence", "--model selected")
		b, _ := io.ReadAll(os.Stdin)
		if !strings.Contains(string(b), `"text":"check-only"`) {
			os.Exit(5)
		}
		fmt.Println(`{"type":"result","result":"ok"}`)
		os.Exit(0)
	}
	scan := bufio.NewScanner(os.Stdin)
	for scan.Scan() {
		var rpc struct {
			ID     int
			Method string
			Params json.RawMessage
		}
		if json.Unmarshal(scan.Bytes(), &rpc) != nil {
			os.Exit(6)
		}
		reply := func(s string) { fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":%s}`+"\n", rpc.ID, s) }
		check := func(items ...string) {
			for _, s := range items {
				if !strings.Contains(string(rpc.Params), s) {
					os.Exit(7)
				}
			}
		}
		switch rpc.Method {
		case "initialize":
			reply(`{"protocolVersion":1}`)
		case "initialized":
		case "thread/start":
			require("mcp_servers={}", "features.apps=false", "features.plugins=false")
			check(`"sandbox":"read-only"`, `"ephemeral":true`, `"model":"selected"`, `"shell_tool":false`, `"web_search":"disabled"`)
			if strings.Contains(string(rpc.Params), "dynamicTools") {
				os.Exit(8)
			}
			reply(`{"thread":{"id":"single"}}`)
		case "turn/start":
			check(`"text":"check-only"`)
			reply(`{"turn":{"id":"one"}}`)
			fmt.Println(`{"method":"item/agentMessage/delta","params":{"threadId":"single","delta":"ok"}}`)
			fmt.Println(`{"method":"turn/completed","params":{"threadId":"single","turn":{"status":"completed"}}}`)
		case "session/new":
			check(`"mcpServers":[]`)
			reply(`{"sessionId":"single","configOptions":[{"id":"model","category":"model","currentValue":"selected"}]}`)
		case "session/prompt":
			check(`"text":"check-only"`)
			fmt.Println(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"single","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ok"}}}}`)
			reply(`{"stopReason":"end_turn"}`)
		default:
			os.Exit(9)
		}
	}
	os.Exit(0)
}

func TestObserverCLIs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable fixtures")
	}
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OBSERVE_CLI_TEST", exe)
	t.Setenv("TOMO_GRANT", "must-not-pass")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, name := range []string{"codex", "agy", "pi", "claude", "local-acp"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexport OBSERVE_CHILD_TEST=1\nexec \"$OBSERVE_CLI_TEST\" -test.run=^TestObserverProcessHelper$ -- \"$@\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.NewStore(t.TempDir())
	if err := cfg.RegisterACP(config.ACPProgram{ID: "test", Name: "test", Command: filepath.Join(dir, "local-acp"), Models: []string{"selected"}}); err != nil {
		t.Fatal(err)
	}
	runner := NewMultiRunner(cfg)
	for _, engine := range []model.EngineKind{model.EnginePi, model.EngineClaude, model.EngineCodex, model.EngineAntigravity, model.EngineACP} {
		t.Run(string(engine), func(t *testing.T) {
			m := model.Member{Engine: engine, Model: "selected", Soul: "persona"}
			if engine == model.EngineACP {
				m.EndpointID = cfg.ACPPrograms()[0].Endpoint()
			}
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			result, err := runner.Observe(ctx, ObservationFor(runner, m), "check-only")
			if err != nil || result != "ok" {
				t.Fatalf("answer %q, %v", result, err)
			}
		})
	}
}

func TestObserverCannotFollowAReconfiguredProvider(t *testing.T) {
	never := func(w http.ResponseWriter, r *http.Request) {
		t.Error("replayed to a replaced endpoint")
		w.WriteHeader(400)
	}
	original := httptest.NewServer(http.HandlerFunc(never))
	defer original.Close()
	replacement := httptest.NewServer(http.HandlerFunc(never))
	defer replacement.Close()
	cfg := config.NewStore(t.TempDir())
	runner := NewMultiRunner(cfg)
	set := func(base string) {
		t.Helper()
		if err := cfg.Save(model.LocalConfig{OpenAIEndpoints: []model.OpenAIEndpoint{{ID: "same", BaseURL: base, APIKey: "test-key"}}}); err != nil {
			t.Fatal("cannot prepare local endpoint")
		}
	}
	for _, id := range []string{"same", ""} {
		m := model.Member{Engine: model.EngineOpenAI, Model: "selected", EndpointID: id}
		set(original.URL)
		job := ObservationFor(runner, m)
		set(replacement.URL)
		if job.Scope("author", "repo") == ObservationFor(runner, m).Scope("author", "repo") {
			t.Fatal("provider change went unnoticed")
		}
		if _, err := runner.Observe(t.Context(), job, "private"); err == nil {
			t.Fatal("stale check accepted")
		}
	}
}
