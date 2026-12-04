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

// toggleHarness drops the harness down over the focused tab, or puts it
// away. Dropping it asks the server for it: the server may start it fresh
// first, and only says which tab it is once it is ready to show.
func (m *Model) toggleHarness() {
	if m.harnessUp {
		m.hideHarness()
		m.syncShow()
		return
	}
	if m.focused == "" {
		return
	}
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ID == m.focused }); i >= 0 && m.allTabs[i].Role == "harness" {
		m.notice = "You're on the harness"
		return
	}
	if !m.harnessFits() {
		m.notice = harnessTooSmall
		return
	}
	if m.floatShown {
		m.hideFloat() // one box over the tab at a time
	}
	m.leaveCopy()
	m.setPanelFocus(false) // the keys are the harness's
	m.harnessUp, m.harnessTab, m.escAt = true, "", time.Time{}
	m.harnessSeq++
	m.harnessAsk = "harness-" + strconv.Itoa(m.harnessSeq)
	m.send(protocol.Message{Type: protocol.TypeHarness, ID: m.harnessAsk})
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
	m.harnessUp, m.harnessTab, m.harnessAsk, m.escAt = false, "", "", time.Time{}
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

// harnessTitleRow is the box's top row: "Harness" on the left and the keys
// that put it away on the right, esc esc only while its Claude isn't busy
// (then esc is Claude's).
func (m *Model) harnessTitleRow(width int) string {
	accent := lipgloss.NewStyle().Foreground(m.theme.Accent)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	left := " " + accent.Bold(true).Render("Harness")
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
