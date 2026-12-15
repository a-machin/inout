package app

// This file is the Session block, column 2 under the list: what the open
// session is and what it's doing. 1E fills it; until then it's the
// session's name, role and state.

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// sessionBlock is the Session block.
type sessionBlock struct{ emptyBlock }

func newSessionBlock() *sessionBlock { return &sessionBlock{} }

func (*sessionBlock) Title(m *Model) (left, right string) { return "SESSION", "" }

// Rows is nine rows inside the border, for 1E's details of the session.
func (*sessionBlock) Rows(m *Model, w, avail int) int { return 11 }

// Focusable is when the columns show and Everything isn't picked: column 2
// has no Session block then.
func (b *sessionBlock) Focusable(m *Model) bool {
	return b.emptyBlock.Focusable(m) && m.shell.scope != ScopeEverything
}

// View is the open session's name, its role's label after a dot when it
// has one, and what it's doing.
func (*sessionBlock) View(m *Model, w, h int, focused bool) string {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	t, ok := m.openTab()
	if !ok {
		return " " + muted.Render("Nothing open")
	}
	name := " " + lipgloss.NewStyle().Foreground(m.theme.Text).Bold(true).Render(cleanLine(t.Name))
	if t.RoleLabel != "" {
		name += muted.Render(" · " + cleanLine(t.RoleLabel))
	}
	lines := []string{name}
	if s := sessionState(t.State, t.NeedsYou != "", t.Kind); s != "" {
		lines = append(lines, " "+muted.Render(s))
	}
	return strings.Join(lines, "\n")
}

// sessionState is a session's state in words: its Claude working, needing
// A or done, or a plain shell; "" for anything else (a Claude doing none
// of those, the forum).
func sessionState(state string, needsYou bool, kind string) string {
	switch {
	case state == "needs_you" || needsYou:
		return "● needs you"
	case state == "working":
		return "◌ working"
	case state == "done":
		return "✓ done"
	case kind == "shell":
		return "plain shell"
	}
	return ""
}
