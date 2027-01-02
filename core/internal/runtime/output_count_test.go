package runtime

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
)

func TestOutputCountIndependentOfChunkBoundaries(t *testing.T) {
	for _, tc := range []struct {
		text         string
		copies, want int
	}{
		{"Hello world!", 100, 300},
		{"你好，今天的天气怎么样？", 100, 700},
		{"if err != nil { return err }\n", 50, 400},
		{"Tomo 今天更新了 8 个机器人头像，结果 ✅。\n", 50, 700},
	} {
		runes := []rune(strings.Repeat(tc.text, tc.copies))
		for _, name := range []string{"gpt-4o-mini", "unknown-gateway-model"} {
			var first int
			for _, width := range []int{len(runes), 3, 1} {
				var body strings.Builder
				for i := 0; i < len(runes); i += width {
					delta, _ := json.Marshal(string(runes[i:min(i+width, len(runes))]))
					fmt.Fprintf(&body, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", delta)
				}
				fmt.Fprintf(&body, "data: {\"usage\":{\"completion_tokens\":%d}}\n\ndata: [DONE]\n\n", tc.want)
				s := chatStream{estimate: newOutputCounter(model.Member{Engine: model.EngineOpenAI, Model: name})}
				var live int
				if err := s.readWithOffset(strings.NewReader(body.String()), false, 17, func(c Chunk) { live = c.CompletionTokens - 17 }); err != nil {
					t.Fatal(err)
				}
				if first == 0 {
					first = live
				}
				if live != first || live <= 0 || name == "gpt-4o-mini" && live != tc.want {
					t.Errorf("%q model=%s width=%d live=%d first=%d expected encoded=%d", tc.text, name, width, live, first, tc.want)
				}
				if s.tokens != tc.want || s.text.String() != string(runes) {
					t.Fatalf("final count or reply changed for %s", name)
				}
			}
		}
	}
}

func TestOutputOfficialCountsOverrideEstimatesIncludingZero(t *testing.T) {
	for _, reported := range []int{0, 1, 63, 209} {
		var s chatStream
		data := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"a long thought\",\"content\":\"response\"}}]}\n\ndata: {\"usage\":{\"completion_tokens\":%d,\"completion_tokens_details\":{\"reasoning_tokens\":0}}}\n\ndata: [DONE]\n", reported)
		if err := s.read(strings.NewReader(data), false, func(Chunk) {}); err != nil {
			t.Fatal(err)
		}
		var m usageMeter
		m.recordStream(&s, nil)
		r := m.finish(Result{CompletionTokens: 999, ElapsedMS: 2000, TPS: 888})
		if s.tokens != reported || r.CompletionTokens != reported || r.TPS != float64(reported)/2 || r.Usage.ReasoningTokens == nil || *r.Usage.ReasoningTokens != 0 {
			t.Fatalf("reported=%d stream=%d result=%+v", reported, s.tokens, r)
		}
	}
}

func TestOutputPartialMeterAndProviderSnapshots(t *testing.T) {
	var s chatStream
	data := "data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}],\"usage\":{\"completion_tokens\":2}}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"b\"}}],\"usage\":{\"completion_tokens\":5}}\n\ndata: [DONE]\n"
	var live []int
	if err := s.read(strings.NewReader(data), false, func(c Chunk) {
		if c.ReportedOutput {
			live = append(live, c.CompletionTokens)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if len(live) != 2 || live[0] != 2 || live[1] != 5 || s.tokens != 5 {
		t.Fatalf("cumulative samples were added: %v", live)
	}
	var other chatStream
	extra := "data: {\"usage\":{\"completion_tokens\":2}}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"hello world!\"}}]}\n\ndata: [DONE]\n"
	if err := other.read(strings.NewReader(extra), false, func(Chunk) {}); err != nil {
		t.Fatal(err)
	}
	var meter usageMeter
	meter.recordStream(&s, nil)
	meter.recordStream(&other, nil)
	r := meter.finish(Result{CompletionTokens: s.tokens + other.tokens, ElapsedMS: 2000})
	if r.Usage.OutputTokens != nil || r.CompletionTokens != 8 || r.TPS != 4 {
		t.Fatalf("partial usage shown as complete: %+v", r)
	}
}

func TestModelRateCalibrationIsolationAndBounds(t *testing.T) {
	var book rateBook
	k := rateKey{model.EngineOpenAI, "A", "x"}
	for i := 0; i < 3; i++ {
		if book.rate(k) != 0 {
			t.Fatal("cold calibration")
		}
		book.learn(k, 1200, 300)
	}
	book.learn(k, 5, 30)
	book.learn(k, 800, 0)
	if book.rate(k) != 0.25 || book.rate(rateKey{k.engine, "B", k.model}) != 0 || book.rate(rateKey{k.engine, k.endpoint, "y"}) != 0 || book.rate(rateKey{model.EngineACP, k.endpoint, k.model}) != 0 {
		t.Fatal("wrong rate key or polluted training")
	}
	var wg sync.WaitGroup
	for i := range 320 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			key := rateKey{k.engine, "A", fmt.Sprint(i)}
			book.learn(key, 300, 100)
			book.rate(key)
		}()
	}
	wg.Wait()
	if len(book.samples) != 256 {
		t.Fatal("rate book must be bounded")
	}
	if outputCodec("proxy/gpt-4.1-clone") != nil || outputCodec("gpt-4.1-2025-04-14") == nil {
		t.Fatal("ambiguous model identification")
	}
}

func TestGenerationUsesMatchedIntervals(t *testing.T) {
	start := time.Unix(100, 0)
	var g generationTotals
	add := func(first, span time.Duration, out, hidden int, visible bool, firstN *int) {
		w := generationWindow{start: start, end: start.Add(first + span)}
		w.observe(start.Add(first), visible, firstN)
		w.observe(w.end, false, nil)
		g.add(w, counter(out), counter(hidden))
	}
	add(10*time.Second, 1500*time.Millisecond, 2200, 2000, false, nil)
	if g.tokens != 199 || g.duration != 1500*time.Millisecond {
		t.Fatalf("hidden reasoning counted in visible tail: %+v", g)
	}
	add(time.Second, 3*time.Second, 103, 30, true, counter(3))
	add(time.Second, 3*time.Second, 1, 0, false, nil)
	add(10300*time.Millisecond, 200*time.Millisecond, 528, 0, false, nil)
	add(time.Second, 50*time.Millisecond, 90, 0, false, nil)
	add(time.Second, time.Second, 13000, 0, false, nil)
	g.add(generationWindow{start: start}, counter(800), nil)
	u := &model.ModelUsage{}
	g.apply(u)
	if u.GenerationSource != "stream" || u.GenerationRequests != 7 || u.GenerationSamples != 2 || math.Abs(u.GenerationTPS-299.0/4.5) > 1e-9 {
		t.Fatalf("bad window aggregation: %+v", u)
	}
}

func TestOllamaNativeDurationAndWholeTurnAreSeparate(t *testing.T) {
	res, err := readOllamaStream(strings.NewReader("{\"message\":{\"content\":\"OK\"}}\n{\"done\":true,\"eval_count\":60,\"eval_duration\":500000000}"), time.Now().Add(-2*time.Second), func(Chunk) {})
	if err != nil || res.Usage.GenerationSource != "provider" || res.Usage.GenerationTPS != 120 || res.TPS != model.OutputTPS(60, res.ElapsedMS) || res.TPS > 30 {
		t.Fatalf("native vs end-to-end %+v %v", res, err)
	}
}

func BenchmarkOutputCounting(b *testing.B) {
	for _, name := range []string{"unknown", "gpt-4o-mini"} {
		b.Run(name, func(b *testing.B) {
			m := model.Member{Engine: model.EngineOpenAI, Model: name}
			_ = newOutputCounter(m)
			b.ReportAllocs()
			for b.Loop() {
				c := newOutputCounter(m)
				for range 1000 {
					c.add("hello ")
					c.count()
				}
			}
		})
	}
}
