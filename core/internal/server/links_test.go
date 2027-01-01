package server

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
)

func TestSessionLinksRequireLocalInteractiveRequest(t *testing.T) {
	svc := room.NewService(t.TempDir(), make(bridge, 2))
	a := svc.CreateRoom("A", []model.Member{{Alias: "A"}}, "")
	b := svc.CreateRoom("B", []model.Member{{Alias: "B"}}, "")
	api := New(svc, nil, nil)
	body := `{"enabled":true,"room_id":"` + b.ID + `"}`
	patch := func(body string, headers map[string]string, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPatch, "http://localhost/api/rooms/"+a.ID+"/links", strings.NewReader(body))
		r.RemoteAddr = net.JoinHostPort(net.IPv6loopback.String(), "3000")
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("want status %d, got %d", want, w.Code)
		}
	}
	local := map[string]string{"X-Tomo-Local": "interactive"}
	patch(body, nil, http.StatusForbidden)
	patch(body, map[string]string{"X-Tomo-Local": "interactive", "Origin": "https://example.org"}, http.StatusForbidden)
	patch(body, map[string]string{"X-Tomo-Local": "interactive", "Authorization": "Bearer agent"}, http.StatusForbidden)
	patch(`{"room_id":"`+b.ID+`"}`, local, http.StatusBadRequest)
	patch(`{"enabled":true,"room_id":"`+b.ID+`","unexpected":true}`, local, http.StatusBadRequest)
	for _, id := range []string{a.ID, b.ID} {
		if rm, _ := svc.GetRoom(id); len(rm.LinkedRoomIDs) != 0 {
			t.Fatal("unauthorized link")
		}
	}
	patch(body, local, http.StatusOK)
	if rm, _ := svc.GetRoom(b.ID); len(rm.LinkedRoomIDs) != 1 || rm.LinkedRoomIDs[0] != a.ID {
		t.Fatal("link not applied reciprocally")
	}
}

func TestOnlyInteractiveClientMayChangeProjectAccess(t *testing.T) {
	svc := room.NewService(t.TempDir(), make(bridge, 2))
	if err := svc.SetDangerMode(false); err != nil {
		t.Fatal(err)
	}
	rm := svc.CreateRoom("A", []model.Member{{Alias: "A"}}, t.TempDir())
	server := New(svc, nil, nil)
	patch := func(body string, headers map[string]string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPatch, "http://localhost/api/rooms/"+rm.ID+"/project-access", strings.NewReader(body))
		req.RemoteAddr = net.JoinHostPort(net.IPv6loopback.String(), "3000")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res := httptest.NewRecorder()
		server.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("expected %d, got %d", want, res.Code)
		}
	}
	body := `{"enabled":true,"work_dir":"` + rm.WorkDir + `"}`
	local := map[string]string{"X-Tomo-Local": "interactive"}
	patch(body, nil, http.StatusForbidden)
	patch(body, map[string]string{"X-Tomo-Local": "interactive", "Origin": "https://example.org"}, http.StatusForbidden)
	patch(body, map[string]string{"X-Tomo-Local": "interactive", "Authorization": "Bearer agent"}, http.StatusForbidden)
	patch(`{"enabled":true}`, local, http.StatusBadRequest)
	patch(`{"work_dir":"`+rm.WorkDir+`"}`, local, http.StatusBadRequest)
	patch(`{"work_dir":"`+rm.WorkDir+`","enabled":true,"shared_tools":true}`, local, http.StatusBadRequest)
	if r, _ := svc.GetRoom(rm.ID); r.SharedTools {
		t.Fatal("unauthorized approval")
	}
	patch(body, local, http.StatusOK)
	if r, _ := svc.GetRoom(rm.ID); !r.SharedTools {
		t.Fatal("no project permission")
	}
	patch(strings.Replace(body, "true", "false", 1), local, http.StatusOK)
	if r, _ := svc.GetRoom(rm.ID); r.SharedTools {
		t.Fatal("revocation failed")
	}
}

func TestDangerModeLocalOnly(t *testing.T) {
	svc := room.NewService("", nil)
	server := New(svc, nil, nil)
	for _, tc := range []struct {
		header bool
		body   string
		want   int
	}{
		{false, `{"enabled":false}`, 403}, {true, `{}`, 400}, {true, `{"enabled":false}`, 200},
	} {
		req := httptest.NewRequest(http.MethodPatch, "http://localhost/api/danger-mode", strings.NewReader(tc.body))
		req.RemoteAddr = net.JoinHostPort(net.IPv6loopback.String(), "3000")
		if tc.header {
			req.Header.Set("X-Tomo-Local", "interactive")
		}
		res := httptest.NewRecorder()
		server.ServeHTTP(res, req)
		if res.Code != tc.want || svc.DangerMode() != (tc.want != 200) {
			t.Fatalf("unexpected status %d or access", res.Code)
		}
	}
}
