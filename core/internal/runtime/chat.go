package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tomo.dev/core/internal/model"
)

const (
	defaultChatHeaderTimeout = 45 * time.Second
	defaultChatStreamIdle    = 90 * time.Second
)

var (
	chatHeaderTimeout       = defaultChatHeaderTimeout
	chatStreamIdleTimeout   = defaultChatStreamIdle
	chatEndpointConcurrency = 2
	chatRetryBackoff        = time.Second
	chatSourceMaxRounds     = 20
	errChatStreamIdle       = errors.New("模型流式响应超时，网关长时间无返回")
)

var (
	chatClientOnce    sync.Once
	defaultChatClient *http.Client
)

func getChatHTTPClient() *http.Client {
	if chatHeaderTimeout == defaultChatHeaderTimeout {
		chatClientOnce.Do(func() {
			tr := http.DefaultTransport.(*http.Transport).Clone()
			tr.ResponseHeaderTimeout = defaultChatHeaderTimeout
			tr.IdleConnTimeout = 5 * time.Second
			defaultChatClient = &http.Client{Transport: tr}
		})
		return defaultChatClient
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = chatHeaderTimeout
	tr.IdleConnTimeout = 5 * time.Second
	return &http.Client{Transport: tr}
}

var chatEndpoints = struct {
	mu    sync.Mutex
	limit int
	slots map[string]chan struct{}
}{slots: map[string]chan struct{}{}}

func endpointSlotKey(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return rawURL
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + u.Path
}

func acquireEndpointSlot(ctx context.Context, rawURL string, emit func(Chunk)) (func(), error) {
	limit := chatEndpointConcurrency
	if limit <= 0 {
		return func() {}, nil
	}
	key := endpointSlotKey(rawURL)
	chatEndpoints.mu.Lock()
	if chatEndpoints.limit != limit {
		chatEndpoints.limit = limit
		chatEndpoints.slots = map[string]chan struct{}{}
	}
	ch := chatEndpoints.slots[key]
	if ch == nil {
		ch = make(chan struct{}, limit)
		chatEndpoints.slots[key] = ch
	}
	chatEndpoints.mu.Unlock()

	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	default:
	}
	emit(Chunk{Stage: "正在排队等待模型网关…"})
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type idleTimeoutReader struct {
	rc       io.ReadCloser
	pulse    chan struct{}
	done     chan struct{}
	once     sync.Once
	timedOut atomic.Bool
}

func newIdleTimeoutReader(rc io.ReadCloser, timeout time.Duration) *idleTimeoutReader {
	r := &idleTimeoutReader{
		rc:    rc,
		pulse: make(chan struct{}, 1),
		done:  make(chan struct{}),
	}
	if timeout > 0 {
		go func() {
			timer := time.NewTimer(timeout)
			defer timer.Stop()
			for {
				select {
				case <-r.done:
					return
				case <-r.pulse:
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					timer.Reset(timeout)
				case <-timer.C:
					r.timedOut.Store(true)
					_ = rc.Close()
					return
				}
			}
		}()
	}
	return r
}

func (r *idleTimeoutReader) Read(p []byte) (int, error) {
	n, err := r.rc.Read(p)
	if n > 0 {
		select {
		case r.pulse <- struct{}{}:
		default:
		}
	}
	if err != nil && r.timedOut.Load() {
		return n, errChatStreamIdle
	}
	return n, err
}

func (r *idleTimeoutReader) Close() error {
	r.once.Do(func() { close(r.done) })
	return r.rc.Close()
}

// OpenAI streams function arguments as JSON string fragments, Ollama sends
// complete JSON objects. Only committed tool calls can change room state.
type callDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

type chatDelta struct {
	Content   string      `json:"content"`
	Reasoning string      `json:"reasoning_content"`
	Thinking  string      `json:"thinking"`
	Calls     []callDelta `json:"tool_calls"`
}

type chatCall struct {
	id, name, args string
}

type chatStream struct {
	counts       tokenCounts
	estimate     outputCounter
	generation   generationWindow
	reasoning    *int
	calls        []chatCall
	text         strings.Builder
	tokens       int
	toolArgBytes int
	complete     bool
}

func (s *chatStream) add(d callDelta, ollama bool) error {
	idx := d.Index
	if ollama {
		idx = len(s.calls)
	}
	if idx < 0 || idx >= 16 {
		return errors.New("工具调用过多")
	}
	for len(s.calls) <= idx {
		s.calls = append(s.calls, chatCall{})
	}
	c := &s.calls[idx]
	if d.ID != "" {
		c.id = d.ID
	}
	if d.Function.Name != c.name {
		c.name += d.Function.Name
		s.estimate.add(d.Function.Name)
	}
	if data := d.Function.Arguments; len(data) > 0 && string(data) != "null" {
		if data[0] == '"' {
			var part string
			if err := json.Unmarshal(data, &part); err != nil {
				return err
			}
			c.args += part
			s.estimate.add(part)
			s.toolArgBytes += len(part)
		} else {
			c.args += string(data)
			s.estimate.add(string(data))
			s.toolArgBytes += len(data)
		}
	}
	if len(c.args) > 512<<10 || len(c.name) > 128 {
		return errors.New("工具参数过长")
	}
	return nil
}

func (s *chatStream) read(body io.Reader, ollama bool, emit func(Chunk)) error {
	return s.readWithOffset(body, ollama, 0, emit)
}

func (s *chatStream) readWithOffset(body io.Reader, ollama bool, tokenOffset int, emit func(Chunk)) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 128*1024), 2<<20)
	if s.generation.start.IsZero() {
		s.generation.start = time.Now()
	}
	defer func() { s.generation.end = time.Now() }()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !ollama {
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if line == "[DONE]" {
				s.complete = true
				break
			}
		}
		if line == "" {
			continue
		}
		var ev struct {
			Choices []struct {
				Delta  chatDelta `json:"delta"`
				Finish string    `json:"finish_reason"`
			} `json:"choices"`
			Usage        *apiCounts      `json:"usage"`
			Message      chatDelta       `json:"message"`
			PromptEval   *int            `json:"prompt_eval_count"`
			EvalCount    *int            `json:"eval_count"`
			EvalDuration time.Duration   `json:"eval_duration"`
			Error        json.RawMessage `json:"error"`
			Done         bool            `json:"done"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return fmt.Errorf("模型的流式响应不完整: %w", err)
		}
		if len(ev.Error) > 0 && string(ev.Error) != "null" && string(ev.Error) != `""` {
			issue := textIssue(strings.ToLower(string(ev.Error)))
			return &providerError{Failure{Issue: issue}, errors.New(IssueText(issue))}
		}
		d := ev.Message
		if len(ev.Choices) > 0 {
			d = ev.Choices[0].Delta
			switch ev.Choices[0].Finish {
			case "tool_calls", "stop":
				s.complete = true
			case "length", "content_filter":
				return fmt.Errorf("模型提前结束: %s", ev.Choices[0].Finish)
			}
		}
		content := d.Content != "" || d.Reasoning != "" || d.Thinking != "" || len(d.Calls) > 0
		if content {
			// An earlier cumulative sample cannot cover a later unmetered delta.
			s.counts.Output, s.reasoning = nil, nil
		}
		if ollama && ev.Done {
			s.counts = tokenCounts{Input: ev.PromptEval, Output: ev.EvalCount}
			s.generation.native = ev.EvalDuration
		} else if ev.Usage != nil {
			s.counts = ev.Usage.tokens()
			s.reasoning = ev.Usage.Completion.Reasoning
		}
		if s.counts.Output != nil && *s.counts.Output < 0 {
			s.counts.Output = nil
		}
		if content {
			s.generation.observe(time.Now(), d.Reasoning != "" || d.Thinking != "", s.counts.Output)
		}
		thought := d.Reasoning + d.Thinking
		s.estimate.add(thought)
		s.estimate.add(d.Content)
		s.text.WriteString(d.Content)
		toolDelta := false
		if len(d.Calls) > 0 {
			prevCalls := len(s.calls)
			prevBucket := s.toolArgBytes / 256
			for _, call := range d.Calls {
				if err := s.add(call, ollama); err != nil {
					return err
				}
			}
			toolDelta = prevCalls == 0 || len(s.calls) != prevCalls || s.toolArgBytes/256 > prevBucket
		}
		if s.counts.Output != nil {
			s.tokens = *s.counts.Output
		} else if content {
			s.tokens = s.estimate.count()
		}
		if thought != "" || d.Content != "" || toolDelta {
			ch := Chunk{ThinkingDelta: thought, TextDelta: d.Content, ToolDelta: toolDelta,
				CompletionTokens: tokenOffset + s.tokens, ReportedOutput: s.counts.Output != nil}
			if d.Content != "" {
				ch.Stage = "回复中…"
			} else if thought != "" {
				ch.Stage = "思考中…"
			}
			emit(ch)
		}
		if ev.Done {
			s.complete = true
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if !s.complete {
		return io.ErrUnexpectedEOF
	}
	for _, c := range s.calls {
		if c.name == "" || !json.Valid([]byte(c.args)) {
			return errors.New("模型返回的工具参数不完整")
		}
	}
	return nil
}

func readOllamaStream(body io.Reader, start time.Time, emit func(Chunk)) (Result, error) {
	var s chatStream
	s.generation.start = start
	err := s.read(body, true, emit)
	var meter usageMeter
	meter.recordStream(&s, err)
	return meter.finish(finishMetrics(start, s.tokens)), err
}

func (m *usageMeter) recordStream(s *chatStream, err error) {
	if !m.seen {
		m.reasoning = s.reasoning
	} else {
		m.reasoning = plus(m.reasoning, s.reasoning)
	}
	m.add(s.counts)
	if err != nil {
		m.generation.requests++
		return
	}
	m.generation.add(s.generation, s.counts.Output, s.reasoning)
	if s.reasoning == nil || *s.reasoning == 0 || s.generation.sawReasoning {
		s.estimate.learn(s.counts.Output)
	}
}

func chatRequest(ctx context.Context, client *http.Client, url, model, key string, ollama bool, messages []map[string]any, team *Team, toolChoice string) (*http.Response, error) {
	payload := map[string]any{"model": model, "messages": messages, "stream": true}
	if !ollama {
		payload["stream_options"] = map[string]any{"include_usage": true}
	}
	var tools []map[string]any
	if team != nil {
		for _, spec := range NormalizeTools(team.Tools(), !ollama) {
			tools = append(tools, map[string]any{"type": "function", "function": spec})
		}
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		if !ollama && toolChoice != "" {
			payload["tool_choice"] = toolChoice
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	return client.Do(req)
}

func isTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errChatStreamIdle) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func retryDelay(attempt int, retryAfter time.Duration) time.Duration {
	delay := chatRetryBackoff * time.Duration(1<<min(attempt, 3))
	if retryAfter > 0 && retryAfter <= 10*time.Second {
		delay = max(delay, retryAfter)
	}
	return delay
}

func runChatRound(ctx context.Context, url string, member model.Member, key string, ollama bool, messages []map[string]any, team *Team, toolChoice string, round, tokenOffset int, emit func(Chunk)) (chatStream, error, bool, bool) {
	maxAttempts := 1
	if round > 0 {
		maxAttempts = 3
	} else {
		// On round 0, retry once ONLY on transport/header timeout when no text
		// was emitted. HTTP status errors still return immediately so the room
		// scheduler handles BeforeWork replay and Retry-After semantics.
		maxAttempts = 2
	}
	client := getChatHTTPClient()
	for attempt := 0; attempt < maxAttempts; attempt++ {
		release, err := acquireEndpointSlot(ctx, url, emit)
		if err != nil {
			return chatStream{}, err, false, false
		}
		if attempt > 0 {
			emit(Chunk{Stage: fmt.Sprintf("网关波动，正在重试第 %d 轮（第 %d 次）…", round+1, attempt+1)})
		} else if round > 0 {
			emit(Chunk{Stage: fmt.Sprintf("正在等待模型响应（第 %d 轮）…", round+1)})
		} else {
			emit(Chunk{Stage: "正在等待模型响应…"})
		}
		stream := chatStream{estimate: newOutputCounter(member)}
		stream.generation.start = time.Now()
		res, err := chatRequest(traceHTTP(ctx, emit, url, member.Model, round+1), client, url, member.Model, key, ollama, messages, team, toolChoice)
		if err != nil {
			client.CloseIdleConnections()
			release()
			var op *net.OpError
			notSent := errors.As(err, &op) && op.Op == "dial"
			canRetry := ctx.Err() == nil && attempt+1 < maxAttempts && (isTimeoutErr(err) || (round > 0 && (notSent || Diagnose(err).Issue == "transport")))
			if canRetry {
				if sleepErr := sleepCtx(ctx, retryDelay(attempt, 0)); sleepErr != nil {
					return chatStream{}, sleepErr, notSent, false
				}
				continue
			}
			return chatStream{}, err, notSent, false
		}
		emit(Chunk{Request: &RequestEvent{Phase: "headers", Round: round + 1, Status: res.StatusCode}})
		if res.StatusCode >= 300 {
			raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
			res.Body.Close()
			client.CloseIdleConnections()
			release()
			problem := httpFailure(res.StatusCode, raw, res.Header.Get("Retry-After"))
			f := Diagnose(problem)
			if round == 0 && team != nil && toolChoice == "" && (res.StatusCode == 400 || res.StatusCode == 422) &&
				f.Issue == "unknown" && f.RetryAfter == 0 && unsupportedTools(raw) {
				return chatStream{}, problem, true, true
			}
			transientStatus := res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusBadGateway ||
				res.StatusCode == http.StatusServiceUnavailable || res.StatusCode == http.StatusGatewayTimeout
			if round > 0 && transientStatus && ctx.Err() == nil && attempt+1 < maxAttempts {
				if sleepErr := sleepCtx(ctx, retryDelay(attempt, f.RetryAfter)); sleepErr != nil {
					return chatStream{}, sleepErr, true, false
				}
				continue
			}
			return chatStream{}, problem, true, false
		}
		idleBody := newIdleTimeoutReader(res.Body, chatStreamIdleTimeout)
		err = stream.readWithOffset(idleBody, ollama, tokenOffset, emit)
		_ = idleBody.Close()
		// Evict idle keep-alive sockets after each SSE round so reverse-proxy
		// gateways never stall the next round on a half-closed socket, while
		// keeping HTTP/1.1 chunked framing intact for instant ctx cancellation.
		client.CloseIdleConnections()
		release()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil && stream.text.Len() == 0 && len(stream.calls) == 0 && ctx.Err() == nil && attempt+1 < maxAttempts {
			if isTimeoutErr(err) || (round > 0 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || Diagnose(err).Issue == "transport")) {
				if sleepErr := sleepCtx(ctx, retryDelay(attempt, 0)); sleepErr != nil {
					return stream, sleepErr, false, false
				}
				continue
			}
		}
		return stream, err, false, false
	}
	return chatStream{}, errors.New("请求重试次数已用尽"), false, false
}

// Only negotiate away tools when the server explicitly rejects the
// capability. A schema error, authorization failure or echoed prompt
// mentioning a tool must not trigger another POST.
func unsupportedTools(body []byte) bool {
	text := strings.ToLower(string(body))
	for _, reason := range []string{"tools unsupported", "unsupported tools", "tools not supported", "tools are not supported", "does not support tools", "doesn't support tools", "tool use is not supported", "tool calling is not supported"} {
		if strings.Contains(text, reason) {
			return true
		}
	}
	return false
}

func runHTTPChat(ctx context.Context, req Request, emit func(Chunk), start time.Time, url, id, key string, ollama bool) (Result, error) {
	member := req.Member
	member.Model = id
	var messages []map[string]any
	meter := usageMeter{tools: counter(0)}
	tokens := 0
	maxRounds := 4
	if req.Team != nil && (req.Team.CanTerminal || req.Room.WorkDir != "") {
		maxRounds = max(4, chatSourceMaxRounds)
	}
	guard := newChatLoopGuard(maxRounds, req.PolicyMaxRepeatSteps)
	if req.Team != nil && req.Team.TurnTokens > 0 {
		guard.tokenBudget = req.Team.TurnTokens
	}
	var progress []string
	wrapStage := "工具调用已达上限，正在整理最终结论…"
	wrapPrompt := "工具调用已达本轮上限。请不要再调用任何工具，直接基于目前已经读取到的代码、diff 与工具结果，给出完整、明确的最终结论（如有未核实完的部分请简短说明）。"
	wrapRound := maxRounds
	for round := 0; round < maxRounds; round++ {
		if len(messages) == 0 {
			parts := splitPrompt(req, "")
			system := joinPrompt("Only use available tools. If none, answer directly.", parts.rules)
			parts.rules = ""
			user := parts.render(req)
			messages = []map[string]any{{"role": "system", "content": system}, chatInput(req, ollama, user)}
		}
		prepared, compacted := prepareChatMessages(messages, chatKeepRecentToolMsgs, chatContextCompactChars)
		if compacted {
			increment(&meter.compactions)
			emit(Chunk{Stage: "上下文较长，已自动折叠早期工具输出…"})
		}
		meter.bytes += serializedMessagesBytes(prepared)
		stream, err, rejected, dropTools := runChatRound(ctx, url, member, key, ollama, prepared, req.Team, "", round, tokens, emit)
		if dropTools {
			req.Team = nil
			messages = nil
			emit(Chunk{Stage: "此模型不支持工具，正在直接回答…"})
			continue
		}
		tokens += stream.tokens
		meter.recordStream(&stream, err)
		if err != nil || len(stream.calls) == 0 {
			return meter.finish(finishMetrics(start, tokens)), chatFailure(err, round, rejected)
		}
		if req.Team == nil {
			return meter.finish(finishMetrics(start, tokens)), errors.New("当前会话未启用协作工具")
		}
		if stream.text.Len() > 0 {
			progress = append(progress, stream.text.String())
			emit(Chunk{Snapshot: &ReplyText{Progress: strings.Join(progress, "\n\n")}})
		}
		var calls, replies []map[string]any
		yield := false
		allFailed := true
		for i, c := range stream.calls {
			if err := ctx.Err(); err != nil {
				return meter.finish(finishMetrics(start, tokens)), err
			}
			c.args = repairToolCallArgs(c.name, c.args)
			stream.calls[i].args = c.args
			stage := "正在联系同伴…"
			if c.name == "tomo_files" {
				stage = "正在查阅源码…"
			}
			key := fmt.Sprintf("%d/%d", round, i)
			ch := Chunk{Stage: stage, Tool: toolEvent(key, c.name, "running"), CompletionTokens: tokens, ReportedOutput: meter.counts.Output != nil}
			ch.toolInput([]byte(c.args))
			emit(ch)
			increment(&meter.tools)
			receipt, callErr := req.Team.Invoke(c.name, []byte(c.args))
			emit(toolResultWithOutput(key, c.name, callErr != nil, []byte(receipt)))
			if callErr != nil {
				receipt = callErr.Error()
			} else {
				allFailed = false
				if c.name == "tomo_delegate" || c.name == "tomo_ask_user" || c.name == "tomo_handoff" || c.name == "tomo_retry" || c.name == "tomo_verify" {
					yield = true
				}
			}
			if c.id == "" {
				c.id = fmt.Sprintf("tool_%d_%d", round, i)
			}
			var args any = c.args
			if ollama {
				args = json.RawMessage(c.args)
			}
			calls = append(calls, map[string]any{"type": "function", "id": c.id, "function": map[string]any{"name": c.name, "arguments": args}})
			replies = append(replies, map[string]any{"role": "tool", "tool_call_id": c.id, "tool_name": c.name, "content": receipt})
			if yield {
				break
			}
		}
		if yield {
			return meter.finish(finishMetrics(start, tokens)), nil
		}
		guard.recordRound(stream.calls, allFailed)
		stopStage, stopPrompt, shouldStop := guard.stopReason(round, &meter, tokens)
		messages = append(messages, map[string]any{"role": "assistant", "content": stream.text.String(), "tool_calls": calls})
		messages = append(messages, replies...)
		// Insert convergence hints only at round boundaries (after all tool
		// replies for this turn are appended) so tool JSON stays pure and no
		// user message is ever wedged between tool_calls and tool results.
		if !shouldStop && len(replies) > 0 {
			if hint := strings.TrimSpace(guard.budgetHint(round, &meter, tokens)); hint != "" {
				messages = append(messages, map[string]any{"role": "user", "content": hint})
			}
		}
		if shouldStop {
			wrapStage = stopStage
			wrapPrompt = stopPrompt
			wrapRound = round + 1
			break
		}
	}

	// Graceful wrap-up round: regardless of which stopWhen guard fired (round
	// budget, token budget, or doom-loop), force a final answer without tools.
	emit(Chunk{Stage: wrapStage})
	prepared, compacted := prepareChatMessages(messages, chatKeepRecentToolMsgs, chatContextCompactChars)
	if compacted {
		increment(&meter.compactions)
	}
	wrapMessages := append(prepared, map[string]any{
		"role":    "user",
		"content": wrapPrompt,
	})
	meter.bytes += serializedMessagesBytes(wrapMessages)
	wrapTeam, wrapChoice := req.Team, "none"
	if ollama {
		wrapTeam, wrapChoice = nil, ""
	}
	stream, err, rejected, _ := runChatRound(ctx, url, member, key, ollama, wrapMessages, wrapTeam, wrapChoice, wrapRound, tokens, emit)
	if err != nil && !ollama && rejected && ctx.Err() == nil && stream.text.Len() == 0 {
		// Some OpenAI-compatible gateways reject tool_choice="none"; fall back
		// to omitting tools completely on the wrap-up request.
		stream, err, rejected, _ = runChatRound(ctx, url, member, key, ollama, wrapMessages, nil, "", wrapRound, tokens, emit)
	}
	tokens += stream.tokens
	meter.recordStream(&stream, err)
	if err != nil {
		return meter.finish(finishMetrics(start, tokens)), chatFailure(err, wrapRound, rejected)
	}
	if stream.text.Len() > 0 || len(stream.calls) == 0 {
		return meter.finish(finishMetrics(start, tokens)), nil
	}
	return meter.finish(finishMetrics(start, tokens)), errors.New("模型连续调用工具，已达到本轮上限")
}
