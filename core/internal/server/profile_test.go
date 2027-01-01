package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tomo.dev/core/internal/room"
)

func TestProfilesRejectMisroutedTrafficBeforeHandlers(t *testing.T) {
	for _, name := range []string{"work", "dev"} {
		t.Run(name, func(t *testing.T) {
			api := NewWithProfile(room.NewService("", nil), nil, nil, name)
			probe := httptest.NewRecorder()
			api.ServeHTTP(probe, httptest.NewRequest("GET", "/api/health", nil))
			var status struct{ Profile string }
			if err := json.Unmarshal(probe.Body.Bytes(), &status); err != nil || status.Profile != name {
				t.Fatal("incorrect profile on health probe")
			}
			for method, path := range map[string]string{"POST": "/api/rooms", "GET": "/api/events"} {
				req := httptest.NewRequest(method, path, strings.NewReader("{}"))
				req.Header.Set("X-Tomo-Profile", map[string]string{"work": "dev", "dev": "work"}[name])
				result := httptest.NewRecorder()
				api.ServeHTTP(result, req)
				if result.Code != http.StatusConflict || !strings.Contains(result.Body.String(), "mismatch") {
					t.Fatalf("wrong profile accepted for %s", path)
				}
			}
		})
	}
}
