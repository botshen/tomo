package room

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tomo.dev/core/internal/attachment"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

func TestAttachmentsFollowTheRecipientNotTheWholeRoom(t *testing.T) {
	s, rm, calls := setupTeam(t)
	files := []attachment.Upload{{Name: "@B.txt", Data: []byte("user file specimen")}}
	user, _, err := s.SubmitFiles(t.Context(), rm.ID, "", "A", "steer", "", nil, files)
	if err != nil {
		t.Fatal(err)
	}
	a := calls.next(t)
	if a.Member.Alias != "A" || len(a.Attachments) != 1 || a.PreviousFiles || string(a.Attachments[0].Data) != "user file specimen" || user.Content != "" || len(user.Attachments) != 1 || a.Prompt == "" {
		t.Fatal("missing or misrouted image-only turn")
	}
	if _, err := a.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"B","prompt":"outline only"}]}`)); err != nil {
		t.Fatal(err)
	}
	b := calls.next(t)
	if len(b.Attachments) > 0 || strings.Contains(b.Prompt, "user file specimen") {
		t.Fatal("implicit cross-room transfer")
	}
	b.answer("outline")
	a.answer("sent")
	again := calls.next(t)
	if len(again.Attachments) != 1 || again.Member.ID != a.Member.ID {
		t.Fatal("lost original input on return")
	}
	again.answer("first")
	awaitRun(t, s, user.RunID, false)
	next, _, err := s.SendMessage(t.Context(), rm.ID, "what does that mean?", "")
	if err != nil {
		t.Fatal(err)
	}
	follow := calls.next(t)
	if !follow.PreviousFiles || len(follow.Attachments) != 1 || follow.Attachments[0].ID != user.Attachments[0].ID || follow.Member.ID != a.Member.ID {
		t.Fatal("implicit continuation lost its file")
	}
	follow.answer("second")
	awaitRun(t, s, next.RunID, false)
	next, _, err = s.SendMessage(t.Context(), rm.ID, "@B new turn", "")
	if err != nil {
		t.Fatal(err)
	}
	other := calls.next(t)
	if len(other.Attachments) != 0 || other.Member.Alias != "B" {
		t.Fatal("unexpected file replay")
	}
	other.answer("new")
	awaitRun(t, s, next.RunID, false)
}

func TestAttachmentReplyAndSteerKeepTheExactQuestion(t *testing.T) {
	s, rm, calls := setupTeam(t)
	a := sendLead(t, s, rm, calls)
	if _, err := a.Team.Invoke("tomo_ask_user", []byte(`{"question":"show me?"}`)); err != nil {
		t.Fatal(err)
	}
	a.answer("")
	q := awaitRun(t, s, a.Team.RunID, true)
	stale := q.Step + 1
	files := []attachment.Upload{{Name: "first.csv", Data: []byte("time,place")}}
	if _, _, err := s.SubmitFiles(t.Context(), "", "", "", "steer", q.ID, &stale, files); !errors.Is(err, ErrQuestionChanged) {
		t.Fatal(err)
	}
	if paths, _ := os.ReadDir(filepath.Join(s.stateDir, "attachments")); len(paths) > 0 {
		t.Fatal("leaked stale attachment")
	}
	accepted, _, err := s.SubmitFiles(t.Context(), "", "", "", "steer", q.ID, &q.Step, files)
	if err != nil {
		t.Fatal(err)
	}
	answer := calls.next(t)
	if answer.Team.RunID != q.ID || len(answer.Attachments) != 1 || answer.Attachments[0].ID != accepted.Attachments[0].ID ||
		!strings.Contains(answer.Prompt, "本次补充的 1 个附件") {
		t.Fatal("did not answer original question")
	}
	updated, _, err := s.SubmitFiles(t.Context(), rm.ID, "new instructions", "", "steer", q.ID, nil, []attachment.Upload{{Name: "second.txt", Data: []byte("new")}})
	if err != nil {
		t.Fatal(err)
	}
	restart := calls.next(t)
	if restart.Team.RunID != q.ID || len(restart.Attachments) != 2 || restart.Attachments[0].ID != accepted.Attachments[0].ID || restart.Attachments[len(restart.Attachments)-1].ID != updated.Attachments[0].ID || !strings.Contains(restart.Prompt, "new instructions") {
		t.Fatal("missing file after active interruption")
	}
	restart.answer("done")
	if r := awaitRun(t, s, q.ID, false); r.Status != model.RunDone {
		t.Fatal(r.Status)
	}
	review, err := s.Resume(t.Context(), q.ID, "continue with these files")
	if err != nil {
		t.Fatal(err)
	}
	resumed := calls.next(t)
	if len(resumed.Attachments) != 2 {
		t.Fatal("lost files while resuming")
	}
	resumed.answer("done")
	awaitRun(t, s, review.ID, false)
}

func TestCorrectionsDoNotLeakCancelledFilesOrExceedTheTurnLimit(t *testing.T) {
	r := &model.Run{RunSummary: model.RunSummary{ID: "one", RoomID: "here"}, CorrectionIDs: []string{"a", "b", "c", "d"}}
	req := runtime.Request{Room: model.Room{ID: r.RoomID}}
	for _, id := range r.CorrectionIDs {
		state := "delivered"
		if id == "d" {
			state = "cancelled"
		}
		req.History = append(req.History, model.Message{ID: id, RoomID: r.RoomID, AuthorKind: "user",
			Attachments: []model.Attachment{{ID: id, Size: attachment.MaxFile}},
			Deliveries:  map[string]string{"one": state, "another": "delivered"}})
	}
	files, prior := turnAttachments(&req, r, nil)
	if prior || len(files) != 2 || files[0].ID != "b" || files[1].ID != "c" || req.OmittedFiles != 1 {
		t.Fatal("incorrect file scope", files, prior)
	}
}

func TestOnlyExplicitlySharedAttachmentsReachANewAssignment(t *testing.T) {
	s, rm, calls := setupTeam(t)
	files := []attachment.Upload{{Name: "first.txt", Data: []byte("private")}, {Name: "second.txt", Data: []byte("share this")}}
	user, _, err := s.SubmitFiles(t.Context(), rm.ID, "share only the second file", "A", "steer", "", nil, files)
	if err != nil {
		t.Fatal(err)
	}
	a := calls.next(t)
	share := user.Attachments[1].ID
	ask := func(id string) error {
		_, err := a.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"B","prompt":"read the note","attachments":["`+id+`"]}]}`))
		return err
	}
	if err := ask("something-else"); !errors.Is(err, ErrDenied) {
		t.Fatal("unknown ID", err)
	}
	if err := ask(share + `","` + share); !errors.Is(err, ErrInvalid) {
		t.Fatal("duplicate", err)
	}
	if err := ask(share); err != nil {
		t.Fatal(err)
	}
	b := calls.next(t)
	if len(b.Attachments) != 1 || string(b.Attachments[0].Data) != "share this" || b.Attachments[0].ID != share {
		t.Fatal("incorrect shared file")
	}
	if _, err := b.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","prompt":"no","attachments":["`+user.Attachments[0].ID+`"]}]}`)); !errors.Is(err, ErrDenied) {
		t.Fatal("unshared file escaped", err)
	}
	f, meta, err := s.OpenAttachment(b.Room.ID, b.InputID, share, false)
	if err != nil || meta.Name != "second.txt" {
		t.Fatal(err)
	}
	f.Close()
	if _, _, err := s.OpenAttachment(b.Room.ID, b.InputID, user.Attachments[0].ID, false); err == nil {
		t.Fatal("wrong local attachment")
	}
	b.answer("checked")
	a.answer("shared")
	calls.next(t).answer("complete")
	awaitRun(t, s, user.RunID, false)
}

func TestBroadcastFileReachesBusyAndIdleMembersOnce(t *testing.T) {
	s, rm, calls := setupTeam(t)
	first := sendLead(t, s, rm, calls)
	user, _, err := s.SubmitFiles(t.Context(), rm.ID, "@all check this", "", "steer", "", nil,
		[]attachment.Upload{{Name: "group.txt", Data: []byte("shared update")}})
	if err != nil || len(user.Deliveries) != len(rm.Members) {
		t.Fatal(user.Deliveries, err)
	}
	seen := map[string]bool{}
	for range rm.Members {
		got := calls.next(t)
		if seen[got.Member.ID] || len(got.Attachments) != 1 || got.Attachments[0].ID != user.Attachments[0].ID {
			t.Errorf("%s got %d file(s), previously seen: %v", got.Member.Alias, len(got.Attachments), seen[got.Member.ID])
		}
		seen[got.Member.ID] = true
		got.answer("done")
		awaitRun(t, s, got.Team.RunID, false)
	}
	if !seen[first.Member.ID] || user.Deliveries[first.Team.RunID] != "queued" {
		t.Fatal("lost busy member or mutated the original delivery snapshot")
	}
}

// Time only the work repeated per recipient and per step, after a successful
// upload. A local model can read the original by path if it needs more text.
func BenchmarkPrepareLargeDocument(b *testing.B) {
	s := &Service{stateDir: b.TempDir()}
	data := []byte(strings.Repeat("abc\n", attachment.MaxFile/4))
	files, err := attachment.Save(s.stateDir, []attachment.Upload{{Name: "large.log", Data: data}})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		req := runtime.Request{Member: model.Member{Engine: model.EnginePi}}
		if err := s.prepareAttachments(&req, files); err != nil || len(req.Attachments) != 1 ||
			req.Attachments[0].Size != attachment.MaxFile || len(req.Attachments[0].Data) < 32000 {
			b.Fatal("missing document", err)
		}
	}
}

func TestStepLoadsOnlyWhatTheTransportUses(t *testing.T) {
	s := &Service{stateDir: t.TempDir()}
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 10, 8))); err != nil {
		t.Fatal(err)
	}
	doc := bytes.Repeat([]byte("文"), 30000)
	pdf := []byte("%PDF-1.4\nexample")
	files, err := attachment.Save(s.stateDir, []attachment.Upload{
		{Name: "image.png", Data: img.Bytes()}, {Name: "log.txt", Data: doc},
		{Name: "reference.pdf", Data: pdf}, {Name: "unused.bin", Data: []byte{0, 3, 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, engine := range []model.EngineKind{model.EnginePi, model.EngineCodex, model.EngineAntigravity, model.EngineACP, model.EngineClaude, model.EngineOpenAI, model.EngineOllama} {
		req := runtime.Request{Member: model.Member{Engine: engine}}
		if err := s.prepareAttachments(&req, files); err != nil || len(req.Attachments) != len(files) {
			t.Fatalf("%s: %v", engine, err)
		}
		got := req.Attachments
		if engine == model.EnginePi || engine == model.EngineCodex {
			original, err := os.ReadFile(got[0].Path)
			if err != nil || !bytes.Equal(original, img.Bytes()) || len(got[0].Data) != 0 {
				t.Fatalf("%s must keep the original path without loading an image copy", engine)
			}
		} else if !bytes.Equal(got[0].Data, img.Bytes()) {
			t.Fatalf("%s missing encoded image input", engine)
		}
		if !bytes.Equal(got[1].Data, doc[:32000]) || got[1].Size != int64(len(doc)) || len(got[3].Data) != 0 {
			t.Fatalf("%s read unnecessary bytes or lost metadata", engine)
		}
		if engine == model.EngineClaude && !bytes.Equal(got[2].Data, pdf) || engine != model.EngineClaude && len(got[2].Data) != 0 {
			t.Fatalf("%s PDF transport", engine)
		}
	}
	// A path-only request still detects missing files and reports the same
	// error as a request that needed all of the bytes.
	attachment.Discard(s.stateDir, files)
	req := runtime.Request{Member: model.Member{Engine: model.EnginePi}}
	if !errors.Is(s.prepareAttachments(&req, files[:1]), attachment.ErrMissing) {
		t.Fatal("path no longer exists")
	}
}
