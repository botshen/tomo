//go:build darwin || linux

package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/terminal"
)

func startJob(t *testing.T, lead invocation, title, text string) string {
	t.Helper()
	data, _ := json.Marshal(map[string]string{"action": "exec", "title": title, "text": text})
	val, err := lead.Team.Invoke("tomo_terminal", data)
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		ID string `json:"id"`
	}
	if err = json.Unmarshal([]byte(val), &rec); err != nil || rec.ID == "" {
		t.Fatal("no exec receipt")
	}
	return rec.ID
}

func TestAgentTerminalsNotifyWithoutOpeningViews(t *testing.T) {
	for _, test := range []struct {
		action, view string
		approve      bool
	}{{"start", "window", false}, {"exec", "", false}, {"exec", "side", false}, {"exec", "window", true}} {
		t.Run(test.action+"-"+test.view, func(t *testing.T) {
			s, rm, calls := setupTeam(t)
			defer s.Terminals().Shutdown(context.Background())
			if err := s.SetTerminalPolicy(rm.ID, true, test.approve); err != nil {
				t.Fatal(err)
			}
			lead := sendLead(t, s, rm, calls)
			events, cancel := s.SubscribeView(rm.ID)
			defer cancel()
			args := map[string]string{"action": test.action, "view": test.view}
			if test.action == "exec" {
				args["text"] = "printf background"
			}
			raw, _ := json.Marshal(args)
			if _, err := lead.Team.Invoke("tomo_terminal", raw); err != nil {
				t.Fatal(err)
			}
			if test.approve {
				if err := s.ResolveApproval(s.Approvals()[0].ID, true); err != nil {
					t.Fatal(err)
				}
			}
			term := s.Terminals().List(rm.ID)[0]
			if _, err := lead.Team.Invoke("tomo_terminal", []byte(`{"action":"open","view":"window","id":"`+term.ID+`"}`)); err == nil {
				t.Fatal("legacy open could still take over the screen")
			}
			lead.answer("submitted")
			if term.Job {
				next := calls.next(t)
				if !strings.Contains(next.Prompt, term.ID) {
					t.Fatal("lost exit status")
				}
				next.answer("done")
			}
			awaitRun(t, s, lead.Team.RunID, false)
			seen := false
			for len(events) > 0 {
				event := <-events
				if event.Type == "terminal_changed" && event.TerminalID == term.ID {
					seen = true
					if event.View != "" {
						t.Fatal("unexpected presentation", event.View)
					}
				}
			}
			if !seen {
				t.Fatal("missing background terminal notification")
			}
		})
	}
}

func TestTerminalSlotsRenewAfterEachBatch(t *testing.T) {
	s, rm, calls := setupTeam(t)
	defer s.Terminals().Shutdown(context.Background())
	if err := s.SetTerminalAccess(rm.ID, true); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	root := lead.Team.RunID
	var first, last string
	const batches = terminal.MaxSessions/terminalParallelism + 1
	for batch := range batches {
		for i := range terminalParallelism {
			code := fmt.Sprintf("printf 'job-%d-%d'", batch, i)
			last = startJob(t, lead, "check", code)
			if first == "" {
				first = last
			}
			if _, err := s.Terminals().Wait(t.Context(), last); err != nil {
				t.Fatal(err)
			}
			if startJob(t, lead, "duplicate", code) != last {
				t.Fatal("duplicate command started")
			}
		}
		if _, err := lead.Team.Invoke("tomo_terminal", []byte(`{"action":"exec","text":"printf extra"}`)); !errors.Is(err, errTerminalBatch) {
			t.Fatal("expected batch guidance", err)
		}
		lead.answer("")
		lead = calls.next(t)
		if lead.Team.RunID != root || !strings.Contains(lead.Prompt, last) {
			t.Fatal("missing continuation")
		}
	}
	if _, err := s.Terminals().Get(first); !errors.Is(err, terminal.ErrMissing) {
		t.Fatal("oldest buffer not retired", err)
	}
	frame, err := s.Terminals().Capture(last, 0)
	wantLast := fmt.Sprintf("job-%d-%d", batches-1, terminalParallelism-1)
	if err != nil || !strings.Contains(frame.Data, wantLast) || len(s.Terminals().List(rm.ID)) != terminal.MaxFinished {
		t.Fatal("missing recent output or unbounded history", err)
	}
	lead.answer("done")
	done := awaitRun(t, s, root, false)
	if len(done.Jobs) != batches*terminalParallelism || done.Jobs[0].ID != first || done.Jobs[0].Status != "done" {
		t.Fatal("lost job status")
	}
}

func TestCommandAndChildJoinUsesRealExitCodesOnce(t *testing.T) {
	s, rm, calls := setupTeam(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	defer s.Terminals().Shutdown(ctx)
	if err := s.SetTerminalAccess(rm.ID, true); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	root := lead.Team.RunID
	first := startJob(t, lead, "Check A", "printf 'job-output-a'; exit 7")
	if startJob(t, lead, "Check A", "printf 'job-output-a'; exit 7") != first {
		t.Fatal("duplicate execution")
	}
	// Fast command exits before the model returns its first turn.
	if p, err := s.Terminals().Wait(ctx, first); err != nil || !p.Ended || p.ExitCode != 7 {
		t.Fatal(p.ExitCode, err)
	}
	second := startJob(t, lead, "Check B", "read line; printf 'job-output-b'")
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"inspect"}]}`)); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	child.answer("checked-side")
	awaitRun(t, s, child.Team.RunID, false)
	lead.answer("")
	r := waitUntilRun(t, s, root, func(r model.Run) bool { return r.Status == model.RunChildren && r.Remaining == 1 })
	if r.Total != 3 || r.JobCount != 2 || len(r.Jobs) != 2 || r.Jobs[0].Status != "error" {
		t.Fatalf("incorrect summary %+v", r.RunSummary)
	}
	if len(calls) > 0 {
		t.Fatal("premature join")
	}
	// Cancellation of a waiter must not kill the job.
	timed, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.Terminals().Wait(timed, second); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := s.Terminals().Input(second, "continue\r"); err != nil {
		t.Fatal(err)
	}
	next := calls.next(t)
	if next.Team.RunID != root || !strings.Contains(next.Prompt, "checked-side") || !strings.Contains(next.Prompt, `"exit_code":7`) || !strings.Contains(next.Prompt, `"exit_code":0`) || strings.Contains(next.Prompt, "job-output-") {
		t.Fatal("wrong wakeup information")
	}
	receipt, err := next.Team.Invoke("tomo_terminal", []byte(`{"action":"capture","id":"`+second+`"}`))
	if err != nil || !strings.Contains(receipt, "job-output-b") {
		t.Fatal("output missing", err)
	}
	next.answer("one failed, one passed")
	final := awaitRun(t, s, root, false)
	if final.Status != model.RunDone || final.Step != 2 || final.Total != 0 || len(calls) > 0 || len(final.Jobs) != 2 || final.Jobs[1].Status != "done" {
		t.Fatal(final)
	}
	raw, err := os.ReadFile(filepath.Join(s.stateDir, "state.json"))
	if err != nil || strings.Contains(string(raw), "job-output-") || strings.Contains(string(raw), "read line") {
		t.Fatal("terminal data persisted", err)
	}
}

func TestStopWaitsForOwnedTerminalAndRestartNeverReplaysCommands(t *testing.T) {
	s, rm, calls := setupTeam(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	defer s.Terminals().Shutdown(ctx)
	if err := s.SetTerminalAccess(rm.ID, true); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	id := startJob(t, lead, "Waiting", "read line")
	lead.answer("waiting")
	root := lead.Team.RunID
	waitUntilRun(t, s, root, func(r model.Run) bool { return r.Status == model.RunChildren })
	raw, err := os.ReadFile(filepath.Join(s.stateDir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "state.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	restored := NewService(dir, calls)
	got, err := restored.GetRun(root)
	if err != nil || got.Status != model.RunInterrupted || got.Jobs[0].Status != "interrupted" || len(restored.Terminals().List("")) > 0 {
		t.Fatal(got, err)
	}
	if _, err := s.Stop(root); err != nil {
		t.Fatal(err)
	}
	final := awaitRun(t, s, root, false)
	if final.Status != model.RunCancelled || len(calls) > 0 || final.Jobs[0].Status != "cancelled" {
		t.Fatal(final)
	}
	p, err := s.Terminals().Get(id)
	if err != nil || !p.Ended || !p.Stopped {
		t.Fatal("job not stopped", err)
	}
}

func TestManualTerminalSummaryAndRevocation(t *testing.T) {
	s, rm, calls := setupTeam(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	defer s.Terminals().Shutdown(ctx)
	if err := s.SetTerminalAccess(rm.ID, true); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	root := lead.Team.RunID
	id := startJob(t, lead, "A", "read line")
	lead.answer("waiting")
	waitUntilRun(t, s, root, func(r model.Run) bool { return r.Status == model.RunChildren })
	if _, err := s.SetAutoResume(root, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTerminalAccess(rm.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Terminals().Input(id, "finish\r"); err != nil {
		t.Fatal(err)
	}
	result := awaitRun(t, s, root, false)
	if result.Step != 1 || len(calls) > 0 || !strings.Contains(result.Result, id) {
		t.Fatal(result)
	}
	next, err := s.Resume(t.Context(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	summary := calls.next(t)
	if summary.Team.CanTerminal || !strings.Contains(summary.Prompt, id) {
		t.Fatal("jobs not preserved or stale permission")
	}
	summary.answer("ok")
	awaitRun(t, s, next.ID, false)
}

func TestTerminalApprovalsAreOneShotAndPrivate(t *testing.T) {
	s, rm, calls := setupTeam(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	defer s.Terminals().Shutdown(ctx)
	if err := s.SetTerminalPolicy(rm.ID, true, true); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	if !lead.Team.TerminalAsk {
		t.Fatal("missing approval instruction")
	}
	if _, err := lead.Team.Invoke("tomo_terminal", []byte(`{"action":"start"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal("unreviewed shell", err)
	}
	if _, err := lead.Team.Invoke("tomo_terminal", []byte(`{"action":"exec","text":"printf \u202e"}`)); !errors.Is(err, ErrInvalid) {
		t.Fatal("invisible character", err)
	}
	first := []byte(`{"action":"exec","title":"first","text":"printf 'command-private'"}`)
	second := []byte(`{"action":"exec","title":"second","text":"printf 'declined-private'"}`)
	if _, err := lead.Team.Invoke("tomo_terminal", first); err != nil {
		t.Fatal(err)
	}
	if _, err := lead.Team.Invoke("tomo_terminal", second); err != nil {
		t.Fatal(err)
	}
	if _, err := lead.Team.Invoke("tomo_terminal", second); err != nil {
		t.Fatal(err)
	}
	root := lead.Team.RunID
	lead.answer("")
	waitUntilRun(t, s, root, func(r model.Run) bool { return r.Status == model.RunApproval })
	q := awaitRun(t, s, root, true)
	if q.ApprovalCount != 2 || len(s.Terminals().List("")) > 0 {
		t.Fatal("ran unapproved command", q)
	}
	a := s.Approvals()
	if len(a) != 2 || a[0].Title != "first" || a[0].Directory != rm.WorkDir {
		t.Fatal("wrong approvals")
	}
	raw, err := os.ReadFile(filepath.Join(s.stateDir, "state.json"))
	if err != nil || strings.Contains(string(raw), "-private") {
		t.Fatal("approval content saved", err)
	}
	restored := NewService(s.stateDir, calls)
	if len(restored.Approvals()) > 0 || len(restored.Terminals().List("")) > 0 {
		t.Fatal("approval restored")
	}
	if err = restored.ResolveApproval(a[0].ID, true); !errors.Is(err, ErrFinished) {
		t.Fatal("stale approval", err)
	}
	if err = s.ResolveApproval(a[1].ID, false); err != nil {
		t.Fatal(err)
	}
	if err = s.ResolveApproval(a[1].ID, true); !errors.Is(err, ErrFinished) {
		t.Fatal("revived decision", err)
	}
	if len(s.Terminals().List("")) > 0 || len(calls) > 0 {
		t.Fatal("decline triggered a process")
	}
	decisions := make(chan error, 2)
	for range 2 {
		go func() { decisions <- s.ResolveApproval(a[0].ID, true) }()
	}
	one, two := <-decisions, <-decisions
	if (one == nil) == (two == nil) {
		t.Fatal("expected exactly one accepted click", one, two)
	}
	next := calls.next(t)
	terms := s.Terminals().List("")
	if len(terms) != 1 || terms[0].Title != "first" || !strings.Contains(next.Prompt, `"status":"declined"`) || !strings.Contains(next.Prompt, terms[0].ID) {
		t.Fatal("incorrect join")
	}
	if len(s.Approvals()) > 0 {
		t.Fatal("approval leaked")
	}
	next.answer("done")
	awaitRun(t, s, root, false)
	if _, err = s.UpdateRoom(rm.ID, nil, nil, nil, ptr(t.TempDir()), nil); err != nil {
		t.Fatal(err)
	}
	if s.TerminalAsks(rm.ID) || s.Terminals().Allowed(rm.ID) {
		t.Fatal("terminal permission followed workspace")
	}
}

func TestCancelledOrRevokedDecisionsCannotExecute(t *testing.T) {
	for _, stop := range []bool{false, true} {
		s, rm, calls := setupTeam(t)
		if err := s.SetTerminalPolicy(rm.ID, true, true); err != nil {
			t.Fatal(err)
		}
		lead := sendLead(t, s, rm, calls)
		if _, err := lead.Team.Invoke("tomo_terminal", []byte(`{"action":"exec","title":"command","text":"printf should-never-run"}`)); err != nil {
			t.Fatal(err)
		}
		root := lead.Team.RunID
		lead.answer("")
		waitUntilRun(t, s, root, func(r model.Run) bool { return r.Status == model.RunApproval })
		id := s.Approvals()[0].ID
		if stop {
			if _, err := s.Stop(root); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := s.SetTerminalAccess(rm.ID, false); err != nil {
				t.Fatal(err)
			}
			next := calls.next(t)
			if next.Team.CanTerminal || !strings.Contains(next.Prompt, "declined") {
				t.Fatal("missing revocation")
			}
			next.answer("stopped")
		}
		awaitRun(t, s, root, false)
		if err := s.ResolveApproval(id, true); !errors.Is(err, ErrFinished) {
			t.Fatal(err)
		}
		if len(s.Approvals()) != 0 || len(s.Terminals().List("")) > 0 || len(calls) > 0 {
			t.Fatal("stale approval")
		}
	}
}

func TestSharedWorkerCommandsSurviveCorrectionsWithoutRerun(t *testing.T) {
	s, rm, calls := setupTeam(t)
	defer s.Terminals().Shutdown(t.Context())
	if _, err := s.SetProjectAccess(rm.ID, rm.WorkDir, true); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"check"}]}`)); err != nil {
		t.Fatal(err)
	}
	worker := calls.next(t)
	command := "read line; printf 'worker-complete'"
	id := startJob(t, worker, "worker job", command)
	if _, err := lead.Team.Invoke("tomo_terminal", []byte(`{"action":"capture","id":"`+id+`"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal("caller gained control of delegated shell", err)
	}
	lead.answer("sent")
	worker.answer("started")
	waitUntilRun(t, s, worker.Team.RunID, func(r model.Run) bool { return r.Status == model.RunChildren })
	if _, _, err := s.Submit(t.Context(), worker.Room.ID, "change the output format", "", "steer", worker.Team.RunID); err != nil {
		t.Fatal(err)
	}
	update := calls.next(t)
	if !strings.Contains(update.Prompt, id) || strings.Contains(update.Prompt, command) {
		t.Fatal("pending job identity missing or command leaked")
	}
	if replay := startJob(t, update, "new label", command); replay != id || len(s.Terminals().List(worker.Room.ID)) != 1 {
		t.Fatal("duplicate command execution")
	}
	update.answer("reused")
	if err := s.Terminals().Input(id, "ok\r"); err != nil {
		t.Fatal(err)
	}
	after := calls.next(t)
	if after.Team.RunID != worker.Team.RunID || !strings.Contains(after.Prompt, `"exit_code":0`) {
		t.Fatal("wrong return target or exit code")
	}
	frame, err := after.Team.Invoke("tomo_terminal", []byte(`{"action":"capture","id":"`+id+`"}`))
	if err != nil || !strings.Contains(frame, "worker-complete") {
		t.Fatal("worker could not inspect its terminal", err)
	}
	after.answer("verified")
	join := calls.next(t)
	if join.Team.RunID != lead.Team.RunID || !strings.Contains(join.Prompt, "verified") {
		t.Fatal("result did not return to caller")
	}
	join.answer("finished")
	awaitRun(t, s, lead.Team.RunID, false)
}

func TestPendingApprovalIsNotRequestedAgainAfterCorrection(t *testing.T) {
	s, rm, calls := setupTeam(t)
	if err := s.SetTerminalPolicy(rm.ID, true, true); err != nil {
		t.Fatal(err)
	}
	step := sendLead(t, s, rm, calls)
	job := []byte(`{"action":"exec","title":"review","text":"printf check"}`)
	if _, err := step.Team.Invoke("tomo_terminal", job); err != nil {
		t.Fatal(err)
	}
	request := s.Approvals()[0]
	step.answer("pending")
	waitUntilRun(t, s, step.Team.RunID, func(r model.Run) bool { return r.Status == model.RunApproval })
	if _, _, err := s.Submit(t.Context(), rm.ID, "only once", "", "steer", step.Team.RunID); err != nil {
		t.Fatal(err)
	}
	updated := calls.next(t)
	receipt, err := updated.Team.Invoke("tomo_terminal", job)
	if err != nil || !strings.Contains(receipt, request.ID) || len(s.Approvals()) != 1 {
		t.Fatal(receipt, err)
	}
	if err := s.ResolveApproval(request.ID, false); err != nil {
		t.Fatal(err)
	}
	again, err := updated.Team.Invoke("tomo_terminal", job)
	if err != nil || !strings.Contains(again, "declined") || len(s.Approvals()) > 0 {
		t.Fatal("declined command was revived", err)
	}
	updated.answer("pending")
	last := calls.next(t)
	if !strings.Contains(last.Prompt, "declined") {
		t.Fatal("missing human decision")
	}
	last.answer("done")
	awaitRun(t, s, step.Team.RunID, false)
}

// The reviewer cannot cherry-pick a green job when other required checks failed.
func TestVerificationChecksRealJobOutcomes(t *testing.T) {
	for _, failed := range []bool{false, true} {
		s, rm, calls := setupTeam(t)
		if err := s.SetTerminalAccess(rm.ID, true); err != nil {
			t.Fatal(err)
		}
		lead := sendLead(t, s, rm, calls)
		green := startJob(t, lead, "unit", "printf ok")
		var red string
		if failed {
			red = startJob(t, lead, "integration", "exit 9")
		}
		lead.answer("running")
		joined := calls.next(t)
		if _, err := joined.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"A","criteria":"check","summary":"green","basis":"job","allow_edits":true}`)); !errors.Is(err, ErrDenied) {
			t.Fatal("job verification must never request edits", err)
		}
		if _, err := joined.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"A","criteria":"both checks passed","summary":"checks green","basis":"job"}`)); err != nil {
			t.Fatal(err)
		}
		joined.answer("checking")
		rev := calls.next(t)
		if rev.Team.Basis != "job" || !strings.Contains(rev.Prompt, green) {
			t.Fatal(rev.Prompt)
		}
		for _, id := range []string{"nonexistent", green} {
			_, err := rev.Team.Invoke("tomo_verify", []byte(`{"action":"report","summary":"green","verdict":"pass","evidence":[{"job_id":"`+id+`"}]}`))
			if (err == nil) != (id == green && !failed) {
				t.Fatal(id, err)
			}
		}
		if failed {
			if _, err := rev.Team.Invoke("tomo_verify", []byte(`{"action":"report","summary":"integration failed","verdict":"revise","evidence":[{"job_id":"`+red+`"}]}`)); err != nil {
				t.Fatal(err)
			}
		}
		rev.answer("")
		final := calls.next(t)
		if final.Team.RunID != lead.Team.RunID {
			t.Fatal("reran a command or delegated a job fix")
		}
		final.answer("done")
		r := awaitRun(t, s, lead.Team.RunID, false)
		if len(r.Children) != 1 || (failed && len(r.Jobs) != 2) || (!failed && len(r.Jobs) != 1) {
			t.Fatal(r)
		}
		s.Terminals().Shutdown(t.Context())
	}
}

func TestInheritedExecReceiptProtectsAlreadyDeliveredCommands(t *testing.T) {
	s, rm, calls := setupTeam(t)
	defer s.Terminals().Shutdown(t.Context())
	if err := s.SetTerminalAccess(rm.ID, true); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	const command = "printf x >> calls.txt; exit 7"
	id := startJob(t, lead, "count calls", command)
	lead.answer("started")
	after := calls.next(t)
	if !strings.Contains(after.Prompt, id) {
		t.Fatal(after.Prompt)
	}
	if _, err := after.Team.Invoke("tomo_handoff", []byte(`{"member":"B","message":"finish the report"}`)); err != nil {
		t.Fatal(err)
	}
	after.answer("")
	b := calls.next(t)
	if b.Member.Alias != "B" || !strings.Contains(b.Prompt, id) || strings.Contains(b.Prompt, command) {
		t.Fatal(b.Prompt)
	}
	req, _ := json.Marshal(map[string]string{"action": "exec", "title": "renamed", "text": command})
	got, err := b.Team.Invoke("tomo_terminal", req)
	if err != nil || !strings.Contains(got, id) || !strings.Contains(got, `"reused":true`) || !strings.Contains(got, `"exit_code":7`) {
		t.Fatal(got, err)
	}
	b.answer("declined to repeat")
	r := awaitRun(t, s, lead.Team.RunID, false)
	if len(r.Jobs) != 1 || len(s.Terminals().List(rm.ID)) != 1 {
		t.Fatal(r.Jobs)
	}
	if data, err := os.ReadFile(filepath.Join(rm.WorkDir, "calls.txt")); err != nil || string(data) != "x" {
		t.Fatalf("actual executions %q %v", data, err)
	}
}

func TestDefaultDelegateCanWriteThroughTerminal(t *testing.T) {
	calls := make(controlled, 4)
	s := NewService(t.TempDir(), calls)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	defer s.Shutdown(ctx)
	rm := s.CreateRoom("team", []model.Member{{Alias: "Lead", Engine: model.EngineDemo, IsSteward: true}, {Alias: "Worker", Engine: model.EngineOpenAI}}, t.TempDir())
	lead := sendLead(t, s, rm, calls)

	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"Worker","prompt":"write file"}]}`)); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	job := startJob(t, child, "write fixture", "printf done > delegate.txt")
	if p, err := s.Terminals().Wait(ctx, job); err != nil || p.ExitCode != 0 {
		t.Fatal("command failed", err)
	}
	if data, err := os.ReadFile(filepath.Join(rm.WorkDir, "delegate.txt")); err != nil || string(data) != "done" {
		t.Fatal("delegate failed to edit project", err)
	}
}
