package room

import (
	"context"
	"os"
	"slices"

	"tomo.dev/core/internal/attachment"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

// SubmitFiles uses the same admission and routing as a text message, including
// the exact step check for a reply. File I/O never blocks the service lock.
// No usable upload ID is issued until the message itself has been accepted.
func (s *Service) SubmitFiles(ctx context.Context, id, text, target, mode, runID string, questionStep *int, inputs []attachment.Upload) (model.Message, []model.Message, error) {
	saved, err := attachment.Save(s.stateDir, inputs)
	if err != nil {
		return model.Message{}, nil, err
	}
	msg, bots, err := s.submit(ctx, id, text, target, mode, runID, questionStep, saved)
	if err != nil {
		attachment.Discard(s.stateDir, saved)
	}
	return msg, bots, err
}

func (s *Service) OpenAttachment(roomID, messageID, id string, preview bool) (*os.File, model.Attachment, error) {
	var meta model.Attachment
	s.mu.RLock()
	if message := s.messageLocked(roomID, messageID); message != nil && fileMessage(*message) {
		for _, a := range message.Attachments {
			if a.ID == id {
				meta = a
				break
			}
		}
	}
	s.mu.RUnlock()
	if meta.ID == "" {
		return nil, meta, attachment.ErrMissing
	}
	f, err := attachment.Open(s.stateDir, meta, preview)
	return f, meta, err
}

func fileMessage(m model.Message) bool {
	return m.AuthorKind == "user" || m.AuthorKind == "relay" && m.CallerAlias != "" && m.SourceRunID != ""
}

// A delegated assignment can share a subset of files this step received.
// Identifiers from old conversations or a different branch are not grants.
func selectedFiles(e *execution, spec model.Assignment) ([]model.Attachment, error) {
	if len(spec.Attachments) == 0 {
		return nil, nil
	}
	if e == nil || spec.RoomID != "" || len(spec.Attachments) > attachment.MaxCount {
		return nil, ErrDenied
	}
	var files []model.Attachment
	for i, id := range spec.Attachments {
		if slices.Contains(spec.Attachments[:i], id) {
			return nil, ErrInvalid
		}
		n := slices.IndexFunc(e.files, func(a model.Attachment) bool { return a.ID == id })
		if n < 0 {
			return nil, ErrDenied
		}
		files = append(files, e.files[n])
	}
	return files, nil
}

// Do not resend every image in the history window to every new bot. Only the
// current request, its admitted corrections and an immediately preceding
// exchange with this same recipient can supply bytes. Linked rooms, quoted
// text and delegation references alone never grant access to the files.
func turnAttachments(req *runtime.Request, run, previous *model.Run) ([]model.Attachment, bool) {
	var current []model.Attachment
	var prior []model.Attachment
	accepted := func(m model.Message, r *model.Run) bool {
		if r == nil || r.RoomID != m.RoomID || run.ProjectDir != r.ProjectDir {
			return false
		}
		if r.InputID == m.ID {
			return true
		}
		if !slices.Contains(r.CorrectionIDs, m.ID) {
			return false
		}
		state := m.Delivery
		if len(m.Deliveries) > 0 {
			state = m.Deliveries[r.ID]
		}
		return state == "delivered" || state == "restarted" || state == "steered"
	}
	for _, m := range req.History {
		if len(m.Attachments) == 0 || !fileMessage(m) || m.RoomID != req.Room.ID {
			continue
		}
		switch {
		case accepted(m, run) || accepted(m, previous) || m.ID == req.InputID:
			current = append(current, m.Attachments...)
		case m.AuthorKind == "user" && m.SourceRoomID == "" && slices.Contains(req.Following, m.ID):
			prior = m.Attachments
		}
	}
	if len(current) == 0 && len(prior) > 0 {
		return prior, true
	}
	// Several individually valid interjections may arrive during a long
	// run. Favor the newest files, never fail the whole task on old ones.
	var size int64
	for i := len(current) - 1; i >= 0; i-- {
		size += current[i].Size
		if size > attachment.MaxTotal || len(current)-i > attachment.MaxCount {
			req.OmittedFiles = i + 1
			current = current[i+1:]
			break
		}
	}
	return current, false
}

func (s *Service) prepareAttachments(req *runtime.Request, current []model.Attachment) error {
	for _, a := range current {
		f, err := runtime.PrepareAttachment(s.stateDir, req.Member.Engine, a)
		if err != nil {
			if req.PreviousFiles {
				req.OmittedFiles++
				continue
			}
			return err
		}
		req.Attachments = append(req.Attachments, f)
	}
	return nil
}
