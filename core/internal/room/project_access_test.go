package room

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
)

func TestProjectAccessAppliesToSiblingsNewDelegatesAndNestedCalls(t *testing.T) {
	s, rm, calls := setupTeam(t)
	old := s.CreateRoom("older chat", rm.Members, rm.WorkDir)
	foreign := s.CreateRoom("other project", rm.Members, t.TempDir())
	if _, err := s.SetProjectAccess(rm.ID, foreign.WorkDir, true); !errors.Is(err, ErrInvalid) {
		t.Fatal("stale directory accepted", err)
	}
	before := sendLead(t, s, rm, calls)
	if _, err := s.SetProjectAccess(old.ID, rm.WorkDir, true); !errors.Is(err, ErrRoomBusy) {
		t.Fatal("raised live privileges", err)
	}
	before.answer("ok")
	awaitRun(t, s, before.Team.RunID, false)
	if _, err := s.SetProjectAccess(rm.ID, rm.WorkDir, true); err != nil {
		t.Fatal(err)
	}
	fresh := s.CreateRoom("new chat", rm.Members, rm.WorkDir)
	check := func(id string, want bool) {
		t.Helper()
		current, ok := s.GetRoom(id)
		if !ok || current.SharedTools != want || current.ProjectAccess != want || s.Terminals().Allowed(id) != want {
			t.Fatalf("unexpected access for %s: shared=%t project=%t terminal=%t", id, current.SharedTools, current.ProjectAccess, s.Terminals().Allowed(id))
		}
	}
	check(foreign.ID, false)
	for _, id := range []string{rm.ID, old.ID, fresh.ID} {
		check(id, true)
	}
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"review"}]}`)); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	if _, err := child.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"B","prompt":"second opinion"}]}`)); err != nil {
		t.Fatal(err)
	}
	nested := calls.next(t)
	for _, step := range []invocation{lead, child, nested} {
		check(step.Room.ID, true)
		r, _ := s.GetRun(step.Team.RunID)
		if !step.Room.SharedTools || !step.Team.CanTerminal || r.AnalysisOnly {
			t.Fatal("permission depended on depth", step.Member.Alias)
		}
	}
	if _, err := s.SetProjectAccess(fresh.ID, rm.WorkDir, false); !errors.Is(err, ErrRoomBusy) {
		t.Fatal(err)
	}
	if err := s.SetTerminalAccess(old.ID, false); err != nil {
		t.Fatal(err)
	}
	for _, step := range []invocation{lead, child, nested} {
		if _, err := step.Team.Invoke("tomo_terminal", []byte(`{"action":"list"}`)); !errors.Is(err, ErrDenied) {
			t.Fatal("stale terminal grant", err)
		}
	}
	if err := s.SetTerminalPolicy(nested.Room.ID, true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := child.Team.Invoke("tomo_terminal", []byte(`{"action":"list"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal("live turn gained new privilege")
	}
	lead.answer("sent")
	child.answer("sent")
	nested.answer("nested")
	for _, want := range []string{child.Team.RunID, lead.Team.RunID} {
		step := calls.next(t)
		if step.Team.RunID != want || step.Team.CanTerminal {
			t.Fatal("wrong recipient or privilege escalation", step.Member.Alias)
		}
		step.answer("returned")
	}
	awaitRun(t, s, lead.Team.RunID, false)
	s = restartAfterCheckpoint(s, calls)
	ids := []string{old.ID, fresh.ID, rm.ID, child.Room.ID, nested.Room.ID}
	for _, id := range ids {
		check(id, true)
		if !s.TerminalAsks(id) {
			t.Fatal("lost ask setting")
		}
	}
	check(foreign.ID, false)
	restricted, err := s.SetCodexSandbox(t.Context(), rm.ID, "read-only", "")
	if err != nil || restricted.SharedTools || s.Terminals().Allowed(child.Room.ID) || s.Terminals().Allowed(nested.Room.ID) {
		t.Fatal("explicit sandbox was overwritten", err)
	}
	check(old.ID, true)
	if _, err := s.SetCodexSandbox(t.Context(), rm.ID, "full", rm.WorkDir); err != nil {
		t.Fatal(err)
	}
	check(nested.Room.ID, true)
	if _, err := s.SetProjectAccess(old.ID, rm.WorkDir, false); err != nil {
		t.Fatal(err)
	}
	s = restartAfterCheckpoint(s, calls)
	for _, id := range ids {
		check(id, false)
	}
	if _, _, err := s.SendMessage(t.Context(), child.Room.ID, "check after revocation", ""); err != nil {
		t.Fatal(err)
	}
	delegated := calls.next(t)
	if delegated.Room.SharedTools || delegated.Team.CanTerminal {
		t.Fatal("revoked access survived restart")
	}
	if r, _ := s.GetRun(delegated.Team.RunID); !r.AnalysisOnly {
		t.Fatal("revoked task not restricted")
	}
	delegated.answer("checked")
	awaitRun(t, s, delegated.Team.RunID, false)
}

func TestProjectTrustAndReplayAcrossWaitingCheckpoint(t *testing.T) {
	s, rm, calls := setupTeam(t)
	if _, err := s.SetProjectAccess(rm.ID, rm.WorkDir, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTerminalPolicy(rm.ID, true, true); err != nil {
		t.Fatal(err)
	}
	plan := []byte(`{"tasks":[{"member":"A","prompt":"review"}]}`)
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", plan); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	if _, err := child.Team.Invoke("tomo_ask_user", []byte(`{"question":"which part?"}`)); err != nil {
		t.Fatal(err)
	}
	lead.answer("waiting")
	child.answer("")
	waitUntilRun(t, s, lead.Team.RunID, func(r model.Run) bool { return r.Status == model.RunChildren })
	q := awaitRun(t, s, lead.Team.RunID, true)
	s = restartAfterCheckpoint(s, calls)
	if _, _, err := s.Submit(t.Context(), rm.ID, "is it still running?", "", "steer", lead.Team.RunID); err != nil {
		t.Fatal(err)
	}
	turn := calls.next(t)
	receipt, err := turn.Team.Invoke("tomo_delegate", plan)
	if err != nil || !strings.Contains(receipt, child.Team.RunID) || !strings.Contains(receipt, `"reused":true`) || len(s.ListRooms(rm.ID)) != 1 {
		t.Fatal(receipt, err)
	}
	turn.answer("still waiting")
	if _, _, err := s.Submit(t.Context(), q.RoomID, "composer", "", "steer", q.ID); err != nil {
		t.Fatal(err)
	}
	answer := calls.next(t)
	if !answer.Room.SharedTools || !answer.Team.CanTerminal || !answer.Team.TerminalAsk || answer.Team.Grant == child.Team.Grant {
		t.Fatal("restored permission or grant mismatch")
	}
	answer.answer("done")
	join := calls.next(t)
	join.answer("ok")
	awaitRun(t, s, lead.Team.RunID, false)
}

func TestProjectTrustDoesNotFollowDirectoryChangeOrCopy(t *testing.T) {
	s, rm, _ := setupTeam(t)
	if _, err := s.SetProjectAccess(rm.ID, rm.WorkDir, true); err != nil {
		t.Fatal(err)
	}
	copy := model.Room{ID: "copy", WorkDir: rm.WorkDir, CopyBase: "pinned", ProjectAccess: true, SharedTools: true}
	s.mu.Lock()
	s.applyAccessLocked(&copy)
	s.mu.Unlock()
	if copy.SharedTools || copy.ProjectAccess {
		t.Fatal("isolated copy gained project privileges")
	}
	movedDir := t.TempDir()
	moved, err := s.UpdateRoom(rm.ID, nil, nil, nil, &movedDir, nil)
	if err != nil || moved.SharedTools || moved.ProjectAccess || s.Terminals().Allowed(rm.ID) {
		t.Fatal("moved room retained privileges", err)
	}
	if _, err := s.SetProjectAccess(rm.ID, rm.WorkDir, true); !errors.Is(err, ErrInvalid) {
		t.Fatal("stale approval applied to other directory", err)
	}
}

func TestDeniedReadOnlyWorkCannotBeReissuedWithBroaderAuthority(t *testing.T) {
	s, rm, calls := setupTeam(t)
	if _, err := s.SetProjectAccess(rm.ID, rm.WorkDir, true); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","read_only":true,"prompt":"inspect"}]}`)); err != nil {
		t.Fatal(err)
	}
	a := calls.next(t)
	lead.answer("sent")
	a.finish <- errors.New("当前任务未授权该协作工具")
	joined := calls.next(t)
	if !strings.Contains(joined.Prompt, "不能去掉只读限制") {
		t.Fatal(joined.Prompt)
	}
	for _, task := range []string{
		`{"member":"A","prompt":"inspect"}`,
		`{"member":"B","title":"new title","prompt":"same goal with different wording","read_only":false}`,
	} {
		if _, err := joined.Team.Invoke("tomo_delegate", []byte(`{"tasks":[`+task+`]}`)); !errors.Is(err, ErrDenied) {
			t.Fatal("broader assignment accepted", err)
		}
	}
	if _, err := joined.Team.Invoke("tomo_delegate", []byte(`{"synthesize":true,"tasks":[{"member":"B","read_only":true,"prompt":"unrelated analysis"}]}`)); err != nil {
		t.Fatal(err)
	}
	safe := calls.next(t)
	if safe.Team.CanTerminal || safe.Room.SharedTools || !safe.Team.CanDelegate || len(calls) != 0 {
		t.Fatal("lost read-only collaboration")
	}
	if _, err := safe.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"second opinion"}]}`)); err != nil {
		t.Fatal(err)
	}
	nested := calls.next(t)
	if nested.Team.CanTerminal || nested.Room.SharedTools {
		t.Fatal("nested permissions widened")
	}
	joined.answer("working")
	safe.answer("waiting")
	nested.answer("checked")
	calls.next(t).answer("second opinion")
	calls.next(t).answer("partial result")
	awaitRun(t, s, lead.Team.RunID, false)
	// The refusal belongs to the old run. It should never modify the
	// human's project policy or affect a later, independent conversation.
	newLead := sendLead(t, s, rm, calls)
	if !newLead.Room.SharedTools {
		t.Fatal("changed project policy")
	}
	newLead.answer("ok")
	awaitRun(t, s, newLead.Team.RunID, false)
}

func TestDangerModeGlobalOverrideAndRestore(t *testing.T) {
	dir := t.TempDir()
	s := NewService(dir, nil)
	a := s.CreateRoom("A", nil, t.TempDir())
	b := s.CreateRoom("B", nil, "")
	if !s.DangerMode() || !a.SharedTools || !b.DangerMode || !s.Terminals().Allowed(b.ID) {
		t.Fatal("missing default access")
	}
	if err := s.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetProjectAccess(a.ID, a.WorkDir, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTerminalPolicy(a.ID, true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetCodexSandbox(t.Context(), b.ID, "read-only", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDangerMode(true); err != nil {
		t.Fatal(err)
	}
	s = NewService(dir, nil)
	current, _ := s.GetRoom(b.ID)
	if !current.SharedTools || !s.Terminals().Allowed(b.ID) || s.terminalAsk[a.ID] {
		t.Fatal("global override not applied")
	}
	if err := s.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	s = NewService(dir, nil)
	current, _ = s.GetRoom(b.ID)
	if s.DangerMode() || current.SharedTools || current.CodexSandbox != "read-only" || s.Terminals().Allowed(b.ID) || !s.terminalAsk[a.ID] {
		t.Fatal("previous policy lost")
	}
}

func TestDangerModeDelegation(t *testing.T) {
	s, rm, calls := setupTeam(t)
	if err := s.SetDangerMode(true); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	defer s.Shutdown(t.Context())
	if err := s.SetDangerMode(false); !errors.Is(err, ErrRoomBusy) {
		t.Fatal("changed live access", err)
	}
	assign := func(parent invocation, args string) invocation {
		t.Helper()
		if _, err := parent.Team.Invoke("tomo_delegate", []byte(args)); err != nil {
			t.Fatal(err)
		}
		return calls.next(t)
	}
	child := assign(lead, `{"tasks":[{"member":"A","prompt":"implement"}]}`)
	nested := assign(child, `{"tasks":[{"member":"B","prompt":"test"}]}`)
	for _, step := range []invocation{lead, child, nested} {
		if !step.Room.DangerMode || !step.Room.SharedTools || !step.Team.CanTerminal || step.Room.CodexSandbox != "full" {
			t.Fatal("inconsistent access", step.Member.Alias)
		}
		if _, err := step.Team.Invoke("tomo_terminal", []byte(`{"action":"list"}`)); err != nil {
			t.Fatal(err)
		}
	}
	review := assign(nested, `{"tasks":[{"member":"A","prompt":"review","read_only":true}]}`)
	if review.Room.DangerMode || review.Room.SharedTools || review.Team.CanTerminal {
		t.Fatal("read-only bypass")
	}
}

func TestDangerModeUpgrade(t *testing.T) {
	dir := t.TempDir()
	legacy := []byte(`{"rooms":[{"id":"old","codex_sandbox":"read-only","members":[]}]}`)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	s := NewService(dir, nil)
	old, ok := s.GetRoom("old")
	if !ok || !old.DangerMode || !old.SharedTools || !s.Terminals().Allowed("old") {
		t.Fatal("legacy room missing global access")
	}
	if err := s.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	old, _ = NewService(dir, nil).GetRoom("old")
	if old.DangerMode || old.SharedTools || old.CodexSandbox != "read-only" {
		t.Fatal("legacy policy lost")
	}
}
