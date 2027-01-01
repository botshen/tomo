package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"tomo.dev/core/internal/attachment"
)

// Text-only clients keep their original JSON contract. File submissions are
// a single multipart POST. No import-by-path or unbound upload API exists.
func messageBody(w http.ResponseWriter, r *http.Request, v any) ([]attachment.Upload, bool) {
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
		return nil, readInput(w, r, v)
	}
	if !localInteractiveClient(r, "X-Tomo-Local") {
		writeErr(w, http.StatusForbidden, "local desktop or CLI required")
		return nil, false
	}
	invalid := func(err error) ([]attachment.Upload, bool) {
		var limit *http.MaxBytesError
		if errors.Is(err, attachment.ErrLimit) || errors.As(err, &limit) {
			writeErr(w, http.StatusRequestEntityTooLarge, attachment.ErrLimit.Error())
		} else {
			writeErr(w, http.StatusBadRequest, "附件请求无效，请重新粘贴")
		}
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, attachment.MaxTotal+2<<20)
	reader, err := r.MultipartReader()
	if err != nil {
		return invalid(err)
	}
	var files []attachment.Upload
	seen := false
	remaining := attachment.MaxTotal
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return invalid(err)
		}
		switch part.FormName() {
		case "message":
			if seen || part.FileName() != "" {
				return invalid(nil)
			}
			seen = true
			data, err := io.ReadAll(io.LimitReader(part, (1<<20)+1))
			if err != nil || len(data) > 1<<20 {
				return invalid(err)
			}
			d := json.NewDecoder(bytes.NewReader(data))
			d.DisallowUnknownFields()
			if d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
				return invalid(nil)
			}
		case "file":
			if part.FileName() == "" {
				return invalid(nil)
			}
			if len(files) >= attachment.MaxCount {
				return invalid(attachment.ErrLimit)
			}
			bound := min(remaining, attachment.MaxFile)
			buf, err := io.ReadAll(io.LimitReader(part, int64(bound)+1))
			if err != nil {
				return invalid(err)
			}
			if len(buf) > bound {
				return invalid(attachment.ErrLimit)
			}
			remaining -= len(buf)
			files = append(files, attachment.Upload{Name: part.FileName(), Data: buf})
		default:
			return invalid(nil)
		}
	}
	if !seen || len(files) == 0 {
		return invalid(nil)
	}
	return files, true
}

func (s *Server) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	preview := r.URL.Query().Get("preview") == "1"
	f, a, err := s.rooms.OpenAttachment(r.PathValue("id"), r.PathValue("mid"), r.PathValue("aid"), preview)
	if err != nil {
		writeErr(w, http.StatusNotFound, attachment.ErrMissing.Error())
		return
	}
	defer f.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": a.Name}))
	if preview {
		w.Header().Set("Content-Type", "image/png")
	} else {
		w.Header().Set("Content-Type", a.Type)
	}
	_, _ = io.Copy(w, f)
}
