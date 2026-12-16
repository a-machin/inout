package app

// This file is the bottom bar's hints: the buttons it shows, how they're
// drawn and where, so a click lands on the hint drawn there, and what a
// click on one does. strip.go draws them from here, so the two can't
// drift apart.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// hintSep goes between two hints in the bottom bar.
const hintSep = " · "

// barHints are the bottom bar's buttons in its usual state: the open
// float's, else the focused block's, or the terminal's while it has focus.
func (m *Model) barHints() []Hint {
	if f := m.shell.float; f != nil {
		return f.Hints(m)
	}
	if b := m.blockAt(m.shell.focus); b != nil {
		return b.Hints(m)
	}
	return m.terminalHints()
}

// hintsShown reports whether the bottom bar shows its hints now: in its
// usual state (stripSpecial isn't), with the prefix not waiting (its line
// stands in for them) and keyHints on.
func (m *Model) hintsShown() bool {
	return !m.stripSpecial() && m.mode != modePrefix && m.set.KeyHints
}

// hintsText is the hints as the bottom bar draws them: each key in the
// accent colour then its label, muted, with hintSep between.
func (m *Model) hintsText() string {
	keyStyle := lipgloss.NewStyle().Foreground(m.theme.Accent)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	var buttons []string
	for _, h := range m.barHints() {
		buttons = append(buttons, keyStyle.Render(h.Key)+" "+muted.Render(h.Label))
	}
	return strings.Join(buttons, muted.Render(hintSep))
}

// hintsFrom is the bar column the hints start at: after the notice and
// the two spaces strip puts after it, else at the bar's left.
func (m *Model) hintsFrom() int {
	notice := m.barNotice()
	if notice == "" {
		return 0
	}
	return ansi.StringWidth(notice) + 2
}

// hintAt is the hint drawn at window column x of the bottom bar, its key
// or its label (the separators between are no hint's); false when the bar
// shows no hints or x is on none.
func (m *Model) hintAt(x int) (Hint, bool) {
	if !m.hintsShown() {
		return Hint{}, false
	}
	bar := m.shellLayout().Bar
	if x < bar.X || x >= bar.X+bar.W {
		return Hint{}, false
	}
	at := bar.X + m.hintsFrom()
	for _, h := range m.barHints() {
		w := ansi.StringWidth(h.Key + " " + h.Label)
		if x >= at && x < at+w {
			return h, true
		}
		at += w + ansi.StringWidth(hintSep)
	}
	return Hint{}, false
}

// badgeCommandAt is the plugin command of the badge drawn at window
// column x of the bottom bar, from the positions barRow drew them at;
// false when x is on no badge or the badge has no command (a strip
// decoration's).
func (m *Model) badgeCommandAt(x int) (string, bool) {
	bar := m.shellLayout().Bar
	_, spans := m.barRow()
	for _, sp := range spans {
		if at := bar.X + sp.x; x >= at && x < at+sp.w {
			return sp.cmd, sp.cmd != ""
		}
	}
	return "", false
}

// runHint runs hint h's action, as its key would: through the focused
// block's Do first, then the shell's and the window's actions. A hint with
// no action (j/k move: two keys) does nothing. The click itself never
// moves focus; the action may (esc back goes to the terminal). A float's
// hints are the window's actions: the block under it isn't asked.
func (m *Model) runHint(h Hint) tea.Cmd {
	if h.Action == "" {
		return nil
	}
	if m.shell.float != nil {
		return m.do(h.Action)
	}
	if b := m.blockAt(m.shell.focus); b != nil {
		return m.listAction(b, h.Action, 1)
	}
	return m.do(h.Action)
}
