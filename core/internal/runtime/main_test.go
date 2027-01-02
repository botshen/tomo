package runtime

import (
	"os"
	"testing"
)

// Keep direct API tests on the built-in loop regardless of a locally
// installed Pi. Bridge tests opt back in with t.Setenv.
func TestMain(m *testing.M) {
	_ = os.Setenv("TOMO_OPENAI_HARNESS", "chat")
	os.Exit(m.Run())
}
