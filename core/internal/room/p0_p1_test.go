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

func TestP0HostAdjudicatedReceiptsAndDefaultNoResynthesis(t *testing.T) {
	s, rm, calls := setupTeam(t)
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
	// Mutating the workspace immediately invalidates the old verification.
	if err := os.WriteFile(filepath.Join(rm.WorkDir, "app.go"), []byte("package app\nconst limit = 99\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if fresh, err := s.VerifyFreshness(t.Context(), revRun.ID); err != nil || fresh {
		t.Fatalf("expected stale proof after edit, got fresh=%v err=%v", fresh, err)
	}
	staleRun, _ := s.GetRun(revRun.ID)
	if !staleRun.ProofStale || staleRun.HostOutcome != "needs_verification" {
		t.Fatalf("stale proof not downgraded: %+v", staleRun)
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
