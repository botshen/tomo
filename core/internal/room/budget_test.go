package room

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

func codingTeam(t *testing.T) (*Service, model.Room, controlled) {
	t.Helper()
	s, rm, calls := setupTeam(t)
	key := "coding"
	rm, err := s.UpdateRoom(rm.ID, nil, nil, nil, nil, nil, &key)
	if err != nil {
		t.Fatal(err)
	}
	return s, rm, calls
}

func TestBudgetCodingThreeRoundsWithoutUserReply(t *testing.T) {
	s, rm, calls := codingTeam(t)
	lead := sendLead(t, s, rm, calls)
	if lead.Team.Remaining != 24 || lead.Team.TurnTokens != 3000000 {
		t.Fatal(lead.Team.BudgetState)
	}
	if _, err := lead.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"A","criteria":"check","summary":"version 1","basis":"answer"}`)); err != nil {
		t.Fatal(err)
	}
	lead.answer("checking")
	for i := 1; i <= 3; i++ {
		rev := calls.next(t)
		verdict := "revise"
		if i == 3 {
			verdict = "pass"
		}
		raw := fmt.Sprintf(`{"action":"report","verdict":"%s","summary":"check %d","evidence":[{"contains":"version %d"}]}`, verdict, i, i)
		if _, err := rev.Team.Invoke("tomo_verify", []byte(raw)); err != nil {
			t.Fatal(err)
		}
		rev.answer("")
		if i < 3 {
			fix := calls.next(t)
			if fix.Team.Phase != "revision" {
				t.Fatal(fix.Team.Phase)
			}
			fix.answer(fmt.Sprintf("version %d", i+1))
		}
	}
	joined := calls.next(t)
	if joined.Team.RunID != lead.Team.RunID || joined.Team.Remaining != 19 {
		t.Fatal(joined.Team.BudgetState)
	}
	joined.answer("passed")
	r := awaitRun(t, s, lead.Team.RunID, false)
	if r.Used != 5 || r.BudgetPaused || r.TokenLimit != 15000000 {
		t.Fatal(r.Used, r.BudgetPaused, r.TokenLimit)
	}
}

func TestBudgetDefaultCodingRealisticUsageAndContinuation(t *testing.T) {
	calls := make(meteredRunner, 16)
	s := NewService(t.TempDir(), calls)
	rm := s.CreateRoom("test", []model.Member{{Alias: "Lead", Engine: model.EngineDemo, IsSteward: true}, {Alias: "A", Engine: model.EngineDemo}, {Alias: "B", Engine: model.EngineDemo}}, t.TempDir())
	if _, _, err := s.SendMessage(t.Context(), rm.ID, "review", "Lead"); err != nil {
		t.Fatal(err)
	}
	lead := calls.next(t)
	finish := func(x meteredStep, n int) {
		x.emit(runtime.Chunk{TextDelta: "results"})
		x.finish <- meteredOutcome{res: runtime.Result{Usage: &model.ModelUsage{InputTokens: &n}}}
	}
	for i := 0; i < 3; i++ {
		if !lead.Team.CanDelegate {
			t.Fatal(lead.Team.BudgetState)
		}
		raw := fmt.Sprintf(`{"tasks":[{"member":"A","prompt":"read %d","read_only":true},{"member":"B","prompt":"check %d","read_only":true}]}`, i, i)
		if _, err := lead.Team.Invoke("tomo_delegate", []byte(raw)); err != nil {
			t.Fatal(err)
		}
		finish(lead, 43224)
		finish(calls.next(t), 2093254)
		finish(calls.next(t), 405715)
		lead = calls.next(t)
	}
	finish(lead, 10)
	done := awaitRun(t, s, lead.Team.RunID, false)
	if done.BudgetProfile != "coding" || done.Budget != 24 || done.TokenLimit != 15_000_000 || done.DurationLimitMS != 5400000 || done.TokensUsed != 3*2542193+10 || done.Used != 6 || done.BudgetPaused {
		t.Fatal(done.TokensUsed, done.Used)
	}
}

func TestBudgetPauseChoiceAndPreserveResults(t *testing.T) {
	for _, choice := range []string{"finish", "deep"} {
		s, rm, calls := codingTeam(t)
		lead := sendLead(t, s, rm, calls)
		id := lead.Team.RunID
		if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"check","read_only":true}]}`)); err != nil {
			t.Fatal(err)
		}
		worker := calls.next(t)
		s.mu.Lock()
		s.runs[id].TokensUsed = 15000001
		s.mu.Unlock()
		lead.answer("reviewing")
		worker.answer("finding 42")
		paused := awaitRun(t, s, id, true)
		if paused.BudgetChoice == "" || !strings.Contains(paused.Question, "Token") {
			t.Fatal(paused.Question)
		}
		if _, err := s.ResolveBudget(id, paused.Step-1, paused.BudgetChoice, choice); !errors.Is(err, ErrQuestionChanged) {
			t.Fatal(err)
		}
		if _, err := s.ResolveBudget(id, paused.Step, paused.BudgetChoice, choice); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ResolveBudget(id, paused.Step, paused.BudgetChoice, choice); !errors.Is(err, ErrQuestionChanged) {
			t.Fatal(err)
		}
		if choice == "deep" {
			joined := calls.next(t)
			if joined.Team.RunID != id || joined.Team.Remaining != 32 || !strings.Contains(joined.Prompt, "finding 42") {
				t.Fatal(joined.Prompt)
			}
			joined.answer("finding 42")
		}
		done := awaitRun(t, s, id, false)
		if !strings.Contains(done.Result, "finding 42") || done.BudgetChoice != "" {
			t.Fatal(done.Result)
		}
	}
}

func TestBudgetUnionClockAndCost(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "budget-prices.json"), []byte(`{"limits":{"coding":1},"models":{"demo//test":{"input":2,"read":1,"write":3,"output":4}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewService(dir, nil)
	r := &model.Run{RunSummary: model.RunSummary{ID: "root", RootID: "root", Status: model.RunChildren}, CostLimitUSD: 1}
	s.live["root"] = &execution{run: r}
	for _, id := range []string{"a", "b"} {
		s.live[id] = &execution{run: &model.Run{RunSummary: model.RunSummary{ID: id, RootID: "root", Status: model.RunRunning}}}
	}
	start := time.Now()
	s.updateClockLocked("root", start)
	s.live["a"].run.Status = model.RunInput
	s.updateClockLocked("root", start.Add(4*time.Minute))
	s.live["b"].run.Status = model.RunInput
	s.updateClockLocked("root", start.Add(8*time.Minute))
	s.updateClockLocked("root", start.Add(time.Hour))
	if r.ElapsedMS != 480000 {
		t.Fatal(r.ElapsedMS)
	}
	in, read, write, out := 1000000, 500000, 100000, 100000
	s.recordUsage(r, model.Member{Engine: model.EngineDemo, Model: "test"}, runtime.Result{Usage: &model.ModelUsage{InputTokens: &in, OutputTokens: &out, CacheReadTokens: &read, CacheWriteTokens: &write}})
	if r.EstimatedUSD != 2 || r.TokensUsed != 1100000 || !strings.Contains(s.stopLossReasonLocked(r), "费用") {
		t.Fatal(r.EstimatedUSD, r.TokensUsed)
	}
}

func TestBudgetResumesPendingRevisionOnce(t *testing.T) {
	s, rm, calls := codingTeam(t)
	lead := sendLead(t, s, rm, calls)
	id := lead.Team.RunID
	if _, err := lead.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"A","criteria":"check","summary":"four hours","basis":"answer"}`)); err != nil {
		t.Fatal(err)
	}
	lead.answer("checking")
	rev := calls.next(t)
	s.mu.Lock()
	s.runs[id].TokensUsed = 15_000_000
	s.mu.Unlock()
	if _, err := rev.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"revise","summary":"wrong sum","evidence":[{"contains":"four hours"}]}`)); err != nil {
		t.Fatal(err)
	}
	rev.answer("")
	paused := awaitRun(t, s, id, true)
	if _, err := s.ResolveBudget(id, paused.Step, paused.BudgetChoice, "coding"); err != nil {
		t.Fatal(err)
	}
	fix := calls.next(t)
	if fix.Team.Phase != "revision" {
		t.Fatal(fix.Team.Phase)
	}
	s.mu.Lock()
	s.runs[id].TokensUsed = 30_000_000
	s.mu.Unlock()
	fix.answer("three hours")
	again := awaitRun(t, s, id, true)
	if _, err := s.ResolveBudget(id, paused.Step, paused.BudgetChoice, "coding"); !errors.Is(err, ErrQuestionChanged) {
		t.Fatal("stale choice accepted", err)
	}
	if _, err := s.ResolveBudget(id, again.Step, again.BudgetChoice, "coding"); err != nil {
		t.Fatal(err)
	}
	final := calls.next(t)
	if final.Team.Phase != "review" || !strings.Contains(final.Prompt, "three hours") {
		t.Fatal(final.Prompt)
	}
	if _, err := final.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"pass","summary":"correct","evidence":[{"contains":"three hours"}]}`)); err != nil {
		t.Fatal(err)
	}
	final.answer("")
	calls.next(t).answer("done")
	done := awaitRun(t, s, id, false)
	if done.Used != 3 || done.Status != model.RunDone {
		t.Fatal(done.Used, done.Status)
	}
}

func TestBudgetStopsUnchangedRevision(t *testing.T) {
	s, calls, lead, rev := beginVerification(t, "answer")
	if _, err := rev.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"revise","summary":"fix","evidence":[{"contains":"four hours"}]}`)); err != nil {
		t.Fatal(err)
	}
	rev.answer("")
	fix := calls.next(t)
	fix.answer("four hours")
	joined := calls.next(t)
	if joined.Team.RunID != lead.Team.RunID {
		t.Fatal("unchanged answer sent for another review")
	}
	joined.answer("blocked")
	awaitRun(t, s, lead.Team.RunID, false)
	r, _ := s.GetRun(fix.Team.RunID)
	if r.Issue != "review_stopped" || r.Status != model.RunError {
		t.Fatal(r.Issue, r.Status)
	}
}

func TestBudgetRestartPreservesElapsedAndPendingPhase(t *testing.T) {
	dir := t.TempDir()
	calls := make(controlled, 16)
	s := NewService(dir, calls)
	rm := s.CreateRoom("Team", []model.Member{
		{Alias: "Lead", Engine: model.EngineDemo, IsSteward: true},
		{Alias: "A", Engine: model.EngineDemo},
		{Alias: "B", Engine: model.EngineDemo},
	}, t.TempDir())
	lead := sendLead(t, s, rm, calls)
	id := lead.Team.RunID
	if _, err := lead.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"A","criteria":"check","summary":"version one","basis":"answer"}`)); err != nil {
		t.Fatal(err)
	}
	lead.answer("checking")
	rev := calls.next(t)
	s.mu.Lock()
	s.live[id].activeTime = 35 * time.Minute
	s.runs[id].ElapsedMS = int64((35 * time.Minute) / time.Millisecond)
	s.runs[id].TokensUsed = 15_000_000
	s.mu.Unlock()
	if _, err := rev.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"revise","summary":"needs fix","evidence":[{"contains":"version one"}]}`)); err != nil {
		t.Fatal(err)
	}
	rev.answer("")
	paused := awaitRun(t, s, id, true)
	if paused.BudgetChoice == "" || paused.ElapsedMS < int64((35*time.Minute)/time.Millisecond) {
		t.Fatalf("unexpected paused state: choice=%q elapsed=%d", paused.BudgetChoice, paused.ElapsedMS)
	}

	// Simulate daemon restart via graceful Shutdown followed by a fresh Service.
	s.Shutdown(t.Context())
	calls2 := make(controlled, 16)
	s2 := NewService(dir, calls2)
	defer s2.Shutdown(t.Context())
	restored, err := s2.GetRun(id)
	if err != nil || restored.Status != model.RunInput || restored.BudgetChoice != paused.BudgetChoice {
		t.Fatalf("restored run lost budget pause: err=%v run=%+v", err, restored)
	}
	if restored.ElapsedMS < int64((35*time.Minute)/time.Millisecond) {
		t.Fatalf("restart wiped persisted ElapsedMS: got %d", restored.ElapsedMS)
	}
	// Resolve budget after restart: pending revision phase must still launch.
	if _, err := s2.ResolveBudget(id, restored.Step, restored.BudgetChoice, "coding"); err != nil {
		t.Fatal(err)
	}
	fix := calls2.next(t)
	if fix.Team.Phase != "revision" {
		t.Fatalf("expected revision phase after restart, got %q", fix.Team.Phase)
	}
	fix.answer("version two")
	recheck := calls2.next(t)
	if recheck.Team.Phase != "review" {
		t.Fatalf("expected review phase after revision, got %q", recheck.Team.Phase)
	}
	if _, err := recheck.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"pass","summary":"ok","evidence":[{"contains":"version two"}]}`)); err != nil {
		t.Fatal(err)
	}
	recheck.answer("")
	calls2.next(t).answer("done")
	done := awaitRun(t, s2, id, false)
	if done.Status != model.RunDone || done.ElapsedMS < int64((35*time.Minute)/time.Millisecond) {
		t.Fatalf("unexpected final run after restart: status=%s elapsed=%d", done.Status, done.ElapsedMS)
	}
}

func TestBudgetProfileDowngradeClampsPendingRevisions(t *testing.T) {
	s, rm, calls := codingTeam(t)
	deep := "deep"
	rm, err := s.UpdateRoom(rm.ID, nil, nil, nil, nil, nil, &deep)
	if err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	id := lead.Team.RunID
	if _, err := lead.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"A","title":"vA","criteria":"check A","summary":"alpha v1","basis":"answer"}`)); err != nil {
		t.Fatal(err)
	}
	lead.answer("verifying")
	// Round 1 review -> revise -> revision 1 -> Round 2 review.
	r1 := calls.next(t)
	if _, err := r1.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"revise","summary":"fix alpha v1","evidence":[{"contains":"alpha v1"}]}`)); err != nil {
		t.Fatal(err)
	}
	r1.answer("")
	fix1 := calls.next(t)
	if fix1.Team.Phase != "revision" {
		t.Fatalf("expected revision 1, got %q", fix1.Team.Phase)
	}
	fix1.answer("alpha v2")
	r2 := calls.next(t)
	if r2.Team.Phase != "review" {
		t.Fatalf("expected review 2, got %q", r2.Team.Phase)
	}
	// Exceed token budget before Round 2 finishes so revision 2 pauses on budget.
	s.mu.Lock()
	s.runs[id].TokensUsed = 50_000_001
	s.mu.Unlock()
	if _, err := r2.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"revise","summary":"fix alpha v2","evidence":[{"contains":"alpha v2"}]}`)); err != nil {
		t.Fatal(err)
	}
	r2.answer("")
	paused := awaitRun(t, s, id, true)
	if paused.BudgetChoice == "" {
		t.Fatal("expected budget pause at round 2")
	}
	// Downgrading from deep (10 rounds) to daily (2 rounds, revisions=1) at Round 2
	// must stop further revisions instead of allowing a 3rd review round.
	if _, err := s.ResolveBudget(id, paused.Step, paused.BudgetChoice, "daily"); err != nil {
		t.Fatal(err)
	}
	joined := calls.next(t)
	if joined.Team.RunID != id {
		t.Fatalf("downgrading to daily at round 2 should stop revision and resume lead, got phase=%q run=%s", joined.Team.Phase, joined.Team.RunID)
	}
	joined.answer("stopped at daily cap")
	awaitRun(t, s, id, false)
	rr, _ := s.GetRun(r2.Team.RunID)
	if rr.Issue != "review_stopped" || rr.Status != model.RunError {
		t.Fatalf("expected review_stopped on %s after daily downgrade, got %+v", r2.Team.RunID, rr)
	}
}

func TestBudgetMultiplePendingPhasesNeverOverwrite(t *testing.T) {
	s, rm, calls := codingTeam(t)
	lead := sendLead(t, s, rm, calls)
	id := lead.Team.RunID
	if _, err := lead.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"A","title":"vA","criteria":"check A","summary":"alpha v1","basis":"answer"}`)); err != nil {
		t.Fatal(err)
	}
	lead.answer("verifying")
	r1 := calls.next(t)
	// Queue a second completed review sibling in the same wave and trigger stop-loss
	// before both enter nextPhaseLocked to verify multi-slot pendingPhases preservation.
	s.mu.Lock()
	parent := s.live[id]
	s.runs[id].TokensUsed = 15_000_001
	rev2Run := &model.Run{
		Finding: "fix beta",
		Depth:   1,
		RunSummary: model.RunSummary{
			ID: "run_rev2", RootID: id, ParentID: id, RoomID: rm.ID,
			MemberID: rm.Members[2].ID, Alias: rm.Members[2].Alias,
			Phase: "review", Verdict: "revise",
			Status: model.RunDone,
		},
	}
	s.runs[rev2Run.ID] = rev2Run
	parent.wave = append(parent.wave, rev2Run.ID)
	s.nextPhaseLocked(&execution{
		run: rev2Run,
		check: &verification{
			Phase: "review", Subject: id, Author: rm.Members[0].ID, Reviewer: rm.Members[2].ID,
			Title: "vB", Criteria: "check B", Candidate: "beta v1", Basis: "answer",
			Revisions: 4, Round: 1,
		},
	}, parent)
	s.mu.Unlock()
	if _, err := r1.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"revise","summary":"fix alpha","evidence":[{"contains":"alpha v1"}]}`)); err != nil {
		t.Fatal(err)
	}
	r1.answer("")
	paused := awaitRun(t, s, id, true)
	if paused.BudgetChoice == "" {
		t.Fatal("expected budget pause")
	}
	if _, err := s.ResolveBudget(id, paused.Step, paused.BudgetChoice, "coding"); err != nil {
		t.Fatal(err)
	}
	// Both queued revision phases must launch without overwriting each other.
	fix1 := calls.next(t)
	fix2 := calls.next(t)
	if fix1.Team.Phase != "revision" || fix2.Team.Phase != "revision" {
		t.Fatalf("expected two revision phases, got %q and %q", fix1.Team.Phase, fix2.Team.Phase)
	}
	_, _ = s.Stop(id)
	awaitRun(t, s, id, false)
}

func TestBudgetChildVerificationPausesAndResumesOnStopLoss(t *testing.T) {
	s, rm, calls := codingTeam(t)
	lead := sendLead(t, s, rm, calls)
	rootID := lead.Team.RunID
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"synthesize":true,"tasks":[{"member":"A","title":"sub","prompt":"verify work","context":"empty"}]}`)); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	lead.answer("delegated")
	if _, err := child.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"B","criteria":"check","summary":"child v1","basis":"answer"}`)); err != nil {
		t.Fatal(err)
	}
	child.answer("checking child")
	rev := calls.next(t)
	s.mu.Lock()
	s.runs[rootID].TokensUsed = 15_000_001
	s.mu.Unlock()
	if _, err := rev.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"revise","summary":"fix child","evidence":[{"contains":"child v1"}]}`)); err != nil {
		t.Fatal(err)
	}
	rev.answer("")
	pausedChild := awaitRun(t, s, child.Team.RunID, true)
	if pausedChild.BudgetChoice == "" {
		t.Fatalf("child verification should pause on budget instead of dropping review: %+v", pausedChild)
	}
	if _, err := s.ResolveBudget(pausedChild.ID, pausedChild.Step, pausedChild.BudgetChoice, "coding"); err != nil {
		t.Fatal(err)
	}
	fix := calls.next(t)
	if fix.Team.Phase != "revision" {
		t.Fatalf("expected child revision phase to resume, got %q", fix.Team.Phase)
	}
	fix.answer("child v2")
	rev2 := calls.next(t)
	if _, err := rev2.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"pass","summary":"good","evidence":[{"contains":"child v2"}]}`)); err != nil {
		t.Fatal(err)
	}
	rev2.answer("")
	calls.next(t).answer("child done")
	calls.next(t).answer("lead done")
	done := awaitRun(t, s, rootID, false)
	if done.Status != model.RunDone {
		t.Fatalf("expected root done, got %s", done.Status)
	}
}
