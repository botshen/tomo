package room

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
)

// Root fans out to A and B. A starts another A, deliberately using
// the same profile twice so a question has to select the right run.
func crossBranch(t *testing.T, budget int) (*Service, controlled, string, invocation, invocation, invocation) {
	t.Helper()
	s, calls, root, a, b := pair(t, budget)
	if _, err := a.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","title":"private assignment","prompt":"private goal"}]}`)); err != nil {
		t.Fatal(err)
	}
	nested := calls.next(t)
	return s, calls, root, a, b, nested
}

func TestPeerAcrossBranchesSurvivesCheckpointAndKeepsScope(t *testing.T) {
	s, calls, root, a, b, inner := crossBranch(t, 4)
	if _, err := relay(b, "A", "ambiguous", true); !errors.Is(err, ErrInvalid) {
		t.Fatal("ambiguous recipient", err)
	}
	if _, err := b.Team.Invoke("tomo_tasks", []byte(`{"action":"inspect","run_id":"`+inner.Team.RunID+`"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal("inspection leaked across branches", err)
	}
	if _, err := b.Team.Invoke("tomo_send", []byte(`{"to":"`+inner.Team.RunID+`","steer":true,"message":"change goal"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal("steered unrelated work", err)
	}
	list, err := b.Team.Invoke("tomo_tasks", []byte(`{"action":"list"}`))
	if err != nil || strings.Contains(list, "private") || strings.Contains(list, inner.Room.ID) {
		t.Fatal(list, err)
	}
	var tree struct {
		Tasks []struct {
			ID     string `json:"run_id"`
			Parent string `json:"parent_id"`
			Ask    bool   `json:"can_ask"`
			Send   bool   `json:"can_send"`
			Manage bool   `json:"can_manage"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(list), &tree); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, task := range tree.Tasks {
		if task.ID == inner.Team.RunID && task.Parent == a.Team.RunID && task.Ask && !task.Manage {
			found = true
		}
		if task.ID == root && task.Ask {
			t.Fatal("cannot wait on a caller")
		}
	}
	if !found {
		t.Fatal("missing nested recipient", list)
	}
	if _, err := inner.Team.Invoke("tomo_ask_user", []byte(`{"question":"which code?"}`)); err != nil {
		t.Fatal(err)
	}
	inner.answer("")
	q := awaitRun(t, s, inner.Team.RunID, true)
	a.answer("delegated")
	waitUntilRun(t, s, a.Team.RunID, func(r model.Run) bool { return r.Status == model.RunChildren })
	if _, err := relay(b, q.ID, "send the code only", true); err != nil {
		t.Fatal(err)
	}
	b.answer("waiting")
	w := waitUntilRun(t, s, b.Team.RunID, func(r model.Run) bool { return r.Status == model.RunBlocked })
	if strings.Contains(w.PeerLabel, "private") {
		t.Fatal("title exposed via wait label")
	}
	s = restartAfterCheckpoint(s, calls)
	if len(s.Runs("", root, true)) != 4 {
		t.Fatal("lost a cross-branch wait")
	}
	if _, _, err := s.Reply(t.Context(), q.ID, q.Step, "code is 29, unrelated secret"); err != nil {
		t.Fatal(err)
	}
	reply := calls.next(t)
	last, err := reply.Team.Invoke("tomo_tasks", []byte(`{"action":"list"}`))
	if err != nil || json.Unmarshal([]byte(last), &tree) != nil {
		t.Fatal("list at last credit", err)
	}
	for _, task := range tree.Tasks {
		if task.Ask || task.Send != (task.ID == w.ID) {
			t.Fatal("last credit should cover just the answer", task)
		}
	}
	if !strings.Contains(reply.Prompt, w.ID) || !strings.Contains(reply.Prompt, "send the code only") {
		t.Fatal(reply.Prompt)
	}
	if _, err := relay(reply, w.ID, "code 29", false); err != nil {
		t.Fatal(err)
	}
	next := calls.next(t)
	if next.Team.RunID != w.ID || strings.Count(next.Prompt, "code 29") != 1 || strings.Contains(next.Prompt, "unrelated secret") {
		t.Fatal(next.Prompt)
	}
	next.answer("B concluded")
	reply.answer("A private result")
	finishA := calls.next(t)
	if finishA.Team.RunID != a.Team.RunID || !strings.Contains(finishA.Prompt, "A private result") {
		t.Fatal(finishA.Prompt)
	}
	finishA.answer("A concluded")
	join := calls.next(t)
	if join.Team.RunID != root || !strings.Contains(join.Prompt, "B concluded") || !strings.Contains(join.Prompt, "A concluded") || strings.Contains(join.Prompt, "A private result") {
		t.Fatal(join.Prompt)
	}
	join.answer("joined once")
	if done := awaitRun(t, s, root, false); done.Used != 4 || done.Step != 1 || len(calls) != 0 {
		t.Fatal(done)
	}
}

func TestCrossBranchWaitChecksImplicitJoinsAndMissingReply(t *testing.T) {
	s, calls, root, a, b, inner := crossBranch(t, 8)
	if _, err := a.Team.Invoke("tomo_tasks", []byte(`{"action":"continuation","auto_resume":false}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := relay(b, a.Team.RunID, "ask A", true); err != nil {
		t.Fatal(err)
	}
	if _, err := relay(inner, b.Team.RunID, "would cycle B -> A -> nested -> B", true); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	b.answer("waiting")
	waitUntilRun(t, s, b.Team.RunID, func(r model.Run) bool { return r.Status == model.RunBlocked })
	a.answer("delegate")
	inner.answer("value")
	next := calls.next(t)
	if next.Team.RunID != a.Team.RunID || !strings.Contains(next.Prompt, "ask A") {
		t.Fatal(next.Prompt)
	}
	next.answer("no private report to B")
	back := calls.next(t)
	if back.Team.RunID != b.Team.RunID || strings.Contains(back.Prompt, "private report") || !strings.Contains(back.Prompt, "没有单独回复") {
		t.Fatal(back.Prompt)
	}
	back.answer("done")
	calls.next(t).answer("joined")
	awaitRun(t, s, root, false)
}

func TestStoppedNestedPeerWakesOtherBranchExactlyOnce(t *testing.T) {
	s, calls, root, a, b, inner := crossBranch(t, 8)
	if _, err := relay(b, inner.Team.RunID, "waiting across branches", true); err != nil {
		t.Fatal(err)
	}
	b.answer("waiting")
	waitUntilRun(t, s, b.Team.RunID, func(r model.Run) bool { return r.Status == model.RunBlocked })
	a.answer("delegate")
	if _, err := s.Stop(inner.Team.RunID); err != nil {
		t.Fatal(err)
	}
	one, two := calls.next(t), calls.next(t)
	if one.Team.RunID != b.Team.RunID {
		one, two = two, one
	}
	if one.Team.RunID != b.Team.RunID || two.Team.RunID != a.Team.RunID || strings.Count(one.Prompt, "没有单独回复") != 1 {
		t.Fatal(one.Prompt, two.Prompt)
	}
	one.answer("B done")
	two.answer("A done")
	calls.next(t).answer("done")
	awaitRun(t, s, root, false)
	if len(calls) != 0 {
		t.Fatal("unexpected wakeup")
	}
}
