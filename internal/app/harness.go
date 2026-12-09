package app

// This file is the harness drop-down: prefix then space drops the harness's
// own terminal down from the top of the tab area, centred, over whatever
// tab A is on, like a Quake console. Nothing behind it is dimmed and the tab
// under it keeps updating. While it shows, keys, paste, copy mode and
// scrolling back work on the harness, and the prefix then any key still does
// what it does. Prefix then space again, or esc twice, puts it away. The tab
// under it stays the focused tab, so the bar keeps its highlight there.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// The box is this percentage of the tab area's width and height.
const harnessWidePct, harnessHighPct = 80, 60

// harnessMinRows is the fewest rows the box takes: its border, its title
// row and one of terminal; harnessMinCols the fewest columns.
const harnessMinRows, harnessMinCols = 4, 3

// escEscWithin is how close together two escs are to put the harness away.
const escEscWithin = 400 * time.Millisecond

// harnessTooSmall is the strip's notice when the tab area can't fit the box.
const harnessTooSmall = "The window is too small for the harness"

// harnessStarting is the line the box shows until the server says the
// harness is ready, which can take a few seconds when it starts fresh.
const harnessStarting = "Starting the harness…"

// shownHarness is the harness's id while it shows over the focused tab, or
// "" when it doesn't (or the server hasn't said it is ready yet).
func (m *Model) shownHarness() string {
	if !m.harnessUp {
		return ""
	}
	return m.harnessTab
}

// mainAgentID is the window's project's main agent tab, "" outside a project
// or when the project has none.
func (m *Model) mainAgentID() string {
	if m.project == "" {
		return ""
	}
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID != "" && t.ProjectID == m.project && t.Key == "main" }); i >= 0 {
		return m.allTabs[i].ID
	}
	return ""
}

// toggleHarness drops down the harness for where A is, or with top the
// top-level harness, or puts it away. Where A is, in a project with a main
// agent, is that main agent: the window's project (m.project), not one the
// bar is browsing. With no main agent, or at the top level, it is the
// harness. Dropping one down asks the server for it: the server may start
// the harness fresh first, and only says which tab it is once it is ready
// to show. Asking for the one that isn't down swaps to it.
func (m *Model) toggleHarness(top bool) {
	mainID := ""
	if !top {
		mainID = m.mainAgentID()
	}
	isHarness := mainID == ""
	hid := false
	if m.harnessUp {
		wasHarness := m.harnessTop
		m.hideHarness()
		if wasHarness == isHarness {
			m.syncShow()
			return
		}
		hid = true // the swap's ask follows, or a notice says why not
	}
	done := func() {
		if hid {
			m.syncShow()
		}
	}
	if m.focused == "" {
		done()
		return
	}
	name := "the harness"
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID == m.focused }); i >= 0 {
		t := m.allTabs[i]
		if isHarness && t.Role == "harness" || !isHarness && t.ID == mainID {
			if !isHarness {
				name = t.Name
			}
			m.notice = "You're on " + name
			done()
			return
		}
	}
	if !m.harnessFits() {
		m.notice = harnessTooSmall
		done()
		return
	}
	if m.floatShown {
		m.hideFloat() // one box over the tab at a time
	}
	m.leaveCopy()
	m.setPanelFocus(false) // the keys are the harness's
	m.harnessUp, m.harnessTop, m.harnessTab, m.escAt = true, isHarness, "", time.Time{}
	m.harnessSeq++
	m.harnessAsk = "harness-" + strconv.Itoa(m.harnessSeq)
	ask := protocol.Message{Type: protocol.TypeHarness, ID: m.harnessAsk}
	if !isHarness {
		ask.Project = m.project
	}
	m.send(ask)
	m.syncShow()
}

// harnessArrived is the server's answer to the harness message: the
// harness is ready, and is tab msg.Tab. An answer to an ask A has since put
// away, or one after another ask, is ignored.
func (m *Model) harnessArrived(msg protocol.Message) {
	if !m.harnessUp || msg.ID != m.harnessAsk {
		if msg.Tab != "" {
			// The server counts it as shown from its answer: say it isn't.
			m.sendShow()
		}
		return
	}
	m.harnessAsk = ""
	if msg.Tab == "" || msg.Tab == m.focused {
		// Nothing to drop down, or A has since gone to the harness itself.
		m.hideHarness()
		m.sendShow()
		return
	}
	m.harnessTab = msg.Tab
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID == msg.Tab }); i >= 0 {
		m.harnessTop = m.allTabs[i].Role == "harness" // what came is what is down
	}
	m.syncShow()
	m.sendHeld()
}

// harnessRefused puts the drop-down away when the server couldn't open the
// harness asked for with id (the strip says why).
func (m *Model) harnessRefused(id string) {
	if m.harnessUp && id == m.harnessAsk {
		m.hideHarness()
		m.syncShow()
	}
}

// hideHarness puts the drop-down away and lets go of anything typed for it.
// Keys go back to the tab under it. Callers send the show, which tells the
// server this window no longer shows the harness.
func (m *Model) hideHarness() {
	if !m.harnessUp {
		return
	}
	m.leaveCopy()
	m.harnessUp, m.harnessTop, m.harnessTab, m.harnessAsk, m.escAt = false, false, "", "", time.Time{}
	m.dropHeld()
}

// harnessKey looks at key k on its way to the harness. An esc while its
// Claude isn't busy starts an esc esc: a second esc within escEscWithin
// puts it away and reports true (that esc goes nowhere), whatever the
// first esc did to Claude's state meanwhile. Any other key, the first esc
// included, carries on to the harness. While it is busy, every esc is
// Claude's (it interrupts, or declines what Claude asked), and prefix then
// space puts the harness away.
func (m *Model) harnessKey(k string) bool {
	if k != "esc" {
		m.escAt = time.Time{}
		return false
	}
	now := m.now()
	if !m.escAt.IsZero() && now.Sub(m.escAt) <= escEscWithin {
		m.hideHarness()
		m.syncShow()
		return true
	}
	m.escAt = time.Time{}
	if !m.harnessBusy() {
		m.escAt = now
	}
	return false
}

// harnessBusy reports whether the harness's Claude is working or waiting
// on A, where esc is its own. Done or with no state yet, it isn't, nor is
// it until the server says which tab it is.
func (m *Model) harnessBusy() bool {
	i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID == m.harnessTab })
	if m.harnessTab == "" || i < 0 {
		return false
	}
	state := m.allTabs[i].State
	return state == "working" || state == "needs_you"
}

// harnessRect is the box in the window: 80% of the tab area wide and 60%
// high, centred, from the tab area's top, but never fewer than
// harnessMinRows rows and harnessMinCols columns when the area has them.
func (m *Model) harnessRect() (x, y, w, h int) {
	tabW, tabH := m.tabArea()
	w, h = tabW*harnessWidePct/100, tabH*harnessHighPct/100
	w = max(w, min(harnessMinCols, tabW))
	h = max(h, min(harnessMinRows, tabH))
	ox, oy := m.tabOrigin()
	return ox + (tabW-w)/2, oy, w, h
}

// harnessInner is the harness's terminal size inside the box's border,
// below its title row.
func (m *Model) harnessInner() (w, h int) {
	_, _, bw, bh := m.harnessRect()
	return max(bw-2, 1), max(bh-3, 1)
}

// harnessFits reports whether the tab area has room for the box.
func (m *Model) harnessFits() bool {
	tabW, tabH := m.tabArea()
	return tabW >= harnessMinCols && tabH >= harnessMinRows
}

// hideHarnessIfTooSmall puts the drop-down away, saying why in the strip,
// when the tab area has shrunk below what the box needs.
func (m *Model) hideHarnessIfTooSmall() {
	if m.harnessUp && !m.harnessFits() {
		m.hideHarness()
		m.notice = harnessTooSmall
	}
}

// harnessBox draws the box: a border round a title row and the harness's
// terminal, or harnessStarting until the server says it is ready.
func (m *Model) harnessBox() string {
	inner, rows := m.harnessInner()
	out := []string{m.harnessTitleRow(inner)}
	if m.shownHarness() == "" {
		muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
		out = append(out, cut(" "+muted.Render(harnessStarting), inner))
		for range rows - 1 {
			out = append(out, cut("", inner))
		}
	} else {
		tabRows := m.tabRows(rows)
		var gutterLines []string
		if m.gutter > 0 {
			gutterLines = strings.Split(m.gutterRows(rows), "\n")
		}
		for y := range rows {
			row := ""
			if y < len(tabRows) {
				row = tabRows[y]
			}
			if y < len(gutterLines) {
				row = gutterLines[y] + row
			}
			out = append(out, cut(row, inner))
		}
	}
	return lipgloss.NewStyle().Border(m.theme.Edge).BorderForeground(m.theme.Accent).Render(strings.Join(out, "\n"))
}

// harnessTitle is the box's title: "Harness", or the main agent's name.
func (m *Model) harnessTitle() string {
	if m.harnessTop {
		return "Harness"
	}
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID == m.harnessTab }); i >= 0 {
		return m.allTabs[i].Name
	}
	return "Harness" // before the server says which tab it is
}

// harnessTitleRow is the box's top row: its title on the left and the keys
// that put it away on the right, esc esc only while its Claude isn't busy
// (then esc is Claude's).
func (m *Model) harnessTitleRow(width int) string {
	accent := lipgloss.NewStyle().Foreground(m.theme.Accent)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	left := " " + accent.Bold(true).Render(m.harnessTitle())
	right := accent.Render(m.harnessKeyName()) + " " + muted.Render("hide")
	if !m.harnessBusy() {
		right += "  " + accent.Render("esc esc") + " " + muted.Render("hide")
	}
	right += " "
	if gap := width - ansi.StringWidth(left) - ansi.StringWidth(right); gap >= 1 {
		return cut(left+strings.Repeat(" ", gap)+right, width)
	}
	return cut(left, width)
}
