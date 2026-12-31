package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/discover"
	"tomo.dev/core/internal/model"
)

// Request carries normalized context for a single bot turn.
type Request struct {
	Room    model.Room
	Member  model.Member
	History []model.Message
	Prompt  string
}

// Chunk is emitted incrementally while a bot streams its turn.
type Chunk struct {
	Stage            string
	ThinkingDelta    string
	TextDelta        string
	CompletionTokens int
}

// Result summarizes the completed turn metrics.
type Result struct {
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
}

func NewMultiRunner(cfg *config.Store) *MultiRunner {
	return &MultiRunner{
		Config:    cfg,
		DemoDelay: 20 * time.Millisecond,
	}
}

func (r *MultiRunner) Run(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	switch req.Member.Engine {
	case model.EnginePi:
		return r.runPi(ctx, req, emit)
	case model.EngineCodex:
		return r.runCodex(ctx, req, emit)
	case model.EngineClaude:
		return r.runClaude(ctx, req, emit)
	case model.EngineAntigravity:
		return r.runAgy(ctx, req, emit)
	case model.EngineOpenAI:
		return r.runOpenAI(ctx, req, emit)
	case model.EngineOllama:
		return r.runOllama(ctx, req, emit)
	default:
		return r.runDemo(ctx, req, emit)
	}
}

func buildPrompt(req Request) string {
	var b strings.Builder
	if strings.TrimSpace(req.Member.Soul) != "" {
		b.WriteString("Your Soul / Persona:\n")
		b.WriteString(strings.TrimSpace(req.Member.Soul))
		b.WriteString("\n\n")
	}
	if req.Member.IsSteward && len(req.Room.Members) > 1 {
		var peers []string
		for _, m := range req.Room.Members {
			if m.ID != req.Member.ID {
				peers = append(peers, fmt.Sprintf("@%s (%s)", m.Alias, m.Engine))
			}
		}
		b.WriteString("You are the Steward of this Tomo group chat.\n")
		if len(peers) > 0 {
			b.WriteString("Other members in this group: " + strings.Join(peers, ", ") + ".\n")
			b.WriteString("If a task benefits from delegating to another member in their own sub-thread, you may run the `tomo` CLI:\n")
			b.WriteString("  tomo spawn --parent \"$TOMO_SESSION_ID\" --member <alias> --title \"<short title>\" --prompt \"<task>\" --wait\n")
			b.WriteString("  tomo read <subthread_id>\n")
			b.WriteString("Only spawn sub-threads when genuinely helpful; for casual messages reply directly and concisely.\n\n")
		}
	}
	// Include last few turns of conversation context for multi-turn continuity.
	var recent []model.Message
	for _, m := range req.History {
		if m.Status == model.StatusDone && m.AuthorKind != "system" && strings.TrimSpace(m.Content) != "" {
			recent = append(recent, m)
		}
	}
	if len(recent) > 8 {
		recent = recent[len(recent)-8:]
	}
	if len(recent) > 1 {
		b.WriteString("Recent group chat history:\n")
		for _, m := range recent[:len(recent)-1] {
			b.WriteString(fmt.Sprintf("- %s: %s\n", m.AuthorName, truncate(strings.TrimSpace(m.Content), 300)))
		}
		b.WriteString("\n")
	}
	b.WriteString("Latest message:\n")
	b.WriteString(req.Prompt)
	return b.String()
}

func attachTomoEnv(cmd *exec.Cmd, req Request) {
	env := os.Environ()
	apiURL := strings.TrimSpace(os.Getenv("TOMO_API_URL"))
	if apiURL == "" {
		addr := strings.TrimSpace(os.Getenv("TOMO_ADDR"))
		if addr == "" {
			addr = "127.0.0.1:4789"
		}
		apiURL = "http://" + addr
	}
	env = append(env,
		"TOMO_API_URL="+apiURL,
		"TOMO_SESSION_ID="+req.Room.ID,
		"TOMO_PARENT_ID="+req.Room.ParentID,
		"TOMO_MEMBER_ALIAS="+req.Member.Alias,
	)
	cmd.Env = env
}

// runPi streams real NDJSON events from `pi --mode json --no-session -p`.
func (r *MultiRunner) runPi(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	bin := discover.FindBinary("pi")
	if bin == "" {
		return Result{}, errors.New("未找到本地 pi CLI，请先安装或切换其他引擎")
	}
	start := time.Now()
	emit(Chunk{Stage: "正在连接 Pi…"})

	args := []string{"--mode", "json", "--no-session", "-p"}
	if m := strings.TrimSpace(req.Member.Model); m != "" {
		if eff := strings.TrimSpace(req.Member.Effort); eff != "" {
			args = append(args, "--model", m+":"+eff)
		} else {
			args = append(args, "--model", m)
		}
	}
	args = append(args, buildPrompt(req))

	cmd := exec.CommandContext(ctx, bin, args...)
	attachTomoEnv(cmd, req)
	if req.Room.WorkDir != "" {
		cmd.Dir = req.Room.WorkDir
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
	tokens := 0
	realTokens := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Type                  string `json:"type"`
			AssistantMessageEvent *struct {
				Type  string `json:"type"`
				Delta string `json:"delta"`
			} `json:"assistantMessageEvent"`
			Message *struct {
				Role  string `json:"role"`
				Usage *struct {
					Output int `json:"output"`
				} `json:"usage"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Type == "message_update" && ev.AssistantMessageEvent != nil {
			switch ev.AssistantMessageEvent.Type {
			case "thinking_delta":
				if d := ev.AssistantMessageEvent.Delta; d != "" {
					emit(Chunk{Stage: "思考中…", ThinkingDelta: d})
				}
			case "text_delta":
				if d := ev.AssistantMessageEvent.Delta; d != "" {
					tokens += max(1, len([]rune(d))/2)
					emit(Chunk{Stage: "回复中…", TextDelta: d, CompletionTokens: tokens})
				}
			}
		} else if ev.Type == "message_end" && ev.Message != nil && ev.Message.Role == "assistant" && ev.Message.Usage != nil && ev.Message.Usage.Output > 0 {
			realTokens = ev.Message.Usage.Output
		}
	}
	if err := cmd.Wait(); err != nil {
		return finishMetrics(start, max(realTokens, tokens)), cliErr(err, stderr.String())
	}
	return finishMetrics(start, max(realTokens, tokens)), nil
}

// runCodex streams real NDJSON events from `codex exec --json --skip-git-repo-check --ephemeral`.
func (r *MultiRunner) runCodex(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	bin := discover.FindBinary("codex")
	if bin == "" {
		return Result{}, errors.New("未找到本地 codex CLI，请先安装或切换其他引擎")
	}
	start := time.Now()
	emit(Chunk{Stage: "正在连接 Codex…"})

	args := []string{"exec", "--json", "--skip-git-repo-check", "--ephemeral"}
	if m := strings.TrimSpace(req.Member.Model); m != "" {
		args = append(args, "-m", m)
	}
	if eff := strings.TrimSpace(req.Member.Effort); eff != "" {
		args = append(args, "-c", fmt.Sprintf("model_reasoning_effort=%q", eff))
	}
	if req.Room.WorkDir != "" {
		args = append(args, "-C", req.Room.WorkDir)
	}
	args = append(args, buildPrompt(req))

	cmd := exec.CommandContext(ctx, bin, args...)
	attachTomoEnv(cmd, req)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
	tokens := 0
	realTokens := 0
	emittedText := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Type  string `json:"type"`
			Delta string `json:"delta"`
			Item  *struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
			Usage *struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		switch ev.Type {
		case "turn.started":
			emit(Chunk{Stage: "Codex 思考中…"})
		case "item.delta":
			if ev.Delta != "" {
				emittedText = true
				tokens += max(1, len([]rune(ev.Delta))/2)
				emit(Chunk{Stage: "回复中…", TextDelta: ev.Delta, CompletionTokens: tokens})
			}
		case "item.completed":
			if ev.Item != nil {
				switch ev.Item.Type {
				case "reasoning":
					if ev.Item.Text != "" {
						emit(Chunk{Stage: "思考中…", ThinkingDelta: ev.Item.Text + "\n"})
					}
				case "agent_message":
					if !emittedText && ev.Item.Text != "" {
						tokens += max(1, len([]rune(ev.Item.Text))/2)
						emit(Chunk{Stage: "回复中…", TextDelta: ev.Item.Text, CompletionTokens: tokens})
					}
				}
			}
		case "turn.completed":
			if ev.Usage != nil && ev.Usage.OutputTokens > 0 {
				realTokens = ev.Usage.OutputTokens
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		return finishMetrics(start, max(realTokens, tokens)), cliErr(err, stderr.String())
	}
	return finishMetrics(start, max(realTokens, tokens)), nil
}

// runClaude streams real NDJSON events from `claude -p --verbose --output-format stream-json --include-partial-messages`.
func (r *MultiRunner) runClaude(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	bin := discover.FindBinary("claude")
	if bin == "" {
		return Result{}, errors.New("未找到本地 claude CLI，请先安装或切换其他引擎")
	}
	start := time.Now()
	emit(Chunk{Stage: "正在连接 Claude Code…"})

	args := []string{"-p", "--verbose", "--output-format", "stream-json", "--include-partial-messages"}
	if m := strings.TrimSpace(req.Member.Model); m != "" {
		args = append(args, "--model", m)
	}
	args = append(args, buildPrompt(req))

	cmd := exec.CommandContext(ctx, bin, args...)
	if req.Room.WorkDir != "" {
		cmd.Dir = req.Room.WorkDir
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
	tokens := 0
	realTokens := 0
	streamed := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Type  string `json:"type"`
			Event *struct {
				Type  string `json:"type"`
				Delta *struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					Thinking string `json:"thinking"`
				} `json:"delta"`
			} `json:"event"`
			Result string `json:"result"`
			Usage  *struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Type == "stream_event" && ev.Event != nil && ev.Event.Delta != nil {
			if ev.Event.Delta.Thinking != "" {
				emit(Chunk{Stage: "思考中…", ThinkingDelta: ev.Event.Delta.Thinking})
			}
			if ev.Event.Delta.Text != "" {
				streamed = true
				tokens += max(1, len([]rune(ev.Event.Delta.Text))/2)
				emit(Chunk{Stage: "回复中…", TextDelta: ev.Event.Delta.Text, CompletionTokens: tokens})
			}
		} else if ev.Type == "result" {
			if !streamed && ev.Result != "" {
				tokens += max(1, len([]rune(ev.Result))/2)
				emit(Chunk{TextDelta: ev.Result, CompletionTokens: tokens})
			}
			if ev.Usage != nil && ev.Usage.OutputTokens > 0 {
				realTokens = ev.Usage.OutputTokens
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		return finishMetrics(start, max(realTokens, tokens)), cliErr(err, stderr.String())
	}
	return finishMetrics(start, max(realTokens, tokens)), nil
}

// runAgy streams real NDJSON events from `agy -p --output-format stream-json`.
func (r *MultiRunner) runAgy(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	bin := discover.FindBinary("agy")
	if bin == "" {
		return Result{}, errors.New("未找到本地 agy CLI，请先安装或切换其他引擎")
	}
	start := time.Now()
	emit(Chunk{Stage: "正在连接 Antigravity…"})

	args := []string{"-p", "--output-format", "stream-json"}
	if m := strings.TrimSpace(req.Member.Model); m != "" {
		args = append(args, "--model", m)
	}
	if eff := strings.TrimSpace(req.Member.Effort); eff != "" {
		args = append(args, "--effort", eff)
	}
	args = append(args, buildPrompt(req))

	cmd := exec.CommandContext(ctx, bin, args...)
	if req.Room.WorkDir != "" {
		cmd.Dir = req.Room.WorkDir
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
	tokens := 0
	realTokens := 0
	streamed := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Delta   string `json:"delta"`
			Result  string `json:"result"`
			Message *struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
			Usage *struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Delta != "" {
			streamed = true
			tokens += max(1, len([]rune(ev.Delta))/2)
			emit(Chunk{Stage: "回复中…", TextDelta: ev.Delta, CompletionTokens: tokens})
		} else if ev.Type == "assistant" && ev.Message != nil {
			for _, c := range ev.Message.Content {
				if c.Type == "text" && c.Text != "" {
					streamed = true
					tokens += max(1, len([]rune(c.Text))/2)
					emit(Chunk{Stage: "回复中…", TextDelta: c.Text, CompletionTokens: tokens})
				}
			}
		} else if ev.Type == "result" {
			if !streamed && ev.Result != "" {
				tokens += max(1, len([]rune(ev.Result))/2)
				emit(Chunk{TextDelta: ev.Result, CompletionTokens: tokens})
			}
			if ev.Usage != nil && ev.Usage.OutputTokens > 0 {
				realTokens = ev.Usage.OutputTokens
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		return finishMetrics(start, max(realTokens, tokens)), cliErr(err, stderr.String())
	}
	return finishMetrics(start, max(realTokens, tokens)), nil
}

// runOpenAI streams SSE from any OpenAI-compatible HTTP endpoint (env or saved local config).
func (r *MultiRunner) runOpenAI(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	base := strings.TrimRight(os.Getenv("TOMO_OPENAI_BASE_URL"), "/")
	apiKey := strings.TrimSpace(os.Getenv("TOMO_OPENAI_API_KEY"))

	if r.Config != nil {
		if ep, ok := r.Config.FindOpenAIEndpoint(req.Member.EndpointID); ok {
			base = ep.BaseURL
			apiKey = ep.APIKey
		}
	}
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	if apiKey == "" {
		return Result{}, errors.New("未配置 OpenAI 兼容 API Key（请在左下角「引擎与 API」中配置）")
	}

	start := time.Now()
	emit(Chunk{Stage: "正在连接 OpenAI 兼容接口…"})

	modelID := req.Member.Model
	if modelID == "" {
		modelID = "gpt-4o-mini"
	}

	sys := "You are " + req.Member.Alias + " in a Tomo multi-AI group chat. Reply clearly and concisely."
	if s := strings.TrimSpace(req.Member.Soul); s != "" {
		sys += "\n\nSoul:\n" + s
	}

	msgs := []map[string]string{{"role": "system", "content": sys}}
	for _, m := range req.History {
		if m.Status != model.StatusDone || m.AuthorKind == "system" || strings.TrimSpace(m.Content) == "" {
			continue
		}
		role := "user"
		if m.AuthorKind == "bot" && m.MemberID == req.Member.ID {
			role = "assistant"
		}
		msgs = append(msgs, map[string]string{"role": role, "content": m.Content})
	}
	if len(msgs) == 1 {
		msgs = append(msgs, map[string]string{"role": "user", "content": req.Prompt})
	}

	payload := map[string]any{
		"model":          modelID,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
		"messages":       msgs,
	}
	body, _ := json.Marshal(payload)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return Result{}, fmt.Errorf("API %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 128*1024), 2*1024*1024)
	tokens := 0
	realTokens := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var ev struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}
		if ev.Usage != nil && ev.Usage.CompletionTokens > 0 {
			realTokens = ev.Usage.CompletionTokens
		}
		if len(ev.Choices) > 0 {
			d := ev.Choices[0].Delta
			if d.ReasoningContent != "" {
				emit(Chunk{Stage: "思考中…", ThinkingDelta: d.ReasoningContent})
			}
			if d.Content != "" {
				tokens += max(1, len([]rune(d.Content))/2)
				emit(Chunk{Stage: "回复中…", TextDelta: d.Content, CompletionTokens: tokens})
			}
		}
	}
	return finishMetrics(start, max(realTokens, tokens)), nil
}

// runOllama streams NDJSON from local Ollama `/api/chat`.
func (r *MultiRunner) runOllama(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	start := time.Now()
	emit(Chunk{Stage: "正在连接 Ollama…"})
	payload := map[string]any{
		"model":  req.Member.Model,
		"stream": true,
		"messages": []map[string]string{
			{"role": "user", "content": buildPrompt(req)},
		},
	}
	body, _ := json.Marshal(payload)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:11434/api/chat", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()

	scanner := bufio.NewScanner(resp.Body)
	tokens := 0
	realTokens := 0
	for scanner.Scan() {
		var ev struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			EvalCount int `json:"eval_count"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
			continue
		}
		if ev.Message.Content != "" {
			tokens += max(1, len([]rune(ev.Message.Content))/2)
			emit(Chunk{Stage: "回复中…", TextDelta: ev.Message.Content, CompletionTokens: tokens})
		}
		if ev.EvalCount > 0 {
			realTokens = ev.EvalCount
		}
	}
	return finishMetrics(start, max(realTokens, tokens)), nil
}

func (r *MultiRunner) runDemo(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	start := time.Now()
	emit(Chunk{Stage: fmt.Sprintf("正在连接 %s…", req.Member.Alias)})
	if err := sleepCtx(ctx, r.DemoDelay*4); err != nil {
		return Result{}, err
	}

	thought := fmt.Sprintf("已读取群上下文（共 %d 位成员），准备回复（当前为内置离线演示引擎）。", len(req.Room.Members))
	emit(Chunk{Stage: "思考中…", ThinkingDelta: thought})
	if err := sleepCtx(ctx, r.DemoDelay*3); err != nil {
		return Result{}, err
	}

	var reply string
	if req.Member.IsSteward && len(req.Room.Members) > 1 {
		reply = fmt.Sprintf("你好！我是 **%s**（总管 · 内置演示引擎）。收到你的消息：「%s」。点击左上角「新建群聊」即可拉入你本机真实已登录的 **Codex / Claude / Pi / Antigravity / OpenAI API** 开始真实流式对话！",
			req.Member.Alias, truncate(strings.TrimSpace(req.Prompt), 80))
	} else {
		reply = fmt.Sprintf("我是 **%s**（内置演示引擎），已并发收到：「%s」。随时可以通过新建群聊切换为本机真实模型！",
			req.Member.Alias, truncate(strings.TrimSpace(req.Prompt), 80))
	}

	runes := []rune(reply)
	emit(Chunk{Stage: "回复中…"})
	tokens := 0
	step := 3
	for i := 0; i < len(runes); i += step {
		if err := sleepCtx(ctx, r.DemoDelay); err != nil {
			return Result{}, err
		}
		end := min(len(runes), i+step)
		piece := string(runes[i:end])
		tokens += max(1, (end-i)/2+1)
		emit(Chunk{TextDelta: piece, CompletionTokens: tokens})
	}
	return finishMetrics(start, tokens), nil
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
	tps := float64(tokens) * 1000.0 / float64(ms)
	return Result{
		ElapsedMS:        ms,
		CompletionTokens: tokens,
		TPS:              tps,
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
