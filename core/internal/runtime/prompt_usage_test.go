package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
)

func TestPromptChannelsAndRecovery(t *testing.T) {
	r := Request{Prompt: "hi", InputID: "input", Member: model.Member{Alias: "A"}, Team: &Team{Members: []string{"A", "B"}, CanDelegate: true, RunID: "private-run", Grant: "private-grant"}}
	p := splitPrompt(r, "")
	if s := buildPrompt(r); len(s) > 780 || strings.Contains(s, "private-") || !strings.Contains(s, "B") {
		t.Fatal(s)
	}
	if p.delta(p.snapshot()).render(r) != "hi" {
		t.Fatal("warm session repeated instructions")
	}
	th := &codexThreadState{}
	user, extra, _ := codexPrompt(r, p, th, true)
	if user != "hi" || extra["tomo-team"].Kind != "untrusted" || strings.Contains(p.rules, "input") {
		t.Fatal(user, extra)
	}
	th.snapshot = promptSnapshot{roster: p.roster}
	if text, e, n := codexPrompt(r, p, th, true); text != "hi" || e != nil || n != 2 {
		t.Fatal(text, e, n)
	}
	r.Team.Members = append(r.Team.Members, "New")
	changed := splitPrompt(r, "")
	if !strings.Contains(changed.delta(p.snapshot()).render(r), "New") {
		t.Fatal("lost roster change")
	}
	if !strings.Contains(changed.delta(promptSnapshot{}).render(r), "tomo_delegate") {
		t.Fatal("missing cold instructions")
	}
	r.Continuation = &Continuation{Goal: "original", Details: "peer-secret", Updates: []string{"改为只读"}}
	r.Team.Continue = true
	r.InputID = ""
	resume := splitPrompt(r, "")
	user, extra, _ = codexPrompt(r, resume, th, true)
	if user != "改为只读" || extra["tomo-data"].Kind != "untrusted" || !strings.Contains(extra["tomo-data"].Value, "peer-secret") || strings.Contains(extra["tomo-state"].Value, "peer-secret") {
		t.Fatal(user, extra)
	}
	if s, _, _ := codexPrompt(r, resume, th, false); strings.Count(s, "peer-secret") != 1 || !strings.Contains(s, "改为只读") {
		t.Fatal(s)
	}
	th.hadQuotes = true
	if _, e, _ := codexPrompt(r, p, th, true); e == nil || e["tomo-data"].Value != "" {
		t.Fatal("stale context not cleared")
	}
	if !supportsTurnContext(json.RawMessage(`{"userAgent":"tomo/0.180.0 (test)"}`)) || supportsTurnContext(json.RawMessage(`{}`)) {
		t.Fatal("invalid protocol gate")
	}
}

func TestUsageStreamReporting(t *testing.T) {
	for _, tc := range []struct {
		body   string
		ollama bool
	}{
		{"data: " + `{"choices":[],"usage":{"prompt_tokens":42,"completion_tokens":3,"prompt_tokens_details":{"cached_tokens":0}}}` + "\n\ndata: [DONE]\n", false},
		{"data: " + `{"choices":[],"usage":{"prompt_tokens":42,"completion_tokens":3,"prompt_cache_hit_tokens":0}}` + "\n\ndata: [DONE]\n", false},
		{`{"done":true,"prompt_eval_count":42,"eval_count":3}`, true},
	} {
		var s chatStream
		if err := s.read(strings.NewReader(tc.body), tc.ollama, func(Chunk) {}); err != nil {
			t.Fatal(err)
		}
		if *s.counts.Input != 42 || *s.counts.Output != 3 || tc.ollama != (s.counts.Read == nil) {
			t.Fatal("wrong token counters")
		}
	}
	m := usageMeter{}
	m.add(tokenCounts{Input: counter(20), Read: counter(0)})
	m.add(tokenCounts{Input: counter(10)})
	if *m.usage().InputTokens != 30 || m.usage().CacheReadTokens != nil {
		t.Fatal("partial metrics reported")
	}
}

func TestCLIUsageEvents(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, tc := range []struct {
		engine       model.EngineKind
		name, events string
	}{
		{model.EnginePi, "pi", `{"type":"message_end","message":{"role":"assistant","usage":{"input":5,"output":1,"cacheRead":1,"cacheWrite":0}}}
{"type":"turn_end","message":{"role":"assistant","usage":{"input":5,"output":1}}}
{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"response"}}
{"type":"message_end","message":{"role":"assistant","usage":{"input":10,"output":2,"cacheRead":4,"cacheWrite":2}}}`},
		{model.EngineClaude, "claude", `{"type":"assistant","usage":{"input_tokens":99}}
{"type":"result","result":"response","usage":{"input_tokens":15,"output_tokens":3,"cache_read_input_tokens":5,"cache_creation_input_tokens":2}}`},
	} {
		if err := os.WriteFile(filepath.Join(dir, tc.name), []byte("#!/bin/sh\nprintf '%s\\n' '"+tc.events+"'\n"), 0700); err != nil {
			t.Fatal(err)
		}
		req := Request{Member: model.Member{Engine: tc.engine}, Prompt: "中文"}
		res, err := NewMultiRunner(nil).Run(t.Context(), req, func(Chunk) {})
		if err != nil {
			t.Fatal(err)
		}
		u := res.Usage
		if u == nil || *u.InputTokens != 22 || *u.OutputTokens != 3 || *u.CacheReadTokens != 5 || *u.CacheWriteTokens != 2 || u.FirstTextMS == nil || u.PromptBytes != 6 {
			t.Fatal(tc.name, u)
		}
		if res.CompletionTokens != 3 || res.TPS != model.OutputTPS(3, res.ElapsedMS) || u.FirstOutputMS == nil || *u.FirstOutputMS > *u.FirstTextMS || *u.FirstTextMS > res.ElapsedMS {
			t.Fatalf("%s inconsistent reply timing or counters: %+v", tc.name, res)
		}
	}
}

func TestThreadUsageSnapshots(t *testing.T) {
	c := newCodexAppClient()
	turn := &codexTurnState{}
	c.turns["t"] = turn
	for range 2 {
		c.handleNotification("thread/tokenUsage/updated", json.RawMessage(`{"threadId":"t","tokenUsage":{"total":{"inputTokens":121,"cachedInputTokens":12,"cacheWriteInputTokens":5,"outputTokens":40,"reasoningOutputTokens":16},"last":{"outputTokens":4}}}`))
	}
	if turn.reasoning == nil || *turn.reasoning != 16 || turn.total.Output == nil || *turn.total.Output != 40 {
		t.Fatal("reasoning should be a subset of the cumulative output")
	}
	delta := turn.total.since(tokenCounts{Input: counter(100), Read: counter(12), Write: counter(1), Output: counter(50)})
	if *delta.Input != 21 || *delta.Read != 0 || *delta.Write != 4 || delta.Output != nil || turn.realTokens != 4 {
		t.Fatal(delta)
	}
}

func TestACPUsageDoesNotCountContextOccupancy(t *testing.T) {
	c := newACPClient("fake")
	turn := &acpTurnState{}
	c.turns["s"] = turn
	update := func(body string) { c.handleSessionUpdate([]byte(`{"sessionId":"s","update":` + body + `}`)) }
	update(`{"sessionUpdate":"usage_update","used":1234}`)
	if turn.meter.counts.Input != nil || turn.reportedUsed != 1234 {
		t.Fatal("occupancy treated as input")
	}
	for range 2 {
		update(`{"sessionUpdate":"token_usage","usage":{"inputTokens":20,"cachedReadTokens":5,"outputTokens":2}}`)
	}
	u := turn.meter.usage()
	if *u.InputTokens != 40 || *u.CacheReadTokens != 10 || *u.OutputTokens != 4 || u.CacheWriteTokens != nil {
		t.Fatal(u)
	}
}

func TestCLIPromptTrustBoundary(t *testing.T) {
	r := Request{Prompt: "user-text", Member: model.Member{Soul: "custom-persona"}, Team: &Team{CanDelegate: true, Members: []string{"untrusted-name"}}}
	args, text, m := cliPrompt(r, nil)
	if len(args) != 2 || args[0] != "--append-system-prompt" || !strings.Contains(args[1], "tomo_delegate") || strings.Contains(text, "tomo_delegate") || m.bytes != len(args[1])+len(text) {
		t.Fatal(args, text)
	}
	for _, s := range []string{"user-text", "custom-persona", "untrusted-name"} {
		if strings.Contains(args[1], s) || !strings.Contains(text, s) {
			t.Fatal(s)
		}
	}
}

func TestUsageConditions(t *testing.T) {
	r := Request{Prompt: "hi"}
	if c := usageConditions(r); c.Access != "project" || c.Tools == nil || len(c.Tools) != 0 {
		t.Fatal(c)
	}
	r.Team = &Team{CanTerminal: true, Call: func(string, json.RawMessage) (string, error) { t.Fatal("must not invoke"); return "", nil }}
	r.Room.SharedTools = true
	r.Room.DangerMode = true
	before := buildPrompt(r)
	c := usageConditions(r)
	if c.Access != "danger" || c.Terminal != "on" || buildPrompt(r) != before {
		t.Fatal(c)
	}
	r.Room.DangerMode = false
	r.Team.TerminalAsk = true
	if s := usageConditions(r); s.Access != "shared" || s.Terminal != "ask" {
		t.Fatal(s)
	}
	r.Room.SharedTools = false
	r.Room.Delegated = true
	r.Team.Phase = "review"
	if s := usageConditions(r); s.Access != "readonly" || s.Terminal != "off" || len(s.Tools) >= len(c.Tools) {
		t.Fatal(s)
	}
	if c.Access != "danger" || c.Terminal != "on" {
		t.Fatal("snapshot changed")
	}
}
