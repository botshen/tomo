package room

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

func TestRetryPolicyAcrossProviders(t *testing.T) {
	for _, engine := range []model.EngineKind{model.EngineOpenAI, model.EngineOllama, model.EngineClaude, model.EnginePi, model.EngineCodex, model.EngineAntigravity, model.EngineACP} {
		t.Run(string(engine), func(t *testing.T) {
			for _, issue := range []string{"auth", "permission", "model", "capacity", "limit", "unknown", "provider", "missing"} {
				if retryPolicy(engine, runtime.Failure{BeforeWork: true, Issue: issue}, 0) != 0 {
					t.Fatal("must not automatically retry", issue)
				}
			}
			f := runtime.Failure{BeforeWork: true, Issue: "catalog"}
			one, two := retryPolicy(engine, f, 0), retryPolicy(engine, f, 1)
			if one < time.Second || retryPolicy(engine, f, 2) != 0 {
				t.Fatal("unbounded retry", one, two)
			}
			if engine == model.EngineACP || engine == model.EngineAntigravity {
				if one < 6*time.Second || two != 0 || retryPolicy(engine, runtime.Failure{Issue: "transport"}, 0) != 0 {
					t.Fatal("unsafe prompt replay", one, two)
				}
			} else if two <= one {
				t.Fatal("no backoff", one, two)
			}
			f.RetryAfter = 15 * time.Second
			if retryPolicy(engine, f, 0) < f.RetryAfter {
				t.Fatal("ignored retry-after")
			}
			f.RetryAfter = time.Minute
			if retryPolicy(engine, f, 0) != 0 {
				t.Fatal("scheduled before retry-after")
			}
		})
	}
}

func waitRetry(t *testing.T, s *Service, id string) model.Run {
	t.Helper()
	return waitUntilRun(t, s, id, func(r model.Run) bool { return r.Status == model.RunQueued && r.Recoveries > 0 })
}

func TestDirectReconnectKeepsInputAndCancelsOldCapability(t *testing.T) {
	s, rm, calls := setupTeam(t)
	s.slots = make(chan struct{}, 1)
	first := sendLead(t, s, rm, calls)
	id := first.Team.RunID
	first.finish <- runtime.SetupError(io.EOF)
	waiting := waitRetry(t, s, id)
	if waiting.Issue != "" || waiting.Used != 1 || waiting.Step != 1 || len(s.slots) != 0 {
		t.Fatal("bad wait", waiting)
	}
	if _, err := s.AgentTool(first.Team.Grant, "tomo_checkpoint", []byte(`{"summary":"late"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, _, err := s.Submit(t.Context(), rm.ID, "补充目标", "Lead", "steer", id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Submit(t.Context(), rm.ID, "independent", "B", "steer", ""); err != nil {
		t.Fatal(err)
	}
	b := calls.next(t)
	if b.Member.Alias != "B" {
		t.Fatal("slot was not released")
	}
	b.answer("independent result")
	second := calls.next(t)
	if second.Team.RunID != id || second.Team.Grant == first.Team.Grant || strings.Count(second.Prompt, "补充目标") != 1 ||
		strings.Count(second.Prompt, "目标 31") != 1 || strings.Contains(second.Prompt, "independent") {
		t.Fatal("wrong request", second.Prompt)
	}
	first.emit(runtime.Chunk{TextDelta: "stale", ExternalAction: true})
	if _, err := first.Team.Invoke("tomo_checkpoint", []byte(`{"summary":"late"}`)); !errors.Is(err, ErrFinished) {
		t.Fatal("late tool ran", err)
	}
	second.answer("resumed")
	r := awaitRun(t, s, id, false)
	if r.Status != model.RunDone || r.Recoveries != 1 || r.Step != 1 || r.Result != "resumed" || r.ExternalAction || r.Checkpoint != nil || r.MessageID != waiting.MessageID {
		t.Fatal("stale attempt changed result", r)
	}
	msgs, _ := s.ListMessages(rm.ID)
	count := 0
	for _, m := range msgs {
		if m.AuthorKind == "bot" && m.RunID == id {
			count++
			if m.Status != model.StatusDone || m.Error != "" || m.Content != "resumed" {
				t.Fatal("stale UI", m)
			}
		}
	}
	if msgs[len(msgs)-1].ID != waiting.MessageID {
		t.Fatal("reply appears before its correction")
	}
	if count != 1 {
		t.Fatal("expected one reply", count)
	}
}

func TestStopWhileReconnecting(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	id := lead.Team.RunID
	lead.finish <- runtime.SetupError(io.ErrUnexpectedEOF)
	waitRetry(t, s, id)
	if _, err := s.Stop(id); err != nil {
		t.Fatal(err)
	}
	s.workers.Wait()
	if r := awaitRun(t, s, id, false); r.Status != model.RunCancelled || len(calls) != 0 || len(s.slots) != 0 {
		t.Fatal(r)
	}
}

func TestPeerQuestionDoesNotRetriggerFailedSetup(t *testing.T) {
	for _, tc := range []struct{ reason, issue string }{{"ACP error -32602: Unknown model ID: bogus", "model"}, {"API 403", "permission"}, {"API 401", "auth"}, {"API 429", "capacity"}} {
		t.Run(tc.issue, func(t *testing.T) {
			s, calls, root, a, b := pair(t, 8)
			if _, err := relay(a, "B", "private question", true); err != nil {
				t.Fatal(err)
			}
			a.answer("")
			b.finish <- runtime.SetupError(errors.New(tc.reason + " SECRET"))
			next := calls.next(t)
			if next.Team.RunID != a.Team.RunID || !strings.Contains(next.Prompt, "没有单独回复") || strings.Contains(next.Prompt, "SECRET") {
				t.Fatal("unexpected second call", next.Prompt)
			}
			next.answer("A-result")
			joined := calls.next(t)
			if joined.Team.RunID != root || !strings.Contains(joined.Prompt, "已返回：A") || !strings.Contains(joined.Prompt, "未返回：B") ||
				!strings.Contains(joined.Prompt, runtime.IssueText(tc.issue)) || strings.Contains(joined.Prompt, "SECRET") || strings.Contains(joined.Prompt, "已送达的同伴答复") {
				t.Fatal(joined.Prompt)
			}
			if _, err := joined.Team.Invoke("tomo_retry", []byte(`{"run_id":"`+b.Team.RunID+`"}`)); !errors.Is(err, ErrDenied) {
				t.Fatal("same provider immediately retried", err)
			}
			if _, err := joined.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"B","read_only":true,"prompt":"try again"}]}`)); !errors.Is(err, ErrDenied) {
				t.Fatal("new delegation bypassed the failure limit", err)
			}
			joined.answer("partial")
			r := awaitRun(t, s, root, false)
			if r.Failures != 1 || len(calls) != 0 || len(r.Children) != 2 {
				t.Fatal(r)
			}
			f, _ := s.GetRun(b.Team.RunID)
			if f.Issue != tc.issue || f.Recoveries != 0 || f.Step != 1 || f.Status != model.RunError {
				t.Fatal(f)
			}
			msgs, _ := s.ListMessages(b.Room.ID)
			for _, m := range msgs {
				if m.PeerQuestion && m.Delivery != "cancelled" {
					t.Fatal("undelivered note", m.Delivery)
				}
			}
		})
	}
}

func TestPeerExchangeAcrossReconnectAndHistory(t *testing.T) {
	s, calls, root, a, b := pair(t, 8)
	if _, err := relay(a, "B", "question-42", true); err != nil {
		t.Fatal(err)
	}
	a.answer("")
	b.finish <- runtime.SetupError(errors.New("model catalog unavailable"))
	waitRetry(t, s, b.Team.RunID)
	reconnected := calls.next(t)
	if reconnected.Team.RunID != b.Team.RunID || strings.Count(reconnected.Prompt, "question-42") != 1 {
		t.Fatal("lost question", reconnected.Prompt)
	}
	if _, err := relay(reconnected, "A", "answer-42", false); err != nil {
		t.Fatal(err)
	}
	reconnected.answer("B-result")
	resumed := calls.next(t)
	if resumed.Team.RunID != a.Team.RunID || strings.Count(resumed.Prompt, "answer-42") != 1 {
		t.Fatal(resumed.Prompt)
	}
	resumed.answer("A-result")
	joined := calls.next(t)
	if joined.Team.RunID != root || !strings.Contains(joined.Prompt, "收到 2/2") || !strings.Contains(joined.Prompt, "B → A") ||
		strings.Count(joined.Prompt, "B-result") != 1 || strings.Contains(joined.Prompt, "question-42") {
		t.Fatal(joined.Prompt)
	}
	joined.answer("joined")
	final := awaitRun(t, s, root, false)
	if final.Failures != 0 || final.Used != 4 || len(calls) != 0 {
		t.Fatal(final)
	}
	restored := restartAfterCheckpoint(s, calls)
	if _, _, err := restored.SendMessage(t.Context(), final.RoomID, "receipt", final.MemberID); err != nil {
		t.Fatal(err)
	}
	lead := calls.next(t)
	raw, err := lead.Team.Invoke("tomo_tasks", []byte(`{"action":"results"}`))
	var out struct{ Participation []participation }
	if err != nil || json.Unmarshal([]byte(raw), &out) != nil || len(out.Participation) != 2 ||
		!out.Participation[0].Returned || !out.Participation[1].Returned || out.Participation[1].Recoveries != 1 ||
		len(out.Participation[0].RepliesFrom) != 1 || out.Participation[0].RepliesFrom[0] != "B" {
		t.Fatal("history lost attribution", err, raw)
	}
	lead.answer("ok")
	awaitRun(t, restored, lead.Team.RunID, false)
}

func TestRejectedPeerReplyIsNotCountedAsDiscussion(t *testing.T) {
	s, calls, root, a, b := pair(t, 8)
	if _, err := relay(a, "B", "question", true); err != nil {
		t.Fatal(err)
	}
	a.answer("")
	b.answer("initial")
	question := calls.next(t)
	if question.Team.RunID != b.Team.RunID {
		t.Fatal("expected B to receive the question")
	}
	if _, err := relay(question, "A", "outgoing", false); err != nil {
		t.Fatal(err)
	}
	question.answer("B-result")
	resumed := calls.next(t)
	if resumed.Team.RunID != a.Team.RunID || !strings.Contains(resumed.Prompt, "outgoing") {
		t.Fatal("reply missing from attempted prompt")
	}
	resumed.finish <- runtime.SetupError(errors.New("invalid api key"))
	joined := calls.next(t)
	if joined.Team.RunID != root || !strings.Contains(joined.Prompt, "收到 1/2") || strings.Contains(joined.Prompt, "B → A") {
		t.Fatal(joined.Prompt)
	}
	joined.answer("partial")
	awaitRun(t, s, root, false)
}

func TestNoReplayOfAcceptedOrPartialTurn(t *testing.T) {
	for _, kind := range []string{"writable", "output", "action", "checkpoint"} {
		t.Run(kind, func(t *testing.T) {
			s, rm, calls := setupTeam(t)
			lead := sendLead(t, s, rm, calls)
			issue := runtime.SetupError(io.EOF)
			switch kind {
			case "writable":
				issue = io.EOF
			case "output":
				lead.emit(runtime.Chunk{TextDelta: "partial"})
			case "action":
				lead.emit(runtime.Chunk{ExternalAction: true})
			case "checkpoint":
				if _, err := lead.Team.Invoke("tomo_checkpoint", []byte(`{"summary":"progress"}`)); err != nil {
					t.Fatal(err)
				}
			}
			lead.finish <- issue
			if r := awaitRun(t, s, lead.Team.RunID, false); r.Recoveries != 0 || r.Status != model.RunError || len(calls) != 0 {
				t.Fatal(r)
			}
		})
	}
}

func TestCallerCanReplaceOnlyTheFailedMemberOnce(t *testing.T) {
	for _, recoverOK := range []bool{true, false} {
		s, calls, root, a, b := pair(t, 8)
		a.answer("successful-check")
		b.finish <- runtime.SetupError(errors.New("unknown model ID: gone"))
		caller := calls.next(t)
		if _, err := caller.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"B","prompt":"try harder"}]}`)); !errors.Is(err, ErrDenied) {
			t.Fatal("bypassed failed model limit", err)
		}
		data := []byte(`{"run_id":"` + b.Team.RunID + `","member":"A"}`)
		if _, err := caller.Team.Invoke("tomo_retry", data); err != nil {
			t.Fatal(err)
		}
		caller.answer("")
		repair := calls.next(t)
		if repair.Member.Alias != "A" || repair.Team.CanTerminal || repair.Room.SharedTools || !strings.Contains(repair.Prompt, "help A") {
			t.Fatal(repair.Prompt)
		}
		if recoverOK {
			repair.answer("replacement-result")
		} else {
			repair.finish <- errors.New("connection reset")
		}
		done := calls.next(t)
		if done.Team.RunID != root || !strings.Contains(done.Prompt, "successful-check") ||
			strings.Contains(done.Prompt, "replacement-result") != recoverOK {
			t.Fatal(done.Prompt)
		}
		if _, err := done.Team.Invoke("tomo_retry", []byte(`{"run_id":"`+repair.Team.RunID+`","member":"B"}`)); !errors.Is(err, ErrDenied) {
			t.Fatal("second repair in same wave", err)
		}
		done.answer("report")
		r := awaitRun(t, s, root, false)
		s.mu.RLock()
		history := s.resultsLocked(r.Children)
		s.mu.RUnlock()
		if !strings.Contains(history, "A（接手 B）") || strings.Contains(history, "/3 份结果") || strings.Contains(history, "收到 2/2") != recoverOK {
			t.Fatal("incorrect accounting after reassignment", history)
		}
		if r.Used != 3 || len(r.Children) != 3 || len(calls) != 0 || r.Status != model.RunDone || (r.Failures == 0) != recoverOK {
			t.Fatalf("incomplete closure: used=%d issues=%d", r.Used, r.Failures)
		}
	}
}

func TestPeerOnlyReceiptIsNotAnOpinion(t *testing.T) {
	s, calls, root, a, b := pair(t, 8)
	if _, err := relay(a, "parent", "one note", false); err != nil {
		t.Fatal(err)
	}
	a.answer("")
	b.answer("independent")
	lead := calls.next(t)
	if lead.Team.RunID != root || !strings.Contains(lead.Prompt, "收到 1/2") || !strings.Contains(lead.Prompt, "无独立结论") || strings.Contains(lead.Prompt, "已发送协作消息。") {
		t.Fatal(lead.Prompt)
	}
	lead.answer("conclusion")
	awaitRun(t, s, root, false)
}

func TestRejectedRetryDoesNotClaimUpdateDelivered(t *testing.T) {
	s, rm, calls := setupTeam(t)
	a := sendLead(t, s, rm, calls)
	a.finish <- runtime.SetupError(io.EOF)
	waitRetry(t, s, a.Team.RunID)
	note, _, err := s.Submit(t.Context(), rm.ID, "keep note", "Lead", "steer", a.Team.RunID)
	if err != nil {
		t.Fatal(err)
	}
	b := calls.next(t)
	if !strings.Contains(b.Prompt, "keep note") {
		t.Fatal("note missing from retry")
	}
	b.finish <- runtime.SetupError(errors.New("invalid api key"))
	r := awaitRun(t, s, a.Team.RunID, false)
	if r.Status != model.RunError || r.Issue != "auth" || r.Recoveries != 1 || len(calls) != 0 {
		t.Fatal(r)
	}
	msgs, _ := s.ListMessages(rm.ID)
	for _, m := range msgs {
		if m.ID == note.ID {
			if m.Delivery != "cancelled" {
				t.Fatal("rejected turn claimed delivery", m.Delivery)
			}
			return
		}
	}
	t.Fatal("missing note")
}
