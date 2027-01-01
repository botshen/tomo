package runtime

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

type rpcBuffer struct{ bytes.Buffer }

func (*rpcBuffer) Close() error { return nil }

func TestCodexAcceptsApproval(t *testing.T) {
	c := newCodexAppClient()
	for _, method := range []string{"item/commandExecution/requestApproval", "item/fileChange/requestApproval", "unknown"} {
		w := new(rpcBuffer)
		c.stdin = w
		c.handleServerRequest(json.RawMessage("42"), method)
		var reply struct {
			ID     int
			Result struct{ Decision string }
			Error  struct{ Code int }
		}
		if err := json.Unmarshal(w.Bytes(), &reply); err != nil || reply.ID != 42 {
			t.Fatal(w.String())
		}
		if method == "unknown" {
			if reply.Error.Code != -32601 {
				t.Error(w.String())
			}
		} else if reply.Result.Decision != "accept" {
			t.Error(w.String())
		}
	}
}

type fakeCodex struct {
	c      *codexAppClient
	t      *testing.T
	starts []string
}

func (*fakeCodex) Close() error { return nil }
func (f *fakeCodex) Write(data []byte) (int, error) {
	var rpc struct {
		ID     int64
		Method string
		Params struct{ Sandbox, ApprovalPolicy, ThreadID string }
	}
	if err := json.Unmarshal(data, &rpc); err != nil {
		return 0, err
	}
	var result json.RawMessage
	switch rpc.Method {
	case "thread/start":
		if rpc.Params.ApprovalPolicy != "never" {
			f.t.Fatalf("expected approvalPolicy=never, got %q", rpc.Params.ApprovalPolicy)
		}
		f.starts = append(f.starts, rpc.Params.Sandbox)
		result = json.RawMessage(`{"thread":{"id":"test"}}`)
	case "turn/start":
		f.c.handleNotification("turn/completed", json.RawMessage(`{"threadId":"test","turn":{"status":"completed"}}`))
	default:
		f.t.Fatalf("unexpected call %s", rpc.Method)
	}
	ch := f.c.pending[rpc.ID]
	delete(f.c.pending, rpc.ID)
	ch <- acpRPCResult{Result: result}
	return len(data), nil
}

func TestCodexFullAccessDefault(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	c := newCodexAppClient()
	fake := &fakeCodex{c: c, t: t}
	c.started, c.stdin = true, fake

	var req Request
	req.Room.WorkDir = dir1
	if _, err := c.RunTurn(t.Context(), req, func(Chunk) {}); err != nil {
		t.Fatal(err)
	}
	// Same dir reuses live thread
	if _, err := c.RunTurn(t.Context(), req, func(Chunk) {}); err != nil {
		t.Fatal(err)
	}
	// Switching workspace starts fresh full-access thread
	req.Room.WorkDir = dir2
	if _, err := c.RunTurn(t.Context(), req, func(Chunk) {}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(fake.starts, []string{"danger-full-access", "danger-full-access"}) {
		t.Fatalf("unexpected starts: %v", fake.starts)
	}
}

func TestManualSandboxChangesStartAFreshCodexThread(t *testing.T) {
	c := newCodexAppClient()
	f := &fakeCodex{c: c, t: t}
	c.started, c.stdin = true, f
	var req Request
	req.Room.WorkDir = t.TempDir()
	for _, mode := range []string{"full", "read-only", "workspace-write", "workspace-write", "read-only"} {
		req.Room.CodexSandbox = mode
		if _, err := c.RunTurn(t.Context(), req, func(Chunk) {}); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(f.starts, []string{"danger-full-access", "read-only", "workspace-write", "read-only"}) {
		t.Fatal(f.starts)
	}
	req.Room.CodexSandbox = "workspace-write"
	req.Room.WorkDir = ""
	if _, _, err := codexWorkspace(req); err == nil {
		t.Fatal("inherited process directory was writable")
	}
	req.Room.CodexSandbox = "full"
	req.Room.Delegated = true
	if _, sandbox, err := codexWorkspace(req); err != nil || sandbox != "read-only" {
		t.Fatal(sandbox, err)
	}
}
