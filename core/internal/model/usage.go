package model

// ModelUsage separates local prompt size from provider-reported model usage.
// Nil means unavailable. InputTokens includes cache reads and writes when
// reported separately by the provider. OutputTokens excludes local estimates.
type UsageConditions struct {
	Access   string   `json:"access"`
	Terminal string   `json:"terminal"`
	Tools    []string `json:"tools"`
}

type ModelUsage struct {
	Conditions       *UsageConditions `json:"conditions,omitempty"`
	PromptBytes      int              `json:"prompt_bytes,omitempty"`
	InputTokens      *int             `json:"input_tokens,omitempty"`
	OutputTokens     *int             `json:"output_tokens,omitempty"`
	CacheReadTokens  *int             `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens *int             `json:"cache_write_tokens,omitempty"`
	ContextUsed      *int             `json:"context_used,omitempty"`
	FirstTextMS      *int64           `json:"first_text_ms,omitempty"`
	ToolCalls        *int             `json:"tool_calls,omitempty"`
	Compactions      *int             `json:"compactions,omitempty"`
}
