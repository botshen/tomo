package runtime

import (
	"time"

	"tomo.dev/core/internal/model"
)

// One window per model request. Queuing and external tools occur between
// windows, whereas elapsed_ms in the footer spans the full turn.
type generationWindow struct {
	start, first, last, end time.Time
	firstTokens             int
	sawReasoning            bool
	native                  time.Duration
}

func (w *generationWindow) observe(at time.Time, reasoning bool, cumulative *int) {
	if w.first.IsZero() {
		w.first = at
		// Default benchmark convention when first-chunk usage is unknown.
		w.firstTokens = 1
		if cumulative != nil && *cumulative > 0 {
			w.firstTokens = *cumulative
		}
	}
	w.last = at
	w.sawReasoning = w.sawReasoning || reasoning
}

type generationTotals struct {
	requests, samples, tokens int
	duration                  time.Duration
	source                    string
}

func (g *generationTotals) add(w generationWindow, out, reasoning *int) {
	g.requests++
	if out == nil || *out <= 0 {
		return
	}
	n, d, source := *out, w.native, "provider"
	if d <= 0 {
		// Do not attribute hidden reasoning to a much shorter visible stream.
		if reasoning != nil && !w.sawReasoning {
			if *reasoning < 0 || *reasoning >= n {
				return
			}
			n -= *reasoning
		}
		n -= w.firstTokens
		d, source = w.end.Sub(w.first), "stream"
		flow := w.last.Sub(w.first)
		if w.first.IsZero() || n <= 0 || flow <= 0 || d < 100*time.Millisecond ||
			flow*4 < d || d < time.Second && w.first.Sub(w.start) > 4*d ||
			float64(n)/d.Seconds() > 10000 {
			return // batched reply, long trailing silence, or too little timing evidence
		}
	}
	if g.samples != 0 && g.source != source {
		// A mixed aggregate still contains client-observed intervals.
		source = "stream"
	}
	g.source = source
	g.samples++
	g.tokens += n
	g.duration += d
}

func (g generationTotals) apply(u *model.ModelUsage) {
	if g.duration <= 0 || g.samples == 0 {
		return
	}
	u.GenerationTPS = float64(g.tokens) / g.duration.Seconds()
	u.GenerationSource = g.source
	u.GenerationSamples, u.GenerationRequests = g.samples, g.requests
}
