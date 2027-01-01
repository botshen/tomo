package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"tomo.dev/core/internal/model"
)

// ACP programs are registered on the user's machine, independently of the
// HTTP-editable preferences. Rooms, task tools, and /api/config can refer
// to an existing enrollment, but can never supply a program or arguments.
type ACPProgram struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Command    string   `json:"command"`
	Args       []string `json:"args,omitempty"`
	Models     []string `json:"models"`
	Enrollment string   `json:"enrollment"`
}

var acpID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)
var ErrACPNotFound = errors.New("ACP program not registered or enrollment changed, select the model again")

func (s *Store) acpPath(id string) (string, error) {
	if s == nil || s.dataDir == "" || !acpID.MatchString(id) {
		return "", errors.New("expected a local ACP id with 1–48 letters, digits, '_' or '-'")
	}
	return filepath.Join(s.dataDir, "acp.d", id+".json"), nil
}

func (a ACPProgram) Endpoint() string { return a.ID + "." + a.Enrollment }

func (a ACPProgram) validate() error {
	if !filepath.IsAbs(a.Command) || strings.ContainsAny(a.Command, "\x00\r\n") {
		return errors.New("expected an absolute executable path")
	}
	if len(a.Args) > 64 || len(a.Name) > 160 || strings.TrimSpace(a.Name) == "" || strings.ContainsAny(a.Name, "\x00\r\n") {
		return errors.New("invalid ACP profile name or argument count")
	}
	if len(a.Models) == 0 || len(a.Models) > 64 {
		return errors.New("expected 1–64 models")
	}
	for _, v := range a.Args {
		if len(v) > 8192 || strings.ContainsRune(v, 0) {
			return errors.New("invalid ACP argument")
		}
	}
	seen := map[string]bool{}
	for _, v := range a.Models {
		if len(v) > 160 || strings.TrimSpace(v) != v || v == "" || strings.ContainsAny(v, "\x00\r\n") || seen[v] {
			return errors.New("expected unique nonblank ACP model IDs")
		}
		seen[v] = true
	}
	return nil
}

func (a ACPProgram) Installed() bool {
	st, err := os.Stat(a.Command)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0
}

const maxACPConfig = 64 << 10

// RegisterACP deliberately never overwrites an existing command. Removing and
// re-registering an ID should not silently redirect existing chats to new code.
func (s *Store) RegisterACP(a ACPProgram) error {
	path, err := s.acpPath(a.ID)
	if err != nil {
		return err
	}
	if a.Name == "" {
		a.Name = a.ID
	}
	if len(a.Models) == 0 {
		a.Models = []string{"default"}
	}
	if err = a.validate(); err != nil {
		return err
	}
	if !a.Installed() {
		return errors.New("ACP executable is not available")
	}
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return err
	}
	a.Enrollment = hex.EncodeToString(nonce[:])
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxACPConfig {
		return errors.New("ACP profile exceeds 64 KiB")
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".acp-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	if err = os.Link(f.Name(), path); errors.Is(err, os.ErrExist) {
		return fmt.Errorf("ACP id %q is already registered", a.ID)
	}
	return err
}

func (s *Store) readACP(id string) (ACPProgram, error) {
	var a ACPProgram
	path, err := s.acpPath(id)
	if err != nil {
		return a, err
	}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxACPConfig || st.Mode().Perm()&0022 != 0 {
		return a, ErrACPNotFound
	}
	f, err := os.Open(path)
	if err != nil {
		return a, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxACPConfig+1))
	if err != nil || len(data) > maxACPConfig || json.Unmarshal(data, &a) != nil || a.ID != id || len(a.Enrollment) != 24 || a.validate() != nil {
		return ACPProgram{}, ErrACPNotFound
	}
	if _, err = hex.DecodeString(a.Enrollment); err != nil {
		return ACPProgram{}, ErrACPNotFound
	}
	return a, nil
}

func (s *Store) RemoveACP(id string) error {
	if _, err := s.readACP(id); err != nil {
		return err
	}
	path, err := s.acpPath(id)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

func (s *Store) ACPPrograms() []ACPProgram {
	if s == nil || s.dataDir == "" {
		return nil
	}
	entries, _ := os.ReadDir(filepath.Join(s.dataDir, "acp.d"))
	var programs []ACPProgram
	for _, f := range entries {
		if id, ok := strings.CutSuffix(f.Name(), ".json"); ok {
			if p, err := s.readACP(id); err == nil {
				programs = append(programs, p)
			}
		}
	}
	return programs
}

func (s *Store) FindACP(endpoint, modelID string) (ACPProgram, error) {
	id, _, ok := strings.Cut(endpoint, ".")
	if !ok {
		return ACPProgram{}, ErrACPNotFound
	}
	a, err := s.readACP(id)
	if err != nil || a.Endpoint() != endpoint || !slices.Contains(a.Models, modelID) {
		return ACPProgram{}, ErrACPNotFound
	}
	if !a.Installed() {
		return ACPProgram{}, fmt.Errorf("ACP %s executable is unavailable", id)
	}
	return a, nil
}

func (s *Store) ACPCatalog() []model.CatalogItem {
	var items []model.CatalogItem
	for _, a := range s.ACPPrograms() {
		if !a.Installed() {
			continue
		}
		for _, m := range a.Models {
			name := a.Name
			if m != "default" {
				name += " · " + m
			}
			items = append(items, model.CatalogItem{
				ID: "acp:" + a.Endpoint() + ":" + m, Name: name, Alias: a.ID, Engine: model.EngineACP, EngineLabel: "ACP · " + a.Name,
				EndpointID: a.Endpoint(), Model: m, Subtitle: "ACP · " + a.ID, AvatarColor: "#0F766E", AvatarGlyph: "◇", Available: true,
			})
		}
	}
	return items
}
