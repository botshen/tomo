package room

import (
	"context"
	"errors"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

func TestParallelFanOutAndTPS(t *testing.T) {
	runner := &runtime.MultiRunner{DemoDelay: 2 * time.Millisecond}
	svc := NewService(t.TempDir(), runner)

	rm := svc.CreateRoom("Alpha Squad", []model.Member{
		{Alias: "alpha", Engine: model.EngineDemo, Model: "demo-1", IsSteward: true},
		{Alias: "beta", Engine: model.EngineDemo, Model: "demo-2"},
	}, "")

	if len(rm.Members) != 2 || rm.StewardID != rm.Members[0].ID {
		t.Fatalf("unexpected room setup: %+v", rm)
	}

	_, bots, err := svc.SendMessage(context.Background(), rm.ID, "@all hello team", "")
	if err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	if len(bots) != 2 {
		t.Fatalf("expected 2 concurrent bot replies, got %d", len(bots))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := svc.WaitRoom(ctx, rm.ID); err != nil {
		t.Fatalf("WaitRoom failed: %v", err)
	}

	msgs, _ := svc.ListMessages(rm.ID)
	doneCount := 0
	for _, m := range msgs {
		if m.AuthorKind == "bot" && m.Status == model.StatusDone && m.Content != "" && m.TPS > 0 {
			doneCount++
		}
	}
	if doneCount != 2 {
		t.Fatalf("expected 2 done replies with TPS, got %d", doneCount)
	}
}

func TestStewardDefaultRoutingAndSoul(t *testing.T) {
	runner := &runtime.MultiRunner{DemoDelay: time.Millisecond}
	svc := NewService(t.TempDir(), runner)

	rm := svc.CreateRoom("Solo Lead", []model.Member{
		{Alias: "lead", Engine: model.EngineDemo, Model: "demo-1", IsSteward: true},
		{Alias: "helper", Engine: model.EngineDemo, Model: "demo-2"},
	}, "")

	soul := "Always answer like a calm staff engineer."
	rm, err := svc.UpdateMember(rm.ID, rm.Members[0].ID, MemberPatch{Soul: &soul})
	if err != nil {
		t.Fatalf("UpdateMember failed: %v", err)
	}
	if rm.Members[0].Soul != soul {
		t.Fatalf("soul not saved")
	}

	_, bots, err := svc.SendMessage(context.Background(), rm.ID, "status check", "")
	if err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	if len(bots) != 1 || bots[0].MemberID != rm.StewardID {
		t.Fatalf("expected only steward to reply, got %+v", bots)
	}
}

func TestSpawnSubthreadWakeAndParentCardSync(t *testing.T) {
	runner := &runtime.MultiRunner{DemoDelay: 2 * time.Millisecond}
	svc := NewService(t.TempDir(), runner)

	parent := svc.CreateRoom("Main Group", []model.Member{
		{Alias: "steward", Engine: model.EngineDemo, Model: "demo-1", IsSteward: true},
		{Alias: "worker", Engine: model.EngineDemo, Model: "demo-2"},
	}, "")

	child, card, err := svc.SpawnSubthread(context.Background(), parent.ID, SpawnSubthreadRequest{
		Alias:  "worker",
		Title:  "Investigate cache",
		Prompt: "check memory footprint",
	})
	if err != nil {
		t.Fatalf("SpawnSubthread failed: %v", err)
	}
	if child.Kind != model.RoomKindSubthread || child.ParentID != parent.ID {
		t.Fatalf("unexpected child room: %+v", child)
	}
	if card.AuthorKind != "subthread" || card.SubthreadID != child.ID {
		t.Fatalf("unexpected parent card: %+v", card)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	waited, err := svc.WaitRoom(ctx, child.ID)
	if err != nil {
		t.Fatalf("WaitRoom on child failed: %v", err)
	}
	if waited.Status != "done" {
		t.Fatalf("expected child status done, got %q", waited.Status)
	}

	// Verify parent sub-thread card synced to "done" with real child preview!
	parentMsgs, _ := svc.ListMessages(parent.ID)
	var synced *model.Message
	for i := range parentMsgs {
		if parentMsgs[i].SubthreadID == child.ID {
			synced = &parentMsgs[i]
			break
		}
	}
	if synced == nil || synced.SubthreadStatus != "done" || synced.Content == "" {
		t.Fatalf("parent subthread card did not sync: %+v", synced)
	}

	// Verify cross-agent post back into parent room
	posted, err := svc.PostCrossAgentMessage(parent.ID, "worker", "Cache check complete: looks clean.")
	if err != nil || posted.AuthorName != "worker" {
		t.Fatalf("PostCrossAgentMessage failed: %v %+v", err, posted)
	}
}

func TestRoomBusyRejectsConcurrentSend(t *testing.T) {
	runner := runtime.NewMultiRunner(nil)
	runner.DemoDelay = 40 * time.Millisecond
	svc := NewService("", runner)
	rm := svc.CreateRoom("FSM Guard Room", []model.Member{
		{Alias: "bot", Engine: model.EngineDemo, IsSteward: true},
	}, "")

	if _, _, err := svc.SendMessage(context.Background(), rm.ID, "first turn", ""); err != nil {
		t.Fatalf("first SendMessage failed: %v", err)
	}
	if _, _, err := svc.SendMessage(context.Background(), rm.ID, "second turn while busy", ""); !errors.Is(err, ErrRoomBusy) {
		t.Fatalf("expected ErrRoomBusy during active turn, got: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := svc.WaitRoom(ctx, rm.ID); err != nil {
		t.Fatalf("WaitRoom failed: %v", err)
	}
	if _, _, err := svc.SendMessage(context.Background(), rm.ID, "next turn after idle", ""); err != nil {
		t.Fatalf("SendMessage after idle failed: %v", err)
	}
}

func TestRestartRecoversInterruptedTurns(t *testing.T) {
	dir := t.TempDir()
	runner := &runtime.MultiRunner{DemoDelay: time.Millisecond}
	s := NewService(dir, runner)
	parent := s.CreateRoom("parent", []model.Member{{Alias: "bot", Engine: model.EngineDemo}}, "")
	child, _, err := s.SpawnSubthread(context.Background(), parent.ID, SpawnSubthreadRequest{})
	if err != nil {
		t.Fatal(err)
	}
	child.Status = "working"
	s.rooms[child.ID] = child
	s.syncParentSubthreadCardLocked(child, "working", "partial")
	s.messages[child.ID] = []model.Message{
		{AuthorKind: "bot", Status: model.StatusDone, Content: "done"},
		{AuthorKind: "bot", Status: model.StatusWaiting, Stage: "connecting"},
		{AuthorKind: "bot", Status: model.StatusStreaming, Content: "partial", Thinking: "notes", Stage: "running"},
	}
	s.saveLocked()
	for i := 0; i < 2; i++ {
		s = NewService(dir, runner)
		msgs, _ := s.ListMessages(child.ID)
		if len(msgs) != 3 || msgs[0].Status != model.StatusDone || msgs[2].Content != "partial" || msgs[2].Thinking != "notes" {
			t.Fatalf("lost history: %+v", msgs)
		}
		for _, m := range msgs[1:] {
			if m.Status != model.StatusError || m.Error == "" || m.Stage != "" {
				t.Fatalf("stale message: %+v", m)
			}
		}
		cards, _ := s.ListMessages(parent.ID)
		rm, _ := s.GetRoom(child.ID)
		if rm.Status != "error" || cards[len(cards)-1].SubthreadStatus != "error" {
			t.Fatal("stale room/card")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, _, err := s.SendMessage(ctx, child.ID, "retry", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WaitRoom(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRoomWorkspaceSwitchGuardsBusy(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	s := NewService("", nil)
	rm := s.CreateRoom("team", []model.Member{{Alias: "codex", Engine: model.EngineCodex}}, dir)

	s.active[rm.ID] = 1
	if _, err := s.UpdateRoom(rm.ID, nil, nil, nil, &other, nil); !errors.Is(err, ErrRoomBusy) {
		t.Fatal("busy workspace change accepted")
	}
	s.active[rm.ID] = 0
	changed, err := s.UpdateRoom(rm.ID, nil, nil, nil, &other, nil)
	if err != nil || changed.WorkDir != other {
		t.Fatalf("expected workspace %q, got %q (err=%v)", other, changed.WorkDir, err)
	}
}

func TestSlowViewReconnectsWithLatestSnapshot(t *testing.T) {
	s := NewService("", nil)
	rm := s.CreateRoom("A", nil, "")
	ch, cancel := s.SubscribeView(rm.ID)
	defer cancel()
	for i := 0; i < cap(ch); i++ {
		s.PostCrossAgentMessage(rm.ID, "bot", "update")
	}
	last, _ := s.PostCrossAgentMessage(rm.ID, "bot", "last")
	for i := 0; i < cap(ch); i++ {
		<-ch
	}
	select {
	case _, open := <-ch:
		if open {
			t.Fatal("slow stream not closed")
		}
	default:
		t.Fatal("slow stream silently dropped updates")
	}
	fresh, stop := s.SubscribeView(rm.ID)
	defer stop()
	msgs := (<-fresh).Messages
	if msgs[len(msgs)-1].ID != last.ID {
		t.Fatal("missing final message")
	}
}

func TestCodexScopeIsRoomAndDirectorySpecific(t *testing.T) {
	s := NewService(t.TempDir(), nil)
	if err := s.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rm := s.CreateRoom("team", []model.Member{{Alias: "C", Engine: model.EngineCodex}}, dir)
	if _, err := s.SetCodexSandbox(t.Context(), rm.ID, "workspace-write", t.TempDir()); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	updated, err := s.SetCodexSandbox(t.Context(), rm.ID, "workspace-write", dir)
	if err != nil || updated.CodexSandbox != "workspace-write" {
		t.Fatal(err)
	}
	child, _, err := s.SpawnSubthread(t.Context(), rm.ID, SpawnSubthreadRequest{MemberID: rm.StewardID})
	if err != nil || child.CodexSandbox != "read-only" {
		t.Fatal("inherited write access", err)
	}
	updated, err = s.UpdateRoom(rm.ID, nil, nil, nil, ptr(t.TempDir()), ptr(true))
	if err != nil || updated.CodexSandbox != "read-only" || updated.CodexWrite {
		t.Fatal("access moved with directory")
	}
	s.active[rm.ID] = 1
	if _, err = s.SetCodexSandbox(t.Context(), rm.ID, "full", ""); !errors.Is(err, ErrRoomBusy) {
		t.Fatal(err)
	}
}
