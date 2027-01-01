package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

// Each step is driven by the test. No timers determine ordering and no
// network, local model, CLI, or user profile is required.
type invocation struct {
	runtime.Request
	emit   func(runtime.Chunk)
	finish chan error
}
type controlled chan invocation

func (r controlled) Run(ctx context.Context, req runtime.Request, emit func(runtime.Chunk)) (runtime.Result, error) {
	step := invocation{req, emit, make(chan error, 1)}
	select {
	case r <- step:
	case <-ctx.Done():
		return runtime.Result{}, ctx.Err()
	}
	select {
	case err := <-step.finish:
		return runtime.Result{}, err
	case <-ctx.Done():
		return runtime.Result{}, ctx.Err()
	}
}
func (step invocation) answer(text string) {
	if text != "" {
		step.emit(runtime.Chunk{TextDelta: text})
	}
	step.finish <- nil
}
func (r controlled) next(t *testing.T) invocation {
	t.Helper()
	select {
	case x := <-r:
		return x
	case <-time.After(3 * time.Second):
		t.Fatal("missing model step")
	}
	return invocation{}
}
func setupTeam(t *testing.T) (*Service, model.Room, controlled) {
	t.Helper()
	calls := make(controlled, 50)
	s := NewService(t.TempDir(), calls)
	if err := s.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	rm := s.CreateRoom("Team", []model.Member{
		{Alias: "Lead", Engine: model.EngineDemo, IsSteward: true},
		{Alias: "A", Engine: model.EngineDemo},
		{Alias: "B", Engine: model.EngineDemo},
	}, t.TempDir())
	return s, rm, calls
}
func awaitRun(t *testing.T, s *Service, id string, input bool) model.Run {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	r, err := s.WaitRun(ctx, id, input)
	if err != nil {
		t.Fatalf("wait failed: %+v %v", r, err)
	}
	return r
}
func sendLead(t *testing.T, s *Service, rm model.Room, calls controlled) invocation {
	t.Helper()
	if _, _, err := s.SendMessage(t.Context(), rm.ID, "目标 31", rm.StewardID); err != nil {
		t.Fatal(err)
	}
	return calls.next(t)
}

func TestAutonomousFanOutReviewAndSingleJoin(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	plan := json.RawMessage(`{"tasks":[{"member":"A","key":"one","title":"first","prompt":"find A","context":"relevant"},{"member":"B","context":"empty","title":"second","prompt":"find B","after":["one"],"review":true}],"continue":"compare"}`)
	lead.emit(runtime.Chunk{ThinkingDelta: "do not transfer", TextDelta: "partial"})
	receipt, err := lead.Team.Invoke("tomo_delegate", plan)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := s.AgentTool(lead.Team.Grant, "tomo_delegate", plan)
	if err != nil || duplicate != receipt || len(s.ListRooms(rm.ID)) != 2 {
		t.Fatalf("replayed batch %s %v", duplicate, err)
	}
	// Both workers must start while their caller is still in the tool.
	a, b := calls.next(t), calls.next(t)
	if a.Member.Alias == "B" {
		a, b = b, a
	}
	if a.Room.WorkDir != rm.WorkDir || len(a.References) != 1 || a.References[0].Text != "目标 31" || len(b.References) != 0 || a.Room.ID == b.Room.ID || a.Team.RootID != lead.Team.RunID {
		t.Fatal("context or identity leak")
	}
	if len(a.Team.Peers) != 2 || len(b.Team.Peers) != 2 {
		t.Fatal("missing peers")
	}
	if _, err := a.Team.Invoke("tomo_send", json.RawMessage(`{"to":"B","message":"new clue"}`)); err != nil {
		t.Fatal(err)
	}
	b.answer("provisional")
	a.answer("A42")
	review := calls.next(t)
	if review.Team.RunID != b.Team.RunID || !strings.Contains(review.Prompt, "A42") || !strings.Contains(review.Prompt, "new clue") || !strings.Contains(review.Prompt, "provisional") {
		t.Fatalf("lost review data %s", review.Prompt)
	}
	review.answer("B9")
	if done := awaitRun(t, s, b.Team.RunID, false); done.Status != model.RunDone || done.Result != "B9" {
		t.Fatal(done)
	}
	if r, _ := s.GetRun(lead.Team.RunID); r.Status != model.RunRunning || r.Step != 1 {
		t.Fatalf("early callback %+v", r)
	}
	lead.answer("")
	again := calls.next(t)
	if _, err := lead.Team.Invoke("tomo_delegate", plan); !errors.Is(err, ErrFinished) {
		t.Fatalf("stale callback accepted: %v", err)
	}
	if _, err := s.AgentTool(lead.Team.Grant, "tomo_delegate", plan); !errors.Is(err, ErrDenied) {
		t.Fatal("stale grant")
	}
	for _, word := range []string{"A42", "B9", "目标 31", "compare"} {
		if !strings.Contains(again.Prompt, word) {
			t.Fatal("missing " + word)
		}
	}
	again.answer("A and B")
	result := awaitRun(t, s, lead.Team.RunID, false)
	if result.Result != "A and B" || len(result.Children) != 2 || result.Step != 2 || result.Used != 3 || len(s.Runs("", "", true)) != 0 || len(calls) != 0 {
		t.Fatalf("wrong result: %+v", result)
	}
	data, err := os.ReadFile(filepath.Join(s.stateDir, "state.json"))
	if err != nil || strings.Contains(string(data), lead.Team.Grant) {
		t.Fatal("grant persisted")
	}
	restored := NewService(s.stateDir, calls)
	got, err := restored.GetRun(result.ID)
	if err != nil || got.Result != result.Result {
		t.Fatalf("lost result %v", err)
	}
	if refs, _ := restored.References(a.Room.ID); len(refs) != 1 || refs[0].Text != "目标 31" {
		t.Fatal("lost snapshot")
	}
}

func TestAskUserIsNotAnsweredByPeer(t *testing.T) {
	s, rm, calls := setupTeam(t)
	batch, err := s.Delegate(t.Context(), rm.ID, "", "question", model.Plan{Tasks: []model.Assignment{{Member: "A", Prompt: "ask"}, {Member: "B", Prompt: "help"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	if a.Member.Alias != "A" {
		a, b = b, a
	}
	if _, err := a.Team.Invoke("tomo_ask_user", []byte(`{"question":"which color?"}`)); err != nil {
		t.Fatal(err)
	}
	a.answer("")
	q := awaitRun(t, s, batch.Run.ID, true)
	if q.ID != a.Team.RunID || q.Question != "which color?" || q.Status != model.RunInput {
		t.Fatal(q)
	}
	if _, err := b.Team.Invoke("tomo_send", []byte(`{"to":"A","message":"blue from peer"}`)); err != nil {
		t.Fatal(err)
	}
	b.answer("ready")
	awaitRun(t, s, b.Team.RunID, false)
	if r, _ := s.GetRun(q.ID); r.Status != model.RunInput || r.Pending != 1 {
		t.Fatalf("peer answered question: %+v", r)
	}
	msg, _, err := s.Submit(t.Context(), q.RoomID, "green from user", "", "steer", q.ID)
	if err != nil || msg.Delivery != "delivered" {
		t.Fatal(msg, err)
	}
	resumed := calls.next(t)
	if !strings.Contains(resumed.Prompt, "green from user") || !strings.Contains(resumed.Prompt, "blue from peer") || !strings.Contains(resumed.Prompt, "which color?") {
		t.Fatal(resumed.Prompt)
	}
	resumed.answer("green")
	lead := calls.next(t)
	if !strings.Contains(lead.Prompt, "green") || !strings.Contains(lead.Prompt, "ready") {
		t.Fatal(lead.Prompt)
	}
	lead.answer("done")
	awaitRun(t, s, batch.Run.ID, false)
	if _, _, err = s.Submit(t.Context(), q.RoomID, "late", "", "steer", q.ID); !errors.Is(err, ErrFinished) {
		t.Fatal("late intervention created a new run")
	}
}

func TestStopDrainsNestedAndBlockedWithoutResume(t *testing.T) {
	s, rm, calls := setupTeam(t)
	batch, err := s.Delegate(t.Context(), rm.ID, "", "stop", model.Plan{Tasks: []model.Assignment{{Member: "A", Prompt: "nested"}, {Member: "B", Prompt: "later", After: []string{"A"}}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	worker := calls.next(t)
	if _, err := worker.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"Lead","title":"third","prompt":"inner"}]}`)); err != nil {
		t.Fatal(err)
	}
	grandchild := calls.next(t)
	if grandchild.Room.ParentID != worker.Room.ID {
		t.Fatal("bad nesting")
	}
	if _, err := s.Stop(batch.Run.ID); err != nil {
		t.Fatal(err)
	}
	result := awaitRun(t, s, batch.Run.ID, false)
	grandchild.emit(runtime.Chunk{TextDelta: "late text"})
	if result.Status != model.RunCancelled || len(s.Runs("", "", true)) > 0 || len(calls) != 0 {
		t.Fatalf("orphan: %+v", result)
	}
	runs := s.Runs("", result.ID, false)
	if len(runs) != 4 {
		t.Fatal(len(runs))
	}
	for _, r := range runs {
		if r.Status != model.RunCancelled {
			t.Fatal(r)
		}
		msgs, _ := s.ListMessages(r.RoomID)
		for _, m := range msgs {
			if m.Content == "late text" {
				t.Fatal("late callback")
			}
		}
	}
}

func TestAtomicValidationBudgetAndIsolation(t *testing.T) {
	s, rm, calls := setupTeam(t)
	budget := 1
	if _, err := s.UpdateRoom(rm.ID, nil, nil, &budget, nil, nil); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	for _, raw := range []string{
		`{"tasks":[{"member":"wrong","prompt":"x"}]}`,
		`{"tasks":[{"member":"A","prompt":"x","after":["A"]}]}`,
		`{"tasks":[{"member":"A","prompt":"x","after":["nobody"]}]}`,
		`{"tasks":[{"member":"A","prompt":"x","context":"snapshot"}]}`,
		`{"tasks":[{"member":"A","engine":"codex","prompt":"x"}]}`,
		`{"tasks":[{"member":"A","prompt":"x"},{"member":"B","prompt":"y"}]}`,
		`{"tasks":[{"member":"A","prompt":"x"}]} {}`,
	} {
		if _, err := lead.Team.Invoke("tomo_delegate", []byte(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	if len(s.ListRooms(rm.ID)) != 0 {
		t.Fatal("partial batch")
	}
	if _, err := lead.Team.Invoke("tomo_send", []byte(`{"to":"Lead","message":"self"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"x"}]}`)); err != nil {
		t.Fatal(err)
	}
	a := calls.next(t)
	if a.Team.CanDelegate {
		t.Fatal("budget reset in child")
	}
	if _, err := a.Team.Invoke("tomo_send", []byte(`{"to":"parent","message":"oops"}`)); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"B","prompt":"z"}]}`)); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	lead.answer("started")
	a.finish <- errors.New("worker unavailable")
	again := calls.next(t)
	if !strings.Contains(again.Prompt, "worker unavailable") {
		t.Fatal(again.Prompt)
	}
	again.answer("partial")
	if got := awaitRun(t, s, lead.Team.RunID, false); got.Step != 2 {
		t.Fatal(got)
	}
}

func TestManualBatchDependenceReuseAndSnapshot(t *testing.T) {
	s, rm, calls := setupTeam(t)
	input, _ := s.PostCrossAgentMessage(rm.ID, "A", "first")
	_, _ = s.PostCrossAgentMessage(rm.ID, "B", "second")
	child, _, err := s.SpawnSubthread(t.Context(), rm.ID, SpawnSubthreadRequest{MemberID: rm.Members[1].ID, Context: "snapshot", Cutoff: input.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.PostCrossAgentMessage(rm.ID, "B", "third")
	refs, _ := s.References(child.ID)
	if len(refs) != 1 || refs[0].Text != "first" {
		t.Fatal(refs)
	}
	batch, err := s.Delegate(t.Context(), rm.ID, "", "manual", model.Plan{Tasks: []model.Assignment{{Member: "A", RoomID: child.ID, Prompt: "compute"}, {Member: "B", Prompt: "use", After: []string{"A"}}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	a := calls.next(t)
	if a.Room.ID != child.ID {
		t.Fatal("reuse failed")
	}
	if r, _ := s.GetRun(batch.Tasks[1].RunID); r.Status != model.RunBlocked {
		t.Fatal(r)
	}
	a.answer("sum 10")
	b := calls.next(t)
	if !strings.Contains(b.Prompt, "sum 10") {
		t.Fatal(b.Prompt)
	}
	b.answer("square 100")
	result := awaitRun(t, s, batch.Run.ID, false)
	if result.Step != 0 || len(calls) != 0 || !strings.Contains(result.Result, "square 100") {
		t.Fatal(result)
	}
	summary, err := s.Resume(t.Context(), result.ID, "summarize")
	if err != nil {
		t.Fatal(err)
	}
	final := calls.next(t)
	if !strings.Contains(final.Prompt, "sum 10") || !strings.Contains(final.Prompt, "square 100") {
		t.Fatal(final.Prompt)
	}
	final.answer("ready")
	awaitRun(t, s, summary.ID, false)
	messages, _ := s.ListMessages(b.Room.ID)
	if !slices.ContainsFunc(messages, func(m model.Message) bool { return m.AuthorKind == "relay" && m.SourceRoomID == child.ID }) {
		t.Fatal("missing provenance")
	}
}

func TestInFlightFeedbackModes(t *testing.T) {
	for _, mode := range []string{"queue", "steer", "native"} {
		t.Run(mode, func(t *testing.T) {
			s, rm, calls := setupTeam(t)
			if mode == "native" {
				m := model.EngineCodex
				rm, _ = s.UpdateMember(rm.ID, rm.StewardID, MemberPatch{Engine: &m})
			}
			step := sendLead(t, s, rm, calls)
			step.emit(runtime.Chunk{TextDelta: "in progress"})
			how := mode
			if mode == "native" {
				how = "steer"
			}
			msg, _, err := s.Submit(t.Context(), rm.ID, "new facts", "", how, step.Team.RunID)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "native":
				select {
				case n := <-step.Steering:
					if n.ID != msg.ID || n.Text != "new facts" {
						t.Fatal(n)
					}
					step.OnSteered(n.ID)
				case <-time.After(time.Second):
					t.Fatal("no steer")
				}
				step.answer(" integrated")
				if got := awaitRun(t, s, msg.RunID, false); got.Step != 1 || got.Result != "in progress integrated" {
					t.Fatal(got)
				}
			default:
				if mode == "queue" {
					step.answer(" in full")
				}
				again := calls.next(t)
				step.emit(runtime.Chunk{TextDelta: "obsolete"})
				if !strings.Contains(again.Prompt, "new facts") || !strings.Contains(again.Prompt, "in progress") {
					t.Fatal(again.Prompt)
				}
				again.answer("integrated")
				if got := awaitRun(t, s, msg.RunID, false); got.Step != 2 || got.Result != "integrated" {
					t.Fatal(got)
				}
			}
			msgs, _ := s.ListMessages(rm.ID)
			for _, m := range msgs {
				if m.ID == msg.ID && (m.Delivery == "queued" || m.Delivery == "cancelled") || strings.Contains(m.Content, "obsolete") {
					t.Fatal(m)
				}
			}
		})
	}
}

func TestRestartAndManualResumeOfPendingBatch(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"x"},{"member":"B","prompt":"y"}]}`)); err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	lead.answer("waiting")
	a.answer("A is done")
	awaitRun(t, s, a.Team.RunID, false)
	if _, _, err := s.Submit(t.Context(), b.Room.ID, "pending", "", "queue", b.Team.RunID); err != nil {
		t.Fatal(err)
	}
	// Take a consistent copy of the daemon's durable state while one task is running.
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join(s.stateDir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "state.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	_, _ = s.Stop(lead.Team.RunID)
	awaitRun(t, s, lead.Team.RunID, false)
	restored := NewService(dir, calls)
	for _, id := range []string{lead.Team.RunID, b.Team.RunID} {
		if r, err := restored.GetRun(id); err != nil || r.Status != model.RunInterrupted {
			t.Fatal(r, err)
		}
	}
	if old, err := restored.GetRun(a.Team.RunID); err != nil || old.Result != "A is done" {
		t.Fatal(old, err)
	}
	if len(restored.Runs("", "", true)) != 0 {
		t.Fatal("phantom work")
	}
	msgs, _ := restored.ListMessages(b.Room.ID)
	for _, m := range msgs {
		if m.Delivery == "queued" || m.Status == model.StatusStreaming || m.Status == model.StatusWaiting {
			t.Fatal("phantom pending message")
		}
	}
	r, err := restored.Resume(t.Context(), lead.Team.RunID, "continue with partial results")
	if err != nil {
		t.Fatal(err)
	}
	next := calls.next(t)
	if !strings.Contains(next.Prompt, "A is done") || !strings.Contains(next.Prompt, "interrupted") {
		t.Fatal(next.Prompt)
	}
	next.answer("complete")
	awaitRun(t, restored, r.ID, false)
}

func TestRosterRequiresExplicitOptInAndRespectsOff(t *testing.T) {
	s, rm, calls := setupTeam(t)
	s.SetRoster(func() []model.Member { return []model.Member{{ID: "p1", Alias: "External", Engine: model.EngineDemo}} })
	raw := []byte(`{"tasks":[{"member":"External","prompt":"x"}]}`)
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", raw); !errors.Is(err, ErrMemberNotFound) {
		t.Fatal(err)
	}
	lead.answer("direct")
	awaitRun(t, s, lead.Team.RunID, false)
	if _, err := s.SetTeamMode(rm.ID, "roster"); err != nil {
		t.Fatal(err)
	}
	lead = sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", raw); err != nil {
		t.Fatal(err)
	}
	x := calls.next(t)
	if x.Member.Alias != "External" {
		t.Fatal(x.Member)
	}
	if _, err := s.SetAutoResume(lead.Team.RunID, false); err != nil {
		t.Fatal(err)
	}
	x.answer("verified")
	lead.answer("pending")
	if r := awaitRun(t, s, lead.Team.RunID, false); !strings.Contains(r.Result, "verified") || r.Step != 1 {
		t.Fatal(r)
	}
	if _, err := s.SetTeamMode(rm.ID, "off"); err != nil {
		t.Fatal(err)
	}
	lead = sendLead(t, s, rm, calls)
	if lead.Team != nil {
		t.Fatal("tools should be disabled")
	}
	lead.answer("off")
	if _, err := s.WaitRoom(t.Context(), rm.ID); err != nil {
		t.Fatal(err)
	}
}

func TestReuseKeepsAssignmentHistoryAndPeerCannotReactivateManualJoin(t *testing.T) {
	s, rm, calls := setupTeam(t)
	var childID string
	want := map[string]string{}
	for _, text := range []string{"first reply", "second reply"} {
		batch, err := s.Delegate(t.Context(), rm.ID, "", "manual", model.Plan{Tasks: []model.Assignment{{Member: "A", RoomID: childID, Prompt: "task"}}}, false)
		if err != nil {
			t.Fatal(err)
		}
		a := calls.next(t)
		if _, err := a.Team.Invoke("tomo_send", []byte(`{"to":"parent","message":"note"}`)); err != nil {
			t.Fatal(err)
		}
		childID = a.Room.ID
		want[a.Team.RunID] = text
		a.answer(text)
		if r := awaitRun(t, s, batch.Run.ID, false); r.Step != 0 || !strings.Contains(r.Result, text) || len(calls) > 0 {
			t.Fatal(r)
		}
	}
	if _, _, err := s.SendMessage(t.Context(), childID, "direct", ""); err != nil {
		t.Fatal(err)
	}
	direct := calls.next(t)
	direct.answer("direct answer")
	awaitRun(t, s, direct.Team.RunID, false)
	msgs, _ := s.ListMessages(rm.ID)
	for _, m := range msgs {
		if m.SubthreadID != childID {
			continue
		}
		if want[m.RunID] != m.Content || m.SubthreadStatus != "done" {
			t.Fatal(m)
		}
		delete(want, m.RunID)
	}
	if len(want) != 0 {
		t.Fatal("missing parent cards", want)
	}
}

func TestTerminalOptInIsScopedAndRevocable(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip()
	}
	t.Setenv("SHELL", "/bin/sh")
	s, rm, calls := setupTeam(t)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	defer s.Terminals().Shutdown(ctx)
	initial := sendLead(t, s, rm, calls)
	start := json.RawMessage(`{"action":"start","title":"task"}`)
	if initial.Team.CanTerminal {
		t.Fatal("default granted")
	}
	if _, err := s.AgentTool(initial.Team.Grant, "tomo_terminal", start); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if err := s.SetTerminalAccess(rm.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AgentTool(initial.Team.Grant, "tomo_terminal", start); !errors.Is(err, ErrDenied) {
		t.Fatal("enabling must not upgrade a running task", err)
	}
	initial.answer("done")
	awaitRun(t, s, initial.Team.RunID, false)
	lead := sendLead(t, s, rm, calls)
	if !lead.Team.CanTerminal {
		t.Fatal("missing terminal tool")
	}
	if _, err := lead.Team.Invoke("tomo_terminal", start); err != nil {
		t.Fatal(err)
	}
	list := s.Terminals().List(rm.ID)
	if len(list) != 1 || list[0].OwnerRun != lead.Team.RunID {
		t.Fatal("bad terminal ownership")
	}
	capture := json.RawMessage(`{"action":"capture","id":"` + list[0].ID + `"}`)
	if _, err := lead.Team.Invoke("tomo_terminal", capture); err != nil {
		t.Fatal(err)
	}
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"inspect"}]}`)); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	if child.Team.CanTerminal {
		t.Fatal("unexpected delegated terminal access")
	}
	if _, err := s.AgentTool(child.Team.Grant, "tomo_terminal", capture); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	child.answer("OK")
	if err := s.SetTerminalAccess(rm.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := lead.Team.Invoke("tomo_terminal", capture); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := s.Stop(lead.Team.RunID); err != nil {
		t.Fatal(err)
	}
	awaitRun(t, s, lead.Team.RunID, false)
	for {
		cur, err := s.Terminals().Get(list[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if cur.Ended {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("owned shell survived cancellation")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRecoveryPreservesQuestionsDependenciesAndReturnsOnce(t *testing.T) {
	s, rm, calls := setupTeam(t)
	batch, err := s.Delegate(t.Context(), rm.ID, "", "goal", model.Plan{
		Continue: "combine both",
		Tasks:    []model.Assignment{{Member: "A", Key: "start", Prompt: "ask"}, {Member: "B", Prompt: "check", After: []string{"start"}}},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	a := calls.next(t)
	if _, err := a.Team.Invoke("tomo_ask_user", []byte(`{"question":"which color?"}`)); err != nil {
		t.Fatal(err)
	}
	a.answer("")
	question := awaitRun(t, s, batch.Run.ID, true)
	if question.ID != a.Team.RunID || question.Status != model.RunInput {
		t.Fatal(question)
	}
	if _, _, err := s.Submit(t.Context(), rm.ID, "also check contrast", "", "queue", batch.Run.ID); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(s.stateDir, "state.json"))
	if err != nil || strings.Contains(string(data), a.Team.Grant) {
		t.Fatal("unsafe snapshot", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "state.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	_, _ = s.Stop(batch.Run.ID)
	awaitRun(t, s, batch.Run.ID, false)
	restored := NewService(dir, calls)
	// A second reboot without any input should be a no-op.
	restored = NewService(dir, calls)
	q := awaitRun(t, restored, batch.Run.ID, true)
	if q.ID != question.ID || q.Question != "which color?" || len(calls) != 0 || len(restored.Runs("", batch.Run.ID, true)) != 3 {
		t.Fatal(q)
	}
	if _, err := restored.AgentTool(a.Team.Grant, "tomo_ask_user", []byte(`{}`)); !errors.Is(err, ErrDenied) {
		t.Fatal("grant survived restart")
	}
	if _, _, err := restored.Submit(t.Context(), q.RoomID, "teal", "", "steer", q.ID); err != nil {
		t.Fatal(err)
	}
	reply := calls.next(t)
	if reply.Team.Grant == a.Team.Grant || !strings.Contains(reply.Prompt, "which color?") || !strings.Contains(reply.Prompt, "teal") {
		t.Fatal(reply.Prompt)
	}
	reply.answer("blue-green")
	check := calls.next(t)
	if check.Member.Alias != "B" || !strings.Contains(check.Prompt, "blue-green") {
		t.Fatal(check.Prompt)
	}
	check.answer("approved")
	lead := calls.next(t)
	for _, want := range []string{"combine both", "blue-green", "approved", "also check contrast"} {
		if !strings.Contains(lead.Prompt, want) {
			t.Fatal(lead.Prompt)
		}
	}
	lead.answer("finished")
	final := awaitRun(t, restored, batch.Run.ID, false)
	if final.Step != 1 || final.Result != "finished" || len(calls) != 0 || len(restored.Runs("", "", true)) != 0 {
		t.Fatal(final)
	}
}

func TestPreciseMentionsAndGroupDelivery(t *testing.T) {
	members := []model.Member{{Alias: "A"}, {Alias: "Alice"}, {Alias: "阿青"}, {Alias: "阿青助手"}, {Alias: "allie"}}
	for text, want := range map[string]string{"请@Alice帮忙，@阿青助手 核对": "Alice 阿青助手", "@Alice. @alice @A!": "A Alice", "@allie": "allie", "mail@all.example.org": "", "@所有人": "A Alice 阿青 阿青助手 allie"} {
		var names []string
		for _, m := range mentionedTargets(model.Room{Members: members}, text) {
			names = append(names, m.Alias)
		}
		if strings.Join(names, " ") != want {
			t.Fatal(text, names)
		}
	}
	s, rm, calls := setupTeam(t)
	a := sendLead(t, s, rm, calls)
	multi, _, err := s.Submit(t.Context(), rm.ID, "@all check", "", "queue", "")
	if err != nil || multi.Delivery != "queued" || len(multi.Deliveries) != 3 {
		t.Fatal(err, multi)
	}
	if len(multi.DeliveryTargets) != len(rm.Members) {
		t.Fatal("missing recipient labels")
	}
	for i, target := range multi.DeliveryTargets {
		if target.Alias != rm.Members[i].Alias || multi.Deliveries[target.RunID] == "" {
			t.Fatal("receipt is not in addressed member order")
		}
	}
	b, c := calls.next(t), calls.next(t)
	if _, err := s.Stop(a.Team.RunID); err != nil {
		t.Fatal(err)
	}
	awaitRun(t, s, a.Team.RunID, false)
	b.answer("OK")
	c.answer("OK")
	awaitRun(t, s, b.Team.RunID, false)
	awaitRun(t, s, c.Team.RunID, false)
	list, _ := s.ListMessages(rm.ID)
	index := slices.IndexFunc(list, func(m model.Message) bool { return m.ID == multi.ID })
	if index < 0 || list[index].Delivery != "partial" || list[index].Deliveries[a.Team.RunID] != "cancelled" || multi.Deliveries[a.Team.RunID] != "queued" {
		t.Fatal("incorrect multi-recipient update")
	}
	if !slices.Equal(list[index].DeliveryTargets, multi.DeliveryTargets) {
		t.Fatal("recipient names changed when a task stopped")
	}
}

func TestScopedInspectionAndGroupedWindowRequests(t *testing.T) {
	s, rm, calls := setupTeam(t)
	stream, unsub := s.SubscribeViews(rm.ID, nil)
	defer unsub()
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"view":"window","tasks":[{"member":"A","prompt":"x"},{"member":"B","prompt":"y"}]}`)); err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	var views [][]string
	for len(stream) > 0 {
		ev := <-stream
		if ev.Type == "open_rooms" && ev.View == "window" {
			views = append(views, ev.RoomIDs)
		}
	}
	if len(views) != 1 || len(views[0]) != 2 || !slices.Contains(views[0], a.Room.ID) || !slices.Contains(views[0], b.Room.ID) {
		t.Fatal(views)
	}
	inspect := json.RawMessage(`{"action":"inspect","run_id":"` + b.Team.RunID + `"}`)
	stop := json.RawMessage(`{"action":"stop","run_id":"` + b.Team.RunID + `"}`)
	b.emit(runtime.Chunk{TextDelta: "in progress", ThinkingDelta: "not for caller"})
	if _, err := a.Team.Invoke("tomo_tasks", inspect); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := a.Team.Invoke("tomo_tasks", stop); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := a.Team.Invoke("tomo_send", []byte(`{"to":"`+b.Team.RunID+`","message":"halt","steer":true}`)); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	out, err := lead.Team.Invoke("tomo_tasks", inspect)
	if err != nil || strings.Contains(out, "not for caller") || !strings.Contains(out, "in progress") {
		t.Fatal(err, out)
	}
	if _, err := lead.Team.Invoke("tomo_tasks", stop); err != nil {
		t.Fatal(err)
	}
	awaitRun(t, s, b.Team.RunID, false)
	after, err := lead.Team.Invoke("tomo_tasks", inspect)
	if err != nil || !strings.Contains(after, "cancelled") {
		t.Fatal("cached or stale inspection", err, after)
	}
	if _, err := a.Team.Invoke("tomo_ask_user", []byte(`{"question":"next?"}`)); err != nil {
		t.Fatal(err)
	}
	a.answer("")
	lead.answer("waiting")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, question, err := s.WaitRoomFor(ctx, rm.ID, true)
	if err != nil || question == nil || question.ID != a.Team.RunID || question.Question != "next?" {
		t.Fatal(question, err)
	}
	_, _ = s.Stop(lead.Team.RunID)
	awaitRun(t, s, lead.Team.RunID, false)
}

func TestResumeSuspendedQuestionDoesNotNeedAProviderTurn(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_ask_user", []byte(`{"question":"which operation?"}`)); err != nil {
		t.Fatal(err)
	}
	lead.answer("A and B are 21")
	q := awaitRun(t, s, lead.Team.RunID, true)
	old, err := s.Stop(q.ID)
	if err != nil || old.Unanswered != q.Question || old.Status != model.RunCancelled {
		t.Fatal(err, old)
	}
	pending, err := s.Resume(t.Context(), q.ID, "")
	if err != nil || pending.Status != model.RunInput || pending.Question != q.Question || len(calls) != 0 || pending.ResumedFrom != q.ID {
		t.Fatal(err, pending)
	}
	if _, _, err := s.Submit(t.Context(), rm.ID, "add", "", "steer", pending.ID); err != nil {
		t.Fatal(err)
	}
	step := calls.next(t)
	if !strings.Contains(step.Prompt, "add") || !strings.Contains(step.Prompt, "which operation?") {
		t.Fatal(step.Prompt)
	}
	step.answer("42")
	if got := awaitRun(t, s, pending.ID, false); got.Step != 1 || got.Result != "42" {
		t.Fatal(got)
	}
}
func TestImportedDuplicateIDsDoNotLoseRuns(t *testing.T) {
	s, _, calls := setupTeam(t)
	m := model.Member{ID: "fixed", Alias: "Copy", Engine: model.EngineDemo, IsSteward: true}
	rm := s.CreateRoom("Parallel", []model.Member{m, m}, "")
	rm, err := s.AddMembers(rm.ID, []model.Member{m})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, p := range rm.Members {
		if p.ID == "" || ids[p.ID] || p.IsSteward != (p.ID == rm.StewardID) {
			t.Fatal(rm.Members)
		}
		ids[p.ID] = true
	}
	missing := "bad-leader"
	if _, err := s.UpdateRoom(rm.ID, nil, &missing, nil, nil, nil); !errors.Is(err, ErrMemberNotFound) {
		t.Fatal(err)
	}
	_, bots, err := s.SendMessage(t.Context(), rm.ID, "answer", "all")
	if err != nil || len(bots) != 3 {
		t.Fatal(err, bots)
	}
	for range bots {
		calls.next(t).answer("here")
	}
	for _, b := range bots {
		if r := awaitRun(t, s, b.RunID, false); r.Result != "here" {
			t.Fatal(r)
		}
	}
	if rm, _ := s.GetRoom(rm.ID); len(rm.ActiveRuns) != 0 {
		t.Fatal(rm.ActiveRuns)
	}
}

func TestReuseMatchesCallerIDAndLimitsAuthority(t *testing.T) {
	s, rm, calls := setupTeam(t)
	agent := rm.Members[1]
	s.SetRoster(func() []model.Member {
		return []model.Member{{ID: "outsider", AgentID: "outsider", Alias: "Guest", Engine: model.EngineDemo}}
	})
	if _, err := s.SetTeamMode(rm.ID, "roster"); err != nil {
		t.Fatal(err)
	}
	batch, err := s.Delegate(t.Context(), rm.ID, "", "first", model.Plan{Tasks: []model.Assignment{{Member: agent.ID, Prompt: "test"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	if !child.Room.Delegated || child.Room.TeamMode == "roster" {
		t.Fatal("room authorization leaked")
	}
	child.answer("one")
	awaitRun(t, s, batch.Run.ID, false)
	if _, err := s.SetTeamMode(rm.ID, "invited"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetTeamMode(child.Room.ID, "roster"); err != nil {
		t.Fatal(err)
	}
	private, _, err := s.SpawnSubthread(t.Context(), rm.ID, SpawnSubthreadRequest{MemberID: agent.ID, Title: "private thread"})
	if err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	reuse := func(id string) error {
		data, _ := json.Marshal(model.Plan{Tasks: []model.Assignment{{Member: agent.ID, RoomID: id, Prompt: "again"}}})
		_, err := lead.Team.Invoke("tomo_delegate", data)
		return err
	}
	sessions, err := lead.Team.Invoke("tomo_tasks", []byte(`{"action":"sessions"}`))
	if err != nil || !strings.Contains(sessions, child.Room.ID) || strings.Contains(sessions, private.ID) {
		t.Fatal("private thread leaked")
	}
	if err := reuse(private.ID); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if err := reuse(child.Room.ID); err != nil {
		t.Fatal(err)
	}
	next := calls.next(t)
	if next.Room.ID != child.Room.ID || next.Member.ID != child.Member.ID {
		t.Fatal(next.Room.ID, next.Member.ID)
	}
	if _, err := next.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"Guest","prompt":"forbidden"}]}`)); !errors.Is(err, ErrMemberNotFound) {
		t.Fatal(err)
	}
	if _, err := s.SetAutoResume(lead.Team.RunID, false); err != nil {
		t.Fatal(err)
	}
	next.answer("two")
	lead.answer("ok")
	awaitRun(t, s, lead.Team.RunID, false)
}

func TestManualGoalBelongsToRunAndBudgetIsStable(t *testing.T) {
	s, rm, calls := setupTeam(t)
	budget := 1
	if _, err := s.UpdateRoom(rm.ID, nil, nil, &budget, nil, nil); err != nil {
		t.Fatal(err)
	}
	plan := model.Plan{Tasks: []model.Assignment{{Member: "A", Prompt: "test"}}}
	batch, err := s.Delegate(t.Context(), rm.ID, "", "goal", plan, false)
	if err != nil {
		t.Fatal(err)
	}
	messages, _ := s.ListMessages(rm.ID)
	if messages[0].RunID != batch.Run.ID || messages[0].Content != "goal" {
		t.Fatal(messages[0])
	}
	worker := calls.next(t)
	budget = 32
	if _, err := s.UpdateRoom(rm.ID, nil, nil, &budget, nil, nil); !errors.Is(err, ErrRoomBusy) {
		t.Fatal(err)
	}
	if _, err := worker.Team.Invoke("tomo_send", []byte(`{"to":"parent","message":"too many"}`)); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	worker.answer("ok")
	awaitRun(t, s, batch.Run.ID, false)
}
func TestQuestionsAreBoundToAnExactStep(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	ask := func(x invocation, text string) model.Run {
		data, _ := json.Marshal(map[string]string{"question": text})
		if _, err := x.Team.Invoke("tomo_ask_user", data); err != nil {
			t.Fatal(err)
		}
		x.answer(text)
		return awaitRun(t, s, x.Team.RunID, true)
	}
	first := ask(lead, "first?")
	if first.WaitingSince == nil {
		t.Fatal("missing time")
	}
	if _, _, err := s.Reply(t.Context(), first.ID, first.Step, "one"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Reply(t.Context(), first.ID, first.Step, "copy"); !errors.Is(err, ErrQuestionChanged) {
		t.Fatal(err)
	}
	next := calls.next(t)
	second := ask(next, "second?")
	if _, _, err := s.Reply(t.Context(), first.ID, first.Step, "stale"); !errors.Is(err, ErrQuestionChanged) {
		t.Fatal(err)
	}
	if _, _, err := s.Reply(t.Context(), second.ID, second.Step, "two"); err != nil {
		t.Fatal(err)
	}
	end := calls.next(t)
	if strings.Contains(end.Prompt, "stale") || !strings.Contains(end.Prompt, "two") {
		t.Fatal(end.Prompt)
	}
	end.answer("done")
	if final := awaitRun(t, s, second.ID, false); final.WaitingSince != nil || final.Step != 3 {
		t.Fatal(final)
	}
}
func TestQuotesCannotRouteMessages(t *testing.T) {
	s, rm, calls := setupTeam(t)
	text := "> @all\n  > @B\n```sh\n@所有人\n```\n`@Lead` 看看结果 @A"
	_, bots, err := s.SendMessage(t.Context(), rm.ID, text, "")
	if err != nil || len(bots) != 1 || bots[0].AuthorName != "A" {
		t.Fatal(err, bots)
	}
	only := calls.next(t)
	if only.Prompt != text {
		t.Fatal("message changed")
	}
	only.answer("done")
	awaitRun(t, s, only.Team.RunID, false)
}
func TestOpenOwnedRoomsAsAGroup(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", json.RawMessage(`{"tasks":[{"member":"A","title":"A","prompt":"one"},{"member":"B","title":"B","prompt":"two"}]}`)); err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	unrelated := s.CreateRoom("Unrelated", []model.Member{{Alias: "U"}}, "")
	stream, cancel := s.SubscribeView(rm.ID)
	defer cancel()
	<-stream
	for _, ids := range [][]string{{}, {rm.ID}, {a.Room.ID, a.Room.ID}, {b.Room.ID, unrelated.ID}, {"absent"}} {
		if err := s.ShowRooms(rm.ID, "tiles", ids); err == nil {
			t.Fatalf("accepted invalid room selection %v", ids)
		}
	}
	views, _ := json.Marshal(map[string]any{"action": "open", "run_ids": []string{b.Team.RunID, a.Team.RunID}, "view": "tiles"})
	if _, err := a.Team.Invoke("tomo_tasks", views); !errors.Is(err, ErrDenied) {
		t.Fatal("peer gained control", err)
	}
	if _, err := lead.Team.Invoke("tomo_tasks", views); err != nil {
		t.Fatal(err)
	}
	ids := []string{b.Room.ID, a.Room.ID}
	if err := s.ShowRooms(rm.ID, "window", ids); err != nil {
		t.Fatal(err)
	}
	ids[0] = "mutated"
	for _, expected := range []string{"tiles", "window"} {
		select {
		case event := <-stream:
			if event.Type != "open_rooms" || event.View != expected || event.RoomID != rm.ID || !slices.Equal(event.RoomIDs, []string{b.Room.ID, a.Room.ID}) {
				t.Fatalf("unexpected view %+v", event)
			}
		case <-time.After(time.Second):
			t.Fatal("view not delivered")
		}
	}
	if _, err := s.Stop(lead.Team.RunID); err != nil {
		t.Fatal(err)
	}
	awaitRun(t, s, lead.Team.RunID, false)
}

// A simulated daemon restart must also retire the old process's context
// callbacks. Otherwise a late test cancellation can rewrite the restored
// state or race TempDir cleanup.
func restartAfterCheckpoint(s *Service, calls controlled) *Service {
	s.mu.Lock()
	for _, e := range s.live {
		if e.unwatch != nil {
			e.unwatch()
		}
	}
	s.mu.Unlock()
	return NewService(s.stateDir, calls)
}

func TestOnlyTargetedRepliesAfterQuestionCanResume(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	// A user update queued before the question must stay queued, even across a restart.
	for i := 0; i < maxFeedback; i++ {
		if _, _, err := s.Submit(t.Context(), rm.ID, "existing note", "", "queue", lead.Team.RunID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := lead.Team.Invoke("tomo_ask_user", []byte(`{"question":"which door?"}`)); err != nil {
		t.Fatal(err)
	}
	lead.answer("")
	q := awaitRun(t, s, lead.Team.RunID, true)
	if q.Status != model.RunInput || len(calls) > 0 {
		t.Fatal("previous update answered later question", q)
	}
	restored := restartAfterCheckpoint(s, calls)
	q = awaitRun(t, restored, q.ID, true)
	if q.Status != model.RunInput || q.Pending != maxFeedback {
		t.Fatal("lost question after restart", q)
	}
	if _, _, err := restored.Reply(t.Context(), q.ID, q.Step, "south door"); err != nil {
		t.Fatal("reply blocked by a full queue", err)
	}
	next := calls.next(t)
	if !strings.Contains(next.Prompt, "south door") || strings.Count(next.Prompt, "existing note") != maxFeedback {
		t.Fatal("lost input")
	}
	next.answer("ready")
	awaitRun(t, restored, q.ID, false)
}

func TestBroadcastIsAnUpdateNotAQuestionAnswer(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_ask_user", []byte(`{"question":"which door?"}`)); err != nil {
		t.Fatal(err)
	}
	lead.answer("")
	q := awaitRun(t, s, lead.Team.RunID, true)
	m, _, err := s.Submit(t.Context(), rm.ID, "group reminder", "all", "steer", "")
	if err != nil || len(m.Deliveries) != 3 {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		f := calls.next(t)
		if f.Member.Alias == "Lead" {
			t.Fatal("early answer")
		}
		f.answer("ok")
	}
	if got, _ := s.GetRun(q.ID); got.Status != model.RunInput || len(calls) > 0 {
		t.Fatal("group update consumed the question", got)
	}
	if _, _, err := s.Reply(t.Context(), q.ID, q.Step, "north"); err != nil {
		t.Fatal(err)
	}
	resumed := calls.next(t)
	if !strings.Contains(resumed.Prompt, "group reminder") || !strings.Contains(resumed.Prompt, "north") {
		t.Fatal("lost updates")
	}
	resumed.answer("done")
	awaitRun(t, s, q.ID, false)
}

func TestImmediateReplyBetweenQuestionAndTurnEnd(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_ask_user", []byte(`{"question":"time?"}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Submit(t.Context(), rm.ID, "noon", "", "queue", lead.Team.RunID); err != nil {
		t.Fatal(err)
	}
	lead.answer("")
	next := calls.next(t)
	if !strings.Contains(next.Prompt, "noon") || !strings.Contains(next.Prompt, "time?") {
		t.Fatal("lost early answer")
	}
	next.answer("done")
	awaitRun(t, s, lead.Team.RunID, false)
}

func waitUntilRun(t *testing.T, s *Service, id string, ready func(model.Run) bool) model.Run {
	t.Helper()
	deadline := time.After(6 * time.Second)
	for {
		s.mu.RLock()
		changed := s.changed
		r := cloneRun(s.runs[id])
		s.mu.RUnlock()
		if ready(r) {
			return r
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatalf("timeout: %s step %d, %d/%d", r.Status, r.Step, r.Remaining, r.Total)
		}
	}
}
func TestAgentCanSelectVisibleSourcesButNotLaterOrForeignMessages(t *testing.T) {
	s, rm, calls := setupTeam(t)
	other := s.CreateRoom("other", rm.Members, "")
	foreign, _ := s.PostCrossAgentMessage(other.ID, "unrelated", "not shared")
	first, _ := s.PostCrossAgentMessage(rm.ID, "A", "first")
	_, _ = s.PostCrossAgentMessage(rm.ID, "B", "not requested")
	selected, _ := s.PostCrossAgentMessage(rm.ID, "B", strings.Repeat("甲", 1450)+"hidden-tail")
	lead := sendLead(t, s, rm, calls)
	later, _ := s.PostCrossAgentMessage(rm.ID, "B", "too late")
	plan := func(ids ...string) error {
		raw, _ := json.Marshal(model.Plan{Tasks: []model.Assignment{
			{Member: "A", Prompt: "check", Context: "selected", References: ids},
			{Member: "B", Prompt: "compare", Context: "relevant"},
		}})
		_, err := lead.Team.Invoke("tomo_delegate", raw)
		return err
	}
	for _, ids := range [][]string{{foreign.ID}, {first.ID, later.ID}, {selected.ID, selected.ID}, nil} {
		if err := plan(ids...); err == nil {
			t.Fatal("unavailable selection accepted")
		}
	}
	if len(s.ListRooms(rm.ID)) != 0 {
		t.Fatal("partial plan")
	}
	if err := plan(selected.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	if a.Member.Alias != "A" {
		a, b = b, a
	}
	if len(a.References) != 2 || a.References[0].MessageID != first.ID || a.References[1].MessageID != selected.ID || !a.References[1].Truncated || strings.Contains(a.References[1].Text, "hidden-tail") {
		t.Fatal("did not preserve visible excerpt bounds and ordering")
	}
	if len(b.References) != 4 || b.References[len(b.References)-1].Text != "目标 31" {
		t.Fatal("recent context changed after step began")
	}
	lead.answer("delegated")
	a.answer("A")
	b.answer("B")
	calls.next(t).answer("done")
	awaitRun(t, s, lead.Team.RunID, false)
}

func TestUnspecifiedAgentContextDoesNotImportHistory(t *testing.T) {
	s, rm, calls := setupTeam(t)
	_, _ = s.PostCrossAgentMessage(rm.ID, "A", "private history for the caller")
	lead := sendLead(t, s, rm, calls)
	defer s.Shutdown(context.Background())
	receipt, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","title":"independent","prompt":"2+2"},{"member":"B","title":"compare","prompt":"use history","context":"relevant"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	if a.Member.Alias == "B" {
		a, b = b, a
	}
	if len(a.References) != 0 || a.Room.ContextMode != "empty" || a.Room.ContextCount != 0 || strings.Contains(a.Prompt, "private history") {
		t.Fatal("an omitted context transferred additional history")
	}
	if b.Room.ContextMode != "relevant" || b.Room.ContextCount != 2 || len(b.References) != 2 {
		t.Fatal("explicit recent context missing")
	}
	var result struct {
		Tasks []struct {
			Context string `json:"context_mode"`
			Count   *int   `json:"context_count"`
		}
	}
	if err := json.Unmarshal([]byte(receipt), &result); err != nil || len(result.Tasks) != 2 ||
		result.Tasks[0].Context != "empty" || result.Tasks[0].Count == nil || *result.Tasks[0].Count != 0 ||
		result.Tasks[1].Context != "relevant" || result.Tasks[1].Count == nil || *result.Tasks[1].Count != 2 {
		t.Fatal("receipt does not report actual imports")
	}
	lead.answer("asked")
	a.answer("4")
	b.answer("ok")
	calls.next(t).answer("done")
	awaitRun(t, s, lead.Team.RunID, false)
}
