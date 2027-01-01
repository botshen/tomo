package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"strings"

	"tomo.dev/core/internal/runtime"
)

func agentTool(base, name string, args any) (json.RawMessage, error) {
	var out json.RawMessage
	err := doJSON("POST", base+"/api/agent/tools", map[string]any{"name": name, "arguments": args}, &out)
	return out, err
}

func printAgentTool(base, name string, args any) error {
	reply, err := agentTool(base, name, args)
	if err != nil {
		return err
	}
	return printJSON(reply)
}

func cmdAgent(base, sub string, args []string) error {
	if os.Getenv("TOMO_GRANT") == "" {
		return errors.New("this command needs an active Tomo assignment")
	}
	switch sub {
	case "verify", "retry", "handoff", "checkpoint":
		if len(args) != 1 || !json.Valid([]byte(args[0])) || !strings.HasPrefix(strings.TrimSpace(args[0]), "{") {
			return errors.New("supply one JSON object for this tool")
		}
		return printAgentTool(base, "tomo_"+sub, json.RawMessage(args[0]))
	}
	if sub == "tasks" {
		fs := flag.NewFlagSet("tasks", flag.ContinueOnError)
		view := fs.String("view", "side", "how to display an owned task")
		if err := parseFlags(fs, args); err != nil {
			return err
		}
		action := fs.Arg(0)
		input := map[string]any{"action": action}
		switch action {
		case "list", "sessions":
			if fs.NArg() != 1 {
				return errors.New("use tomo tasks list or sessions")
			}
		case "update":
			if fs.NArg() != 2 {
				return errors.New("use tomo tasks update <message_id>")
			}
			input["message_id"] = fs.Arg(1)
		case "results":
			if fs.NArg() > 2 {
				return errors.New("use tomo tasks results [run_id]")
			}
			if fs.NArg() == 2 {
				input["run_id"] = fs.Arg(1)
			}
		case "continuation":
			if fs.NArg() != 2 || fs.Arg(1) != "on" && fs.Arg(1) != "off" {
				return errors.New("use tomo tasks continuation on|off")
			}
			input["auto_resume"] = fs.Arg(1) == "on"
		case "inspect", "open", "stop":
			if action == "open" && fs.NArg() > 2 {
				if *view != "tiles" && *view != "window" {
					return errors.New("use --view tiles or window to open multiple tasks")
				}
				input["view"] = *view
				input["run_ids"] = fs.Args()[1:]
				break
			}
			if fs.NArg() != 2 {
				return errors.New("specify a task ID")
			}
			input["run_id"] = fs.Arg(1)
			if action == "open" {
				input["view"] = *view
			}
		default:
			return errors.New("use tomo tasks list, sessions, results, update, continuation, inspect, open, or stop")
		}
		return printAgentTool(base, "tomo_tasks", input)
	}
	if sub == "ask" && len(args) > 0 {
		return printAgentTool(base, "tomo_ask_user", map[string]string{"question": strings.Join(args, " ")})
	}
	if sub == "relay" && len(args) >= 2 {
		steer, wait := args[0] == "--steer", args[0] == "--wait"
		if steer || wait {
			args = args[1:]
		}
		if len(args) < 2 {
			return errors.New("specify a recipient and message")
		}
		return printAgentTool(base, "tomo_send", map[string]any{"to": args[0], "message": strings.Join(args[1:], " "), "steer": steer, "wait": wait})
	}
	return errors.New("specify a question or a recipient and message")
}

// The stdio server has no account access of its own. An active, in-memory
// assignment capability must be supplied by the spawning runtime.
func serveMCP(base string, in io.Reader, out io.Writer) error {
	if os.Getenv("TOMO_GRANT") == "" {
		return errors.New("MCP is only available inside an active Tomo assignment")
	}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	encoder := json.NewEncoder(out)
	for scanner.Scan() {
		var rpc struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				ProtocolVersion string          `json:"protocolVersion"`
				Name            string          `json:"name"`
				Arguments       json.RawMessage `json:"arguments"`
			} `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &rpc); err != nil {
			if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "invalid JSON"}}); err != nil {
				return err
			}
			continue
		}
		if len(rpc.ID) == 0 {
			continue
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": rpc.ID}
		switch rpc.Method {
		case "initialize":
			version := rpc.Params.ProtocolVersion
			switch version {
			case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
			default:
				version = "2025-06-18"
			}
			reply["result"] = map[string]any{"protocolVersion": version, "serverInfo": map[string]any{"name": "tomo", "version": "0.6.0"}, "capabilities": map[string]any{"tools": map[string]any{}}}
		case "ping":
			reply["result"] = map[string]any{}
		case "tools/list":
			var specs []map[string]any
			for _, tool := range runtime.SessionTools(os.Getenv("TOMO_TERMINAL_ENABLED") == "true") {
				specs = append(specs, map[string]any{"name": tool.Name, "description": tool.Description, "inputSchema": tool.Schema})
			}
			reply["result"] = map[string]any{"tools": specs}
		case "tools/call":
			msg, err := agentTool(base, rpc.Params.Name, rpc.Params.Arguments)
			text := string(msg)
			if err != nil {
				text = err.Error()
			}
			reply["result"] = map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "isError": err != nil}
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "unsupported method"}
		}
		if err := encoder.Encode(reply); err != nil {
			return err
		}
	}
	return scanner.Err()
}
