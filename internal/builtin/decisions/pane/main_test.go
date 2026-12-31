package pane

import (
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// TestMain keeps the tests away from the store of the InOut they are run in: a
// throwaway InOut's tab sets INOUT_DECISIONS_DIR, and store.Root would use it.
// A test that wants it sets it itself.
func TestMain(m *testing.M) {
	os.Unsetenv("INOUT_DECISIONS_DIR")
	// A long wait returns nothing, as if the next key came first. Every other
	// command is waited for however busy the machine is (runCmds, press).
	later = func(d time.Duration, f func(time.Time) tea.Msg) tea.Cmd {
		if d >= 200*time.Millisecond {
			return func() tea.Msg { return nil }
		}
		return tea.Tick(d, f)
	}
	os.Exit(m.Run())
}
