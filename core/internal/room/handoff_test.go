package room

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

func TestHandoffWhileWorkingKeepsUpdatesAndCaller(t *testing.T) {
	s, rm, calls := setupTeam(t)
	start := sendLead(t, s, rm, calls)
	if _, err := start.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","title":"A-check","prompt":"Read only"}]}`)); err != nil {
		t.Fatal(err)
	}
	a := calls.next(t)
	original := a.Team.RunID
	if _, err := a.Team.Invoke("tomo_checkpoint", []byte(`{"summary":"1 of 2 checked","next":"line 84"}`)); err != nil {
		t.Fatal(err)
	}
	a.emit(runtime.Chunk{ThinkingDelta: "private-reason", TextDelta: "visible result"})
	if _, _, err := s.Submit(t.Context(), a.Room.ID, "keep this update", "", "queue", original); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"run_id":"` + original + `","member":"B","message":"continue from A"}`)
	receipt, err := start.Team.Invoke("tomo_handoff", raw)
	if err != nil {
		t.Fatal(err)
	}
	if repeat, err := start.Team.Invoke("tomo_handoff", raw); err != nil || repeat != receipt {
		t.Fatal(err, repeat)
	}
	b := calls.next(t)
	if b.Member.Alias != "B" || b.Team.RunID != original || b.Team.ParentID != start.Team.RunID || b.Room.ID != a.Room.ID || b.Team.Grant == a.Team.Grant {
		t.Fatal("identity or grant")
	}
	for _, want := range []string{"1 of 2 checked", "line 84", "visible result", "continue from A", "keep this update"} {
		if !strings.Contains(b.Prompt, want) {
			t.Fatal(want, b.Prompt)
		}
	}
	if strings.Contains(b.Prompt, "private-reason") || strings.Count(b.Prompt, "keep this update") != 1 || strings.Count(b.Prompt, "visible result") != 1 {
		t.Fatal(b.Prompt)
	}
	if _, err := a.Team.Invoke("tomo_checkpoint", []byte(`{"summary":"late"}`)); !errors.Is(err, ErrFinished) {
		t.Fatal(err)
	}
	a.answer("late")
	start.answer("sent")
	b.answer("handed result")
	join := calls.next(t)
	if join.Team.RunID != start.Team.RunID || strings.Count(join.Prompt, "handed result") != 1 || strings.Contains(join.Prompt, "late") {
		t.Fatal(join.Prompt)
	}
	join.answer("done")
	final := awaitRun(t, s, start.Team.RunID, false)
	if len(final.Children) != 1 || final.Used != 2 {
		t.Fatal(final)
	}
	r, _ := s.GetRun(original)
	if r.Status != model.RunDone || r.Alias != "B" || r.PriorAlias != "A" || r.Step != 2 || r.Checkpoint == nil {
		t.Fatal(r)
	}
	r.Checkpoint.Next = "bad"
	r.Events[0].Kind = "bad"
	again, _ := s.GetRun(original)
	if again.Checkpoint.Next != "line 84" || again.Events[0].Kind == "bad" {
		t.Fatal("mutable record")
	}
}
func TestTakeOverInGroupWaitsForBothProviders(t *testing.T) {
	s, rm, calls := setupTeam(t)
	start := sendLead(t, s, rm, calls)
	if _, _, err := s.Submit(t.Context(), rm.ID, "@B 接手 Lead 的任务", "B", "steer", ""); err != nil {
		t.Fatal(err)
	}
	b := calls.next(t)
	if _, err := b.Team.Invoke("tomo_handoff", []byte(`{"from":"Lead"}`)); err != nil {
		t.Fatal(err)
	}
	if len(calls) > 0 {
		t.Fatal("two simultaneous providers")
	}
	b.answer("")
	next := calls.next(t)
	if next.Member.Alias != "B" || next.Team.RunID != start.Team.RunID || !strings.Contains(next.Prompt, "@B 接手") {
		t.Fatal(next.Prompt)
	}
	next.answer("complete")
	if r := awaitRun(t, s, start.Team.RunID, false); r.Alias != "B" || r.Result != "complete" {
		t.Fatal(r)
	}
}
func TestHandoffStopsAtHumanBarrierAndScope(t *testing.T) {
	s, rm, calls := setupTeam(t)
	start := sendLead(t, s, rm, calls)
	if _, err := start.Team.Invoke("tomo_handoff", []byte(`{"member":"nobody"}`)); err == nil {
		t.Fatal("outsider")
	}
	if _, err := start.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"ask"}]}`)); err != nil {
		t.Fatal(err)
	}
	a := calls.next(t)
	if _, err := a.Team.Invoke("tomo_ask_user", []byte(`{"question":"color?"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := start.Team.Invoke("tomo_handoff", []byte(`{"member":"B","run_id":"`+a.Team.RunID+`"}`)); !errors.Is(err, ErrRoomBusy) {
		t.Fatal(err)
	}
	s.Stop(start.Team.RunID)
	awaitRun(t, s, start.Team.RunID, false)
}

func TestHandoffDeliversLongUpdatesAndAllowsReadingOnlyOwnOverflow(t *testing.T) {
	s, rm, calls := setupTeam(t)
	start := sendLead(t, s, rm, calls)
	short := strings.Repeat("已读", 1700) + "不能改文件"
	one, _, err := s.Submit(t.Context(), rm.ID, short, "", "queue", start.Team.RunID)
	if err != nil {
		t.Fatal(err)
	}
	start.answer("noted")
	again := calls.next(t)
	if _, err := again.Team.Invoke("tomo_handoff", []byte(`{"member":"A"}`)); err != nil {
		t.Fatal(err)
	}
	again.answer("")
	a := calls.next(t)
	if strings.Count(a.Prompt, short) != 1 || !slices.Contains(a.Included, one.ID) {
		t.Fatal("missing tail or double-injected annotation")
	}
	overflow := strings.Repeat("前", 11000) + "需保留完整上下文" + strings.Repeat("后", 11000) + "末尾重要约束"
	large, _, err := s.Submit(t.Context(), rm.ID, overflow, "", "queue", start.Team.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Team.Invoke("tomo_tasks", []byte(`{"action":"update","message_id":"`+large.ID+`"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal("read queued input", err)
	}
	a.answer("ok")
	more := calls.next(t)
	if !strings.Contains(more.Prompt, overflow) {
		t.Fatal("one valid input should fit")
	}
	if _, err := more.Team.Invoke("tomo_handoff", []byte(`{"member":"B"}`)); err != nil {
		t.Fatal(err)
	}
	more.answer("")
	b := calls.next(t)
	if !strings.Contains(b.Prompt, "末尾重要约束") || !strings.Contains(b.Prompt, "action=update") || !strings.Contains(b.Prompt, "不能改文件") {
		t.Fatal("no notice or trailing constraints")
	}
	got, err := b.Team.Invoke("tomo_tasks", []byte(`{"action":"update","message_id":"`+large.ID+`"}`))
	if err != nil || !strings.Contains(got, overflow) {
		t.Fatal("missing scoped original", err)
	}
	if _, err := b.Team.Invoke("tomo_tasks", []byte(`{"action":"update","message_id":"`+start.InputID+`"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal("read arbitrary message", err)
	}
	b.answer("done")
	awaitRun(t, s, start.Team.RunID, false)
}
