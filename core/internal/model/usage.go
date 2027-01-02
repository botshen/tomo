package model

type UsageConditions struct {
	Access   string   `json:"access"`
	Terminal string   `json:"terminal"`
	Tools    []string `json:"tools"`
}

// ModelUsage separates local prompt size from provider-reported model usage.
// Nil means unavailable. InputTokens includes cache reads and writes when
// reported separately by the provider. OutputTokens excludes local estimates.
type ModelUsage struct {
	EstimatedUSD       float64          `json:"estimated_usd,omitempty"`
	Conditions         *UsageConditions `json:"conditions,omitempty"`
	PromptBytes        int              `json:"prompt_bytes,omitempty"`
	InputTokens        *int             `json:"input_tokens,omitempty"`
	OutputTokens       *int             `json:"output_tokens,omitempty"`
	ReasoningTokens    *int             `json:"reasoning_tokens,omitempty"` // already included in output
	CacheReadTokens    *int             `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens   *int             `json:"cache_write_tokens,omitempty"`
	ContextUsed        *int             `json:"context_used,omitempty"`
	FirstTextMS        *int64           `json:"first_text_ms,omitempty"`
	FirstOutputMS      *int64           `json:"first_output_ms,omitempty"`   // includes visible reasoning and tool deltas
	GenerationTPS      float64          `json:"generation_tps,omitempty"`    // matched output/time windows, excluding wait for first output
	GenerationSource   string           `json:"generation_source,omitempty"` // provider or stream
	GenerationSamples  int              `json:"generation_samples,omitempty"`
	GenerationRequests int              `json:"generation_requests,omitempty"`
	ToolCalls          *int             `json:"tool_calls,omitempty"`
	Compactions        *int             `json:"compactions,omitempty"`
}

// OutputCount chooses one numerator for both the displayed count and speed.
// Zero is a valid reported value, distinct from missing usage.
func (u *ModelUsage) OutputCount(fallback int) int {
	if u != nil && u.OutputTokens != nil && *u.OutputTokens >= 0 {
		return *u.OutputTokens
	}
	return max(0, fallback)
}

// OutputTPS is the average over the entire turn, including tool and network waits.
func OutputTPS(tokens int, elapsedMS int64) float64 {
	if elapsedMS <= 0 || tokens <= 0 {
		return 0
	}
	return float64(tokens) * 1000 / float64(elapsedMS)
}
