package app

// This file gets A to the tabs that need them: the toast, a card at the top
// right of the tab area saying what just happened on another tab, and the
// action that goes to what needs A.

import (
	"image/color"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// toastFor is how long a toast shows.
const toastFor = 4 * time.Second

// toastWidth is the widest a toast gets, border included.
const toastWidth = 36

// toastMinWidth is the narrowest a toast is drawn; in a narrower tab area
// there is none.
const toastMinWidth = 14

// What a toast says happened.
const (
	toastNeedsYou = "needs_you"
	toastFlagged  = "flagged"
	toastDone     = "done"
)

// toast is what happened on tab (needs you, flagged with line, or done),
// shown until until.
type toast struct {
	tab, kind, line string
	until           time.Time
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
	for _, t := range append(slices.Clone(m.tabs), m.floats...) {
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
		tab := t.ID
		if t.FloatOf != "" {
			tab = t.FloatOf
		}
		if tab == m.focused {
			continue
		}
		m.toast = &toast{tab: tab, kind: kind, line: claude.OneLine(t.Look), until: m.now().Add(toastFor)}
		m.toastNew = true
	}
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
	if t == nil || t.tab == m.focused || !m.now().Before(t.until) || !m.isTab(t.tab) {
		return nil
	}
	if box, _, _ := m.toastBox(t); box == "" {
		return nil // no room for it, so ctrl+shift+g mustn't go there either
	}
	return t
}

// goToNeedsYou goes to the toast's tab while one shows, else to the tab
// waiting longest on A other than the one the window is on. With neither
// it does nothing.
func (m *Model) goToNeedsYou() {
	if t := m.shownToast(); t != nil {
		m.toast = nil
		m.focusAsInput(t.tab)
		return
	}
	for _, id := range m.waitingOrder() {
		if id != m.focused {
			m.focusAsInput(id)
			return
		}
	}
}

// waitingOrder is the tabs waiting on A, their Claude needing A or having
// flagged the tab, oldest first. A float stands for its tab.
func (m *Model) waitingOrder() []string {
	type waiting struct {
		id    string
		since int64
		at    int
	}
	var all []waiting
	for _, t := range append(slices.Clone(m.tabs), m.floats...) {
		if t.State != "needs_you" && t.Look == "" {
			continue
		}
		id := t.ID
		if t.FloatOf != "" {
			id = t.FloatOf
		}
		at := slices.IndexFunc(m.tabs, func(x protocol.TabInfo) bool { return x.ID == id })
		if at < 0 {
			continue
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

// toastLook is the symbol, colour and second row a toast of kind shows.
func (m *Model) toastLook(t *toast) (symbol string, colour color.Color, what string) {
	th := m.theme
	switch t.kind {
	case toastFlagged:
		return "✦", th.Look, t.line
	case toastNeedsYou:
		return "●", th.NeedsYou, "needs you"
	}
	return "✓", th.Done, "finished"
}

// toastBox draws t, at most toastWidth wide and one cell in from the tab
// area's right edge, its border and symbol in the colour of what happened,
// and where it goes: the top right of the tab area, one cell in, or right
// under the note when that shows too. It is "" when there's no room.
func (m *Model) toastBox(t *toast) (box string, x, y int) {
	th := m.theme
	tabW, tabH := m.tabArea()
	ox, oy := m.tabOrigin()
	w := min(toastWidth, tabW-2)
	if w < toastMinWidth {
		return "", 0, 0
	}
	at := slices.IndexFunc(m.tabs, func(x protocol.TabInfo) bool { return x.ID == t.tab })
	if at < 0 {
		return "", 0, 0
	}
	tab := m.tabs[at]
	symbol, colour, what := m.toastLook(t)
	inner := w - 4 // the border and a space each side
	bg := lipgloss.NewStyle().Background(th.Raised)
	edge := lipgloss.NewStyle().Foreground(colour)
	text := bg.Foreground(th.Text)
	who := claude.OneLine(tab.Name)
	if tab.Emoji != "" && m.set.TabIcons != "off" {
		who = tab.Emoji + " " + who
	}
	// The key as the settings file names it, so it can be found there.
	key := m.keymap.KeyFor(keys.GoToNeedsYou)
	row := func(s string) string {
		s = ansi.Truncate(s, inner, "…")
		pad := bg.Render(strings.Repeat(" ", inner-ansi.StringWidth(s)))
		return edge.Render(th.Edge.Left) + bg.Render(" ") + s + pad + bg.Render(" ") + edge.Render(th.Edge.Right)
	}
	rows := []string{
		edge.Render(th.Edge.TopLeft + strings.Repeat(th.Edge.Top, w-2) + th.Edge.TopRight),
		row(bg.Foreground(colour).Render(symbol) + text.Render(" "+ansi.Truncate(who, inner-2, "…"))),
		row(text.Render(ansi.Truncate(what, inner, "…"))),
		row(bg.Foreground(th.Accent).Render(key) + bg.Foreground(th.Muted).Render(" go there")),
		edge.Render(th.Edge.BottomLeft + strings.Repeat(th.Edge.Bottom, w-2) + th.Edge.BottomRight),
	}
	// One cell in from the top right; right under the note, sharing its
	// right edge, while that shows.
	x, y = ox+tabW-1-w, oy+1
	if n := m.shownNote(); n != nil {
		if note, _, ny := m.noteBox(n); note != "" {
			x, y = ox+tabW-w, ny+strings.Count(note, "\n")+1
		}
	}
	if y+len(rows) > oy+tabH {
		return "", 0, 0
	}
	return strings.Join(rows, "\n"), x, y
}
