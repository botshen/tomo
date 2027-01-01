package main

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"tomo.dev/core/internal/observer"
)

// A human-only command. Agent invocations cannot rate a card, opt in,
// change preferences or cause an observer request via their scoped grant.
func cmdObserve(base string, args []string) error {
	fs := flag.NewFlagSet("ysk", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	wait := fs.Bool("wait", false, "wait for an in-flight check")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 || fs.NArg() > 3 || (fs.NArg() == 3 && fs.Arg(1) != "every") {
		return errors.New("use tomo ysk <room_id> [check|status|on|off|every N|more|simpler|less|known|understood|notrelevant|nothelpful|dismiss] [--wait] [--json]")
	}
	endpoint := base + "/api/rooms/" + url.PathEscape(fs.Arg(0)) + "/observer"
	var state observer.State
	refresh := func() error {
		state = observer.State{}
		return doJSON("GET", endpoint, nil, &state)
	}
	if err := refresh(); err != nil {
		return err
	}
	cmd := observer.Command{Action: fs.Arg(1)}
	switch cmd.Action {
	case "", "status", "more", "page":
	case "check", "on", "off":
	case "every":
		n, err := strconv.Atoi(fs.Arg(2))
		if err != nil || n < 1 || n > observer.MaxEvery {
			return errors.New("every must be 1..50")
		}
		cmd.Every = n
	case "simpler", "less", "known", "understood", "notrelevant", "nothelpful", "dismiss":
		if state.Card == nil {
			return errors.New("no active note")
		}
		cmd.CardID = state.Card.ID
	default:
		return errors.New("unknown ysk action")
	}
	if cmd.Action != "" && cmd.Action != "status" && cmd.Action != "more" && cmd.Action != "page" {
		state = observer.State{}
		if err := doJSON("POST", endpoint, cmd, &state); err != nil {
			return err
		}
	}
	until := time.Now().Add(70 * time.Second)
	for *wait && state.Busy != "" && time.Now().Before(until) {
		time.Sleep(400 * time.Millisecond)
		if err := refresh(); err != nil {
			return err
		}
	}
	if *asJSON {
		return printJSON(state)
	}
	fmt.Printf("auto=%t  every=%d  turns=%d\n", state.Enabled, state.Every, state.Turns)
	if cmd.Action == "" || cmd.Action == "status" {
		f := state.Feedback
		fmt.Printf("known=%d  understood=%d  not_relevant=%d  not_helpful=%d  dismissed=%d  discussed=%d\n", f.Known, f.Understood, f.Irrelevant, f.Unhelpful, f.Dismissed, f.Discussed)
	}
	if state.Busy != "" {
		fmt.Println("checking", state.Busy)
	}
	if state.Notice != "" {
		fmt.Println(state.Notice)
	}
	if c := state.Card; c != nil {
		fmt.Printf("[%s] %s\n%s\n%s\n> %s\n", c.Kind, c.Title, c.Body, c.Detail, c.Quote)
	}
	return nil
}
