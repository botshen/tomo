package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

type meteredStep struct {
	runtime.Request
	emit   func(runtime.Chunk)
	finish chan meteredOutcome
}
type meteredOutcome struct {
	res runtime.Result
	err error
}
type meteredRunner chan meteredStep

func (r meteredRunner) Run(ctx context.Context, req runtime.Request, emit func(runtime.Chunk)) (runtime.Result, error) {
	step := meteredStep{req, emit, make(chan meteredOutcome, 1)}
	select {
	case r <- step:
	case <-ctx.Done():
		return runtime.Result{}, ctx.Err()
	}
	select {
	case out := <-step.finish:
		return out.res, out.err
	case <-ctx.Done():
		return runtime.Result{}, ctx.Err()
	}
}
func (r meteredRunner) next(t *testing.T) meteredStep {
	t.Helper()
	select {
	case x := <-r:
		return x
	case <-time.After(3 * time.Second):
		t.Fatal("missing model step")
	}
	return meteredStep{}
}

func TestP0HostAdjudicatedReceiptsAndDailyNoResynthesis(t *testing.T) {
	s, rm, calls := setupTeam(t)
	daily := "daily"
	if _, err := s.UpdateRoom(rm.ID, nil, nil, nil, nil, nil, &daily); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)

	// Routine pure read-only batch without synthesize/auto_resume/continue skips
	// the extra lead-model synthesis turn and posts a structured receipt directly.
	receipt, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","title":"check A","prompt":"read A","read_only":true,"context":"empty"},{"member":"B","title":"check B","prompt":"read B","read_only":true,"context":"empty"}]}`))
	if err != nil || !strings.Contains(receipt, `"auto_resume":false`) {
		t.Fatalf("expected default no-resynthesis receipt, got %q %v", receipt, err)
	}
	a, b := calls.next(t), calls.next(t)
	lead.answer("delegated")
	a.answer("finding-A")
	b.answer("finding-B")

	final := awaitRun(t, s, lead.Team.RunID, false)
	if final.Step != 1 || final.HostOutcome != "done" || len(calls) != 0 {
		t.Fatalf("expected zero second lead turn and done host outcome: %+v", final)
	}
	if !strings.Contains(final.Result, "宿主裁定:done") || !strings.Contains(final.Result, "finding-A") || !strings.Contains(final.Result, "finding-B") {
		t.Fatalf("missing host-adjudicated structured receipt: %s", final.Result)
	}
	msgs, _ := s.ListMessages(rm.ID)
	foundReceipt := false
	for _, m := range msgs {
		if m.AuthorKind == "system" && m.AuthorName == "协作回执" && strings.Contains(m.Content, "finding-A") {
			foundReceipt = true
			break
		}
	}
	if !foundReceipt {
		t.Fatal("structured receipt was not posted to room timeline")
	}

	// If a read-only child fails, the lead IS woken to handle the failure even
	// when synthesize was omitted.
	lead2 := sendLead(t, s, rm, calls)
	if _, err := lead2.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","title":"fail A","prompt":"read A","read_only":true,"context":"empty"}]}`)); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	lead2.answer("delegated")
	child.finish <- errors.New("boom")
	woken := calls.next(t)
	if woken.Team.RunID != lead2.Team.RunID || !strings.Contains(woken.Prompt, "宿主裁定:failed") {
		t.Fatalf("lead was not woken on failure: %s", woken.Prompt)
	}
	woken.answer("reported failure")
	awaitRun(t, s, lead2.Team.RunID, false)
}

func TestP0VerifyBlocksSelfAttestationAndDetectsStaleProof(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	s, rm, calls := setupTeam(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", rm.WorkDir, "-c", "core.hooksPath=" + os.DevNull, "-c", "user.name=Test", "-c", "user.email=t@example.invalid"}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "--template=")
	if err := os.WriteFile(filepath.Join(rm.WorkDir, "app.go"), []byte("package app\nconst limit = 10\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "app.go")
	git("commit", "-qm", "init")

	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"synthesize":true,"tasks":[{"member":"A","title":"check","prompt":"check app.go","read_only":true,"context":"empty"}]}`)); err != nil {
		t.Fatal(err)
	}
	worker := calls.next(t)
	lead.answer("delegated")
	worker.answer("limit is 10")
	joined := calls.next(t)

	// Because lead had child work in a Git workspace, verbal basis=answer is rejected.
	if _, err := joined.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"B","criteria":"check limit","summary":"limit is 10","basis":"answer"}`)); !errors.Is(err, ErrDenied) {
		t.Fatalf("expected ErrDenied for self-attestation after child work, got %v", err)
	}
	// Ground-truth source verification succeeds and pins ProofHead + ProofSum.
	if _, err := joined.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"B","criteria":"check limit","summary":"limit is 10","basis":"source"}`)); err != nil {
		t.Fatal(err)
	}
	reviewer := calls.next(t)
	joined.answer("verifying")
	if _, err := reviewer.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"pass","summary":"verified","evidence":[{"path":"app.go","line":2,"contains":"limit = 10"}]}`)); err != nil {
		t.Fatal(err)
	}
	reviewer.answer("")
	done := calls.next(t)
	done.answer("all verified")
	awaitRun(t, s, lead.Team.RunID, false)

	revRun, _ := s.GetRun(reviewer.Team.RunID)
	if revRun.ProofHead == "" || revRun.ProofSum == "" || revRun.ProofStale {
		t.Fatalf("missing pinned proof state: %+v", revRun)
	}
	if fresh, err := s.VerifyFreshness(t.Context(), revRun.ID); err != nil || !fresh {
		t.Fatalf("expected fresh proof, got fresh=%v err=%v", fresh, err)
	}
	// Mutating the workspace immediately invalidates the old verification on
	// production read paths (GetRun / Runs) without manually calling VerifyFreshness.
	if err := os.WriteFile(filepath.Join(rm.WorkDir, "app.go"), []byte("package app\nconst limit = 99\n"), 0600); err != nil {
		t.Fatal(err)
	}
	staleRun, _ := s.GetRun(revRun.ID)
	if !staleRun.ProofStale || staleRun.HostOutcome != "needs_verification" {
		t.Fatalf("stale proof not auto-detected on GetRun: %+v", staleRun)
	}
}

func TestP0DeterministicStoreCheckpointAndRevokedDirFilter(t *testing.T) {
	s, rm, calls := setupTeam(t)
	oldDir := rm.WorkDir
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_checkpoint", []byte(`{"summary":"checked `+oldDir+`/secret.go","next":"finish step 2"}`)); err != nil {
		t.Fatal(err)
	}
	// Old model fails (e.g., rate-limited). SwitchMember must take over directly
	// from persisted Store state without calling the old model.
	lead.finish <- errors.New("429 rate limit exceeded")
	awaitRun(t, s, lead.Team.RunID, false)

	// Change the room workspace so oldDir is now revoked.
	newDir := t.TempDir()
	if _, err := s.UpdateRoom(rm.ID, nil, nil, nil, &newDir, nil); err != nil {
		t.Fatal(err)
	}
	switched, err := s.SwitchMember(t.Context(), lead.Team.RunID, "B", "take over from failed Lead")
	if err != nil {
		t.Fatal(err)
	}
	b := calls.next(t)
	if b.Member.Alias != "B" || b.Team.RunID != switched.ID {
		t.Fatalf("wrong switched member: %+v", b.Member)
	}
	if !strings.Contains(b.Prompt, "确定性状态快照") || !strings.Contains(b.Prompt, "finish step 2") || !strings.Contains(b.Prompt, "[已撤权工作区]") || strings.Contains(b.Prompt, oldDir) {
		t.Fatalf("deterministic checkpoint or revoked dir redaction failed:\n%s", b.Prompt)
	}
	for _, m := range b.History {
		if strings.Contains(m.Content, oldDir) {
			t.Fatalf("SwitchMember History leaked revoked dir: %+v", m)
		}
	}
	for _, src := range runtime.DelegationSources(b.Request) {
		if strings.Contains(src.Text, oldDir) {
			t.Fatalf("SwitchMember DelegationSources leaked revoked dir: %+v", src)
		}
	}
	b.answer("recovered cleanly")
	awaitRun(t, s, switched.ID, false)
}

func TestP1StopLossPausesDispatchesNeverBlocksHuman(t *testing.T) {
	calls := make(meteredRunner, 16)
	s := NewService(t.TempDir(), calls)
	if err := s.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	rm := s.CreateRoom("Team", []model.Member{
		{Alias: "Lead", Engine: model.EngineDemo, IsSteward: true},
		{Alias: "A", Engine: model.EngineDemo},
	}, t.TempDir())
	daily := "daily"
	if _, err := s.UpdateRoom(rm.ID, nil, nil, nil, nil, nil, &daily); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SendMessage(t.Context(), rm.ID, "start", "Lead"); err != nil {
		t.Fatal(err)
	}
	lead := calls.next(t)
	if err := s.SetRunStopLoss(lead.Team.RunID, 100, 0); err != nil {
		t.Fatal(err)
	}
	// Simulate a step that consumes 150 tokens via a queued user follow-up so
	// the run stays alive for step 2.
	if _, _, err := s.Submit(t.Context(), rm.ID, "keep going", "", "queue", lead.Team.RunID); err != nil {
		t.Fatal(err)
	}
	inTok, outTok := 100, 50
	lead.emit(runtime.Chunk{TextDelta: "step1"})
	lead.finish <- meteredOutcome{
		res: runtime.Result{ElapsedMS: 120, Usage: &model.ModelUsage{InputTokens: &inTok, OutputTokens: &outTok}},
	}
	step2 := calls.next(t)
	// Autonomous delegation must be blocked by stop-loss.
	if step2.Team.CanDelegate {
		t.Fatal("CanDelegate should be false after stop-loss")
	}
	// Even a direct tool invocation hits ErrStopLoss.
	raw := json.RawMessage(`{"tasks":[{"member":"A","prompt":"more work","read_only":true,"context":"empty"}]}`)
	if _, err := s.AgentTool(step2.Team.Grant, "tomo_delegate", raw); !errors.Is(err, ErrStopLoss) {
		t.Fatalf("expected ErrStopLoss, got %v", err)
	}
	// Human input is NEVER blocked and extends the stop-loss window.
	if _, _, err := s.Submit(t.Context(), rm.ID, "continue with extra budget", "", "queue", lead.Team.RunID); err != nil {
		t.Fatalf("human input was blocked by stop-loss: %v", err)
	}
	step2.emit(runtime.Chunk{TextDelta: "paused"})
	step2.finish <- meteredOutcome{}
	step3 := calls.next(t)
	if !step3.Team.CanDelegate {
		t.Fatal("human follow-up did not extend stop-loss window")
	}
	step3.emit(runtime.Chunk{TextDelta: "done"})
	step3.finish <- meteredOutcome{}
	awaitRun(t, s, lead.Team.RunID, false)
}

func TestP1TechnicalQuestionRoutedToParentWithMachineTag(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"synthesize":true,"tasks":[{"member":"A","title":"impl","prompt":"implement feature","context":"empty"}]}`)); err != nil {
		t.Fatal(err)
	}
	worker := calls.next(t)
	lead.answer("delegated")
	waitUntilRun(t, s, lead.Team.RunID, func(r model.Run) bool { return r.Status == model.RunChildren })

	// Child asks a routine technical question -> routed to Lead instead of human.
	receipt, err := worker.Team.Invoke("tomo_ask_user", []byte(`{"question":"use json or yaml?","scope":"technical"}`))
	if err != nil || !strings.Contains(receipt, `"routed_to"`) {
		t.Fatalf("technical question not routed to parent: %q %v", receipt, err)
	}
	worker.answer("waiting on coordinator")

	// Parent wakes up with the child's question and replies via tomo_send.
	parentWake := calls.next(t)
	if parentWake.Team.RunID != lead.Team.RunID || !strings.Contains(parentWake.Prompt, "use json or yaml?") {
		t.Fatalf("parent did not receive technical question: %s", parentWake.Prompt)
	}
	sendRaw, _ := json.Marshal(map[string]any{"to": worker.Team.RunID, "message": "use json"})
	if _, err := parentWake.Team.Invoke("tomo_send", sendRaw); err != nil {
		t.Fatal(err)
	}
	parentWake.answer("answered child")

	// Child resumes with machine-answered framing (never user authorization).
	workerResumed := calls.next(t)
	if workerResumed.Team.RunID != worker.Team.RunID || !strings.Contains(workerResumed.Prompt, "主控代答 answered_by=Lead") || !strings.Contains(workerResumed.Prompt, "不代表用户同意、授权或高危操作批准") {
		t.Fatalf("child missing machine-answered tag: %s", workerResumed.Prompt)
	}
	// High-risk approval scope ALWAYS goes to the human, never intercepted.
	if _, err := workerResumed.Team.Invoke("tomo_ask_user", []byte(`{"question":"merge to main?","scope":"approval"}`)); err != nil {
		t.Fatal(err)
	}
	workerResumed.answer("need approval")
	waitUntilRun(t, s, worker.Team.RunID, func(r model.Run) bool { return r.Status == model.RunInput && r.Question == "merge to main?" })

	// Clean up by stopping root.
	_, _ = s.Stop(lead.Team.RunID)
	awaitRun(t, s, lead.Team.RunID, false)
}

func TestReviewBlockersRegressions(t *testing.T) {
	t.Run("DS1_read_only_parent_cannot_widen_child_permissions", func(t *testing.T) {
		s, rm, calls := setupTeam(t)
		if _, err := s.SetProjectAccess(rm.ID, rm.WorkDir, true); err != nil {
			t.Fatal(err)
		}
		lead := sendLead(t, s, rm, calls)
		if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"synthesize":true,"tasks":[{"member":"A","title":"ro","prompt":"analyze","read_only":true,"context":"empty"}]}`)); err != nil {
			t.Fatal(err)
		}
		roChild := calls.next(t)
		lead.answer("delegated")
		if _, err := roChild.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"B","title":"sub","prompt":"check","read_only":false,"context":"empty"}]}`)); err != nil {
			t.Fatal(err)
		}
		nested := calls.next(t)
		nestedRun, _ := s.GetRun(nested.Team.RunID)
		if !nestedRun.AnalysisOnly || nested.Team.CanTerminal || nested.Room.SharedTools || nested.WritableCopy {
			t.Fatalf("read-only parent widened child permissions: run=%+v team=%+v room=%+v", nestedRun, nested.Team, nested.Room)
		}
		roChild.answer("waiting")
		nested.answer("checked")
		roJoined := calls.next(t)
		roJoined.answer("done")
		joined := calls.next(t)
		joined.answer("finished")
		awaitRun(t, s, lead.Team.RunID, false)
	})

	t.Run("B3_red_green_jobs_adjudicate_done", func(t *testing.T) {
		r := &model.Run{
			RunSummary: model.RunSummary{ID: "r1", Status: model.RunDone, AutoResume: true},
			Result:     "fixed and tests pass",
			Jobs: []model.TerminalJob{
				{ID: "j1", Title: "go test", Status: "error", ExitCode: 1},
				{ID: "j2", Title: "go test", Status: "done", ExitCode: 0},
			},
		}
		if got := adjudicateOutcome(r, nil); got != "done" {
			t.Fatalf("expected red->green jobs to adjudicate done, got %q", got)
		}
		rFail := &model.Run{
			RunSummary: model.RunSummary{ID: "r2", Status: model.RunDone, AutoResume: true},
			Result:     "finished after non-zero",
			Jobs:       []model.TerminalJob{{ID: "j1", Title: "grep", Status: "error", ExitCode: 1}},
		}
		if got := adjudicateOutcome(rFail, nil); got != "needs_verification" {
			t.Fatalf("expected RunDone ending with non-zero job to be needs_verification, got %q", got)
		}
	})

	t.Run("B4_DS3_resume_and_switch_redact_goal_result_and_approvals", func(t *testing.T) {
		s, rm, calls := setupTeam(t)
		oldDir := rm.WorkDir
		if _, _, err := s.SendMessage(t.Context(), rm.ID, "inspect "+oldDir+"/secret.txt", "Lead"); err != nil {
			t.Fatal(err)
		}
		lead := calls.next(t)
		s.mu.Lock()
		s.approvals["ap_1"] = Approval{ID: "ap_1", RunID: lead.Team.RunID, Title: "run in " + oldDir + "/bin"}
		s.mu.Unlock()
		lead.answer("found secret in " + oldDir + "/secret.txt: TOP_SECRET_BODY")
		awaitRun(t, s, lead.Team.RunID, false)

		newDir := t.TempDir()
		if _, err := s.UpdateRoom(rm.ID, nil, nil, nil, &newDir, nil); err != nil {
			t.Fatal(err)
		}
		// Multi-step resume: both step 1 and step 2 (continueLocked) must keep oldDir redacted.
		resumed, err := s.Resume(t.Context(), lead.Team.RunID, "continue in new workspace")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(resumed.Goal, oldDir) {
			t.Fatalf("resumed run persisted unredacted Goal: %s", resumed.Goal)
		}
		step1 := calls.next(t)
		if strings.Contains(step1.Prompt, oldDir) || strings.Contains(step1.Prompt, "TOP_SECRET_BODY") {
			t.Fatalf("Resume step 1 leaked revoked dir or result body:\n%s", step1.Prompt)
		}
		for _, m := range step1.History {
			if strings.Contains(m.Content, oldDir) || strings.Contains(m.Content, "TOP_SECRET_BODY") {
				t.Fatalf("Resume step 1 History leaked revoked dir or result body: %+v", m)
			}
		}
		if len(step1.References) != 0 {
			t.Fatalf("Resume step 1 References should be cleared after revocation: %+v", step1.References)
		}
		for _, src := range runtime.DelegationSources(step1.Request) {
			if strings.Contains(src.Text, oldDir) || strings.Contains(src.Text, "TOP_SECRET_BODY") {
				t.Fatalf("Resume step 1 DelegationSources leaked revoked dir or result body: %+v", src)
			}
		}
		if _, err := step1.Team.Invoke("tomo_ask_user", []byte(`{"question":"ready for step 2?"}`)); err != nil {
			t.Fatal(err)
		}
		step1.answer("asking")
		waitUntilRun(t, s, resumed.ID, func(r model.Run) bool { return r.Status == model.RunInput })
		if _, _, err := s.Reply(t.Context(), resumed.ID, 1, "go ahead"); err != nil {
			t.Fatal(err)
		}
		step2 := calls.next(t)
		if strings.Contains(step2.Prompt, oldDir) || (step2.Continuation != nil && strings.Contains(step2.Continuation.Goal, oldDir)) {
			t.Fatalf("Resume step 2 leaked revoked dir via Goal:\n%s", step2.Prompt)
		}
		for _, m := range step2.History {
			if strings.Contains(m.Content, oldDir) || strings.Contains(m.Content, "TOP_SECRET_BODY") {
				t.Fatalf("Resume step 2 History leaked revoked dir or result body: %+v", m)
			}
		}
		step2.answer("ok")
		awaitRun(t, s, resumed.ID, false)

		// SwitchMember to another teammate must also scrub History/References/DelegationSources.
		switched, err := s.SwitchMember(t.Context(), lead.Team.RunID, "A", "take over in new dir")
		if err != nil {
			t.Fatal(err)
		}
		swStep := calls.next(t)
		if strings.Contains(swStep.Prompt, oldDir) || strings.Contains(swStep.Prompt, "TOP_SECRET_BODY") {
			t.Fatalf("SwitchMember Prompt leaked revoked dir or result body:\n%s", swStep.Prompt)
		}
		for _, m := range swStep.History {
			if strings.Contains(m.Content, oldDir) || strings.Contains(m.Content, "TOP_SECRET_BODY") {
				t.Fatalf("SwitchMember History leaked revoked dir or result body: %+v", m)
			}
		}
		for _, src := range runtime.DelegationSources(swStep.Request) {
			if strings.Contains(src.Text, oldDir) || strings.Contains(src.Text, "TOP_SECRET_BODY") {
				t.Fatalf("SwitchMember DelegationSources leaked revoked dir or result body: %+v", src)
			}
		}
		swStep.answer("clean takeover")
		awaitRun(t, s, switched.ID, false)

		// Unanswered early-return branch in Resume(id, "") must also redact oldDir.
		s.mu.Lock()
		s.runs[lead.Team.RunID].Unanswered = "confirm access to " + oldDir + "/secret.txt?"
		s.mu.Unlock()
		reopened, err := s.Resume(t.Context(), lead.Team.RunID, "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(reopened.Question, oldDir) || !strings.Contains(reopened.Question, "[已撤权工作区]") {
			t.Fatalf("Resume unanswered early-return leaked oldDir: %q", reopened.Question)
		}
		_, _ = s.Stop(reopened.ID)
		awaitRun(t, s, reopened.ID, false)
	})

	t.Run("B3_parent_adjudication_synthesized_and_red_green_child", func(t *testing.T) {
		// Scenario A: AutoResume=false batch woken on failure -> synthesized step 2 finishes RunDone -> done.
		s, rm, calls := setupTeam(t)
		lead := sendLead(t, s, rm, calls)
		if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","title":"fail A","prompt":"read A","read_only":true,"context":"empty"}]}`)); err != nil {
			t.Fatal(err)
		}
		child := calls.next(t)
		lead.answer("delegated")
		child.finish <- errors.New("boom")
		woken := calls.next(t)
		woken.answer("reported child failure cleanly")
		final := awaitRun(t, s, lead.Team.RunID, false)
		if final.HostOutcome != "done" {
			t.Fatalf("expected synthesized parent to adjudicate done, got %q", final.HostOutcome)
		}

		// Scenario B: AutoResume=false single-step parent with red->green child -> done.
		idx := &repairIndex{
			runs: map[string]*model.Run{
				"p": {
					RunSummary: model.RunSummary{ID: "p", RootID: "p", Status: model.RunDone, Step: 1, AutoResume: false},
					Result:     "receipt",
					Children:   []string{"c"},
				},
				"c": {
					RunSummary: model.RunSummary{ID: "c", RootID: "p", ParentID: "p", Status: model.RunDone, Step: 2, AutoResume: true},
					Result:     "fixed",
					Jobs: []model.TerminalJob{
						{ID: "j1", Title: "go test", Status: "error", ExitCode: 1},
						{ID: "j2", Title: "go test", Status: "done", ExitCode: 0},
					},
				},
			},
			memo: map[string]string{},
		}
		if got := adjudicateOutcome(idx.runs["p"], idx); got != "done" {
			t.Fatalf("expected parent with red->green child to adjudicate done, got %q", got)
		}

		// Scenario C: AutoResume=false single-step parent with failed child -> needs_verification.
		idx.runs["c"].Status = model.RunError
		if got := adjudicateOutcome(idx.runs["p"], idx); got != "needs_verification" {
			t.Fatalf("expected un-synthesized parent with failed child to be needs_verification, got %q", got)
		}
	})
}
