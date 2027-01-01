package room

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"tomo.dev/core/internal/model"
)

func TestFindVisibleMessagesAndJumpToSource(t *testing.T) {
	s := NewService("", nil)
	a := s.CreateRoom("A", []model.Member{{Alias: "a"}}, "")
	b := s.CreateRoom("B", []model.Member{{Alias: "b"}}, "")
	now := time.Now()
	s.messages[a.ID] = []model.Message{
		{ID: "old", RoomID: a.ID, AuthorKind: "bot", Status: model.StatusDone, Content: "🌿" + strings.Repeat("İ", 60) + "BuILD 甲乙丙" + strings.Repeat("🪺", 60), CreatedAt: now},
		{ID: "thinking", RoomID: a.ID, AuthorKind: "bot", Status: model.StatusDone, Content: "visible", Thinking: "build", Progress: "build", Stage: "build"},
		{ID: "card", RoomID: a.ID, AuthorKind: "subthread", Status: model.StatusDone, Content: "build"},
		{ID: "streaming", RoomID: a.ID, AuthorKind: "bot", Status: model.StatusStreaming, Content: "build"},
		{ID: "queued", RoomID: a.ID, AuthorKind: "user", Status: model.StatusDone, Content: "build", Delivery: "queued"},
		{ID: "cancelled", RoomID: a.ID, AuthorKind: "relay", Status: model.StatusDone, Content: "build", Delivery: "cancelled"},
	}
	s.messages[b.ID] = []model.Message{{ID: "new", RoomID: b.ID, AuthorKind: "relay", Status: model.StatusDone, Content: "build\nnew", CreatedAt: now.Add(time.Second)}}
	find := func(room string, limit int) []SearchHit {
		t.Helper()
		hits, err := s.Search(t.Context(), room, " build ", limit)
		if err != nil {
			t.Fatal(err)
		}
		return hits
	}
	if hits := find("", 0); len(hits) != 2 || hits[0].MessageID != "new" || hits[0].Excerpt != "build new" || hits[1].MessageID != "old" {
		t.Fatal(hits)
	}
	if hits := find(a.ID, 1); len(hits) != 1 || !strings.Contains(hits[0].Excerpt, "BuILD 甲乙丙") || !strings.HasPrefix(hits[0].Excerpt, "…") || !strings.HasSuffix(hits[0].Excerpt, "…") {
		t.Fatal(hits)
	}
	if hits := find("", 1); len(hits) != 1 || hits[0].RoomID != b.ID {
		t.Fatal(hits)
	}
	if _, err := s.Search(t.Context(), "", "", 0); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty query", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Search(ctx, "", "build", 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	sub, cancelSub := s.SubscribeView(b.ID)
	defer cancelSub()
	<-sub
	if err := s.ShowMessage(b.ID, "main", "old"); !errors.Is(err, ErrInvalid) {
		t.Fatal("wrong room", err)
	}
	if err := s.ShowMessage(a.ID, "side", "old"); err != nil {
		t.Fatal(err)
	}
	event := <-sub
	if event.Type != "open_room" || event.RoomID != a.ID || event.MessageID != "old" || event.View != "side" || event.Message != nil {
		t.Fatal(event)
	}
}
