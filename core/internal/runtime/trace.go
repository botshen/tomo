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
// arguments (which often include credentials or source code).
func commandLabel(cmd string) string {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return ""
	}
	bin := filepath.Base(fields[0])
	if len(fields) > 1 {
		switch bin + " " + fields[1] {
		case "git diff", "git status", "git log", "git show", "go test", "go vet", "go build", "nsh test", "nsh check", "npm test", "cargo test":
			return bin + " " + fields[1]
		}
	}
	switch bin {
	case "git", "go", "nsh", "rg", "ls", "cat", "grep", "sed", "find", "gofmt", "npm", "python3", "node", "make", "cargo", "sh", "bash", "zsh":
		return bin
	}
	return ""
}
