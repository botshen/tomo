package room

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
)

const maxEvents = 64

// This is a bounded, user-visible history of state changes. Only explicit
// public checkpoints and summaries enter it. Stream tokens are not an audit log.
func milestone(r *model.Run, kind, detail string) {
	detail = truncateRunes(strings.Join(strings.Fields(detail), " "), 240)
	if last := len(r.Events) - 1; last >= 0 {
		prev := r.Events[last]
		if prev.Kind == kind && prev.Step == r.Step && prev.Detail == detail && prev.Alias == r.Alias {
			return
		}
	}
	now := time.Now()
	r.Events = append(r.Events, model.Activity{Kind: kind, Step: r.Step, Alias: r.Alias, Detail: detail, At: now})
	if len(r.Events) > maxEvents {
		r.Events = slices.Delete(r.Events, 0, len(r.Events)-maxEvents)
	}
	r.ActivitySeq++
	r.ActivityAt = &now
	r.Activity = kind
}

// refreshLocked also runs for counters, changes to the queue and wait
// relations. Do not overwrite a more specific event on those refreshes.
func trackStatus(e *execution) {
	r := e.run
	status := r.Status
	if !status.Terminal() && status != model.RunStopping && r.ApprovalCount > 0 {
		status = model.RunApproval
	}
	if e.reported == status && e.reportedStep == r.Step {
		return
	}
	e.reported, e.reportedStep = status, r.Step
	detail := ""
	switch status {
	case model.RunError, model.RunInterrupted:
		if r.Issue == "" {
			r.Issue = diagnosis(r.Error)
		}
		detail = r.Issue
	case model.RunBlocked:
		detail = r.PeerLabel
	case model.RunChildren:
		if e.pendingJobs() > 0 {
			detail = "terminal"
		}
	case model.RunInput:
		detail = r.Question
	}
	milestone(r, string(status), detail)
}

func diagnosis(reason string) string {
	text := strings.ToLower(reason)
	includes := func(patterns ...string) bool {
		return slices.ContainsFunc(patterns, func(p string) bool { return strings.Contains(text, p) })
	}
	switch {
	case includes("权限", "未授权", "拒绝", "permission", "denied", "forbidden", "not allowed", "403", "read-only", "sandbox"):
		return "permission"
	case includes("未登录", "登录已", "401", "authenticat", "unauthorized", "invalid api key"):
		return "auth"
	case includes("额度", "quota", "rate limit", "429", "usage limit"):
		return "capacity"
	case includes("30 分钟上限", "context length", "context window", "上下文长度"):
		return "limit"
	case includes("没有新输出", "超时", "deadline exceeded", "timeout", "timed out"):
		return "timeout"
	case includes("connection reset", "broken pipe", "unexpected eof", "temporarily unavailable", "connection refused", "service unavailable", "连接断开", "断开连接", "502", "503", "504"):
		return "transport"
	case includes("未找到本地", "executable file not found", "not installed"):
		return "missing"
	case includes("没有返回可用", "empty response"):
		return "empty"
	default:
		return "unknown"
	}
}

func saveProgress(e *execution, raw json.RawMessage) (any, error) {
	var in struct {
		Summary string `json:"summary"`
		Next    string `json:"next"`
	}
	if err := decodeArgs(raw, &in); err != nil {
		return nil, err
	}
	in.Summary, in.Next = strings.TrimSpace(in.Summary), strings.TrimSpace(in.Next)
	if in.Summary == "" || utf8.RuneCountInString(in.Summary) > 1200 || utf8.RuneCountInString(in.Next) > 800 {
		return nil, ErrInvalid
	}
	r := e.run
	r.Progress = truncateRunes(strings.Join(strings.Fields(in.Summary), " "), 140)
	r.Checkpoint = &model.Checkpoint{Summary: in.Summary, Next: in.Next, At: time.Now(), Step: r.Step}
	milestone(r, "checkpoint", in.Summary)
	return map[string]any{"saved": true, "step": r.Step, "run_id": r.ID}, nil
}

// A heartbeat is separate from an event. Coalesce writes and sidebar updates;
// keep raw engine stage strings and private reasoning out of the task feed.
func (s *Service) pulseLocked(e *execution, kind string) {
	r := e.run
	if r.Activity == kind && r.ActivityAt != nil && time.Since(*r.ActivityAt) < 10*time.Second {
		return
	}
	now := time.Now()
	r.ActivityAt = &now
	r.Activity = kind
	s.refreshLocked(e, "")
}

func (s *Service) recoveryContextLocked(r *model.Run) string {
	var b strings.Builder
	if c := r.Checkpoint; c != nil {
		fmt.Fprintf(&b, "\n最近公开进度：%s", c.Summary)
		if c.Next != "" {
			fmt.Fprintf(&b, "\n未完成：%s", c.Next)
		}
	}
	// A live continuation already includes the last public output in its prompt.
	if m := s.messageLocked(r.RoomID, r.MessageID); r.Status.Terminal() && m != nil && m.AuthorKind == "bot" {
		if text := strings.TrimSpace(m.Content); text != "" && text != r.Result {
			fmt.Fprintf(&b, "\n此前尚未完成的公开回复（仅作参考）：%s", truncateRunes(text, 2400))
		}
	}
	if len(r.Children) > 0 {
		b.WriteString("\n已派出的工作，完成项不要重做：" + truncateRunes(s.resultsLocked(r.Children), 8000))
	}
	b.WriteString(jobResults(r.Jobs))
	if r.ExternalAction {
		b.WriteString("\n之前的引擎已报告工具操作，结果可能不完整。先核对现场，不得重复执行。")
	}
	if r.Status.Terminal() {
		s.writeUpdatesLocked(&b, r)
	}
	return b.String()
}

// Delivery is per run. With @all another member may still be queued.
func (s *Service) deliveredUpdateLocked(r *model.Run, id string) *model.Message {
	if r == nil || id == "" || !slices.Contains(r.CorrectionIDs, id) {
		return nil
	}
	m := s.messageLocked(r.RoomID, id)
	if m == nil || m.AuthorKind != "user" {
		return nil
	}
	state := m.Delivery
	if len(m.Deliveries) > 0 {
		state = m.Deliveries[r.ID]
	}
	switch state {
	case "delivered", "steered", "restarted":
		return m
	default:
		return nil
	}
}

// Allocate the existing 24k prompt allowance across updates. Preserve every
// update verbatim when they fit. In an overflow preserve both ends, including
// trailing constraints, and give the worker a scoped way to read the rest.
func noteTexts(notes []model.Message) []string {
	out := make([]string, len(notes))
	left := maxPrompt
	indices := make([]int, len(notes))
	for i := range indices {
		indices[i] = i
	}
	slices.SortStableFunc(indices, func(i, j int) int {
		return utf8.RuneCountInString(notes[i].Content) - utf8.RuneCountInString(notes[j].Content)
	})
	for n, i := range indices {
		note := notes[i]
		text := note.Content
		if text == "" && len(note.Attachments) > 0 {
			text = fmt.Sprintf("请查看本次补充的 %d 个附件。", len(note.Attachments))
		}
		share := left / (len(notes) - n)
		size := utf8.RuneCountInString(text)
		if size <= share {
			out[i] = text
			left -= size
			continue
		}
		rs := []rune(text)
		omission := "\n[…中间内容已省略…]\n"
		if note.AuthorKind == "user" {
			omission = fmt.Sprintf("\n[补充过长，继续前先用 tomo_tasks(action=update, message_id=%q) 读取全文]\n", note.ID)
		}
		part := max(0, share-utf8.RuneCountInString(omission)) / 2
		out[i] = string(rs[:part]) + omission + string(rs[len(rs)-part:])
		left -= share
	}
	return out
}

func (s *Service) writeUpdatesLocked(b *strings.Builder, r *model.Run) []string {
	var notes []model.Message
	var ids []string
	for _, id := range r.CorrectionIDs {
		if note := s.deliveredUpdateLocked(r, id); note != nil {
			notes = append(notes, *note)
			ids = append(ids, id)
		}
	}
	for i, text := range noteTexts(notes) {
		fmt.Fprintf(b, "\n[source %s] 用户补充：%s", ids[i], text)
	}
	return ids
}
