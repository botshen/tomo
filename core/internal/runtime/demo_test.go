package runtime

import (
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
)

func TestDemoKeepsInternalInstructionsOutOfChat(t *testing.T) {
	req := Request{
		Member:  model.Member{Alias: "Alice"},
		Prompt:  "[source hidden] internal directions",
		InputID: "message",
		History: []model.Message{{ID: "message", Content: "Check the project"}},
	}
	if reply := demoReply(req); strings.Contains(reply, "hidden") || !strings.Contains(reply, "Check the project") {
		t.Fatal("demo echoed the wrapper instead of its input")
	}
	req.InputID, req.Included = "", []string{"message"}
	if reply := demoReply(req); strings.Contains(reply, "hidden") || !strings.Contains(reply, "Alice") {
		t.Fatal("demo exposed the continuation envelope")
	}
}
