package app

// This file is the popup beside the highlighted tab in tab bar mode: a box
// to the right of the bar, level with the tab, spelling out in sentences
// what the bar's symbols for it mean. Nothing is dimmed and it takes no keys;
// it follows the highlight and goes when tab bar mode ends.

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// cleanWhole is text from a plugin, Claude or a program's command line as
// one line with no escape codes or control characters, never cut.
func cleanWhole(s string) string { return claude.OneLineWhole(ansi.Strip(s)) }

// runningCommand is the whole command a tab runs, or "" when nothing runs
// in it (an idle shell) or the server hasn't said.
func runningCommand(tab protocol.TabInfo) string {
	if !tab.Running {
		return ""
	}
	return cleanWhole(tab.Command)
}
