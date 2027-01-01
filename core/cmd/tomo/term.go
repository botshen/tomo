package main

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode"

	"tomo.dev/core/internal/terminal"
)

var termID = regexp.MustCompile(`^term_[0-9a-f]{24}$`)
var ansiEscapes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-_])`)

func printScreen(data string, raw bool) {
	if !raw {
		data = ansiEscapes.ReplaceAllString(data, "")
		data = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && r != '\n' && r != '\t' {
				return -1
			}
			return r
		}, data)
	}
	fmt.Print(data)
}

type terminalExit int

func (status terminalExit) Error() string {
	return fmt.Sprintf("terminal exited with status %d", status)
}

func waitTerminal(api, id string, timeout int, asJSON bool) error {
	var out struct {
		Terminal terminal.Session `json:"terminal"`
	}
	if err := doJSON("GET", fmt.Sprintf("%s/%s/wait?timeout=%d", api, id, timeout), nil, &out); err != nil {
		return fmt.Errorf("%s: %w", id, err)
	}
	p := out.Terminal
	if asJSON {
		if err := printJSON(p); err != nil {
			return err
		}
	} else {
		fmt.Printf("%s\texit %d\n", p.ID, p.ExitCode)
	}
	if p.ExitCode != 0 {
		return terminalExit(p.ExitCode)
	}
	return nil
}

func cmdTerm(base string, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: tomo term new|exec|wait|ls|open|run|send|capture|watch|interrupt|stop|close|allow")
	}
	action := args[0]
	if action == "--help" || action == "help" || action == "-h" {
		usage()
		return nil
	}
	fs := flag.NewFlagSet("term", flag.ContinueOnError)
	room := fs.String("room", os.Getenv("TOMO_SESSION_ID"), "room ID")
	defaultView := "hidden"
	if action == "open" {
		defaultView = "side"
	}
	view := fs.String("view", defaultView, "side, window or hidden")
	title := fs.String("title", "", "terminal name")
	wait := fs.Bool("wait", false, "return once an exec job exits")
	timeout := fs.Int("timeout", 600, "wait up to this many seconds")
	profile := fs.Bool("profile", false, "load login profile")
	jsonOut := fs.Bool("json", false, "JSON output")
	raw := fs.Bool("raw", false, "include control sequences")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	id := fs.Arg(0)
	text := ""
	if fs.NArg() >= 2 {
		text = strings.Join(fs.Args()[1:], " ")
	}
	if *timeout < 1 || *timeout > 600 || (*wait && action != "exec") {
		return errors.New("use --wait with exec and set --timeout to 1..600 seconds")
	}
	if action == "exec" {
		text = strings.Join(fs.Args(), " ")
		id = ""
		if strings.TrimSpace(text) == "" || *profile {
			return errors.New("provide a /bin/sh command after -- without --profile")
		}
	}
	if (action == "send" || action == "run") && text == "" {
		return errors.New("provide terminal input after the ID")
	}
	if action == "new" {
		action = "start"
	}
	if action == "ls" {
		action = "list"
	}
	if action != "exec" && action != "start" && action != "list" && action != "allow" && !termID.MatchString(id) {
		return errors.New("provide a valid terminal ID")
	}
	if os.Getenv("TOMO_GRANT") != "" {
		switch action {
		case "start", "exec", "list", "open", "run", "send", "interrupt", "capture", "stop":
			if *profile || *wait || *room != os.Getenv("TOMO_SESSION_ID") {
				return errors.New("terminal settings are controlled by Tomo")
			}
			return printAgentTool(base, "tomo_terminal", map[string]string{"action": action, "id": id, "text": text, "title": *title})
		default:
			return errors.New("unsupported in an AI assignment")
		}
	}
	api := base + "/api/terminals"
	path := api + "/" + id
	switch action {
	case "wait":
		return waitTerminal(api, id, *timeout, *jsonOut)
	case "start", "exec":
		if *room == "" {
			return errors.New("specify --room <room_id>")
		}
		if *view == "hidden" {
			*view = ""
		}
		var out struct {
			Terminal terminal.Session `json:"terminal"`
		}
		body := map[string]any{"room_id": *room, "title": *title, "profile": *profile, "view": *view}
		start := api
		if action == "exec" {
			start += "/exec"
			body["command"] = text
		}
		if err := doJSON("POST", start, body, &out); err != nil {
			return err
		}
		if *wait {
			return waitTerminal(api, out.Terminal.ID, *timeout, *jsonOut)
		}
		if *jsonOut {
			return printJSON(out.Terminal)
		}
		fmt.Println(out.Terminal.ID)
	case "list":
		var out struct {
			Terminals []terminal.Session `json:"terminals"`
			Allowed   bool               `json:"allowed"`
		}
		if err := doJSON("GET", api+"?room="+url.QueryEscape(*room), nil, &out); err != nil {
			return err
		}
		if *jsonOut {
			return printJSON(out)
		}
		for _, term := range out.Terminals {
			state := "running"
			if term.Ended {
				state = fmt.Sprintf("exit %d", term.ExitCode)
			}
			fmt.Printf("%s\t%s\t%s\t%s\n", term.ID, term.RoomID, state, term.Title)
		}
	case "allow":
		if *room == "" || (id != "on" && id != "off" && id != "ask") {
			return errors.New("usage: tomo term allow ask|on|off --room <room_id>")
		}
		return doJSON("PATCH", api+"/access", map[string]any{"room_id": *room, "enabled": id != "off", "ask": id == "ask"}, nil)
	case "open":
		return doJSON("POST", path+"/open", map[string]string{"view": *view}, nil)
	case "send", "run", "interrupt":
		if action == "run" {
			text += "\r"
		}
		if action == "interrupt" {
			text = "\x03"
		}
		return doJSON("POST", path+"/input", map[string]string{"data": text}, nil)
	case "capture", "watch":
		var frame terminal.Frame
		if err := doJSON("GET", path+"/capture", nil, &frame); err != nil {
			return err
		}
		for {
			if *jsonOut {
				if err := printJSON(frame); err != nil {
					return err
				}
			} else {
				printScreen(frame.Data, *raw)
			}
			if frame.Ended || action == "capture" {
				break
			}
			var next struct {
				Frames []terminal.Frame `json:"frames"`
			}
			for len(next.Frames) == 0 {
				if err := doJSON("POST", api+"/watch", map[string]any{"cursors": map[string]int64{id: frame.Next}}, &next); err != nil {
					return err
				}
			}
			frame = next.Frames[0]
			if frame.Missing {
				return terminal.ErrMissing
			}
		}
	case "stop":
		return doJSON("POST", path+"/stop", nil, nil)
	case "close":
		return doJSON("DELETE", path, nil, nil)
	default:
		return errors.New("unknown terminal action")
	}
	return nil
}
