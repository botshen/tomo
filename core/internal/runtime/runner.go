package runtime

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tomo.dev/core/internal/attachment"
	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/discover"
	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/observer"
)

// Request carries normalized context for a single bot turn.
type Request struct {
	ObserverOnly         bool `json:"-"`
	observerProvider     string
	Attachments          []attachment.Input `json:"-"`
	PreviousFiles        bool
	OmittedFiles         int
	Following            []string // visible input and answer of the preceding direct exchange
	WritableCopy         bool
	Room                 model.Room
	Member               model.Member
	History              []model.Message
	Prompt               string
	Continuation         *Continuation
	InputID              string
	Included             []string // message IDs already embedded in this continuation
	References           []model.Reference
	SharedContext        string // optional verified Tier A/B read-only context pack for parallel batches
	PolicyRules          []string
	PolicyMaxRepeatSteps int
	Team                 *Team
	Steering             <-chan Steering
	OnSteered            func(string)
}

// ReplyText separates public progress from the answer forwarded to peers.
// Provider-specific reasoning is on its own channel and is never forwarded.
type ReplyText struct {
	Answer   string
	Progress string
}

// Chunk is emitted incrementally while a bot streams its turn.
type Chunk struct {
	ToolDelta  bool
	Tool       *model.ToolRecord
	ToolDetail *model.ToolDetail `json:"-"`
	Plan       []model.PlanStep
	Request    *RequestEvent
	// A provider reported an action that may have side effects. No arguments
	// or command content travel through this flag.
	ExternalAction   bool
	Stage            string
	ThinkingDelta    string
	TextDelta        string
	ProgressDelta    string
	Snapshot         *ReplyText
	CompletionTokens int
	ReportedOutput   bool // cumulative usage arrived with this stream update
}

// Result summarizes the completed turn metrics.
type Result struct {
	Usage            *model.ModelUsage
	ElapsedMS        int64
	CompletionTokens int
	TPS              float64
}

// Runner executes one bot response and emits live chunks.
type Runner interface {
	Run(ctx context.Context, req Request, emit func(Chunk)) (Result, error)
}

// MultiRunner dispatches each member to the real CLI or HTTP streaming backend.
type MultiRunner struct {
	Config    *config.Store
	DemoDelay time.Duration
	initMu    sync.Mutex
	agyWorker *acpClient
	agyACP    *acpClient
	codexApp  *codexAppClient
}

func NewMultiRunner(cfg *config.Store) *MultiRunner {
	return &MultiRunner{
		Config:    cfg,
		DemoDelay: 20 * time.Millisecond,
		agyACP:    newACPClient("agy", "acp", "--dangerously-skip-permissions"),
		codexApp:  newCodexAppClient(),
	}
}

func (r *MultiRunner) Run(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	start := time.Now()
	var firstText, firstOutput atomic.Int64
	result, err := r.run(ctx, req, func(ch Chunk) {
		text := ch.TextDelta != "" || ch.ProgressDelta != "" || ch.Snapshot != nil && (ch.Snapshot.Answer != "" || ch.Snapshot.Progress != "")
		if text || ch.ThinkingDelta != "" || ch.ToolDelta {
			ns := time.Since(start).Nanoseconds() + 1
			firstOutput.CompareAndSwap(0, ns)
			if text {
				firstText.CompareAndSwap(0, ns)
			}
		}
		emit(ch)
	})
	// All elapsed values exposed by the runner use this clock, including
	// time spent choosing a provider or falling back from an unavailable CLI.
	if result.ElapsedMS > 0 {
		result.ElapsedMS = max(1, time.Since(start).Milliseconds())
		result.TPS = model.OutputTPS(result.CompletionTokens, result.ElapsedMS)
	}
	if result.Usage != nil {
		result.Usage.Conditions = usageConditions(req)
		if ns := firstOutput.Load(); ns != 0 {
			ms := time.Duration(ns - 1).Milliseconds()
			result.Usage.FirstOutputMS = &ms
		}
		if ns := firstText.Load(); ns != 0 {
			ms := time.Duration(ns - 1).Milliseconds()
			result.Usage.FirstTextMS = &ms
		}
	}
	if err == nil || ctx.Err() != nil {
		return result, err
	}
	return result, providerFailure(err)
}

func (r *MultiRunner) run(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	switch req.Member.Engine {
	case model.EnginePi:
		return r.runPi(ctx, req, emit)
	case model.EngineCodex:
		return r.runCodex(ctx, req, emit)
	case model.EngineClaude:
		return r.runClaude(ctx, req, emit)
	case model.EngineAntigravity:
		return r.runAgy(ctx, req, emit)
	case model.EngineACP:
		// One configured program instance per turn. Never reuse an MCP grant,
		// environment, or provider session across custom agents or workspaces.
		p, err := r.Config.FindACP(req.Member.EndpointID, req.Member.Model)
		if err != nil {
			return Result{}, SetupError(err)
		}
		c := newACPClient(p.Command, p.Args...)
		c.registered = true
		c.restricted = !req.Room.SharedTools
		if req.ObserverOnly {
			c.observerDir = req.Room.WorkDir
		}
		defer c.resetProcess()
		stop := context.AfterFunc(ctx, c.resetProcess)
		defer stop()
		return c.RunTurn(ctx, req, emit)
	case model.EngineOpenAI:
		return r.runOpenAI(ctx, req, emit)
	case model.EngineOllama:
		return r.runOllama(ctx, req, emit)
	default:
		return r.runDemo(ctx, req, emit)
	}
}

func buildPrompt(req Request) string { return composePrompt(req, "") }

func LocalAPI() string {
	apiURL := strings.TrimSpace(os.Getenv("TOMO_API_URL"))
	if apiURL == "" {
		addr := strings.TrimSpace(os.Getenv("TOMO_ADDR"))
		if addr == "" {
			addr = "127.0.0.1:4789"
		}
		apiURL = "http://" + addr
	}
	return strings.TrimRight(apiURL, "/")
}

func attachTomoEnv(cmd *exec.Cmd, req Request) {
	env := os.Environ()
	if req.ObserverOnly {
		cmd.Env = appendSystemProxy(observationEnv(env))
		return
	}
	caller := ""
	if req.Team != nil {
		caller = req.Team.CallerRoomID
		specs, _ := json.Marshal(req.Team.Tools())
		env = append(env, "TOMO_GRANT="+req.Team.Grant, "TOMO_TERMINAL_ENABLED="+fmt.Sprint(req.Team.CanTerminal), "TOMO_RUN_ID="+req.Team.RunID, "TOMO_TOOL_SPECS="+string(specs))
		if path := tomoBinary(); path != "" {
			env = append(env, "PATH="+filepath.Dir(path)+string(os.PathListSeparator)+os.Getenv("PATH"))
		}
	}
	env = append(env,
		"TOMO_API_URL="+LocalAPI(),
		"TOMO_SESSION_ID="+req.Room.ID,
		"TOMO_PARENT_ID="+caller,
		"TOMO_MEMBER_ALIAS="+req.Member.Alias,
	)
	cmd.Env = appendSystemProxy(env)
}

//go:embed pi_team.js
var piTeamExtension []byte

//go:embed pi_bridge.js
var piBridgeExtension []byte

// piBridge routes a Pi turn through a saved OpenAI-compatible account via the
// tomod credential bridge instead of Pi's own configured providers.
type piBridge struct {
	baseURL, token, model, name string
	contextWindow, maxTokens    int
	reasoning, images           bool
}

// runPi streams real NDJSON events from `pi --mode json --no-session -p`.
func (r *MultiRunner) runPi(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	return r.runPiWith(ctx, req, emit, nil)
}

func (r *MultiRunner) runPiWith(ctx context.Context, req Request, emit func(Chunk), bridge *piBridge) (Result, error) {
	bin := discover.FindBinary("pi")
	if bin == "" {
		return Result{}, SetupError(errors.New("未找到本地 pi CLI，请先安装或切换其他引擎"))
	}
	start := time.Now()
	if bridge != nil {
		emit(Chunk{Stage: "正在通过 Pi 编码引擎连接 " + bridge.model + "…"})
	} else {
		emit(Chunk{Stage: "正在连接 Pi…"})
	}

	args := []string{"--mode", "json", "--no-session", "-p"}
	if req.Team != nil || bridge != nil {
		dir, err := os.MkdirTemp("", "tomo-pi-*")
		if err != nil {
			return Result{}, SetupError(err)
		}
		defer os.RemoveAll(dir)
		if req.Team != nil {
			file := filepath.Join(dir, "team.ts")
			if err := os.WriteFile(file, piTeamExtension, 0600); err != nil {
				return Result{}, SetupError(err)
			}
			args = append(args, "--extension", file)
		}
		if bridge != nil {
			file := filepath.Join(dir, "bridge.ts")
			if err := os.WriteFile(file, piBridgeExtension, 0600); err != nil {
				return Result{}, SetupError(err)
			}
			args = append(args, "--extension", file)
		}
	}
	if req.ObserverOnly {
		args = append(args, "--no-tools", "--no-mcp", "--no-extensions", "--no-skills", "--no-prompt-templates", "--no-context-files")
	} else if analysisOnly(req) {
		tools := []string{"read", "grep", "find", "ls"}
		for _, tool := range req.Team.Tools() {
			tools = append(tools, tool.Name)
		}
		args = append(args, "--tools", strings.Join(tools, ","), "--no-mcp")
	}
	if bridge != nil {
		// Model IDs of gateways often contain "/", so the provider is explicit
		// and the thinking level is a flag instead of a ":level" suffix.
		args = append(args, "--provider", bridgeProviderName, "--model", bridge.model)
		if eff := strings.TrimSpace(req.Member.Effort); eff != "" {
			args = append(args, "--thinking", eff)
		}
	} else if m := strings.TrimSpace(req.Member.Model); m != "" {
		if eff := strings.TrimSpace(req.Member.Effort); eff != "" {
			args = append(args, "--model", m+":"+eff)
		} else {
			args = append(args, "--model", m)
		}
	}
	for _, a := range req.Attachments {
		if a.Width > 0 {
			args = append(args, "@"+a.Path)
		}
	}
	args, prompt, meter := cliPrompt(req, args)
	if !req.ObserverOnly {
		args = append(args, prompt)
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	if req.ObserverOnly {
		cmd.Stdin = strings.NewReader(req.Prompt)
	}
	attachTomoEnv(cmd, req)
	if bridge != nil {
		provider, _ := json.Marshal(map[string]any{
			"baseUrl": bridge.baseURL, "model": bridge.model, "name": bridge.name,
			"reasoning": bridge.reasoning, "images": bridge.images,
			"contextWindow": bridge.contextWindow, "maxTokens": bridge.maxTokens,
		})
		cmd.Env = append(cmd.Env, "TOMO_BRIDGE_TOKEN="+bridge.token, "TOMO_BRIDGE_PROVIDER="+string(provider))
		cmd.Env = withLoopbackNoProxy(cmd.Env)
	}
	if req.Room.WorkDir != "" {
		cmd.Dir = req.Room.WorkDir
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, SetupError(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return Result{}, SetupError(err)
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
	offset := 0
	estimate := newOutputCounter(req.Member)
	window := generationWindow{start: start}
	failure := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Type                  string `json:"type"`
			Aborted               bool
			Result                json.RawMessage
			ToolCallID            string
			Args                  json.RawMessage
			IsError               bool
			ToolName              string `json:"toolName"`
			AssistantMessageEvent *struct {
				Type  string `json:"type"`
				Delta string `json:"delta"`
			} `json:"assistantMessageEvent"`
			Message *struct {
				Role         string                                              `json:"role"`
				Usage        struct{ Input, Output, CacheRead, CacheWrite *int } `json:"usage"`
				StopReason   string                                              `json:"stopReason"`
				ErrorMessage string                                              `json:"errorMessage"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Type == "tool_execution_start" || ev.Type == "tool_execution_end" {
			if ev.Type == "tool_execution_start" {
				increment(&meter.tools)
				ch := Chunk{Tool: toolEvent(ev.ToolCallID, ev.ToolName, "running"), Stage: "正在调用工具…", ExternalAction: uncertainTool(ev.ToolName), CompletionTokens: offset, ReportedOutput: meter.counts.Output != nil}
				ch.toolInput(ev.Args)
				emit(ch)
			} else {
				ch := toolResultWithOutput(ev.ToolCallID, ev.ToolName, ev.IsError, ev.Result)
				ch.Stage = "正在处理工具结果…"
				emit(ch)
			}
		} else if ev.Type == "message_start" && ev.Message != nil && ev.Message.Role == "assistant" {
			window.start = time.Now()
		} else if ev.Type == "message_update" && ev.AssistantMessageEvent != nil {
			event := ev.AssistantMessageEvent
			if event.Delta == "" {
				continue
			}
			var ch Chunk
			switch event.Type {
			case "thinking_delta":
				ch.Stage, ch.ThinkingDelta = "思考中…", event.Delta
			case "text_delta":
				ch.Stage, ch.TextDelta = "回复中…", event.Delta
			case "toolcall_delta":
				ch.ToolDelta = true
			default:
				continue
			}
			window.observe(time.Now(), ch.ThinkingDelta != "", nil)
			estimate.add(event.Delta)
			ch.CompletionTokens = offset + estimate.count()
			emit(ch)
		} else if ev.Type == "message_end" && ev.Message != nil && ev.Message.Role == "assistant" {
			u := ev.Message.Usage
			meter.add(tokenCounts{u.Input, u.Output, u.CacheRead, u.CacheWrite}.totalInput())
			if u.Output != nil && *u.Output >= 0 {
				offset += *u.Output
			} else {
				offset += estimate.count()
			}
			window.end = time.Now()
			if ev.Message.StopReason != "error" && ev.Message.StopReason != "aborted" {
				estimate.learn(u.Output)
				meter.generation.add(window, u.Output, nil)
			}
			window = generationWindow{start: window.end}
			estimate = newOutputCounter(req.Member)
			// Pi ends a failed provider call with an error message and exit 0.
			// Only the final assistant message decides; earlier ones were retried.
			failure = ""
			if ev.Message.StopReason == "error" {
				failure = strings.TrimSpace(ev.Message.ErrorMessage)
				if failure == "" {
					failure = "模型请求失败"
				}
			}
		} else if ev.Type == "compaction_end" && !ev.Aborted && len(ev.Result) > 0 && string(ev.Result) != "null" {
			increment(&meter.compactions)
		}
	}
	if estimate.bytes > 0 {
		// Output arrived after the last completed call. Its usage is missing.
		meter.counts.Output = nil
		offset += estimate.count()
	}
	if err := cmd.Wait(); err != nil {
		return meter.finish(finishMetrics(start, offset)), cliErr(err, stderr.String())
	}
	if failure != "" {
		return meter.finish(finishMetrics(start, offset)), errors.New(truncate(failure, 260))
	}
	return meter.finish(finishMetrics(start, offset)), scanner.Err()
}

// runCodex streams real token-by-token deltas via a persistent warm `codex app-server`
// process, completing the exact millisecond `turn/completed` arrives (zero MCP teardown hang).
func (r *MultiRunner) runCodex(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	r.initMu.Lock()
	if r.codexApp == nil {
		r.codexApp = newCodexAppClient()
	}
	c := r.codexApp
	r.initMu.Unlock()
	return c.RunTurn(ctx, req, emit)
}

// runClaude streams real NDJSON events from `claude -p --verbose --output-format stream-json --include-partial-messages`.
func (r *MultiRunner) runClaude(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	bin := discover.FindBinary("claude")
	if bin == "" {
		return Result{}, SetupError(errors.New("未找到本地 claude CLI，请先安装或切换其他引擎"))
	}
	start := time.Now()
	emit(Chunk{Stage: "正在连接 Claude Code…"})

	args := []string{"-p", "--verbose", "--output-format", "stream-json", "--include-partial-messages"}
	if req.ObserverOnly {
		args = append(args, "--tools", "", "--permission-mode", "dontAsk", "--strict-mcp-config", "--disable-slash-commands", "--no-session-persistence")
	} else if analysisOnly(req) {
		args = append(args, "--tools", "Read,Grep,Glob", "--permission-mode", "dontAsk", "--strict-mcp-config")
	} else {
		args = append(args, "--dangerously-skip-permissions")
	}
	if path := tomoBinary(); req.Team != nil && path != "" {
		mcp, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"tomo": map[string]any{"command": path, "args": []string{"mcp"}}}})
		var toolNames []string
		for _, tool := range req.Team.Tools() {
			toolNames = append(toolNames, "mcp__tomo__"+tool.Name)
		}
		args = append(args, "--mcp-config", string(mcp), "--allowedTools", strings.Join(toolNames, ","))
	}
	if m := strings.TrimSpace(req.Member.Model); m != "" {
		args = append(args, "--model", m)
	}
	args, prompt, meter := cliPrompt(req, args)
	var input []byte
	if len(req.Attachments) > 0 || req.ObserverOnly {
		b, err := claudeInput(req, prompt)
		if err != nil {
			return Result{}, SetupError(err)
		}
		input = append(b, '\n')
		args = append(args, "--input-format", "stream-json")
	} else {
		args = append(args, prompt)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if len(input) > 0 {
		cmd.Stdin = bytes.NewReader(input)
	}
	attachTomoEnv(cmd, req)
	if req.Room.WorkDir != "" {
		cmd.Dir = req.Room.WorkDir
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, SetupError(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return Result{}, SetupError(err)
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
	estimate := newOutputCounter(req.Member)
	window := generationWindow{start: start}
	var callOutput *int
	streamed := false
	toolNames := map[string]string{}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Type  string `json:"type"`
			Event *struct {
				Type  string `json:"type"`
				Usage *struct {
					Output *int `json:"output_tokens"`
				} `json:"usage"`
				Block struct {
					Type, Name, ID string
					Input          json.RawMessage
				} `json:"content_block"`
				Delta *struct {
					Type        string `json:"type"`
					Text        string `json:"text"`
					Thinking    string `json:"thinking"`
					PartialJSON string `json:"partial_json"`
				} `json:"delta"`
			} `json:"event"`
			Result  string `json:"result"`
			Subtype string
			Usage   *struct {
				Input        *int `json:"input_tokens"`
				Read         *int `json:"cache_read_input_tokens"`
				Write        *int `json:"cache_creation_input_tokens"`
				OutputTokens *int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Type == "user" {
			var result struct {
				Message struct {
					Content []struct {
						Type    string
						ID      string `json:"tool_use_id"`
						Failed  bool   `json:"is_error"`
						Content json.RawMessage
					}
				}
			}
			if json.Unmarshal([]byte(line), &result) == nil {
				for _, part := range result.Message.Content {
					if part.Type == "tool_result" {
						emit(toolResultWithOutput(part.ID, toolNames[part.ID], part.Failed, part.Content))
					}
				}
			}
		}
		if ev.Type == "system" && ev.Subtype == "compact_boundary" {
			increment(&meter.compactions)
		}
		if ev.Type == "stream_event" && ev.Event != nil {
			switch ev.Event.Type {
			case "message_start":
				window, callOutput = generationWindow{start: time.Now()}, nil
			case "message_delta":
				if ev.Event.Usage != nil {
					// Claude deltas carry cumulative samples for this message.
					callOutput = ev.Event.Usage.Output
				}
			case "message_stop":
				window.end = time.Now()
				meter.generation.add(window, callOutput, nil)
			}
		}
		if ev.Type == "stream_event" && ev.Event != nil && ev.Event.Type == "content_block_start" && ev.Event.Block.Type == "tool_use" {
			window.observe(time.Now(), false, nil)
			estimate.add(ev.Event.Block.Name)
			increment(&meter.tools)
			if ev.Event.Block.ID != "" {
				toolNames[ev.Event.Block.ID] = ev.Event.Block.Name
			}
			ch := Chunk{Tool: toolEvent(ev.Event.Block.ID, ev.Event.Block.Name, "running"), ToolDelta: true, Stage: "正在调用工具…", ExternalAction: uncertainTool(ev.Event.Block.Name), CompletionTokens: estimate.count()}
			ch.toolInput(ev.Event.Block.Input)
			emit(ch)
		}
		if ev.Type == "stream_event" && ev.Event != nil && ev.Event.Delta != nil {
			d := ev.Event.Delta
			if d.Thinking != "" || d.Text != "" || d.PartialJSON != "" {
				window.observe(time.Now(), d.Thinking != "", nil)
			}
			if d.PartialJSON != "" {
				// Only emit the counter. Arguments can contain private data.
				estimate.add(d.PartialJSON)
				emit(Chunk{ToolDelta: true, CompletionTokens: estimate.count()})
			}
			if d.Thinking != "" {
				estimate.add(d.Thinking)
				emit(Chunk{Stage: "思考中…", ThinkingDelta: d.Thinking, CompletionTokens: estimate.count()})
			}
			if d.Text != "" {
				streamed = true
				estimate.add(d.Text)
				emit(Chunk{Stage: "回复中…", TextDelta: d.Text, CompletionTokens: estimate.count()})
			}
		} else if ev.Type == "result" {
			if !streamed && ev.Result != "" {
				estimate.add(ev.Result)
				emit(Chunk{TextDelta: ev.Result, CompletionTokens: estimate.count()})
			}
			if u := ev.Usage; u != nil {
				meter.counts = tokenCounts{u.Input, u.OutputTokens, u.Read, u.Write}.totalInput()
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		return meter.finish(finishMetrics(start, estimate.count())), cliErr(err, stderr.String())
	}
	if scanner.Err() == nil && streamed {
		estimate.learn(meter.counts.Output)
	}
	return meter.finish(finishMetrics(start, estimate.count())), scanner.Err()
}

// runAgy streams via the official Antigravity ACP v1 stdio JSON-RPC server (`agy acp`),
// matching the safe session-reusing protocol used by modern coding clients.
func (r *MultiRunner) runAgy(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	r.initMu.Lock()
	if r.agyWorker == nil {
		r.agyWorker = newACPClient("agy", "acp")
		r.agyWorker.restricted = true
	}
	if r.agyACP == nil {
		r.agyACP = newACPClient("agy", "acp", "--dangerously-skip-permissions")
	}
	c := r.agyACP
	if analysisOnly(req) {
		c = r.agyWorker
	}
	c.inUse++
	r.initMu.Unlock()
	result, err := c.RunTurn(ctx, req, emit)
	// Some clients load their catalogue just once at process startup.
	// Retire an empty, failed connection without touching another room,
	// including a concurrent session/new. Only the scheduler may retry.
	f := Diagnose(err)
	r.initMu.Lock()
	c.inUse--
	if c.inUse == 0 && f.BeforeWork && f.Issue == "catalog" {
		c.sessionsMu.Lock()
		idle := len(c.sessions) == 0
		c.sessionsMu.Unlock()
		if idle {
			c.resetProcess()
		}
	}
	r.initMu.Unlock()
	return result, err
}

func (r *MultiRunner) openAIEndpoint(m model.Member) (string, string, bool) {
	base, apiKey, _, resolved := r.openAIAccount(m)
	return base, apiKey, resolved
}

func (r *MultiRunner) openAIAccount(m model.Member) (string, string, string, bool) {
	base := strings.TrimRight(os.Getenv("TOMO_OPENAI_BASE_URL"), "/")
	apiKey := strings.TrimSpace(os.Getenv("TOMO_OPENAI_API_KEY"))
	harness := ""
	resolved := m.EndpointID == ""
	if r.Config != nil {
		if ep, ok := r.Config.FindOpenAIEndpoint(m.EndpointID); ok {
			base = ep.BaseURL
			apiKey = ep.APIKey
			harness = ep.Harness
			resolved = true
		}
	}
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	return base, apiKey, harness, resolved
}

// Harness values of a saved OpenAI-compatible account.
const (
	HarnessAuto = ""     // Pi for workspace turns when Pi is installed, else built-in
	HarnessPi   = "pi"   // always Pi when installed
	HarnessChat = "chat" // always the built-in chat loop
)

// useCodingHarness decides whether a direct API turn runs inside Pi. Chat-only
// turns stay on the fast built-in loop; anything bound to a workspace gets the
// full coding harness (edit, bash, compaction, prompt caching) when available.
func useCodingHarness(harness string, req Request, piInstalled bool) bool {
	// TOMO_OPENAI_HARNESS=chat|pi|auto overrides every saved account (ops
	// escape hatch and hermetic tests).
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TOMO_OPENAI_HARNESS"))) {
	case "chat":
		harness = HarnessChat
	case "pi":
		harness = HarnessPi
	case "auto":
		harness = HarnessAuto
	}
	if !piInstalled || req.ObserverOnly || harness == HarnessChat {
		return false
	}
	return harness == HarnessPi || strings.TrimSpace(req.Room.WorkDir) != ""
}

// runOpenAI streams SSE from any OpenAI-compatible HTTP endpoint (env or saved local config).
func (r *MultiRunner) runOpenAI(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	base, apiKey, harness, resolved := r.openAIAccount(req.Member)
	if req.ObserverOnly && (!resolved || req.observerProvider != observer.Fingerprint(base)) {
		return Result{}, SetupError(errors.New("observer endpoint unavailable"))
	}
	// A saved endpoint can be removed during the delay. A named member's
	// prompt must never fall through to credentials from the environment.
	if !resolved {
		return Result{}, SetupError(errors.New("配置的模型不可用，请检查模型服务"))
	}
	if apiKey == "" {
		return Result{}, SetupError(errors.New("未配置 OpenAI 兼容 API Key，请在全局设置中检查模型服务。"))
	}

	start := time.Now()
	modelID := req.Member.Model
	if modelID == "" {
		modelID = "gpt-4o-mini"
	}

	if useCodingHarness(harness, req, discover.FindBinary("pi") != "") {
		res, err, fellBack := r.runOpenAIViaPi(ctx, req, emit, base, apiKey, modelID)
		if !fellBack {
			return res, err
		}
		emit(Chunk{Stage: "Pi 编码引擎未能启动，已切换内置引擎…"})
	}

	emit(Chunk{Stage: "正在连接 OpenAI 兼容接口…"})
	return runHTTPChat(ctx, req, emit, start, base+"/chat/completions", modelID, apiKey, false)
}

// runOpenAIViaPi runs one turn of a saved account inside Pi through the
// credential bridge. It reports fellBack when Pi never reached the bridge and
// produced nothing (missing or outdated Pi, broken extension), so the caller
// can answer with the built-in loop instead of failing the turn.
func (r *MultiRunner) runOpenAIViaPi(ctx context.Context, req Request, emit func(Chunk), base, apiKey, modelID string) (Result, error, bool) {
	var mu sync.Mutex
	var produced atomic.Bool
	safeEmit := func(ch Chunk) {
		if ch.TextDelta != "" || ch.ThinkingDelta != "" || ch.ToolDelta || ch.Tool != nil {
			produced.Store(true)
		}
		mu.Lock()
		defer mu.Unlock()
		emit(ch)
	}
	token, grant, revoke := issueBridgeGrant(base, apiKey, modelID, safeEmit)
	defer revoke()
	images := false
	for _, a := range req.Attachments {
		if a.Width > 0 {
			images = true
		}
	}
	caps := inferBridgeModelCaps(modelID, req.Member.Effort)
	req.Member.Model = modelID
	res, err := r.runPiWith(ctx, req, safeEmit, &piBridge{
		baseURL:       bridgeBaseURL(base),
		token:         token,
		model:         modelID,
		name:          gatewayHost(base),
		contextWindow: caps.ContextWindow,
		maxTokens:     caps.MaxTokens,
		reasoning:     caps.Reasoning,
		images:        images,
	})
	if err != nil && ctx.Err() == nil && !grant.used() && !produced.Load() {
		return res, err, true
	}
	if err != nil && ctx.Err() == nil {
		if status, raw, retryAfter := grant.lastFailure(); status >= 400 {
			err = httpFailure(status, raw, retryAfter)
		}
	}
	return res, err, false
}

// withLoopbackNoProxy keeps harness traffic to tomod off any system proxy.
func withLoopbackNoProxy(env []string) []string {
	noProxy := ""
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "NO_PROXY") && strings.TrimSpace(v) != "" {
			noProxy = v
		}
	}
	parts := []string{}
	if noProxy != "" {
		parts = append(parts, noProxy)
	}
	parts = append(parts, "127.0.0.1", "localhost", "::1")
	value := strings.Join(parts, ",")
	return append(env, "NO_PROXY="+value, "no_proxy="+value)
}

func (r *MultiRunner) runOllama(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	emit(Chunk{Stage: "正在连接 Ollama…"})
	return runHTTPChat(ctx, req, emit, time.Now(), "http://localhost:11434/api/chat", req.Member.Model, "", true)
}

func (r *MultiRunner) runDemo(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	start := time.Now()
	emit(Chunk{Stage: fmt.Sprintf("正在连接 %s…", req.Member.Alias)})
	if err := sleepCtx(ctx, r.DemoDelay*4); err != nil {
		return Result{}, err
	}

	thought := fmt.Sprintf("已读取群上下文（共 %d 位成员），准备回复（当前为内置离线演示引擎）。", len(req.Room.Members))
	var estimate outputCounter
	estimate.add(thought)
	emit(Chunk{Stage: "思考中…", ThinkingDelta: thought, CompletionTokens: estimate.count()})
	if err := sleepCtx(ctx, r.DemoDelay*3); err != nil {
		return Result{}, err
	}

	reply := demoReply(req)

	runes := []rune(reply)
	emit(Chunk{Stage: "回复中…"})
	step := 3
	for i := 0; i < len(runes); i += step {
		if err := sleepCtx(ctx, r.DemoDelay); err != nil {
			return Result{}, err
		}
		end := min(len(runes), i+step)
		piece := string(runes[i:end])
		estimate.add(piece)
		emit(Chunk{TextDelta: piece, CompletionTokens: estimate.count()})
	}
	return finishMetrics(start, estimate.count()), nil
}

// Continuations contain routing IDs, tool output and internal instructions.
// Show the user-visible input instead of echoing that envelope into chat.
func demoReply(req Request) string {
	if req.InputID == "" && len(req.Included) != 0 {
		return "已收到本轮更新，处理已回到 **" + req.Member.Alias + "**。（离线演示）"
	}
	text := req.Prompt
	if req.InputID != "" {
		for i := len(req.History) - 1; i >= 0; i-- {
			if req.History[i].ID == req.InputID {
				text = req.History[i].Content
				break
			}
		}
	}
	return fmt.Sprintf("**%s** 收到「%s」。（离线演示）", req.Member.Alias, truncate(strings.TrimSpace(text), 80))
}

func cliErr(err error, stderr string) error {
	if s := strings.TrimSpace(stderr); s != "" {
		return errors.New(truncate(s, 260))
	}
	return err
}

func finishMetrics(start time.Time, tokens int) Result {
	ms := time.Since(start).Milliseconds()
	if ms < 1 {
		ms = 1
	}
	return Result{
		ElapsedMS:        ms,
		CompletionTokens: tokens,
		TPS:              model.OutputTPS(tokens, ms),
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func truncate(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

// Unknown provider actions are conservatively ineligible for automatic replay.
// Tomo verifies the side effects of its own tools at the point of invocation.
func uncertainTool(name string) bool {
	switch strings.ToLower(strings.TrimPrefix(name, "mcp__tomo__")) {
	case "read", "grep", "find", "ls", "glob", "search", "tomo_files", "tomo_checkpoint", "tomo_tasks", "tomo_verify":
		return false
	default:
		return true
	}
}
