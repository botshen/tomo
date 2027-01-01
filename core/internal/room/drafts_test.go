package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"tomo.dev/core/internal/model"
)

func TestDelegatedGitCopyRequiresFreshUserConsent(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "core.hooksPath=" + os.DevNull, "-c", "user.name=LocalTest", "-c", "user.email=tomo@example.invalid"}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "--quiet", "--template=")
	git("commit", "--allow-empty", "-qm", "fixture")
	state := t.TempDir()
	calls := make(controlled, 16)
	s := NewService(state, calls)
	rm := s.CreateRoom("code", []model.Member{{Alias: "Lead", Engine: model.EngineCodex}, {Alias: "B", Engine: model.EnginePi}}, dir)
	plan := model.Plan{Tasks: []model.Assignment{{Member: "Lead", Prompt: "implement", Draft: true}}}
	if _, err := s.Delegate(t.Context(), rm.ID, "", "draft", plan, false); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	rm, err := s.SetCopyAccess(t.Context(), rm.ID, true)
	if err != nil || rm.CopyGrant == "" {
		t.Fatal(err)
	}
	plan.Tasks[0].Member = "B"
	if _, err := s.Delegate(t.Context(), rm.ID, "", "draft", plan, false); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	plan.Tasks[0].Member = "Lead"
	data, _ := json.Marshal(plan)
	lead := sendLead(t, s, rm, calls)
	if !lead.Team.CanDraft {
		t.Fatal("missing tool instructions")
	}
	updates, unsubscribe := s.Subscribe("*")
	defer unsubscribe()
	if _, err := lead.Team.Invoke("tomo_delegate", data); err != nil {
		t.Fatal(err)
	}
	writer := calls.next(t)
	child := writer.Room
	seen := false
	for len(updates) > 0 {
		update := <-updates
		if update.Room == nil || update.Room.ID != child.ID {
			continue
		}
		seen = true
		if update.Room.WorkDir != child.WorkDir || update.Room.CopyBase != child.CopyBase {
			t.Fatal("copy exposed the source directory in a sidebar update")
		}
	}
	if !seen {
		t.Fatal("missing child update")
	}
	if !child.CopyReady || !child.Delegated || child.WorkDir == dir || writer.Team.CanTerminal || writer.Team.CanDraft || !writer.WritableCopy {
		t.Fatal("incorrect scope")
	}
	if _, err := writer.Team.Invoke("tomo_delegate", data); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := s.UpdateRoom(child.ID, nil, nil, nil, &dir, nil); !errors.Is(err, ErrDenied) {
		t.Fatal("workspace override", err)
	}
	if err := os.WriteFile(filepath.Join(child.WorkDir, "answer.txt"), []byte("abc\n"), 0600); err != nil {
		t.Fatal(err)
	}
	writer.answer("wrote answer")
	lead.answer("delegated")
	done := calls.next(t)
	if !strings.Contains(done.Prompt, "await human review") {
		t.Fatal(done.Prompt)
	}
	done.answer("review")
	awaitRun(t, s, lead.Team.RunID, false)
	if _, err := os.Stat(filepath.Join(dir, "answer.txt")); !os.IsNotExist(err) {
		t.Fatal("source modified")
	}
	// Release the original service before reopening its state, and finish
	// background state writes before the test removes the directory.
	s.Shutdown(context.Background())
	restored := NewService(state, calls)
	defer restored.Shutdown(context.Background())
	if parent, _ := restored.GetRoom(rm.ID); parent.CopyGrant != "" {
		t.Fatal("grant survived restart")
	}
	diff, err := restored.Changes(t.Context(), child.ID, true)
	if err != nil || !strings.Contains(diff.Patch, "+abc") {
		t.Fatal(err, diff)
	}
	reader := sendLead(t, restored, child, calls)
	if reader.WritableCopy || !reader.Room.Delegated {
		t.Fatal("write after restart")
	}
	reader.answer("read")
	awaitRun(t, restored, reader.Team.RunID, false)
	if _, err := restored.SetCopyAccess(t.Context(), rm.ID, true); err != nil {
		t.Fatal(err)
	}
	git("commit", "--allow-empty", "-qm", "next")
	batch, err := restored.Delegate(t.Context(), rm.ID, "", "new", plan, false)
	if err != nil {
		t.Fatal(err)
	}
	failed := awaitRun(t, restored, batch.Tasks[0].RunID, false)
	if failed.Status != model.RunError || len(calls) != 0 {
		t.Fatal("stale HEAD should fail without invoking a provider", failed)
	}
}

func TestSeveralDelegationsShareCopyLimitAndJoinOnce(t *testing.T) {
	calls := make(controlled, 16)
	s := NewService(t.TempDir(), calls)
	rm := s.CreateRoom("multi-batch", []model.Member{{Alias: "Lead", Engine: model.EngineCodex}}, t.TempDir())
	// An invalid pinned revision makes each checkout fail before the model.
	// Failed or already completed workers still count towards this root's cap.
	rm.CopyGrant = strings.Repeat("a", 40)
	s.rooms[rm.ID] = rm
	lead := sendLead(t, s, rm, calls)
	sendBatch := func(title string, n int) error {
		var plan model.Plan
		for i := 0; i < n; i++ {
			plan.Tasks = append(plan.Tasks, model.Assignment{Member: "Lead", Prompt: title, Draft: true})
		}
		data, _ := json.Marshal(plan)
		_, err := lead.Team.Invoke("tomo_delegate", data)
		return err
	}
	if err := sendBatch("first", 2); err != nil {
		t.Fatal(err)
	}
	if err := sendBatch("first", 2); err != nil {
		t.Fatal(err)
	}
	if err := sendBatch("extra", 3); !errors.Is(err, ErrLimit) {
		t.Fatal("fifth copy accepted", err)
	}
	if len(s.ListRooms(rm.ID)) != 2 {
		t.Fatal("repeated or rejected batch created extra workers")
	}
	if err := sendBatch("second", 2); err != nil {
		t.Fatal(err)
	}
	if err := sendBatch("third", 1); !errors.Is(err, ErrLimit) {
		t.Fatal("fifth copy accepted after second batch", err)
	}
	lead.answer("waiting")
	joined := calls.next(t)
	if joined.Team.RunID != lead.Team.RunID {
		t.Fatal("ran a worker in the source folder")
	}
	joined.answer("review failures")
	root := awaitRun(t, s, lead.Team.RunID, false)
	if len(root.Children) != 4 || root.Used != 4 || root.Step != 2 || root.Result != "review failures" || len(calls) != 0 {
		t.Fatal("bad join", root)
	}
}
