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

	"tomo.dev/core/internal/model"
)

// tomo is the cross-agent control CLI for tomod (inspired by session-daemon CLIs):
// Any agent or human can inspect sessions, spawn child sub-threads, wake another
// agent's direct chat, wait for completion, read results, and post back to the parent group.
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
	switch sub {
	case "ls", "sessions":
		err = cmdList(baseURL, args)
	case "spawn":
		err = cmdSpawn(baseURL, args)
	case "send":
		err = cmdSend(baseURL, args)
	case "wait":
		err = cmdWait(baseURL, args)
	case "read":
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
		fmt.Fprintf(os.Stderr, "tomo %s: %v\n", sub, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`tomo — Cross-agent session & sub-thread control CLI

Usage:
  tomo ls [--parent <room_id>] [--json]
  tomo spawn --parent <room_id> [--member <alias>] [--title <title>] [--prompt <text>] [--wait] [--json]
  tomo send <session_id> <prompt> [--target <all|member_id>] [--wait] [--json]
  tomo wait <session_id> [--timeout <sec>] [--json]
  tomo read <session_id> [--limit <n>] [--json]
  tomo post <room_id> <message> [--as <name>] [--json]
`)
}

func cmdList(base string, args []string) error {
	fs := flag.NewFlagSet("ls", flag.ExitOnError)
	parent := fs.String("parent", "", "filter by parent room ID")
	asJSON := fs.Bool("json", false, "output raw JSON")
	_ = fs.Parse(args)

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
		prefix := ""
		if r.ParentID != "" {
			prefix = "  └─ "
		}
		fmt.Printf("%s%s\t[%s/%s]\t%s\n", prefix, r.ID, r.Kind, r.Status, r.Title)
	}
	return nil
}

func cmdSpawn(base string, args []string) error {
	fs := flag.NewFlagSet("spawn", flag.ExitOnError)
	parent := fs.String("parent", os.Getenv("TOMO_SESSION_ID"), "parent room ID")
	member := fs.String("member", "", "member alias in parent room")
	engine := fs.String("engine", "", "optional engine override (codex|claude|pi|agy|openai|demo)")
	modelID := fs.String("model", "", "optional model override")
	title := fs.String("title", "", "sub-thread title")
	prompt := fs.String("prompt", "", "initial prompt to wake the child agent")
	soul := fs.String("soul", "", "optional Soul override")
	wait := fs.Bool("wait", false, "wait until the child agent completes")
	asJSON := fs.Bool("json", false, "output JSON")
	_ = fs.Parse(args)

	if *parent == "" {
		return fmt.Errorf("--parent is required (or set TOMO_SESSION_ID)")
	}
	payload := map[string]any{
		"alias":  *member,
		"engine": *engine,
		"model":  *modelID,
		"title":  *title,
		"prompt": *prompt,
		"soul":   *soul,
	}
	var res struct {
		Subthread model.Room    `json:"subthread"`
		Card      model.Message `json:"card"`
	}
	if err := doJSON(http.MethodPost, base+"/api/rooms/"+*parent+"/subthreads", payload, &res); err != nil {
		return err
	}
	if *wait && *prompt != "" {
		var wres struct {
			Room model.Room `json:"room"`
		}
		_ = doJSON(http.MethodGet, base+"/api/rooms/"+res.Subthread.ID+"/wait?timeout=180", nil, &wres)
		if wres.Room.ID != "" {
			res.Subthread = wres.Room
		}
	}
	if *asJSON {
		return printJSON(res.Subthread)
	}
	fmt.Printf("%s\t%s\t[%s]\n", res.Subthread.ID, res.Subthread.Title, res.Subthread.Status)
	return nil
}

func cmdSend(base string, args []string) error {
	fs := flag.NewFlagSet("send", flag.ExitOnError)
	target := fs.String("target", "", "optional target (all or member ID)")
	wait := fs.Bool("wait", false, "wait until the agent completes")
	asJSON := fs.Bool("json", false, "output JSON")
	_ = fs.Parse(args)

	if fs.NArg() < 2 {
		return fmt.Errorf("usage: tomo send <session_id> <prompt>")
	}
	sessionID := fs.Arg(0)
	prompt := strings.Join(fs.Args()[1:], " ")

	var res map[string]any
	if err := doJSON(http.MethodPost, base+"/api/rooms/"+sessionID+"/messages", map[string]any{
		"content": prompt,
		"target":  *target,
	}, &res); err != nil {
		return err
	}
	if *wait {
		var wres map[string]any
		_ = doJSON(http.MethodGet, base+"/api/rooms/"+sessionID+"/wait?timeout=180", nil, &wres)
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("sent to %s\n", sessionID)
	return nil
}

func cmdWait(base string, args []string) error {
	fs := flag.NewFlagSet("wait", flag.ExitOnError)
	timeout := fs.Int("timeout", 120, "timeout in seconds")
	asJSON := fs.Bool("json", false, "output JSON")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		return fmt.Errorf("usage: tomo wait <session_id>")
	}
	sessionID := fs.Arg(0)
	var out struct {
		Room model.Room `json:"room"`
	}
	if err := doJSON(http.MethodGet, fmt.Sprintf("%s/api/rooms/%s/wait?timeout=%d", base, sessionID, *timeout), nil, &out); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(out.Room)
	}
	fmt.Printf("%s\t[%s]\t%s\n", out.Room.ID, out.Room.Status, out.Room.LastPreview)
	return nil
}

func cmdRead(base string, args []string) error {
	fs := flag.NewFlagSet("read", flag.ExitOnError)
	limit := fs.Int("limit", 5, "number of recent messages")
	asJSON := fs.Bool("json", false, "output JSON")
	_ = fs.Parse(args)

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
	fs := flag.NewFlagSet("post", flag.ExitOnError)
	as := fs.String("as", "Agent", "display author name")
	asJSON := fs.Bool("json", false, "output JSON")
	_ = fs.Parse(args)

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
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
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
