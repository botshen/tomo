package room

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
)

func TestStorageV2MigratesToV3WithRunBucketsAndBackup(t *testing.T) {
	dir := t.TempDir()
	// Construct a v2 sharded snapshot (rooms sharded, runs inline in state.json).
	if err := os.MkdirAll(filepath.Join(dir, "rooms"), 0o700); err != nil {
		t.Fatal(err)
	}
	v2Shard := roomShard{
		RoomID: "room_v2",
		Messages: []model.Message{{
			ID: "msg_v2_1", RoomID: "room_v2", AuthorKind: "user", Content: "v2 message", Status: model.StatusDone, CreatedAt: time.Now(),
		}},
	}
	rawShard, _ := json.Marshal(v2Shard)
	if err := os.WriteFile(filepath.Join(dir, "rooms", "room_v2.json"), rawShard, 0o600); err != nil {
		t.Fatal(err)
	}
	v2Index := persistedState{
		StorageVersion:      2,
		ConversationVersion: 1,
		Rooms: []model.Room{{
			ID: "room_v2", Title: "V2", Kind: model.RoomKindDirect,
			Members: []model.Member{{ID: "m1", Alias: "A"}}, UpdatedAt: time.Now(),
		}},
		Runs: map[string]*model.Run{
			"run_v2_1": {
				RunSummary: model.RunSummary{ID: "run_v2_1", RootID: "run_v2_1", RoomID: "room_v2", MemberID: "m1", Alias: "A", Status: model.RunDone, Title: "old run"},
				Goal:       "goal v2", Result: "ok v2", Budget: 8, CreatedAt: time.Now(), UpdatedAt: time.Now(),
			},
		},
	}
	rawIndex, _ := json.Marshal(v2Index)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), rawIndex, 0o600); err != nil {
		t.Fatal(err)
	}

	s := NewService(dir, nil)
	defer s.Shutdown(context.Background())
	if s.StorageIssue() != "" {
		t.Fatalf("unexpected storage issue: %q", s.StorageIssue())
	}
	if _, err := os.Stat(filepath.Join(dir, "state.json.pre-v3.bak")); err != nil {
		t.Fatalf("expected v2->v3 backup: %v", err)
	}
	// Verify state.json is now v3 with zero inline runs and sharded run buckets.
	afterRaw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest persistedState
	if err := json.Unmarshal(afterRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.StorageVersion != currentStorageVersion || len(manifest.Runs) != 0 || len(manifest.RunBuckets) == 0 {
		t.Fatalf("expected v3 sharded manifest, got ver=%d inlineRuns=%d buckets=%d", manifest.StorageVersion, len(manifest.Runs), len(manifest.RunBuckets))
	}

	// Reload from v3 and verify lossless round-trip.
	reloaded := NewService(dir, nil)
	defer reloaded.Shutdown(context.Background())
	r, err := reloaded.GetRun("run_v2_1")
	if err != nil || r.Result != "ok v2" {
		t.Fatalf("lost run across v2->v3 migration: %+v err=%v", r, err)
	}
	msgs, err := reloaded.ListMessages("room_v2")
	if err != nil || len(msgs) != 1 || msgs[0].Content != "v2 message" {
		t.Fatalf("lost message across v2->v3 migration: %+v err=%v", msgs, err)
	}
}

func TestV3MissingShardTriggersUnreadableProtectionAndZeroMixedGeneration(t *testing.T) {
	dir := t.TempDir()
	s := NewService(dir, nil)
	rm := s.CreateRoom("safe", []model.Member{{Alias: "A"}}, "")
	s.mu.Lock()
	s.messages[rm.ID] = append(s.messages[rm.ID], model.Message{
		ID: "msg_1", RoomID: rm.ID, AuthorKind: "user", Content: "gen1", Status: model.StatusDone, CreatedAt: time.Now(),
	})
	s.markRoomDirtyLocked(rm.ID)
	s.saveLocked()
	s.mu.Unlock()
	if err := s.ShutdownWithError(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Simulate crash where state.json could not be updated while a new generation shard was written.
	// Reloading must still read gen1 cleanly, never mixed-generation.
	if err := os.WriteFile(filepath.Join(dir, "rooms", rm.ID+".999.json"), []byte(`{"room_id":"`+rm.ID+`","messages":[{"id":"msg_corrupt","content":"uncommitted"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded := NewService(dir, nil)
	msgs, err := reloaded.ListMessages(rm.ID)
	if err != nil || len(msgs) != 1 || msgs[0].Content != "gen1" {
		t.Fatalf("uncommitted orphan generation leaked into reload: %+v err=%v", msgs, err)
	}
	reloaded.Shutdown(context.Background())

	// Removing a manifest-referenced room shard must enter protected unreadable mode.
	raw, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	var manifest persistedState
	_ = json.Unmarshal(raw, &manifest)
	if err := os.Remove(filepath.Join(dir, "rooms", manifest.RoomShards[rm.ID])); err != nil {
		t.Fatal(err)
	}
	broken := NewService(dir, nil)
	defer broken.Shutdown(context.Background())
	if broken.StorageIssue() != "unreadable" {
		t.Fatalf("expected unreadable protection on missing manifest shard, got %q", broken.StorageIssue())
	}
}

func TestShutdownRestart100RoundsZeroDataLoss(t *testing.T) {
	dir := t.TempDir()
	for round := 0; round < 100; round++ {
		s := NewService(dir, nil)
		if s.StorageIssue() != "" {
			t.Fatalf("round %d: storage issue %q", round, s.StorageIssue())
		}
		var rm model.Room
		rooms := s.ListRooms("")
		if len(rooms) == 0 {
			rm = s.CreateRoom("persist-loop", []model.Member{{Alias: "A"}}, "")
		} else {
			rm = rooms[0]
		}
		s.mu.Lock()
		msgID := fmt.Sprintf("msg_%03d", round)
		runID := fmt.Sprintf("run_%03d", round)
		s.messages[rm.ID] = append(s.messages[rm.ID], model.Message{
			ID: msgID, RoomID: rm.ID, AuthorKind: "user", Content: fmt.Sprintf("round %d", round), Status: model.StatusDone, CreatedAt: time.Now(),
		})
		s.runs[runID] = &model.Run{
			RunSummary: model.RunSummary{ID: runID, RootID: runID, RoomID: rm.ID, MemberID: rm.Members[0].ID, Alias: "A", Status: model.RunDone, Title: runID},
			Goal:       runID, Result: fmt.Sprintf("res %d", round), Budget: 8, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		s.markRoomDirtyLocked(rm.ID)
		s.markRunDirtyLocked(runID)
		s.saveHotLocked()
		s.mu.Unlock()
		if err := s.ShutdownWithError(context.Background()); err != nil {
			t.Fatalf("round %d: ShutdownWithError failed: %v", round, err)
		}
	}
	final := NewService(dir, nil)
	defer final.Shutdown(context.Background())
	rooms := final.ListRooms("")
	if len(rooms) != 1 {
		t.Fatalf("expected 1 room, got %d", len(rooms))
	}
	msgs, _ := final.ListMessages(rooms[0].ID)
	if len(msgs) != 100 {
		t.Fatalf("expected 100 persisted messages after 100 shutdown-restart rounds, got %d", len(msgs))
	}
	if r, err := final.GetRun("run_099"); err != nil || r.Result != "res 99" {
		t.Fatalf("missing final run after 100 rounds: %+v err=%v", r, err)
	}
}

func TestAccessBarrierFailureRollsBackGrantAndKeepsRevocationDenied(t *testing.T) {
	stateDir := t.TempDir()
	workDir := t.TempDir()
	s := NewService(stateDir, nil)
	defer s.Shutdown(context.Background())
	if err := s.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	rm := s.CreateRoom("sec", []model.Member{{Alias: "A"}}, workDir)

	// Break state.json so sync barriers fail.
	statePath := filepath.Join(stateDir, "state.json")
	if err := os.Rename(statePath, statePath+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(statePath, 0o700); err != nil {
		t.Fatal(err)
	}

	// 1. Grant must roll back on barrier failure.
	if _, err := s.SetProjectAccess(rm.ID, workDir, true); err == nil {
		t.Fatal("expected grant barrier failure when disk is unavailable")
	}
	got, _ := s.GetRoom(rm.ID)
	if got.ProjectAccess || got.SharedTools {
		t.Fatalf("grant leaked into memory despite failed barrier: %+v", got)
	}

	// Restore disk, grant cleanly, then break disk again for revocation test.
	_ = os.Remove(statePath)
	if !s.RetrySave() {
		t.Fatal("expected RetrySave to clear storage issue")
	}
	if _, err := s.SetProjectAccess(rm.ID, workDir, true); err != nil {
		t.Fatalf("expected clean grant after disk restore: %v", err)
	}
	_ = os.Remove(statePath)
	if err := os.Mkdir(statePath, 0o700); err != nil {
		t.Fatal(err)
	}

	// 2. Revocation must keep memory access DENIED even if disk barrier fails.
	if _, err := s.SetProjectAccess(rm.ID, workDir, false); err == nil {
		t.Fatal("expected revoke barrier error when disk is unavailable")
	}
	got, _ = s.GetRoom(rm.ID)
	if got.ProjectAccess || got.SharedTools {
		t.Fatalf("revocation failed to keep memory access denied: %+v", got)
	}
	if s.StorageIssue() != "pending" {
		t.Fatalf("expected pending storage issue after failed revoke barrier, got %q", s.StorageIssue())
	}
	_ = os.Remove(statePath)
	if !s.RetrySave() {
		t.Fatal("expected RetrySave to persist pending revocation")
	}
	reloaded := NewService(stateDir, nil)
	defer reloaded.Shutdown(context.Background())
	gotAfter, _ := reloaded.GetRoom(rm.ID)
	if gotAfter.ProjectAccess {
		t.Fatal("revocation did not survive RetrySave + restart")
	}
}

func TestSlowSSESubscriberDisconnectsAndReconnectGetsTailMessage(t *testing.T) {
	s := NewService("", nil)
	defer s.Shutdown(context.Background())
	rm := s.CreateRoom("sse", []model.Member{{Alias: "A"}}, "")
	slowCh, stopSlow := s.SubscribeView(rm.ID)
	defer stopSlow()
	// Do not drain slowCh; emit >64 events so channel overflows and closes.
	for i := 0; i < 80; i++ {
		s.mu.Lock()
		s.appendLocked(model.Message{
			ID: fmt.Sprintf("msg_sse_%03d", i), RoomID: rm.ID, AuthorKind: "bot", Content: fmt.Sprintf("tail-%d", i), Status: model.StatusDone, CreatedAt: time.Now(),
		})
		s.mu.Unlock()
	}
	// Drain buffered events and confirm channel was closed deterministically.
	closed := false
	for i := 0; i < 100; i++ {
		if _, ok := <-slowCh; !ok {
			closed = true
			break
		}
	}
	if !closed {
		t.Fatal("expected overflowed slow subscriber channel to be closed")
	}
	// Reconnect must receive a fresh snapshot containing the very last tail message.
	freshCh, stopFresh := s.SubscribeView(rm.ID)
	defer stopFresh()
	snap := <-freshCh
	if snap.Type != "snapshot" || len(snap.Messages) != 80 || snap.Messages[79].Content != "tail-79" {
		t.Fatalf("reconnect snapshot missing tail message: type=%s len=%d", snap.Type, len(snap.Messages))
	}
}

func TestPureBudgetAndVerifyRules(t *testing.T) {
	in, out, read, write := 1000, 200, 700, 100
	inRate, outRate, readRate, writeRate := 2.0, 8.0, 0.2, 2.5
	book := priceBook{
		Models: map[string]struct{ Input, Output, Read, Write *float64 }{
			"openai/ep/m1": {Input: &inRate, Output: &outRate, Read: &readRate, Write: &writeRate},
		},
	}
	delta := PriceUsage(&model.ModelUsage{
		InputTokens: &in, OutputTokens: &out, CacheReadTokens: &read, CacheWriteTokens: &write,
	}, 0, model.Member{Engine: model.EngineOpenAI, EndpointID: "ep", Model: "m1"}, book)
	if delta.TotalTokens != 1200 || delta.UncachedInputTokens != 200 || delta.CacheReadRatio() != 0.7 || delta.Unpriced {
		t.Fatalf("unexpected usage delta: %+v", delta)
	}
	// Stable budget state must not jitter across small elapsed/token differences in same coarse band.
	s1 := FormatStableBudgetState("coding", 20, 24, 1_000_000, 15_000_000, 10_000, 5_400_000, 5, 0, 0, 0, false, "")
	s2 := FormatStableBudgetState("coding", 20, 24, 1_050_000, 15_000_000, 25_000, 5_400_000, 5, 0, 0, 0, false, "")
	if s1 != s2 {
		t.Fatalf("expected stable coarse budget state across small deltas:\n%s\n!=\n%s", s1, s2)
	}
	if _, err := SelectVerifyBasis(true, "/repo", 0, "answer"); err == nil {
		t.Fatal("expected basis=answer rejected for executable work with workspace")
	}
	if basis, err := SelectVerifyBasis(true, "/repo", 0, ""); err != nil || basis != "source" {
		t.Fatalf("expected default source basis, got %q err=%v", basis, err)
	}
}

func TestDeepSeekReviewPersistenceBlockersRegressions(t *testing.T) {
	// 1. DS-P1 #1: SetProjectAccess must NOT overwrite an unreadable state.json.
	t.Run("unreadable_blocks_SetProjectAccess", func(t *testing.T) {
		stateDir := t.TempDir()
		workDir := t.TempDir()
		orig := "{corrupt-protected-history"
		statePath := filepath.Join(stateDir, "state.json")
		if err := os.WriteFile(statePath, []byte(orig), 0o600); err != nil {
			t.Fatal(err)
		}
		s := NewService(stateDir, nil)
		defer s.Shutdown(context.Background())
		if s.StorageIssue() != "unreadable" {
			t.Fatalf("expected unreadable, got %q", s.StorageIssue())
		}
		rm := s.CreateRoom("new-room", []model.Member{{Alias: "A"}}, workDir)
		if _, err := s.SetProjectAccess(rm.ID, workDir, true); err == nil {
			t.Fatal("expected SetProjectAccess refused when storageIssue == unreadable")
		}
		raw, err := os.ReadFile(statePath)
		if err != nil || string(raw) != orig {
			t.Fatalf("unreadable state.json was overwritten: %q", string(raw))
		}
	})

	// 2. DS-P1 #2: SetTerminalPolicy barrier failure propagates error, rolls back grant, keeps revoke denied.
	t.Run("SetTerminalPolicy_barrier_semantics", func(t *testing.T) {
		stateDir := t.TempDir()
		workDir := t.TempDir()
		s := NewService(stateDir, nil)
		defer s.Shutdown(context.Background())
		_ = s.SetDangerMode(false)
		rm := s.CreateRoom("term-sec", []model.Member{{Alias: "A"}}, workDir)
		if _, err := s.SetProjectAccess(rm.ID, workDir, true); err != nil {
			t.Fatal(err)
		}
		statePath := filepath.Join(stateDir, "state.json")
		_ = os.Remove(statePath)
		_ = os.Mkdir(statePath, 0o700)

		// Revoke fails disk barrier -> must return error AND keep terminal denied in memory.
		if err := s.SetTerminalPolicy(rm.ID, false, false); err == nil {
			t.Fatal("expected SetTerminalPolicy revoke error on broken disk")
		}
		if s.Terminals().Allowed(rm.ID) {
			t.Fatal("expected terminal denied in memory despite failed disk barrier")
		}
		_ = os.Remove(statePath)
		if !s.RetrySave() {
			t.Fatal("expected RetrySave recovery")
		}
		// Break disk again; granting terminal must roll back on barrier failure.
		_ = os.Remove(statePath)
		_ = os.Mkdir(statePath, 0o700)
		if err := s.SetTerminalPolicy(rm.ID, true, false); err == nil {
			t.Fatal("expected SetTerminalPolicy grant error on broken disk")
		}
		if s.Terminals().Allowed(rm.ID) {
			t.Fatal("expected terminal grant rolled back in memory on failed barrier")
		}
		_ = os.Remove(statePath)
	})

	// 3. DS-P1 #3: Missing referenced message blob must trigger unreadable protection, not silent loss.
	t.Run("missing_blob_triggers_unreadable", func(t *testing.T) {
		stateDir := t.TempDir()
		s := NewService(stateDir, nil)
		rm := s.CreateRoom("blobs", []model.Member{{Alias: "A"}}, "")
		s.mu.Lock()
		s.messages[rm.ID] = append(s.messages[rm.ID], model.Message{
			ID: "msg_b", RoomID: rm.ID, AuthorKind: "bot", Content: "ok",
			Thinking: strings.Repeat("deep-thought\n", 400), Status: model.StatusDone, CreatedAt: time.Now(),
		})
		s.markRoomDirtyLocked(rm.ID)
		s.saveLocked()
		s.mu.Unlock()
		s.Shutdown(context.Background())

		entries, err := os.ReadDir(filepath.Join(stateDir, "blobs"))
		if err != nil || len(entries) == 0 {
			t.Fatalf("expected blob file, err=%v", err)
		}
		if err := os.Remove(filepath.Join(stateDir, "blobs", entries[0].Name())); err != nil {
			t.Fatal(err)
		}
		reloaded := NewService(stateDir, nil)
		defer reloaded.Shutdown(context.Background())
		if reloaded.StorageIssue() != "unreadable" {
			t.Fatalf("expected unreadable on missing referenced blob, got %q", reloaded.StorageIssue())
		}
	})
}
