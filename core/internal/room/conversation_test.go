package room

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"tomo.dev/core/internal/model"
)

func TestFollowTheLastHumanChoiceNotLastToFinish(t *testing.T) {
	s, rm, calls := setupTeam(t)
	first := sendLead(t, s, rm, calls)
	msg, _, err := s.Submit(t.Context(), rm.ID, "@B 看一下", "A", "steer", "")
	if err != nil {
		t.Fatal(err)
	}
	second := calls.next(t)
	if second.Member.Alias != "B" {
		t.Fatal("mention lost to pending selection")
	}
	second.answer("B response")
	awaitRun(t, s, second.Team.RunID, false)
	first.answer("late reply")
	awaitRun(t, s, first.Team.RunID, false)
	s = restartAfterCheckpoint(s, calls)
	got, _ := s.GetRoom(rm.ID)
	if got.FollowMemberID != second.Member.ID || got.FollowRunID != second.Team.RunID || got.StewardID != first.Member.ID {
		t.Fatal(got)
	}
	if _, _, err := s.SendMessage(t.Context(), rm.ID, "接着说", ""); err != nil {
		t.Fatal(err)
	}
	next := calls.next(t)
	if next.Member.ID != second.Member.ID || len(next.Following) != 2 || next.Following[0] != msg.ID {
		t.Fatal("wrong follow-up", next.Member, next.Following)
	}
	next.answer("continued")
	continued := awaitRun(t, s, next.Team.RunID, false)
	if continued.FollowsID != second.Team.RunID {
		t.Fatal("missing previous turn")
	}
	if _, _, err := s.SendMessage(t.Context(), rm.ID, "@A @B independent", ""); err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	a.answer("a")
	b.answer("b")
	awaitRun(t, s, a.Team.RunID, false)
	awaitRun(t, s, b.Team.RunID, false)
	if _, _, err := s.SendMessage(t.Context(), rm.ID, "collect", ""); err != nil {
		t.Fatal(err)
	}
	last := calls.next(t)
	if last.Member.ID != rm.StewardID || len(last.Following) != 0 {
		t.Fatal("picked a broadcast winner")
	}
	last.answer("ok")
	awaitRun(t, s, last.Team.RunID, false)
}

func TestFollowHandoffAndClearOnNewDefault(t *testing.T) {
	s, rm, calls := setupTeam(t)
	first := sendLead(t, s, rm, calls)
	if _, err := first.Team.Invoke("tomo_handoff", []byte(`{"member":"B"}`)); err != nil {
		t.Fatal(err)
	}
	first.answer("pass")
	b := calls.next(t)
	b.answer("new owner")
	awaitRun(t, s, b.Team.RunID, false)
	if _, _, err := s.SendMessage(t.Context(), rm.ID, "why?", ""); err != nil {
		t.Fatal(err)
	}
	more := calls.next(t)
	if more.Member.ID != b.Member.ID || more.Team.RunID == first.Team.RunID {
		t.Fatal("lost recipient")
	}
	more.answer("because")
	awaitRun(t, s, more.Team.RunID, false)
	disable := ""
	if _, err := s.UpdateRoom(rm.ID, nil, &disable, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	s = restartAfterCheckpoint(s, calls)
	if _, _, err := s.SendMessage(t.Context(), rm.ID, "nobody", ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("clearing default must clear the follow-up", err)
	}
}

func TestOnlyStandaloneHumanTurnsKeepTemporaryConversations(t *testing.T) {
	s, rm, calls := setupTeam(t)
	init := sendLead(t, s, rm, calls)
	if _, err := init.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","title":"auto","prompt":"ask me"}]}`)); err != nil {
		t.Fatal(err)
	}
	a := calls.next(t)
	init.answer("sent")
	if _, err := a.Team.Invoke("tomo_ask_user", []byte(`{"question":"choose?"}`)); err != nil {
		t.Fatal(err)
	}
	a.answer("")
	q := awaitRun(t, s, a.Team.RunID, true)
	if _, _, err := s.Reply(t.Context(), q.ID, q.Step, "this one"); err != nil {
		t.Fatal(err)
	}
	calls.next(t).answer("got an answer")
	calls.next(t).answer("complete")
	awaitRun(t, s, init.Team.RunID, false)
	child, _ := s.GetRoom(a.Room.ID)
	if !child.Temporary || child.Status != "done" {
		t.Fatal("human answer unexpectedly pinned a task", child)
	}
	manual, _, err := s.SpawnSubthread(t.Context(), child.ID, SpawnSubthreadRequest{Title: "manual"})
	if err != nil || !manual.Delegated || manual.Temporary {
		t.Fatal("manual branch inherited visibility restriction", err, manual)
	}

	// Simulate a legacy snapshot, including an explicit human response.
	path := filepath.Join(s.stateDir, "state.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state persistedState
	if err = json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	state.ConversationVersion = 0
	for i := range state.Rooms {
		state.Rooms[i].Temporary = false
		clearAddress(&state.Rooms[i])
	}
	raw, err = json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s = restartAfterCheckpoint(s, calls)
	child, _ = s.GetRoom(a.Room.ID)
	manual, _ = s.GetRoom(manual.ID)
	if !child.Temporary || manual.Temporary {
		t.Fatal("ambiguous legacy task classification", child, manual)
	}
	if _, _, err := s.SendMessage(t.Context(), child.ID, "separate follow-up", ""); err != nil {
		t.Fatal(err)
	}
	work := calls.next(t)
	work.answer("my view")
	awaitRun(t, s, work.Team.RunID, false)
	s = restartAfterCheckpoint(s, calls)
	child, _ = s.GetRoom(child.ID)
	if child.Temporary || !child.Delegated || child.FollowMemberID != work.Member.ID {
		t.Fatal("did not retain human conversation with original sandbox", child)
	}
	history, _ := s.ListMessages(rm.ID)
	if !slices.ContainsFunc(history, func(m model.Message) bool {
		return m.RunID == q.ID && m.SubthreadID == child.ID && m.SubthreadStatus == "done"
	}) {
		t.Fatal("source no longer links to original task")
	}
}
