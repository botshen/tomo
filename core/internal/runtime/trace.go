package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptrace"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"tomo.dev/core/internal/model"
)

var (
	secretBearerRe = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)
	secretKeyRe    = regexp.MustCompile(`\b(?:sk|pk|ghp|gho|glpat|xoxb|xoxp|AIza|tomo-bridge)-[A-Za-z0-9_-]{8,}`)
	secretAssignRe = regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:API_KEY|ACCESS_TOKEN|SECRET|PASSWORD|PASSWD|AUTH_TOKEN|PRIVATE_KEY))\s*=\s*([^\s'"]+)`)
	secretURLRe    = regexp.MustCompile(`(https?://)([^/\s:@]+:[^/\s@]+)@`)
)

// redactTraceText strips credential-like tokens and bounds lines/characters so
// expandable tool details stay compact and never leak keys into persisted traces.
func redactTraceText(s string, maxChars, maxLines int, fromTail bool) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = secretBearerRe.ReplaceAllString(s, "Bearer ***")
	s = secretKeyRe.ReplaceAllString(s, "***")
	s = secretAssignRe.ReplaceAllString(s, "$1=***")
	s = secretURLRe.ReplaceAllString(s, "${1}***@")
	lines := strings.Split(s, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return ""
	}
	truncatedLines := 0
	if maxLines > 0 && len(lines) > maxLines {
		truncatedLines = len(lines) - maxLines
		if fromTail {
			lines = lines[len(lines)-maxLines:]
		} else {
			lines = lines[:maxLines]
		}
	}
	joined := strings.Join(lines, "\n")
	runes := []rune(joined)
	if maxChars > 0 && len(runes) > maxChars {
		if fromTail {
			runes = runes[len(runes)-maxChars:]
			joined = "…\n" + strings.TrimLeft(string(runes), "\n")
		} else {
			joined = strings.TrimRight(string(runes[:maxChars]), "\n") + "\n…"
		}
	} else if truncatedLines > 0 {
		if fromTail {
			joined = fmt.Sprintf("… (%d lines above)\n%s", truncatedLines, joined)
		} else {
			joined = fmt.Sprintf("%s\n… (+%d more lines)", joined, truncatedLines)
		}
	}
	return joined
}

func splitCleanLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// computeDiffPreview computes accurate added/removed line counts using a real
// line-level LCS diff (after fast prefix/suffix trimming) and emits compact
// unified hunks with 1 line of context around each actual change.
func computeDiffPreview(oldText, newText string) (added, removed int, preview string) {
	oldLines := splitCleanLines(oldText)
	newLines := splitCleanLines(newText)
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	oldEnd, newEnd := len(oldLines), len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}
	rem := oldLines[prefix:oldEnd]
	add := newLines[prefix:newEnd]
	if len(rem) == 0 && len(add) == 0 {
		return 0, 0, ""
	}
	type diffOp struct {
		kind byte // ' ', '-', '+'
		text string
	}
	var ops []diffOp
	// Exact LCS when the changed middle window is bounded (covers up to 500x500 lines).
	if len(rem)*len(add) <= 250_000 {
		m, n := len(rem), len(add)
		dp := make([]int, (m+1)*(n+1))
		cols := n + 1
		for i := m - 1; i >= 0; i-- {
			for j := n - 1; j >= 0; j-- {
				if rem[i] == add[j] {
					dp[i*cols+j] = dp[(i+1)*cols+(j+1)] + 1
				} else if dp[(i+1)*cols+j] >= dp[i*cols+(j+1)] {
					dp[i*cols+j] = dp[(i+1)*cols+j]
				} else {
					dp[i*cols+j] = dp[i*cols+(j+1)]
				}
			}
		}
		i, j := 0, 0
		for i < m && j < n {
			if rem[i] == add[j] {
				ops = append(ops, diffOp{' ', rem[i]})
				i++
				j++
			} else if dp[(i+1)*cols+j] >= dp[i*cols+(j+1)] {
				ops = append(ops, diffOp{'-', rem[i]})
				removed++
				i++
			} else {
				ops = append(ops, diffOp{'+', add[j]})
				added++
				j++
			}
		}
		for ; i < m; i++ {
			ops = append(ops, diffOp{'-', rem[i]})
			removed++
		}
		for ; j < n; j++ {
			ops = append(ops, diffOp{'+', add[j]})
			added++
		}
	} else {
		removed, added = len(rem), len(add)
		for _, l := range rem {
			ops = append(ops, diffOp{'-', l})
		}
		for _, l := range add {
			ops = append(ops, diffOp{'+', l})
		}
	}
	if added == 0 && removed == 0 {
		return 0, 0, ""
	}
	// Mark which ops to keep: every changed line plus 1 context line on each side.
	keep := make([]bool, len(ops))
	for idx, op := range ops {
		if op.kind == ' ' {
			continue
		}
		keep[idx] = true
		if idx > 0 {
			keep[idx-1] = true
		}
		if idx+1 < len(ops) {
			keep[idx+1] = true
		}
	}
	var out []string
	if prefix > 0 {
		out = append(out, "  "+oldLines[prefix-1])
	}
	skipped := false
	for idx, op := range ops {
		if !keep[idx] {
			skipped = true
			continue
		}
		if skipped && len(out) > 0 {
			out = append(out, "@@ … @@")
			skipped = false
		}
		switch op.kind {
		case '-':
			out = append(out, "- "+op.text)
		case '+':
			out = append(out, "+ "+op.text)
		default:
			out = append(out, "  "+op.text)
		}
	}
	if oldEnd < len(oldLines) {
		out = append(out, "  "+oldLines[oldEnd])
	}
	return added, removed, redactTraceText(strings.Join(out, "\n"), 1600, 28, false)
}

func parseUnifiedDiffStats(diff string) (added, removed int, preview string) {
	if strings.TrimSpace(diff) == "" {
		return 0, 0, ""
	}
	for _, line := range splitCleanLines(diff) {
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed, redactTraceText(diff, 1200, 26, false)
}

func normalizePlanStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "completed", "done", "finished":
		return "completed"
	case "in_progress", "inprogress", "running", "active":
		return "in_progress"
	default:
		return "pending"
	}
}

func isCommandToolName(name string) bool {
	n := strings.ToLower(strings.TrimPrefix(name, "mcp__tomo__"))
	switch n {
	case "execute", "bash", "shell", "tomo_terminal", "run", "commandexecution":
		return true
	}
	return false
}

func isEditToolName(name string) bool {
	n := strings.ToLower(strings.TrimPrefix(name, "mcp__tomo__"))
	switch n {
	case "edit", "write", "patch", "replace", "write_file", "edit_file", "multiedit", "filechange":
		return true
	}
	return false
}

func extractToolOutputText(raw []byte) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return ""
	}
	// JSON string
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
	}
	// Pi / MCP object: {"content":[{"type":"text","text":"..."}]} or {"output":"..."}
	if strings.HasPrefix(trimmed, "{") {
		var obj struct {
			Output  string `json:"output"`
			Stdout  string `json:"stdout"`
			Stderr  string `json:"stderr"`
			Error   string `json:"error"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &obj) == nil {
			var parts []string
			for _, c := range obj.Content {
				if strings.TrimSpace(c.Text) != "" {
					parts = append(parts, c.Text)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "\n")
			}
			for _, s := range []string{obj.Output, obj.Stdout, obj.Stderr, obj.Error} {
				if strings.TrimSpace(s) != "" {
					parts = append(parts, s)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "\n")
			}
		}
	}
	// Claude tool_result content array: [{"type":"text","text":"..."}]
	if strings.HasPrefix(trimmed, "[") {
		var arr []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &arr) == nil {
			var parts []string
			for _, c := range arr {
				if strings.TrimSpace(c.Text) != "" {
					parts = append(parts, c.Text)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "\n")
			}
		}
	}
	return trimmed
}

type RequestEvent struct {
	Phase, Gateway, Model string
	Round, Status         int
}

var safeName = regexp.MustCompile(`^[a-zA-Z0-9_./:-]{1,96}$`)

func traceName(s string) string {
	if !safeName.MatchString(s) || strings.Contains(s, "://") || strings.Contains(strings.ToLower(s), "token") || strings.HasPrefix(s, "sk-") {
		return ""
	}
	return s
}
func gatewayHost(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	h := u.Hostname()
	if net.ParseIP(h) != nil || strings.Contains(h, ":") {
		return "custom"
	}
	return traceName(h)
}
func traceHTTP(ctx context.Context, emit func(Chunk), endpoint, id string, round int) context.Context {
	emit(Chunk{Request: &RequestEvent{Phase: "connect", Gateway: gatewayHost(endpoint), Model: traceName(id), Round: round}})
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) {
		if i.Err == nil {
			emit(Chunk{Request: &RequestEvent{Phase: "sent", Round: round}})
		}
	}})
}

// Provider call IDs are opaque and may include arbitrary text.
func toolEvent(id, name, state string) *model.ToolRecord {
	record := &model.ToolRecord{Name: traceName(name), State: state}
	if id != "" {
		record.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(id)))[:16]
	}
	return record
}
func (c *Chunk) toolInput(raw json.RawMessage) {
	var args struct {
		Path               string `json:"path"`
		FilePath           string `json:"filePath"`
		File_Path          string `json:"file_path"`
		TargetFile         string `json:"TargetFile"`
		Action             string `json:"action"`
		Command            string `json:"command"`
		CommandLine        string `json:"commandLine"`
		Cmd                string `json:"cmd"`
		Text               string `json:"text"`
		OldText            string `json:"oldText"`
		NewText            string `json:"newText"`
		OldString          string `json:"old_string"`
		NewString          string `json:"new_string"`
		OldStr             string `json:"oldString"`
		NewStr             string `json:"newString"`
		TargetContent      string `json:"TargetContent"`
		ReplacementContent string `json:"ReplacementContent"`
		Content            string `json:"content"`
		CodeContent        string `json:"CodeContent"`
		Diff               string `json:"diff"`
		Pattern            string `json:"pattern"`
		Query              string `json:"query"`
		Glob               string `json:"glob"`
		Offset             int    `json:"offset"`
		Limit              int    `json:"limit"`
		StartLine          int    `json:"start_line"`
		EndLine            int    `json:"end_line"`
		Edits              []struct {
			OldText   string `json:"oldText"`
			NewText   string `json:"newText"`
			OldString string `json:"old_string"`
			NewString string `json:"new_string"`
			Target    string `json:"Target"`
			Replace   string `json:"Replacement"`
		} `json:"edits"`
		ReplacementChunks []struct {
			TargetContent      string `json:"TargetContent"`
			ReplacementContent string `json:"ReplacementContent"`
		} `json:"ReplacementChunks"`
		Todos []struct {
			Content string `json:"content"`
			Step    string `json:"step"`
			Label   string `json:"label"`
			Status  string `json:"status"`
		} `json:"todos"`
		Plan []struct {
			Step   string `json:"step"`
			Label  string `json:"label"`
			Status string `json:"status"`
		} `json:"plan"`
	}
	if json.Unmarshal(raw, &args) != nil {
		return
	}
	if a := traceName(args.Action); a != "" {
		c.Tool.Target = a
	}
	rawCmd := ""
	for _, cmd := range []string{args.Command, args.CommandLine, args.Cmd, args.Text} {
		if strings.TrimSpace(cmd) != "" && rawCmd == "" {
			rawCmd = cmd
		}
		if name := commandLabel(cmd); name != "" {
			c.Tool.Target = name
			break
		}
	}
	rawPath := ""
	for _, p := range []string{args.Path, args.FilePath, args.File_Path, args.TargetFile} {
		if p == "" {
			continue
		}
		rawPath = p
		name := traceName(filepath.Base(p))
		if name != "" && !strings.HasPrefix(name, ".") {
			c.Tool.Target = strings.TrimSpace(c.Tool.Target + " " + name)
		}
		break
	}
	// Structured plan/todo updates
	if len(args.Todos) > 0 || len(args.Plan) > 0 {
		var steps []model.PlanStep
		for _, td := range args.Todos {
			lbl := strings.TrimSpace(td.Content)
			if lbl == "" {
				lbl = strings.TrimSpace(td.Step)
			}
			if lbl == "" {
				lbl = strings.TrimSpace(td.Label)
			}
			if lbl != "" {
				steps = append(steps, model.PlanStep{Label: redactTraceText(lbl, 160, 1, false), Status: normalizePlanStatus(td.Status)})
			}
		}
		for _, ps := range args.Plan {
			lbl := strings.TrimSpace(ps.Step)
			if lbl == "" {
				lbl = strings.TrimSpace(ps.Label)
			}
			if lbl != "" {
				steps = append(steps, model.PlanStep{Label: redactTraceText(lbl, 160, 1, false), Status: normalizePlanStatus(ps.Status)})
			}
		}
		if len(steps) > 0 {
			c.Plan = steps
		}
	}
	// Diff / edit preview & stats
	oldT, newT := args.OldText, args.NewText
	if oldT == "" && newT == "" {
		oldT, newT = args.OldString, args.NewString
	}
	if oldT == "" && newT == "" {
		oldT, newT = args.OldStr, args.NewStr
	}
	if oldT == "" && newT == "" {
		oldT, newT = args.TargetContent, args.ReplacementContent
	}
	writeBody := args.Content
	if writeBody == "" {
		writeBody = args.CodeContent
	}
	if args.Diff != "" {
		add, rem, prev := parseUnifiedDiffStats(args.Diff)
		c.Tool.Added, c.Tool.Removed = add, rem
		if prev != "" {
			c.Tool.HasDetail = true
			c.ToolDetail = &model.ToolDetail{Kind: "diff", Diff: prev}
		}
	} else if oldT != "" || newT != "" {
		add, rem, prev := computeDiffPreview(oldT, newT)
		c.Tool.Added, c.Tool.Removed = add, rem
		if prev != "" {
			c.Tool.HasDetail = true
			c.ToolDetail = &model.ToolDetail{Kind: "diff", Diff: prev}
		}
	} else if len(args.Edits) > 0 || len(args.ReplacementChunks) > 0 {
		var totalAdd, totalRem int
		var previews []string
		for _, ed := range args.Edits {
			o, n := ed.OldText, ed.NewText
			if o == "" && n == "" {
				o, n = ed.OldString, ed.NewString
			}
			if o == "" && n == "" {
				o, n = ed.Target, ed.Replace
			}
			add, rem, prev := computeDiffPreview(o, n)
			totalAdd += add
			totalRem += rem
			if prev != "" && len(previews) < 3 {
				previews = append(previews, prev)
			}
		}
		for _, rc := range args.ReplacementChunks {
			add, rem, prev := computeDiffPreview(rc.TargetContent, rc.ReplacementContent)
			totalAdd += add
			totalRem += rem
			if prev != "" && len(previews) < 3 {
				previews = append(previews, prev)
			}
		}
		c.Tool.Added, c.Tool.Removed = totalAdd, totalRem
		if len(previews) > 0 {
			c.Tool.HasDetail = true
			c.ToolDetail = &model.ToolDetail{Kind: "diff", Diff: redactTraceText(strings.Join(previews, "\n---\n"), 1200, 24, false)}
		}
	} else if writeBody != "" && (isEditToolName(c.Tool.Name) || args.CodeContent != "") {
		lines := splitCleanLines(writeBody)
		c.Tool.Added = len(lines)
		var out []string
		for i, l := range lines {
			if i >= 18 {
				break
			}
			out = append(out, "+ "+l)
		}
		if len(lines) > 18 {
			out = append(out, fmt.Sprintf("… (+%d more lines)", len(lines)-18))
		}
		if diff := redactTraceText(strings.Join(out, "\n"), 1200, 20, false); diff != "" {
			c.Tool.HasDetail = true
			c.ToolDetail = &model.ToolDetail{Kind: "diff", Diff: diff}
		}
	} else if rawCmd != "" && (isCommandToolName(c.Tool.Name) || args.Command != "" || args.CommandLine != "") {
		if clean := redactTraceText(rawCmd, 320, 4, false); clean != "" {
			c.Tool.HasDetail = true
			c.ToolDetail = &model.ToolDetail{Kind: "command", Summary: "$ " + clean}
		}
	} else if pat := firstNonEmpty(args.Pattern, args.Query, args.Glob); pat != "" {
		d := redactTraceText(pat, 180, 1, false)
		if rawPath != "" {
			if base := traceName(filepath.Base(rawPath)); base != "" {
				d += " · " + base
			}
		}
		c.Tool.HasDetail = true
		c.ToolDetail = &model.ToolDetail{Kind: "search", Summary: d}
	} else if rawPath != "" && (args.StartLine > 0 || args.Offset > 0) {
		start := args.StartLine
		if start <= 0 {
			start = args.Offset
		}
		end := args.EndLine
		if end <= 0 && args.Limit > 0 {
			end = start + args.Limit - 1
		}
		if end > start {
			c.Tool.Lines = fmt.Sprintf("L%d-L%d", start, end)
		} else if start > 0 {
			c.Tool.Lines = fmt.Sprintf("L%d+", start)
		}
	}
}

// toolContent parses ACP tool_call/tool_call_update content entries such as
// [{"type":"diff","path":"...","oldText":"...","newText":"..."}].
func (c *Chunk) toolContent(raw json.RawMessage) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return
	}
	type diffBlock struct {
		Type    string `json:"type"`
		Path    string `json:"path"`
		OldText string `json:"oldText"`
		NewText string `json:"newText"`
	}
	var blocks []diffBlock
	if strings.HasPrefix(trimmed, "[") {
		_ = json.Unmarshal(raw, &blocks)
	} else if strings.HasPrefix(trimmed, "{") {
		var single diffBlock
		if json.Unmarshal(raw, &single) == nil {
			blocks = []diffBlock{single}
		}
	}
	var totalAdd, totalRem int
	var previews []string
	for _, b := range blocks {
		if b.Type != "diff" {
			continue
		}
		if b.Path != "" && c.Tool.Target == "" {
			if name := traceName(filepath.Base(b.Path)); name != "" && !strings.HasPrefix(name, ".") {
				c.Tool.Target = name
			}
		}
		add, rem, prev := computeDiffPreview(b.OldText, b.NewText)
		totalAdd += add
		totalRem += rem
		if prev != "" && len(previews) < 3 {
			previews = append(previews, prev)
		}
	}
	if totalAdd > 0 || totalRem > 0 {
		c.Tool.Added, c.Tool.Removed = totalAdd, totalRem
	}
	if len(previews) > 0 {
		c.Tool.HasDetail = true
		c.ToolDetail = &model.ToolDetail{Kind: "diff", Diff: redactTraceText(strings.Join(previews, "\n---\n"), 1200, 26, false)}
	}
}

// attachOutputDetail adds redacted command/error output tail to an existing
// tool Chunk without touching read-only file outputs.
func attachOutputDetail(ch *Chunk, name string, failed bool, raw []byte) {
	if ch == nil || ch.Tool == nil || (!failed && !isCommandToolName(name)) {
		return
	}
	if txt := extractToolOutputText(raw); txt != "" {
		if out := redactTraceText(txt, 1200, 18, true); out != "" {
			ch.Tool.HasDetail = true
			if ch.ToolDetail == nil {
				kind := "other"
				if isCommandToolName(name) {
					kind = "command"
				}
				ch.ToolDetail = &model.ToolDetail{Kind: kind}
			}
			ch.ToolDetail.Output = out
		}
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func toolResult(id, name string, failed bool, size int) Chunk {
	state := "completed"
	if failed {
		state = "failed"
	}
	t := toolEvent(id, name, state)
	if size >= 0 {
		t.ResultBytes = &size
	}
	return Chunk{Tool: t}
}

// toolResultWithOutput attaches a bounded, secret-redacted output tail in the
// ephemeral ToolDetail channel ONLY for command executions, search summaries,
// and failed tools — never persisted into TurnTrace or read-only file dumps.
func toolResultWithOutput(id, name string, failed bool, raw []byte) Chunk {
	ch := toolResult(id, name, failed, len(raw))
	if failed || isCommandToolName(name) {
		if txt := extractToolOutputText(raw); txt != "" {
			if out := redactTraceText(txt, 1200, 18, true); out != "" {
				kind := "other"
				if isCommandToolName(name) {
					kind = "command"
				}
				ch.Tool.HasDetail = true
				ch.ToolDetail = &model.ToolDetail{Kind: kind, Output: out}
			}
		}
	}
	return ch
}

// A short allowlist identifies common operations without retaining shell
// arguments (which often include credentials or source code). Compound shell
// commands (e.g. `export PATH=... && cd core && go test -race ./...`) return
// the highest-signal allowlisted command label from any segment.
func commandLabel(cmd string) string {
	best, bestRank := "", 0
	pick := func(label string, rank int) {
		if label != "" && rank > bestRank {
			best, bestRank = label, rank
		}
	}
	segments := strings.FieldsFunc(cmd, func(r rune) bool {
		return r == ';' || r == '|' || r == '\n' || r == '&'
	})
	for _, seg := range segments {
		fields := strings.Fields(seg)
		// Strip leading VAR=val assignments and harmless wrappers.
		i := 0
		for i < len(fields) {
			tok := fields[i]
			if tok == "env" || tok == "command" || tok == "sudo" {
				i++
				continue
			}
			if eq := strings.IndexByte(tok, '='); eq > 0 && !strings.ContainsAny(tok[:eq], `/\"'`) {
				i++
				continue
			}
			break
		}
		if i >= len(fields) {
			continue
		}
		// Unwrap simple subshell wrappers like `sh -c "go test ..."` without keeping args.
		bin := filepath.Base(fields[i])
		rest := fields[i+1:]
		if (bin == "sh" || bin == "bash" || bin == "zsh") && len(rest) >= 2 && rest[0] == "-c" {
			inner := strings.Trim(strings.Join(rest[1:], " "), `"'`)
			if label := commandLabel(inner); label != "" {
				pick(label, 3)
				continue
			}
		}
		// Skip pure setup steps if a stronger command is present later.
		if bin == "cd" || bin == "export" || bin == "unset" || bin == "echo" || bin == "printf" || bin == "true" || bin == "sleep" {
			continue
		}
		// Handle parenthesized or quoted subshells like `(cd core && go test ...)` or `bash -c "cd app && nsh test"`.
		bin = strings.TrimLeft(bin, `("'`)
		bin = strings.TrimRight(bin, `)"'`)
		if len(rest) > 0 {
			arg := strings.TrimRight(rest[0], `)"'`)
			switch bin + " " + arg {
			case "go test", "nsh test", "npm test", "cargo test", "go vet", "go build", "nsh check", "git diff", "git status", "git log", "git show":
				pair := bin + " " + arg
				rank := 3
				if pair == "go test" || pair == "nsh test" || pair == "npm test" || pair == "cargo test" || pair == "go build" {
					rank = 4
				}
				pick(pair, rank)
				continue
			}
		}
		switch bin {
		case "git", "go", "nsh", "gofmt", "npm", "python3", "node", "make", "cargo":
			pick(bin, 2)
		case "rg", "ls", "cat", "grep", "sed", "find", "sh", "bash", "zsh":
			pick(bin, 1)
		}
	}
	return best
}
