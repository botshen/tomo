package agents

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"tomo.dev/core/internal/localfile"
	"tomo.dev/core/internal/model"
)

var (
	ErrAgentNotFound = errors.New("agent not found")
	ErrSave          = errors.New("could not save agent profiles")
)

// Store manages the user's self-created AI Agent roster in <dataDir>/agents.json.
// Starts completely empty by design — no built-in agents are pre-created.
type Store struct {
	mu      sync.RWMutex
	dataDir string
	items   []model.AgentProfile
}

func NewStore(dataDir string) *Store {
	s := &Store{dataDir: dataDir}
	s.load()
	return s
}

func (s *Store) List() []model.AgentProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := slices.Clone(s.items)
	slices.SortFunc(out, func(a, b model.AgentProfile) int {
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		if a.UpdatedAt.Before(b.UpdatedAt) {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

func (s *Store) Get(id string) (model.AgentProfile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, a := range s.items {
		if a.ID == id {
			return a, true
		}
	}
	return model.AgentProfile{}, false
}

func (s *Store) Create(in model.AgentProfile) (model.AgentProfile, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return model.AgentProfile{}, errors.New("agent name is required")
	}
	if in.Engine == "" {
		return model.AgentProfile{}, errors.New("agent engine is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	a := model.AgentProfile{
		ID:          newID(),
		Name:        name,
		Engine:      in.Engine,
		EndpointID:  strings.TrimSpace(in.EndpointID),
		Model:       strings.TrimSpace(in.Model),
		Effort:      strings.TrimSpace(in.Effort),
		Soul:        strings.TrimSpace(in.Soul),
		AvatarColor: cmp.Or(strings.TrimSpace(in.AvatarColor), paletteColor(len(s.items))),
		AvatarGlyph: cmp.Or(strings.TrimSpace(in.AvatarGlyph), paletteGlyph(len(s.items))),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.saveLocked(append(s.items, a)); err != nil {
		return model.AgentProfile{}, err
	}
	return a, nil
}

func (s *Store) Update(id string, in model.AgentProfile) (model.AgentProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			next := slices.Clone(s.items)
			if n := strings.TrimSpace(in.Name); n != "" {
				next[i].Name = n
			}
			if in.Engine != "" {
				next[i].Engine = in.Engine
			}
			next[i].EndpointID = strings.TrimSpace(in.EndpointID)
			next[i].Model = strings.TrimSpace(in.Model)
			next[i].Effort = strings.TrimSpace(in.Effort)
			next[i].Soul = strings.TrimSpace(in.Soul)
			if c := strings.TrimSpace(in.AvatarColor); c != "" {
				next[i].AvatarColor = c
			}
			if g := strings.TrimSpace(in.AvatarGlyph); g != "" {
				next[i].AvatarGlyph = g
			}
			next[i].UpdatedAt = time.Now()
			if err := s.saveLocked(next); err != nil {
				return model.AgentProfile{}, err
			}
			return next[i], nil
		}
	}
	return model.AgentProfile{}, ErrAgentNotFound
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := slices.IndexFunc(s.items, func(a model.AgentProfile) bool { return a.ID == id })
	if idx < 0 {
		return ErrAgentNotFound
	}
	return s.saveLocked(slices.Delete(slices.Clone(s.items), idx, idx+1))
}

func (s *Store) load() {
	if s.dataDir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.dataDir, "agents.json"))
	if err != nil {
		return
	}
	var list []model.AgentProfile
	if err := json.Unmarshal(raw, &list); err == nil {
		s.items = list
	}
}

func (s *Store) saveLocked(next []model.AgentProfile) error {
	if err := localfile.WriteJSON(s.dataDir, "agents.json", next, "  "); err != nil {
		return ErrSave
	}
	s.items = next
	return nil
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "agt_" + hex.EncodeToString(b[:])
}

func paletteColor(i int) string {
	colors := []string{"#10B981", "#3B82F6", "#F97316", "#8B5CF6", "#EC4899", "#0EA5E9", "#14B8A6", "#EAB308"}
	return colors[i%len(colors)]
}

func paletteGlyph(i int) string {
	glyphs := []string{"◉", "✦", "◈", "⬡", "✳", "◎", "●", "★"}
	return glyphs[i%len(glyphs)]
}
