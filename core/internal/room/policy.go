package room

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// RepoPolicy captures repository-level execution guardrails loaded from an
// optional <workDir>/.tomo/policy.json file (inspired by OpenFactory's
// declarative Ask-First and command policy gates).
type RepoPolicy struct {
	Active         bool     `json:"active"`
	Source         string   `json:"source,omitempty"`
	AskFirst       []string `json:"ask_first,omitempty"`
	DenyCommands   []string `json:"deny_commands,omitempty"`
	ProtectedPaths []string `json:"protected_paths,omitempty"`
	Rules          []string `json:"rules,omitempty"`
	MaxRepeatSteps int      `json:"max_repeat_steps,omitempty"`
	ParseError     string   `json:"parse_error,omitempty"`
}

func cleanPolicyList(items []string, limit int) []string {
	var out []string
	seen := make(map[string]bool, len(items))
	for _, raw := range items {
		s := strings.TrimSpace(raw)
		if s == "" || len(s) > 200 || seen[strings.ToLower(s)] {
			continue
		}
		seen[strings.ToLower(s)] = true
		out = append(out, s)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// LoadRepoPolicy safely reads <workDir>/.tomo/policy.json without following
// symlinks or escaping workDir. Missing files return an inactive policy;
// malformed files fail closed by setting Active=true and ParseError.
func LoadRepoPolicy(workDir string) RepoPolicy {
	if workDir == "" || !filepath.IsAbs(workDir) {
		return RepoPolicy{}
	}
	root, err := os.OpenRoot(workDir)
	if err != nil {
		return RepoPolicy{}
	}
	defer root.Close()
	dirInfo, err := root.Lstat(".tomo")
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return RepoPolicy{}
	}
	rel := filepath.Join(".tomo", "policy.json")
	fileInfo, err := root.Lstat(rel)
	if err != nil {
		return RepoPolicy{}
	}
	if !fileInfo.Mode().IsRegular() || fileInfo.Mode()&os.ModeSymlink != 0 {
		return RepoPolicy{Active: true, Source: ".tomo/policy.json", ParseError: "policy.json must be a regular non-symlink file"}
	}
	const maxPolicyBytes = 64 << 10
	if fileInfo.Size() > maxPolicyBytes {
		return RepoPolicy{Active: true, Source: ".tomo/policy.json", ParseError: "policy.json exceeds 64 KiB limit"}
	}
	f, err := root.Open(rel)
	if err != nil {
		return RepoPolicy{Active: true, Source: ".tomo/policy.json", ParseError: "cannot read policy.json"}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPolicyBytes+1))
	if err != nil || len(data) > maxPolicyBytes {
		return RepoPolicy{Active: true, Source: ".tomo/policy.json", ParseError: "cannot read policy.json"}
	}
	var parsed struct {
		AskFirst       []string `json:"ask_first"`
		DenyCommands   []string `json:"deny_commands"`
		ProtectedPaths []string `json:"protected_paths"`
		Rules          []string `json:"rules"`
		MaxRepeatSteps int      `json:"max_repeat_steps"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return RepoPolicy{Active: true, Source: ".tomo/policy.json", ParseError: "invalid JSON in .tomo/policy.json"}
	}
	policy := RepoPolicy{
		Active:         true,
		Source:         ".tomo/policy.json",
		AskFirst:       cleanPolicyList(parsed.AskFirst, 64),
		DenyCommands:   cleanPolicyList(parsed.DenyCommands, 64),
		ProtectedPaths: cleanPolicyList(parsed.ProtectedPaths, 64),
		Rules:          cleanPolicyList(parsed.Rules, 32),
		MaxRepeatSteps: max(0, min(parsed.MaxRepeatSteps, 32)),
	}
	if len(policy.AskFirst) == 0 && len(policy.DenyCommands) == 0 && len(policy.ProtectedPaths) == 0 && len(policy.Rules) == 0 && policy.MaxRepeatSteps == 0 {
		policy.Active = false
	}
	return policy
}

// HasCommandGates reports whether command-level policy gates (deny, ask-first,
// protected paths, or a fail-closed parse error) are active.
func (p RepoPolicy) HasCommandGates() bool {
	return p.Active && (p.ParseError != "" || len(p.DenyCommands) > 0 || len(p.AskFirst) > 0 || len(p.ProtectedPaths) > 0)
}

// normalizePolicyText collapses shell quoting, escapes, and whitespace runs so
// trivial obfuscation like "git\tpush" or `git "push"` still matches patterns.
func normalizePolicyText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch r {
		case '"', '\'', '\\':
			continue
		case ' ', '\t', '\r', '\n':
			if !inSpace && b.Len() > 0 {
				b.WriteByte(' ')
				inSpace = true
			}
		default:
			b.WriteRune(r)
			inSpace = false
		}
	}
	return strings.TrimSpace(b.String())
}

func matchesPolicyPattern(rawLower, normalized, pat string) bool {
	patLower := strings.ToLower(strings.TrimSpace(pat))
	if patLower == "" {
		return false
	}
	if strings.Contains(rawLower, patLower) {
		return true
	}
	patNorm := normalizePolicyText(pat)
	return patNorm != "" && strings.Contains(normalized, patNorm)
}

// EvaluateCommand classifies a shell command against the repository policy:
// "deny" (hard block), "ask" (must obtain human approval), or "allow".
func (p RepoPolicy) EvaluateCommand(command string) (decision, matched string) {
	if !p.Active {
		return "allow", ""
	}
	if p.ParseError != "" {
		return "ask", p.ParseError
	}
	lower := strings.ToLower(strings.TrimSpace(command))
	normalized := normalizePolicyText(command)
	for _, pat := range p.DenyCommands {
		if matchesPolicyPattern(lower, normalized, pat) {
			return "deny", pat
		}
	}
	for _, pat := range p.AskFirst {
		if matchesPolicyPattern(lower, normalized, pat) {
			return "ask", pat
		}
	}
	for _, path := range p.ProtectedPaths {
		if matchesPolicyPattern(lower, normalized, path) {
			return "ask", path
		}
	}
	return "allow", ""
}

// PromptRules returns concise, prompt-safe policy reminders injected into the
// agent system instructions whenever .tomo/policy.json is active.
func (p RepoPolicy) PromptRules() []string {
	if !p.Active || p.ParseError != "" {
		return nil
	}
	var out []string
	out = append(out, p.Rules...)
	if len(p.DenyCommands) > 0 {
		out = append(out, "Never run denied commands: "+strings.Join(p.DenyCommands, ", "))
	}
	if len(p.AskFirst) > 0 {
		out = append(out, "Always ask user approval before: "+strings.Join(p.AskFirst, ", "))
	}
	if len(p.ProtectedPaths) > 0 {
		out = append(out, "Protected paths requiring approval: "+strings.Join(p.ProtectedPaths, ", "))
	}
	if p.MaxRepeatSteps > 0 {
		out = append(out, fmt.Sprintf("Stop and wrap up if repeating the same tool call more than %d times", p.MaxRepeatSteps))
	}
	return out
}

// RoomPolicy returns the active .tomo/policy.json configuration for a room's workspace.
func (s *Service) RoomPolicy(roomID string) (RepoPolicy, error) {
	s.mu.RLock()
	rm, ok := s.rooms[roomID]
	s.mu.RUnlock()
	if !ok {
		return RepoPolicy{}, ErrRoomNotFound
	}
	return LoadRepoPolicy(rm.WorkDir), nil
}
