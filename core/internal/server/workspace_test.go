package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
)

func TestPatchWorkspaceDirectory(t *testing.T) {
	state, dir1, dir2 := t.TempDir(), t.TempDir(), t.TempDir()
	svc := room.NewService(state, nil)
	rm := svc.CreateRoom("test", []model.Member{{Engine: model.EngineCodex, Alias: "bot"}}, "")
	srv := New(svc, nil, nil)

	patch := func(path string, want int) {
		t.Helper()
		data, err := json.Marshal(map[string]any{"work_dir": path})
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequest(http.MethodPatch, "/api/rooms/"+rm.ID, bytes.NewReader(data)))
		if w.Code != want {
			t.Fatalf("status %d, want %d: %s", w.Code, want, w.Body.String())
		}
	}

	patch(dir1, http.StatusOK)
	patch(dir2, http.StatusOK)
	saved, ok := room.NewService(state, nil).GetRoom(rm.ID)
	if !ok || saved.WorkDir != dir2 {
		t.Fatalf("expected persisted work_dir %q, got %q", dir2, saved.WorkDir)
	}
}
