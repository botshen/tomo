package runtime

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Older app servers can silently ignore unknown parameters. Use inline
// context unless the server identifies a version with AdditionalContextEntry.
func supportsTurnContext(raw json.RawMessage) bool {
	var init struct{ UserAgent string }
	if json.Unmarshal(raw, &init) != nil {
		return false
	}
	name, version, ok := strings.Cut(init.UserAgent, "/")
	var major, minor, patch int
	if !ok || name == "" || strings.ContainsAny(name, " \t") {
		return false
	}
	n, _ := fmt.Sscanf(version, "%d.%d.%d", &major, &minor, &patch)
	return n == 3 && (major > 0 || major == 0 && minor >= 180)
}

type contextEntry struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

func codexPrompt(req Request, p promptParts, th *codexThreadState, native bool) (string, map[string]contextEntry, int) {
	p.rules = "" // installed once on thread/start
	if !native {
		text := p.delta(th.snapshot).render(req)
		return text, nil, len(text)
	}
	extra := map[string]contextEntry{}
	size := len(p.user)
	add := func(key, kind, value string) {
		if value != "" {
			extra[key] = contextEntry{kind, value}
			size += len(value)
		}
	}
	add("tomo-state", "application", p.state)
	add("tomo-team", "untrusted", p.roster)
	add("tomo-data", "untrusted", p.quotes)
	// The server keeps the current map until replaced, including on empty turns.
	if p.snapshot() == th.snapshot && p.quotes == "" && !th.hadQuotes {
		return p.user, nil, len(p.user)
	}
	return p.user, extra, size
}
