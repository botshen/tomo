package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
)

// The test binary acts as a separate stdio server. It cannot run a real CLI.
func TestCodexProcessHelper(t *testing.T) {
	if os.Getenv("TOMO_TEST_RPC") != "1" {
		t.Skip("subprocess only")
	}
	scanner := bufio.NewScanner(os.Stdin)
	ready := false
	count := 0
	var first string
	send := func(method, thread, text string) {
		fmt.Printf(`{"method":"%s","params":{"threadId":"%s","delta":"%s","turn":{"status":"completed"}}}`+"\n", method, thread, text)
	}
	finish := func(id string) {
		send("item/reasoning/textDelta", id, "thinking")
		send("item/agentMessage/delta", id, id)
		send("turn/completed", id, "")
	}
	for scanner.Scan() {
		var msg struct {
			ID     int
			Method string
			Params struct {
				ThreadID, TurnID string
				Input            []struct{ Text string }
			}
		}
		if json.Unmarshal(scanner.Bytes(), &msg) != nil {
			os.Exit(2)
		}
		reply := func(result string) { fmt.Printf(`{"id":%d,"result":%s}`+"\n", msg.ID, result) }
		switch msg.Method {
		case "initialize":
			reply("{}")
		case "initialized":
			ready = true
		case "thread/start":
			if !ready {
				os.Exit(3)
			}
			count++
			reply(fmt.Sprintf(`{"thread":{"id":"thread%d"}}`, count))
		case "turn/start":
			text := msg.Params.Input[0].Text
			id := msg.Params.ThreadID
			if strings.Contains(text, "evict") {
				fmt.Printf(`{"id":%d,"error":{"message":"evicted"}}`+"\n", msg.ID)
				continue
			}
			reply(`{"turn":{"id":"turn1"}}`)
			switch {
			case strings.Contains(text, "crash"):
				os.Exit(4)
			case strings.Contains(text, "stall"):
				send("item/agentMessage/delta", id, "started")
			case strings.Contains(text, "parallel"):
				if first == "" {
					first = id
					continue
				}
				finish(id)
				finish(first)
				first = ""
			default:
				finish(id)
			}
		case "turn/interrupt":
			if msg.ID == 0 || msg.Params.ThreadID == "" || msg.Params.TurnID != "turn1" {
				os.Exit(5)
			}
			if err := os.WriteFile(os.Getenv("TOMO_TEST_INTERRUPT"), []byte(msg.Params.ThreadID), 0600); err != nil {
				os.Exit(6)
			}
			reply("{}")
		default:
			os.Exit(7)
		}
	}
	os.Exit(0)
}

func testCodexProcess(t *testing.T) *codexAppClient {
	t.Helper()
	c := newCodexAppClient()
	c.command = func() (*exec.Cmd, error) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCodexProcessHelper$")
		cmd.Env = append(os.Environ(), "TOMO_TEST_RPC=1")
		return cmd, nil
	}
	t.Cleanup(c.resetProcess)
	return c
}

func runTestTurn(ctx context.Context, c *codexAppClient, room, prompt string) (string, error) {
	var text string
	_, err := c.RunTurn(ctx, Request{Room: model.Room{ID: room}, Prompt: prompt}, func(ch Chunk) { text += ch.TextDelta })
	return text, err
}

func TestCodexConcurrentRoomsAndThreadReuse(t *testing.T) {
	c := testCodexProcess(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	type response struct {
		room, text string
		err        error
	}
	results := make(chan response, 2)
	for _, room := range []string{"A", "B"} {
		go func() { text, err := runTestTurn(ctx, c, room, "parallel"); results <- response{room, text, err} }()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.text == b.text || a.text == "" || b.text == "" {
		t.Fatalf("mixed or missing replies: %+v %+v", a, b)
	}
	for _, r := range []response{a, b} {
		text, err := runTestTurn(ctx, c, r.room, "again")
		if err != nil || text != r.text {
			t.Fatalf("lost room thread: %q %v", text, err)
		}
	}
}

func TestCodexEvictionAndCrashRecovery(t *testing.T) {
	c := testCodexProcess(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	for _, tc := range []struct{ prompt, want string }{{"start", "thread1"}, {"evict", ""}, {"retry", "thread2"}, {"crash", ""}, {"restart", "thread1"}} {
		text, err := runTestTurn(ctx, c, "A", tc.prompt)
		if text != tc.want || (err != nil) != (tc.want == "") || ctx.Err() != nil {
			t.Fatalf("%s: %q %v", tc.prompt, text, err)
		}
	}
}

func TestCodexCancellationInterruptsAndDiscardsThread(t *testing.T) {
	marker := t.TempDir() + "/interrupt"
	t.Setenv("TOMO_TEST_INTERRUPT", marker)
	c := testCodexProcess(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	turn, stop := context.WithCancel(ctx)
	defer stop()
	_, err := c.RunTurn(turn, Request{Prompt: "stall"}, func(ch Chunk) {
		if ch.TextDelta == "started" {
			stop()
		}
	})
	id, _ := os.ReadFile(marker)
	if !errors.Is(err, context.Canceled) || string(id) != "thread1" {
		t.Fatalf("interrupt %q, err %v", id, err)
	}
	if text, err := runTestTurn(ctx, c, "", "again"); err != nil || text != "thread2" {
		t.Fatalf("reused canceled thread: %q %v", text, err)
	}
}

func TestCodexRPCTimeoutRemovesPending(t *testing.T) {
	c := newCodexAppClient()
	c.stdin = new(rpcBuffer)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	_, err := c.call(ctx, "stall", nil)
	if !errors.Is(err, context.DeadlineExceeded) || len(c.pending) != 0 {
		t.Fatalf("pending timeout: %v", err)
	}
}
