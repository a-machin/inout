package app

// This file is the top bar: one thin row across the top of the window with
// the counts that matter at a glance, right-aligned, each an icon and a
// number and shown only above 0: plugins' items (in install order), then
// unseen notifications, then tabs that need A. Everything else in the app
// works in the rows under it (Model.h is the window less this row), so the
// bar changes no size calculation.

import (
	"image/color"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
)

// crumbSep is between the project and the tab in the breadcrumb, and
// crumbMinWidth the fewest columns worth showing it in.
const (
	crumbSep      = " › "
	crumbMinWidth = 6
)

// topBarItemWidth is the most columns a plugin's top bar item takes.
const topBarItemWidth = 8

// minTopBarWindow is the fewest window rows that still get a top bar.
const minTopBarWindow = 8

// topBarGap is the blank columns between items, and topBarEdge those kept
// at each end of the row.
const (
	topBarGap  = 2
	topBarEdge = 1
)

// topRows is the rows the top bar takes: 1, or 0 when the setting is off or
// the window is too short.
func (m *Model) topRows() int {
	if m.set.TopBar && m.winH >= minTopBarWindow {
		return 1
	}
	return 0
}

// topBarItem is one item as drawn: its text, colour, and what a click does.
type topBarItem struct {
	text   string
	colour color.Color
	act    topBarAct
	cmd    string // the plugin command for topBarPlugin
}

type topBarAct int

const (
	topBarPlugin topBarAct = iota
	topBarNotes
	topBarNeeds
	topBarHarnessKey // the harness's key: only a reminder, a click does nothing
)

// notesUnseenCount is how many notifications arrived since the list was
// last closed: the number the list's header gives.
func (m *Model) notesUnseenCount() int {
	seen := m.reads.Seen
	if m.notes != nil {
		seen = m.notes.seen
	}
	n := 0
	for _, e := range m.notesAll {
		if e.At > seen {
			n++
		}
	}
	return n
}

// topBarItems are the items the bar shows, left to right.
func (m *Model) topBarItems() []topBarItem {
	var items []topBarItem
	for _, d := range m.topbar {
		if d.Slot != "topbar" {
			continue
		}
		text := ansi.Truncate(cleanLine(d.Text), topBarItemWidth, "")
		if text == "" {
			continue
		}
		items = append(items, topBarItem{text: text, colour: m.decorationColour(d.Style), act: topBarPlugin, cmd: d.Command})
	}
	icon := "🔔"
	if m.set.TabIcons != "emoji" {
		icon = "N"
	}
	if n := m.notesUnseenCount(); n > 0 {
		items = append(items, topBarItem{text: icon + " " + strconv.Itoa(n), colour: m.theme.Text, act: topBarNotes})
	}
	// waitingOrder covers every project's tabs, not only the one the window is in.
	if n := len(m.waitingOrder()); n > 0 {
		items = append(items, topBarItem{text: "● " + strconv.Itoa(n), colour: m.theme.NeedsYou, act: topBarNeeds})
	}
	if m.treeShown() {
		items = append(items, topBarItem{text: m.harnessHint(), colour: m.theme.Muted, act: topBarHarnessKey})
	}
	return items
}

// harnessHint is the harness's key as the key popup names keys: the prefix
// then the key, with space as ␣, so "^b ␣ harness". Inside a project that key
// opens the project's main agent, so the hint says "main agent" instead
// (unless the top-level harness is up, whose own key is shown then).
func (m *Model) harnessHint() string {
	what := "harness"
	if m.mainAgentID() != "" && !(m.harnessUp && m.harnessTop) {
		what = "main agent"
	}
	return m.harnessKeyName() + " " + what
}

// harnessKeyName is the harness's key as the key popup names keys: "^b ␣".
func (m *Model) harnessKeyName() string {
	prefix := shortKey(m.keymap.Prefix())
	key := "space"
	action := keys.Harness
	if m.harnessUp && m.harnessTop && m.project != "" {
		action = keys.TopHarness // in a project, the top-level harness has its own key
	}
	// The prefix key is the one named, as before the direct keys.
	k := m.keymap.PrefixKeyFor(action)
	if k == "" {
		k = m.keymap.KeyFor(action)
	}
	if k != "" {
		key = k
		if rest, ok := strings.CutPrefix(k, m.keymap.Prefix()+" "); ok {
			key = rest
		} else {
			prefix = "" // a direct key, with no prefix before it
		}
	}
	if key == "space" {
		key = "␣"
	}
	return strings.TrimSpace(prefix + " " + shortKey(key))
}

// crumb is where A is, drawn on base: the window's project (or "Top
// level", whatever the bar is browsing) then the tab, "" when the bar has
// no tree to place A in.
func (m *Model) crumb(base lipgloss.Style) string {
	if !m.treeShown() {
		return ""
	}
	out := base.Foreground(m.theme.Accent).Render("◆ ") + base.Foreground(m.theme.Text).Render(m.projectName(m.project))
	for _, t := range m.allTabs {
		if t.ID == m.focused {
			if name := cleanLine(t.Name); name != "" {
				out += base.Foreground(m.theme.Muted).Render(crumbSep) + base.Foreground(m.theme.Text).Render(name)
			}
			break
		}
	}
	return out
}

// topBarSpans lays the items out from the right edge: each item's first
// column and its width. Items that don't fit (the leftmost, so a plugin's
// first) are dropped, never cut, so the row can't change shape.
func (m *Model) topBarSpans(items []topBarItem) (kept []topBarItem, xs []int) {
	x := m.w - topBarEdge
	for i := len(items) - 1; i >= 0; i-- {
		w := ansi.StringWidth(items[i].text)
		if x-w < topBarEdge {
			break
		}
		x -= w
		kept = append([]topBarItem{items[i]}, kept...)
		xs = append([]int{x}, xs...)
		x -= topBarGap
	}
	return kept, xs
}

// topBarRow draws the bar, exactly the window's width.
func (m *Model) topBarRow() string {
	bg := lipgloss.NewStyle().Background(m.theme.Surface)
	items, xs := m.topBarSpans(m.topBarItems())
	var b strings.Builder
	at := 0
	for i, it := range items {
		b.WriteString(bg.Render(strings.Repeat(" ", xs[i]-at)))
		b.WriteString(bg.Foreground(it.colour).Render(it.text))
		at = xs[i] + ansi.StringWidth(it.text)
	}
	b.WriteString(bg.Render(strings.Repeat(" ", max(m.w-at, 0))))
	// The breadcrumb takes the room left of the leftmost item that fits, and
	// is cut before any item is: it shortens, then goes.
	left := m.w - topBarEdge
	if len(items) > 0 {
		left = xs[0] - topBarGap
	}
	room := left - topBarEdge
	row := b.String()
	if crumb := m.crumb(bg); crumb != "" && room >= crumbMinWidth {
		crumb = ansi.Truncate(crumb, room, bg.Render("…"))
		row = bg.Render(strings.Repeat(" ", topBarEdge)) + crumb + ansi.Cut(row, topBarEdge+ansi.StringWidth(crumb), m.w)
	}
	return row
}

// belowTopBar is the mouse message as the rest of the app sees it: moved
// up by the bar's row (never above row 0, so a drag that leaves the window
// at the top still ends). onBar is true for a press on the bar itself.
func (m *Model) belowTopBar(msg tea.Msg) (shifted tea.Msg, onBar bool) {
	top := m.topRows()
	if top == 0 {
		return msg, false
	}
	switch e := msg.(type) {
	case tea.MouseClickMsg:
		onBar = e.Y < top
		e.Y = max(e.Y-top, 0)
		return e, onBar
	case tea.MouseMotionMsg:
		e.Y = max(e.Y-top, 0)
		return e, false
	case tea.MouseReleaseMsg:
		e.Y = max(e.Y-top, 0)
		return e, false
	}
	return msg, false
}

// topBarMouse is a press on the bar: on an item it does what the item says.
func (m *Model) topBarMouse(msg tea.Msg) tea.Cmd {
	c, ok := msg.(tea.MouseClickMsg)
	if !ok || c.Button != tea.MouseLeft {
		return nil
	}
	items, xs := m.topBarSpans(m.topBarItems())
	for i, it := range items {
		if c.X < xs[i] || c.X >= xs[i]+ansi.StringWidth(it.text) {
			continue
		}
		if it.act == topBarHarnessKey {
			return nil
		}
		switch m.mode {
		case modeTab, modePrefix, modeTabBar, modeCopy, modeNotifications:
		case modeTabHistory:
			m.closeTabHistory() // as the notification list: the item then does what it does
		case modePluginList:
			m.closePluginList() // as the tab history
		case modeSettings:
			m.closeSettings() // as the tab history
		case modeHome:
			m.closeHome() // as the settings page
		default:
			return nil // a question, pop-up or rename waits for its own keys
		}
		switch it.act {
		case topBarNotes:
			if m.mode == modeNotifications {
				m.closeNotifications()
				return nil
			}
			m.leaveCopy()
			m.openNotifications()
		case topBarNeeds:
			if m.mode == modeNotifications {
				m.closeNotifications()
			}
			m.goToNeedsYou()
		case topBarPlugin:
			if it.cmd != "" {
				m.runPlugin(it.cmd)
			}
		}
		return nil
	}
	return nil
}
