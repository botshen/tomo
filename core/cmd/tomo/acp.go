package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"tomo.dev/core/internal/config"
)

const acpUsage = "usage: tomo acp ls [--json] | add <id> [--name <label>] [--models a,b] -- <program> [args...] | remove <id>"

// The daemon does not offer a remote interface for installing executables.
func cmdACP(args []string) error {
	if len(args) == 0 {
		return errors.New(acpUsage)
	}
	dataDir := os.Getenv("TOMO_DATA_DIR")
	if dataDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dataDir = filepath.Join(home, ".tomo")
	}
	store := config.NewStore(dataDir)
	switch args[0] {
	case "ls", "list":
		flags := flag.NewFlagSet("acp ls", flag.ContinueOnError)
		asJSON := flags.Bool("json", false, "print JSON")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New(acpUsage)
		}
		type summary struct {
			ID        string   `json:"id"`
			Name      string   `json:"name"`
			Models    []string `json:"models"`
			Available bool     `json:"available"`
		}
		listed := []summary{}
		for _, p := range store.ACPPrograms() {
			listed = append(listed, summary{p.ID, p.Name, p.Models, p.Installed()})
			if !*asJSON {
				fmt.Printf("%s\t%s\t%s\tavailable=%t\n", p.ID, p.Name, strings.Join(p.Models, ","), p.Installed())
			}
		}
		if *asJSON {
			return printJSON(listed)
		}
		return nil
	case "add":
		boundary := slices.Index(args, "--")
		if boundary < 2 || boundary+1 >= len(args) {
			return errors.New(acpUsage)
		}
		flags := flag.NewFlagSet("acp add", flag.ContinueOnError)
		name := flags.String("name", args[1], "display name")
		models := flags.String("models", "default", "comma-separated model IDs")
		if err := flags.Parse(args[2:boundary]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New(acpUsage)
		}
		bin, err := exec.LookPath(args[boundary+1])
		if err != nil {
			return err
		}
		absolute, err := filepath.Abs(bin)
		if err != nil {
			return err
		}
		p := config.ACPProgram{ID: args[1], Name: strings.TrimSpace(*name), Command: absolute, Args: args[boundary+2:], Models: strings.Split(*models, ",")}
		for i := range p.Models {
			p.Models[i] = strings.TrimSpace(p.Models[i])
		}
		if err := store.RegisterACP(p); err != nil {
			return err
		}
		fmt.Printf("Registered %s locally. Refresh models in Tomo to create an agent.\n", p.ID)
		return nil
	case "remove":
		if len(args) != 2 {
			return errors.New(acpUsage)
		}
		return store.RemoveACP(args[1])
	}
	return errors.New(acpUsage)
}
