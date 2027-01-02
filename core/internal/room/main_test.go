package room

import (
	"os"
	"testing"
)

// Direct API members bound to a workspace would otherwise be routed through a
// locally installed Pi, making these scheduler tests depend on the machine.
func TestMain(m *testing.M) {
	_ = os.Setenv("TOMO_OPENAI_HARNESS", "chat")
	os.Exit(m.Run())
}
