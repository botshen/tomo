package runtime

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

var (
	chatTurnTokenBudget     = 350_000
	chatContextCompactChars = 120_000
	chatKeepRecentToolMsgs  = 6
	chatDoomErrorLimit      = 3
	chatDoomRepeatLimit     = 5
)

// repairToolCallArgs normalizes harmless parameter drift from OpenAI-compatible
// models (such as file_path/start_line/pattern aliases or stringified integers)
// without stripping security-relevant or unknown command fields.
func repairToolCallArgs(name string, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "```") {
		if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
			trimmed = strings.TrimSpace(trimmed[idx+1:])
			trimmed = strings.TrimSpace(strings.TrimSuffix(trimmed, "```"))
		}
	}
	if name != "tomo_files" || trimmed == "" {
		return trimmed
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(trimmed), &m); err != nil || m == nil {
		return trimmed
	}
	changed := false
	moveAlias := func(dst string, aliases ...string) {
		for _, alias := range aliases {
			v, ok := m[alias]
			if !ok {
				continue
			}
			if _, hasDst := m[dst]; !hasDst {
				m[dst] = v
			}
			delete(m, alias)
			changed = true
		}
	}
	moveAlias("path", "file_path", "filepath", "file", "dir", "directory", "target")
	moveAlias("line", "start_line", "from_line", "offset")
	moveAlias("query", "pattern", "keyword", "text", "q")

	// Drop benign pagination/range hints that models often hallucinate for
	// file-reading tools so strict JSON decoders don't reject the whole call.
	for _, benign := range []string{"end_line", "to_line", "limit", "max_lines", "max_results", "num_lines", "count", "recursive"} {
		if _, ok := m[benign]; ok {
			delete(m, benign)
			changed = true
		}
	}

	// Default empty path to "." for directory/search operations.
	action, _ := m["action"].(string)
	if (action == "list" || action == "search") && strings.TrimSpace(fmt.Sprint(m["path"])) == "" || m["path"] == nil && (action == "list" || action == "search") {
		m["path"] = "."
		changed = true
	}

	// Coerce stringified or negative-zero line numbers into clean integers.
	if rawLine, ok := m["line"]; ok {
		switch v := rawLine.(type) {
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
				m["line"] = n
				changed = true
			}
		case float64:
			if v >= 0 && v == float64(int(v)) {
				m["line"] = int(v)
				changed = true
			}
		}
	}

	if !changed {
		return trimmed
	}
	repaired, err := json.Marshal(m)
	if err != nil {
		return trimmed
	}
	return string(repaired)
}

// prepareChatMessages implements a deterministic pre-step context compaction
// pass: it preserves the system prompt, initial user prompt, and the most
// recent tool outputs verbatim, and only folds older oversized tool outputs
// once the total conversation crosses chatContextCompactChars.
func prepareChatMessages(messages []map[string]any, keepRecentTools, maxChars int) ([]map[string]any, bool) {
	if maxChars <= 0 || len(messages) <= 2 {
		return messages, false
	}
	total := 0
	var toolIdx []int
	for i, msg := range messages {
		if s, ok := msg["content"].(string); ok {
			total += len(s)
		}
		if msg["role"] == "tool" {
			toolIdx = append(toolIdx, i)
		}
	}
	if total <= maxChars || len(toolIdx) <= keepRecentTools {
		return messages, false
	}
	foldBefore := len(toolIdx) - keepRecentTools
	out := make([]map[string]any, len(messages))
	copy(out, messages)
	compacted := false
	for _, idx := range toolIdx[:foldBefore] {
		s, ok := out[idx]["content"].(string)
		if !ok {
			continue
		}
		runes := []rune(s)
		if len(runes) <= 1200 {
			continue
		}
		cloned := make(map[string]any, len(out[idx]))
		for k, v := range out[idx] {
			cloned[k] = v
		}
		cloned["content"] = string(runes[:360]) + fmt.Sprintf("\n…[已折叠较早工具输出，原长 %d 字符；如需复查请按路径与行号定向读取]", len(runes))
		out[idx] = cloned
		total -= len(s) - len(cloned["content"].(string))
		compacted = true
		if total <= maxChars {
			break
		}
	}
	return out, compacted
}

// chatLoopGuard combines multi-dimensional stopWhen signals (soft round cap,
// per-turn token budget, and doom-loop detection for repeated or all-failing
// tool rounds) so every exit path converges into a graceful wrap-up answer.
type chatLoopGuard struct {
	maxRounds    int
	tokenBudget  int
	errorStreak  int
	repeatStreak int
	lastSig      string
	warnedBudget bool
}

func newChatLoopGuard(maxRounds int) *chatLoopGuard {
	return &chatLoopGuard{
		maxRounds:   maxRounds,
		tokenBudget: chatTurnTokenBudget,
	}
}

func roundCallSignature(calls []chatCall) string {
	parts := make([]string, len(calls))
	for i, c := range calls {
		parts[i] = c.name + ":" + strings.TrimSpace(c.args)
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}

func (g *chatLoopGuard) recordRound(calls []chatCall, allFailed bool) {
	if allFailed && len(calls) > 0 {
		g.errorStreak++
	} else {
		g.errorStreak = 0
	}
	sig := roundCallSignature(calls)
	if sig != "" && sig == g.lastSig {
		g.repeatStreak++
	} else {
		g.lastSig = sig
		g.repeatStreak = 1
	}
}

func (g *chatLoopGuard) totalTokens(meter *usageMeter, estTokens int) int {
	total := 0
	if meter.counts.Input != nil {
		total += *meter.counts.Input
	}
	if meter.counts.Output != nil {
		total += *meter.counts.Output
	}
	if total == 0 {
		total = estTokens
	}
	return total
}

// stopReason returns a user-facing stage message and wrap-up reason when any
// stopWhen condition triggers before the next tool round.
func (g *chatLoopGuard) stopReason(round int, meter *usageMeter, estTokens int) (stage, prompt string, stop bool) {
	if chatDoomErrorLimit > 0 && g.errorStreak >= chatDoomErrorLimit {
		return "工具连续调用失败，正在整理已有结论…",
			"工具已连续多轮调用失败。请停止调用工具，直接基于目前已经读取到的代码、diff 与已知信息给出明确结论，并简要说明未核实部分。", true
	}
	if chatDoomRepeatLimit > 0 && g.repeatStreak >= chatDoomRepeatLimit {
		return "检测到重复调用同一工具，正在整理最终结论…",
			"检测到连续重复调用相同工具参数。请停止调用工具，直接基于已经读取到的信息给出完整、明确的最终结论。", true
	}
	if g.tokenBudget > 0 && g.totalTokens(meter, estTokens) >= g.tokenBudget {
		return "本轮 Token 预算已达上限，正在整理最终结论…",
			"本轮上下文与 Token 预算已达上限。请停止调用工具，直接基于目前已经读取到的代码、diff 与工具结果给出完整、明确的最终结论。", true
	}
	if round+1 >= g.maxRounds {
		return "工具调用已达上限，正在整理最终结论…",
			"工具调用已达本轮上限。请不要再调用任何工具，直接基于目前已经读取到的代码、diff 与工具结果，给出完整、明确的最终结论（如有未核实完的部分请简短说明）。", true
	}
	return "", "", false
}

// budgetHint returns a soft convergence hint for the final rounds or when
// cumulative token usage crosses 80% of the turn budget.
func (g *chatLoopGuard) budgetHint(round int, meter *usageMeter, estTokens int) string {
	if g.maxRounds < 6 {
		return ""
	}
	remaining := g.maxRounds - 1 - round
	if remaining == 2 {
		return "\n\n[系统提示：剩余 2 轮工具调用额度，请聚焦关键处并准备收敛最终结论。]"
	}
	if remaining == 1 {
		return "\n\n[系统提示：这是最后一轮工具调用额度，下一轮将禁用工具，请准备直接给出最终结论。]"
	}
	if g.tokenBudget > 0 && !g.warnedBudget && g.totalTokens(meter, estTokens)*5 >= g.tokenBudget*4 {
		g.warnedBudget = true
		return "\n\n[系统提示：本轮 Token 消耗已超过 80% 预算，请尽快收敛排查并输出最终结论。]"
	}
	return ""
}
