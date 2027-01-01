package room

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
)

func beginVerification(t *testing.T, basis string) (*Service, controlled, invocation, invocation) {
	t.Helper()
	s, rm, calls := setupTeam(t)
	if basis == "source" {
		if err := exec.Command("git", "init", "-q", "--template=", rm.WorkDir).Run(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(rm.WorkDir, "example.go"), []byte("package fixture\nconst hours=4\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lead := sendLead(t, s, rm, calls)
	if _, err := lead.Team.Invoke("tomo_verify", []byte(`{"action":"start","member":"Lead","criteria":"check","summary":"four hours"}`)); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	raw := []byte(`{"action":"start","member":"A","title":"工时  规则","criteria":"check","summary":"four hours","basis":"` + basis + `"}`)
	if _, err := lead.Team.Invoke("tomo_verify", raw); err != nil {
		t.Fatal(err)
	}
	reviewer := calls.next(t)
	if reviewer.Room.Title != "工时 规则 · 复核 1" || len(reviewer.References) != 0 || reviewer.Team.Phase != "review" || reviewer.Team.CanTerminal || reviewer.Room.SharedTools || reviewer.Team.CanDelegate || reviewer.Room.ID == rm.ID {
		t.Fatal("review is not independent")
	}
	if _, err := s.AgentTool(reviewer.Team.Grant, "tomo_delegate", []byte(`{}`)); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	lead.answer("checking")
	return s, calls, lead, reviewer
}

func TestIndependentVerificationReturnsOnlyAfterRepairAndRecheck(t *testing.T) {
	s, calls, lead, a := beginVerification(t, "answer")
	if _, err := a.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"pass","summary":"OK","evidence":[{"contains":"imaginary"}]}`)); err == nil {
		t.Fatal("accepted a fabricated quote")
	}
	if _, err := a.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"revise","summary":"correct the sum","evidence":[{"contains":"four hours"}]}`)); err != nil {
		t.Fatal(err)
	}
	a.answer("fake pass")
	fix := calls.next(t)
	if fix.Room.Title != "工时 规则 · 修订 1" || fix.Member.Alias != "Lead" || fix.Team.Phase != "revision" || !strings.Contains(fix.Prompt, "correct the sum") || !strings.Contains(fix.Prompt, `原文 "four hours"`) || fix.Team.RunID == lead.Team.RunID {
		t.Fatal(fix.Prompt)
	}
	fix.answer("three hours")
	final := calls.next(t)
	if final.Room.Title != "工时 规则 · 复核 2" || final.Member.Alias != "A" || final.Room.ID == a.Room.ID || !strings.Contains(final.Prompt, "three hours") || len(final.References) != 0 || len(calls) > 0 {
		t.Fatal(final.Prompt)
	}
	if _, err := final.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"pass","summary":"actual match","evidence":[{"contains":"three hours"}]}`)); err != nil {
		t.Fatal(err)
	}
	final.answer("")
	joined := calls.next(t)
	if joined.Team.RunID != lead.Team.RunID || !strings.Contains(joined.Prompt, "actual match") || !strings.Contains(joined.Prompt, `原文 "three hours"`) || strings.Contains(joined.Prompt, "fake pass") {
		t.Fatal(joined.Prompt)
	}
	joined.answer("3 h")
	r := awaitRun(t, s, lead.Team.RunID, false)
	if r.Used != 3 || len(r.Children) != 3 {
		t.Fatal(r)
	}
	verdict, _ := s.GetRun(r.Children[2])
	if verdict.Verdict != "pass" || len(verdict.Evidence) != 1 || verdict.Round != 2 {
		t.Fatal(verdict)
	}
	if issues, err := s.Outcomes(lead.Room.ID, true, 10); err != nil || len(issues) != 0 {
		t.Fatal("resolved review marked as a current issue", issues, err)
	}
}

func TestReviewSourceEvidenceAndChanges(t *testing.T) {
	for _, mode := range []string{"real", "wrong_line", "changed", "changed_with_bad_proof", "escape"} {
		t.Run(mode, func(t *testing.T) {
			s, calls, lead, review := beginVerification(t, "source")
			path := "example.go"
			line := "2"
			switch mode {
			case "wrong_line":
				line = "1"
			case "changed", "changed_with_bad_proof":
				if mode == "changed_with_bad_proof" {
					line = "1"
				}
				if err := os.WriteFile(filepath.Join(review.Room.WorkDir, "unrelated.go"), []byte("change"), 0600); err != nil {
					t.Fatal(err)
				}
			case "escape":
				path = "../example.go"
			}
			raw := []byte(`{"action":"report","verdict":"pass","summary":"four","evidence":[{"path":"` + path + `","line":` + line + `,"contains":"hours=4"}]}`)
			for i := 0; i < 2; i++ {
				if _, err := review.Team.Invoke("tomo_verify", raw); err != nil {
					t.Fatal(err)
				}
				review.answer("")
				next := calls.next(t)
				if next.Team.RunID == lead.Team.RunID {
					next.answer("noted")
					break
				}
				if next.Team.RunID != review.Team.RunID || strings.HasPrefix(mode, "changed") || mode == "real" {
					t.Fatal("unexpected second pass", mode, next.Prompt)
				}
				review = next
			}
			awaitRun(t, s, lead.Team.RunID, false)
			r, _ := s.GetRun(review.Team.RunID)
			if mode == "real" {
				if r.Verdict != "pass" || r.Status != model.RunDone || len(r.Evidence) != 1 {
					t.Fatal(r)
				}
			} else if r.Verdict != "blocked" || r.Status != model.RunError || len(r.Evidence) > 0 {
				t.Fatal(r)
			}
		})
	}
}

func TestUnresolvedReviewReturnsAnIssueWithoutRevivingItself(t *testing.T) {
	s, calls, lead, review := beginVerification(t, "answer")
	for i := 0; i < 2; i++ {
		if _, err := review.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"revise","summary":"still too long","evidence":[{"contains":"four hours"}]}`)); err != nil {
			t.Fatal(err)
		}
		review.answer("")
		if i == 0 {
			fix := calls.next(t)
			fix.answer("still four hours")
			review = calls.next(t)
		}
	}
	joined := calls.next(t)
	if joined.Team.RunID != lead.Team.RunID || !strings.Contains(joined.Prompt, "复核未通过") {
		t.Fatal(joined.Prompt)
	}
	joined.answer("not verified")
	r := awaitRun(t, s, lead.Team.RunID, false)
	issues, err := s.Outcomes(lead.Room.ID, true, 10)
	if r.Used != 3 || len(r.Children) != 3 || len(calls) != 0 || err != nil || len(issues) != 1 || issues[0].Failures != 1 {
		t.Fatal(r.Used, r.Children, issues, err)
	}
}

func TestNeverApproveTruncatedRevision(t *testing.T) {
	s, calls, lead, review := beginVerification(t, "answer")
	if _, err := review.Team.Invoke("tomo_verify", []byte(`{"action":"report","verdict":"revise","summary":"fix","evidence":[{"contains":"four hours"}]}`)); err != nil {
		t.Fatal(err)
	}
	review.answer("")
	fix := calls.next(t)
	fix.answer(strings.Repeat("文", maxReviewChars) + "错")
	joined := calls.next(t)
	if joined.Team.RunID != lead.Team.RunID || !strings.Contains(joined.Prompt, "未能全文复核") {
		t.Fatal("oversized answer silently truncated")
	}
	joined.answer("incomplete")
	awaitRun(t, s, lead.Team.RunID, false)
	r, _ := s.GetRun(fix.Team.RunID)
	if r.Verdict != "blocked" || r.NextPhaseID != "" || len(calls) != 0 {
		t.Fatal(r.Verdict, r.NextPhaseID)
	}
}
