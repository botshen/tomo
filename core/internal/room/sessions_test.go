package room

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
)

func TestNoImplicitGroupRecipientSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	calls := make(controlled, 8)
	s := NewService(dir, calls)
	rm := s.CreateRoom("roundtable", []model.Member{{Alias: "A"}, {Alias: "B"}}, "")
	disabled := false
	if _, err := s.UpdateMember(rm.ID, rm.StewardID, MemberPatch{IsSteward: &disabled}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddMembers(rm.ID, []model.Member{{Alias: "C"}}); err != nil {
		t.Fatal(err)
	}
	s = NewService(dir, calls)
	got, _ := s.GetRoom(rm.ID)
	if got.StewardID != "" || slices.ContainsFunc(got.Members, func(m model.Member) bool { return m.IsSteward }) {
		t.Fatal(got)
	}
	ctx := t.Context()
	if _, _, err := s.SendMessage(ctx, rm.ID, "hello", ""); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if msgs, _ := s.ListMessages(rm.ID); len(msgs) != 0 {
		t.Fatal("unaddressed message saved")
	}
	if _, _, err := s.SpawnSubthread(ctx, rm.ID, SpawnSubthreadRequest{MemberID: rm.Members[1].ID, AutoResume: true, Prompt: "unknown caller"}); !errors.Is(err, ErrMemberNotFound) {
		t.Fatal(err)
	}
	if len(s.ListRooms("")) != 1 {
		t.Fatal("orphan room created")
	}
	if _, _, err := s.SendMessage(ctx, rm.ID, "@B hello", ""); err != nil {
		t.Fatal(err)
	}
	b := calls.next(t)
	if b.Member.Alias != "B" {
		t.Fatal(b.Member)
	}
	if _, _, err := s.Submit(ctx, rm.ID, "extra detail", "", "queue", ""); err != nil {
		t.Fatal(err)
	}
	b.answer("first")
	n := calls.next(t)
	if n.Team.RunID != b.Team.RunID || !strings.Contains(n.Prompt, "extra detail") {
		t.Fatal(n.Prompt)
	}
	n.answer("received")
	awaitRun(t, s, b.Team.RunID, false)
	_, _, err := s.SpawnSubthread(ctx, rm.ID, SpawnSubthreadRequest{CallerID: "C", MemberID: rm.Members[0].ID, AutoResume: true, Prompt: "a task"})
	if err != nil {
		t.Fatal(err)
	}
	calls.next(t).answer("94")
	caller := calls.next(t)
	if caller.Member.Alias != "C" || !strings.Contains(caller.Prompt, "94") {
		t.Fatal(caller.Member, caller.Prompt)
	}
	caller.answer("summary")
	awaitRun(t, s, caller.Team.RunID, false)
}

func TestPeersInitiateNestedWorkAndReplyToTheExactRun(t *testing.T) {
	s, rm, calls := setupTeam(t)
	ctx := t.Context()
	_, _, err := s.SendMessage(ctx, rm.ID, "@A @B parallel", "")
	if err != nil {
		t.Fatal(err)
	}
	a, b := calls.next(t), calls.next(t)
	if a.Member.Alias != "A" {
		a, b = b, a
	}
	for _, c := range []invocation{a, b} {
		if !c.Team.CanDelegate {
			t.Fatal("peer can't delegate")
		}
		if _, err := c.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"Lead","prompt":"ask for help"}]}`)); err != nil {
			t.Fatal(err)
		}
		c.answer("delegated")
	}
	x, y := calls.next(t), calls.next(t)
	if x.Team.ParentID != a.Team.RunID {
		x, y = y, x
	}
	if x.Team.ParentID != a.Team.RunID || y.Team.ParentID != b.Team.RunID {
		t.Fatal("sibling groups mixed")
	}
	if _, err := x.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"B","prompt":"nested check"}]}`)); err != nil {
		t.Fatal(err)
	}
	x.answer("working")
	z := calls.next(t)
	if _, err := z.Team.Invoke("tomo_ask_user", []byte(`{"question":"which number?"}`)); err != nil {
		t.Fatal(err)
	}
	z.answer("")
	q := awaitRun(t, s, z.Team.RunID, true)
	if q.CallerRoomID != x.Room.ID || q.CallerAlias != x.Member.Alias {
		t.Fatal(q)
	}
	if _, _, err := s.Reply(ctx, q.ID, q.Step, "use 94"); err != nil {
		t.Fatal(err)
	}
	reply := calls.next(t)
	if reply.Team.RunID != q.ID || !strings.Contains(reply.Prompt, "use 94") {
		t.Fatal(reply.Prompt)
	}
	reply.answer("94")
	mid := calls.next(t)
	if mid.Team.RunID != x.Team.RunID || !strings.Contains(mid.Prompt, "94") {
		t.Fatal(mid.Prompt)
	}
	mid.answer("NESTED-94")
	first := calls.next(t)
	if first.Team.RunID != a.Team.RunID || first.Member.Alias != "A" || !strings.Contains(first.Prompt, "NESTED-94") {
		t.Fatal(first.Prompt)
	}
	first.answer("finished A")
	y.answer("OTHER-77")
	second := calls.next(t)
	if second.Team.RunID != b.Team.RunID || second.Member.Alias != "B" || !strings.Contains(second.Prompt, "OTHER-77") || strings.Contains(second.Prompt, "NESTED-94") {
		t.Fatal(second.Prompt)
	}
	second.answer("finished B")
	for _, c := range []invocation{a, b} {
		if result := awaitRun(t, s, c.Team.RunID, false); result.Step != 2 {
			t.Fatal(result)
		}
	}
	if len(calls) > 0 {
		t.Fatal("duplicate continuation")
	}
}

func TestSharedSessionDiscoveryIsolationAndReturn(t *testing.T) {
	s, rm, calls := setupTeam(t)
	makeRoom := func(title, dir string) model.Room {
		return s.CreateRoom(title, []model.Member{{Alias: title, Engine: model.EngineDemo}}, dir)
	}
	dest, private := makeRoom("Review", rm.WorkDir), makeRoom("Private", rm.WorkDir)
	if _, err := s.SetLink(rm.ID, makeRoom("elsewhere", t.TempDir()).ID, true); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := s.SetLink(rm.ID, dest.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetLink(dest.ID, private.ID, true); err != nil {
		t.Fatal(err)
	}
	s = NewService(s.stateDir, calls)
	dispatch := func(c invocation, room model.Room) error {
		data, _ := json.Marshal(model.Plan{Tasks: []model.Assignment{{RoomID: room.ID, Member: room.Members[0].ID, Prompt: "Review now"}}})
		// Exercise the service check even if the client has filtered the tool.
		_, err := c.Team.Call("tomo_delegate", data)
		return err
	}
	sessions := func(c invocation) string {
		out, err := c.Team.Invoke("tomo_tasks", []byte(`{"action":"sessions"}`))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	_, _, err := s.SendMessage(t.Context(), rm.ID, "@B review", "")
	if err != nil {
		t.Fatal(err)
	}
	b := calls.next(t)
	if list := sessions(b); !strings.Contains(list, dest.ID) || strings.Contains(list, private.ID) {
		t.Fatal(list)
	}
	if err := dispatch(b, private); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if err := dispatch(b, dest); err != nil {
		t.Fatal(err)
	}
	step := calls.next(t)
	if step.Room.ID != dest.ID || !step.Room.Delegated || step.Team.CanTerminal || step.Team.CanDraft {
		t.Fatal(step.Room)
	}
	if list := sessions(step); strings.Contains(list, private.ID) {
		t.Fatal("transitive grant", list)
	}
	if err := dispatch(step, private); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if list := sessions(b); !strings.Contains(list, `"busy":true`) {
		t.Fatal(list)
	}
	b.answer("waiting")
	step.answer("result 23")
	resumed := calls.next(t)
	if resumed.Team.RunID != b.Team.RunID || !strings.Contains(resumed.Prompt, "result 23") {
		t.Fatal(resumed.Prompt)
	}
	resumed.answer("finished")
	awaitRun(t, s, b.Team.RunID, false)
	if _, _, err = s.SendMessage(context.Background(), dest.ID, "own task", ""); err != nil {
		t.Fatal(err)
	}
	local := calls.next(t)
	local.answer("private answer")
	awaitRun(t, s, local.Team.RunID, false)
	msgs, _ := s.ListMessages(rm.ID)
	card := slices.IndexFunc(msgs, func(m model.Message) bool { return m.RunID == step.Team.RunID })
	if card < 0 || msgs[card].CallerAlias != "B" || msgs[card].Content != "result 23" || msgs[card].SubthreadStatus != "done" {
		t.Fatal(msgs)
	}
	dir := t.TempDir()
	if _, err := s.UpdateRoom(rm.ID, nil, nil, nil, &dir, nil); err != nil {
		t.Fatal(err)
	}
	changed, _ := s.GetRoom(dest.ID)
	if slices.Contains(changed.LinkedRoomIDs, rm.ID) || !slices.Contains(changed.LinkedRoomIDs, private.ID) {
		t.Fatal(changed)
	}
}

func TestOriginDepthDoesNotPreventAConversationFromStartingWork(t *testing.T) {
	s, rm, calls := setupTeam(t)
	for i := 0; i < maxDepth+2; i++ {
		child, _, err := s.SpawnSubthread(t.Context(), rm.ID, SpawnSubthreadRequest{MemberID: rm.Members[0].ID})
		if err != nil {
			t.Fatal(err)
		}
		rm = child
	}
	rm, err := s.AddMembers(rm.ID, []model.Member{{Alias: "Peer", Engine: model.EngineDemo}})
	if err != nil {
		t.Fatal(err)
	}
	user := sendLead(t, s, rm, calls)
	if _, err := user.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"Peer","prompt":"new work"}]}`)); err != nil {
		t.Fatal(err)
	}
	user.answer("delegated")
	calls.next(t).answer("done")
	calls.next(t).answer("finished")
	awaitRun(t, s, user.Team.RunID, false)
}

func TestManualAssignmentDuringAnotherMembersTurn(t *testing.T) {
	s, rm, calls := setupTeam(t)
	ongoing := sendLead(t, s, rm, calls)
	plan := model.Plan{Tasks: []model.Assignment{{Member: "A", Prompt: "check", Context: "empty"}}}
	ctx := t.Context()
	if _, err := s.Delegate(ctx, rm.ID, rm.StewardID, "occupied", plan, true); !errors.Is(err, ErrRoomBusy) {
		t.Fatal("duplicated the active member", err)
	}
	if _, _, err := s.SpawnSubthread(ctx, rm.ID, SpawnSubthreadRequest{MemberID: "B", CallerID: rm.StewardID, Prompt: "busy", AutoResume: true}); !errors.Is(err, ErrRoomBusy) {
		t.Fatal("duplicated caller through spawn", err)
	}
	if len(s.ListRooms(rm.ID)) != 0 {
		t.Fatal("busy requests created orphaned work")
	}
	batch, err := s.Delegate(ctx, rm.ID, "B", "independent", plan, true)
	if err != nil {
		t.Fatal(err)
	}
	task := calls.next(t)
	inputs, _ := s.ListMessages(task.Room.ID)
	if len(inputs) < 1 || !slices.ContainsFunc(inputs, func(m model.Message) bool {
		return m.RunID == task.Team.RunID && m.CallerAlias == "B" && m.SourceRoomID == rm.ID && m.SourceRunID == batch.Run.ID
	}) {
		t.Fatal("assignment lost its caller")
	}
	if _, _, err := s.Submit(ctx, rm.ID, "include the time", "", "queue", batch.Run.ID); err != nil {
		t.Fatal(err)
	}
	task.answer("17:30")
	summary := calls.next(t)
	if summary.Member.Alias != "B" || summary.Team.RunID != batch.Run.ID || !strings.Contains(summary.Prompt, "17:30") || !strings.Contains(summary.Prompt, "include the time") {
		t.Fatal(summary.Prompt)
	}
	summary.answer("done")
	awaitRun(t, s, batch.Run.ID, false)
	left, _ := s.GetRoom(rm.ID)
	if len(left.ActiveRuns) != 1 || left.ActiveRuns[0].ID != ongoing.Team.RunID {
		t.Fatal(left.ActiveRuns)
	}
	ongoing.answer("other")
	if r := awaitRun(t, s, ongoing.Team.RunID, false); r.Step != 1 || r.Result != "other" {
		t.Fatal(r)
	}
}

func TestNestedTaskCardsFollowLinkedCaller(t *testing.T) {
	s, source, calls := setupTeam(t)
	other := s.CreateRoom("separate", source.Members, source.WorkDir)
	if _, err := s.SetLink(source.ID, other.ID, true); err != nil {
		t.Fatal(err)
	}
	caller := sendLead(t, s, source, calls)
	data, _ := json.Marshal(model.Plan{Tasks: []model.Assignment{{Member: "A", RoomID: other.ID, Prompt: "review"}}})
	if _, err := caller.Team.Invoke("tomo_delegate", data); err != nil {
		t.Fatal(err)
	}
	peer := calls.next(t)
	if _, err := peer.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"B","prompt":"ask B"}]}`)); err != nil {
		t.Fatal(err)
	}
	check := calls.next(t)
	if err := s.ShowRooms(source.ID, "tiles", []string{check.Room.ID}); !errors.Is(err, ErrDenied) {
		t.Fatal("unrelated room granted", err)
	}
	open := func(r invocation, id string) error {
		arg, _ := json.Marshal(map[string]any{"action": "open", "view": "tiles", "run_ids": []string{id}})
		_, err := r.Team.Invoke("tomo_tasks", arg)
		return err
	}
	if err := open(caller, check.Team.RunID); err != nil {
		t.Fatal("could not follow nested work", err)
	}
	if err := open(check, caller.Team.RunID); !errors.Is(err, ErrDenied) {
		t.Fatal("descendant controls caller", err)
	}
	caller.answer("wait")
	peer.answer("wait")
	check.answer("approved")
	joined := calls.next(t)
	if joined.Team.RunID != peer.Team.RunID || !strings.Contains(joined.Prompt, "approved") {
		t.Fatal("skipped immediate caller")
	}
	joined.answer("reviewed")
	last := calls.next(t)
	if last.Team.RunID != caller.Team.RunID || !strings.Contains(last.Prompt, "reviewed") {
		t.Fatal("lost original caller")
	}
	last.answer("finished")
	awaitRun(t, s, caller.Team.RunID, false)
}
