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
)

// codexAppClient manages a persistent warm `codex app-server --listen stdio://`
// subprocess so Codex replies stream token-by-token and finish the instant
// `turn/completed` arrives (zero cold start, zero MCP-teardown hang).
type codexAppClient struct {
	procMu  sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stderr  *bytes.Buffer
	started bool
	nextID  atomic.Int64

	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[int64]chan acpRPCResult

	threadsMu sync.Mutex
	threads   map[string]*codexThreadState

	turnsMu sync.RWMutex
	turns   map[string]*codexTurnState
}

type codexThreadState struct {
	threadID  string
	cwd       string
	lastMsgID string
}

type codexTurnState struct {
	mu           sync.Mutex
	emit         func(Chunk)
	estTokens    int
	realTokens   int
	firstTokenAt time.Time
	done         chan error
}

func newCodexAppClient() *codexAppClient {
	return &codexAppClient{
		pending: make(map[int64]chan acpRPCResult),
		threads: make(map[string]*codexThreadState),
		turns:   make(map[string]*codexTurnState),
	}
}

func (c *codexAppClient) RunTurn(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	start := time.Now()
	emit(Chunk{Stage: "正在连接 Codex…"})

	if err := c.ensureStarted(ctx); err != nil {
		return Result{}, err
	}

	dir := strings.TrimSpace(req.Room.WorkDir)
	if dir == "" {
		dir, _ = os.Getwd()
	}
	key := req.Room.ID + ":" + req.Member.ID

	c.threadsMu.Lock()
	th := c.threads[key]
	c.threadsMu.Unlock()

	isNew := false
	if th == nil || th.threadID == "" || th.cwd != dir {
		isNew = true
		params := map[string]any{
			"cwd":            dir,
			"approvalPolicy": "never",
			"sandbox":        "workspace-write",
		}
		if m := strings.TrimSpace(req.Member.Model); m != "" {
			params["model"] = m
		}
		raw, err := c.call(ctx, "thread/start", params)
		if err != nil {
			return Result{}, fmt.Errorf("Codex 创建会话失败: %w", err)
		}
		var resp struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil || resp.Thread.ID == "" {
			return Result{}, errors.New("Codex 未返回有效的 thread ID")
		}
		th = &codexThreadState{
			threadID: resp.Thread.ID,
			cwd:      dir,
		}
		c.threadsMu.Lock()
		c.threads[key] = th
		c.threadsMu.Unlock()
	}

	turn := &codexTurnState{
		emit: emit,
		done: make(chan error, 1),
	}
	c.turnsMu.Lock()
	c.turns[th.threadID] = turn
	c.turnsMu.Unlock()
	defer func() {
		c.turnsMu.Lock()
		delete(c.turns, th.threadID)
		c.turnsMu.Unlock()
	}()

	promptText := buildACPPrompt(req, isNew, th.lastMsgID)
	turnParams := map[string]any{
		"threadId": th.threadID,
		"input": []map[string]any{
			{"type": "text", "text": promptText},
		},
		"summary": "auto",
	}
	if m := strings.TrimSpace(req.Member.Model); m != "" {
		turnParams["model"] = m
	}
	if eff := strings.TrimSpace(req.Member.Effort); eff != "" {
		turnParams["effort"] = eff
	}

	emit(Chunk{Stage: "Codex 思考中…"})
	if _, err := c.call(ctx, "turn/start", turnParams); err != nil {
		// If thread was evicted server-side, drop cached thread once so next turn recreates cleanly.
		c.threadsMu.Lock()
		delete(c.threads, key)
		c.threadsMu.Unlock()
		return Result{}, fmt.Errorf("Codex 启动轮次失败: %w", err)
	}

	var turnErr error
	select {
	case turnErr = <-turn.done:
	case <-ctx.Done():
		_ = c.notify("turn/interrupt", map[string]any{"threadId": th.threadID})
		turnErr = ctx.Err()
	}

	if turnErr == nil && len(req.History) > 0 {
		th.lastMsgID = req.History[len(req.History)-1].ID
	}

	turn.mu.Lock()
	tokens := max(turn.realTokens, turn.estTokens)
	genStart := turn.firstTokenAt
	turn.mu.Unlock()
	if genStart.IsZero() {
		genStart = start
	}
	res := finishMetrics(genStart, tokens)
	res.ElapsedMS = max(time.Since(start).Milliseconds(), 1)
	return res, turnErr
}

func (c *codexAppClient) ensureStarted(ctx context.Context) error {
	c.procMu.Lock()
	if c.started {
		c.procMu.Unlock()
		return nil
	}

	bin := discover.FindBinary("codex")
	if bin == "" {
		c.procMu.Unlock()
		return errors.New("未找到本地 codex CLI，请先安装或切换其他引擎")
	}

	cmd := exec.Command(bin, "app-server", "-c", "thread_unload_delay_secs=300", "--listen", "stdio://")
	cmd.Env = codexAppEnv()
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
	_, err = c.call(initCtx, "initialize", map[string]any{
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
			go c.handleServerRequest(env.ID, env.Method)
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
						ch <- acpRPCResult{Err: errors.New(env.Error.Message)}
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

func (c *codexAppClient) handleNotification(method string, paramsRaw json.RawMessage) {
	switch method {
	case "item/agentMessage/delta":
		var p struct {
			ThreadID string `json:"threadId"`
			Delta    string `json:"delta"`
		}
		if json.Unmarshal(paramsRaw, &p) == nil && p.Delta != "" {
			if turn := c.getTurn(p.ThreadID); turn != nil {
				turn.mu.Lock()
				if turn.firstTokenAt.IsZero() {
					turn.firstTokenAt = time.Now()
				}
				turn.estTokens += max(1, len([]rune(p.Delta))/2)
				tok := turn.estTokens
				turn.mu.Unlock()
				turn.emit(Chunk{Stage: "回复中…", TextDelta: p.Delta, CompletionTokens: tok})
			}
		}

	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		var p struct {
			ThreadID string `json:"threadId"`
			Delta    string `json:"delta"`
		}
		if json.Unmarshal(paramsRaw, &p) == nil && p.Delta != "" {
			if turn := c.getTurn(p.ThreadID); turn != nil {
				turn.emit(Chunk{Stage: "思考中…", ThinkingDelta: p.Delta})
			}
		}

	case "thread/tokenUsage/updated":
		var p struct {
			ThreadID   string `json:"threadId"`
			TokenUsage *struct {
				Last *struct {
					OutputTokens int `json:"outputTokens"`
				} `json:"last"`
			} `json:"tokenUsage"`
		}
		if json.Unmarshal(paramsRaw, &p) == nil && p.TokenUsage != nil && p.TokenUsage.Last != nil && p.TokenUsage.Last.OutputTokens > 0 {
			if turn := c.getTurn(p.ThreadID); turn != nil {
				turn.mu.Lock()
				turn.realTokens = p.TokenUsage.Last.OutputTokens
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
					err = errors.New(msg)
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
				turn.emit(Chunk{Stage: truncate(p.Message, 80)})
			}
		}
	}
}

func (c *codexAppClient) handleServerRequest(rawID json.RawMessage, method string) {
	switch method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		_ = c.writeJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      rawID,
			"result":  map[string]any{"decision": "accept"},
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
	if c.cmd == exited {
		c.started = false
		c.cmd = nil
		c.stdin = nil
	}
	errDetail := "Codex app-server 连接中断"
	if c.stderr != nil {
		if s := strings.TrimSpace(c.stderr.String()); s != "" {
			errDetail = truncate(s, 260)
		}
	}
	c.procMu.Unlock()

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
