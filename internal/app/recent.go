package app

// This file is the sessions A was last in: the palette's RECENT rows and the
// previous session key. A visit is a session having had terminal focus, so
// moving through column 2 doesn't count the ones passed on the way.

import (
	"log"
	"slices"

	tea "charm.land/bubbletea/v2"
)

const (
	// recentKept is how many visits are remembered, and recentShown how many
	// the palette lists.
	recentKept  = 20
	recentShown = 5
)

// noteVisit remembers the session in the terminal as the last one visited.
func (m *Model) noteVisit() {
	if m.shell.float != nil || m.shell.focus != BlockTerminal || m.focused == "" || m.nothingOpen() {
		return
	}
	if len(m.recent) > 0 && m.recent[0] == m.focused {
		return
	}
	if t, ok := m.tabInfo(m.focused); !ok || !isSession(t.Kind) {
		return
	}
	m.recent = recentFirst(m.focused, m.recent)
	m.saveRecent()
}

// isSession reports whether a tab of kind is a session rather than a
// project's forum, board or notes.
func isSession(kind string) bool { return kind != "forum" && kind != "board" && kind != "notes" }

// recentFirst is list with id first, once, cut to recentKept.
func recentFirst(id string, list []string) []string {
	out := append([]string{id}, slices.DeleteFunc(slices.Clone(list), func(x string) bool { return x == id })...)
	return out[:min(len(out), recentKept)]
}

// saveRecent writes the visits, merged with what another window has saved:
// this window's first.
func (m *Model) saveRecent() {
	if m.appStatePath == "" {
		return
	}
	st := loadAppState(m.appStatePath)
	st.Recent = mergeRecent(m.recent, st.Recent)
	if err := saveAppState(m.appStatePath, st); err != nil {
		log.Printf("app: saving %s: %v", m.appStatePath, err)
	}
}

// mergeRecent is mine then what else theirs has, cut to recentKept.
func mergeRecent(mine, theirs []string) []string {
	out := slices.Clone(mine)
	for _, id := range theirs {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out[:min(len(out), recentKept)]
}

// recentTabs is the open sessions A was last in, newest first, less the one
// open now.
func (m *Model) recentTabs() []string {
	var out []string
	for _, id := range m.recent {
		if id != m.focused && m.isTab(id) {
			out = append(out, id)
		}
	}
	return out
}

// previousSession goes to the session A was in before this one.
func (m *Model) previousSession() tea.Cmd {
	recent := m.recentTabs()
	if len(recent) == 0 {
		m.notice = "No previous session"
		return nil
	}
	m.viewAgain(recent[0])
	cmd := m.SelectTab(recent[0])
	m.Focus(BlockTerminal)
	return cmd
}
