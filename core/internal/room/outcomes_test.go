package room

import (
	"errors"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
)

func TestOutcomesFilterAndGroupNestedWork(t *testing.T) {
	s := NewService("", nil)
	a := s.CreateRoom("work", []model.Member{{Alias: "a"}}, "")
	b := s.CreateRoom("other", []model.Member{{Alias: "b"}}, "")
	now := time.Now()
	add := func(id, root, room string, status model.RunStatus, age time.Duration) *model.Run {
		done := now.Add(-age)
		r := &model.Run{RunSummary: model.RunSummary{ID: id, RootID: root, RoomID: room, Status: status}, Result: "a result", Goal: "not a result", FinishedAt: &done}
		s.runs[id] = r
		return r
	}
	add("older", "older", a.ID, model.RunDone, time.Hour)
	add("current", "current", b.ID, model.RunDone, 0)
	add("recent", "recent", b.ID, model.RunDone, time.Second)
	root := add("joined", "joined", a.ID, model.RunDone, 2*time.Second)
	root.MemberID = a.Members[0].ID
	root.Result = strings.Repeat("席", 800)
	root.Jobs = []model.TerminalJob{{Title: "private", Status: "error"}, {Status: "declined"}}
	add("a", "joined", a.ID, model.RunError, 3*time.Second)
	add("grandchild", "joined", a.ID, model.RunDone, 3*time.Second)
	add("outside", "outside", a.ID, model.RunRunning, 0)
	add("unjoined", "outside", a.ID, model.RunError, 0)
	rows, err := s.Outcomes("", false, 2)
	if err != nil || len(rows) != 2 || rows[0].ID != "current" || rows[1].ID != "recent" {
		t.Fatal(rows, err)
	}
	rows, err = s.Outcomes(a.ID, true, 1)
	if err != nil || len(rows) != 1 || rows[0].ID != "joined" || rows[0].Failures != 2 || rows[0].Declined != 1 || rows[0].Tasks != 2 || rows[0].Jobs != 2 {
		t.Fatal(rows, err)
	}
	if rows[0].MemberID == "" || rows[0].MemberID != root.MemberID {
		t.Fatal("outcome lost its author", rows[0].MemberID)
	}
	if n := len([]rune(rows[0].Preview)); n < 300 || n > 361 {
		t.Fatal("unbounded preview", n)
	}
	if _, err = s.Outcomes("", false, 101); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err = s.Outcomes("missing", false, 10); !errors.Is(err, ErrRoomNotFound) {
		t.Fatal(err)
	}
}

func TestOutcomeRepairsRequireEvidenceAndHandleSubsequentAttempts(t *testing.T) {
	s := NewService("", nil)
	room := s.CreateRoom("first", []model.Member{{Alias: "One"}}, "")
	add := func(id, parent string, status model.RunStatus) *model.Run {
		r := &model.Run{RunSummary: model.RunSummary{ID: id, RootID: id, ParentID: parent, RoomID: room.ID, Status: status}, CreatedAt: time.Now()}
		s.runs[id] = r
		if parent != "" {
			p := s.runs[parent]
			r.RootID = p.RootID
			p.Children = append(p.Children, id)
		}
		return r
	}
	root := add("root", "", model.RunDone)
	first := add("first", root.ID, model.RunError)
	second := add("second", root.ID, model.RunError)
	unrelated := add("another", "", model.RunDone)
	check := func(failed, pending, repaired int) {
		t.Helper()
		rows, err := s.Outcomes(room.ID, false, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range rows {
			if o.ID == root.ID {
				snapshot, err := s.GetRun(root.ID)
				if err != nil || snapshot.Resolution != o.Resolution || snapshot.Failures != o.Failures {
					t.Fatal("task detail and activity disagree", snapshot.Resolution, snapshot.Failures, o, err)
				}
				if o.Failures != failed || o.Recovering != pending || o.Recovered != repaired {
					t.Fatalf("expected %d/%d/%d, got %+v", failed, pending, repaired, o)
				}
				if failed == 0 && pending == 0 && o.Resolution != "recovered" {
					t.Fatal(o)
				}
				if failed > 0 && o.Resolution != "" {
					t.Fatal("premature recovery", o)
				}
				return
			}
		}
		t.Fatal("lost original outcome")
	}
	first.ReplacedBy = unrelated.ID
	check(2, 0, 0)
	fix := add("repair", "", model.RunRunning)
	child := add("next", fix.ID, model.RunRunning)
	child.RetryOf, first.ReplacedBy = first.ID, child.ID
	check(1, 1, 0)
	child.Status = model.RunCancelled
	check(2, 0, 0)
	child.Status = model.RunError
	last := add("last", fix.ID, model.RunDone)
	last.RetryOf, child.ReplacedBy = child.ID, last.ID
	check(1, 0, 1)
	last.Jobs = []model.TerminalJob{{Status: "error", ExitCode: 1}}
	check(2, 0, 0)
	last.Jobs = nil
	final := add("final", fix.ID, model.RunDone)
	final.RetryOf, second.ReplacedBy = second.ID, final.ID
	fix.Status = model.RunDone
	check(0, 0, 2)
	// Defensive read of an invalid, circular pair of receipts.
	last.ReplacedBy, child.RetryOf, last.Status = child.ID, last.ID, model.RunError
	check(1, 0, 1)
}

func TestResumeDoesNotHideUnresolvedJobsOrUnrelatedWork(t *testing.T) {
	s := NewService("", nil)
	old := &model.Run{RunSummary: model.RunSummary{ID: "old", RootID: "old", RoomID: "room", Status: model.RunInterrupted}}
	next := &model.Run{RunSummary: model.RunSummary{ID: "next", RootID: "next", RoomID: "elsewhere", Status: model.RunDone}, ResumedFrom: old.ID}
	s.runs[old.ID], s.runs[next.ID] = old, next
	if s.repairsLocked().resolution(old) != "" {
		t.Fatal("other chat")
	}
	next.RoomID = old.RoomID
	if s.repairsLocked().resolution(old) != "recovered" {
		t.Fatal("same run explicitly resumed")
	}
	old.Jobs = []model.TerminalJob{{Status: "interrupted", ExitCode: -1}}
	if s.repairsLocked().resolution(old) != "" {
		t.Fatal("interrupted command still needs inspection")
	}
}
