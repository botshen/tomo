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
	"strings"
	"time"
)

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
	counts   tokenCounts
	calls    []chatCall
	text     strings.Builder
	tokens   int
	complete bool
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
	}
	if data := d.Function.Arguments; len(data) > 0 && string(data) != "null" {
		if data[0] == '"' {
			var part string
			if err := json.Unmarshal(data, &part); err != nil {
				return err
			}
			c.args += part
		} else {
			c.args += string(data)
		}
	}
	if len(c.args) > 512<<10 || len(c.name) > 128 {
		return errors.New("工具参数过长")
	}
	return nil
}

func (s *chatStream) read(body io.Reader, ollama bool, emit func(Chunk)) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 128*1024), 2<<20)
	var estimate, actual int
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
			Usage      *apiCounts      `json:"usage"`
			Message    chatDelta       `json:"message"`
			PromptEval *int            `json:"prompt_eval_count"`
			EvalCount  *int            `json:"eval_count"`
			Error      json.RawMessage `json:"error"`
			Done       bool            `json:"done"`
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
		if ollama && ev.Done {
			s.counts = tokenCounts{Input: ev.PromptEval, Output: ev.EvalCount}
		} else if ev.Usage != nil {
			s.counts = ev.Usage.tokens()
		}
		if s.counts.Output != nil {
			actual = max(actual, *s.counts.Output)
		}
		if d.Reasoning != "" || d.Thinking != "" {
			emit(Chunk{Stage: "思考中…", ThinkingDelta: d.Reasoning + d.Thinking})
		}
		if d.Content != "" {
			estimate += max(1, len([]rune(d.Content))/2)
			s.text.WriteString(d.Content)
			emit(Chunk{Stage: "回复中…", TextDelta: d.Content, CompletionTokens: estimate})
		}
		s.tokens = max(estimate, actual)
		for _, call := range d.Calls {
			if err := s.add(call, ollama); err != nil {
				return err
			}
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
	err := s.read(body, true, emit)
	return finishMetrics(start, s.tokens), err
}

func chatRequest(ctx context.Context, url, model, key string, ollama bool, messages []map[string]any, team *Team) (*http.Response, error) {
	payload := map[string]any{"model": model, "messages": messages, "stream": true}
	if !ollama {
		payload["stream_options"] = map[string]any{"include_usage": true}
	}
	var tools []map[string]any
	for _, spec := range team.Tools() {
		tools = append(tools, map[string]any{"type": "function", "function": spec})
	}
	if len(tools) > 0 {
		payload["tools"] = tools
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
	return http.DefaultClient.Do(req)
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
	var messages []map[string]any
	meter := usageMeter{tools: counter(0)}
	promptBytes := 0
	tokens := 0
	maxRounds := 4
	if req.Team != nil && req.Team.CanTerminal {
		maxRounds = 12
	}
	var progress []string
	for round := 0; round < maxRounds; round++ {
		if len(messages) == 0 {
			parts := splitPrompt(req, "")
			system := joinPrompt("Only use available tools. If none, answer directly.", parts.rules)
			parts.rules = ""
			user := parts.render(req)
			promptBytes = len(system) + len(user)
			messages = []map[string]any{{"role": "system", "content": system}, chatInput(req, ollama, user)}
		}
		meter.bytes += promptBytes
		res, err := chatRequest(ctx, url, id, key, ollama, messages, req.Team)
		if err != nil {
			// A response timeout is ambiguous: the server may already have
			// accepted this POST. A failed dial is safe before any first turn.
			var op *net.OpError
			notSent := errors.As(err, &op) && op.Op == "dial"
			return meter.finish(finishMetrics(start, tokens)), chatFailure(err, round, notSent)
		}
		if res.StatusCode >= 300 {
			raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
			res.Body.Close()
			problem := httpFailure(res.StatusCode, raw, res.Header.Get("Retry-After"))
			if f := Diagnose(problem); round == 0 && req.Team != nil && (res.StatusCode == 400 || res.StatusCode == 422) &&
				f.Issue == "unknown" && f.RetryAfter == 0 && unsupportedTools(raw) {
				req.Team = nil
				messages = nil
				emit(Chunk{Stage: "此模型不支持工具，正在直接回答…"})
				continue
			}
			return meter.finish(finishMetrics(start, tokens)), chatFailure(problem, round, true)
		}
		var stream chatStream
		err = stream.read(res.Body, ollama, emit)
		res.Body.Close()
		tokens += stream.tokens
		meter.add(stream.counts)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil || len(stream.calls) == 0 {
			return meter.finish(finishMetrics(start, tokens)), chatFailure(err, round, false)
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
		for i, c := range stream.calls {
			if err := ctx.Err(); err != nil {
				return meter.finish(finishMetrics(start, tokens)), err
			}
			emit(Chunk{Stage: "正在联系同伴…"})
			increment(&meter.tools)
			receipt, callErr := req.Team.Invoke(c.name, []byte(c.args))
			if callErr != nil {
				receipt = callErr.Error()
			} else if c.name == "tomo_delegate" || c.name == "tomo_ask_user" || c.name == "tomo_handoff" || c.name == "tomo_retry" || c.name == "tomo_verify" {
				yield = true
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
		}
		if yield {
			return meter.finish(finishMetrics(start, tokens)), nil
		}
		messages = append(messages, map[string]any{"role": "assistant", "content": stream.text.String(), "tool_calls": calls})
		messages = append(messages, replies...)
	}
	return meter.finish(finishMetrics(start, tokens)), errors.New("模型连续调用工具，已达到本轮上限")
}
