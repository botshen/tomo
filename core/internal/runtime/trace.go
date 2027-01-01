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
	var args struct{ Path, FilePath, File_Path, Action, Command, CommandLine, Text string }
	if json.Unmarshal(raw, &args) != nil {
		return
	}
	if a := traceName(args.Action); a != "" {
		c.Tool.Target = a
	}
	for _, cmd := range []string{args.Command, args.CommandLine, args.Text} {
		if name := commandLabel(cmd); name != "" {
			c.Tool.Target = name
			break
		}
	}
	for _, p := range []string{args.Path, args.FilePath, args.File_Path} {
		if p == "" {
			continue
		}
		name := traceName(filepath.Base(p))
		if name != "" && !strings.HasPrefix(name, ".") {
			c.Tool.Target = strings.TrimSpace(c.Tool.Target + " " + name)
		}
		break
	}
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
