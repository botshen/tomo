package room

import (
	"fmt"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/runtime"
)

// UsageDelta is the pure, lock-free accounting increment produced from one
// model turn, separating total physical tokens from uncached input and cost.
type UsageDelta struct {
	InputTokens         int
	OutputTokens        int
	CacheReadTokens     int
	CacheWriteTokens    int
	UncachedInputTokens int
	TotalTokens         int
	EstimatedUSD        float64
	Unpriced            bool
}

// CacheReadRatio reports the fraction of input tokens served from provider cache.
func (d UsageDelta) CacheReadRatio() float64 {
	if d.InputTokens <= 0 {
		return 0
	}
	return float64(d.CacheReadTokens) / float64(d.InputTokens)
}

// PriceUsage computes token and cost increments without mutating Service state.
func PriceUsage(u *model.ModelUsage, completionTokens int, m model.Member, book priceBook) UsageDelta {
	if u == nil {
		u = &model.ModelUsage{}
	}
	count := func(n *int) int {
		if n == nil {
			return 0
		}
		return max(0, *n)
	}
	in, out := count(u.InputTokens), count(u.OutputTokens)
	if u.OutputTokens == nil {
		out = max(0, completionTokens)
	}
	read := min(in, count(u.CacheReadTokens))
	write := min(in-read, count(u.CacheWriteTokens))
	uncached := max(0, in-read-write)

	delta := UsageDelta{
		InputTokens:         in,
		OutputTokens:        out,
		CacheReadTokens:     read,
		CacheWriteTokens:    write,
		UncachedInputTokens: uncached,
		TotalTokens:         in + out,
	}
	price, ok := book.Models[string(m.Engine)+"/"+m.EndpointID+"/"+m.Model]
	if !ok || u.InputTokens == nil || u.OutputTokens == nil || price.Input == nil || price.Output == nil || *price.Input < 0 || *price.Output < 0 {
		delta.Unpriced = true
		return delta
	}
	rate := func(n *float64) float64 {
		if n == nil || *n < 0 {
			return *price.Input
		}
		return *n
	}
	delta.EstimatedUSD = (float64(uncached)*(*price.Input) + float64(read)*rate(price.Read) + float64(write)*rate(price.Write) + float64(out)*(*price.Output)) / 1e6
	return delta
}

// BudgetLimits holds computed target limits when extending a paused tree budget.
type BudgetLimits struct {
	Profile         string
	TokenLimit      int
	DurationLimitMS int64
	Budget          int
	CostLimitUSD    float64
	HasCostLimit    bool
}

// ExtendBudgetLimits computes pure next-window limits for a budget extension.
func ExtendBudgetLimits(usedTokens int, elapsedMS int64, usedCalls int, usedUSD float64, curCostLimit float64, profile string, book priceBook) (BudgetLimits, error) {
	p, ok := presets[profile]
	if !ok {
		return BudgetLimits{}, ErrInvalid
	}
	if curCostLimit > 0 && book.Limits[p.name] <= 0 {
		return BudgetLimits{}, ErrInvalid
	}
	out := BudgetLimits{
		Profile:         p.name,
		TokenLimit:      usedTokens + p.tokens,
		DurationLimitMS: elapsedMS + p.duration.Milliseconds(),
		Budget:          usedCalls + p.calls,
	}
	if limit := book.Limits[p.name]; limit > 0 {
		out.CostLimitUSD = usedUSD + limit
		out.HasCostLimit = true
	}
	return out, nil
}

// coarseRemainingLabel quantizes remaining ratio into stable buckets so prompt
// prefixes remain cache-friendly across consecutive turns while still warning
// the model before exhaustion.
func coarseRemainingLabel(remaining, total int64) string {
	if total <= 0 {
		return "ok"
	}
	if remaining <= 0 {
		return "exhausted"
	}
	pct := remaining * 100 / total
	switch {
	case pct > 50:
		return ">50%"
	case pct > 20:
		return "20-50%"
	case pct > 10:
		return "10-20%"
	default:
		return "<10%"
	}
}

// FormatStableBudgetState builds a prompt-cache-friendly budget summary that
// avoids per-second or per-token jitter in the prompt text while still
// communicating profile, coarse remaining headroom, round limit, and stop-loss.
func FormatStableBudgetState(profile string, callsLeft, callsTotal, tokensUsed, tokenLimit int, elapsedMS, durationLimitMS int64, rounds, curRound int, costLimitUSD, estUSD float64, unpriced bool, stopLossReason string) string {
	tokBand := coarseRemainingLabel(int64(tokenLimit-tokensUsed), int64(tokenLimit))
	timeBand := coarseRemainingLabel(durationLimitMS-elapsedMS, durationLimitMS)
	state := fmt.Sprintf("Tree budget (%s): %d/%d dispatches left, tokens %s remaining, time %s remaining. Up to %d rounds per verification.",
		profile, max(0, callsLeft), callsTotal, tokBand, timeBand, rounds)
	if curRound > 0 {
		state += fmt.Sprintf(" Current round: %d.", curRound)
	}
	if costLimitUSD > 0 {
		costBand := coarseRemainingLabel(int64((costLimitUSD-estUSD)*10000), int64(costLimitUSD*10000))
		state += fmt.Sprintf(" Cost budget %s remaining (partial: %t).", costBand, unpriced)
	}
	if stopLossReason != "" {
		state += " Dispatch paused: " + stopLossReason + ". Summarize progress; do not retry."
	} else if callsLeft <= 0 {
		state += " Dispatch limit reached."
	}
	return state
}

// keep runtime import used when applying PriceUsage in budget.go
func priceResult(result runtime.Result, m model.Member, book priceBook) UsageDelta {
	return PriceUsage(result.Usage, result.CompletionTokens, m, book)
}
