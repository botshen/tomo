package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/agents"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
	engine "tomo.dev/core/internal/runtime"
	"tomo.dev/core/internal/server"
	"tomo.dev/core/internal/terminal"
)

// Exercise the actual CLI flag parser, JSON printing and local-client checks
// against the same HTTP routes as the desktop without a provider or user data.
type offlineTeam struct{}

func (offlineTeam) Run(ctx context.Context, req engine.Request, emit func(engine.Chunk)) (engine.Result, error) {
	text := "63"
	if req.Prompt == "question" {
		_, err := req.Team.Invoke("tomo_ask_user", []byte(`{"question":"几点？"}`))
		return engine.Result{}, err
	}
	if strings.Contains(req.Prompt, "下午两点半") {
		text = "14:30"
	}
	if req.Team.Continue && req.Team.ParentID != "" && strings.Contains(req.Prompt, "63") {
		text = "复核通过"
	}
	if req.Team.ParentID == "" && strings.Contains(req.Prompt, "复核通过") {
		text = "已复核 63 人"
	}
	emit(engine.Chunk{TextDelta: text})
	return engine.Result{}, ctx.Err()
}

func TestCLIWorkflow(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the CLI")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "tomo")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("building test CLI: %v (%s)", err, out)
	}
	roster := agents.NewStore(dir)
	svc := room.NewService(dir, offlineTeam{})
	if err := svc.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server.New(svc, roster, nil))
	defer api.Close()
	defer svc.Terminals().Shutdown(context.Background())
	call := func(stdin string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, binary, args...)
		c.Env = append(os.Environ(), "TOMO_GRANT=", "TOMO_SESSION_ID=", "TOMO_API_URL="+api.URL)
		c.Stdin = strings.NewReader(stdin)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s command: %v (%s)", args[0], err, strings.ReplaceAll(string(out), api.URL, "<test service>"))
		}
		return strings.TrimSpace(string(out))
	}
	decode := func(raw string, v any) {
		t.Helper()
		if err := json.Unmarshal([]byte(raw), v); err != nil {
			t.Fatal("unusable CLI JSON", err)
		}
	}
	newAgent := func(name string) string {
		a, err := roster.Create(model.AgentProfile{Name: name, Engine: model.EngineDemo, Model: "fixture"})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	var group model.Room
	decode(call("", "start", newAgent("核对"), newAgent("复核"), "--title", "星桥", "--cwd", dir, "--json"), &group)
	if group.WorkDir != dir || len(group.Members) != 2 {
		t.Fatal("invalid team")
	}
	id := group.ID
	var second, updated model.Room
	decode(call("", "start", newAgent("协调"), "--cwd", dir, "--json"), &second)
	decode(call("", "link", id, second.ID, "--json"), &updated)
	if len(updated.LinkedRoomIDs) != 1 || updated.LinkedRoomIDs[0] != second.ID {
		t.Fatal("missing session link")
	}
	var unlinked model.Room
	decode(call("", "unlink", second.ID, id, "--json"), &unlinked)
	if rm, _ := svc.GetRoom(id); len(unlinked.LinkedRoomIDs) != 0 || len(rm.LinkedRoomIDs) != 0 {
		t.Fatal("unlink was not reciprocal")
	}
	var noDefault, assigned model.Room
	decode(call("", "default", id, "none", "--json"), &noDefault)
	if noDefault.StewardID != "" || noDefault.Members[0].IsSteward {
		t.Fatal("default member still set")
	}
	nextID := group.Members[1].ID
	decode(call("", "default", id, nextID, "--json"), &assigned)
	if assigned.StewardID != nextID || !assigned.Members[1].IsSteward || assigned.Members[0].IsSteward {
		t.Fatal("default member switch did not route")
	}
	call("", "default", id, group.StewardID)
	call("", "team", id, "invited")
	call("", "budget", id, "8")
	call("", "codex-sandbox", id, "read-only")
	call("", "send", id, "question", "--wait")
	var pending []model.Run
	decode(call("", "inbox", "--room", id, "--json"), &pending)
	if len(pending) != 1 || pending[0].Question != "几点？" {
		t.Fatal("no pending question")
	}
	q := pending[0]
	call("", "reply", q.ID, "下午两点半", "--step", fmt.Sprint(q.Step), "--wait")
	if call("", "result", q.ID) != "14:30" {
		t.Fatal("missing answer")
	}
	var hits []room.SearchHit
	decode(call("", "find", "下午两点半", "--room", id, "--json"), &hits)
	if len(hits) != 1 {
		t.Fatal("user message missing from search")
	}
	var fork model.Room
	decode(call("", "fork", "--parent", id, "--cutoff", hits[0].MessageID, "--title", "截取", "--json"), &fork)
	var refs []model.Reference
	decode(call("", "context", fork.ID, "--json"), &refs)
	if len(refs) == 0 || refs[len(refs)-1].MessageID != hits[0].MessageID {
		t.Fatal("incorrect snapshot")
	}
	const plan = `{"tasks":[
  {"key":"seats","member":"核对","title":"人数","prompt":"计算 9 排每排 7 人的总人数","context":"empty"},
  {"key":"check","member":"复核","title":"验算","prompt":"独立计算同一算式 9×7 并复核对方结论","after":["seats"],"review":true}
 ],"continue":"给出包含人数和复核结论的一句话。"}`
	var batch room.Batch
	decode(call(plan, "delegate", "--room", id, "--caller", "复核", "--view", "tiles", "--goal", "完成入场通知", "--json"), &batch)
	if len(batch.Tasks) != 2 || batch.Run.MemberID != group.Members[1].ID {
		t.Fatal("wrong assignment count or caller")
	}
	var result model.Run
	decode(call("", "wait", batch.Run.ID, "--until", "waiting_input", "--timeout", "5", "--json"), &result)
	if result.Status != model.RunDone || result.Result != "已复核 63 人" {
		t.Fatal("missing joined results", result)
	}
	call("", "open", id, "--view", "tiles", "--with", batch.Tasks[1].RoomID+","+batch.Tasks[0].RoomID)
	call("", "open", id, "--view", "main", "--message", hits[0].MessageID)
	var tree []model.Run
	decode(call("", "runs", "--root", result.ID, "--json"), &tree)
	var trace struct {
		ID                 string           `json:"id"`
		Events             []model.Activity `json:"events"`
		Goal, Result, Jobs json.RawMessage
		InputID            json.RawMessage `json:"input_id"`
	}
	decode(call("", "trace", result.ID, "--json"), &trace)
	if trace.ID != result.ID || len(trace.Events) == 0 || trace.Events[len(trace.Events)-1].Kind != "done" ||
		trace.Goal != nil || trace.Result != nil || trace.InputID != nil || trace.Jobs != nil {
		t.Fatal("trace should contain the completed public activity only")
	}
	var recent []model.Outcome
	decode(call("", "recent", "--room", id, "--limit", "1", "--json"), &recent)
	if len(recent) != 1 || recent[0].ID != result.ID || recent[0].Tasks != 2 || recent[0].Failures != 0 {
		t.Fatal("invalid outcome", recent)
	}
	if len(tree) != 3 {
		t.Fatal("wrong tree", len(tree))
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return
	}
	call("", "term", "allow", "ask", "--room", id)
	if !svc.TerminalAsks(id) {
		t.Fatal("ask not set")
	}
	call("", "term", "allow", "off", "--room", id)
	var term terminal.Session
	decode(call("", "term", "exec", "--room", id, "--title", "验算", "--wait", "--json", "--", `printf "%s\n" "$((80-63-5))"`), &term)
	if !term.Ended || term.ExitCode != 0 || call("", "term", "capture", term.ID) != "12" {
		t.Fatal("missing terminal result")
	}
	call("", "term", "close", term.ID)
}
