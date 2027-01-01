package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/agents"
	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
	"tomo.dev/core/internal/runtime"
	"tomo.dev/core/internal/server"
)

// Exercise a real ACP child process, the actual stdio MCP binary and Tomo's
// HTTP service without installing an agent or using an external account.
func TestRegisteredACPWorkflow(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the CLI")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "tomo")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("building CLI: %v (%s)", err, out)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TOMO_GRANT", "")
	t.Setenv("TOMO_DATA_DIR", dir)
	install := exec.CommandContext(t.Context(), binary, "acp", "add", "stage", "--name", "本地验算", "--models", "configured", "--", exe, "-test.run=^TestLocalACPFixture$", "--", "fixture-v1", "one literal argument; $HOME")
	if err := install.Run(); err != nil {
		t.Fatal("registering ACP fixture", err)
	}
	ls, err := exec.CommandContext(t.Context(), binary, "acp", "ls", "--json").Output()
	if err != nil || !bytes.Contains(ls, []byte("本地验算")) || bytes.Contains(ls, []byte("literal")) {
		t.Fatal("ACP listing leaked arguments or omitted the fixture")
	}
	store := config.NewStore(dir)
	catalog := store.ACPCatalog()
	if len(catalog) != 1 || catalog[0].Engine != model.EngineACP {
		t.Fatal("missing ACP catalog item")
	}
	cp := catalog[0]
	svc := room.NewService(dir, runtime.NewMultiRunner(store))
	if err := svc.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server.New(svc, agents.NewStore(dir), store))
	defer api.Close()
	defer svc.Terminals().Shutdown(context.Background())
	t.Setenv("TOMO_API_URL", api.URL)
	rm := svc.CreateRoom("测试", []model.Member{{Alias: "owner", Engine: cp.Engine, Model: cp.Model, EndpointID: cp.EndpointID}}, dir)
	// The first local fixture starts with no catalogue, even though it
	// echoes a current model. Only a new process after backoff is ready.
	t.Setenv("TEST_TOMO_FIRST_ACP_SESSION", filepath.Join(dir, "first-session"))
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	_, replies, err := svc.SendMessage(ctx, rm.ID, "fixture-start", rm.StewardID)
	if err != nil || len(replies) != 1 {
		t.Fatal("sending", err)
	}
	root := replies[0].RunID
	blocked, err := svc.WaitRun(ctx, root, true)
	if err != nil || blocked.Status != model.RunInput || blocked.Question != "给出票数" || blocked.ParentID != root {
		for _, r := range svc.Runs("", root, false) {
			t.Log(r.Status, r.Title, r.Error, r.Result)
		}
		t.Fatal("question missing", err)
	}
	if _, _, err := svc.Reply(ctx, blocked.ID, blocked.Step, "human-says-nine"); err != nil {
		t.Fatal(err)
	}
	done, err := svc.WaitRun(ctx, root, false)
	if err != nil || done.Status != model.RunDone || len(done.Children) != 2 || done.Step != 2 || done.Result != "ACP joined 63" {
		for _, r := range svc.Runs("", root, false) {
			t.Log(r.Status, r.Title, r.Error, r.Result)
		}
		t.Fatal("no ACP join", err)
	}
	if done.Recoveries != 1 || !slices.ContainsFunc(done.Events, func(event model.Activity) bool {
		return event.Kind == "retry" && event.Detail == "catalog"
	}) {
		t.Fatal("expected one pre-prompt catalogue recovery before delegation")
	}
	// Exercise the same registered program with global access. The fixture
	// checks ACP permission selection without executing a command.
	if err := svc.SetDangerMode(true); err != nil {
		t.Fatal(err)
	}
	openRoom := svc.CreateRoom("shared", rm.Members, dir)
	_, shared, err := svc.SendMessage(ctx, openRoom.ID, "fixture-shared", openRoom.StewardID)
	if err != nil || len(shared) != 1 {
		t.Fatal("shared request", err)
	}
	result, err := svc.WaitRun(ctx, shared[0].RunID, false)
	if err != nil || result.Result != "execution allowed" {
		t.Fatal("global ACP permission missing", err)
	}
	remove := exec.CommandContext(t.Context(), binary, "acp", "remove", "stage")
	if err := remove.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.FindACP(cp.EndpointID, cp.Model); !errors.Is(err, config.ErrACPNotFound) {
		t.Fatal("removed ACP is usable")
	}
}

type mcpFixtureServer struct {
	Name, Command string
	Args          []string
	Env           []struct{ Name, Value string }
}

func (s mcpFixtureServer) invoke(name string, args any) bool {
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	cmd := exec.Command(s.Command, s.Args...)
	cmd.Stdin = bytes.NewReader(append(data, '\n'))
	cmd.Env = os.Environ()
	for _, v := range s.Env {
		cmd.Env = append(cmd.Env, v.Name+"="+v.Value)
	}
	raw, err := cmd.Output()
	var out struct{ Result *struct{ IsError bool } }
	return err == nil && json.Unmarshal(raw, &out) == nil && out.Result != nil && !out.Result.IsError
}

func TestLocalACPFixture(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "fixture-v1" {
		t.Skip("subprocess only")
	}
	if os.Args[len(os.Args)-1] != "one literal argument; $HOME" || os.Getenv("TOMO_API_URL") != "" || os.Getenv("TOMO_GRANT") != "" {
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	var bridge mcpFixtureServer
	emptyCatalog := false
	for {
		var req struct {
			ID     int
			Method string
			Params struct {
				Cwd, ConfigID, Value, SessionID string
				MCPServers                      []mcpFixtureServer
				Prompt                          []struct{ Text string }
			}
		}
		if dec.Decode(&req) != nil {
			os.Exit(0)
		}
		if emptyCatalog {
			os.Exit(12) // no model or prompt RPC is valid in this session
		}
		result := map[string]any{}
		switch req.Method {
		case "initialize":
			result["protocolVersion"] = 1
		case "session/new":
			if !filepath.IsAbs(req.Params.Cwd) || len(req.Params.MCPServers) != 1 || req.Params.MCPServers[0].Name != "tomo" {
				os.Exit(3)
			}
			bridge = req.Params.MCPServers[0]
			// Independent processes intentionally choose the same session ID.
			result["sessionId"] = "fixed"
			if path := os.Getenv("TEST_TOMO_FIRST_ACP_SESSION"); path != "" {
				if err := os.Mkdir(path, 0700); err == nil {
					emptyCatalog = true
					result["configOptions"] = []any{map[string]any{"id": "model", "currentValue": "configured", "options": []any{}}}
					break
				} else if !os.IsExist(err) {
					os.Exit(13)
				}
			}
			result["configOptions"] = []any{
				map[string]any{"id": "language_model", "category": "model", "currentValue": "other"},
				map[string]any{"id": "boolean", "currentValue": false},
			}
		case "session/set_config_option":
			if req.Params.ConfigID != "language_model" || req.Params.Value != "configured" {
				os.Exit(4)
			}
		case "session/prompt":
			if req.Params.SessionID != "fixed" || len(req.Params.Prompt) != 1 {
				os.Exit(5)
			}
			text := req.Params.Prompt[0].Text
			want := "cancelled"
			if strings.Contains(text, "fixture-shared") {
				want = "selected"
			}
			if !checkPermission(enc, dec, "execute", want) || !checkPermission(enc, dec, "read", "selected") {
				os.Exit(6)
			}
			answer := "unexpected request"
			switch {
			case strings.Contains(text, "fixture-shared"):
				answer = "execution allowed"
			case strings.Contains(text, "result-seven") && strings.Contains(text, "result-nine"):
				answer = "ACP joined 63"
			case strings.Contains(text, "human-says-nine"):
				answer = "result-nine"
			case strings.Contains(text, "worker-left"):
				if strings.Contains(text, "fixture-start") || strings.Contains(text, "worker-right") {
					os.Exit(7)
				}
				if !bridge.invoke("tomo_ask_user", map[string]any{"question": "给出票数"}) {
					os.Exit(8)
				}
				answer = "waiting"
			case strings.Contains(text, "worker-right"):
				if strings.Contains(text, "fixture-start") || strings.Contains(text, "worker-left") {
					os.Exit(9)
				}
				answer = "result-seven"
			case strings.Contains(text, "fixture-start"):
				tasks := []any{
					map[string]any{"member": "owner", "prompt": "worker-left", "title": "first", "context": "empty"},
					map[string]any{"member": "owner", "prompt": "worker-right", "title": "second", "context": "empty"},
				}
				if !bridge.invoke("tomo_delegate", map[string]any{"tasks": tasks}) {
					os.Exit(10)
				}
				answer = "delegated"
			}
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "fixed", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": answer}}}})
			result["stopReason"] = "end_turn"
		default:
			os.Exit(11)
		}
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
}

func checkPermission(enc *json.Encoder, dec *json.Decoder, kind, want string) bool {
	_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": "grant", "method": "session/request_permission", "params": map[string]any{
		"sessionId": "fixed", "toolCall": map[string]any{"kind": kind, "title": "tomo_delegate"},
		"options": []any{map[string]any{"optionId": "permanent", "kind": "allow_always"}, map[string]any{"optionId": "once", "kind": "allow_once"}},
	}})
	var rep struct {
		Result struct {
			Outcome struct{ Outcome, OptionID string }
		}
	}
	return dec.Decode(&rep) == nil && rep.Result.Outcome.Outcome == want && rep.Result.Outcome.OptionID != "permanent"
}
