package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tomo.dev/core/internal/discover"
	"tomo.dev/core/internal/model"
)

// codexAppClient manages a persistent warm `codex app-server --listen stdio://`
// subprocess so Codex replies stream token-by-token and finish the instant
// `turn/completed` arrives (zero cold start, zero MCP-teardown hang).
type codexAppClient struct {
	observerDir   string
	startMu       sync.Mutex
	command       func() (*exec.Cmd, error)
	procMu        sync.Mutex
	cmd           *exec.Cmd
	stdin         io.WriteCloser
	stderr        *bytes.Buffer
	started       bool
	nextID        atomic.Int64
	nativeContext atomic.Bool

	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[int64]chan acpRPCResult

	threadsMu sync.Mutex
	threads   map[string]*codexThreadState

	turnsMu sync.RWMutex
	turns   map[string]*codexTurnState
}

type codexThreadState struct {
	rules         string
	snapshot      promptSnapshot
	hadQuotes     bool
	total         tokenCounts
	reasoning     *int
	collaboration bool
	terminal      bool
	threadID      string
	cwd           string
	sandbox       string
	lastMsgID     string
}

type codexMessage struct {
	ID, Phase string
	Text      strings.Builder
}

type codexTurnState struct {
	total      tokenCounts
	reasoning  *int
	meter      usageMeter
	seenItems  map[string]bool
	messages   []*codexMessage
	team       *Team
	restricted bool
	turnID     string
	ready      chan struct{}
	completed  bool
	mu         sync.Mutex
	emit       func(Chunk)
	estimate   outputCounter
	realTokens int
	done       chan error
}

func newCodexAppClient() *codexAppClient {
	return &codexAppClient{
		command: codexCommand,
		pending: make(map[int64]chan acpRPCResult),
		threads: make(map[string]*codexThreadState),
		turns:   make(map[string]*codexTurnState),
	}
}

func codexWorkspace(req Request) (string, string, error) {
	dir := strings.TrimSpace(req.Room.WorkDir)
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return "", "", err
		}
	}
	if req.WritableCopy {
		if !req.Room.CopyReady || req.Room.CopyBase == "" || !req.Room.Delegated || req.Room.WorkDir == "" {
			return "", "", errors.New("invalid isolated copy")
		}
		return dir, "workspace-write", nil
	}
	if analysisOnly(req) {
		return dir, "read-only", nil
	}
	// The service resolved the originating room's explicit sandbox, including
	// historical automatic read-only flags on delegated rooms.
	if req.Room.SharedTools && req.Room.Delegated {
		return dir, "danger-full-access", nil
	}
	switch req.Room.CodexSandbox {
	case "", "full":
		return dir, "danger-full-access", nil
	case "read-only":
		return dir, "read-only", nil
	case "workspace-write":
		if !filepath.IsAbs(req.Room.WorkDir) {
			return "", "", errors.New("Codex project access requires an explicit workspace")
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return "", "", errors.New("Codex workspace unavailable")
		}
		return dir, "workspace-write", nil
	default:
		return "", "", errors.New("unrecognized Codex permission mode")
	}
}

func (c *codexAppClient) RunTurn(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	start := time.Now()
	emit(Chunk{Stage: "正在连接 Codex…"})

	dir, sandbox, err := codexWorkspace(req)
	if err != nil {
		return Result{}, SetupError(err)
	}
	if err := c.ensureStarted(ctx); err != nil {
		return Result{}, SetupError(err)
	}

	key := req.Room.ID + ":" + req.Member.ID

	c.threadsMu.Lock()
	th := c.threads[key]
	c.threadsMu.Unlock()

	rules := teamRules(req)
	isNew := false
	withTerminal := req.Team != nil && req.Team.CanTerminal
	if th == nil || th.rules != rules || th.terminal != withTerminal || th.threadID == "" || th.cwd != dir || th.sandbox != sandbox || th.collaboration != (req.Team != nil) {
		isNew = true
		params := map[string]any{
			"cwd":            dir,
			"approvalPolicy": "never",
			"sandbox":        sandbox,
		}
		if req.ObserverOnly {
			params["ephemeral"] = true
			params["config"] = map[string]any{
				"web_search": "disabled",
				"features":   map[string]bool{"shell_tool": false, "unified_exec": false, "apps": false, "plugins": false, "multi_agent": false},
			}
		} else if sandbox == "workspace-write" {
			params["config"] = map[string]any{"sandbox_workspace_write": map[string]any{
				"writable_roots": []string{}, "network_access": false, "exclude_tmpdir_env_var": true, "exclude_slash_tmp": true,
			}}
		}
		if req.Team != nil {
			var tools []map[string]any
			for _, spec := range SessionTools(withTerminal) {
				tools = append(tools, map[string]any{"type": "function", "name": spec.Name, "description": spec.Description, "inputSchema": spec.Schema})
			}
			params["dynamicTools"] = tools
			params["developerInstructions"] = rules
		}
		if m := strings.TrimSpace(req.Member.Model); m != "" {
			params["model"] = m
		}
		raw, err := c.call(ctx, "thread/start", params)
		if err != nil {
			return Result{}, SetupError(fmt.Errorf("Codex 创建会话失败: %w", err))
		}
		var resp struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil || resp.Thread.ID == "" {
			return Result{}, SetupError(errors.New("Codex 未返回有效的 thread ID"))
		}
		th = &codexThreadState{rules: rules, reasoning: counter(0), total: tokenCounts{Input: counter(0), Output: counter(0), Read: counter(0), Write: counter(0)},
			threadID: resp.Thread.ID, collaboration: req.Team != nil, terminal: withTerminal,
			cwd: dir, sandbox: sandbox,
		}
		c.threadsMu.Lock()
		c.threads[key] = th
		c.threadsMu.Unlock()
	}

	turn := &codexTurnState{
		team: req.Team, restricted: sandbox != "danger-full-access", ready: make(chan struct{}),
		estimate: newOutputCounter(req.Member),
		emit:     emit,
		done:     make(chan error, 1),
	}
	c.turnsMu.Lock()
	if c.turns[th.threadID] != nil {
		c.turnsMu.Unlock()
		return Result{}, SetupError(errors.New("Codex 会话正在执行"))
	}
	c.turns[th.threadID] = turn
	c.turnsMu.Unlock()
	defer func() {
		c.turnsMu.Lock()
		if c.turns[th.threadID] == turn {
			delete(c.turns, th.threadID)
		}
		c.turnsMu.Unlock()
	}()

	parts := splitPrompt(req, th.lastMsgID)
	promptText, extra, promptBytes := codexPrompt(req, parts, th, c.nativeContext.Load())
	if isNew {
		promptBytes += len(rules)
	}
	turnParams := map[string]any{
		"threadId": th.threadID,
		"input":    codexInputs(req, promptText),
		"summary":  "auto",
	}
	if extra != nil {
		turnParams["additionalContext"] = extra
	}
	if m := strings.TrimSpace(req.Member.Model); m != "" {
		turnParams["model"] = m
	}
	if eff := strings.TrimSpace(req.Member.Effort); eff != "" {
		turnParams["effort"] = eff
	}

	emit(Chunk{Stage: "Codex 思考中…"})
	rawTurn, err := c.call(ctx, "turn/start", turnParams)
	if err != nil {
		close(turn.ready)
		// If thread was evicted server-side, drop cached thread once so next turn recreates cleanly.
		c.threadsMu.Lock()
		delete(c.threads, key)
		c.threadsMu.Unlock()
		return Result{}, fmt.Errorf("Codex 启动轮次失败: %w", err)
	}

	var reply struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	_ = json.Unmarshal(rawTurn, &reply)
	turn.mu.Lock()
	turn.turnID = reply.Turn.ID
	turn.mu.Unlock()
	close(turn.ready)
	var turnErr error
	steering := req.Steering
	steeredCursor := ""
loop:
	for {
		select {
		case turnErr = <-turn.done:
			break loop
		case note, ok := <-steering:
			if !ok || reply.Turn.ID == "" {
				steering = nil
				continue
			}
			// Failed/racing steers stay in the service inbox for the next step.
			steerCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, steerErr := c.call(steerCtx, "turn/steer", map[string]any{
				"threadId": th.threadID, "expectedTurnId": reply.Turn.ID,
				"input": []map[string]any{{"type": "text", "text": note.Text}},
			})
			cancel()
			if steerErr == nil {
				steeredCursor = note.ID
				promptBytes += len(note.Text)
				if req.OnSteered != nil {
					req.OnSteered(note.ID)
				}
			}
		case <-ctx.Done():
			// A late notification must not complete a later send.
			c.threadsMu.Lock()
			if c.threads[key] == th {
				delete(c.threads, key)
			}
			c.threadsMu.Unlock()
			if reply.Turn.ID != "" {
				interrupt, cancel := context.WithTimeout(context.Background(), time.Second)
				_, _ = c.call(interrupt, "turn/interrupt", map[string]any{"threadId": th.threadID, "turnId": reply.Turn.ID})
				cancel()
			}
			turnErr = ctx.Err()
			break loop
		}
	}
	if turnErr == nil {
		th.lastMsgID = deliveredCursor(req, th.lastMsgID)
		if steeredCursor != "" {
			th.lastMsgID = steeredCursor
		}
	}

	turn.mu.Lock()
	turn.meter.bytes = promptBytes
	turn.meter.counts = turn.total.since(th.total)
	turn.meter.reasoning = difference(turn.reasoning, th.reasoning)
	th.total = turn.total
	th.reasoning = turn.reasoning
	if turnErr == nil && turn.meter.compactions == nil {
		parts.rules = ""
		th.snapshot = parts.snapshot()
		th.hadQuotes = parts.quotes != ""
	} else {
		th.snapshot = promptSnapshot{}
		th.hadQuotes = true
		th.lastMsgID = ""
	}
	tokens := turn.estimate.count()
	if tokens == 0 && turn.meter.tools == nil {
		// "last" describes one invocation, never the entire thread.
		tokens = turn.realTokens
	}
	if turnErr == nil && turn.meter.tools == nil && (turn.meter.reasoning == nil || *turn.meter.reasoning == 0) {
		turn.estimate.learn(turn.meter.counts.Output)
	}
	res := turn.meter.finish(finishMetrics(start, tokens))
	turn.mu.Unlock()
	return res, turnErr
}

func codexCommand() (*exec.Cmd, error) {
	bin := discover.FindBinary("codex")
	if bin == "" {
		return nil, errors.New("未找到本地 codex CLI，请先安装或切换其他引擎")
	}
	cmd := exec.Command(bin, "app-server", "-c", "thread_unload_delay_secs=300", "--listen", "stdio://")
	cmd.Env = codexAppEnv()
	return cmd, nil
}

func (c *codexAppClient) ensureStarted(ctx context.Context) error {
	// Only one caller may negotiate initialize/initialized at a time.
	c.startMu.Lock()
	defer c.startMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	c.procMu.Lock()
	if c.started {
		c.procMu.Unlock()
		return nil
	}
	cmd, err := c.command()
	if err != nil {
		c.procMu.Unlock()
		return err
	}
	if c.observerDir != "" {
		cmd.Dir, cmd.Env = c.observerDir, observationEnv(cmd.Env)
		cmd.Args = append(cmd.Args, "-c", "mcp_servers={}", "-c", "features.plugins=false", "-c", "features.apps=false")
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		c.procMu.Unlock()
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		c.procMu.Unlock()
		return err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := cmd.Start(); err != nil {
		c.procMu.Unlock()
		return fmt.Errorf("启动 codex app-server 失败: %w", err)
	}

	c.cmd = cmd
	c.stdin = stdin
	c.stderr = &stderrBuf
	c.started = true
	go c.readLoop(cmd, stdout)
	c.procMu.Unlock()

	initCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	initReply, err := c.call(initCtx, "initialize", map[string]any{
		"clientInfo": map[string]any{
			"name":    "tomo",
			"title":   "Tomo",
			"version": "0.4.0",
		},
		"capabilities": map[string]any{
			"experimentalApi": true,
		},
	})
	if err != nil {
		c.resetProcess()
		return fmt.Errorf("Codex app-server 握手失败: %w", err)
	}
	c.nativeContext.Store(supportsTurnContext(initReply))
	_ = c.notify("initialized", map[string]any{})
	return nil
}

func (c *codexAppClient) readLoop(cmd *exec.Cmd, stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var env struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			continue
		}

		// Server-initiated approval request
		if len(env.ID) > 0 && string(env.ID) != "null" && env.Method != "" {
			go c.handleServerRequest(env.ID, env.Method, env.Params)
			continue
		}

		// RPC response
		if len(env.ID) > 0 && string(env.ID) != "null" && env.Method == "" {
			var reqID int64
			if json.Unmarshal(env.ID, &reqID) == nil {
				c.pendingMu.Lock()
				ch := c.pending[reqID]
				delete(c.pending, reqID)
				c.pendingMu.Unlock()
				if ch != nil {
					if env.Error != nil {
						ch <- acpRPCResult{Err: errors.New(codexErrorText(env.Error.Message))}
					} else {
						ch <- acpRPCResult{Result: env.Result}
					}
				}
			}
			continue
		}

		// Notification
		if env.Method != "" {
			c.handleNotification(env.Method, env.Params)
		}
	}

	_ = cmd.Wait()
	c.onProcessExit(cmd)
}

// Codex can stream one or more progress items, followed by an answer. Some
// versions only report phase on completion. Reconcile with authoritative item
// text then, so progress never leaks into a join or a context snapshot.
func (turn *codexTurnState) messageEvent(method, id, phase, text string) {
	turn.mu.Lock()
	index := len(turn.messages)
	for i, item := range turn.messages {
		if item.ID == id {
			index = i
			break
		}
	}
	if index == len(turn.messages) {
		turn.messages = append(turn.messages, &codexMessage{ID: id})
	}
	item := turn.messages[index]
	if phase != "" {
		item.Phase = phase
	}
	var ch Chunk
	switch method {
	case "item/agentMessage/delta":
		turn.estimate.add(text)
		sep := ""
		if item.Text.Len() == 0 {
			for _, prev := range turn.messages[:index] {
				if prev.Text.Len() != 0 && (prev.Phase == "commentary") == (item.Phase == "commentary") {
					sep = "\n\n"
					break
				}
			}
		}
		item.Text.WriteString(text)
		if item.Phase == "commentary" {
			ch.ProgressDelta = sep + text
			ch.Stage = "处理中…"
		} else {
			ch.TextDelta = sep + text
			ch.Stage = "回复中…"
		}
		ch.CompletionTokens = turn.estimate.count()
	case "item/completed":
		if text != "" {
			if item.Text.Len() == 0 {
				turn.estimate.add(text)
				ch.CompletionTokens = turn.estimate.count()
			}
			item.Text.Reset()
			item.Text.WriteString(text)
		}
		var answer, progress []string
		for _, msg := range turn.messages {
			if msg.Text.Len() == 0 {
				continue
			}
			if msg.Phase == "commentary" {
				progress = append(progress, msg.Text.String())
			} else {
				answer = append(answer, msg.Text.String())
			}
		}
		ch.Snapshot = &ReplyText{Answer: strings.Join(answer, "\n\n"), Progress: strings.Join(progress, "\n\n")}
	default:
		turn.mu.Unlock()
		return
	}
	turn.mu.Unlock()
	turn.emit(ch)
}

// Codex includes endpoint and request identifiers after the HTTP status.
// Keep them out of the persisted conversation, previews and delegated context.
func codexErrorText(message string) string {
	const prefix = "unexpected status 401"
	rest, matched := strings.CutPrefix(strings.TrimSpace(message), prefix)
	if matched && (rest == "" || strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, ":")) {
		return "Codex 登录验证失败（401）。请确认本机已登录后重试。"
	}
	return message
}

// Under turn.mu. Dynamic calls can arrive via both request and item events.
func (turn *codexTurnState) countItem(kind, id string) {
	if id == "" || turn.seenItems[id] {
		return
	}
	switch kind {
	case "contextCompaction":
		increment(&turn.meter.compactions)
	case "commandExecution", "fileChange", "mcpToolCall", "dynamicToolCall", "webSearch", "collabAgentToolCall":
		increment(&turn.meter.tools)
	default:
		return
	}
	if turn.seenItems == nil {
		turn.seenItems = map[string]bool{}
	}
	turn.seenItems[id] = true
}

func (c *codexAppClient) handleNotification(method string, paramsRaw json.RawMessage) {
	var head struct {
		ThreadID, TurnID string
		Turn             struct{ ID string }
	}
	if json.Unmarshal(paramsRaw, &head) != nil {
		return
	}
	if head.TurnID == "" {
		head.TurnID = head.Turn.ID
	}
	if turn := c.getTurn(head.ThreadID); turn != nil {
		turn.mu.Lock()
		stale := turn.completed || head.TurnID != "" && turn.turnID != "" && head.TurnID != turn.turnID
		if method == "turn/completed" && !stale {
			turn.completed = true
		}
		turn.mu.Unlock()
		if stale {
			return
		}
	}
	switch method {
	case "item/started", "item/completed":
		var p struct {
			Item struct {
				ID, Type, Phase, Text, Status, Tool, Command string
				AggregatedOutput                             string `json:"aggregatedOutput"`
				Changes                                      []struct {
					Path string `json:"path"`
					Kind string `json:"kind"`
					Diff string `json:"diff"`
				}
				ExitCode  *int
				Arguments json.RawMessage
			}
		}
		if json.Unmarshal(paramsRaw, &p) != nil {
			return
		}
		if method == "item/completed" {
			if turn := c.getTurn(head.ThreadID); turn != nil {
				turn.mu.Lock()
				turn.countItem(p.Item.Type, p.Item.ID)
				turn.mu.Unlock()
			}
		}
		switch p.Item.Type {
		case "commandExecution", "fileChange", "mcpToolCall", "webSearch", "collabAgentToolCall":
			if turn := c.getTurn(head.ThreadID); turn != nil {
				ch := Chunk{Tool: toolEvent(p.Item.ID, p.Item.Type, "running")}
				if p.Item.Tool != "" {
					ch.Tool.Target = traceName(p.Item.Tool)
				}
				ch.toolInput(p.Item.Arguments)
				if p.Item.Type == "commandExecution" {
					ch.Tool.Target = commandLabel(p.Item.Command)
					var det model.ToolDetail
					det.Kind = "command"
					if clean := redactTraceText(p.Item.Command, 320, 4, false); clean != "" {
						det.Summary = "$ " + clean
					}
					if p.Item.AggregatedOutput != "" {
						det.Output = redactTraceText(p.Item.AggregatedOutput, 1200, 18, true)
					}
					if det.Summary != "" || det.Output != "" {
						ch.Tool.HasDetail = true
						ch.ToolDetail = &det
					}
				}
				if len(p.Item.Changes) > 0 {
					raw, _ := json.Marshal(p.Item.Changes[0])
					ch.toolInput(raw)
					var totalAdd, totalRem int
					var diffs []string
					for _, change := range p.Item.Changes {
						if change.Diff != "" {
							a, r, prev := parseUnifiedDiffStats(change.Diff)
							totalAdd += a
							totalRem += r
							if prev != "" && len(diffs) < 2 {
								diffs = append(diffs, prev)
							}
						}
					}
					if totalAdd > 0 || totalRem > 0 {
						ch.Tool.Added, ch.Tool.Removed = totalAdd, totalRem
					}
					if len(diffs) > 0 {
						ch.Tool.HasDetail = true
						ch.ToolDetail = &model.ToolDetail{Kind: "diff", Diff: redactTraceText(strings.Join(diffs, "\n"), 1200, 26, false)}
					}
				}
				if method == "item/started" {
					ch.Stage = "正在调用工具…"
					ch.ExternalAction = true
				} else {
					ch.Tool.State = "completed"
					ch.Tool.ExitCode = p.Item.ExitCode
					if p.Item.Status == "failed" || p.Item.Status == "declined" || p.Item.ExitCode != nil && *p.Item.ExitCode != 0 {
						ch.Tool.State = "failed"
					}
				}
				turn.emit(ch)
			}
		}
		if p.Item.Type == "agentMessage" && p.Item.ID != "" {
			if turn := c.getTurn(head.ThreadID); turn != nil {
				turn.messageEvent(method, p.Item.ID, p.Item.Phase, p.Item.Text)
			}
		}
	case "item/agentMessage/delta":
		var p struct{ ItemID, Delta string }
		if json.Unmarshal(paramsRaw, &p) == nil && p.Delta != "" {
			if turn := c.getTurn(head.ThreadID); turn != nil {
				turn.messageEvent(method, p.ItemID, "", p.Delta)
			}
		}

	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		var p struct {
			ThreadID string `json:"threadId"`
			Delta    string `json:"delta"`
		}
		if json.Unmarshal(paramsRaw, &p) == nil && p.Delta != "" {
			if turn := c.getTurn(p.ThreadID); turn != nil {
				turn.mu.Lock()
				turn.estimate.add(p.Delta)
				tokens := turn.estimate.count()
				turn.mu.Unlock()
				turn.emit(Chunk{Stage: "思考中…", ThinkingDelta: p.Delta, CompletionTokens: tokens})
			}
		}

	case "turn/plan/updated":
		var p struct {
			ThreadID string `json:"threadId"`
			Plan     []struct {
				Step   string `json:"step"`
				Status string `json:"status"`
			} `json:"plan"`
		}
		if json.Unmarshal(paramsRaw, &p) == nil && len(p.Plan) > 0 {
			if turn := c.getTurn(p.ThreadID); turn != nil {
				var steps []model.PlanStep
				for _, item := range p.Plan {
					if lbl := strings.TrimSpace(item.Step); lbl != "" {
						steps = append(steps, model.PlanStep{Label: redactTraceText(lbl, 160, 1, false), Status: normalizePlanStatus(item.Status)})
					}
				}
				if len(steps) > 0 {
					turn.emit(Chunk{Plan: steps})
				}
			}
		}

	case "thread/tokenUsage/updated":
		var p struct {
			ThreadID   string `json:"threadId"`
			TokenUsage *struct {
				Total struct {
					tokenCounts
					Reasoning *int `json:"reasoningOutputTokens"`
				} `json:"total"`
				Last *struct {
					OutputTokens int `json:"outputTokens"`
				} `json:"last"`
			} `json:"tokenUsage"`
		}
		if json.Unmarshal(paramsRaw, &p) == nil && p.TokenUsage != nil {
			if turn := c.getTurn(p.ThreadID); turn != nil {
				turn.mu.Lock()
				turn.total = p.TokenUsage.Total.tokenCounts
				turn.reasoning = p.TokenUsage.Total.Reasoning
				if p.TokenUsage.Last != nil && p.TokenUsage.Last.OutputTokens > 0 {
					turn.realTokens = p.TokenUsage.Last.OutputTokens
				}
				turn.mu.Unlock()
			}
		}

	case "turn/completed":
		var p struct {
			ThreadID string `json:"threadId"`
			Turn     struct {
				Status string `json:"status"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"turn"`
		}
		if json.Unmarshal(paramsRaw, &p) == nil {
			if turn := c.getTurn(p.ThreadID); turn != nil {
				var err error
				switch p.Turn.Status {
				case "interrupted":
					err = context.Canceled
				case "failed":
					msg := "Codex 执行失败"
					if p.Turn.Error != nil && strings.TrimSpace(p.Turn.Error.Message) != "" {
						msg = p.Turn.Error.Message
					}
					err = errors.New(codexErrorText(msg))
				}
				select {
				case turn.done <- err:
				default:
				}
			}
		}

	case "error":
		var p struct {
			ThreadID string `json:"threadId"`
			Message  string `json:"message"`
		}
		if json.Unmarshal(paramsRaw, &p) == nil && p.ThreadID != "" && p.Message != "" {
			if turn := c.getTurn(p.ThreadID); turn != nil {
				turn.emit(Chunk{Stage: truncate(codexErrorText(p.Message), 80)})
			}
		}
	}
}

func (c *codexAppClient) handleServerRequest(rawID json.RawMessage, method string, params ...json.RawMessage) {
	var p struct {
		ThreadID, TurnID, Tool, CallID string
		Arguments                      json.RawMessage
	}
	if len(params) > 0 {
		_ = json.Unmarshal(params[0], &p)
	}
	t := c.getTurn(p.ThreadID)
	switch method {
	case "item/tool/call":
		var err error = errors.New("unknown or stale collaboration request")
		var text string
		if t != nil && t.team != nil && p.TurnID != "" && p.CallID != "" {
			if t.ready != nil {
				<-t.ready
			}
			t.mu.Lock()
			valid := t.turnID == p.TurnID && !t.completed
			if valid {
				t.countItem("dynamicToolCall", p.CallID)
			}
			t.mu.Unlock()
			if valid {
				if t.emit != nil {
					ch := Chunk{Tool: toolEvent(p.CallID, p.Tool, "running")}
					ch.toolInput(p.Arguments)
					t.emit(ch)
				}
				text, err = t.team.Invoke(p.Tool, p.Arguments)
				if t.emit != nil {
					t.emit(toolResult(p.CallID, p.Tool, err != nil, len(text)))
				}
			}
		}
		if err != nil {
			text = err.Error()
		}
		_ = c.writeJSON(map[string]any{"id": rawID, "jsonrpc": "2.0", "result": map[string]any{"success": err == nil,
			"contentItems": []map[string]string{{"type": "inputText", "text": text}},
		}})
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		decision := "accept"
		if len(params) > 0 && (t == nil || t.restricted) {
			decision = "decline"
		}
		_ = c.writeJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      rawID,
			"result":  map[string]any{"decision": decision},
		})
	default:
		_ = c.writeJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      rawID,
			"error":   map[string]any{"code": -32601, "message": "unsupported request"},
		})
	}
}

func (c *codexAppClient) getTurn(threadID string) *codexTurnState {
	c.turnsMu.RLock()
	defer c.turnsMu.RUnlock()
	return c.turns[threadID]
}

func (c *codexAppClient) onProcessExit(exited *exec.Cmd) {
	c.procMu.Lock()
	defer c.procMu.Unlock()
	if c.cmd != exited {
		return
	}
	c.started = false
	c.cmd = nil
	c.stdin = nil
	errDetail := "Codex app-server 连接中断"
	if c.stderr != nil {
		if s := strings.TrimSpace(c.stderr.String()); s != "" {
			errDetail = truncate(s, 260)
		}
	}
	c.threadsMu.Lock()
	c.threads = make(map[string]*codexThreadState)
	c.threadsMu.Unlock()

	c.pendingMu.Lock()
	for id, ch := range c.pending {
		ch <- acpRPCResult{Err: errors.New(errDetail)}
		delete(c.pending, id)
	}
	c.pendingMu.Unlock()

	c.turnsMu.RLock()
	for _, t := range c.turns {
		select {
		case t.done <- errors.New(errDetail):
		default:
		}
	}
	c.turnsMu.RUnlock()
}

func (c *codexAppClient) resetProcess() {
	c.procMu.Lock()
	cmd := c.cmd
	stdin := c.stdin
	c.started = false
	c.cmd = nil
	c.stdin = nil
	c.procMu.Unlock()

	if stdin != nil {
		_ = stdin.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (c *codexAppClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	ch := make(chan acpRPCResult, 1)

	c.pendingMu.Lock()
	c.pending[id] = ch
	c.pendingMu.Unlock()

	if err := c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}); err != nil {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, err
	}

	select {
	case res := <-ch:
		return res.Result, res.Err
	case <-ctx.Done():
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, ctx.Err()
	}
}

func (c *codexAppClient) notify(method string, params any) error {
	return c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *codexAppClient) writeJSON(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	c.procMu.Lock()
	w := c.stdin
	c.procMu.Unlock()
	if w == nil {
		return errors.New("Codex app-server 未就绪")
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = w.Write(raw)
	return err
}

func codexAppEnv() []string {
	home, _ := os.UserHomeDir()
	var env []string
	var curPath string
	for _, kv := range os.Environ() {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == "PATH" {
			curPath = v
			continue
		}
		env = append(env, kv)
	}
	paths := []string{
		curPath,
		filepath.Join(home, ".local", "bin"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
	}
	apiURL := strings.TrimSpace(os.Getenv("TOMO_API_URL"))
	if apiURL == "" {
		addr := strings.TrimSpace(os.Getenv("TOMO_ADDR"))
		if addr == "" {
			addr = "127.0.0.1:4789"
		}
		apiURL = "http://" + addr
	}
	env = append(env,
		"PATH="+strings.Join(paths, string(os.PathListSeparator)),
		"TOMO_API_URL="+apiURL,
	)
	return appendSystemProxy(env)
}
