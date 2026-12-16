package app

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A tab's command is said as one line with no escape codes, and only while
// it runs.
func TestRunningCommand(t *testing.T) {
	tab := protocol.TabInfo{ID: "a", Name: "sh", Kind: "shell", Running: true, Command: "printf '\x1b[31mred\x1b[0m\nnext\a'"}
	if got, want := runningCommand(tab), "printf 'red next'"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	tab.Running = false
	if got := runningCommand(tab); got != "" {
		t.Errorf("an idle shell runs %q", got)
	}
}
