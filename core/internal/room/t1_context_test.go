package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
)

func TestSourceTruePaginationAndArtifactStoreAuthAndRevocation(t *testing.T) {
	stateDir := t.TempDir()
	workDir := t.TempDir()
	var content strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&content, "line-%03d %s\n", i, strings.Repeat("x", 30))
	}
	if err := os.WriteFile(filepath.Join(workDir, "big.txt"), []byte(content.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Direct pagination with line + limit returns exact bounded slice.
	out, err := inspectSource(context.Background(), workDir, false, "", json.RawMessage(`{"action":"read","path":"big.txt","line":10,"limit":5}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "10:line-010") || !strings.Contains(out, "14:line-014") || strings.Contains(out, "15:line-015") {
		t.Fatalf("pagination did not honor limit=5: %s", out)
	}

	// 2. ArtifactStore >4KB stubbing, RootID & SourceDir enforcement, and revocation invalidation.
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store := newArtifactStore(stateDir, func() time.Time { return now })
	stub, artID, stored := store.Put("root_1", "room_1", workDir, "tomo_files", content.String(), false)
	if !stored || artID == "" || !strings.Contains(stub, artID) || len(stub) >= len(content.String()) {
		t.Fatalf("expected compact artifact stub, stored=%v len=%d", stored, len(stub))
	}
	// File must live under stateDir/tool-artifacts, never inside workDir.
	if _, err := os.Stat(filepath.Join(workDir, artID+".txt")); !os.IsNotExist(err) {
		t.Fatal("artifact leaked into project workDir")
	}
	// Valid read succeeds with pagination.
	page, err := store.Read(artID, "root_1", workDir, 20, 3)
	if err != nil || !strings.Contains(page, "20:line-020") || !strings.Contains(page, "22:line-022") || strings.Contains(page, "23:line-023") {
		t.Fatalf("unexpected artifact page: err=%v out=%s", err, page)
	}
	// Cross-root read must be denied.
	if _, err := store.Read(artID, "root_other", workDir, 1, 10); !errors.Is(err, ErrDenied) {
		t.Fatalf("expected cross-root denial, got %v", err)
	}
	// Different workspace must be denied.
	if _, err := store.Read(artID, "root_1", t.TempDir(), 1, 10); !errors.Is(err, ErrDenied) {
		t.Fatalf("expected mismatched workspace denial, got %v", err)
	}
	// Revoking directory invalidates artifact immediately and deletes backing file.
	store.InvalidateDir(workDir)
	if _, err := store.Read(artID, "root_1", workDir, 1, 10); !errors.Is(err, ErrDenied) {
		t.Fatalf("expected revoked workspace denial, got %v", err)
	}
	// TTL expiration removes stale artifacts.
	_, art2, _ := store.Put("root_1", "room_1", workDir, "tomo_files", content.String(), false)
	now = now.Add(artifactDefaultTTL + time.Minute)
	if _, err := store.Read(art2, "root_1", workDir, 1, 10); !errors.Is(err, ErrDenied) {
		t.Fatalf("expected expired artifact denial, got %v", err)
	}
}

func TestContextPackTierADowngradeAndRevocationDropsBody(t *testing.T) {
	stateDir := t.TempDir()
	workDir := t.TempDir()
	store := newContextPackStore(stateDir, time.Now)

	// 1. Small shared intersection -> Tier A inline core.
	smallRef := model.Reference{RoomID: "r1", MessageID: "m1", Author: "You", Text: "shared architecture requirement"}
	uniqueRef := model.Reference{RoomID: "r1", MessageID: "m2", Author: "You", Text: "private to task 1 only"}
	pack := store.BuildSharedRefPack("root_1", workDir, [][]model.Reference{
		{smallRef, uniqueRef},
		{smallRef},
	})
	if pack == nil || !pack.TierAInline || len(pack.SharedEntries) != 1 {
		t.Fatalf("expected 1 shared Tier A entry, got %+v", pack)
	}
	rendered := store.RenderForConsumer(pack.ID, "root_1", workDir, "", map[string]bool{"r1:m1": true})
	if !strings.Contains(rendered, "Tier A inline core") || !strings.Contains(rendered, "shared architecture requirement") {
		t.Fatalf("unexpected Tier A render: %s", rendered)
	}
	// Fail-closed: empty allowedKeys must deny everything.
	if emptyAllowed := store.RenderForConsumer(pack.ID, "root_1", workDir, "", nil); emptyAllowed != "" {
		t.Fatalf("fail-open leak when allowedKeys is empty: %s", emptyAllowed)
	}
	// Consumer without visibility of r1:m1 must NOT receive it.
	if blocked := store.RenderForConsumer(pack.ID, "root_1", workDir, "", map[string]bool{"r1:m_other": true}); blocked != "" {
		t.Fatalf("context pack bypassed message visibility: %s", blocked)
	}
	// Cross-root consumer must NOT receive pack.
	if crossRoot := store.RenderForConsumer(pack.ID, "root_2", workDir, "", map[string]bool{"r1:m1": true}); crossRoot != "" {
		t.Fatalf("context pack leaked across roots: %s", crossRoot)
	}

	// 2. Boundary check: raw text == 24576B (exact 24KB) PLUS headers > 24KB must downgrade to Tier B Manifest!
	boundaryA := model.Reference{RoomID: "r1", MessageID: "m_ba", Author: "You", Text: strings.Repeat("a", 12*1024)}
	boundaryB := model.Reference{RoomID: "r1", MessageID: "m_bb", Author: "You", Text: strings.Repeat("b", 12*1024)}
	boundaryPack := store.BuildSharedRefPack("root_1", workDir, [][]model.Reference{{boundaryA, boundaryB}, {boundaryA, boundaryB}})
	if boundaryPack == nil || boundaryPack.TierAInline {
		t.Fatalf("expected 24KB raw + headers > 24KB serialized to downgrade to Tier B Manifest")
	}
	bManifest := store.RenderForConsumer(boundaryPack.ID, "root_1", workDir, "", map[string]bool{"r1:m_ba": true, "r1:m_bb": true})
	if !strings.Contains(bManifest, "Tier B lazy manifest") || len(bManifest) > contextPackManifestMaxBytes+64 {
		t.Fatalf("expected compact Tier B manifest at 24KB boundary, got len=%d", len(bManifest))
	}

	// 3. Oversized intersection (>24KB hard cap) must downgrade to pure Tier B Manifest.
	hugeText := strings.Repeat("secret-body-line\n", 2000) // ~34KB > 24KB
	bigRef := model.Reference{RoomID: "r1", MessageID: "m_big", Author: "You", Text: hugeText}
	bigPack := store.BuildSharedRefPack("root_1", workDir, [][]model.Reference{{bigRef}, {bigRef}})
	if bigPack == nil || bigPack.TierAInline {
		t.Fatalf("expected >24KB intersection to downgrade to Tier B Manifest, got TierAInline=%v", bigPack != nil && bigPack.TierAInline)
	}
	manifest := store.RenderForConsumer(bigPack.ID, "root_1", workDir, "", map[string]bool{"r1:m_big": true})
	if !strings.Contains(manifest, "Tier B lazy manifest") || strings.Contains(manifest, "secret-body-line") {
		t.Fatalf("Tier B manifest leaked inline body: %s", manifest)
	}

	// 4. Revocation drops entire entry body (not path-only string redaction).
	store.InvalidateDir(workDir)
	if afterRevoke := store.RenderForConsumer(pack.ID, "root_1", workDir, workDir, map[string]bool{"r1:m1": true}); afterRevoke != "" {
		t.Fatalf("revoked workspace still rendered context pack body: %s", afterRevoke)
	}
}

func TestFrozenTerminalPersistsAcrossCheckpointAndClearsOnReadOnlyPaths(t *testing.T) {
	// 1. Checkpoint preserves FrozenTerminal across restart.
	s, rm, calls := setupTeam(t)
	defer s.Shutdown(context.Background())
	if err := s.SetTerminalAccess(rm.ID, true); err != nil {
		t.Fatal(err)
	}
	lead := sendLead(t, s, rm, calls)
	if !lead.Team.FrozenTerminal {
		t.Fatal("expected FrozenTerminal=true when terminal enabled at run start")
	}
	if _, err := lead.Team.Invoke("tomo_ask_user", []byte(`{"question":"confirm?"}`)); err != nil {
		t.Fatal(err)
	}
	lead.answer("")
	q := awaitRun(t, s, lead.Team.RunID, true)
	reloaded := restartAfterCheckpoint(s, calls)
	defer reloaded.Shutdown(context.Background())
	if _, _, err := reloaded.Reply(t.Context(), q.ID, q.Step, "yes"); err != nil {
		t.Fatal(err)
	}
	resumed := calls.next(t)
	if !resumed.Team.FrozenTerminal {
		t.Fatal("expected FrozenTerminal preserved after checkpoint restore")
	}
	// 2. Delegating a read_only child in a terminal-enabled room must clear FrozenTerminal.
	if _, err := resumed.Team.Invoke("tomo_delegate", []byte(`{"tasks":[{"member":"A","title":"ro","prompt":"inspect","context":"empty","read_only":true}]}`)); err != nil {
		t.Fatal(err)
	}
	child := calls.next(t)
	if child.Team.FrozenTerminal || child.Team.CanTerminal {
		t.Fatalf("read_only child leaked FrozenTerminal=%v CanTerminal=%v", child.Team.FrozenTerminal, child.Team.CanTerminal)
	}
	child.answer("ok")
	resumed.answer("waiting")
	awaitRun(t, reloaded, child.Team.RunID, false)
	// Coding profile auto-resumes lead for Step 3 synthesis; FrozenTerminal must remain true.
	step3 := calls.next(t)
	if !step3.Team.FrozenTerminal {
		t.Fatal("expected FrozenTerminal preserved on Step 3 auto-resume")
	}
	step3.answer("final")
	awaitRun(t, reloaded, resumed.Team.RunID, false)
}
