package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"tomo.dev/core/internal/model"
)

// The standard flag parser stops at the first positional argument. Keep
// documented commands like 'tomo send room text --wait' working both ways.
func parseFlags(fs *flag.FlagSet, args []string) error {
	var flags, positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positionals = append(positionals, arg)
			continue
		}
		flags = append(flags, arg)
		name, _, assigned := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		opt := fs.Lookup(name)
		if opt == nil || assigned {
			continue
		}
		if b, ok := opt.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			continue
		}
		i++
		if i >= len(args) {
			return fmt.Errorf("%s needs a value", arg)
		}
		flags = append(flags, args[i])
	}
	return fs.Parse(append(append(flags, "--"), positionals...))
}

func cmdDelegate(base string, args []string) error {
	fs := flag.NewFlagSet("delegate", flag.ContinueOnError)
	parent := fs.String("room", os.Getenv("TOMO_SESSION_ID"), "initiating conversation")
	fs.StringVar(parent, "parent", *parent, "alias for --room")
	view := fs.String("view", "", "side, window or tiles")
	goal := fs.String("goal", "", "goal to return to")
	lead := fs.String("caller", "", "initiating member alias or ID")
	fs.StringVar(lead, "lead", "", "alias for --caller")
	manual := fs.Bool("manual", false, "collect only")
	wait := fs.Bool("wait", false, "wait for results")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	var raw []byte
	if fs.NArg() == 0 || fs.Arg(0) == "-" {
		if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return errors.New("provide a JSON plan or pipe it via stdin")
		}
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			return err
		}
		raw = data
	} else {
		raw = []byte(strings.Join(fs.Args(), " "))
	}
	if !json.Valid(raw) {
		return errors.New("expected a JSON plan with a tasks array")
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return errors.New("invalid plan")
	}
	if *view != "" {
		payload["view"] = *view
	}
	if os.Getenv("TOMO_GRANT") != "" {
		if *wait {
			return errors.New("finish this turn to let Tomo resume you with the results")
		}
		if *parent != os.Getenv("TOMO_SESSION_ID") || *lead != "" || *goal != "" {
			return errors.New("caller and task policy are assigned by Tomo")
		}
		if *manual {
			payload["auto_resume"] = false
		}
		return printAgentTool(base, "tomo_delegate", payload)
	}
	if *parent == "" {
		return errors.New("--room is required")
	}
	if *goal != "" {
		payload["goal"] = *goal
	}
	if *lead != "" {
		payload["member_id"] = *lead
	}
	if *manual {
		payload["auto_resume"] = false
	}
	var result struct {
		Run   model.Run        `json:"run"`
		Tasks []model.Dispatch `json:"tasks"`
	}
	if err := doJSON(http.MethodPost, base+"/api/rooms/"+url.PathEscape(*parent)+"/delegate", payload, &result); err != nil {
		return err
	}
	if *wait {
		return showRun(base, http.MethodGet, result.Run.ID, "/wait?timeout=600&until=waiting_input", nil, *asJSON, false)
	}
	if *asJSON {
		return printJSON(result)
	}
	fmt.Printf("%s\t%s\n", result.Run.ID, result.Run.Title)
	for _, task := range result.Tasks {
		fmt.Printf("  %s\t%s\t%s\t%s\n", task.RunID, task.RoomID, task.Member, task.Title)
	}
	return nil
}

func showRun(base, method, id, suffix string, body any, asJSON, wait bool) error {
	var out struct {
		Run model.Run `json:"run"`
	}
	if err := doJSON(method, base+"/api/runs/"+url.PathEscape(id)+suffix, body, &out); err != nil {
		return err
	}
	if wait && !out.Run.Status.Terminal() {
		return showRun(base, http.MethodGet, out.Run.ID, "/wait?timeout=600&until=waiting_input", nil, asJSON, false)
	}
	if asJSON {
		return printJSON(out.Run)
	}
	r := out.Run
	fmt.Printf("%s\t[%s]\t%s\t%s\n", r.ID, r.Status, r.Alias, r.RoomID)
	if r.ApprovalCount > 0 {
		fmt.Printf("%d pending decisions. Run tomo approvals\n", r.ApprovalCount)
	}
	for _, s := range []string{r.Question, r.Result, r.Error} {
		if s != "" {
			fmt.Println(s)
		}
	}
	return nil
}

func cmdRun(base, sub string, args []string) error {
	fs := flag.NewFlagSet(sub, flag.ContinueOnError)
	room := fs.String("room", "", "room filter")
	root := fs.String("root", "", "task tree")
	active := fs.Bool("active", false, "active tasks only")
	asJSON := fs.Bool("json", false, "JSON output")
	step := fs.Int("step", -1, "reply to the question at this exact step")
	queue := fs.Bool("queue", false, "apply after this step")
	wait := fs.Bool("wait", false, "wait until done")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if sub == "runs" || sub == "inbox" {
		if sub == "inbox" {
			*active = true
		}
		var out struct {
			Runs []model.Run `json:"runs"`
		}
		path := fmt.Sprintf("/api/runs?room_id=%s&root_id=%s&active=%t", url.QueryEscape(*room), url.QueryEscape(*root), *active)
		if err := doJSON(http.MethodGet, base+path, nil, &out); err != nil {
			return err
		}
		if sub == "inbox" {
			out.Runs = slices.DeleteFunc(out.Runs, func(r model.Run) bool { return r.Status != model.RunInput && r.ApprovalCount == 0 })
			slices.SortFunc(out.Runs, func(a, b model.Run) int {
				if a.WaitingSince == nil || b.WaitingSince == nil {
					return a.UpdatedAt.Compare(b.UpdatedAt)
				}
				return a.WaitingSince.Compare(*b.WaitingSince)
			})
			if !*asJSON {
				for _, r := range out.Runs {
					if r.ApprovalCount > 0 {
						fmt.Printf("%s  %d pending decisions. Run tomo approvals\n", r.ID, r.ApprovalCount)
						if r.Question == "" {
							continue
						}
					}
					fmt.Printf("%s\tstep=%d\t%s\t%s\t%s\n", r.ID, r.Step, r.RoomID, r.Alias, r.Question)
				}
				return nil
			}
		}
		if *asJSON {
			return printJSON(out.Runs)
		}
		for _, r := range out.Runs {
			fmt.Printf("%s\t[%s]\t%s\t%s\t%s\n", r.ID, r.Status, r.RoomID, r.Alias, r.Title)
		}
		return nil
	}
	if fs.NArg() < 1 {
		return errors.New("specify a task or room ID")
	}
	id := fs.Arg(0)
	msg := strings.Join(fs.Args()[1:], " ")
	switch sub {
	case "trace":
		var out struct {
			Run model.Run `json:"run"`
		}
		if err := doJSON(http.MethodGet, base+"/api/runs/"+url.PathEscape(id), nil, &out); err != nil {
			return err
		}
		r := out.Run
		if *asJSON {
			return printJSON(struct {
				model.RunSummary
				Events     []model.Activity  `json:"events"`
				Checkpoint *model.Checkpoint `json:"checkpoint,omitempty"`
				Evidence   []model.Evidence  `json:"evidence,omitempty"`
			}{r.RunSummary, r.Events, r.Checkpoint, r.Evidence})
		}
		for _, event := range r.Events {
			fmt.Printf("%s  #%d  %s  %s  %s\n", event.At.Local().Format("15:04:05"), event.Step, event.Alias, event.Kind, event.Detail)
		}
		if r.Checkpoint != nil && r.Checkpoint.Next != "" && !r.Status.Terminal() {
			fmt.Printf("Next  %s\n", r.Checkpoint.Next)
		}
		for _, proof := range r.Evidence {
			switch {
			case proof.JobID != "":
				fmt.Printf("Job  %s\n", proof.JobID)
			case proof.Path != "":
				fmt.Printf("%s:%d  %s\n", proof.Path, proof.Line, proof.Contains)
			default:
				fmt.Printf("Quote  %s\n", proof.Contains)
			}
		}
		return nil
	case "context":
		var out struct {
			References []model.Reference `json:"references"`
		}
		if err := doJSON(http.MethodGet, base+"/api/rooms/"+url.PathEscape(id)+"/context", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(out.References)
		}
		for _, r := range out.References {
			fmt.Printf("[%s] %s: %s\n", r.MessageID, r.Author, r.Text)
		}
		return nil
	case "steer", "reply":
		if msg == "" {
			return errors.New("a message is required")
		}
		var out struct {
			Message model.Message `json:"user_message"`
		}
		path := base + "/api/runs/" + url.PathEscape(id)
		body := map[string]any{"content": msg}
		if sub == "reply" {
			if *queue {
				return errors.New("use steer --queue to enqueue a note")
			}
			if *step < 0 {
				var live struct{ Run model.Run }
				if err := doJSON(http.MethodGet, path, nil, &live); err != nil {
					return err
				}
				if live.Run.Status != model.RunInput {
					return errors.New("there is no waiting question, use tomo steer for a live note")
				}
				*step = live.Run.Step
			}
			body["step"] = *step
		} else {
			body["queue"] = *queue
		}
		if err := doJSON(http.MethodPost, path+"/"+sub, body, &out); err != nil {
			return err
		}
		if *wait {
			return showRun(base, http.MethodGet, id, "/wait?timeout=600&until=waiting_input", nil, *asJSON, false)
		}
		if *asJSON {
			return printJSON(out.Message)
		}
		fmt.Println(out.Message.ID, out.Message.Delivery)
		return nil
	case "auto":
		if msg != "on" && msg != "off" {
			return errors.New("specify on or off")
		}
		return showRun(base, http.MethodPatch, id, "", map[string]bool{"auto_resume": msg == "on"}, *asJSON, *wait)
	case "stop":
		return showRun(base, http.MethodPost, id, "/stop", nil, *asJSON, *wait)
	case "resume":
		return showRun(base, http.MethodPost, id, "/resume", map[string]string{"instruction": msg}, *asJSON, *wait)
	case "result":
		var out struct {
			Result string `json:"result"`
		}
		if err := doJSON(http.MethodGet, base+"/api/runs/"+url.PathEscape(id)+"/result", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(out)
		}
		fmt.Println(out.Result)
		return nil
	default:
		return showRun(base, http.MethodGet, id, "", nil, *asJSON, *wait)
	}
}

func cmdSession(base, sub string, args []string) error {
	fs := flag.NewFlagSet(sub, flag.ContinueOnError)
	title := fs.String("title", "", "room title")
	dir := fs.String("cwd", "", "working directory")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if sub == "agents" {
		var out struct {
			Agents []model.AgentProfile `json:"agents"`
		}
		if err := doJSON(http.MethodGet, base+"/api/agents", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(out.Agents)
		}
		for _, a := range out.Agents {
			fmt.Printf("%s\t%s\t%s\t%s\n", a.ID, a.Name, a.Engine, a.Model)
		}
		return nil
	}
	if fs.NArg() < 1 || sub != "start" && fs.NArg() < 2 {
		return errors.New("check tomo help for required arguments")
	}
	path, method := base+"/api/rooms", http.MethodPost
	body := map[string]any{"title": *title, "work_dir": *dir, "agent_ids": fs.Args()}
	switch sub {
	case "invite":
		path += "/" + url.PathEscape(fs.Arg(0)) + "/members"
		body = map[string]any{"agent_ids": fs.Args()[1:]}
	case "link", "unlink":
		if fs.NArg() != 2 {
			return errors.New("specify two room IDs")
		}
		path += "/" + url.PathEscape(fs.Arg(0)) + "/links"
		method = http.MethodPatch
		body = map[string]any{"room_id": fs.Arg(1), "enabled": sub == "link"}
	case "default":
		if fs.NArg() != 2 {
			return errors.New("specify a room and a member ID or none")
		}
		path += "/" + url.PathEscape(fs.Arg(0))
		method = http.MethodPatch
		member := fs.Arg(1)
		if member == "none" {
			member = ""
		}
		body = map[string]any{"steward_id": member}
	case "budget", "rename":
		path += "/" + url.PathEscape(fs.Arg(0))
		method = http.MethodPatch
		if sub == "budget" {
			n, err := strconv.Atoi(fs.Arg(1))
			if err != nil || fs.NArg() != 2 || n < 0 || n > 32 {
				return errors.New("budget must be 0..32")
			}
			body = map[string]any{"handoff_budget": n}
		} else {
			value := strings.TrimSpace(strings.Join(fs.Args()[1:], " "))
			if value == "" {
				return errors.New("a room title is required")
			}
			body = map[string]any{"title": value}
		}
	case "codex-sandbox":
		if fs.NArg() != 2 || fs.Arg(1) == "workspace-write" && *dir == "" {
			return errors.New("use codex-sandbox <room_id> read-only|workspace-write|full. Workspace-write requires --cwd matching the current directory")
		}
		path += "/" + url.PathEscape(fs.Arg(0)) + "/codex-sandbox"
		method = http.MethodPatch
		body = map[string]any{"mode": fs.Arg(1), "work_dir": *dir}
	case "team":
		path += "/" + url.PathEscape(fs.Arg(0)) + "/team"
		method = http.MethodPatch
		body = map[string]any{"mode": fs.Arg(1)}
	}
	var out struct {
		Room model.Room `json:"room"`
	}
	if err := doJSON(method, path, body, &out); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(out.Room)
	}
	fmt.Println(out.Room.ID, out.Room.Title)
	return nil
}

func cmdWatch(base string, args []string) error {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output event stream as JSON lines")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("specify one room ID")
	}
	id := fs.Arg(0)
	res, err := http.Get(base + "/api/events?room=" + url.QueryEscape(id))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	scanner := bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte, 0, 65536), 32<<20)
	for scanner.Scan() {
		raw, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok {
			continue
		}
		var ev model.StreamEvent
		if json.Unmarshal([]byte(raw), &ev) != nil || ev.RoomID != id {
			continue
		}
		if *asJSON {
			fmt.Println(raw)
			continue
		}
		if ev.Room != nil {
			fmt.Println("["+ev.Room.Status+"]", ev.Room.LastPreview)
		}
		if ev.Message != nil {
			ev.Messages = append(ev.Messages, *ev.Message)
		}
		for _, m := range ev.Messages {
			if m.Status == model.StatusDone || m.Status == model.StatusError {
				fmt.Printf("[%s] %s %s\n", m.AuthorName, m.Content, m.Error)
			}
		}
	}
	return scanner.Err()
}

func showRoom(base, id, view string) error {
	return doJSON(http.MethodPost, base+"/api/rooms/"+url.PathEscape(id)+"/open", map[string]string{"view": view}, nil)
}
func cmdOpen(base string, args []string) error {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	message := fs.String("message", "", "scroll to a message")
	with := fs.String("with", "", "comma-separated child room IDs for tiles or windows")
	view := fs.String("view", "main", "main, side, window, tiles")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("specify a room ID")
	}
	if *with != "" {
		if *message != "" {
			return errors.New("--with and --message cannot be combined")
		}
		if *view != "tiles" && *view != "window" {
			return errors.New("--with requires --view tiles or window")
		}
		ids := strings.Split(*with, ",")
		for i, item := range ids {
			ids[i] = strings.TrimSpace(item)
			if ids[i] == "" {
				return errors.New("empty child room ID")
			}
		}
		return doJSON(http.MethodPost, base+"/api/rooms/"+url.PathEscape(fs.Arg(0))+"/open", map[string]any{"view": *view, "room_ids": ids}, nil)
	}
	if *message != "" {
		return doJSON(http.MethodPost, base+"/api/rooms/"+url.PathEscape(fs.Arg(0))+"/open", map[string]string{"view": *view, "message_id": *message}, nil)
	}
	return showRoom(base, fs.Arg(0), *view)
}

func cmdFind(base string, args []string) error {
	fs := flag.NewFlagSet("find", flag.ContinueOnError)
	room := fs.String("room", "", "one room only")
	limit := fs.Int("limit", 20, "number of results, up to 100")
	asJSON := fs.Bool("json", false, "show JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	q := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if q == "" || *limit < 1 || *limit > 100 {
		return errors.New("provide a search term and a limit of 1..100")
	}
	var res struct {
		Hits []struct {
			RoomID    string `json:"room_id"`
			MessageID string `json:"message_id"`
			RoomTitle string `json:"room_title"`
			Author    string `json:"author"`
			Excerpt   string `json:"excerpt"`
			CreatedAt string `json:"created_at"`
		} `json:"hits"`
	}
	if err := doJSON("POST", base+"/api/search", map[string]any{"room_id": *room, "query": q, "limit": *limit}, &res); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(res.Hits)
	}
	for _, h := range res.Hits {
		fmt.Printf("%s  %s  %s · %s  %s\n", h.RoomID, h.MessageID, h.RoomTitle, h.Author, h.Excerpt)
	}
	return nil
}

func cmdRecent(base string, args []string) error {
	fs := flag.NewFlagSet("recent", flag.ContinueOnError)
	room := fs.String("room", "", "one room only")
	issues := fs.Bool("issues", false, "only outstanding issues, excluding resolved attempts")
	limit := fs.Int("limit", 30, "number of outcomes")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *limit < 1 || *limit > 100 {
		return errors.New("use tomo recent [--issues] [--room <id>] [--limit 1..100]")
	}
	url := fmt.Sprintf("%s/api/outcomes?room_id=%s&issues=%t&limit=%d", base, url.QueryEscape(*room), *issues, *limit)
	var out struct {
		Outcomes []model.Outcome `json:"outcomes"`
	}
	if err := doJSON(http.MethodGet, url, nil, &out); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(out.Outcomes)
	}
	for _, o := range out.Outcomes {
		status := string(o.Status)
		if o.Resolution != "" {
			status += " → " + o.Resolution
		}
		fmt.Printf("%s\t[%s]\t%s\t%s\t%s\t%d tasks / %d jobs / %d issues / %d recovered / %d recovering / %d declined\n", o.ID, status, o.FinishedAt.Local().Format("2006-01-02 15:04"), o.RoomID, o.Title, o.Tasks, o.Jobs, o.Failures, o.Recovered, o.Recovering, o.Declined)
	}
	return nil
}
