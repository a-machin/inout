package app

// This file gets A to the tabs that need them: the toast, a two-line card at
// the top centre of the tab area saying what just happened on another tab
// (or what a plugin says), and the action that goes to what needs A. A toast
// never takes keys or dims anything, and has no key of its own.

import (
	"cmp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// toastFor is how long a toast shows.
const toastFor = 4 * time.Second

// toastWidth is the widest a toast gets, edge included, and toastMargin the
// columns of the tab area it leaves free.
const (
	toastWidth  = 60
	toastMargin = 4
)

// toastMinWidth is the narrowest a toast is drawn; in a narrower tab area
// there is none.
const toastMinWidth = 14

// What a toast says happened.
const (
	toastNeedsYou = "needs_you"
	toastFlagged  = "flagged"
	toastDone     = "done"
	toastPlugin   = "plugin"
	toastNote     = "note" // the line Claude flagged the tab the window is on with
)

// toast is what happened on tab (needs you, flagged with line, done, or a
// plugin's line from plugin), shown until until. A plugin's toast may have
// no tab.
type toast struct {
	tab, kind, line, plugin string
	until                   time.Time
}

// noteFor is how long a note (a toast for the tab the window is on) shows.
const noteFor = 6 * time.Second

// noteArrived shows the line Claude flagged the focused tab with (inout
// look) as a toast, replacing any showing, and takes it down after noteFor.
func (m *Model) noteArrived(msg protocol.Message) tea.Cmd {
	m.toast = &toast{tab: msg.Tab, kind: toastNote, line: claude.OneLine(msg.Text), until: m.now().Add(noteFor)}
	return tea.Tick(noteFor, func(time.Time) tea.Msg { return toastGoneMsg{} })
}

// toastGoneMsg comes toastFor after a toast arrived, to take it down.
type toastGoneMsg struct{}

// toastChanges puts up a toast when a tab this window isn't on (or its
// float) has just come to need A, been flagged or finished, by comparing
// the tabs now with old. A newer toast replaces the one showing. A tab that
// is new to the window has no toast.
func (m *Model) toastChanges(old []protocol.TabInfo) {
	was := map[string]protocol.TabInfo{}
	for _, t := range old {
		was[t.ID] = t
	}
	for _, t := range append(slices.Clone(m.allTabs), m.floats...) {
		before, ok := was[t.ID]
		if !ok {
			continue
		}
		var kind string
		switch {
		case t.Look != "" && t.Look != before.Look:
			kind = toastFlagged
		case t.State == "needs_you" && (before.State != "needs_you" || before.NeedsYou != t.NeedsYou):
			kind = toastNeedsYou
		case t.State == "done" && before.State != "done":
			kind = toastDone
		default:
			continue
		}
		tab := standsFor(t)
		if tab == m.focused || t.ID == m.termID() {
			continue // A is looking at it, under a float or in one
		}
		line := claude.OneLine(t.Look)
		if kind == toastNeedsYou {
			line = claude.OneLine(t.NeedsYou)
		}
		m.toast = &toast{tab: tab, kind: kind, line: line, until: m.now().Add(toastFor)}
		m.toastNew = true
	}
}

// pluginToast shows a plugin's toast (the toast message), replacing any showing.
func (m *Model) pluginToast(msg protocol.Message) {
	text := cleanLine(msg.Text)
	if text == "" {
		return
	}
	m.toast = &toast{tab: msg.Tab, kind: toastPlugin, line: text, plugin: cleanLine(msg.Name), until: m.now().Add(toastFor)}
	m.toastNew = true
}

// toastGone takes the toast down once its time is up.
func (m *Model) toastGone() {
	if m.toast != nil && !m.now().Before(m.toast.until) {
		m.toast = nil
	}
}

// shownToast is the toast to draw: one whose time isn't up, about a tab
// that's still there and the window isn't on.
func (m *Model) shownToast() *toast {
	t := m.toast
	if t == nil || !m.now().Before(t.until) {
		return nil
	}
	switch {
	case t.kind == toastNote:
		// A note is about its tab: it shows only while the window is on it,
		// or in it, for a scratch shell.
		if t.tab != m.termID() && (t.tab != m.focused || !m.isTab(t.tab)) {
			return nil
		}
	case t.kind == toastPlugin:
		// The plugin chose to tell A, whatever tab the window is on.
		if t.tab != "" && !m.isTab(t.tab) {
			return nil
		}
	case t.tab != "":
		if _, known := m.toastTab(t.tab); !known || t.tab == m.focused || t.tab == m.termID() {
			return nil
		}
	}
	if box, _, _ := m.toastBox(t); box == "" {
		return nil // no room for it
	}
	return t
}

// goToNeedsYou goes to the toast's tab while one shows, else to the next
// tab waiting on A, longest first, going round from the one A is on: the
// open harness's, the one the floating space shows while it's open, else
// the one the terminal shows. From a tab that isn't waiting it's the one
// waiting longest. With no other it does nothing.
func (m *Model) goToNeedsYou() tea.Cmd {
	here := m.focused
	if f := m.openHarnessFloat(); f != nil {
		here = f.tab
		if here == "" { // still starting
			here = cmp.Or(m.mainAgentOf(f.project), m.topHarnessID())
		}
	} else if f := m.openFloatSpace(); f != nil {
		here = f.shown
	} else if m.nothingOpen() {
		here = ""
	}
	if t := m.shownToast(); t != nil && t.tab != "" && t.tab != here && t.kind != toastNote {
		m.toast = nil
		return m.goToWaitingTab(t.tab)
	}
	order := m.waitingOrder()
	at := slices.Index(order, here) // -1 starts from the first
	for i := range order {
		if id := order[(at+1+i)%len(order)]; id != here {
			return m.goToWaitingTab(id)
		}
	}
	return nil
}

// standsFor is the tab A goes to for t: itself, or for a plugin's space the
// tab it belongs to. A tab of the floating space is gone to there, as its
// owner is only who it outlives.
func standsFor(t protocol.TabInfo) string {
	if t.FloatOf != "" && t.Space != "" {
		return t.FloatOf
	}
	return t.ID
}

// toastTab is tab id when a toast can be about it: an ordinary one or one
// of the floating space's.
func (m *Model) toastTab(id string) (protocol.TabInfo, bool) {
	for _, t := range append(slices.Clone(m.allTabs), m.openSpaceTabs()...) {
		if t.ID == id {
			return t, true
		}
	}
	return protocol.TabInfo{}, false
}

// goToWaitingTab goes to tab id: the main harness as its float, and one of
// the floating space's in the space.
func (m *Model) goToWaitingTab(id string) tea.Cmd {
	if id == m.topHarnessID() {
		return m.OpenHarness("")
	}
	if tabIndex(m.FloatingSpaceTabs(), id) >= 0 {
		m.goToShell(id)
		return nil
	}
	m.focusAsInput(id)
	return nil
}

// waitingOrder is the tabs waiting on A, their Claude needing A or having
// flagged the tab, oldest first: the floating space's too, by their own ids.
// A plugin's space stands for its tab.
func (m *Model) waitingOrder() []string {
	type waiting struct {
		id    string
		since int64
		at    int
	}
	var all []waiting
	shells := m.openSpaceTabs()
	for _, t := range append(slices.Clone(m.allTabs), m.floats...) {
		if t.State != "needs_you" && t.Look == "" {
			continue
		}
		id := standsFor(t)
		at := tabIndex(m.allTabs, id)
		if i := tabIndex(shells, id); i >= 0 {
			at = len(m.allTabs) + i
		}
		if at < 0 {
			continue // it has gone, or is being closed
		}
		all = append(all, waiting{id, waitingSince(t), at})
	}
	slices.SortStableFunc(all, func(a, b waiting) int {
		if a.since != b.since {
			return int(a.since - b.since)
		}
		return a.at - b.at
	})
	var out []string
	for _, w := range all {
		if !slices.Contains(out, w.id) {
			out = append(out, w.id)
		}
	}
	return out
}

// waitingSince is when tab t started waiting on A: when its Claude asked,
// or when it lit the tab up, whichever came first.
func waitingSince(t protocol.TabInfo) int64 {
	switch {
	case t.State != "needs_you":
		return t.LookAt
	case t.Look != "" && t.LookAt < t.Since:
		return t.LookAt
	}
	return t.Since
}

// toastLook is the two lines a toast of kind t shows: its title (what the
// tab is, then what kind of toast) and its message.
func (m *Model) toastLook(t *toast) (kind, message string) {
	switch t.kind {
	case toastFlagged, toastNeedsYou, toastNote:
		message = t.line
		if message == "" {
			message = "Waiting on you"
		}
		return "needs you", message
	case toastPlugin:
		return t.plugin, t.line
	}
	return "done", "Claude has finished"
}

// toastBox draws t: a line in the accent colour down its left side on the
// raised background, its title in bold accent (the tab's emoji and name, two
// spaces, what kind), then its message in the text colour. Lines are cut to
// fit, and it is never wider than toastWidth or the tab area less a margin.
// It goes at the top centre of the tab area, and is "" when there is no room.
func (m *Model) toastBox(t *toast) (box string, x, y int) {
	th := m.theme
	tabW, tabH := m.tabArea()
	ox, oy := m.tabOrigin()
	limit := min(toastWidth, tabW-toastMargin)
	if limit < toastMinWidth || tabH < 2 {
		return "", 0, 0
	}
	var tab protocol.TabInfo
	known := false
	if t.tab != "" {
		if tab, known = m.toastTab(t.tab); !known {
			return "", 0, 0
		}
	}
	kind, message := m.toastLook(t)
	who, shape := "", ""
	if known {
		who = cleanLine(tab.Name)
		if icon := m.tabIcon(tab); icon != "" {
			who = icon + " " + who
		}
		shape, _ = m.symbolColoured(tab.ID, tab.Emoji, lipgloss.Style{})
	}
	title := strings.TrimSpace(who + "  " + cleanLine(kind))
	message = cleanLine(message)
	inner := limit - 1 - 1 // the edge, and a space at the right
	inner = min(inner, max(ansi.StringWidth(title), ansi.StringWidth(message)))
	bg := lipgloss.NewStyle().Background(th.Raised)
	edge := bg.Foreground(th.Accent).Render(edgeGlyph)
	row := func(s string) string {
		s = ansi.Truncate(s, inner, "…")
		return edge + s + bg.Render(strings.Repeat(" ", inner-ansi.StringWidth(s))+" ")
	}
	rows := []string{
		row(m.toastTitle(title, shape, inner, bg.Foreground(th.Accent).Bold(true), tab)),
		row(bg.Foreground(th.Text).Render(ansi.Truncate(message, inner, "…"))),
	}
	w := inner + 2
	return strings.Join(rows, "\n"), ox + (tabW-w)/2, oy
}

// toastTitle draws the title row in style; a leading symbol is drawn in its
// colour, with style carried on after it.
func (m *Model) toastTitle(title, shape string, inner int, style lipgloss.Style, tab protocol.TabInfo) string {
	title = ansi.Truncate(title, inner, "…")
	if shape == "" || !strings.HasPrefix(title, shape) {
		return style.Render(title)
	}
	_, coloured := m.symbolColoured(tab.ID, tab.Emoji, lipgloss.NewStyle().Background(m.theme.Raised).Bold(true))
	return coloured + style.Render(strings.TrimPrefix(title, shape))
}
