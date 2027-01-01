package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"tomo.dev/core/internal/agents"
	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
)

// A directory at the target path makes the final rename fail reliably, even
// when running with write privileges. No real profiles or endpoints are used.
func TestSettingsKeepLastSavedStateOnWriteFailure(t *testing.T) {
	dir := t.TempDir()
	roster, cfg := agents.NewStore(dir), config.NewStore(dir)
	a, err := roster.Create(model.AgentProfile{Name: "Alice", Engine: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(model.LocalConfig{Locale: "zh", OpenAIEndpoints: []model.OpenAIEndpoint{
		{ID: "local", BaseURL: "https://example.invalid", Models: []string{"demo"}},
	}}); err != nil {
		t.Fatal(err)
	}
	api := New(room.NewService(t.TempDir(), nil), roster, cfg)
	last := cfg.Get()
	copy := cfg.Get()
	copy.OpenAIEndpoints[0].Models[0] = "local edit"
	if !reflect.DeepEqual(last, cfg.Get()) || last.OpenAIEndpoints[0].Models[0] != "demo" {
		t.Fatal("unsaved model edits escaped the caller")
	}
	for _, file := range []string{"agents.json", "config.json"} {
		path := filepath.Join(dir, file)
		if err := os.Rename(path, path+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	call := func(method, path, body string, want int) {
		t.Helper()
		res := httptest.NewRecorder()
		api.ServeHTTP(res, httptest.NewRequest(method, path, strings.NewReader(body)))
		if res.Code != want {
			t.Fatalf("%s %s got %d, want %d", method, path, res.Code, want)
		}
		if strings.Contains(res.Body.String(), dir) {
			t.Fatal("private settings path leaked into a response")
		}
	}
	call(http.MethodPost, "/api/agents", `{"name":"Ben","engine":"demo"}`, 500)
	call(http.MethodPatch, "/api/agents/"+a.ID, `{"name":"Charlie"}`, 500)
	call(http.MethodDelete, "/api/agents/"+a.ID, "", 500)
	call(http.MethodDelete, "/api/agents/missing", "", 404)
	call(http.MethodPut, "/api/config", `{"locale":"en"}`, 500)
	call(http.MethodPut, "/api/config/locale", `{"locale":"en"}`, 500)
	if items := roster.List(); len(items) != 1 || items[0] != a {
		t.Fatal("unsaved roster edit was published")
	}
	if !reflect.DeepEqual(cfg.Get(), last) {
		t.Fatal("unsaved model settings were published")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 4 {
		t.Fatal("uncommitted settings left temporary files")
	}
	for _, file := range []string{"agents.json", "config.json"} {
		path := filepath.Join(dir, file)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".saved", path); err != nil {
			t.Fatal(err)
		}
	}
	call(http.MethodPatch, "/api/agents/"+a.ID, `{"name":"Alice II"}`, 200)
	if updated, ok := agents.NewStore(dir).Get(a.ID); !ok || updated.Name != "Alice II" {
		t.Fatal("edit did not survive reopen")
	}
	call(http.MethodDelete, "/api/agents/"+a.ID, "", 200)
	if len(agents.NewStore(dir).List()) != 0 {
		t.Fatal("removed profile returned after reopen")
	}
	last.Locale = "en"
	if err := cfg.Save(last); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(config.NewStore(dir).Get(), last) {
		t.Fatal("model settings retry did not survive reopen")
	}
}

func TestLocaleUpdateDoesNotReplaceProvidersOrReturnSecrets(t *testing.T) {
	dir := t.TempDir()
	cfg := config.NewStore(dir)
	api := New(room.NewService(t.TempDir(), nil), nil, cfg)
	if err := cfg.Save(model.LocalConfig{Locale: "zh", OpenAIEndpoints: []model.OpenAIEndpoint{
		{ID: "newest", BaseURL: "https://example.invalid", APIKey: "fixture", Models: []string{"a", "b"}},
	}}); err != nil {
		t.Fatal(err)
	}
	want := cfg.Get()
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{}`, 400},
		{`{"locale":"unknown"}`, 400},
		{`{"locale":"en","openai_endpoints":[]}`, 200},
	} {
		res := httptest.NewRecorder()
		api.ServeHTTP(res, httptest.NewRequest(http.MethodPut, "/api/config/locale", strings.NewReader(tc.body)))
		if res.Code != tc.status {
			t.Fatalf("locale update status %d, want %d", res.Code, tc.status)
		}
		if tc.status == 200 {
			want.Locale = "en"
			if strings.TrimSpace(res.Body.String()) != `{"locale":"en"}` {
				t.Fatal("expected only the updated locale")
			}
		}
		if !reflect.DeepEqual(config.NewStore(dir).Get(), want) || !reflect.DeepEqual(cfg.Get(), want) {
			t.Fatal("language update lost provider settings or saved an invalid locale")
		}
	}
}
