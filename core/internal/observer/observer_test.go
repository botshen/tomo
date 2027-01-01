package observer

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestNoteRequiresRealQuoteAndKeepsOnlyPlainText(t *testing.T) {
	var sample Sample
	sample.Add(Line{ID: "last", Role: "assistant", Text: "只在模拟器跑过，发布前还没用真机验证。"})
	sample.Add(Line{ID: "first", Role: "human", Text: "今天就要发布。这是 api_key=private-value 与 Bearer SecretKeyValue。"})
	sample.Order()
	if p := sample.Prompt(); strings.Contains(p, "private-value") || strings.Contains(p, "SecretKeyValue") || !strings.Contains(p, "只在模拟器跑过") || strings.Contains(p, `"last"`) {
		t.Fatal("unsafe or incomplete sample")
	}
	ok := `{"kind":"risk","title":"发布检查","body":"\u001b[31m有风险\r\n需关注\u001b[0m","detail":"登陆真机复测。","topic":"验收-真机","quote":"只在模拟器跑过","source":2}`
	c, key, err := Parse("```json\n"+ok+"\n```", sample.Lines, nil)
	if err != nil || c == nil || c.Body != "有风险 需关注" || c.SourceID != "last" || key != TopicKey("验收 真机") {
		t.Fatalf("%+v %s %v", c, key, err)
	}
	for _, bad := range []string{"", "{}", ok + ok, strings.Replace(ok, "只在模拟器跑过", "没有执行测试", 1), strings.Replace(ok, `"source":2`, `"source":1`, 1), strings.Replace(ok, "risk", "tip", 1), strings.Replace(ok, "有风险", "password=1", 1)} {
		if _, _, err := Parse(bad, sample.Lines, nil); err == nil {
			t.Fatalf("accepted invalid note %q", bad)
		}
	}
	if quiet, _, err := Parse(`{"silent":true}`, nil, nil); err != nil || quiet != nil {
		t.Fatal(err)
	}
	rewritten, _, err := Parse(strings.Replace(ok, "只在模拟器跑过", "伪造的出处", 1), nil, c)
	if err != nil || rewritten.Quote != c.Quote || rewritten.SourceID != c.SourceID {
		t.Fatal("lost provenance")
	}
}

func TestDeduplicationAndFeedbackHaveDifferentLifetimes(t *testing.T) {
	now := time.Now()
	for _, action := range []string{"known", "notrelevant", "nothelpful", "dismiss", "chat", "understood"} {
		s := Store{}
		r := s.Record("a")
		key := TopicKey("ABC 什么？")
		r.Card, r.Topic = &Card{ID: "one", SourceID: "source-1"}, key
		s.MarkShown(key, r.Card.SourceID, now)
		if !s.Suppressed(TopicKey("abc:什么"), "different", now) || s.Rate(r, "stale", action) || r.Card == nil {
			t.Fatal("suppression or ID check")
		}
		if !s.Rate(r, "one", action) || r.Card != nil || s.Rate(r, "one", action) {
			t.Fatal(action)
		}
		raw, _ := json.Marshal(s)
		var next Store
		if json.Unmarshal(raw, &next) != nil || strings.Contains(string(raw), "什么") || strings.Contains(string(raw), "source-1") {
			t.Fatal("labels must stay private")
		}
		if next.Suppressed(key, "other", now) != (action != "nothelpful") || next.Suppressed(key, "other", now.Add(31*24*time.Hour)) != (action == "known" || action == "notrelevant") ||
			next.Suppressed("rephrased", "source-1", now) != (action != "nothelpful") || next.Suppressed("rephrased", "source-1", now.Add(31*24*time.Hour)) {
			t.Error(action)
		}
	}
}

func TestPromptAndMemoryAreBounded(t *testing.T) {
	var sample Sample
	var s Store
	now := time.Now()
	for i := 0; i < 500; i++ {
		sample.Add(Line{ID: "x", Role: "human", Text: strings.Repeat("猫", 5000)})
		s.MarkShown(TopicKey(fmt.Sprint(i)), "m"+fmt.Sprint(i), now)
	}
	if len(s.Seen) != remember || sample.chars > MaxChars+1 || !utf8.ValidString(sample.Prompt()) || len(sample.Lines) > MaxLines {
		t.Fatal("unbounded")
	}
}

func TestObserverKeepsVerificationWithoutInventingAnAdjacentQuote(t *testing.T) {
	var sample Sample
	msg := "已完成计划" + strings.Repeat("起", 1000) + " password=" + strings.Repeat("hidden", 1050) + " " +
		strings.Repeat("结", 1900) + "最终只跑了模拟器。"
	sample.Add(Line{ID: "report", Role: "assistant", Text: msg, Flagged: true})
	sample.Order()
	if len(sample.Lines) != 2 || sample.chars != 2200 || sample.Lines[0].Part != "beginning" ||
		sample.Lines[1].Part != "end" || !strings.HasPrefix(sample.Lines[0].Text, "已完成计划") ||
		!strings.HasSuffix(sample.Lines[1].Text, "最终只跑了模拟器。") || strings.Contains(sample.Prompt(), "hidden") {
		t.Fatal("lost conclusion, joined excerpts or leaked redacted data")
	}
	good := `{"kind":"risk","topic":"设备","title":"先上真机","body":"结果只覆盖模拟器","detail":"在真机上检查。","source":2,"quote":"只跑了模拟器"}`
	if c, _, err := Parse(good, sample.Lines, nil); err != nil || c == nil || c.SourceID != "report" {
		t.Fatalf("missing verified quote: %v", err)
	}
	if _, _, err := Parse(strings.Replace(good, "只跑了模拟器", "起结", 1), sample.Lines, nil); err == nil {
		t.Fatal("accepted quote across two excerpts")
	}
	var other Sample
	other.Add(Line{ID: "long", Role: "human", Text: "开头 \x1b[31mapi_key\x1b[0m=" + strings.Repeat("private", 20000)})
	if len(other.Lines) != 1 || other.Lines[0].Part != "beginning" || strings.Contains(other.Lines[0].Text, "private") {
		t.Fatal("oversize credential was not removed")
	}
}

func TestObserverMarksOnlyRecentEvidenceInScope(t *testing.T) {
	var s Store
	now := time.Now()
	s.MarkShown("old", "m1", now.Add(-dedupeWindow))
	s.MarkShown("known", "m2", now)
	s.MarkShown("elsewhere", "m3", now)
	lines := []Line{{ID: "m1"}, {ID: "m2"}, {ID: "new"}}
	s.MarkRecentSources(lines, now)
	if lines[0].Flagged || !lines[1].Flagged || lines[2].Flagged || len(lines) != 3 {
		t.Fatal("wrong set of local evidence markers")
	}
}
