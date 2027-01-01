package room

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/attachment"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/observer"
	"tomo.dev/core/internal/runtime"
)

type inspection struct {
	ctx    context.Context
	member runtime.ObservationTarget
	prompt string
	answer chan string
}
type observedRunner struct {
	controlled
	probes chan inspection
}

func (r observedRunner) Observe(ctx context.Context, m runtime.ObservationTarget, p string) (string, error) {
	q := inspection{ctx, m, p, make(chan string, 1)}
	r.probes <- q
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case out := <-q.answer:
		return out, nil
	}
}
func (r observedRunner) probe(t *testing.T) inspection {
	t.Helper()
	select {
	case p := <-r.probes:
		return p
	case <-time.After(2 * time.Second):
		t.Fatal("observer did not start")
	}
	return inspection{}
}

func observeRoom(t *testing.T) (*Service, model.Room, observedRunner) {
	t.Helper()
	mock := observedRunner{make(controlled, 20), make(chan inspection, 20)}
	s := NewService(t.TempDir(), mock)
	rm := s.CreateRoom("Observer", []model.Member{{Alias: "A", Engine: model.EnginePi, Model: "chat", IsSteward: true}, {Alias: "B", Engine: model.EngineAntigravity, Model: "vision", Soul: "private persona"}}, t.TempDir())
	t.Cleanup(func() { s.Shutdown(context.Background()) })
	return s, rm, mock
}
func doNote(t *testing.T, s *Service, id string, cmd observer.Command) observer.State {
	t.Helper()
	state, err := s.Observe(id, cmd)
	if err != nil {
		t.Fatal(err)
	}
	return state
}
func chatNote(t *testing.T, s *Service, id string, m observedRunner, target string) {
	t.Helper()
	_, _, err := s.SubmitFiles(t.Context(), id, "快发布了 "+target, target, "steer", "", nil, []attachment.Upload{{Name: "private-attachment.txt", Data: []byte("file-contents")}})
	if err != nil {
		t.Fatal(err)
	}
	c := m.next(t)
	c.emit(runtime.Chunk{ThinkingDelta: "hidden-thought"})
	c.answer("模拟器完成 " + target)
	awaitRun(t, s, c.Team.RunID, false)
}
func groundedNote(q inspection) string {
	n := strings.Count(q.prompt, `"role":"`)
	return fmt.Sprintf(`{"kind":"risk","title":"发布验证","topic":"验收真机","body":"模拟器结果无法确认真机行为。","detail":"发布时先在真机验证。","source":%d,"quote":"模拟器完成"}`, n)
}

func TestObserverSchedulesAfterFiveHumanTurnsAndRemembersFeedback(t *testing.T) {
	s, rm, m := observeRoom(t)
	for i := 0; i < 4; i++ {
		chatNote(t, s, rm.ID, m, "A")
	}
	if st, _ := s.Observation(rm.ID); st.Turns != 4 || st.Busy != "" || len(m.probes) != 0 {
		t.Fatal(st)
	}
	chatNote(t, s, rm.ID, m, "B")
	q := m.probe(t)
	if q.member.Model != "vision" || !strings.Contains(q.prompt, "模拟器完成 B") {
		t.Fatal(q.member)
	}
	for _, text := range []string{"模拟器完成 A", "快发布了 A", "hidden-thought", "private-attachment", "file-contents", "private persona", rm.WorkDir} {
		if strings.Contains(q.prompt, text) {
			t.Fatal("unrelated context in observer")
		}
	}
	if st, _ := s.Observation(rm.ID); st.Busy != "auto" || len(s.Runs(rm.ID, "", true)) != 0 {
		t.Fatal(st)
	}
	q.answer <- groundedNote(q)
	s.workers.Wait()
	st, _ := s.Observation(rm.ID)
	if st.Card == nil || st.Card.Author != "B" || st.Turns != 0 || st.Card.Quote != "模拟器完成" {
		t.Fatalf("%+v", st)
	}
	list, _ := s.ListMessages(rm.ID)
	if len(list) != 10 || list[len(list)-1].ID != st.Card.SourceID || len(s.Runs(rm.ID, "", false)) != 5 {
		t.Fatal("note polluted chat")
	}
	first := st.Card.ID
	stream, closeStream := s.SubscribeView(rm.ID)
	defer closeStream()
	if e := <-stream; len(e.ObserverRooms) != 1 || e.ObserverRooms[0] != rm.ID {
		t.Fatal("no visible marker")
	}
	doNote(t, s, rm.ID, observer.Command{Action: "less", CardID: first})
	reword := m.probe(t)
	if strings.Contains(reword.prompt, "快发布了") {
		t.Fatal("rewriting resent transcript")
	}
	reword.answer <- `{"title":"先真机验收","body":"先复测。","detail":"请验证真机行为。"}`
	s.workers.Wait()
	next, _ := s.Observation(rm.ID)
	if next.Card == nil || next.Card.ID == first || next.Card.SourceID != st.Card.SourceID {
		t.Fatal("rewrite")
	}
	if _, err := s.Observe(rm.ID, observer.Command{Action: "dismiss", CardID: first}); !errors.Is(err, ErrNoteChanged) {
		t.Fatal("stale rating")
	}
	doNote(t, s, rm.ID, observer.Command{Action: "known", CardID: next.Card.ID})
	restored := NewService(s.stateDir, m)
	defer restored.Shutdown(context.Background())
	doNote(t, restored, rm.ID, observer.Command{Action: "check"})
	again := m.probe(t)
	if strings.Count(again.prompt, `"already_flagged":true`) != 1 || strings.Contains(again.prompt, "验收真机") || strings.Contains(again.prompt, st.Card.ID) {
		t.Fatal("expected only a local source marker, without the topic or prior card")
	}
	again.answer <- groundedNote(again)
	restored.workers.Wait()
	st, _ = restored.Observation(rm.ID)
	if st.Card != nil || st.Notice != "seen" || st.Feedback.Known != 1 {
		t.Fatal(st)
	}
}

func TestObserverCannotBlockTheNextTurnOrPublishLate(t *testing.T) {
	s, rm, m := observeRoom(t)
	doNote(t, s, rm.ID, observer.Command{Action: "every", Every: 1})
	chatNote(t, s, rm.ID, m, "A")
	q := m.probe(t)
	doNote(t, s, rm.ID, observer.Command{Action: "check"})
	if _, _, err := s.SendMessage(t.Context(), rm.ID, "并行看一下 @A @B", ""); err != nil {
		t.Fatal(err)
	}
	one, two := m.next(t), m.next(t)
	select {
	case <-q.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("stale check still running")
	}
	q.answer <- groundedNote(q)
	one.answer("模拟器完成")
	awaitRun(t, s, one.Team.RunID, false)
	if len(m.probes) != 0 {
		t.Fatal("checked an unfinished multi-recipient turn")
	}
	two.answer("模拟器完成")
	awaitRun(t, s, two.Team.RunID, false)
	second := m.probe(t)
	if st := doNote(t, s, rm.ID, observer.Command{Action: "off"}); st.Card != nil || st.Enabled || st.Busy != "" {
		t.Fatal(st)
	}
	<-second.ctx.Done()
	s.workers.Wait()
	chatNote(t, s, rm.ID, m, "A")
	if len(m.probes) != 0 {
		t.Fatal("automatic checks disabled")
	}
	doNote(t, s, rm.ID, observer.Command{Action: "check"})
	manual := m.probe(t)
	manual.answer <- `{"silent":true}`
	s.workers.Wait()
	st, _ := s.Observation(rm.ID)
	if st.Enabled || st.Notice != "quiet" || st.Card != nil {
		t.Fatal(st)
	}
	if _, err := s.Observe(rm.ID, observer.Command{Action: "every", Every: 0}); !errors.Is(err, ErrInvalid) {
		t.Fatal("frequency")
	}
}

func TestObserverIsCancelledWhenWorkspaceChangesAndOnShutdown(t *testing.T) {
	s, rm, m := observeRoom(t)
	chatNote(t, s, rm.ID, m, "A")
	doNote(t, s, rm.ID, observer.Command{Action: "check"})
	q := m.probe(t)
	next := t.TempDir()
	if _, err := s.UpdateRoom(rm.ID, nil, nil, nil, &next, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-q.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("workspace change did not cancel")
	}
	if st := doNote(t, s, rm.ID, observer.Command{Action: "check"}); st.Notice != "empty" || st.Card != nil {
		t.Fatal(st)
	}
	chatNote(t, s, rm.ID, m, "B")
	doNote(t, s, rm.ID, observer.Command{Action: "check"})
	q = m.probe(t)
	s.Shutdown(t.Context())
	if q.ctx.Err() == nil {
		t.Fatal("still running")
	}
}

func TestObserverDoesNotRepeatSameEvidenceUnderANewTitle(t *testing.T) {
	s, rm, m := observeRoom(t)
	chatNote(t, s, rm.ID, m, "B")
	check := func(topic string) observer.State {
		doNote(t, s, rm.ID, observer.Command{Action: "check"})
		q := m.probe(t)
		q.answer <- strings.ReplaceAll(groundedNote(q), "验收真机", topic)
		s.workers.Wait()
		st, _ := s.Observation(rm.ID)
		return st
	}
	previous := check("R18 交接")
	if previous.Card == nil {
		t.Fatal("missing original")
	}
	doNote(t, s, rm.ID, observer.Command{Action: "understood", CardID: previous.Card.ID})
	if st := check("构建未实测"); st.Card != nil || st.Notice != "seen" {
		t.Fatal("same evidence shown twice")
	}
	chatNote(t, s, rm.ID, m, "B")
	other := check("构建未实测")
	if other.Card == nil || other.Card.SourceID == previous.Card.SourceID {
		t.Fatal("unrelated new evidence suppressed")
	}
	doNote(t, s, rm.ID, observer.Command{Action: "nothelpful", CardID: other.Card.ID})
	if st := check("换个说法"); st.Card == nil {
		t.Fatal("explicit request for a better explanation was blocked")
	}
}

func TestObserverDoesNotReviewAnEarlierMemberWhenTheLastRecipientFailed(t *testing.T) {
	s, rm, m := observeRoom(t)
	chatNote(t, s, rm.ID, m, "A")
	if _, _, err := s.SendMessage(t.Context(), rm.ID, "new question", "B"); err != nil {
		t.Fatal(err)
	}
	b := m.next(t)
	b.finish <- errors.New("provider offline")
	awaitRun(t, s, b.Team.RunID, false)
	st := doNote(t, s, rm.ID, observer.Command{Action: "check"})
	if st.Notice != "empty" || st.Busy != "" {
		t.Fatal("fell back to A")
	}
}

func TestObserverReconcilesOldNoteOnlyAfterANewerSuccessfulCheck(t *testing.T) {
	s, rm, m := observeRoom(t)
	chatNote(t, s, rm.ID, m, "A")
	doNote(t, s, rm.ID, observer.Command{Action: "check"})
	q := m.probe(t)
	q.answer <- groundedNote(q)
	s.workers.Wait()
	check := func(answer string) observer.State {
		doNote(t, s, rm.ID, observer.Command{Action: "check"})
		q := m.probe(t)
		q.answer <- answer
		s.workers.Wait()
		st, _ := s.Observation(rm.ID)
		return st
	}
	if st := check(`{"silent":true}`); st.Card == nil {
		t.Fatal("lost current note")
	}
	chatNote(t, s, rm.ID, m, "A")
	if st := check("not json"); st.Notice != "failed" || st.Card == nil {
		t.Fatal("lost note on failure")
	}
	if st := check(`{"silent":true}`); st.Card != nil || st.Notice != "quiet" {
		t.Fatal("stale note remained after a new turn")
	}
}

func TestObserverDoesNotCountDelegatesOrIndividualCallbacks(t *testing.T) {
	s, rm, m := observeRoom(t)
	doNote(t, s, rm.ID, observer.Command{Action: "every", Every: 1})
	lead := sendLead(t, s, rm, m.controlled)
	_, err := lead.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"B","title":"review","prompt":"review only","context":"empty"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	lead.answer("已请同事核对")
	peer := m.next(t)
	peer.answer("reviewer-only output")
	reply := m.next(t)
	if len(m.probes) != 0 {
		t.Fatal("observer checked an intermediate or delegated turn")
	}
	reply.answer("模拟器完成，等待复测")
	awaitRun(t, s, lead.Team.RunID, false)
	q := m.probe(t)
	if q.member.Engine != model.EnginePi || strings.Contains(q.prompt, "reviewer-only") || !strings.Contains(q.prompt, "assignments=1") || !strings.Contains(q.prompt, "等待复测") {
		t.Fatal("wrong scope")
	}
	q.answer <- `{"silent":true}`
	s.workers.Wait()
	if len(m.probes) > 0 {
		t.Fatal("duplicate checks")
	}
}
