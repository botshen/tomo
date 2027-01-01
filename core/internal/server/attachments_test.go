package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/attachment"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
)

func localUpload(t *testing.T, method, path, metadata string, files ...attachment.Upload) *http.Request {
	t.Helper()
	var data bytes.Buffer
	w := multipart.NewWriter(&data)
	if err := w.WriteField("message", metadata); err != nil {
		t.Fatal(err)
	}
	for _, u := range files {
		part, err := w.CreateFormFile("file", u.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(u.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	var reader io.Reader
	if method == "POST" {
		reader = &data
	}
	r := httptest.NewRequest(method, "http://localhost/api/"+path, reader)
	if reader != nil {
		r.Header.Set("Content-Type", w.FormDataContentType())
	}
	r.RemoteAddr = net.JoinHostPort(net.IPv6loopback.String(), "54321")
	r.Header.Set("X-Tomo-Local", "interactive")
	return r
}

func TestSendFilesAtomicallyAndReopenAfterRestart(t *testing.T) {
	dir := t.TempDir()
	s := room.NewService(dir, make(bridge, 2))
	room1 := s.CreateRoom("photos", []model.Member{{Alias: "A"}, {Alias: "B"}}, "")
	room2 := s.CreateRoom("elsewhere", []model.Member{{Alias: "A"}}, "")
	api := New(s, nil, nil)
	call := func(r *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
		return w
	}
	prefix := "rooms/" + room1.ID + "/messages"
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 11, 16))); err != nil {
		t.Fatal(err)
	}
	pic := attachment.Upload{Name: "图.png", Data: buf.Bytes()}
	note := attachment.Upload{Name: "测试笔记.md", Data: []byte("inside-the-file")}
	offered := func() *http.Request {
		return localUpload(t, "POST", prefix, `{"target":"all","content":""}`, pic, note)
	}
	for _, key := range []string{"Origin", "Authorization", "X-Tomo-Local"} {
		r := offered()
		r.Header.Set(key, "invalid")
		call(r, 403)
	}
	call(localUpload(t, "POST", prefix, `{"content":"no room","target":"inexistent"}`, note), 404)
	call(localUpload(t, "POST", prefix, `{"content":"no","path":"/private"}`, note), 400)
	call(localUpload(t, "POST", "runs/gone/reply", `{"step":1}`, note), 409)
	if entries, _ := os.ReadDir(filepath.Join(dir, "attachments")); len(entries) > 0 {
		t.Fatal("file leak after rejection")
	}
	if msg, _ := s.ListMessages(room1.ID); len(msg) > 0 {
		t.Fatal("ghost message")
	}
	w := call(offered(), 202)
	var res struct {
		User model.Message   `json:"user_message"`
		Bots []model.Message `json:"bot_messages"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	m := res.User
	if m.Content != "" || len(m.Attachments) != 2 || len(res.Bots) != 2 || m.Attachments[1].Name != note.Name {
		t.Fatal("incomplete receipt")
	}
	for _, b := range res.Bots {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		r, err := s.WaitRun(ctx, b.RunID, false)
		cancel()
		if err != nil || r.Status != model.RunDone {
			t.Fatal("missing agent reply", err, r.Status)
		}
	}
	s.Shutdown(t.Context())
	raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil || bytes.Contains(raw, note.Data) || bytes.Contains(raw, []byte(dir)) {
		t.Fatal("history should store metadata only", err)
	}
	restored := room.NewService(dir, make(bridge, 2))
	defer restored.Shutdown(context.Background())
	api = New(restored, nil, nil)
	filePath := prefix + "/" + m.ID + "/attachments/"
	path := filePath + m.Attachments[0].ID
	request := func(path string) *http.Request { return localUpload(t, "GET", path, "") }
	for _, bad := range []string{strings.Replace(path, room1.ID, room2.ID, 1), strings.Replace(path, m.ID, res.Bots[0].ID, 1), filePath + "unknown", filePath + m.Attachments[1].ID + "?preview=1"} {
		call(request(bad), 404)
	}
	no := request(path)
	no.Header.Del("X-Tomo-Local")
	call(no, 403)
	grant := request(path)
	grant.Header.Set("Authorization", "Bearer agent")
	call(grant, 403)
	result := call(request(path), 200)
	if !bytes.Equal(result.Body.Bytes(), pic.Data) || result.Header().Get("Content-Type") != "image/png" || result.Header().Get("X-Content-Type-Options") != "nosniff" || result.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("original bytes or headers")
	}
	if _, err := png.Decode(call(request(path+"?preview=1"), 200).Body); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(call(request(filePath+m.Attachments[1].ID), 200).Body.Bytes(), note.Data) {
		t.Fatal("text snapshot missing")
	}
}
