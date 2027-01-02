package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/model"
)

func bridgeMux() *http.ServeMux {
	mux := http.NewServeMux()
	h := BridgeHandler()
	mux.Handle("POST /api/bridge/{host}/v1/chat/completions", h)
	mux.Handle("GET /api/bridge/{host}/v1/models", h)
	return mux
}

func TestBridgeSwapsCredentialAndEnforcesGrant(t *testing.T) {
	var sawAuth atomic.Value
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth.Store(r.Header.Get("Authorization"))
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"hi"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer upstream.Close()
	local := httptest.NewServer(bridgeMux())
	defer local.Close()
	t.Setenv("TOMO_API_URL", local.URL)

	var events []RequestEvent
	var mu sync.Mutex
	token, grant, revoke := issueBridgeGrant(upstream.URL+"/v1", "sk-real-secret", "deepseek-x", func(c Chunk) {
		if c.Request != nil {
			mu.Lock()
			events = append(events, *c.Request)
			mu.Unlock()
		}
	})
	base := bridgeBaseURL(upstream.URL + "/v1")
	if !strings.HasPrefix(base, local.URL+"/api/bridge/127.0.0.1/v1") && !strings.HasPrefix(base, local.URL+"/api/bridge/custom/v1") {
		t.Fatalf("unexpected bridge base %q", base)
	}

	post := func(url, tok, body string) (*http.Response, string) {
		req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		return res, string(raw)
	}

	if res, _ := post(base+"/chat/completions", "", `{"model":"deepseek-x"}`); res.StatusCode != 401 {
		t.Fatalf("missing token must be rejected, got %d", res.StatusCode)
	}
	if res, _ := post(base+"/chat/completions", "tomo-bridge-forged", `{"model":"deepseek-x"}`); res.StatusCode != 401 {
		t.Fatalf("forged token must be rejected, got %d", res.StatusCode)
	}
	if res, _ := post(base+"/chat/completions", token, `{"model":"gpt-expensive"}`); res.StatusCode != 403 {
		t.Fatalf("ungranted model must be rejected, got %d", res.StatusCode)
	}
	if res, _ := post(local.URL+"/api/bridge/api.other.com/v1/chat/completions", token, `{"model":"deepseek-x"}`); res.StatusCode != 403 {
		t.Fatalf("token must be bound to its service, got %d", res.StatusCode)
	}
	if grant.used() {
		t.Fatal("rejected requests must not count as bridge usage")
	}
	res, body := post(base+"/chat/completions", token, `{"model":"deepseek-x","stream":true}`)
	if res.StatusCode != 200 || !strings.Contains(body, `"content":"hi"`) || !strings.Contains(body, "[DONE]") {
		t.Fatalf("stream not forwarded: %d %q", res.StatusCode, body)
	}
	if got, _ := sawAuth.Load().(string); got != "Bearer sk-real-secret" {
		t.Fatalf("upstream must receive the real key only, got %q", got)
	}
	if !grant.used() {
		t.Fatal("forwarded request must mark the grant as used")
	}
	mu.Lock()
	phases := []string{}
	for _, e := range events {
		phases = append(phases, e.Phase)
	}
	mu.Unlock()
	if !slices.Contains(phases, "headers") || !slices.Contains(phases, "connect") {
		t.Fatalf("expected request diagnostics from the bridge, got %v", phases)
	}

	req, _ := http.NewRequest(http.MethodGet, base+"/models", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	mres, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Data []struct{ ID string } `json:"data"`
	}
	_ = json.NewDecoder(mres.Body).Decode(&list)
	mres.Body.Close()
	if len(list.Data) != 1 || list.Data[0].ID != "deepseek-x" {
		t.Fatalf("models must expose only the granted model, got %+v", list.Data)
	}

	revoke()
	if res, _ := post(base+"/chat/completions", token, `{"model":"deepseek-x"}`); res.StatusCode != 401 {
		t.Fatalf("revoked token must be rejected, got %d", res.StatusCode)
	}
}

func TestBridgeHostKeepsProviderQuirkDetection(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.deepseek.com/v1":   "api.deepseek.com",
		"https://API.Moonshot.cn/v1":    "api.moonshot.cn",
		"http://[::1]:8080/v1":          "custom",
		"https://llmgw-bz.mlamp.cn/v1/": "llmgw-bz.mlamp.cn",
		"://broken":                     "custom",
	} {
		if got := bridgeHost(in); got != want {
			t.Fatalf("bridgeHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExhaustedBalanceIsNotPermissionOrRateLimit(t *testing.T) {
	for _, c := range []struct {
		code       int
		body, want string
	}{
		{403, `{"error":{"message":"令牌额度不足, 剩余额度: ¥0","code":"pre_consume_token_quota_failed"}}`, "balance"},
		{429, `{"error":{"code":"insufficient_quota","message":"You exceeded your current quota"}}`, "balance"},
		{402, `payment required`, "balance"},
		{429, `rate limit reached`, "capacity"},
		{403, `{"error":"forbidden"}`, "permission"},
	} {
		if got := httpIssue(c.code, c.body); got != c.want {
			t.Fatalf("httpIssue(%d, %q) = %q, want %q", c.code, c.body, got, c.want)
		}
	}
}

func TestInferBridgeModelCaps(t *testing.T) {
	ds4 := inferBridgeModelCaps("mlamp/deepseek-v4.1-flash", "")
	if ds4.ContextWindow != 256_000 || !ds4.Reasoning {
		t.Fatalf("expected DeepSeek V4 256k reasoning, got %+v", ds4)
	}
	gem := inferBridgeModelCaps("gemini-3.1-pro", "")
	if gem.ContextWindow != 1_000_000 || !gem.Reasoning {
		t.Fatalf("expected Gemini 1M reasoning, got %+v", gem)
	}
	small := inferBridgeModelCaps("Doubao-lite-32k", "")
	if small.ContextWindow != 32_768 || small.MaxTokens != 8_192 {
		t.Fatalf("expected 32k suffix respected, got %+v", small)
	}
	off := inferBridgeModelCaps("mlamp/deepseek-v4.1-flash", "off")
	if off.Reasoning {
		t.Fatalf("explicit effort=off must disable reasoning, got %+v", off)
	}
}

func TestBridgeAbortsOnMidStreamIdle(t *testing.T) {
	origIdle := chatStreamIdleTimeout
	chatStreamIdleTimeout = 120 * time.Millisecond
	t.Cleanup(func() { chatStreamIdleTimeout = origIdle })

	release := make(chan struct{})
	defer close(release)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"part"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer upstream.Close()
	local := httptest.NewServer(bridgeMux())
	defer local.Close()
	t.Setenv("TOMO_API_URL", local.URL)

	var sawIdleStage atomic.Bool
	token, _, revoke := issueBridgeGrant(upstream.URL+"/v1", "sk-real", "m1", func(c Chunk) {
		if strings.Contains(c.Stage, "长时间无响应") {
			sawIdleStage.Store(true)
		}
	})
	defer revoke()

	req, _ := http.NewRequest(http.MethodPost, bridgeBaseURL(upstream.URL+"/v1")+"/chat/completions", strings.NewReader(`{"model":"m1","stream":true}`))
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_, readErr := io.ReadAll(res.Body)
	if readErr == nil {
		t.Fatal("expected abrupt stream read error on mid-stream idle stall, got clean EOF")
	}
	if !sawIdleStage.Load() {
		t.Fatal("expected idle retry stage emitted")
	}
}

func TestUseCodingHarness(t *testing.T) {
	t.Setenv("TOMO_OPENAI_HARNESS", "")
	ws := Request{Room: model.Room{WorkDir: "/tmp/project"}}
	chat := Request{}
	cases := []struct {
		name    string
		harness string
		req     Request
		pi      bool
		want    bool
	}{
		{"auto workspace with pi", HarnessAuto, ws, true, true},
		{"auto chat stays built-in", HarnessAuto, chat, true, false},
		{"no pi installed", HarnessAuto, ws, false, false},
		{"forced chat", HarnessChat, ws, true, false},
		{"forced pi without workspace", HarnessPi, chat, true, true},
		{"observer never bridges", HarnessPi, Request{ObserverOnly: true}, true, false},
	}
	for _, c := range cases {
		if got := useCodingHarness(c.harness, c.req, c.pi); got != c.want {
			t.Fatalf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestWithLoopbackNoProxy(t *testing.T) {
	env := withLoopbackNoProxy([]string{"NO_PROXY=corp.local", "PATH=/bin"})
	last := env[len(env)-2]
	if last != "NO_PROXY=corp.local,127.0.0.1,localhost,::1" {
		t.Fatalf("unexpected NO_PROXY %q", last)
	}
}

// A fake pi proves the bridge wiring end to end: explicit provider/model
// flags, the provider extension, the single-turn token in the environment and
// a real request through tomod to the upstream with the real key.
func TestOpenAIRoutesWorkspaceTurnThroughPiBridge(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	if _, err := os.Stat("/usr/bin/curl"); err != nil {
		t.Skip("curl unavailable")
	}
	var upstreamAuth atomic.Value
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamAuth.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"ok"}}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer upstream.Close()
	local := httptest.NewServer(bridgeMux())
	defer local.Close()
	t.Setenv("TOMO_API_URL", local.URL)
	t.Setenv("TOMO_OPENAI_HARNESS", "")

	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	script := `#!/bin/sh
printf '%s\n' "$@" > ` + argsFile + `
case "$TOMO_BRIDGE_TOKEN" in tomo-bridge-*) ;; *) echo "no token" >&2; exit 3;; esac
base=$(printf '%s' "$TOMO_BRIDGE_PROVIDER" | sed -n 's/.*"baseUrl":"\([^"]*\)".*/\1/p')
/usr/bin/curl -s -H "Authorization: Bearer $TOMO_BRIDGE_TOKEN" -d '{"model":"team/model-1"}' "$base/chat/completions" > ` + filepath.Join(dir, "body") + `
echo '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"bridged"}}'
echo '{"type":"message_end","message":{"role":"assistant","usage":{"output":3}}}'
`
	if err := os.WriteFile(filepath.Join(dir, "pi"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")

	cfg := config.NewStore(t.TempDir())
	if err := cfg.Save(model.LocalConfig{OpenAIEndpoints: []model.OpenAIEndpoint{{
		ID: "gw", Name: "gw", BaseURL: upstream.URL + "/v1", APIKey: "sk-real", Models: []string{"team/model-1"},
	}}}); err != nil {
		t.Fatal(err)
	}
	r := NewMultiRunner(cfg)
	req := Request{
		Room:   model.Room{ID: "r1", WorkDir: t.TempDir()},
		Member: model.Member{Alias: "ds", Engine: model.EngineOpenAI, EndpointID: "gw", Model: "team/model-1"},
		Prompt: "hello",
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var text string
	var stages []string
	res, err := r.Run(ctx, req, func(c Chunk) {
		text += c.TextDelta
		if c.Stage != "" {
			stages = append(stages, c.Stage)
		}
	})
	if err != nil {
		t.Fatalf("bridged turn failed: %v (stages %v)", err, stages)
	}
	if text != "bridged" || res.CompletionTokens != 3 {
		t.Fatalf("unexpected reply %q tokens %d", text, res.CompletionTokens)
	}
	raw, _ := os.ReadFile(argsFile)
	args := strings.Split(strings.TrimSpace(string(raw)), "\n")
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--provider tomo-bridge --model team/model-1") || !strings.Contains(joined, "bridge.ts") {
		t.Fatalf("pi was not pointed at the bridge provider: %v", args)
	}
	if strings.Contains(joined, "sk-real") || strings.Contains(joined, "tomo-bridge-") {
		t.Fatal("credentials must never appear on the command line")
	}
	if got, _ := upstreamAuth.Load().(string); got != "Bearer sk-real" {
		t.Fatalf("upstream did not receive the real key via the bridge, got %q", got)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "body"))
	if !strings.Contains(string(body), `"content":"ok"`) {
		t.Fatalf("bridge did not stream the upstream body to pi: %q", body)
	}
}

// Pi that dies before reaching the bridge must not fail the turn.
func TestOpenAIFallsBackWhenPiCannotStart(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"built-in"}}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer upstream.Close()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pi"), []byte("#!/bin/sh\necho 'unknown option --provider' >&2\nexit 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("TOMO_OPENAI_HARNESS", "")
	cfg := config.NewStore(t.TempDir())
	_ = cfg.Save(model.LocalConfig{OpenAIEndpoints: []model.OpenAIEndpoint{{
		ID: "gw", Name: "gw", BaseURL: upstream.URL, APIKey: "k", Models: []string{"m"},
	}}})
	req := Request{
		Room:   model.Room{ID: "r1", WorkDir: t.TempDir()},
		Member: model.Member{Alias: "ds", Engine: model.EngineOpenAI, EndpointID: "gw", Model: "m"},
		Prompt: "hello",
	}
	var text string
	sawFallback := false
	_, err := NewMultiRunner(cfg).Run(t.Context(), req, func(c Chunk) {
		text += c.TextDelta
		if strings.Contains(c.Stage, "已切换内置引擎") {
			sawFallback = true
		}
	})
	if err != nil || text != "built-in" || !sawFallback {
		t.Fatalf("expected built-in fallback, got err=%v text=%q fallback=%v", err, text, sawFallback)
	}
}
