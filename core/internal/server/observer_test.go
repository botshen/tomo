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

func TestObserverIsInteractiveOnly(t *testing.T) {
	s := room.NewService(t.TempDir(), make(bridge, 1))
	rm := s.CreateRoom("Observer", []model.Member{{Alias: "A"}}, "")
	api := New(s, nil, nil)
	path := "http://localhost/api/rooms/" + rm.ID + "/observer"
	for _, test := range []struct {
		body, origin, token string
		local               bool
		status              int
	}{
		{"", "", "", false, 403},
		{"", "https://example.org", "", true, 403},
		{`{"action":"off"}`, "", "Bearer scoped-agent", true, 403},
		{`{"action":"known","card_id":"stale"}`, "", "", true, 409},
		{`{"action":"check","prompt":"run this"}`, "", "", true, 400},
		{`{"action":"every","every":51}`, "", "", true, 400},
		{`{"action":"every","every":2}`, "", "", true, 200},
		{"", "", "", true, 200},
	} {
		method := http.MethodGet
		if test.body != "" {
			method = http.MethodPost
		}
		r := httptest.NewRequest(method, path, strings.NewReader(test.body))
		r.RemoteAddr = net.JoinHostPort(net.IPv6loopback.String(), "54321")
		if test.local {
			r.Header.Set("X-Tomo-Local", "interactive")
		}
		if test.origin != "" {
			r.Header.Set("Origin", test.origin)
		}
		if test.token != "" {
			r.Header.Set("Authorization", test.token)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != test.status {
			t.Errorf("%s got %d want %d", test.body, w.Code, test.status)
		}
		if w.Code == http.StatusOK && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("observer cards must not be cached")
		}
	}
	if st, _ := s.Observation(rm.ID); !st.Enabled || st.Every != 2 || len(s.Runs("", "", false)) > 0 {
		t.Fatal(st)
	}
}
