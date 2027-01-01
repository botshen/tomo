package room

import (
	"strings"
	"testing"
)

func TestPromptSourcesAreBoundToStep(t *testing.T) {
	s, rm, calls := setupTeam(t)
	lead := sendLead(t, s, rm, calls)
	sources, err := lead.Team.Invoke("tomo_tasks", []byte(`{"action":"sources"}`))
	if err != nil || !strings.Contains(sources, lead.InputID) || !strings.Contains(sources, "目标 31") {
		t.Fatal(sources, err)
	}
	if _, err := lead.Team.Invoke("tomo_tasks", []byte(`{"action":"sources","run_id":"other"}`)); err == nil {
		t.Fatal("accepted a different run")
	}
	lead.answer("ok")
	awaitRun(t, s, lead.Team.RunID, false)
	if _, err := lead.Team.Invoke("tomo_tasks", []byte(`{"action":"sources"}`)); err == nil {
		t.Fatal("stale step read sources")
	}
}
