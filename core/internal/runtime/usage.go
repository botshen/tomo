package runtime

import "tomo.dev/core/internal/model"

// Token totals are complete only if every model invocation reported them.
type tokenCounts struct {
	Input  *int `json:"inputTokens"`
	Output *int `json:"outputTokens"`
	Read   *int `json:"cachedInputTokens"`
	Write  *int `json:"cacheWriteInputTokens"`
}

func counter(n int) *int { return &n }
func plus(a, b *int) *int {
	if a == nil || b == nil {
		return nil
	}
	return counter(*a + *b)
}
func difference(a, b *int) *int {
	if a == nil || b == nil || *a < *b {
		return nil
	}
	return counter(*a - *b)
}
func (n tokenCounts) since(prev tokenCounts) tokenCounts {
	return tokenCounts{difference(n.Input, prev.Input), difference(n.Output, prev.Output), difference(n.Read, prev.Read), difference(n.Write, prev.Write)}
}
func (n tokenCounts) totalInput() tokenCounts {
	if n.Input != nil {
		total := *n.Input
		if n.Read != nil {
			total += *n.Read
		}
		if n.Write != nil {
			total += *n.Write
		}
		n.Input = counter(total)
	}
	return n
}

type usageMeter struct {
	bytes              int
	counts             tokenCounts
	seen               bool
	tools, compactions *int
	reasoning          *int
	generation         generationTotals
}

func (m *usageMeter) add(n tokenCounts) {
	if !m.seen {
		m.counts = n
		m.seen = true
		return
	}
	a := m.counts
	m.counts = tokenCounts{plus(a.Input, n.Input), plus(a.Output, n.Output), plus(a.Read, n.Read), plus(a.Write, n.Write)}
}
func increment(v **int) {
	if *v == nil {
		*v = counter(0)
	}
	(**v)++
}
func (m usageMeter) usage() *model.ModelUsage {
	u := &model.ModelUsage{
		PromptBytes: m.bytes,
		InputTokens: m.counts.Input, OutputTokens: m.counts.Output,
		CacheReadTokens: m.counts.Read, CacheWriteTokens: m.counts.Write,
		ToolCalls: m.tools, Compactions: m.compactions,
		ReasoningTokens: m.reasoning,
	}
	m.generation.apply(u)
	return u
}

func (m usageMeter) finish(r Result) Result {
	r.Usage = m.usage()
	r.CompletionTokens = r.Usage.OutputCount(r.CompletionTokens)
	r.TPS = model.OutputTPS(r.CompletionTokens, r.ElapsedMS)
	return r
}

type apiCounts struct {
	Input      *int `json:"prompt_tokens"`
	Output     *int `json:"completion_tokens"`
	Hits       *int `json:"prompt_cache_hit_tokens"`
	Completion struct {
		Reasoning *int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
	Details struct {
		Cached *int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

func (a apiCounts) tokens() tokenCounts {
	read := a.Details.Cached
	if read == nil {
		read = a.Hits
	}
	return tokenCounts{Input: a.Input, Output: a.Output, Read: read}
}

// ACP usage is per completed call. usage_update.used is context occupancy,
// never a per-call input count. Some agents only send a final prompt summary.
type acpUsage struct{ InputTokens, OutputTokens, CachedReadTokens, CachedWriteTokens *int }

func (a acpUsage) tokens() tokenCounts {
	return tokenCounts{a.InputTokens, a.OutputTokens, a.CachedReadTokens, a.CachedWriteTokens}
}

// Record Tomo's offered capabilities separately from provider-native tools and calls.
func usageConditions(req Request) *model.UsageConditions {
	c := &model.UsageConditions{Access: "project", Terminal: "off", Tools: []string{}}
	switch {
	case req.WritableCopy:
		c.Access = "copy"
	case analysisOnly(req):
		c.Access = "readonly"
	case req.Room.DangerMode:
		c.Access = "danger"
	case req.Room.SharedTools:
		c.Access = "shared"
	}
	for _, tool := range req.Team.Tools() {
		c.Tools = append(c.Tools, tool.Name)
		if tool.Name == "tomo_terminal" {
			c.Terminal = "on"
			if req.Team.TerminalAsk {
				c.Terminal = "ask"
			}
		}
	}
	return c
}
