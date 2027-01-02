package runtime

import (
	"math"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/tiktoken-go/tokenizer/codec"
	"tomo.dev/core/internal/model"
)

// Only use a local vocabulary for known model IDs. An OpenAI-compatible
// transport by itself tells us nothing about how the remote model tokenizes.
var (
	o200k  = sync.OnceValue(codec.NewO200kBase)
	cl100k = sync.OnceValue(codec.NewCl100kBase)
)

func outputCodec(name string) *codec.Codec {
	// Strip an optional provider namespace and a dated snapshot suffix.
	name = strings.TrimPrefix(name, "openai/")
	if n := len(name); n > 11 && name[n-11] == '-' && name[n-6] == '-' && name[n-3] == '-' {
		date := strings.ReplaceAll(name[n-10:], "-", "")
		if len(date) == 8 && strings.Trim(date, "0123456789") == "" {
			name = name[:n-11]
		}
	}
	switch name {
	case "gpt-4o", "gpt-4o-mini", "gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano",
		"gpt-5", "gpt-5-mini", "gpt-5-nano", "o1", "o1-preview", "o1-mini", "o3", "o3-mini", "o4-mini":
		return o200k()
	case "gpt-3.5-turbo", "gpt-4", "gpt-4-turbo":
		return cl100k()
	}
	return nil
}

type rateKey struct {
	engine          model.EngineKind
	endpoint, model string
}

type rateSample struct {
	bytes, tokens int64
	samples       int
	used          uint64
}

// Process-local calibration. Only successful, metered responses can train a
// model. Never retain a prompt, output, credential or endpoint URL here.
type rateBook struct {
	mu      sync.Mutex
	seq     uint64
	samples map[rateKey]rateSample
}

var outputRates rateBook

func (b *rateBook) rate(key rateKey) float64 {
	b.mu.Lock()
	s := b.samples[key]
	b.mu.Unlock()
	if s.samples < 3 || s.bytes == 0 {
		return 0
	}
	return float64(s.tokens) / float64(s.bytes)
}

func (b *rateBook) learn(key rateKey, bytes, tokens int) {
	// Reject tiny replies, empty counters and ratios dominated by invisible
	// output. Truncated streams and estimates are filtered by the caller.
	if key.model == "" || key.engine == "" || bytes < 32 || tokens <= 0 || tokens > bytes || tokens < bytes/16 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.samples == nil {
		b.samples = make(map[rateKey]rateSample)
	}
	s, ok := b.samples[key]
	if !ok && len(b.samples) >= 256 {
		var oldest rateKey
		minSeq := b.seq + 1
		for k, v := range b.samples {
			if v.used < minSeq {
				oldest, minSeq = k, v.used
			}
		}
		delete(b.samples, oldest)
	}
	b.seq++
	s.used = b.seq
	s.bytes += int64(bytes)
	s.tokens += int64(tokens)
	s.samples++
	b.samples[key] = s
}

// outputCounter is owned by one stream. Hold the learned ratio fixed while
// streaming so another conversation cannot change an in-flight estimate.
type outputCounter struct {
	key          rateKey
	rate         float64
	bytes, units int
	enc          *codec.Codec
	tail         string
	prefix       int
}

func newOutputCounter(m model.Member) outputCounter {
	key := rateKey{m.Engine, m.EndpointID, m.Model}
	c := outputCounter{key: key}
	if m.Engine == model.EngineOpenAI || m.Engine == model.EngineCodex || strings.HasPrefix(m.Model, "openai/") {
		c.enc = outputCodec(m.Model)
	}
	if c.enc == nil {
		c.rate = outputRates.rate(key)
	}
	return c
}

func (c *outputCounter) learn(reported *int) {
	if c.enc == nil && reported != nil {
		outputRates.learn(c.key, c.bytes, *reported)
	}
}

func (c *outputCounter) add(text string) {
	if text == "" {
		return
	}
	c.bytes += len(text)
	if c.rate > 0 {
		return
	}
	// Cold start: keep fractional ASCII units across events. Rounding
	// happens only when reading the total, never once per transport delta.
	for _, r := range text {
		if r < utf8.RuneSelf {
			c.units++
		} else {
			c.units += 4
		}
	}
	if c.enc == nil {
		return
	}
	// Commit complete words, retaining the last word for BPE merges across
	// chunks. Split *before* punctuation (including Chinese punctuation)
	// and spaces, since both can be the prefix of the next token. Keep
	// apostrophes with contractions. Cap pathological unbroken strings.
	body := c.tail + text
	start := 0
	var prev rune
	for i, r := range body {
		size := i - start
		if size >= 512 || size >= 24 && (unicode.IsLetter(prev) || unicode.IsNumber(prev)) &&
			(unicode.IsSpace(r) || r != '\'' && unicode.IsPunct(r)) {
			n, err := c.enc.Count(body[start:i])
			if err != nil {
				c.enc, c.tail = nil, ""
				return
			}
			c.prefix += n
			start = i
		}
		prev = r
	}
	c.tail = body[start:]
	if start >= 512 {
		c.tail = strings.Clone(c.tail)
	}
}

func (c *outputCounter) count() int {
	if c.bytes == 0 {
		return 0
	}
	if c.enc != nil {
		if n, err := c.enc.Count(c.tail); err == nil {
			return c.prefix + n
		}
	}
	if c.rate > 0 {
		return max(1, int(math.Round(float64(c.bytes)*c.rate)))
	}
	return max(1, (c.units+2)/4)
}
