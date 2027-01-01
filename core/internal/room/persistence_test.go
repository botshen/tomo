package room

import (
	"os"
	"path/filepath"
	"testing"
	"tomo.dev/core/internal/model"
)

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
