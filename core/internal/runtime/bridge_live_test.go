package runtime

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/model"
)

// Opt-in check against a real gateway and the locally installed pi:
//
//	TOMO_LIVE_BRIDGE_CONFIG=~/.tomo-dev TOMO_LIVE_BRIDGE_MODEL=<id> go test -run PiBridgeLive ./internal/runtime/
func TestPiBridgeLive(t *testing.T) {
	dir, modelID := os.Getenv("TOMO_LIVE_BRIDGE_CONFIG"), os.Getenv("TOMO_LIVE_BRIDGE_MODEL")
	if dir == "" || modelID == "" {
		t.Skip("set TOMO_LIVE_BRIDGE_CONFIG and TOMO_LIVE_BRIDGE_MODEL")
	}
	cfg := config.NewStore(dir)
	eps := cfg.Get().OpenAIEndpoints
	if len(eps) == 0 {
		t.Fatal("no saved OpenAI-compatible endpoint")
	}
	local := httptest.NewServer(bridgeMux())
	defer local.Close()
	t.Setenv("TOMO_API_URL", local.URL)
	t.Setenv("TOMO_OPENAI_HARNESS", "")

	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "answer.txt"), []byte("the secret word is tangerine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	req := Request{
		Room:   model.Room{ID: "live", WorkDir: work},
		Member: model.Member{Alias: "live", Engine: model.EngineOpenAI, EndpointID: eps[0].ID, Model: modelID},
		Prompt: "Read answer.txt with your read tool and reply with only the secret word.",
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	var text, thinking strings.Builder
	var tools, stages []string
	var rounds int
	res, err := NewMultiRunner(cfg).Run(ctx, req, func(c Chunk) {
		text.WriteString(c.TextDelta)
		thinking.WriteString(c.ThinkingDelta)
		if c.Tool != nil && c.Tool.State == "running" {
			tools = append(tools, c.Tool.Name)
		}
		if c.Request != nil && c.Request.Phase == "headers" {
			rounds++
			t.Logf("bridge round %d status %d", c.Request.Round, c.Request.Status)
		}
		if c.Stage != "" && (len(stages) == 0 || stages[len(stages)-1] != c.Stage) {
			stages = append(stages, c.Stage)
		}
	})
	t.Logf("stages=%v tools=%v bridged_rounds=%d thinking_chars=%d elapsed=%dms tokens=%d",
		stages, tools, rounds, len([]rune(thinking.String())), res.ElapsedMS, res.CompletionTokens)
	if res.Usage != nil {
		t.Logf("usage input=%v cached=%v tools=%v", deref(res.Usage.InputTokens), deref(res.Usage.CacheReadTokens), deref(res.Usage.ToolCalls))
	}
	if err != nil {
		t.Fatalf("live bridged turn failed: %v (cause: %v)", err, errors.Unwrap(err))
	}
	if rounds == 0 {
		t.Fatal("turn did not go through the Pi bridge")
	}
	if !strings.Contains(strings.ToLower(text.String()), "tangerine") {
		t.Fatalf("unexpected answer %q", text.String())
	}
}

func deref(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}
