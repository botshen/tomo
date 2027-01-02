package room

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"tomo.dev/core/internal/model"
)

const (
	// Hard cap for Tier A inline shared context core (DeepSeek D3-T1C guard).
	// Intersections exceeding this threshold automatically downgrade to pure
	// Tier B Manifest so shared packs never inflate uncached input tokens.
	contextPackTierAMaxBytes    = 24 * 1024
	contextPackManifestMaxBytes = 4 * 1024
	contextPackDefaultTTL       = 30 * time.Minute
)

type packEntry struct {
	Key       string `json:"key"`
	SourceDir string `json:"source_dir,omitempty"`
	RoomID    string `json:"room_id,omitempty"`
	MessageID string `json:"message_id,omitempty"`
	Author    string `json:"author,omitempty"`
	Text      string `json:"text"`
	Bytes     int    `json:"bytes"`
	SHA256    string `json:"sha256"`
}

type ContextPack struct {
	ID            string      `json:"id"`
	RootID        string      `json:"root_id"`
	ProjectDir    string      `json:"project_dir,omitempty"`
	TierAInline   bool        `json:"tier_a_inline"`
	TotalBytes    int         `json:"total_bytes"`
	SharedEntries []packEntry `json:"shared_entries"`
	CreatedAt     time.Time   `json:"created_at"`
	Revoked       bool        `json:"-"`
}

// ContextPackStore manages ephemeral rebuildable read-only context packs under
// stateDir/context-packs/ (never in WorkDir, never in persistedState).
type ContextPackStore struct {
	dir   string
	ttl   time.Duration
	nowFn func() time.Time

	mu      sync.Mutex
	packs   map[string]*ContextPack
	revoked map[string]bool
}

func newContextPackStore(stateDir string, nowFn func() time.Time) *ContextPackStore {
	base := ""
	if stateDir != "" {
		base = filepath.Join(stateDir, "context-packs")
	}
	return &ContextPackStore{
		dir:     base,
		ttl:     contextPackDefaultTTL,
		nowFn:   nowFn,
		packs:   make(map[string]*ContextPack),
		revoked: make(map[string]bool),
	}
}

func (c *ContextPackStore) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

// BuildSharedRefPack identifies references shared by >= 2 read-only tasks in a
// parallel batch under the same RootID and unrevoked ProjectDir. If the shared
// core exceeds contextPackTierAMaxBytes, TierAInline is automatically set false
// (pure Tier B manifest downgrade).
func (c *ContextPackStore) BuildSharedRefPack(rootID, projectDir string, taskRefs [][]model.Reference) *ContextPack {
	if c == nil || rootID == "" || len(taskRefs) < 2 {
		return nil
	}
	canonDir := canonicalDirKey(projectDir)
	counts := make(map[string]int)
	byKey := make(map[string]model.Reference)
	for _, refs := range taskRefs {
		seen := make(map[string]bool, len(refs))
		for _, r := range refs {
			key := r.RoomID + ":" + r.MessageID
			if key == ":" || seen[key] {
				continue
			}
			seen[key] = true
			counts[key]++
			byKey[key] = r
		}
	}
	var keys []string
	for key, n := range counts {
		if n >= 2 {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	slices.Sort(keys)

	entries := make([]packEntry, 0, len(keys))
	totalBytes := 0
	h := sha256.New()
	_, _ = h.Write([]byte(rootID + "\x00" + canonDir + "\x00"))
	for _, key := range keys {
		ref := byKey[key]
		sum := sha256.Sum256([]byte(ref.Text))
		hexSum := hex.EncodeToString(sum[:])
		entries = append(entries, packEntry{
			Key:       key,
			SourceDir: canonDir,
			RoomID:    ref.RoomID,
			MessageID: ref.MessageID,
			Author:    ref.Author,
			Text:      ref.Text,
			Bytes:     len(ref.Text),
			SHA256:    hexSum[:12],
		})
		totalBytes += len(ref.Text)
		_, _ = h.Write([]byte(key + ":" + hexSum + "\n"))
	}

	packID := "pack_" + hex.EncodeToString(h.Sum(nil))[:16]
	_, fitsTierA := renderTierAString(packID, entries)
	pack := &ContextPack{
		ID:            packID,
		RootID:        rootID,
		ProjectDir:    canonDir,
		TierAInline:   fitsTierA,
		TotalBytes:    totalBytes,
		SharedEntries: entries,
		CreatedAt:     c.now(),
	}

	c.mu.Lock()
	c.gcLocked(pack.CreatedAt)
	if canonDir != "" {
		delete(c.revoked, canonDir)
	}
	c.packs[packID] = pack
	c.mu.Unlock()

	if c.dir != "" {
		if err := os.MkdirAll(c.dir, 0o700); err == nil {
			if raw, err := json.Marshal(pack); err == nil {
				_ = os.WriteFile(filepath.Join(c.dir, packID+".json"), raw, 0o600)
			}
		}
	}
	return pack
}

// renderTierAString renders the exact Tier A serialized text and reports
// whether the complete serialized output (including headers and newlines) fits
// strictly within contextPackTierAMaxBytes.
func renderTierAString(packID string, entries []packEntry) (string, bool) {
	var b strings.Builder
	fmt.Fprintf(&b, "Shared read-only context pack (%s, Tier A inline core, %d items):\n", packID, len(entries))
	for _, e := range entries {
		fmt.Fprintf(&b, "[pack %s/%s] (%s): %s\n", e.RoomID, e.MessageID, e.Author, e.Text)
		if b.Len() > contextPackTierAMaxBytes {
			return "", false
		}
	}
	out := strings.TrimSpace(b.String())
	if len(out) > contextPackTierAMaxBytes {
		return "", false
	}
	return out, true
}

// RenderForConsumer re-validates RootID, ProjectDir, revocation state, and
// caller-visible message keys (fail-closed: empty allowedKeys denies all) before
// emitting either Tier A inline shared core or Tier B manifest. Any revoked
// entry body is dropped completely (never relying on path-only redaction).
func (c *ContextPackStore) RenderForConsumer(packID, rootID, currentProjectDir, revokedDir string, allowedKeys map[string]bool) string {
	if c == nil || packID == "" || rootID == "" || len(allowedKeys) == 0 {
		return ""
	}
	canonCur := canonicalDirKey(currentProjectDir)
	canonRevoked := canonicalDirKey(revokedDir)

	c.mu.Lock()
	c.gcLocked(c.now())
	pack := c.packs[packID]
	if pack == nil || pack.Revoked || pack.RootID != rootID {
		c.mu.Unlock()
		return ""
	}
	if pack.ProjectDir != "" && (canonCur == "" || pack.ProjectDir != canonCur || c.revoked[pack.ProjectDir] || (canonRevoked != "" && pack.ProjectDir == canonRevoked)) {
		c.mu.Unlock()
		return ""
	}
	entries := make([]packEntry, 0, len(pack.SharedEntries))
	for _, e := range pack.SharedEntries {
		if e.SourceDir != "" && (e.SourceDir != canonCur || c.revoked[e.SourceDir] || (canonRevoked != "" && e.SourceDir == canonRevoked)) {
			continue // Drop entire revoked entry body.
		}
		// Fail-closed visibility check: every entry must have non-empty RoomID
		// and MessageID explicitly present in caller's allowedKeys.
		if e.RoomID == "" || e.MessageID == "" || !allowedKeys[e.RoomID+":"+e.MessageID] {
			continue
		}
		entries = append(entries, e)
	}
	tierA := pack.TierAInline
	c.mu.Unlock()

	if len(entries) == 0 {
		return ""
	}

	if tierA {
		if rendered, ok := renderTierAString(packID, entries); ok {
			return rendered
		}
	}

	// Tier B Manifest fallback when serialized Tier A exceeds hard cap.
	var b strings.Builder
	fmt.Fprintf(&b, "Shared context manifest (%s, Tier B lazy manifest, %d items):\n", packID, len(entries))
	for _, e := range entries {
		line := fmt.Sprintf("- %s/%s (%s, %dB, sha=%s)\n", e.RoomID, e.MessageID, e.Author, e.Bytes, e.SHA256)
		if b.Len()+len(line) > contextPackManifestMaxBytes {
			b.WriteString("…[manifest truncated]\n")
			break
		}
		b.WriteString(line)
	}
	return strings.TrimSpace(b.String())
}

// CleanupRoot removes all context packs belonging to a finished root run.
func (c *ContextPackStore) CleanupRoot(rootID string) {
	if c == nil || rootID == "" {
		return
	}
	var files []string
	c.mu.Lock()
	for id, pack := range c.packs {
		if pack.RootID == rootID {
			pack.Revoked = true
			if c.dir != "" {
				files = append(files, filepath.Join(c.dir, id+".json"))
			}
			delete(c.packs, id)
		}
	}
	c.mu.Unlock()
	for _, f := range files {
		_ = os.Remove(f)
	}
}

// InvalidateDir drops all cached context packs sourced from dir immediately.
func (c *ContextPackStore) InvalidateDir(dir string) {
	if c == nil || strings.TrimSpace(dir) == "" {
		return
	}
	canon := canonicalDirKey(dir)
	var files []string
	c.mu.Lock()
	c.revoked[canon] = true
	for id, pack := range c.packs {
		if pack.ProjectDir == canon {
			pack.Revoked = true
			if c.dir != "" {
				files = append(files, filepath.Join(c.dir, id+".json"))
			}
			delete(c.packs, id)
		}
	}
	c.mu.Unlock()
	for _, f := range files {
		_ = os.Remove(f)
	}
}

func (c *ContextPackStore) gcLocked(now time.Time) {
	if c.ttl <= 0 {
		return
	}
	for id, pack := range c.packs {
		if now.Sub(pack.CreatedAt) > c.ttl {
			pack.Revoked = true
			if c.dir != "" {
				_ = os.Remove(filepath.Join(c.dir, id+".json"))
			}
			delete(c.packs, id)
		}
	}
}
