package room

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

func TestCorrectionContinuesOnceWithoutDuplicatingLiveWork(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	runID := lead.Team.RunID
	plan := []byte(`{"tasks":[{"member":"A","title":"front","prompt":"check UI"}]}`)
	if _, err := lead.Team.Invoke("tomo_delegate", plan); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	lead.emit(runtime.Chunk{ProgressDelta: "public-check", TextDelta: "draft-output", ThinkingDelta: "hidden-thought"})
	for _, update := range []string{"focus on input", "also check Enter"} {
		note, _, err := s.Submit(t.Context(), rm.ID, update, "", "steer", runID)
		if err != nil {
			t.Fatal(err)
		}
		next := calls.next(t)
		if next.Team.RunID != runID || next.Team.Grant == lead.Team.Grant || strings.Count(next.Prompt, update) != 1 || strings.Contains(next.Prompt, "hidden-thought") || !slices.Contains(next.Included, note.ID) {
			t.Fatal("wrong continuation", next.Prompt)
		}
		for _, want := range []string{"public-check", "draft-output", child.Team.RunID} {
			if !strings.Contains(next.Prompt, want) {
				t.Fatalf("missing public context %s: %s", want, next.Prompt)
			}
		}
		if _, err := lead.Team.Invoke("tomo_delegate", plan); !errors.Is(err, ErrFinished) {
			t.Fatal("old step still allowed", err)
		}
		history, _ := s.ListMessages(rm.ID)
		if !slices.ContainsFunc(history, func(m model.Message) bool { return m.ID == note.ID && m.Delivery == "restarted" }) {
			t.Fatal("wrong message delivery")
		}
		lead = next
	}
	second := []byte(`{"view":"side","tasks":[{"member":"A","title":"UI review","context":"empty","prompt":" check UI "}]}`)
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(strings.Replace(string(second), "side", "bad", 1))); !errors.Is(err, ErrInvalid) {
		t.Fatal("accepted invalid layout during replay", err)
	}
	receipt, err := lead.Team.Invoke("tomo_delegate", second)
	if err != nil || !strings.Contains(receipt, child.Team.RunID) || !strings.Contains(receipt, `"reused":true`) {
		t.Fatal(receipt, err)
	}
	if r, err := s.GetRun(runID); err != nil || r.Used != 1 || len(r.Children) != 1 || r.Pending != 0 || len(s.ListRooms(rm.ID)) != 1 {
		t.Fatal(r, err)
	}
	lead.answer("")
	child.answer("result-A")
	joined := calls.next(t)
	if joined.Team.RunID != runID || strings.Count(joined.Prompt, "result-A") != 1 {
		t.Fatal(joined.Prompt)
	}
	// A deliberate new wave after the first one returned is not a replay.
	if _, err := joined.Team.Invoke("tomo_delegate", plan); err != nil {
		t.Fatal(err)
	}
	secondChild := calls.next(t)
	if secondChild.Team.RunID == child.Team.RunID {
		t.Fatal("reused a completed batch")
	}
	joined.answer("")
	secondChild.answer("result-B")
	done := calls.next(t)
	done.answer("done")
	if final := awaitRun(t, s, runID, false); final.Used != 2 || final.Result != "done" || len(calls) != 0 {
		t.Fatal(final)
	}
}

func TestIndependentResultsAreAvailableToTheOriginalMemberOnly(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	receipt, err := lead.Team.Invoke("tomo_delegate", []byte(`{"auto_resume":false,"tasks":[{"member":"A","prompt":"review A"},{"member":"B","prompt":"review B"}]}`))
	if err != nil || !strings.Contains(receipt, `"auto_resume":false`) {
		t.Fatal(receipt, err)
	}
	a, b := calls.next(t), calls.next(t)
	if _, err := a.Team.Invoke("tomo_tasks", []byte(`{"action":"results"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	a.emit(runtime.Chunk{ThinkingDelta: "private-thinking"})
	lead.answer("sent")
	a.answer("answer-one")
	b.answer("answer-two")
	final := awaitRun(t, s, lead.Team.RunID, false)
	if final.Step != 1 || final.AutoResume || len(calls) != 0 || !strings.Contains(final.Result, "answer-one") || !strings.Contains(final.Result, "answer-two") {
		t.Fatal(final)
	}
	s = restartAfterCheckpoint(s, calls)
	another := s.CreateRoom("different", rm.Members, rm.WorkDir)
	for _, tc := range []struct {
		roomID, member string
		permitted      bool
	}{
		{rm.ID, "A", false}, {another.ID, "Lead", false}, {rm.ID, "Lead", true},
	} {
		if _, _, err := s.SendMessage(t.Context(), tc.roomID, "evaluate the previous answers", tc.member); err != nil {
			t.Fatal(err)
		}
		question := calls.next(t)
		for _, raw := range []string{`{"action":"results"}`, `{"action":"results","run_id":"` + final.ID + `"}`} {
			output, err := question.Team.Invoke("tomo_tasks", []byte(raw))
			if !tc.permitted {
				if !errors.Is(err, ErrRunNotFound) || output != "" {
					t.Fatal("exposed other member's work", err)
				}
			} else if err != nil || !strings.Contains(output, "answer-one") || !strings.Contains(output, "answer-two") || strings.Contains(output, "private-thinking") {
				t.Fatal(output, err)
			}
		}
		question.answer("evaluated")
		if result := awaitRun(t, s, question.Team.RunID, false); len(result.Children) > 0 || len(calls) > 0 {
			t.Fatal("reran previous tasks")
		}
	}
}

func TestChangeContinuationWhileWaitingForResults(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	runID := lead.Team.RunID
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"review"}]}`)); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	lead.answer("started")
	waitUntilRun(t, s, runID, func(r model.Run) bool { return r.Status == model.RunChildren })
	if _, _, err := s.Submit(t.Context(), rm.ID, "no need to continue", "", "steer", runID); err != nil {
		t.Fatal(err)
	}
	update := calls.next(t)
	if !strings.Contains(update.Prompt, child.Team.RunID) {
		t.Fatal("missing in-flight assignment")
	}
	for _, raw := range []string{
		`{"action":"continuation"}`, `{"action":"list","auto_resume":false}`,
		`{"action":"continuation","auto_resume":false,"run_id":"` + child.Team.RunID + `"}`,
	} {
		if _, err := update.Team.Invoke("tomo_tasks", []byte(raw)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted invalid continuation %s: %v", raw, err)
		}
	}
	if _, err := update.Team.Invoke("tomo_tasks", []byte(`{"action":"continuation","auto_resume":false}`)); err != nil {
		t.Fatal(err)
	}
	update.answer("understood")
	child.answer("completed")
	if final := awaitRun(t, s, runID, false); final.Step != 2 || final.AutoResume || !strings.Contains(final.Result, "completed") || len(calls) != 0 {
		t.Fatal(final)
	}
}

func TestStepTimesOutOnIdleOrTotalTimeAndPreservesStop(t *testing.T) {
	idle, _, stop := stepContext(t.Context(), 30*time.Millisecond, 3*time.Second)
	defer stop()
	select {
	case <-idle.Done():
		if !errors.Is(context.Cause(idle), errStepIdle) {
			t.Fatal(context.Cause(idle))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("idle turn did not time out")
	}
	busy, pulse, stopBusy := stepContext(t.Context(), 180*time.Millisecond, 420*time.Millisecond)
	defer stopBusy()
	beat := time.NewTicker(20 * time.Millisecond)
	defer beat.Stop()
	for {
		select {
		case <-beat.C:
			pulse()
		case <-busy.Done():
			if !errors.Is(context.Cause(busy), errStepLimit) {
				t.Fatal(context.Cause(busy))
			}
			stopped, _, cancel := stepContext(t.Context(), time.Minute, time.Hour)
			cancel()
			if !errors.Is(context.Cause(stopped), context.Canceled) {
				t.Fatal("stop became timeout")
			}
			return
		}
	}
}

func TestAssignmentFingerprintPreservesMeaning(t *testing.T) {
	var plan model.Plan
	if err := json.Unmarshal([]byte(`{"tasks":[{"member":"A","prompt":"one"}]}`), &plan); err != nil {
		t.Fatal(err)
	}
	key := assignmentKey(plan.Tasks)
	for _, change := range []model.Assignment{
		{Member: "A", Prompt: "one", Context: "empty"}, {Member: "B", Prompt: "one"},
		{Member: "A", Prompt: "different"}, {Member: "A", Prompt: "one", RoomID: "other"},
		{Member: "A", Prompt: "one", Draft: true},
	} {
		if assignmentKey([]model.Assignment{change}) == key {
			t.Fatal("distinct requests collapsed", change)
		}
	}
}

func TestQueuedCorrectionsWaitForASlotAndKeepOriginalTask(t *testing.T) {
	for _, stop := range []bool{false, true} {
		s, rm, calls := setupTeam(t)
		s.slots = make(chan struct{}, 1)
		lead := sendLead(t, s, rm, calls)
		if _, err := lead.Team.Invoke("tomo_ask_user", []byte(`{"question":"which part?"}`)); err != nil {
			t.Fatal(err)
		}
		lead.answer("")
		q := awaitRun(t, s, lead.Team.RunID, true)
		other := s.CreateRoom("other", rm.Members, rm.WorkDir)
		blocker := sendLead(t, s, other, calls)
		for _, content := range []string{"the composer", "include Enter too"} {
			note, _, err := s.Submit(t.Context(), rm.ID, content, "", "steer", q.ID)
			if err != nil || note.Delivery != "queued" {
				t.Fatalf("premature delivery while all slots are occupied: %s %v", note.Delivery, err)
			}
		}
		if r, _ := s.GetRun(q.ID); r.Step != 2 || r.Status != model.RunQueued || r.Pending != 2 {
			t.Fatal(r)
		}
		if stop {
			if _, err := s.Stop(q.ID); err != nil {
				t.Fatal(err)
			}
			awaitRun(t, s, q.ID, false)
		}
		blocker.answer("ok")
		awaitRun(t, s, blocker.Team.RunID, false)
		expected := "cancelled"
		if !stop {
			update := calls.next(t)
			for _, want := range []string{"which part?", "the composer", "include Enter too"} {
				if strings.Count(update.Prompt, want) != 1 {
					t.Fatalf("expected one %s in %s", want, update.Prompt)
				}
			}
			if update.Team.RunID != q.ID {
				t.Fatal("spawned replacement task")
			}
			update.answer("reviewed")
			if r := awaitRun(t, s, q.ID, false); r.Step != 2 || r.Pending != 0 {
				t.Fatal("unexpected extra step")
			}
			expected = "delivered"
		}
		history, _ := s.ListMessages(rm.ID)
		for _, m := range history {
			if m.AuthorKind == "user" && m.ID != q.InputID && m.Delivery != expected {
				t.Fatal(m.Delivery)
			}
		}
		if len(calls) > 0 {
			t.Fatal("extra calls")
		}
	}
}
