package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"tomo.dev/core/internal/model"
)

func TestACPRegistrationIsLocalAndBoundToEnrollment(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := NewStore(dir)
	p := ACPProgram{ID: "one", Command: exe, Args: []string{"sensitive-argument"}}
	if err := cfg.RegisterACP(p); err != nil {
		t.Fatal(err)
	}
	if err := cfg.RegisterACP(p); err == nil {
		t.Fatal("overwrote an existing program")
	}
	items := cfg.ACPCatalog()
	if len(items) != 1 || items[0].Model != "default" {
		t.Fatal("missing default ACP")
	}
	data, _ := json.Marshal([]any{items, cfg.Get()})
	if strings.Contains(string(data), "sensitive-argument") || strings.Contains(string(data), exe) {
		t.Fatal("command disclosed through config or catalog")
	}
	ref := items[0].EndpointID
	if _, err := cfg.FindACP(ref, "wrong"); !errors.Is(err, ErrACPNotFound) {
		t.Fatal("model not registered", err)
	}
	if err := cfg.Save(model.LocalConfig{Locale: "en"}); err != nil {
		t.Fatal(err)
	}
	got, err := NewStore(dir).FindACP(ref, "default")
	if err != nil || len(got.Args) != 1 || got.Args[0] != "sensitive-argument" {
		t.Fatal("enrollment lost", err)
	}
	if err := cfg.RemoveACP(p.ID); err != nil {
		t.Fatal(err)
	}
	if err := cfg.RegisterACP(p); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.FindACP(ref, "default"); !errors.Is(err, ErrACPNotFound) {
		t.Fatal("old enrollment still bound")
	}
	path, _ := cfg.acpPath("one")
	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	if len(cfg.ACPCatalog()) > 0 {
		t.Fatal("using a writable ACP enrollment")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "config.json"), path); err == nil && cfg.RemoveACP("one") == nil {
		t.Fatal("accepted symlink")
	}
}

func TestMalformedACPRegistrationFailsClosed(t *testing.T) {
	cfg := NewStore(t.TempDir())
	exe, _ := os.Executable()
	for _, p := range []ACPProgram{
		{ID: "../profile", Command: exe}, {ID: "a", Command: "relative"},
		{ID: "a", Command: exe, Args: []string{"bad\x00"}},
		{ID: "a", Command: exe, Models: []string{"dup", "dup"}},
		{ID: "a", Command: exe, Models: []string{"\nname"}},
		{ID: "a", Command: exe, Name: "new\nfield"},
	} {
		if err := cfg.RegisterACP(p); err == nil {
			t.Fatal("accepted invalid profile")
		}
	}
	if _, err := (*Store)(nil).FindACP("missing.id", "model"); !errors.Is(err, ErrACPNotFound) {
		t.Fatal(err)
	}
}
