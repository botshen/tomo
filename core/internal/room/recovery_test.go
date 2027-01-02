package room

import (
	"errors"
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

func TestRecoveryOnlyFailedBranchBeforeReview(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	_, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"key":"one","member":"A","prompt":"part A","read_only":true,"fallback":"B"},{"key":"two","member":"B","prompt":"independent B"},{"key":"third","member":"A","prompt":"compare","after":["one","two"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	if b.Member.Alias == "A" {
		a, b = b, a
	}
	lead.answer("started")
	b.answer("B-done")
	if _, err := a.Team.Invoke("tomo_checkpoint", []byte(`{"summary":"evidence 1","next":"check 2"}`)); err != nil {
		t.Fatal(err)
	}
	a.finish <- errors.New("API 429")
	next := calls.next(t)
	if next.Team.RunID != a.Team.RunID || next.Member.Alias != "B" || !strings.Contains(next.Prompt, "evidence 1") || next.Team.CanTerminal || next.Room.SharedTools {
		t.Fatal("wrong retry", next.Prompt)
	}
	next.answer("A-done")
	reviewer := calls.next(t)
	if !strings.Contains(reviewer.Prompt, "A-done") || !strings.Contains(reviewer.Prompt, "B-done") {
		t.Fatal(reviewer.Prompt)
	}
	reviewer.answer("review")
	joined := calls.next(t)
	if joined.Team.RunID != lead.Team.RunID {
		t.Fatal(joined.Prompt)
	}
	joined.answer("all done")
	final := awaitRun(t, s, lead.Team.RunID, false)
	r, _ := s.GetRun(a.Team.RunID)
	if final.Status != model.RunDone || final.Used != 4 || len(final.Children) != 3 || r.Recoveries != 1 || r.Status != model.RunDone || r.Issue != "" {
		t.Fatal(final, r)
	}
}

func TestRecoveryBoundAndRefusal(t *testing.T) {
	for _, cause := range []string{"permission denied", "network timeout", "API 503"} {
		t.Run(cause, func(t *testing.T) {
			s, rm, calls := setupTeam(t)
			lead := sendLead(t, s, rm, calls)
			if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"inspect","read_only":true}]}`)); err != nil {
				t.Fatal(err)
			}
			child := calls.next(t)
			lead.answer("sent")
			child.finish <- errors.New(cause)
			again := calls.next(t)
			if cause != "permission denied" {
				if again.Team.RunID != child.Team.RunID {
					t.Fatal(again.Prompt)
				}
				again.finish <- errors.New(cause)
				again = calls.next(t)
			}
			if again.Team.RunID != lead.Team.RunID {
				t.Fatal("loop", again.Prompt)
			}
			if cause == "permission denied" {
				if _, err := again.Team.Invoke("tomo_retry", []byte(`{"run_id":"`+child.Team.RunID+`"}`)); !errors.Is(err, ErrDenied) {
					t.Fatal(err)
				}
			}
			again.answer("incomplete")
			awaitRun(t, s, lead.Team.RunID, false)
		})
	}
}

func TestRetryKeepsSuccessfulWorkAcrossRestart(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	_, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"key":"x","member":"A","prompt":"good"},{"key":"y","member":"B","prompt":"unfinished"},{"key":"z","member":"B","prompt":"compare","after":["x","y"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	if b.Member.Alias == "A" {
		a, b = b, a
	}
	lead.answer("sent")
	a.answer("verified already")
	awaitRun(t, s, a.Team.RunID, false)
	if _, err := b.Team.Invoke("tomo_checkpoint", []byte(`{"summary":"one saved","next":"do the second"}`)); err != nil {
		t.Fatal(err)
	}
	s.Shutdown(t.Context())
	if _, err := b.Team.Invoke("tomo_checkpoint", []byte(`{"summary":"stale"}`)); !errors.Is(err, ErrFinished) {
		t.Fatal(err)
	}
	restored := NewService(s.stateDir, calls)
	if len(restored.Runs("", "", true)) != 0 {
		t.Fatal("restart shouldn't rerun")
	}
	if _, _, err := restored.SendMessage(t.Context(), rm.ID, "只恢复未完成的部分", "Lead"); err != nil {
		t.Fatal(err)
	}
	now := calls.next(t)
	raw := []byte(`{"run_id":"last","message":"no edits"}`)
	receipt, err := now.Team.Invoke("tomo_retry", raw)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := now.Team.Invoke("tomo_retry", raw); err != nil || receipt != again {
		t.Fatal(err, again)
	}
	b2 := calls.next(t)
	repairStatus := func(want string) {
		t.Helper()
		rows, err := restored.Outcomes(rm.ID, false, 20)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range rows {
			if row.ID == lead.Team.RunID {
				found = true
				if row.Failures != 0 || row.Resolution != want || row.Status != model.RunInterrupted || row.Recovered+row.Recovering != 2 {
					t.Fatalf("recovery %s: %+v", want, row)
				}
			}
		}
		if !found {
			t.Fatal("original outcome gone")
		}
		if rows, err := restored.Outcomes(rm.ID, true, 20); err != nil || len(rows) != 0 {
			t.Fatal("recovered issues still active", rows, err)
		}
		before, err := restored.GetRun(lead.Team.RunID)
		if err != nil || before.Status != model.RunInterrupted || before.Resolution != want {
			t.Fatal(before, err)
		}
		cards, _ := restored.ListMessages(rm.ID)
		for _, card := range cards {
			if card.AuthorKind == "subthread" && (card.RunID == b.Team.RunID || card.RunID == lead.Team.RunID) && card.TaskResolution != want {
				t.Fatalf("stale card %+v", card)
			}
		}
	}
	repairStatus("recovering")
	if b.Room.ID != b2.Room.ID || b.Team.RunID == b2.Team.RunID {
		t.Fatal("expected the same conversation but a new attempt")
	}
	if !strings.Contains(b2.Prompt, "one saved") || b2.Member.Alias != "B" || b2.Team.CanTerminal || len(calls) != 0 {
		t.Fatal(b2.Prompt)
	}
	now.answer("continue")
	b2.answer("only new result")
	review := calls.next(t)
	if !strings.Contains(review.Prompt, "only new result") || !strings.Contains(review.Prompt, "verified already") {
		t.Fatal(review.Prompt)
	}
	review.answer("reviewed")
	joined := calls.next(t)
	if !strings.Contains(joined.Prompt, "verified already") || joined.Team.RunID != now.Team.RunID {
		t.Fatal(joined.Prompt)
	}
	joined.answer("ok")
	if r := awaitRun(t, restored, now.Team.RunID, false); len(r.Children) != 2 || r.Used != 2 {
		t.Fatal(r)
	}
	repairStatus("recovered")
	restored = restartAfterCheckpoint(restored, calls)
	repairStatus("recovered")
}

func TestNoAutoRetryAfterExternalActionOrPeerMessage(t *testing.T) {
	for _, kind := range []string{"provider", "peer"} {
		t.Run(kind, func(t *testing.T) {
			s, rm, calls := setupTeam(t)
			caller := sendLead(t, s, rm, calls)
			_, err := caller.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","read_only":true,"fallback":"B","prompt":"inspect"}]}`))
			if err != nil {
				t.Fatal(err)
			}
			a := calls.next(t)
			caller.answer("waiting")
			if kind == "provider" {
				a.emit(runtime.Chunk{Stage: "tool", ExternalAction: true})
			} else {
				if _, err := a.Team.Invoke("tomo_send", []byte(`{"to":"parent","message":"sent once"}`)); err != nil {
					t.Fatal(err)
				}
			}
			a.finish <- errors.New("connection reset")
			joined := calls.next(t)
			if joined.Team.RunID != caller.Team.RunID {
				t.Fatal("unsafe retry", joined.Prompt)
			}
			joined.answer("noted")
			awaitRun(t, s, caller.Team.RunID, false)
			r, _ := s.GetRun(a.Team.RunID)
			if r.Status != model.RunError || r.Recoveries != 0 || r.Transfers != 0 || len(calls) != 0 {
				t.Fatal(r)
			}
		})
	}
}

func TestRetryNeverMergesIntoLaterUnrelatedConversation(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"original"}]}`)); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	lead.answer("sent")
	child.finish <- errors.New("bad data")
	calls.next(t).answer("incomplete")
	awaitRun(t, s, lead.Team.RunID, false)
	if _, _, err := s.SendMessage(t.Context(), child.Room.ID, "unrelated private goal", "A"); err != nil {
		t.Fatal(err)
	}
	other := calls.next(t)
	other.answer("unrelated private response")
	awaitRun(t, s, other.Team.RunID, false)
	next := sendLead(t, s, rm, calls)
	if _, err := next.Team.Invoke("tomo_retry", []byte(`{"run_id":"last"}`)); err != nil {
		t.Fatal(err)
	}
	retry := calls.next(t)
	if retry.Room.ID == child.Room.ID || strings.Contains(retry.Prompt, "unrelated") || retry.Team.CanTerminal {
		t.Fatal("read unrelated work")
	}
	next.answer("sent")
	retry.answer("got it")
	calls.next(t).answer("done")
	awaitRun(t, s, next.Team.RunID, false)
}

func TestRecoverOnlyEligibleBranchesOfMixedFailure(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	// Put the last dependent before its prerequisites to exercise the
	// transitive barrier without relying on topological request order.
	_, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[
		{"key":"end","member":"B","prompt":"downstream","after":["middle"]},
		{"key":"middle","member":"A","prompt":"dependent","after":["blocked"]},
		{"key":"blocked","member":"A","prompt":"needs access"},
		{"key":"safe","member":"B","prompt":"public review"}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	if b.Member.Alias == "A" {
		a, b = b, a
	}
	lead.answer("working")
	a.finish <- errors.New("permission denied")
	b.finish <- errors.New("bad data")
	mid := calls.next(t)
	mid.finish <- errors.New("missing information")
	end := calls.next(t)
	end.finish <- errors.New("missing information")
	calls.next(t).answer("unable to finish")
	awaitRun(t, s, lead.Team.RunID, false)
	caller := sendLead(t, s, rm, calls)
	reply, err := caller.Team.Invoke("tomo_retry", []byte(`{"run_id":"last"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range []invocation{a, mid, end} {
		if !strings.Contains(reply, call.Team.RunID) {
			t.Fatalf("missing skipped branch %s", call.Team.RunID)
		}
		if r, _ := s.GetRun(call.Team.RunID); r.ReplacedBy != "" {
			t.Fatal("should not retry a blocked branch")
		}
	}
	retry := calls.next(t)
	if !strings.Contains(retry.Prompt, "public review") || retry.Team.CanTerminal || len(calls) != 0 {
		t.Fatal(retry.Prompt)
	}
	caller.answer("pending")
	retry.answer("safe result")
	joined := calls.next(t)
	if !strings.Contains(joined.Prompt, "safe result") || !strings.Contains(joined.Prompt, "请先处理权限") || !strings.Contains(joined.Prompt, "前置任务未完成") {
		t.Fatal(joined.Prompt)
	}
	joined.answer("partial results")
	if r := awaitRun(t, s, caller.Team.RunID, false); r.Used != 1 || len(r.Children) != 1 {
		t.Fatal("unexpected retries", r.Used)
	}
}

func TestRestoreLegacyAccessDenialDoesNotRetryOrRewriteHistory(t *testing.T) {
	const denied = "当前权限未允许该操作，模型未返回其他结果"
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"inspect","read_only":true}]}`)); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	lead.answer("sent")
	child.finish <- errors.New(denied)
	calls.next(t).answer("blocked")
	awaitRun(t, s, lead.Team.RunID, false)
	id := child.Team.RunID
	checkCard := func(service *Service) {
		t.Helper()
		msgs, err := service.ListMessages(rm.ID)
		for _, msg := range msgs {
			if msg.RunID == id && msg.AuthorKind == "subthread" && msg.TaskIssue == "permission" && msg.Content == denied {
				return
			}
		}
		t.Fatal("missing denial on the matching card", err)
	}
	checkCard(s)
	// Restore the original on-disk shape from before public event tracking.
	s.mu.Lock()
	old := s.runs[id]
	old.Issue, old.Activity, old.Events, old.ActivityAt, old.ActivitySeq = "", "", nil, nil, 0
	for i, m := range s.messages[rm.ID] {
		if m.RunID == id {
			card := &s.messages[rm.ID][i]
			card.TaskActivity, card.TaskActivityAt, card.TaskIssue = "", nil, ""
		}
	}
	s.markRunDirtyLocked(id)
	s.markRoomDirtyLocked(rm.ID)
	s.saveLocked()
	s.mu.Unlock()
	restored := restartAfterCheckpoint(s, calls)
	checkCard(restored)
	next := sendLead(t, restored, rm, calls)
	if _, err := next.Team.Invoke("tomo_retry", []byte(`{"run_id":"last"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal("retried an old permission refusal", err)
	}
	next.answer("blocked")
	if r := awaitRun(t, restored, next.Team.RunID, false); len(r.Children) != 0 || r.Used != 0 {
		t.Fatal("created a replacement or charged for a refusal")
	}
	got, err := restored.GetRun(id)
	if err != nil || got.Issue != "permission" || got.Status != model.RunError || got.Error != denied ||
		len(got.Events) != 0 || got.ActivityAt != nil || !got.UpdatedAt.Equal(old.UpdatedAt) || got.ReplacedBy != "" {
		t.Fatal("missing cause or changed history", got, err)
	}
}
