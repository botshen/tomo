package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"tomo.dev/core/internal/localfile"
	"tomo.dev/core/internal/model"
)

// Store manages user-local configuration under <dataDir>/config.json.
type Store struct {
	mu      sync.RWMutex
	dataDir string
	cfg     model.LocalConfig
}

func NewStore(dataDir string) *Store {
	s := &Store{
		dataDir: dataDir,
		cfg:     model.LocalConfig{Locale: "zh"},
	}
	s.load()
	return s
}

func (s *Store) Get() model.LocalConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := s.cfg
	out.OpenAIEndpoints = slices.Clone(s.cfg.OpenAIEndpoints)
	for i := range out.OpenAIEndpoints {
		out.OpenAIEndpoints[i].Models = slices.Clone(out.OpenAIEndpoints[i].Models)
	}
	return out
}

func (s *Store) Save(next model.LocalConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next.Locale != "en" {
		next.Locale = "zh"
	}
	cleaned := make([]model.OpenAIEndpoint, 0, len(next.OpenAIEndpoints))
	for _, ep := range next.OpenAIEndpoints {
		ep.Name = strings.TrimSpace(ep.Name)
		ep.BaseURL = strings.TrimRight(strings.TrimSpace(ep.BaseURL), "/")
		ep.APIKey = strings.TrimSpace(ep.APIKey)
		if ep.Harness != "pi" && ep.Harness != "chat" {
			ep.Harness = ""
		}
		if ep.BaseURL == "" {
			continue
		}
		if ep.ID == "" {
			ep.ID = strings.ToLower(strings.ReplaceAll(ep.Name, " ", "-"))
		}
		if ep.ID == "" {
			ep.ID = "openai-custom"
		}
		var mods []string
		for _, m := range ep.Models {
			if m = strings.TrimSpace(m); m != "" {
				mods = append(mods, m)
			}
		}
		if len(mods) == 0 {
			mods = []string{"gpt-4o-mini"}
		}
		ep.Models = mods
		cleaned = append(cleaned, ep)
	}
	next.OpenAIEndpoints = cleaned
	return s.persistLocked(next)
}

// SetLocale updates the latest configuration in place. No provider values
// from an older view of the settings are read back from the client.
func (s *Store) SetLocale(locale string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg
	next.Locale = locale
	return s.persistLocked(next)
}

func (s *Store) persistLocked(next model.LocalConfig) error {
	if err := localfile.WriteJSON(s.dataDir, "config.json", next, "  "); err != nil {
		return err
	}
	s.cfg = next
	return nil
}

func (s *Store) FindOpenAIEndpoint(id string) (model.OpenAIEndpoint, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ep := range s.cfg.OpenAIEndpoints {
		if ep.ID == id {
			ep.Models = slices.Clone(ep.Models)
			return ep, true
		}
	}
	if len(s.cfg.OpenAIEndpoints) > 0 && id == "" {
		ep := s.cfg.OpenAIEndpoints[0]
		ep.Models = slices.Clone(ep.Models)
		return ep, true
	}
	return model.OpenAIEndpoint{}, false
}

func (s *Store) load() {
	if s.dataDir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.dataDir, "config.json"))
	if err != nil {
		return
	}
	var cfg model.LocalConfig
	if err := json.Unmarshal(raw, &cfg); err == nil {
		if cfg.Locale == "" {
			cfg.Locale = "zh"
		}
		s.cfg = cfg
	}
}
