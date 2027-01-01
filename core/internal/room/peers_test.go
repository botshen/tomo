package room

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
)

func relay(from invocation, to, msg string, wait bool) (string, error) {
	raw, _ := json.Marshal(map[string]any{"to": to, "message": msg, "wait": wait})
	return from.Team.Invoke("tomo_send", raw)
}

func pair(t *testing.T, limit int) (*Service, controlled, string, invocation, invocation) {
	t.Helper()
	s, rm, calls := setupTeam(t)
	if _, err := s.UpdateRoom(rm.ID, nil, nil, &limit, nil, nil); err != nil {
		t.Fatal(err)
	}
	batch, err := s.Delegate(t.Context(), rm.ID, "", "join", model.Plan{Tasks: []model.Assignment{
		{Member: "A", Prompt: "ask B"}, {Member: "B", Prompt: "help A"},
	}}, true)
	if err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	if a.Member.Alias != "A" {
		a, b = b, a
	}
	return s, calls, batch.Run.ID, a, b
}

func TestPeerReplySurvivesHumanCheckpointAndLastCredit(t *testing.T) {
	s, calls, root, a, b := pair(t, 3)
	if _, err := b.Team.Invoke("tomo_ask_user", []byte(`{"question":"几点？"}`)); err != nil {
		t.Fatal(err)
	}
	b.answer("")
	q := awaitRun(t, s, b.Team.RunID, true)
	receipt, err := relay(a, "B", "请确认时间", true)
	if err != nil || !strings.Contains(receipt, "resume") {
		t.Fatal(receipt, err)
	}
	a.answer("")
	w := waitUntilRun(t, s, a.Team.RunID, func(r model.Run) bool { return r.Status == model.RunBlocked })
	if w.AwaitingPeer != b.Team.RunID || w.AwaitingMessage == "" {
		t.Fatal(w)
	}
	restored := restartAfterCheckpoint(s, calls)
	if active := restored.Runs("", root, true); len(active) != 3 || len(calls) != 0 {
		t.Fatal("not restored quietly", active)
	}
	if _, _, err := restored.Reply(t.Context(), q.ID, q.Step, "secret-human-answer"); err != nil {
		t.Fatal(err)
	}
	got := calls.next(t)
	if got.Team.RunID != q.ID || !strings.Contains(got.Prompt, "请确认时间") || !strings.Contains(got.Prompt, w.ID) || !strings.Contains(got.Prompt, "secret-human-answer") {
		t.Fatal(got.Prompt)
	}
	if _, err := relay(got, w.ID, "14:30", false); err != nil {
		t.Fatal("reply without extra credit", err)
	}
	if _, err := relay(got, w.ID, "14:30", false); err != nil {
		t.Fatal("idempotent reply", err)
	}
	resumed := calls.next(t)
	if resumed.Team.RunID != w.ID || strings.Contains(resumed.Prompt, "secret-human-answer") || strings.Count(resumed.Prompt, "14:30") != 1 {
		t.Fatal("wrong audience or duplicate", resumed.Prompt)
	}
	got.answer("private-report")
	resumed.answer("confirmed")
	joined := calls.next(t)
	if joined.Team.RunID != root || !strings.Contains(joined.Prompt, "private-report") {
		t.Fatal(joined.Prompt)
	}
	joined.answer("done")
	done := awaitRun(t, restored, root, false)
	if done.Used != 3 || done.Step != 1 || len(calls) != 0 {
		t.Fatal(done)
	}
	msgs, _ := restored.ListMessages(a.Room.ID)
	linked := false
	for _, m := range msgs {
		if strings.Contains(m.Content, "private-report") {
			t.Fatal("peer's final report leaked")
		}
		if m.InReplyTo == w.AwaitingMessage && m.Delivery == "delivered" {
			linked = true
		}
	}
	if !linked {
		t.Fatal("missing source link")
	}
	questions, _ := restored.ListMessages(b.Room.ID)
	for _, question := range questions {
		if question.ID == w.AwaitingMessage && question.ReplyMessageID != "" && question.SourceMessageID != "" {
			for _, incoming := range msgs {
				if incoming.ID == question.ReplyMessageID && incoming.InReplyTo == question.ID {
					return
				}
			}
		}
	}
	t.Fatal("question and reply are not linked in both directions")
}

func TestPeerWaitRejectsCyclesAndDoesNotAcceptInFlightUpdate(t *testing.T) {
	s, calls, root, a, b := pair(t, 8)
	if _, err := relay(a, "parent", "ask parent", true); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := relay(a, "B", "question", true); err != nil {
		t.Fatal(err)
	}
	if _, err := relay(b, "A", "would deadlock", true); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := relay(b, "A", "preexisting", false); err != nil {
		t.Fatal(err)
	}
	a.answer("waiting on B")
	waitUntilRun(t, s, a.Team.RunID, func(r model.Run) bool { return r.Status == model.RunBlocked })
	b.answer("first")
	follow := calls.next(t)
	if follow.Team.RunID != b.Team.RunID {
		t.Fatal("an earlier note answered an unseen question")
	}
	follow.answer("no separate reply - private")
	resumed := calls.next(t)
	if !strings.Contains(resumed.Prompt, "没有单独回复") || !strings.Contains(resumed.Prompt, "preexisting") || strings.Contains(resumed.Prompt, "private") {
		t.Fatal(resumed.Prompt)
	}
	resumed.answer("no reply")
	calls.next(t).answer("join")
	awaitRun(t, s, root, false)
}

func TestPeerWaitAvoidsStaticReviewCycleAndHandlesStop(t *testing.T) {
	s, rm, calls := setupTeam(t)
	batch, err := s.Delegate(t.Context(), rm.ID, "", "review", model.Plan{Tasks: []model.Assignment{
		{Member: "A", Key: "first", Prompt: "work"}, {Member: "B", Prompt: "check", Review: true, After: []string{"first"}},
	}}, true)
	if err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	if a.Member.Alias != "A" {
		a, b = b, a
	}
	if _, err := relay(a, "B", "cannot wait for reviewer", true); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := relay(b, "A", "unblocked on stop", true); err != nil {
		t.Fatal(err)
	}
	b.answer("wait")
	waitUntilRun(t, s, b.Team.RunID, func(r model.Run) bool { return r.Status == model.RunBlocked })
	if _, err := s.Stop(a.Team.RunID); err != nil {
		t.Fatal(err)
	}
	resumed := calls.next(t)
	if !strings.Contains(resumed.Prompt, "没有单独回复") || !strings.Contains(resumed.Prompt, "并行复核阶段") {
		t.Fatal(resumed.Prompt)
	}
	resumed.answer("incomplete")
	calls.next(t).answer("joined once")
	awaitRun(t, s, batch.Run.ID, false)
	if len(calls) != 0 {
		t.Fatal("duplicate resume")
	}
}
