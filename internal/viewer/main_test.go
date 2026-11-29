package viewer

import (
	"os"
	"testing"
)

// TestMain drops the person's $PITBOARD_IME_OFF before any test runs: many
// tests close an editor or a field, which runs it, and the person's command
// presses real keys on their machine. Tests that want it set it themselves
// with t.Setenv (see ime_test.go).
func TestMain(m *testing.M) {
	os.Unsetenv("PITBOARD_IME_OFF")
	os.Exit(m.Run())
}
