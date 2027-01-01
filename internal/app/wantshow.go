package app

// This file is where the window keeps what an agent was asked to show the user
// and couldn't, as they were typing: a line in the bottom bar, and the key that
// goes to what needs them. The window never goes there by itself.

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/acts"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// showFor is how long an offer stays when it isn't taken up. It's checked as the
// bar is drawn and as the key is pressed.
const showFor = 5 * time.Minute

// wantShow is the newest offer, until until. Its act has no name when there's none.
type wantShow struct {
	act   protocol.Act
	until time.Time
}

// keepShow keeps a for the key, and reports whether it can: an action that means
// somewhere else by the time it's taken up, such as going back, isn't kept.
func (m *Model) keepShow(a protocol.Act) bool {
	if m.showWords(a) == "" {
		return false
	}
	m.toShow = wantShow{act: a, until: m.now().Add(showFor)}
	return true
}

// showWords is what a shows, "" for an action that isn't offered.
func (m *Model) showWords(a protocol.Act) string {
	of := func(what string) string { return possessive(cleanWhole(m.projectName(a.Project))) + " " + what }
	switch a.Name {
	case protocol.ActMayGo:
		if t, ok := m.toastTab(a.Tab); ok {
			return m.openedName(t)
		}
	case "session-timeline":
		return possessive(m.actTab(a.Tab)) + " timeline"
	case "record-float":
		return possessive(m.actTab(a.Tab)) + " record"
	case "board", "forum", "notes", "harness":
		return of(a.Name)
	case "project-changes":
		return of("changes")
	case "project-settings":
		return of("settings")
	case acts.Float:
		return of("float")
	case acts.GoToProject:
		return cleanWhole(m.projectName(a.Project))
	case acts.GlobalFloat:
		return "the global float"
	case "top-harness":
		return "the main harness"
	case "notifications", "overview", "settings", "help":
		return "the " + a.Name
	case "catch-up":
		return "what you missed"
	case "who-waits":
		return "who waits for whom"
	}
	return ""
}

// showTab is the tab the offer goes to, "" when it's none of the tabs.
func (m *Model) showTab() string {
	switch a := m.toShow.act; a.Name {
	case protocol.ActMayGo:
		return a.Tab
	case "board", "forum", "notes", "harness":
		return m.fixedTab(a.Project, a.Name)
	}
	return ""
}

// showUp reports whether there's an offer to take up: its time isn't over, its
// tab is open and the user isn't there.
func (m *Model) showUp() bool {
	a := m.toShow.act
	if a.Name == "" || !m.now().Before(m.toShow.until) || m.showWords(a) == "" {
		return false
	}
	tab := m.showTab()
	return tab == "" || tab != m.here()
}

// showKeyed reports whether the key goes to the offer now. The user has asked
// for it, so it's before what waits for them, but not before what's on screen
// with that key on it, or a tab that may stop the others.
func (m *Model) showKeyed() bool {
	here := m.here()
	if r, ok := m.runaway(); ok && r.next(here) != "" {
		return false
	}
	return m.showUp() && m.toastToGo(here) == nil && m.asideAt(func(a asideAsk) bool { return a.q.Tab == here }) < 0
}

// takeShow goes where the offer does.
func (m *Model) takeShow() tea.Cmd {
	a := m.toShow.act
	m.toShow = wantShow{}
	if a.Name == protocol.ActMayGo {
		return m.goToWaitingTab(a.Tab)
	}
	m.leaveCopy()
	m.mode, m.popupShown = modeTab, false
	cmd, why := m.actGo(a)
	if why != "" {
		m.notice = why
	}
	return cmd
}

// showBar is the offer as it fits in room columns: "Builder wants to show you
// Bakery's board ^⇧g go there". Who asks gives way first, then the key.
func (m *Model) showBar(room int, keysShown bool) string {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	what := ansi.Truncate(m.showWords(m.toShow.act), 2*openedNameMax, "…")
	key := ""
	if k := m.keymap.KeyFor(keys.GoToNeedsYou); k != "" && keysShown && m.showKeyed() {
		key = " " + lipgloss.NewStyle().Foreground(m.theme.Focus).Render(shortKey(k)) + muted.Render(" go there")
	}
	by := ansi.Truncate(cleanWhole(m.toShow.act.By), openedNameMax, "…")
	least := min(ansi.StringWidth(what), openedNameMin)
	for _, try := range []struct{ lead, key string }{{by + " wants to show you ", key}, {"go to ", key}, {"go to ", ""}} {
		if left := room - ansi.StringWidth(try.lead+try.key); left >= least {
			return muted.Render(try.lead) + lipgloss.NewStyle().Foreground(m.theme.Text).Render(ansi.Truncate(what, left, "…")) + try.key
		}
	}
	return ""
}
