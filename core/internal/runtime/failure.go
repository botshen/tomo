package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Failure separates what went wrong from whether replay is safe. Only the
// adapter that knows where a turn failed can assert that no work started.
type Failure struct {
	Issue      string
	BeforeWork bool
	AfterTools bool
	RetryAfter time.Duration
}

type providerError struct {
	Failure
	cause error
}

func (p *providerError) Error() string { return p.cause.Error() }
func (p *providerError) Unwrap() error { return p.cause }

// Keep the underlying cause for errors.Is, but expose only a useful
// category for provider diagnostics that may contain URLs or credentials.
func providerFailure(err error) error {
	f := Diagnose(err)
	switch f.Issue {
	case "unknown":
		// Adapter text is not a Tomo validation message. The owner can
		// inspect it, but it must never become a peer's answer.
		f.Issue = "provider"
	case "auth":
		if !strings.HasPrefix(err.Error(), "Codex 登录验证失败") && !strings.HasPrefix(err.Error(), "Antigravity 尚未登录") {
			err = &publicProblem{err, IssueText(f.Issue)}
		}
	case "permission", "model", "catalog", "capacity", "balance", "transport", "timeout":
		err = &publicProblem{err, IssueText(f.Issue)}
	}
	return &providerError{f, err}
}

type publicProblem struct {
	error
	text string
}

func (p *publicProblem) Error() string { return p.text }
func (p *publicProblem) Unwrap() error { return p.error }

// SetupError marks failures before prompt submission (or explicit rejection
// of the first request). A timeout by itself is never proof of that.
func SetupError(err error) error {
	if err == nil {
		return nil
	}
	f := Diagnose(err)
	f.BeforeWork = true
	return &providerError{f, err}
}

func chatFailure(err error, round int, rejected bool) error {
	if err == nil {
		return nil
	}
	f := Diagnose(err)
	f.BeforeWork = round == 0 && rejected
	f.AfterTools = round > 0
	return &providerError{f, err}
}

func Diagnose(err error) Failure {
	if err == nil {
		return Failure{}
	}
	var p *providerError
	if errors.As(err, &p) {
		return p.Failure
	}
	return Failure{Issue: classifyError(err)}
}

// Legacy CLI messages and stored conversations have no structured status.
// Don't interpret digits in model names, ports or request IDs as HTTP codes.
var httpCode = regexp.MustCompile(`(?i)(?:^|\b(?:http(?:/\d(?:\.\d)?)?|api|status(?: code)?|response)\b[\s:=]*)([45]\d\d)\b`)

func classifyError(err error) string {
	text := strings.ToLower(err.Error())
	if m := httpCode.FindStringSubmatch(text); len(m) != 0 {
		code, _ := strconv.Atoi(m[1])
		return httpIssue(code, text)
	}
	var n net.Error
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "transport"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &n) && n.Timeout():
		return "timeout"
	default:
		return textIssue(text)
	}
}

func textIssue(text string) string {
	has := func(patterns ...string) bool {
		for _, p := range patterns {
			if strings.Contains(text, p) {
				return true
			}
		}
		return false
	}
	switch {
	case has("未找到本地", "executable file not found", "executable is unavailable", "not installed", "acp program not registered"):
		return "missing"
	case has("未登录", "登录已", "登录验证失败", "登录失效", "登录或凭据失效", "请先在本地登录", "未配置 openai 兼容 api key", "not logged in", "login required", "authentication", "unauthorized", "invalid api key", "invalid_api_key", "incorrect api key", "token expired", "expired token", "invalid_grant"):
		return "auth"
	case has("权限", "未授权", "拒绝", "permission", "denied", "forbidden", "not allowed", "read-only", "sandbox", "content_filter", "insufficient_scope"):
		return "permission"
	case has("余额不足", "额度不足", "insufficient_quota", "insufficient quota", "insufficient_balance", "insufficient balance", "pre_consume_token_quota_failed", "arrearage"):
		return "balance"
	case has("额度", "限流", "quota", "rate limit", "rate_limit", "too many requests", "usage limit", "resource_exhausted"):
		return "capacity"
	case has("30 分钟上限", "context length", "context_length", "context window", "上下文长度", "模型连续调用工具"):
		return "limit"
	case has("模型列表暂不可用", "model catalog unavailable", "failed to fetch models", "failed to load models", "failed to fetch availablemodels"):
		return "catalog"
	case has("unknown model", "model_not_found", "model not found", "unsupported model", "invalid model id", "invalid_model", "模型不存在", "模型不可用") ||
		has("model ", "model '", "model \"") && has(" not found", "does not exist", "is not supported", "is not available"):
		return "model"
	case has("没有新输出", "超时", "deadline exceeded", "timeout", "timed out"):
		return "timeout"
	case text == "eof" || has(": eof", "unexpected eof", "connection reset", "broken pipe", "temporarily unavailable", "connection refused", "service unavailable", "bad gateway", "network is unreachable", "no such host", "连接中断", "连接断开", "断开连接", "进程已退出", "acp 进程未就绪", "codex app-server 未就绪"):
		return "transport"
	case has("没有返回可用", "empty response"):
		return "empty"
	default:
		return "unknown"
	}
}

func httpIssue(code int, text string) string {
	// An exhausted account balance is reported as 402, 403 (new-api, one-api)
	// or 429 (OpenAI insufficient_quota). It depends on the model's price, so
	// a free model on the same account can still work and retrying cannot.
	body := textIssue(strings.ToLower(text))
	if body == "balance" && (code == http.StatusPaymentRequired || code == http.StatusForbidden || code == http.StatusTooManyRequests) {
		return "balance"
	}
	switch code {
	case http.StatusUnauthorized:
		return "auth"
	case http.StatusForbidden:
		if body == "capacity" {
			return "capacity"
		}
		return "permission"
	case http.StatusPaymentRequired:
		return "balance"
	case http.StatusTooManyRequests:
		return "capacity"
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return "timeout"
	}
	issue := textIssue(text)
	if issue == "auth" || issue == "permission" || issue == "capacity" || issue == "balance" || issue == "model" || issue == "limit" {
		return issue
	}
	switch code {
	case 500, 502, 503:
		return "transport"
	case 400, 404, 422:
		if issue == "catalog" {
			return issue
		}
	}
	return "unknown"
}

func retryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseUint(strings.TrimSpace(value), 10, 63); err == nil {
		return time.Duration(min(seconds, 86400)) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, date.Sub(now))
	}
	return 0
}

// Keep untrusted HTTP bodies (which can echo input or credentials) out of
// persisted messages, task cards, traces and other members' context.
func httpFailure(status int, body []byte, retry string) error {
	issue := httpIssue(status, strings.ToLower(string(body)))
	f := Failure{Issue: issue, RetryAfter: retryAfter(retry, time.Now())}
	return &providerError{f, fmt.Errorf("API %d · %s", status, IssueText(issue))}
}

// IssueText is safe to share with a peer. Never use a provider error as a
// substitute for a member's answer.
func IssueText(issue string) string {
	switch issue {
	case "auth":
		return "登录或凭据失效，请检查登录状态或 API 密钥"
	case "permission":
		return "当前权限未允许该操作"
	case "capacity":
		return "已限流或额度不足，请稍后检查服务额度"
	case "balance":
		return "账户余额不足以调用该模型，可换用免费模型或充值后重试"
	case "catalog":
		return "模型列表暂不可用"
	case "model":
		return "模型不可用，请检查成员的模型配置"
	case "missing":
		return "本地引擎未安装或配置已变更"
	case "timeout":
		return "请求超时"
	case "transport":
		return "连接中断或服务暂不可用"
	case "empty":
		return "模型没有返回可用的回复"
	case "limit":
		return "已达到本轮上限"
	case "evidence":
		return "复核未通过"
	case "interrupted":
		return "执行中断"
	default:
		return "未能完成请求"
	}
}
