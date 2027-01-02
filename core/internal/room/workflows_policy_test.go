package room

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowsBuiltinAndProjectMarkdown(t *testing.T) {
	dir := t.TempDir()
	wfDir := filepath.Join(dir, ".tomo", "workflows")
	if err := os.MkdirAll(wfDir, 0o700); err != nil {
		t.Fatal(err)
	}
	md := "---\ntitle: 发布前检查\ndescription: 检查构建、测试与文档\nmode: review\ntags: [release, qa]\n---\n请依次检查构建产物、单测与变更日志。\n"
	if err := os.WriteFile(filepath.Join(wfDir, "release.md"), []byte(md), 0o600); err != nil {
		t.Fatal(err)
	}
	// Heading fallback without frontmatter.
	if err := os.WriteFile(filepath.Join(wfDir, "hotfix.md"), []byte("# 紧急热修\n先定位根因再修。\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Symlink must be ignored.
	outside := filepath.Join(t.TempDir(), "secret.md")
	_ = os.WriteFile(outside, []byte("# Secret\nsecret\n"), 0o600)
	_ = os.Symlink(outside, filepath.Join(wfDir, "escape.md"))

	items := LoadWorkflows(dir)
	if len(items) != 6 {
		t.Fatalf("expected 2 project + 4 builtin workflows, got %d", len(items))
	}
	if items[0].ID != "project:hotfix" || items[0].Title != "紧急热修" || items[0].Source != "project" {
		t.Fatalf("unexpected first workflow: %+v", items[0])
	}
	if items[1].ID != "project:release" || items[1].Title != "发布前检查" || items[1].Mode != "review" || len(items[1].Tags) != 2 {
		t.Fatalf("unexpected second workflow: %+v", items[1])
	}
	for _, item := range items {
		if strings.Contains(item.Prompt, "secret") {
			t.Fatalf("symlink workflow leaked: %+v", item)
		}
	}
}

func TestRepoPolicyEvaluatesAndEnforcesTerminalGates(t *testing.T) {
	s, rm, calls := setupTeam(t)
	if err := s.SetTerminalAccess(rm.ID, true); err != nil {
		t.Fatal(err)
	}
	policyDir := filepath.Join(rm.WorkDir, ".tomo")
	if err := os.MkdirAll(policyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	policyJSON := `{
		"ask_first": ["git push", "deploy"],
		"deny_commands": ["rm -rf /", "force-push"],
		"protected_paths": ["prod.env"],
		"rules": ["Always run go test before commit"],
		"max_repeat_steps": 3
	}`
	if err := os.WriteFile(filepath.Join(policyDir, "policy.json"), []byte(policyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	gotPolicy, err := s.RoomPolicy(rm.ID)
	if err != nil || !gotPolicy.Active || len(gotPolicy.AskFirst) != 2 || len(gotPolicy.DenyCommands) != 2 || gotPolicy.MaxRepeatSteps != 3 {
		t.Fatalf("unexpected policy: %+v err=%v", gotPolicy, err)
	}
	// Whitespace/quote obfuscation must still match policy gates.
	for _, obfuscated := range []string{"git\tpush origin main", `git "push" origin main`, "git 'push' origin main"} {
		if d, _ := gotPolicy.EvaluateCommand(obfuscated); d != "ask" {
			t.Fatalf("expected obfuscated command %q to require ask, got %q", obfuscated, d)
		}
	}
	if d, _ := gotPolicy.EvaluateCommand("rm\t-rf  \"/\""); d != "deny" {
		t.Fatalf("expected obfuscated deny command to be denied, got %q", d)
	}

	lead := sendLead(t, s, rm, calls)
	if len(lead.PolicyRules) == 0 || !strings.Contains(strings.Join(lead.PolicyRules, " "), "Always run go test before commit") || lead.PolicyMaxRepeatSteps != 3 {
		t.Fatalf("expected repo policy rules and max_repeat_steps injected into request: rules=%+v maxRepeat=%d", lead.PolicyRules, lead.PolicyMaxRepeatSteps)
	}

	// Interactive shell start must be blocked while command gates are active so
	// agents cannot bypass policy via start + run/send.
	startRaw, _ := json.Marshal(map[string]any{"action": "start", "title": "shell"})
	if _, err := lead.Team.Invoke("tomo_terminal", startRaw); !errors.Is(err, ErrDenied) {
		t.Fatalf("expected interactive start to be denied under active command gates, got %v", err)
	}

	// Denied command must be blocked immediately even with terminal enabled.
	denyRaw, _ := json.Marshal(map[string]any{"action": "exec", "title": "danger", "text": "rm -rf /tmp-test && echo rm -rf /"})
	if _, err := lead.Team.Invoke("tomo_terminal", denyRaw); !errors.Is(err, ErrDenied) {
		t.Fatalf("expected policy deny error, got %v", err)
	}

	// Ask-first command must force human approval even though terminalAsk is false.
	askRaw, _ := json.Marshal(map[string]any{"action": "exec", "title": "push branch", "text": "git push origin feature"})
	receipt, err := lead.Team.Invoke("tomo_terminal", askRaw)
	if err != nil || !strings.Contains(receipt, "approval_id") {
		t.Fatalf("expected approval request for ask_first policy, got receipt=%q err=%v", receipt, err)
	}
	if approvals := s.Approvals(); len(approvals) != 1 || !strings.Contains(approvals[0].Title, "git push") {
		t.Fatalf("expected policy approval entry, got %+v", approvals)
	}
	lead.answer("waiting for approval")
	_, _ = s.Stop(lead.Team.RunID)
	awaitRun(t, s, lead.Team.RunID, false)
}

func TestRepoPolicyMalformedFailsClosed(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".tomo"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".tomo", "policy.json"), []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := LoadRepoPolicy(dir)
	if !p.Active || p.ParseError == "" {
		t.Fatalf("expected active parse error policy: %+v", p)
	}
	decision, _ := p.EvaluateCommand("echo hi")
	if decision != "ask" {
		t.Fatalf("expected malformed policy to fail closed to ask, got %q", decision)
	}
}
