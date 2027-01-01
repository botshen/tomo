package runtime

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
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

// acpClient manages a persistent, standards-compliant Agent Client Protocol (ACP v1)
// stdio JSON-RPC 2.0 subprocess (e.g. `agy acp`) with live session reuse and
// concurrent multi-room turn streaming.
type acpClient struct {
	observerDir string
	startMu     sync.Mutex
	restricted  bool
	registered  bool
	binary      string
	args        []string

	procMu        sync.Mutex
	cmd           *exec.Cmd
	stdin         io.WriteCloser
	stderr        *bytes.Buffer
	started       bool
	nextID        atomic.Int64
	acceptsImages atomic.Bool

	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[int64]chan acpRPCResult

	sessionsMu sync.Mutex
	sessions   map[string]*acpSessionState

	turnsMu sync.RWMutex
	turns   map[string]*acpTurnState
}

type acpRPCResult struct {
	Result json.RawMessage
	Err    error
}

type acpSessionState struct {
	mcpName       string
	withTerminal  bool
	grant         string
	sessionID     string
	cwd           string
	appliedModel  string
	modelConfigID string
	appliedEffort string
	appliedMode   string
	lastMsgID     string
}

type acpTurnState struct {
	team         *Team
	denial       string
	mu           sync.Mutex
	emit         func(Chunk)
	estTokens    int
	reportedUsed int
	firstTokenAt time.Time
}

func newACPClient(binary string, args ...string) *acpClient {
	return &acpClient{
		binary:   binary,
		args:     args,
		pending:  make(map[int64]chan acpRPCResult),
		sessions: make(map[string]*acpSessionState),
		turns:    make(map[string]*acpTurnState),
	}
}

// Antigravity hosts many independent sessions in one process. Repeating the
// same MCP name makes it disambiguate later servers, breaking exact permission
// matching. Specify our own public, session-local routing name up front. It is
// unrelated to the private grant and is never accepted by prefix alone.
func (c *acpClient) newMCPName() string {
	if c.registered {
		// A registered ACP program has a fresh process for each turn.
		return "tomo"
	}
	return "tomo_" + strings.ToLower(rand.Text())
}

// RunTurn executes one streaming turn against the ACP server, reusing a live
// session per (room, member) when possible.
func (c *acpClient) RunTurn(ctx context.Context, req Request, emit func(Chunk)) (Result, error) {
	start := time.Now()
	if c.registered {
		emit(Chunk{Stage: "正在连接本地 ACP 智能体…"})
	} else {
		emit(Chunk{Stage: "正在连接 Antigravity (ACP)…"})
	}

	if err := c.ensureStarted(ctx); err != nil {
		return Result{}, err
	}

	dir := strings.TrimSpace(req.Room.WorkDir)
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Result{}, err
	}
	sessionKey := req.Room.ID + ":" + req.Member.ID

	c.sessionsMu.Lock()
	sess := c.sessions[sessionKey]
	c.sessionsMu.Unlock()

	withTerminal := req.Team != nil && req.Team.CanTerminal
	var grant, mcpName string
	servers := []any{}
	if path := tomoBinary(); req.Team != nil && path != "" {
		grant = req.Team.Grant
		if sess != nil && sess.cwd == dir && sess.withTerminal == withTerminal && sess.grant != "" && req.Team.BindSession != nil && req.Team.BindSession(sess.grant) {
			grant, mcpName = sess.grant, sess.mcpName
		} else {
			mcpName = c.newMCPName()
		}
		servers = append(servers, map[string]any{"name": mcpName, "command": path, "args": []string{"mcp"},
			"env": []map[string]string{{"name": "TOMO_GRANT", "value": grant}, {"name": "TOMO_API_URL", "value": LocalAPI()}, {"name": "TOMO_TERMINAL_ENABLED", "value": fmt.Sprint(withTerminal)}},
		})
	}
	isNewSession := false
	if sess == nil || sess.sessionID == "" || sess.cwd != dir || sess.grant != grant || sess.mcpName != mcpName {
		isNewSession = true
		raw, err := c.call(ctx, "session/new", map[string]any{
			"cwd":        dir,
			"mcpServers": servers,
		})
		if err != nil {
			if isACPAuthErr(err) {
				if c.registered {
					return Result{}, errors.New("请先在本地登录这个 ACP 智能体后重试")
				}
				return Result{}, errors.New("Antigravity 尚未登录，请在终端运行 `agy login` 后重试")
			}
			return Result{}, fmt.Errorf("ACP 创建会话失败: %w", err)
		}
		var resp struct {
			SessionID string `json:"sessionId"`
			Modes     *struct {
				CurrentModeID string `json:"currentModeId"`
			} `json:"modes"`
			ConfigOptions []struct {
				ID           string `json:"id"`
				Category     string `json:"category"`
				CurrentValue any    `json:"currentValue"`
			} `json:"configOptions"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil || resp.SessionID == "" {
			return Result{}, errors.New("ACP 未返回有效的 sessionId")
		}
		sess = &acpSessionState{
			sessionID: resp.SessionID, grant: grant, mcpName: mcpName, withTerminal: withTerminal,
			cwd: dir,
		}
		if resp.Modes != nil {
			sess.appliedMode = strings.TrimSpace(resp.Modes.CurrentModeID)
		}
		for _, opt := range resp.ConfigOptions {
			current, _ := opt.CurrentValue.(string)
			if opt.ID == "model" || opt.Category == "model" {
				sess.modelConfigID = opt.ID
				sess.appliedModel = strings.TrimSpace(current)
			}
			if opt.ID == "thought_level" || opt.Category == "thought_level" {
				sess.appliedEffort = normalizeACPEffort(current)
			}
		}
		c.sessionsMu.Lock()
		c.sessions[sessionKey] = sess
		c.sessionsMu.Unlock()
	}

	// Apply mode, model, and thinking level via official ACP config RPCs.
	if !c.restricted && !c.registered && sess.appliedMode != "auto" {
		if _, err := c.call(ctx, "session/set_mode", map[string]any{
			"sessionId": sess.sessionID,
			"modeId":    "auto",
		}); err == nil {
			sess.appliedMode = "auto"
		}
	}

	wantModel := strings.TrimSpace(req.Member.Model)
	if c.registered && wantModel == "default" {
		wantModel = ""
	}
	if wantModel != "" && sess.appliedModel != wantModel {
		var switchErr error
		if c.registered && sess.modelConfigID == "" {
			// Older agents advertise session/set_model instead of a config option.
			_, switchErr = c.call(ctx, "session/set_model", map[string]any{"sessionId": sess.sessionID, "modelId": wantModel})
		} else {
			id := sess.modelConfigID
			if id == "" {
				id = "model"
			}
			_, switchErr = c.call(ctx, "session/set_config_option", map[string]any{"sessionId": sess.sessionID, "configId": id, "value": wantModel})
		}
		if switchErr != nil {
			return Result{}, fmt.Errorf("ACP 切换模型 (%s) 失败: %w", wantModel, switchErr)
		}
		sess.appliedModel = wantModel
	}
	wantEffort := normalizeACPEffort(req.Member.Effort)
	if !c.registered && wantEffort != "" && sess.appliedEffort != wantEffort {
		// Some ACP models do not expose every effort level; ignore unsupported-value errors gracefully.
		if _, err := c.call(ctx, "session/set_config_option", map[string]any{
			"sessionId": sess.sessionID,
			"configId":  "thought_level",
			"value":     wantEffort,
		}); err == nil {
			sess.appliedEffort = wantEffort
		}
	}

	if req.Team != nil {
		team := *req.Team
		team.mcpName = sess.mcpName
		req.Team = &team
	}
	turn := &acpTurnState{emit: emit, team: req.Team}
	c.turnsMu.Lock()
	c.turns[sess.sessionID] = turn
	c.turnsMu.Unlock()
	defer func() {
		c.turnsMu.Lock()
		delete(c.turns, sess.sessionID)
		c.turnsMu.Unlock()
	}()

	promptText := buildACPPrompt(req, isNewSession, sess.lastMsgID)
	emit(Chunk{Stage: "思考中…"})

	promptDone := make(chan error, 1)
	go func() {
		raw, err := c.call(ctx, "session/prompt", map[string]any{
			"sessionId": sess.sessionID,
			"prompt":    acpInputs(req, promptText, c.acceptsImages.Load()),
		})
		if err == nil {
			var end struct {
				StopReason string `json:"stopReason"`
			}
			if json.Unmarshal(raw, &end) == nil && end.StopReason != "" && end.StopReason != "end_turn" {
				if end.StopReason == "cancelled" {
					err = context.Canceled
				} else {
					err = fmt.Errorf("ACP 提前结束: %s", end.StopReason)
				}
			}
		}
		promptDone <- err
	}()

	var turnErr error
	select {
	case turnErr = <-promptDone:
	case <-ctx.Done():
		_ = c.notify("session/cancel", map[string]any{"sessionId": sess.sessionID})
		turnErr = ctx.Err()
	}

	turn.mu.Lock()
	tokens := max(turn.estTokens, 0)
	genStart := turn.firstTokenAt
	if ctx.Err() == nil && (turnErr == nil || errors.Is(turnErr, context.Canceled)) && genStart.IsZero() && turn.denial != "" {
		turnErr = errors.New(turn.denial)
	}
	turn.mu.Unlock()
	if turnErr == nil {
		sess.lastMsgID = deliveredCursor(req, sess.lastMsgID)
	} else {
		c.sessionsMu.Lock()
		if c.sessions[sessionKey] == sess {
			delete(c.sessions, sessionKey)
		}
		c.sessionsMu.Unlock()
	}

	if genStart.IsZero() {
		genStart = start
	}
	res := finishMetrics(genStart, tokens)
	res.ElapsedMS = max(time.Since(start).Milliseconds(), 1)
	return res, turnErr
}

func buildACPPrompt(req Request, isNewSession bool, lastSeenMsgID string) string {
	if isNewSession {
		lastSeenMsgID = ""
	}
	return composePrompt(req, lastSeenMsgID)
}

func (c *acpClient) ensureStarted(ctx context.Context) error {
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

	bin := c.binary
	if !c.registered {
		bin = discover.FindBinary(c.binary)
	}
	if bin == "" {
		c.procMu.Unlock()
		return fmt.Errorf("未找到本地 %s CLI，请先安装并登录", c.binary)
	}

	cmd := exec.Command(bin, c.args...)
	if c.registered {
		cmd.Env = []string{}
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "TOMO_") {
				cmd.Env = append(cmd.Env, kv)
			}
		}
	} else {
		cmd.Env = cleanAgyEnv()
	}
	if c.observerDir != "" {
		cmd.Dir, cmd.Env = c.observerDir, observationEnv(cmd.Env)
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
	if !c.registered {
		cmd.Stderr = &stderrBuf
	}
	if err := cmd.Start(); err != nil {
		c.procMu.Unlock()
		return fmt.Errorf("启动 %s acp 失败: %w", c.binary, err)
	}

	c.cmd = cmd
	c.stdin = stdin
	c.stderr = &stderrBuf
	c.started = true
	go c.readLoop(cmd, stdout)
	c.procMu.Unlock()

	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	hello, err := c.call(initCtx, "initialize", map[string]any{
		"protocolVersion": 1,
		"clientInfo": map[string]any{
			"name":    "tomo",
			"title":   "Tomo",
			"version": "0.6.0",
		},
		"clientCapabilities": map[string]any{
			"fs": map[string]any{
				"readTextFile":  false,
				"writeTextFile": false,
			},
			"terminal": false,
		},
	})
	var caps struct {
		AgentCapabilities struct {
			PromptCapabilities struct {
				Image bool `json:"image"`
			} `json:"promptCapabilities"`
		} `json:"agentCapabilities"`
	}
	c.acceptsImages.Store(err == nil && json.Unmarshal(hello, &caps) == nil && caps.AgentCapabilities.PromptCapabilities.Image)
	if c.registered && err == nil {
		var version struct {
			Protocol int `json:"protocolVersion"`
		}
		if json.Unmarshal(hello, &version) != nil || version.Protocol != 1 {
			err = errors.New("需要 ACP v1")
		}
	}
	if err != nil {
		c.resetProcess()
		return fmt.Errorf("ACP 握手失败: %w", err)
	}
	return nil
}

func (c *acpClient) readLoop(cmd *exec.Cmd, stdout io.Reader) {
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
				Code    int             `json:"code"`
				Message string          `json:"message"`
				Data    json.RawMessage `json:"data"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			continue
		}

		// Server-initiated request (has both id and method)
		if len(env.ID) > 0 && string(env.ID) != "null" && env.Method != "" {
			go c.handleServerRequest(env.ID, env.Method, env.Params)
			continue
		}

		// Response to our RPC request
		if len(env.ID) > 0 && string(env.ID) != "null" && env.Method == "" {
			var reqID int64
			if json.Unmarshal(env.ID, &reqID) == nil {
				c.pendingMu.Lock()
				ch := c.pending[reqID]
				delete(c.pending, reqID)
				c.pendingMu.Unlock()
				if ch != nil {
					if env.Error != nil {
						ch <- acpRPCResult{Err: fmt.Errorf("ACP error %d: %s", env.Error.Code, env.Error.Message)}
					} else {
						ch <- acpRPCResult{Result: env.Result}
					}
				}
			}
			continue
		}

		// Notification (no id, has method)
		if env.Method == "session/update" {
			c.handleSessionUpdate(env.Params)
		}
	}

	if scanner.Err() != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
	c.onProcessExit(cmd)
}

func (c *acpClient) onProcessExit(exited *exec.Cmd) {
	c.procMu.Lock()
	if c.cmd != exited {
		c.procMu.Unlock()
		return
	}
	defer c.procMu.Unlock()
	if c.cmd == exited {
		c.started = false
		c.cmd = nil
		c.stdin = nil
	}
	errDetail := "ACP 进程已退出"
	if c.stderr != nil {
		if s := strings.TrimSpace(c.stderr.String()); s != "" {
			errDetail = truncate(s, 260)
		}
	}
	c.sessionsMu.Lock()
	c.sessions = make(map[string]*acpSessionState)
	c.sessionsMu.Unlock()

	c.pendingMu.Lock()
	for id, ch := range c.pending {
		ch <- acpRPCResult{Err: errors.New(errDetail)}
		delete(c.pending, id)
	}
	c.pendingMu.Unlock()
}

func (c *acpClient) resetProcess() {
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

func (c *acpClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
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

func (c *acpClient) notify(method string, params any) error {
	return c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *acpClient) respond(rawID json.RawMessage, result any) error {
	return c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      rawID,
		"result":  result,
	})
}

func (c *acpClient) writeJSON(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	c.procMu.Lock()
	w := c.stdin
	c.procMu.Unlock()
	if w == nil {
		return errors.New("ACP 进程未就绪")
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = w.Write(raw)
	return err
}

func (c *acpClient) handleSessionUpdate(raw json.RawMessage) {
	var env struct {
		SessionID string          `json:"sessionId"`
		Update    json.RawMessage `json:"update"`
	}
	if json.Unmarshal(raw, &env) != nil || env.SessionID == "" {
		return
	}

	c.turnsMu.RLock()
	turn := c.turns[env.SessionID]
	c.turnsMu.RUnlock()
	if turn == nil {
		return
	}

	var upd struct {
		SessionUpdate string          `json:"sessionUpdate"`
		Kind          string          `json:"kind"`
		Content       json.RawMessage `json:"content"`
		Title         string          `json:"title"`
		Status        string          `json:"status"`
		Used          int             `json:"used"`
	}
	if json.Unmarshal(env.Update, &upd) != nil {
		return
	}

	switch upd.SessionUpdate {
	case "agent_thought_chunk":
		if txt := extractACPText(upd.Content); txt != "" {
			turn.emit(Chunk{Stage: "思考中…", ThinkingDelta: txt})
		}
	case "agent_message_chunk":
		if txt := extractACPText(upd.Content); txt != "" {
			turn.mu.Lock()
			if turn.firstTokenAt.IsZero() {
				turn.firstTokenAt = time.Now()
			}
			turn.estTokens += max(1, len([]rune(txt))/2)
			tok := turn.estTokens
			turn.mu.Unlock()
			turn.emit(Chunk{Stage: "回复中…", TextDelta: txt, CompletionTokens: tok})
		}
	case "tool_call", "tool_call_update":
		if upd.Status == "" || upd.Status == "pending" || upd.Status == "in_progress" || upd.Status == "running" {
			title := strings.TrimSpace(upd.Title)
			stage := "正在调用工具…"
			if title != "" {
				stage = "正在执行 " + truncate(title, 36) + "…"
			}
			turn.emit(Chunk{Stage: stage, ExternalAction: upd.SessionUpdate == "tool_call" && uncertainTool(upd.Kind)})
		}
	case "usage_update":
		if upd.Used > 0 {
			turn.mu.Lock()
			turn.reportedUsed = upd.Used
			turn.mu.Unlock()
		}
	}
}

type acpToolCall struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Args struct {
		Server string `json:"ServerName"`
		Tool   string `json:"ToolName"`
	} `json:"args"`
}

// Antigravity reports an MCP call as an execute operation. Check the actual
// server and tool of the active turn, never its human-readable display title.
func (turn *acpTurnState) permits(call acpToolCall) bool {
	if turn == nil {
		return false
	}
	if call.Name != "call_mcp_tool" {
		return call.Kind == "read" || call.Kind == "search"
	}
	if turn.team == nil || turn.team.mcpName == "" || call.Args.Server != turn.team.mcpName {
		return false
	}
	for _, tool := range turn.team.Tools() {
		if tool.Name == call.Args.Tool {
			return true
		}
	}
	return false
}

func (c *acpClient) handleServerRequest(rawID json.RawMessage, method string, paramsRaw json.RawMessage) {
	if method != "session/request_permission" {
		_ = c.respond(rawID, map[string]any{
			"outcome": map[string]any{"outcome": "cancelled"},
		})
		return
	}

	var params struct {
		SessionID string      `json:"sessionId"`
		ToolCall  acpToolCall `json:"toolCall"`
		Options   []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	err := json.Unmarshal(paramsRaw, &params)
	c.turnsMu.RLock()
	turn := c.turns[params.SessionID]
	c.turnsMu.RUnlock()
	if err != nil || turn == nil || c.observerDir != "" || c.restricted && !turn.permits(params.ToolCall) {
		if turn != nil {
			reason := "当前会话为只读，已拒绝" + params.ToolCall.operation() + "。可改用读取或搜索工具。"
			if params.ToolCall.Name == "call_mcp_tool" {
				reason = "当前任务未授权该协作工具或工具来自其他会话。请核对任务范围，不能通过解除只读限制重试。"
			}
			if err != nil {
				reason = "模型的工具权限请求无法解析，请重新发送。"
			}
			turn.reject(reason)
		}
		_ = c.respond(rawID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
		return
	}
	allowID := ""
	for _, want := range []string{"allow_once", "allow_always"} {
		for _, opt := range params.Options {
			if opt.Kind == want && opt.OptionID != "" && (!c.restricted || want == "allow_once") {
				allowID = opt.OptionID
				break
			}
		}
		if allowID != "" {
			break
		}
	}
	if allowID != "" {
		_ = c.respond(rawID, map[string]any{
			"outcome": map[string]any{
				"outcome":  "selected",
				"optionId": allowID,
			},
		})
		return
	}
	turn.reject("模型没有为" + params.ToolCall.operation() + "提供可用的授权选项。")
	_ = c.respond(rawID, map[string]any{
		"outcome": map[string]any{"outcome": "cancelled"},
	})
}

// Persist only a known operation category. Titles, commands, arguments and
// externally supplied identifiers can include private data.
func (call acpToolCall) operation() string {
	if call.Name == "call_mcp_tool" {
		return "调用外部工具"
	}
	switch call.Kind {
	case "execute":
		return "执行命令"
	case "edit", "write", "delete", "move":
		return "修改文件"
	case "read":
		return "读取文件"
	case "search":
		return "搜索"
	case "fetch":
		return "访问网络"
	}
	return "工具操作"
}

func (turn *acpTurnState) reject(text string) {
	turn.mu.Lock()
	turn.denial = text
	turn.mu.Unlock()
}

func extractACPText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var obj struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.Text
	}
	return ""
}

func normalizeACPEffort(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "low":
		return "low"
	case "medium", "med":
		return "medium"
	case "high":
		return "high"
	case "xhigh", "max", "extra":
		return "xhigh"
	default:
		return ""
	}
}

func isACPAuthErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "-32000") ||
		strings.Contains(msg, "authentication required") ||
		strings.Contains(msg, "not logged in")
}

// cleanAgyEnv strips API-key/project overrides that would shadow the user's
// official `agy login` Google session and disables in-band CLI auto-updates.
func cleanAgyEnv() []string {
	strip := map[string]bool{
		"GEMINI_API_KEY":                 true,
		"GOOGLE_API_KEY":                 true,
		"GOOGLE_APPLICATION_CREDENTIALS": true,
		"GOOGLE_CLOUD_PROJECT":           true,
		"GOOGLE_CLOUD_LOCATION":          true,
		"GOOGLE_CLOUD_QUOTA_PROJECT":     true,
		"GOOGLE_GENAI_USE_VERTEXAI":      true,
		"GCLOUD_PROJECT":                 true,
		"CLOUDSDK_CORE_PROJECT":          true,
		"AGY_CLI_DISABLE_AUTO_UPDATE":    true,
	}
	home, _ := os.UserHomeDir()
	var env []string
	var curPath string
	for _, kv := range os.Environ() {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strip[strings.ToUpper(k)] {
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
		"AGY_CLI_DISABLE_AUTO_UPDATE=true",
		"TOMO_API_URL="+apiURL,
	)
	return appendSystemProxy(env)
}
