package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
)

func TestViewEventsSnapshotAndIncrementalUpdates(t *testing.T) {
	svc := room.NewService("", nil)
	a := svc.CreateRoom("A", nil, "")
	b := svc.CreateRoom("B", nil, "")
	svc.PostCrossAgentMessage(a.ID, "member", "before")
	srv := httptest.NewServer(New(svc, nil, nil))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events?room="+a.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal("wrong event stream type")
	}
	scanner := bufio.NewScanner(res.Body)
	next := func() model.StreamEvent {
		t.Helper()
		for scanner.Scan() {
			if line, ok := strings.CutPrefix(scanner.Text(), "data: "); ok {
				var ev model.StreamEvent
				if err := json.Unmarshal([]byte(line), &ev); err != nil {
					t.Fatal(err)
				}
				return ev
			}
		}
		t.Fatalf("stream ended: %v", scanner.Err())
		return model.StreamEvent{}
	}
	snap := next()
	if snap.Type != "snapshot" || len(snap.Rooms) != 2 || len(snap.Messages) == 0 || snap.Messages[len(snap.Messages)-1].Content != "before" {
		t.Fatal("invalid snapshot")
	}
	svc.PostCrossAgentMessage(b.ID, "member", "background")
	svc.PostCrossAgentMessage(a.ID, "member", "after")
	if ev := next(); ev.Type != "room_updated" || ev.RoomID != b.ID || ev.Message != nil {
		t.Fatal("unexpected background event")
	}
	if ev := next(); ev.Type != "message_upsert" || ev.RoomID != a.ID || ev.Message.Content != "after" || len(ev.Messages) > 0 {
		t.Fatal("missing message upsert")
	}
	if ev := next(); ev.Type != "room_updated" || ev.RoomID != a.ID {
		t.Fatal("missing sidebar update")
	}
}
