package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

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
	out.OpenAIEndpoints = append([]model.OpenAIEndpoint(nil), s.cfg.OpenAIEndpoints...)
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
	s.cfg = next
	if s.dataDir == "" {
		return nil
	}
	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dataDir, "config.json"), raw, 0o600)
}

func (s *Store) FindOpenAIEndpoint(id string) (model.OpenAIEndpoint, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ep := range s.cfg.OpenAIEndpoints {
		if ep.ID == id {
			return ep, true
		}
	}
	if len(s.cfg.OpenAIEndpoints) > 0 && id == "" {
		return s.cfg.OpenAIEndpoints[0], true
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
