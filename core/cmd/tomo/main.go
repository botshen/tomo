package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/studio"
)

// tomo exposes Tomo conversations and tasks. A scoped model invocation
// can delegate within its team and communicate with peers. The local user
// also controls recipients, links, view layout and permissions.
func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	baseURL := strings.TrimRight(os.Getenv("TOMO_API_URL"), "/")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:4789"
	}

	sub := os.Args[1]
	args := os.Args[2:]
	var err error
	if sub == "dev" || sub == "work" {
		if err := studio.Run(sub, args); err != nil {
			fmt.Fprintln(os.Stderr, "tomo "+sub+":", err)
			os.Exit(1)
		}
		return
	}
	if os.Getenv("TOMO_GRANT") != "" {
		switch sub {
		case "delegate", "relay", "ask", "mcp", "spawn", "split", "term", "tasks", "handoff", "retry", "checkpoint", "verify", "help", "-h", "--help":
		default:
			fmt.Fprintln(os.Stderr, "choose an authorized agent tool from tomo help inside a running task")
			os.Exit(1)
		}
	}
	switch sub {
	case "acp":
		err = cmdACP(args)
	case "approvals", "approve", "deny":
		err = cmdApproval(baseURL, sub, args)
	case "recent":
		err = cmdRecent(baseURL, args)
	case "ysk":
		err = cmdObserve(baseURL, args)
	case "find", "search":
		err = cmdFind(baseURL, args)
	case "copies", "changes":
		err = cmdCopies(baseURL, sub, args)
	case "term":
		err = cmdTerm(baseURL, args)
	case "ls", "list", "sessions":
		err = cmdList(baseURL, args)
	case "open":
		err = cmdOpen(baseURL, args)
	case "spawn", "split":
		err = cmdSpawn(baseURL, args)
	case "fork":
		err = cmdSpawn(baseURL, append(args, "--context", "snapshot"))
	case "delegate":
		err = cmdDelegate(baseURL, args)
	case "steer", "reply", "inbox", "stop", "resume", "result", "runs", "trace", "context", "status", "auto":
		err = cmdRun(baseURL, sub, args)
	case "ask", "relay", "tasks", "handoff", "retry", "checkpoint", "verify":
		err = cmdAgent(baseURL, sub, args)
	case "mcp":
		err = serveMCP(baseURL, os.Stdin, os.Stdout)
	case "agents", "start", "link", "unlink", "default", "team", "invite", "budget", "rename", "codex-sandbox":
		err = cmdSession(baseURL, sub, args)
	case "watch":
		err = cmdWatch(baseURL, args)
	case "send":
		err = cmdSend(baseURL, args)
	case "wait":
		err = cmdWait(baseURL, args)
	case "read", "capture":
		err = cmdRead(baseURL, args)
	case "post":
		err = cmdPost(baseURL, args)
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", sub)
		usage()
		os.Exit(2)
	}
	if err != nil {
		if code, ok := err.(terminalExit); ok {
			if code > 0 && code <= 255 {
				os.Exit(int(code))
			}
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "tomo %s: %v\n", sub, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`tomo — Conversations and AI collaboration

Usage:
  tomo dev help                   isolated development, testing and releases
  tomo work start|status|logs|stop
  tomo term new --room <room_id> [--title <name>] [--view side|window|hidden] [--profile]
  tomo term exec --room <room_id> [--view side|window|hidden] [--title <name>] [--wait] [--json] -- '<shell command>'
  tomo term wait <term_id> [--timeout <sec>] [--json]
  tomo term ls [--room <room_id>] [--json]
  tomo term open <term_id> [--view side|window]
  tomo term run|send <term_id> -- <text>
  tomo term capture|watch <term_id> [--json|--raw]
  tomo term interrupt|stop|close <term_id>
  tomo term allow ask|on|off --room <room_id>
  tomo approvals [--json]
  tomo approve|deny <approval_id>
  tomo acp ls [--json] | add <id> [--name <name>] [--models a,b] -- <program> [args...] | remove <id>
  tomo agents [--json]
  tomo ls [--parent <source_room_id>] [--json]
  tomo start <agent_id>... [--title <title>] [--cwd <path>] [--json]
  tomo invite <room_id> <agent_id>...
  tomo team <room_id> invited|roster|off
  tomo default <room_id> <member_id|none>
  tomo link|unlink <room_id> <other_room_id>
  tomo rename <room_id> <title>
  tomo codex-sandbox <room_id> read-only|workspace-write|full [--cwd <current_path>]
  tomo copies <room_id> on|off
  tomo changes <child_room_id> [--patch] [--json]
  tomo budget <room_id> <1..32, 0 for default>
  tomo delegate --room <room_id> [--caller <member>] [--goal <text>] [--view side|window|tiles] [--manual] [--wait] '<plan.json>'   (or pipe JSON)
  tomo fork --room <room_id> [--member <alias>] [--caller <alias> --auto-resume] [--cutoff <message_id>] [--prompt <text>]
  tomo recent [--room <room_id>] [--issues] [--limit <n>] [--json]
  tomo ysk <room_id> [status|check|on|off|every N|simpler|less|known|understood|notrelevant|nothelpful|dismiss] [--wait] [--json]
  tomo runs [--room <room_id>] [--root <root_run_id>] [--active] [--json]
  tomo status|result|trace|stop <run_id> [--json]
  tomo inbox [--room <room_id>] [--root <root_run_id>] [--json]
  tomo reply <run_id> <answer> [--step <n>] [--wait]
  tomo steer <run_id> <message> [--queue]
  tomo auto <run_id> on|off
  tomo resume <run_id> [instruction] [--wait] [--json]
  tomo context|watch <room_id> [--json]
  tomo find <query> [--room <room_id>] [--limit <n>] [--json]
  tomo open <room_id> [--view main|side|window|tiles] [--message <message_id> | --with <room_id>,<room_id>]
  tomo spawn --room <room_id> [--caller <member>] [--view side|window|tiles] [--member <alias>] [--title <title>] [--prompt <text>] [--context empty|relevant|snapshot|selected] [--refs id,id] [--auto-resume] [--wait] [--json]
  tomo send <session_id> <prompt> [--target <all|member_id>] [--mode queue|steer] [--wait] [--json]
  tomo wait <room_id|run_id> [--timeout <sec>] [--until waiting_input] [--json]
  tomo read <session_id> [--limit <n>] [--json]
  tomo post <room_id> <message> [--as <name>] [--json]

  --parent and --lead are accepted aliases for --room and --caller on assignments.

Inside a model turn with a Tomo tool grant:
  tomo delegate '{"tasks":[{"member":"alias","title":"Check","prompt":"..."}]}'
  tomo relay [--steer|--wait] <run_id|alias|parent> <message>
  tomo checkpoint '{"summary":"Checked input","next":"Review output"}'
  tomo handoff '{"member":"alias","message":"Finish the check"}'
  tomo retry '{"run_id":"last"}'
  tomo verify '{"action":"start","member":"alias","criteria":"Check arithmetic","summary":"2 + 2 = 4"}'
  tomo tasks update <message_id>
  tomo tasks list|sessions
  tomo tasks results [run_id]
  tomo tasks continuation on|off
  tomo tasks inspect|stop <run_id>
  tomo tasks open <run_id>... [--view side|window|tiles|main]
  tomo ask <question>
  tomo mcp
`)
}

func cmdList(base string, args []string) error {
	fs := flag.NewFlagSet("ls", flag.ContinueOnError)
	parent := fs.String("parent", "", "filter by parent room ID")
	asJSON := fs.Bool("json", false, "output raw JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	path := "/api/rooms"
	if *parent != "" {
		path += "?parent_id=" + url.QueryEscape(*parent)
	}
	var out struct {
		Rooms []model.Room `json:"rooms"`
	}
	if err := doJSON(http.MethodGet, base+path, nil, &out); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(out.Rooms)
	}
	for _, r := range out.Rooms {
		fmt.Printf("%s\t[%d/%s]\t%s\n", r.ID, len(r.Members), r.Status, r.Title)
	}
	return nil
}

func cmdSpawn(base string, args []string) error {
	fs := flag.NewFlagSet("spawn", flag.ContinueOnError)
	parent := fs.String("room", os.Getenv("TOMO_SESSION_ID"), "source conversation ID")
	fs.StringVar(parent, "parent", *parent, "alias for --room")
	member := fs.String("member", "", "member alias in the source conversation")
	engine := fs.String("engine", "", "optional engine override (codex|claude|pi|agy|openai|demo)")
	modelID := fs.String("model", "", "optional model override")
	title := fs.String("title", "", "new conversation title")
	prompt := fs.String("prompt", "", "initial assignment")
	view := fs.String("view", "", "show on the desktop")
	mode := fs.String("context", "relevant", "context mode")
	cutoff := fs.String("cutoff", "", "last message to include")
	refs := fs.String("refs", "", "selected message IDs")
	auto := fs.Bool("auto-resume", false, "return to the caller")
	caller := fs.String("caller", "", "member to continue when the assignment finishes")
	soul := fs.String("soul", "", "optional Soul override")
	wait := fs.Bool("wait", false, "wait for the assignment to finish")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	if *view != "" && *view != "window" && *view != "side" && *view != "tiles" {
		return fmt.Errorf("use --view window, tiles or side")
	}
	if os.Getenv("TOMO_GRANT") != "" {
		if *caller != "" || *engine != "" || *modelID != "" || *soul != "" || *parent != os.Getenv("TOMO_SESSION_ID") {
			return fmt.Errorf("use a member of the current team")
		}
		if *cutoff != "" || *refs != "" || *wait {
			return fmt.Errorf("callers are resumed automatically, with empty or relevant context")
		}
		return printAgentTool(base, "tomo_delegate", model.Plan{View: *view, Tasks: []model.Assignment{{Member: *member, Title: *title, Prompt: *prompt, Context: *mode}}})
	}
	if *parent == "" {
		return fmt.Errorf("--room is required (or set TOMO_SESSION_ID)")
	}
	payload := map[string]any{
		"alias":     *member,
		"caller_id": *caller,
		"context":   *mode, "cutoff": *cutoff, "auto_resume": *auto,
		"engine": *engine,
		"model":  *modelID,
		"title":  *title,
		"prompt": *prompt,
		"soul":   *soul,
	}
	if *refs != "" {
		payload["references"] = strings.Split(*refs, ",")
	}
	var res struct {
		Subthread model.Room    `json:"subthread"`
		Card      model.Message `json:"card"`
	}
	if err := doJSON(http.MethodPost, base+"/api/rooms/"+*parent+"/subthreads", payload, &res); err != nil {
		return err
	}
	if *view != "" {
		if err := showRoom(base, res.Subthread.ID, *view); err != nil {
			return err
		}
	}
	if *wait && *prompt != "" {
		waitID := res.Subthread.ID
		if *auto && res.Card.SourceRunID != "" {
			var parent struct{ Run model.Run }
			if err := doJSON(http.MethodGet, base+"/api/runs/"+url.PathEscape(res.Card.SourceRunID)+"/wait?timeout=600&until=waiting_input", nil, &parent); err != nil {
				return err
			}
			if parent.Run.Status == model.RunInput || parent.Run.ApprovalCount > 0 {
				return printQuestion(parent.Run, *asJSON)
			}
		}
		waited, err := waitForRoom(base, waitID, "waiting_input", 600)
		if err != nil {
			return err
		}
		if waited.Question != nil {
			return printQuestion(*waited.Question, *asJSON)
		}
		res.Subthread = waited.Room
	}
	if *asJSON {
		return printJSON(res.Subthread)
	}
	fmt.Printf("%s\t%s\t[%s]\n", res.Subthread.ID, res.Subthread.Title, res.Subthread.Status)
	return nil
}

func cmdSend(base string, args []string) error {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	mode := fs.String("mode", "queue", "queue or steer an active turn")
	target := fs.String("target", "", "optional target (all or member ID)")
	wait := fs.Bool("wait", false, "wait until the agent completes")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	if fs.NArg() < 2 {
		return fmt.Errorf("usage: tomo send <session_id> <prompt>")
	}
	sessionID := fs.Arg(0)
	prompt := strings.Join(fs.Args()[1:], " ")

	var res map[string]any
	if err := doJSON(http.MethodPost, base+"/api/rooms/"+sessionID+"/messages", map[string]any{
		"content": prompt,
		"target":  *target, "mode": *mode,
	}, &res); err != nil {
		return err
	}
	if *wait {
		wres, err := waitForRoom(base, sessionID, "waiting_input", 600)
		if err != nil {
			return err
		}
		res["room"] = wres.Room
		if wres.Question != nil {
			res["question"] = wres.Question
			if !*asJSON {
				return printQuestion(*wres.Question, false)
			}
		}
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("sent to %s\n", sessionID)
	return nil
}

type roomWait struct {
	Room     model.Room `json:"room"`
	Question *model.Run `json:"question,omitempty"`
}

func waitForRoom(base, id, until string, timeout int) (roomWait, error) {
	var out roomWait
	err := doJSON(http.MethodGet, fmt.Sprintf("%s/api/rooms/%s/wait?timeout=%d&until=%s", base, url.PathEscape(id), timeout, url.QueryEscape(until)), nil, &out)
	return out, err
}

func printQuestion(q model.Run, asJSON bool) error {
	if asJSON {
		return printJSON(q)
	}
	if q.ApprovalCount > 0 {
		fmt.Printf("%s  %d pending decisions. Run tomo approvals\n", q.ID, q.ApprovalCount)
		if q.Question == "" {
			return nil
		}
	}
	fmt.Printf("%s\t[%s]\t%s\t%s\n%s\ntomo reply %s <answer>\n", q.ID, q.Status, q.Alias, q.RoomID, q.Question, q.ID)
	return nil
}

func cmdWait(base string, args []string) error {
	fs := flag.NewFlagSet("wait", flag.ContinueOnError)
	until := fs.String("until", "", "waiting_input or done")
	timeout := fs.Int("timeout", 120, "timeout in seconds")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	if fs.NArg() < 1 {
		return fmt.Errorf("usage: tomo wait <session_id>")
	}
	sessionID := fs.Arg(0)
	if *timeout < 1 || *timeout > 600 {
		return fmt.Errorf("timeout must be between 1 and 600 seconds")
	}
	if strings.HasPrefix(sessionID, "run_") {
		return showRun(base, http.MethodGet, sessionID, fmt.Sprintf("/wait?timeout=%d&until=%s", *timeout, url.QueryEscape(*until)), nil, *asJSON, false)
	}
	out, err := waitForRoom(base, sessionID, *until, *timeout)
	if err != nil {
		return err
	}
	if out.Question != nil {
		return printQuestion(*out.Question, *asJSON)
	}
	if *asJSON {
		return printJSON(out.Room)
	}
	fmt.Printf("%s\t[%s]\t%s\n", out.Room.ID, out.Room.Status, out.Room.LastPreview)
	return nil
}

func cmdRead(base string, args []string) error {
	fs := flag.NewFlagSet("read", flag.ContinueOnError)
	limit := fs.Int("limit", 5, "number of recent messages")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	if fs.NArg() < 1 {
		return fmt.Errorf("usage: tomo read <session_id>")
	}
	sessionID := fs.Arg(0)
	var out struct {
		Messages []model.Message `json:"messages"`
	}
	if err := doJSON(http.MethodGet, base+"/api/rooms/"+sessionID+"/messages", nil, &out); err != nil {
		return err
	}
	msgs := out.Messages
	if *limit > 0 && len(msgs) > *limit {
		msgs = msgs[len(msgs)-*limit:]
	}
	if *asJSON {
		return printJSON(msgs)
	}
	for _, m := range msgs {
		fmt.Printf("[%s] %s: %s\n", m.AuthorKind, m.AuthorName, strings.TrimSpace(m.Content))
	}
	return nil
}

func cmdPost(base string, args []string) error {
	fs := flag.NewFlagSet("post", flag.ContinueOnError)
	as := fs.String("as", "Agent", "display author name")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	if fs.NArg() < 2 {
		return fmt.Errorf("usage: tomo post <room_id> <message>")
	}
	roomID := fs.Arg(0)
	content := strings.Join(fs.Args()[1:], " ")
	var out struct {
		Message model.Message `json:"message"`
	}
	if err := doJSON(http.MethodPost, base+"/api/rooms/"+roomID+"/post", map[string]any{
		"author":  *as,
		"content": content,
	}, &out); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(out.Message)
	}
	fmt.Printf("posted %s to %s\n", out.Message.ID, roomID)
	return nil
}

func doJSON(method, endpoint string, body any, dst any) error {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, endpoint, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if req.URL.Path == "/api/terminals" || strings.HasPrefix(req.URL.Path, "/api/terminals/") {
		req.Header.Set("X-Tomo-Terminal", "interactive")
	}
	if strings.HasSuffix(req.URL.Path, "/observer") || strings.HasSuffix(req.URL.Path, "/links") || strings.HasSuffix(req.URL.Path, "/codex-sandbox") || req.URL.Path == "/api/outcomes" || req.URL.Path == "/api/approvals" || strings.HasPrefix(req.URL.Path, "/api/approvals/") || req.URL.Path == "/api/search" || strings.HasSuffix(req.URL.Path, "/copies") || strings.HasSuffix(req.URL.Path, "/changes") {
		req.Header.Set("X-Tomo-Local", "interactive")
	}
	if strings.HasSuffix(endpoint, "/api/agent/tools") {
		token := os.Getenv("TOMO_GRANT")
		if token == "" {
			return fmt.Errorf("no active Tomo assignment")
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 610 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if dst != nil && len(raw) > 0 {
		return json.Unmarshal(raw, dst)
	}
	return nil
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
