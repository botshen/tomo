package room

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tomo.dev/core/internal/model"
)

func copyStateSnapshot(t *testing.T, src, dst string) {
	t.Helper()
	copyFile := func(from, to string) {
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	copyFile(filepath.Join(src, "state.json"), filepath.Join(dst, "state.json"))
	for _, sub := range []string{"rooms", "runs", "blobs"} {
		entries, err := os.ReadDir(filepath.Join(src, sub))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			copyFile(filepath.Join(src, sub, entry.Name()), filepath.Join(dst, sub, entry.Name()))
		}
	}
}

func TestUnreadableHistoryIsNeverReplaced(t *testing.T) {
	for _, original := range []string{"{broken", "null", "{}"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		if err := os.WriteFile(path, []byte(original), 0600); err != nil {
			t.Fatal(err)
		}
		s := NewService(dir, nil)
		if s.StorageIssue() != "unreadable" {
			t.Fatal(s.StorageIssue())
		}
		stream, stop := s.SubscribeView("some-room")
		if (<-stream).Storage != "unreadable" {
			t.Fatal("missing storage warning")
		}
		stop()
		s.CreateRoom("draft", []model.Member{{Alias: "A"}}, "")
		if s.RetrySave() {
			t.Fatal("unexpected destructive recovery")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != original {
			t.Fatal("original history was changed")
		}
	}
}

func TestFailedSaveIsReportedAndCanRetryWithoutRecreatingRooms(t *testing.T) {
	dir := t.TempDir()
	s := NewService(dir, nil)
	one := s.CreateRoom("first", []model.Member{{Alias: "A"}}, "")
	sub, stop := s.SubscribeView(one.ID)
	defer stop()
	<-sub
	path := filepath.Join(dir, "state.json")
	// Simulate an unavailable destination even on privileged test hosts.
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	two := s.CreateRoom("second", []model.Member{{Alias: "B"}}, "")
	check := func(issue string) {
		t.Helper()
		if s.StorageIssue() != issue {
			t.Fatal(s.StorageIssue())
		}
		for len(sub) > 0 {
			ev := <-sub
			if ev.Type == "storage_changed" && ev.Storage == issue {
				return
			}
		}
		t.Fatal("missing storage change")
	}
	check("pending")
	if s.RetrySave() {
		t.Fatal("unexpected save")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if !s.RetrySave() {
		t.Fatal("could not save")
	}
	check("")
	restored := NewService(dir, nil)
	if len(restored.ListRooms("")) != 2 {
		t.Fatal("expected two rooms")
	}
	if _, ok := restored.GetRoom(two.ID); !ok {
		t.Fatal("missing pending room")
	}
	if _, err := os.Stat(path + ".old"); err != nil {
		t.Fatal(err)
	}
}

func TestShardedStorageMigratesLegacyWithBackupAndBlobs(t *testing.T) {
	dir := t.TempDir()
	largeThinking := strings.Repeat("deep reasoning line\n", 400) // ~8 KB
	legacy := persistedState{
		ConversationVersion: 1,
		Rooms: []model.Room{{
			ID:        "room_legacy",
			Title:     "Legacy Room",
			Kind:      model.RoomKindDirect,
			Members:   []model.Member{{ID: "m1", Alias: "A"}},
			UpdatedAt: time.Now(),
		}},
		Messages: map[string][]model.Message{
			"room_legacy": {{
				ID:         "msg_big",
				RoomID:     "room_legacy",
				AuthorKind: "bot",
				AuthorName: "A",
				Content:    "final answer",
				Thinking:   largeThinking,
				Trace: &model.TurnTrace{
					Tools: []model.ToolRecord{{ID: "t1", Name: "tomo_files", State: "completed"}},
				},
				Status:    model.StatusDone,
				CreatedAt: time.Now(),
			}},
		},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	s := NewService(dir, nil)
	if s.StorageIssue() != "" {
		t.Fatalf("unexpected storage issue: %q", s.StorageIssue())
	}
	if _, err := os.Stat(filepath.Join(dir, "state.json.pre-shard.bak")); err != nil {
		t.Fatalf("expected legacy backup file: %v", err)
	}
	indexRaw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(indexRaw), "deep reasoning line") || strings.Contains(string(indexRaw), "final answer") {
		t.Fatalf("slim state.json should not inline room messages or blobs: %s", string(indexRaw))
	}
	var manifest persistedState
	if err := json.Unmarshal(indexRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.StorageVersion != currentStorageVersion {
		t.Fatalf("expected v%d manifest, got %d", currentStorageVersion, manifest.StorageVersion)
	}
	shardName := manifest.RoomShards["room_legacy"]
	if shardName == "" {
		t.Fatalf("expected versioned room shard in manifest: %+v", manifest.RoomShards)
	}
	shardRaw, err := os.ReadFile(filepath.Join(dir, "rooms", shardName))
	if err != nil {
		t.Fatalf("expected room shard file %s: %v", shardName, err)
	}
	if strings.Contains(string(shardRaw), "deep reasoning line") {
		t.Fatalf("room shard should externalize large thinking to blob")
	}
	blobEntries, err := os.ReadDir(filepath.Join(dir, "blobs"))
	if err != nil || len(blobEntries) == 0 {
		t.Fatalf("expected externalized blob file, err=%v count=%d", err, len(blobEntries))
	}

	// Reboot from sharded storage and verify lossless rehydration.
	reloaded := NewService(dir, nil)
	msgs, err := reloaded.ListMessages("room_legacy")
	if err != nil || len(msgs) != 1 {
		t.Fatalf("expected 1 message after reload, got err=%v len=%d", err, len(msgs))
	}
	if msgs[0].Content != "final answer" || msgs[0].Thinking != largeThinking {
		t.Fatalf("lost content or thinking on reload")
	}
	if msgs[0].Trace == nil || len(msgs[0].Trace.Tools) != 1 || msgs[0].Trace.Tools[0].Name != "tomo_files" {
		t.Fatalf("lost trace on reload: %+v", msgs[0].Trace)
	}
}

func TestShardedStorageOnlyWritesDirtyRooms(t *testing.T) {
	dir := t.TempDir()
	s := NewService(dir, nil)
	one := s.CreateRoom("first", []model.Member{{Alias: "A"}}, "")
	two := s.CreateRoom("second", []model.Member{{Alias: "B"}}, "")

	readManifest := func() persistedState {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		var ps persistedState
		if err := json.Unmarshal(raw, &ps); err != nil {
			t.Fatal(err)
		}
		return ps
	}

	before := readManifest()
	shardOneName := before.RoomShards[one.ID]
	shardOne := filepath.Join(dir, "rooms", shardOneName)
	oldTime := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	if err := os.Chtimes(shardOne, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.messages[two.ID] = append(s.messages[two.ID], model.Message{
		ID: "msg_two", RoomID: two.ID, AuthorKind: "user", Content: "hello two", Status: model.StatusDone, CreatedAt: time.Now(),
	})
	s.markRoomDirtyLocked(two.ID)
	s.saveLocked()
	s.mu.Unlock()

	after := readManifest()
	if after.RoomShards[one.ID] != shardOneName {
		t.Fatalf("clean room shard generation changed: got %s want %s", after.RoomShards[one.ID], shardOneName)
	}
	infoOne, err := os.Stat(shardOne)
	if err != nil {
		t.Fatal(err)
	}
	if !infoOne.ModTime().Equal(oldTime) {
		t.Fatalf("clean room shard was unnecessarily rewritten: got %v want %v", infoOne.ModTime(), oldTime)
	}
	shardTwo := filepath.Join(dir, "rooms", after.RoomShards[two.ID])
	rawTwo, err := os.ReadFile(shardTwo)
	if err != nil || !strings.Contains(string(rawTwo), "hello two") {
		t.Fatalf("dirty room shard was not written: %v", err)
	}
}

func TestShardedStorageCleansUpOrphanBlobsOnDelete(t *testing.T) {
	dir := t.TempDir()
	s := NewService(dir, nil)
	rm := s.CreateRoom("ephemeral", []model.Member{{Alias: "A"}}, "")
	s.mu.Lock()
	s.messages[rm.ID] = append(s.messages[rm.ID], model.Message{
		ID:         "msg_orphan_blob",
		RoomID:     rm.ID,
		AuthorKind: "bot",
		Content:    "done",
		Thinking:   strings.Repeat("x", blobThinkingThreshold+200),
		Trace:      &model.TurnTrace{Tools: []model.ToolRecord{{ID: "t1", Name: "tomo_files", State: "completed"}}},
		Status:     model.StatusDone,
		CreatedAt:  time.Now(),
	})
	s.markRoomDirtyLocked(rm.ID)
	s.saveLocked()
	s.mu.Unlock()

	blobsBefore, err := os.ReadDir(filepath.Join(dir, "blobs"))
	if err != nil || len(blobsBefore) == 0 {
		t.Fatalf("expected blob file before delete: err=%v count=%d", err, len(blobsBefore))
	}
	s.mu.Lock()
	delete(s.rooms, rm.ID)
	delete(s.messages, rm.ID)
	s.markRoomDeletedLocked(rm.ID)
	s.saveLocked()
	s.mu.Unlock()
	blobsAfter, err := os.ReadDir(filepath.Join(dir, "blobs"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(blobsAfter) != 0 {
		t.Fatalf("expected orphan blobs to be removed after room deletion, remaining=%d", len(blobsAfter))
	}
}
