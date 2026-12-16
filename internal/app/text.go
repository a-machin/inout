package app

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/charmbracelet/x/ansi"
)

// This file is text made to fit: cleaned of escape codes, and padded or cut
// to a width in cells.

// cleanLine is a plugin's text as one line with no escape codes or control
// characters, whatever the server let through.
func cleanLine(s string) string { return claude.OneLine(ansi.Strip(s)) }

// cleanWhole is text from a plugin, Claude or a program's command line as
// one line with no escape codes or control characters, never cut.
func cleanWhole(s string) string { return claude.OneLineWhole(ansi.Strip(s)) }

// fitStyled pads or cuts a styled row to exactly width cells, padding with bg.
func fitStyled(s string, width int, bg lipgloss.Style) string {
	if width <= 0 {
		return ""
	}
	s = ansi.Truncate(s, width, "…")
	return s + bg.Render(strings.Repeat(" ", max(width-ansi.StringWidth(s), 0)))
}

// fit pads or cuts s to exactly width cells.
func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = ansi.Truncate(s, width, "…")
	return s + strings.Repeat(" ", width-ansi.StringWidth(s))
}

// folder is cwd for a row: ~ for home, and shortened from the
// left to width cells.
func folder(cwd, home string, width int) string {
	if home != "" && (cwd == home || strings.HasPrefix(cwd, home+"/")) {
		cwd = "~" + cwd[len(home):]
	}
	if ansi.StringWidth(cwd) <= width {
		return cwd
	}
	return "…" + ansi.TruncateLeft(cwd, ansi.StringWidth(cwd)-width+1, "")
}
