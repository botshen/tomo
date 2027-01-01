package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
)

func TestRunHistoryMatchesFullStatusWithoutDetails(t *testing.T) {
	s := NewService("", nil)
	here := s.CreateRoom("one", []model.Member{{Alias: "A"}}, "")
	other := s.CreateRoom("two", []model.Member{{Alias: "B"}}, "")
	add := func(id, rootID, roomID string, status model.RunStatus) *model.Run {
		r := &model.Run{
			RunSummary: model.RunSummary{ID: id, RootID: rootID, RoomID: roomID, Alias: "A", Status: status, Title: "Review"},
			CreatedAt:  time.Unix(100, 0), Goal: "full request", Result: "long answer", ProjectDir: "private path",
			Events: []model.Activity{{Kind: "checkpoint", Detail: "work details"}},
		}
		s.runs[id] = r
		return r
	}
	add("a", "a", here.ID, model.RunDone).Children = []string{"child"}
	add("child", "a", other.ID, model.RunError)
	add("b", "b", here.ID, model.RunRunning).CreatedAt = time.Unix(101, 0)
	add("c", "c", here.ID, model.RunDone)
	rows, err := s.RunHistory(here.ID)
	details := s.Runs(here.ID, "", false)
	if err != nil || len(rows) != 3 || len(rows) != len(details) || rows[0].ID != "b" || rows[1].ID != "a" || rows[1].Failures != 1 {
		t.Fatalf("unexpected history: %+v, %v", rows, err)
	}
	for i, row := range rows {
		r := details[i]
		if row.ID != r.ID || row.RootID != r.RootID || row.CreatedAt != r.CreatedAt || row.Status != r.Status ||
			row.Alias != r.Alias || row.Title != r.Title || row.Resolution != r.Resolution || row.Failures != r.Failures {
			t.Fatalf("task summary differs from its details: %+v", row)
		}
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"goal", "result", "project_dir", "events", "children", "jobs", "evidence"} {
		if bytes.Contains(data, []byte(`"`+field+`":`)) {
			t.Errorf("history should not include %s", field)
		}
	}
	if _, err = s.RunHistory("missing"); !errors.Is(err, ErrRoomNotFound) {
		t.Fatal("missing room:", err)
	}
}

// Each completed run contains a 4 KiB result and eight public milestones.
// Both views use the same runs and include JSON serialization.
func BenchmarkRunHistory(b *testing.B) {
	s := NewService("", nil)
	rm := s.CreateRoom("room", []model.Member{{Alias: "A"}}, "")
	for i := 0; i < 800; i++ {
		id := fmt.Sprintf("run_%012d", i)
		at := time.Unix(int64(i), 0).UTC()
		r := &model.Run{
			RunSummary: model.RunSummary{ID: id, RootID: id, RoomID: rm.ID, MemberID: rm.Members[0].ID,
				Alias: "A", Status: model.RunDone, Title: "项目状态复核"},
			CreatedAt: at, UpdatedAt: at, FinishedAt: &at, Goal: "检查测试是否通过", Result: strings.Repeat("x", 4096),
		}
		for j := 0; j < 8; j++ {
			r.Events = append(r.Events, model.Activity{Kind: "working", Alias: r.Alias, Step: j + 1, At: at})
		}
		s.runs[id] = r
	}
	for _, view := range []string{"full", "history"} {
		b.Run(view, func(b *testing.B) {
			b.ReportAllocs()
			var size int
			for i := 0; i < b.N; i++ {
				var rows any
				if view == "full" {
					rows = s.Runs(rm.ID, "", false)
				} else {
					rows, _ = s.RunHistory(rm.ID)
				}
				body, err := json.Marshal(map[string]any{"runs": rows})
				if err != nil {
					b.Fatal(err)
				}
				size = len(body)
			}
			b.ReportMetric(float64(size), "JSON-bytes/op")
		})
	}
}
