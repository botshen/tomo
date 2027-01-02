package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
)

func TestCanonicalToolProfileStaysByteIdenticalAcrossRuntimeFlips(t *testing.T) {
	noop := func(string, json.RawMessage) (string, error) { return "{}", nil }
	base := &Team{
		ToolProfile:    "coordinator",
		FrozenTerminal: true,
		HasWorkDir:     true,
		CanTerminal:    true,
		TerminalAsk:    false,
		CanDelegate:    true,
		Members:        []string{"A", "B"},
		CanVerify:      true,
		CanRetry:       false,
		CanHandoff:     true,
		HasTasks:       false,
		HasPeers:       false,
		HasCheckpoint:  false,
		MultiRound:     true,
		Call:           noop,
	}
	b1, err := json.Marshal(base.Tools())
	if err != nil {
		t.Fatal(err)
	}

	// Flip every dynamic runtime bool (budget exhaustion, terminal revoked/ask,
	// peers joining, failed children). Frozen ToolProfile + FrozenTerminal must
	// keep Tools(), teamRules(), AND roster byte-identical!
	mutated := *base
	mutated.CanDelegate = false
	mutated.CanTerminal = false
	mutated.TerminalAsk = true
	mutated.CanVerify = false
	mutated.CanRetry = true
	mutated.HasTasks = true
	mutated.HasPeers = true
	mutated.HasCheckpoint = true
	mutated.Peers = []string{"peer1 (run_1)"}
	mutated.Remaining = 0

	b2, err := json.Marshal(mutated.Tools())
	if err != nil {
		t.Fatal(err)
	}
	if string(b1) != string(b2) {
		t.Fatalf("canonical toolset mutated across runtime bool flips:\n%s\n!=\n%s", b1, b2)
	}

	// Static system prompt rules AND static roster must stay identical across
	// budget pause and terminal policy flips.
	req1 := Request{Room: model.Room{WorkDir: "/repo", SharedTools: true}, Member: model.Member{Alias: "A"}, Team: base}
	req2 := Request{Room: model.Room{WorkDir: "/repo", SharedTools: true}, Member: model.Member{Alias: "A"}, Team: &mutated}
	if teamRules(req1) != teamRules(req2) {
		t.Fatalf("system teamRules drifted across runtime flips:\n%s\n!=\n%s", teamRules(req1), teamRules(req2))
	}
	p1 := splitPrompt(req1, "")
	p2 := splitPrompt(req2, "")
	if p1.roster != p2.roster {
		t.Fatalf("static roster drifted across CanDelegate/Terminal flips:\n%q\n!=\n%q", p1.roster, p2.roster)
	}
	if !strings.Contains(p2.state, "Delegation unavailable.") || !strings.Contains(p2.state, "Terminal execution currently disabled") {
		t.Fatalf("expected dynamic unavailability in tail state, got %q", p2.state)
	}

	// DS-T2 guard: worker_readonly never emits tomo_terminal schema, terminal
	// rules, or terminal tail state even if FrozenTerminal were set.
	roTeam := &Team{ToolProfile: "worker_readonly", FrozenTerminal: true, HasWorkDir: true, CanTerminal: false, Call: noop}
	for _, tool := range roTeam.Tools() {
		if tool.Name == "tomo_terminal" {
			t.Fatal("worker_readonly must never expose tomo_terminal")
		}
	}
	roReq := Request{Room: model.Room{WorkDir: "/repo", Delegated: true}, Member: model.Member{Alias: "W"}, Team: roTeam}
	if strings.Contains(teamRules(roReq), "tomo_terminal") {
		t.Fatalf("worker_readonly must not emit terminal rules: %s", teamRules(roReq))
	}
	if roParts := splitPrompt(roReq, ""); strings.Contains(roParts.state, "Terminal execution currently disabled") {
		t.Fatalf("worker_readonly must not emit terminal tail state: %s", roParts.state)
	}
}

func TestPromptDynamicStatePlacedAfterQuotesAndPerFieldDelta(t *testing.T) {
	base := Request{
		Prompt: "check bug",
		Member: model.Member{Alias: "A", Soul: "concise"},
		References: []model.Reference{{
			RoomID: "r1", MessageID: "m1", Author: "You", Kind: "user", Text: "shared reference context",
		}},
		Team: &Team{
			ToolProfile: "coordinator",
			CanDelegate: true,
			Members:     []string{"A", "B"},
			BudgetState: "Tree budget (coding): 20/24 dispatches left, tokens >50% remaining.",
			Peers:       []string{"B (run_1)"},
		},
	}
	p1 := splitPrompt(base, "")
	rendered := p1.render(base)
	quoteIdx := strings.Index(rendered, "shared reference context")
	budgetIdx := strings.Index(rendered, "Tree budget")
	peerIdx := strings.Index(rendered, "Peers: B (run_1)")
	if quoteIdx < 0 || budgetIdx < 0 || peerIdx < 0 || budgetIdx < quoteIdx || peerIdx < quoteIdx {
		t.Fatalf("expected dynamic budget/peers AFTER shared quotes for prefix caching:\n%s", rendered)
	}

	// Per-field delta: changing only dynamic state must NOT resend rules or roster.
	next := base
	nextTeam := *base.Team
	nextTeam.BudgetState = "Tree budget (coding): 19/24 dispatches left, tokens >50% remaining."
	next.Team = &nextTeam
	p2 := splitPrompt(next, "")
	d := p2.delta(p1.snapshot())
	if d.rules != "" || d.roster != "" || d.state == "" {
		t.Fatalf("expected per-field delta to resend only state, got rules=%q roster=%q state=%q", d.rules, d.roster, d.state)
	}
}

func TestHTTPChatPrefixStabilityPersistentCompactionAndPairing(t *testing.T) {
	origCompact := chatContextCompactChars
	origKeep := chatKeepRecentToolMsgs
	origMax := chatSourceMaxRounds
	chatContextCompactChars = 2500
	chatKeepRecentToolMsgs = 1
	chatSourceMaxRounds = 6
	t.Cleanup(func() {
		chatContextCompactChars = origCompact
		chatKeepRecentToolMsgs = origKeep
		chatSourceMaxRounds = origMax
	})

	var mu sync.Mutex
	var snapshots [][]map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ToolChoice any              `json:"tool_choice"`
			Messages   []map[string]any `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		round := len(snapshots) + 1
		snapshots = append(snapshots, body.Messages)
		mu.Unlock()
		if body.ToolChoice == "none" || round >= 6 {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"done"}}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c%d","function":{"name":"tomo_files","arguments":"{\"action\":\"read\",\"path\":\"f%d.go\"}"}}]}}]}`+"\n\ndata: [DONE]\n\n", round, round)
	}))
	defer srv.Close()

	largeBody := strings.Repeat("line-of-source-code\n", 120)
	req := Request{
		Room: model.Room{WorkDir: t.TempDir(), Delegated: true},
		Team: &Team{
			ToolProfile: "worker_readonly",
			HasWorkDir:  true,
			ParentID:    "parent",
			Call: func(name string, raw json.RawMessage) (string, error) {
				return largeBody, nil
			},
		},
	}
	res, err := runHTTPChat(t.Context(), req, func(Chunk) {}, time.Now(), srv.URL, "deepseek", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Usage == nil || res.Usage.PromptBytes <= len(largeBody) {
		t.Fatalf("expected PromptBytes to reflect actual serialized multi-round payload, got %+v", res.Usage)
	}

	mu.Lock()
	defer mu.Unlock()
	// Verify every round's message transcript maintains strict tool_calls/tool pairing
	// (no user/budgetHint message wedged between assistant tool_calls and tool replies).
	for i, snap := range snapshots {
		// Reconstruct typed tool_calls for pairing check.
		normalized := make([]map[string]any, len(snap))
		for j, m := range snap {
			cp := make(map[string]any, len(m))
			for k, v := range m {
				cp[k] = v
			}
			if rawCalls, ok := cp["tool_calls"].([]any); ok {
				typed := make([]map[string]any, 0, len(rawCalls))
				for _, item := range rawCalls {
					if cm, ok := item.(map[string]any); ok {
						typed = append(typed, cm)
					}
				}
				cp["tool_calls"] = typed
			}
			normalized[j] = cp
		}
		if err := validateChatMessagePairing(normalized); err != nil {
			t.Fatalf("round %d violated tool_calls/tool pairing: %v", i+1, err)
		}
	}

	// Verify persistent compaction: once a tool message index is folded in round k,
	// its content remains byte-identical in all later rounds > k.
	foldedAt := map[int]string{}
	for roundIdx, snap := range snapshots {
		for msgIdx, m := range snap {
			content, _ := m["content"].(string)
			if prev, wasFolded := foldedAt[msgIdx]; wasFolded {
				if content != prev {
					t.Fatalf("folded message %d oscillated at round %d:\nwant: %q\ngot:  %q", msgIdx, roundIdx+1, prev, content)
				}
			} else if strings.Contains(content, "已折叠") {
				foldedAt[msgIdx] = content
			}
		}
	}
	if len(foldedAt) == 0 {
		t.Fatal("expected at least one oversized earlier tool message to be folded")
	}
}
