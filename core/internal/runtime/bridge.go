package runtime

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Credential bridge
//
// A saved OpenAI-compatible account can be driven by a full local coding
// harness (Pi) without that harness ever seeing the real API key. For each
// turn tomod issues a random loopback token bound to exactly one upstream base
// URL and one model. The harness talks to tomod on 127.0.0.1; tomod checks the
// token and the requested model, swaps in the real credential and streams the
// upstream response back unchanged. The token dies with the turn.

const (
	bridgeProviderName = "tomo-bridge"
	bridgeMaxBody      = 32 << 20
	bridgeGrantTTL     = 2 * time.Hour
)

var bridgeHostHint = regexp.MustCompile(`^[a-z0-9.-]{1,120}$`)

type bridgeGrant struct {
	base, key, model, host string
	expires                time.Time
	emit                   func(Chunk)
	rounds                 atomic.Int32

	mu         sync.Mutex
	failStatus int
	failBody   []byte
	failRetry  string
}

func (g *bridgeGrant) used() bool { return g.rounds.Load() > 0 }

// lastFailure is the most recent upstream error response, cleared by any later
// success. It lets the turn report the provider's own status and message
// (quota, auth, model) instead of the harness's paraphrase.
func (g *bridgeGrant) lastFailure() (int, []byte, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.failStatus, g.failBody, g.failRetry
}

func (g *bridgeGrant) recordStatus(status int, body []byte, retryAfter string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if status < 400 {
		g.failStatus, g.failBody, g.failRetry = 0, nil, ""
		return
	}
	g.failStatus, g.failBody, g.failRetry = status, body, retryAfter
}

var bridgeGrants = struct {
	sync.Mutex
	m map[string]*bridgeGrant
}{m: map[string]*bridgeGrant{}}

// bridgeHost keeps the upstream hostname visible in the loopback URL. Pi picks
// provider quirks (max_tokens field, reasoning format, store support) from the
// base URL, so the bridge must not hide which service is behind it.
func bridgeHost(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return "custom"
	}
	h := strings.ToLower(u.Hostname())
	if !bridgeHostHint.MatchString(h) {
		return "custom"
	}
	return h
}

// bridgeBaseURL is the OpenAI-compatible base URL a harness should use.
func bridgeBaseURL(upstream string) string {
	return LocalAPI() + "/api/bridge/" + bridgeHost(upstream) + "/v1"
}

// issueBridgeGrant registers a single-turn credential. The returned revoke
// must be called when the turn ends.
func issueBridgeGrant(base, key, model string, emit func(Chunk)) (token string, grant *bridgeGrant, revoke func()) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(err)
	}
	token = "tomo-bridge-" + base64.RawURLEncoding.EncodeToString(raw[:])
	g := &bridgeGrant{
		base:    strings.TrimRight(base, "/"),
		key:     key,
		model:   model,
		host:    bridgeHost(base),
		expires: time.Now().Add(bridgeGrantTTL),
		emit:    emit,
	}
	bridgeGrants.Lock()
	now := time.Now()
	for t, old := range bridgeGrants.m {
		if now.After(old.expires) {
			delete(bridgeGrants.m, t)
		}
	}
	bridgeGrants.m[token] = g
	bridgeGrants.Unlock()
	return token, g, func() {
		bridgeGrants.Lock()
		delete(bridgeGrants.m, token)
		bridgeGrants.Unlock()
	}
}

func lookupBridgeGrant(r *http.Request) *bridgeGrant {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !strings.HasPrefix(token, "tomo-bridge-") {
		return nil
	}
	bridgeGrants.Lock()
	defer bridgeGrants.Unlock()
	g := bridgeGrants.m[token]
	if g == nil || time.Now().After(g.expires) {
		return nil
	}
	return g
}

func bridgeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": msg, "type": "tomo_bridge"}})
}

// BridgeHandler serves /api/bridge/{host}/v1/chat/completions and /models.
func BridgeHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g := lookupBridgeGrant(r)
		if g == nil {
			bridgeError(w, http.StatusUnauthorized, "Tomo bridge token is invalid or expired")
			return
		}
		if r.PathValue("host") != g.host {
			bridgeError(w, http.StatusForbidden, "Tomo bridge token is bound to a different service")
			return
		}
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/v1/models"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"object": "list",
				"data":   []map[string]string{{"id": g.model, "object": "model", "owned_by": "tomo"}},
			})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
			body, err := io.ReadAll(io.LimitReader(r.Body, bridgeMaxBody+1))
			if err != nil {
				bridgeError(w, http.StatusBadRequest, "request body could not be read")
				return
			}
			if len(body) > bridgeMaxBody {
				bridgeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
				return
			}
			var probe struct {
				Model string `json:"model"`
			}
			if json.Unmarshal(body, &probe) != nil || probe.Model != g.model {
				bridgeError(w, http.StatusForbidden, "model is not granted for this turn")
				return
			}
			forwardBridge(w, r, g, body)
		default:
			bridgeError(w, http.StatusNotFound, "unsupported bridge route")
		}
	})
}

var hopHeaders = map[string]bool{
	"Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true, "Proxy-Authorization": true,
	"Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true, "Content-Length": true,
}

type bridgeModelCaps struct {
	ContextWindow int
	MaxTokens     int
	Reasoning     bool
}

// inferBridgeModelCaps gives Pi realistic context-window, output-limit and
// reasoning hints for models on custom OpenAI-compatible gateways so Pi neither
// compacts 256k/1M models prematurely nor overflows 32k models.
func inferBridgeModelCaps(modelID, effort string) bridgeModelCaps {
	m := strings.ToLower(strings.TrimSpace(modelID))
	caps := bridgeModelCaps{ContextWindow: 128_000, MaxTokens: 16_384}
	switch {
	case strings.Contains(m, "gemini-2.5") || strings.Contains(m, "gemini-3") || strings.Contains(m, "gemini-4"):
		caps = bridgeModelCaps{ContextWindow: 1_000_000, MaxTokens: 65_536, Reasoning: true}
	case strings.Contains(m, "claude-"):
		caps = bridgeModelCaps{ContextWindow: 200_000, MaxTokens: 32_768, Reasoning: !strings.Contains(m, "haiku-3")}
	case strings.Contains(m, "deepseek-v4"):
		caps = bridgeModelCaps{ContextWindow: 256_000, MaxTokens: 65_536, Reasoning: true}
	case strings.Contains(m, "deepseek-r1") || strings.Contains(m, "deepseek-reasoner"):
		caps = bridgeModelCaps{ContextWindow: 128_000, MaxTokens: 32_768, Reasoning: true}
	case strings.Contains(m, "deepseek"):
		caps = bridgeModelCaps{ContextWindow: 128_000, MaxTokens: 16_384}
	case strings.Contains(m, "kimi-k2") || strings.Contains(m, "kimi-k3"):
		caps = bridgeModelCaps{ContextWindow: 256_000, MaxTokens: 32_768, Reasoning: true}
	case strings.Contains(m, "qwen3") || strings.Contains(m, "qwen4") || strings.Contains(m, "qwq"):
		caps = bridgeModelCaps{ContextWindow: 256_000, MaxTokens: 32_768, Reasoning: true}
	case strings.Contains(m, "glm-5") || strings.Contains(m, "glm-4.5"):
		caps = bridgeModelCaps{ContextWindow: 200_000, MaxTokens: 32_768, Reasoning: true}
	case strings.Contains(m, "gpt-5") || strings.Contains(m, "gpt-6") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4"):
		caps = bridgeModelCaps{ContextWindow: 256_000, MaxTokens: 32_768, Reasoning: true}
	case strings.Contains(m, "doubao-seed"):
		caps = bridgeModelCaps{ContextWindow: 256_000, MaxTokens: 32_768, Reasoning: !strings.Contains(m, "nothinking")}
	case strings.Contains(m, "minimax-m2") || strings.Contains(m, "minimax-m4"):
		caps = bridgeModelCaps{ContextWindow: 200_000, MaxTokens: 32_768, Reasoning: true}
	}
	if strings.Contains(m, "thinking") || strings.Contains(m, "reason") {
		caps.Reasoning = true
	}
	if strings.Contains(m, "nothinking") {
		caps.Reasoning = false
	}
	// Honor explicit context suffixes such as "-4k", "-32k", "-128k", "-256k".
	switch {
	case strings.HasSuffix(m, "-4k"):
		caps.ContextWindow = 4_096
		caps.MaxTokens = min(caps.MaxTokens, 2_048)
	case strings.HasSuffix(m, "-8k"):
		caps.ContextWindow = 8_192
		caps.MaxTokens = min(caps.MaxTokens, 4_096)
	case strings.HasSuffix(m, "-32k"):
		caps.ContextWindow = 32_768
		caps.MaxTokens = min(caps.MaxTokens, 8_192)
	case strings.HasSuffix(m, "-128k"):
		caps.ContextWindow = 128_000
	case strings.HasSuffix(m, "-256k"):
		caps.ContextWindow = 256_000
	case strings.HasSuffix(m, "-1m"):
		caps.ContextWindow = 1_000_000
	}
	if eff := strings.ToLower(strings.TrimSpace(effort)); eff != "" {
		caps.Reasoning = eff != "off"
	}
	return caps
}

func forwardBridge(w http.ResponseWriter, r *http.Request, g *bridgeGrant, body []byte) {
	round := int(g.rounds.Add(1))
	emit := g.emit
	if emit == nil {
		emit = func(Chunk) {}
	}
	ctx := traceHTTP(r.Context(), emit, g.base, g.model, round)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		bridgeError(w, http.StatusBadGateway, "upstream request could not be built")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if accept := r.Header.Get("Accept"); accept != "" {
		req.Header.Set("Accept", accept)
	}
	if ua := r.Header.Get("User-Agent"); ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	if g.key != "" {
		req.Header.Set("Authorization", "Bearer "+g.key)
	}
	client := getChatHTTPClient()
	res, err := client.Do(req)
	if err != nil {
		client.CloseIdleConnections()
		if r.Context().Err() != nil {
			return
		}
		emit(Chunk{Stage: "模型网关无响应，Pi 正在重试…"})
		status := http.StatusBadGateway
		if isTimeoutErr(err) {
			status = http.StatusGatewayTimeout
		}
		bridgeError(w, status, Diagnose(err).Issue)
		return
	}
	defer func() {
		_ = res.Body.Close()
		// Never let the next round reuse a socket a reverse proxy may have
		// half-closed while Pi was running tools.
		client.CloseIdleConnections()
	}()
	emit(Chunk{Request: &RequestEvent{Phase: "headers", Round: round, Status: res.StatusCode}})
	for k, vs := range res.Header {
		if hopHeaders[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	if res.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		g.recordStatus(res.StatusCode, raw, res.Header.Get("Retry-After"))
		w.WriteHeader(res.StatusCode)
		_, _ = w.Write(raw)
		return
	}
	g.recordStatus(res.StatusCode, nil, "")
	w.WriteHeader(res.StatusCode)
	rc := http.NewResponseController(w)
	idleBody := newIdleTimeoutReader(res.Body, chatStreamIdleTimeout)
	defer idleBody.Close()
	buf := make([]byte, 32<<10)
	for {
		n, readErr := idleBody.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return
			}
			_ = rc.Flush()
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) && r.Context().Err() == nil {
				if errors.Is(readErr, errChatStreamIdle) {
					emit(Chunk{Stage: "模型流长时间无响应，Pi 正在重试…"})
				} else {
					emit(Chunk{Stage: "模型流中断，Pi 正在恢复…"})
				}
				// Force an abrupt connection close instead of a clean chunked
				// EOF so Pi treats the stalled stream as interrupted and retries.
				panic(http.ErrAbortHandler)
			}
			return
		}
	}
}
