package room

import (
	"context"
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

	// @all fans out to both members concurrently
	_, bots, err := svc.SendMessage(context.Background(), rm.ID, "@all hello team", "")
	if err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	if len(bots) != 2 {
		t.Fatalf("expected 2 concurrent bot replies, got %d", len(bots))
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		msgs, _ := svc.ListMessages(rm.ID)
		doneCount := 0
		for _, m := range msgs {
			if m.AuthorKind == "bot" && m.Status == model.StatusDone && m.Content != "" && m.TPS > 0 {
				doneCount++
			}
		}
		if doneCount == 2 {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for parallel bot replies with TPS")
}

func TestStewardDefaultRoutingAndSoul(t *testing.T) {
	runner := &runtime.MultiRunner{DemoDelay: time.Millisecond}
	svc := NewService(t.TempDir(), runner)

	rm := svc.CreateRoom("Solo Lead", []model.Member{
		{Alias: "lead", Engine: model.EngineDemo, Model: "demo-1", IsSteward: true},
		{Alias: "helper", Engine: model.EngineDemo, Model: "demo-2"},
	}, "")

	soul := "Always answer like a calm staff engineer."
	rm, err := svc.UpdateMember(rm.ID, rm.Members[0].ID, nil, &soul, nil)
	if err != nil {
		t.Fatalf("UpdateMember failed: %v", err)
	}
	if rm.Members[0].Soul != soul {
		t.Fatalf("soul not saved")
	}

	// No @mention routes exclusively to Steward
	_, bots, err := svc.SendMessage(context.Background(), rm.ID, "status check", "")
	if err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	if len(bots) != 1 || bots[0].MemberID != rm.StewardID {
		t.Fatalf("expected only steward to reply, got %+v", bots)
	}
}
