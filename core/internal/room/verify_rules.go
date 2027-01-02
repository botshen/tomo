package room

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
)

// SelectVerifyBasis resolves and validates the verification ground-truth basis
// without holding Service.mu. Executable work cannot self-attest with basis=answer.
func SelectVerifyBasis(hadWork bool, targetDir string, jobCount int, requested string) (string, error) {
	basis := requested
	if basis == "" {
		switch {
		case hadWork && targetDir != "":
			basis = "source"
		case hadWork && jobCount > 0:
			basis = "job"
		default:
			basis = "answer"
		}
	}
	if !slices.Contains([]string{"answer", "source", "job"}, basis) || basis == "source" && targetDir == "" || basis == "job" && jobCount == 0 {
		return "", ErrInvalid
	}
	if basis == "answer" && hadWork && (targetDir != "" || jobCount > 0) {
		return "", fmt.Errorf("%w: delegated or executed work cannot be self-attested with basis=answer; use basis=source or basis=job", ErrDenied)
	}
	return basis, nil
}

// ValidateVerifyReport checks structural validity of a reviewer's report and
// citations as a pure function with no Service dependency.
func ValidateVerifyReport(basis, verdict, summary, candidate string, evidence []model.Evidence, jobs []model.TerminalJob) error {
	if summary == "" || !slices.Contains([]string{"pass", "revise", "blocked"}, verdict) || len(evidence) > 6 || (verdict != "blocked" && len(evidence) == 0) {
		return fmt.Errorf("%w: provide a summary and 1-6 concrete citations for pass or revise", ErrInvalid)
	}
	if basis == "job" && verdict == "pass" {
		if len(jobs) == 0 || slices.ContainsFunc(jobs, func(job model.TerminalJob) bool {
			return job.Status != "done" || job.ExitCode != 0
		}) {
			return fmt.Errorf("%w: the job set includes unsuccessful or incomplete commands", ErrInvalid)
		}
	}
	for i, proof := range evidence {
		n := utf8.RuneCountInString(strings.TrimSpace(proof.Contains))
		if slices.Contains(evidence[:i], proof) || n > 200 || strings.ContainsAny(proof.Contains, "\r\n\x00") {
			return ErrInvalid
		}
		switch basis {
		case "source":
			if proof.Path == "" || len(proof.Path) > 400 || strings.ContainsAny(proof.Path, "\r\n\x00") || proof.Line <= 0 || proof.JobID != "" || n < 3 {
				return fmt.Errorf("%w: cite path, line and a literal fragment from that line", ErrInvalid)
			}
		case "answer":
			if proof.Path != "" || proof.Line != 0 || proof.JobID != "" || n < 3 || !strings.Contains(candidate, proof.Contains) {
				return fmt.Errorf("%w: quote the candidate literally", ErrInvalid)
			}
		case "job":
			if proof.JobID == "" || proof.Path != "" || proof.Line != 0 || proof.Contains != "" || !slices.ContainsFunc(jobs, func(j model.TerminalJob) bool {
				return j.ID == proof.JobID && (j.Status == "done" && j.ExitCode == 0 || j.Status == "error" && verdict != "pass")
			}) {
				return fmt.Errorf("%w: job outcome does not support this verdict", ErrInvalid)
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}
