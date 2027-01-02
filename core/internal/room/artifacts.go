package room

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	artifactInlineThreshold = 4096
	artifactDefaultTTL      = 30 * time.Minute
	artifactDefaultLimit    = 120
	artifactMaxLimit        = 1000
)

type artifactMeta struct {
	ID        string
	RootID    string
	SourceDir string
	RoomID    string
	ToolName  string
	Bytes     int
	Lines     int
	SHA256    string
	FilePath  string
	Inline    string // used only when stateDir == "" (in-memory service)
	CreatedAt time.Time
	Revoked   bool
}

// ArtifactStore holds oversized tool outputs outside the workspace (under
// stateDir/tool-artifacts/<rootID>/) so multi-round prompts stay compact while
// enforcing RootID, SourceDir, revocation, and TTL checks on every read.
type ArtifactStore struct {
	dir   string
	ttl   time.Duration
	nowFn func() time.Time

	mu      sync.Mutex
	items   map[string]*artifactMeta
	revoked map[string]bool // canonicalized revoked SourceDir set
}

func newArtifactStore(stateDir string, nowFn func() time.Time) *ArtifactStore {
	base := ""
	if stateDir != "" {
		base = filepath.Join(stateDir, "tool-artifacts")
	}
	return &ArtifactStore{
		dir:     base,
		ttl:     artifactDefaultTTL,
		nowFn:   nowFn,
		items:   make(map[string]*artifactMeta),
		revoked: make(map[string]bool),
	}
}

func (a *ArtifactStore) now() time.Time {
	if a.nowFn != nil {
		return a.nowFn()
	}
	return time.Now()
}

func canonicalDirKey(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	cleaned := filepath.Clean(dir)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil && resolved != "" {
		return resolved
	}
	return cleaned
}

// Put stores content when it exceeds artifactInlineThreshold and returns the
// compact inline stub (or the original content unchanged when <= threshold).
func (a *ArtifactStore) Put(rootID, roomID, sourceDir, toolName, content string, isTerminal bool) (string, string, bool) {
	if a == nil || len(content) <= artifactInlineThreshold || rootID == "" {
		return content, "", false
	}
	canonDir := canonicalDirKey(sourceDir)
	sum := sha256.Sum256([]byte(content))
	hashHex := hex.EncodeToString(sum[:])
	// Scope artifact ID by RootID + canonical SourceDir + content hash so
	// identical content in different roots or workspaces never collides.
	idHash := sha256.Sum256([]byte(rootID + "\x00" + canonDir + "\x00" + hashHex))
	id := "art_" + hex.EncodeToString(idHash[:])[:16]
	lines := strings.Count(content, "\n") + 1
	now := a.now()

	var filePath string
	inline := ""
	if a.dir != "" {
		rootDir := filepath.Join(a.dir, rootID)
		if err := os.MkdirAll(rootDir, 0o700); err == nil {
			p := filepath.Join(rootDir, id+".txt")
			if err := os.WriteFile(p, []byte(content), 0o600); err == nil {
				filePath = p
			} else {
				inline = content
			}
		} else {
			inline = content
		}
	} else {
		inline = content
	}

	meta := &artifactMeta{
		ID:        id,
		RootID:    rootID,
		SourceDir: canonDir,
		RoomID:    roomID,
		ToolName:  toolName,
		Bytes:     len(content),
		Lines:     lines,
		SHA256:    hashHex,
		FilePath:  filePath,
		Inline:    inline,
		CreatedAt: now,
	}

	a.mu.Lock()
	a.gcLocked(now)
	if canonDir != "" {
		// A fresh capture under a currently authorized directory clears any
		// historical revocation entry for that path only for new artifacts;
		// previously created artifacts keep their own Revoked flag.
		delete(a.revoked, canonDir)
	}
	a.items[id] = meta
	a.mu.Unlock()

	return formatArtifactStub(meta, content, isTerminal), id, true
}

// Read returns paginated numbered lines from an artifact after verifying
// RootID ownership, workspace authorization, non-revocation, and TTL.
func (a *ArtifactStore) Read(id, rootID, currentProjectDir string, startLine, limit int) (string, error) {
	if a == nil || id == "" || rootID == "" {
		return "", ErrDenied
	}
	canonCur := canonicalDirKey(currentProjectDir)
	now := a.now()

	a.mu.Lock()
	a.gcLocked(now)
	meta := a.items[id]
	if meta == nil || meta.Revoked {
		a.mu.Unlock()
		return "", ErrDenied
	}
	if meta.RootID != rootID {
		a.mu.Unlock()
		return "", ErrDenied
	}
	if meta.SourceDir != "" && (canonCur == "" || meta.SourceDir != canonCur || a.revoked[meta.SourceDir]) {
		a.mu.Unlock()
		return "", ErrDenied
	}
	filePath, inline := meta.FilePath, meta.Inline
	a.mu.Unlock()

	var raw string
	if filePath != "" {
		data, err := os.ReadFile(filePath)
		if err != nil {
			return "", errors.New("artifact unavailable or expired")
		}
		raw = string(data)
	} else {
		raw = inline
	}

	if startLine <= 0 {
		startLine = 1
	}
	if limit <= 0 {
		limit = artifactDefaultLimit
	}
	if limit > artifactMaxLimit {
		limit = artifactMaxLimit
	}

	allLines := strings.Split(raw, "\n")
	if startLine > len(allLines) {
		return "(no results)", nil
	}
	end := min(len(allLines), startLine-1+limit)
	var out strings.Builder
	for i := startLine - 1; i < end; i++ {
		line := allLines[i]
		if len(line) > 1200 {
			line = strings.ToValidUTF8(line[:1200], "") + "…"
		}
		fmt.Fprintf(&out, "%d:%s\n", i+1, line)
		if out.Len() >= artifactInlineThreshold {
			end = i + 1
			break
		}
	}
	if end < len(allLines) {
		fmt.Fprintf(&out, "[artifact %s truncated at line %d/%d: continue with line=%d, limit=%d]\n", id, end, len(allLines), end+1, limit)
	}
	return out.String(), nil
}

// InvalidateDir immediately revokes and deletes all artifacts originating from dir.
func (a *ArtifactStore) InvalidateDir(dir string) {
	if a == nil || strings.TrimSpace(dir) == "" {
		return
	}
	canon := canonicalDirKey(dir)
	var toRemove []string
	a.mu.Lock()
	a.revoked[canon] = true
	for id, meta := range a.items {
		if meta.SourceDir == canon {
			meta.Revoked = true
			if meta.FilePath != "" {
				toRemove = append(toRemove, meta.FilePath)
			}
			delete(a.items, id)
		}
	}
	a.mu.Unlock()
	for _, p := range toRemove {
		_ = os.Remove(p)
	}
}

// CleanupRoot removes all artifacts belonging to a finished root run.
func (a *ArtifactStore) CleanupRoot(rootID string) {
	if a == nil || rootID == "" {
		return
	}
	a.mu.Lock()
	for id, meta := range a.items {
		if meta.RootID == rootID {
			meta.Revoked = true
			delete(a.items, id)
		}
	}
	a.mu.Unlock()
	if a.dir != "" {
		_ = os.RemoveAll(filepath.Join(a.dir, rootID))
	}
}

func (a *ArtifactStore) gcLocked(now time.Time) {
	if a.ttl <= 0 {
		return
	}
	for id, meta := range a.items {
		if now.Sub(meta.CreatedAt) > a.ttl {
			meta.Revoked = true
			if meta.FilePath != "" {
				_ = os.Remove(meta.FilePath)
			}
			delete(a.items, id)
		}
	}
}

func formatArtifactStub(meta *artifactMeta, raw string, isTerminal bool) string {
	var b strings.Builder
	if isTerminal {
		head := takeUTF8Prefix(raw, 400)
		tail := takeUTF8Suffix(raw, 1200)
		b.WriteString(head)
		b.WriteString("\n…[中间输出已省略]…\n")
		b.WriteString(tail)
	} else {
		b.WriteString(takeUTF8Prefix(raw, 1200))
	}
	fmt.Fprintf(&b, "\n[artifact_id=%s bytes=%d lines=%d sha256=%s; use tomo_files(action=\"read\", artifact_id=%q, line=1, limit=120) to inspect more]\n",
		meta.ID, meta.Bytes, meta.Lines, meta.SHA256[:12], meta.ID)
	return b.String()
}

func takeUTF8Prefix(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	return strings.ToValidUTF8(s[:maxBytes], "")
}

func takeUTF8Suffix(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	return strings.ToValidUTF8(s[len(s)-maxBytes:], "")
}
