package runtime

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
)

type permissionOutput struct{ bytes.Buffer }

func (*permissionOutput) Close() error { return nil }

func TestACPPermissionRespectsEffectiveAccessAndSanitizesFailures(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		restricted            bool
		kind, options, reason string
	}{
		{"old delegated", true, "execute", "allow_once", "已拒绝执行命令"},
		{"trusted delegated", false, "execute", "allow_once", ""},
		{"read", true, "read", "allow_once", ""},
		{"no one-shot for read", true, "read", "allow_always", "没有为读取文件提供可用的授权选项"},
		{"no allow option", false, "execute", "reject_once", "没有为执行命令提供可用的授权选项"},
		{"unknown kind", true, "hidden-payload", "allow_once", "已拒绝工具操作"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newACPClient("unused")
			c.restricted = tc.restricted
			sink := &permissionOutput{}
			c.stdin = sink
			turn := &acpTurnState{}
			c.turns["here"] = turn
			raw := []byte(`{"sessionId":"here","toolCall":{"kind":"` + tc.kind + `","title":"hidden-title","args":{"text":"hidden-args"}},"options":[{"kind":"` + tc.options + `","optionId":"chosen"}]}`)
			c.handleServerRequest(json.RawMessage("5"), "session/request_permission", raw)
			if tc.reason == "" {
				if turn.denial != "" || !strings.Contains(sink.String(), `"optionId":"chosen"`) {
					t.Fatal("operation not allowed")
				}
			} else if !strings.Contains(turn.denial, tc.reason) || strings.Contains(turn.denial, "hidden") || !strings.Contains(sink.String(), `"outcome":"cancelled"`) {
				t.Fatal("permission error not actionable or unsafe")
			}
			sink.Reset()
			delete(c.turns, "here")
			c.handleServerRequest(json.RawMessage("6"), "session/request_permission", raw)
			if !strings.Contains(sink.String(), `"outcome":"cancelled"`) {
				t.Fatal("stale grant used")
			}
		})
	}
}

func TestSharedToolPolicyReplacesOnlyAutomaticDelegatedRestriction(t *testing.T) {
	req := Request{Room: model.Room{WorkDir: t.TempDir(), CodexSandbox: "read-only", Delegated: true}, Team: &Team{ParentID: "parent"}}
	assert := func(mode string, readOnly bool) {
		t.Helper()
		_, actual, err := codexWorkspace(req)
		if err != nil || actual != mode || analysisOnly(req) != readOnly {
			t.Fatal(actual, err)
		}
	}
	assert("read-only", true)
	req.Room.SharedTools = true
	assert("danger-full-access", false)
	req.Room.CopyBase = "pinned"
	assert("read-only", true)
	req.WritableCopy = true
	req.Room.CopyReady = true
	assert("workspace-write", false)
	req.WritableCopy = false
	req.Room = model.Room{WorkDir: t.TempDir(), CodexSandbox: "read-only"}
	req.Team = nil
	assert("read-only", false)
}

func TestContinuationsIncludeEachNoteOnceAndKeepVisibleSources(t *testing.T) {
	req := Request{Room: model.Room{ID: "chat"}, Team: &Team{CanDelegate: true},
		Prompt:   "[source req] goal-text\n[source extra] note-text",
		Included: []string{"req", "extra"},
		History: []model.Message{
			{RoomID: "chat", ID: "req", Content: "goal-text", AuthorKind: "user", Status: model.StatusDone},
			{RoomID: "chat", ID: "extra", Content: "note-text", AuthorKind: "user", Status: model.StatusDone, Delivery: "restarted"},
		}}
	for _, after := range []string{"", "req", "extra"} {
		p := composePrompt(req, after)
		if strings.Contains(p, "Conversation updates") || strings.Count(p, "goal-text") != 1 || strings.Count(p, "note-text") != 1 {
			t.Fatal(p)
		}
	}
	if refs := DelegationSources(req); len(refs) != 2 {
		t.Fatal("unable to select received messages")
	}
	req.History = append(req.History, model.Message{RoomID: "chat", ID: "peer", Content: "other-message", AuthorKind: "relay", Status: model.StatusDone})
	if p := composePrompt(req, ""); strings.Count(p, "other-message") != 1 || !strings.Contains(p, "[source peer]") {
		t.Fatal("lost unrelated current source")
	}
}
