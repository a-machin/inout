package app

// This file is the rail: the 4 columns a window too narrow for the strip
// keeps at its left, a bar a repo and a symbol a project, so what needs A
// still shows. The columns slide out over the terminal from it while they
// have focus.

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// slidOut is the column drawn over the rest of sh, the layout without one:
// 0 for none. It follows focus, so nothing else has to be kept in step.
// Where the columns have no place (the rail, or the terminal alone) it's
// the focused block's. Beside the strip it's column 1 while something is
// typed in it. Nothing slides out of a zoomed window.
func (m *Model) slidOut(sh layout.Shell) int {
	in1 := m.shell.focus == BlockEverything || m.shell.focus == BlockProjects
	switch {
	case m.zoomed || sh.Mode == layout.ShellFull:
		return 0
	case sh.Mode == layout.ShellStrip:
		if in1 && (m.shell.col1 != nil || m.shell.projects.edit != nil) {
			return 1
		}
		return 0
	case in1:
		return 1
	case m.shell.focus == BlockList || m.shell.focus == BlockSession:
		return 2
	}
	return 0
}

// overRect is where the column that has slid out is, the zero Rect for none.
func overRect(sh layout.Shell) Rect {
	switch sh.Over {
	case 1:
		return sh.Col1
	case 2:
		return sh.Col2
	}
	return Rect{}
}

// columnMoved is the end of every Update: a column that has just come out
// starts sliding from the width of what it covers, and closes every float,
// which would draw over it and have the keys. Focus stays where it is, as
// it's what keeps the column out. A column the window's new size brought
// out, with focus where it was, closes nothing: A may be typing in the
// palette.
func (m *Model) columnMoved() {
	sh, was, moved := m.shellLayout(), m.shell.over, m.shell.focus != m.shell.focusWas
	m.shell.over, m.shell.focusWas = sh.Over, m.shell.focus
	switch {
	case sh.Over == 0:
		m.stopSlide()
		return
	case was != 0:
		return
	}
	if moved && m.shell.float != nil {
		m.closeEveryFloat()
		m.shell.back, m.shell.backTab = BlockNone, ""
		m.syncShow()
	}
	if m.motionOn() {
		from := sh.Rail.W
		if sh.Mode == layout.ShellStrip {
			from = layout.StripCols
		}
		m.slide = &barSlide{from: from, to: overRect(sh).W, start: m.now()}
	}
}

// slideWidth is how wide the column sliding out, w wide once it's out, has
// got to.
func (m *Model) slideWidth(w int) int {
	s := m.slide
	if s == nil {
		return w
	}
	t := min(float64(m.now().Sub(s.start))/float64(slideFor), 1)
	got := s.from + int(math.Round(float64(w-s.from)*easeOut(max(t, 0))))
	return max(min(got, w), 2)
}

// railRows is the rail's rows: the harness, the top level, and a bar a repo
// over its projects, folded or not.
func (m *Model) railRows() []col1Row {
	var rows []col1Row
	for _, r := range m.col1AllRows() {
		switch r.Kind {
		case col1Harness, col1Top, col1Repo, col1Project:
			rows = append(rows, r)
		}
	}
	return rows
}

// railTop is the first of rows the rail shows, h of them: from the top,
// or far enough down to have the window's project in the middle. The rail
// has no cursor and doesn't scroll by itself.
func (m *Model) railTop(rows []col1Row, h int) int {
	at := 0
	for i, r := range rows {
		if r.isProject() && r.Project == m.viewed() {
			at = i
		}
	}
	return max(min(at-h/2, len(rows)-h), 0)
}

// railCell is the rail's row r: its symbol and colour. A repo's bar is its own
// project too, and gives way to a symbol only when that waits on A, as ✳ and ⌂
// do, so the repos stay apart.
func (m *Model) railCell(r col1Row) (string, color.Color) {
	if r.Kind == col1Repo && r.Counts.NeedsYou == 0 && r.Counts.Flagged == 0 {
		if r.Colour == nil {
			return "━", m.theme.Muted
		}
		return "━", r.Colour
	}
	text, fg := m.topSymbol(r.Counts)
	waits := r.Counts.NeedsYou > 0 || r.Counts.Flagged > 0
	switch {
	case r.Kind == col1Harness && !waits:
		return "✳", m.theme.Muted
	case r.Kind == col1Top && !waits:
		return "⌂", m.theme.Muted
	case text == "":
		return "·", m.theme.Muted
	}
	return text, fg
}

// railBox is the rail drawn in r.
func (m *Model) railBox(r Rect) string {
	line := lipgloss.NewStyle().Foreground(m.theme.Border)
	e, inner, h := m.edges(false), r.W-2, r.H-2
	edge := e.Top
	if m.oneFrame() {
		edge = " "
	}
	out := []string{line.Render(e.TopLeft + strings.Repeat(edge, inner) + e.TopRight)}
	rows := m.railRows()
	top := m.railTop(rows, h)
	above, below, up, down := hidden(rows, top, h)
	for y := range max(h, 0) {
		cell := ""
		if i := top + y; i < len(rows) {
			r := rows[i]
			text, fg := m.railCell(r)
			mark := " "
			if r.Open {
				mark = lipgloss.NewStyle().Foreground(m.theme.Focus).Render("▎")
			}
			arrow := func(sign string, c col1Counts) {
				mark, text, fg = " ", sign, m.theme.Muted
				if c.NeedsYou > 0 || c.Flagged > 0 {
					fg = m.theme.NeedsYou
				}
			}
			if y == 0 && above > 0 && h > 2 {
				arrow("↑", up)
			} else if y == h-1 && below > 0 && h > 2 {
				arrow("↓", down)
			}
			cell = mark + lipgloss.NewStyle().Foreground(fg).Render(text)
		}
		out = append(out, line.Render(e.Left)+fit(cell, inner)+line.Render(e.Right))
	}
	out = append(out, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, inner)+e.BottomRight))
	if m.oneFrame() {
		for i := range out {
			out[i] = onBackground(out[i], m.theme.Surface)
		}
	}
	return strings.Join(out, "\n")
}

// railPress is a press on the rail: on a project's symbol (or ✳, ⌂) it goes
// there as a click on its row in column 1 does, and anywhere else it slides
// column 1 out. It reports whether the press was on the rail.
func (m *Model) railPress(c tea.MouseClickMsg) (tea.Cmd, bool) {
	sh := m.shellLayout()
	if !within(sh.Rail, c.X, c.Y) {
		return nil, false
	}
	switch m.mode {
	case modeTab, modeCopy, modePrefix:
	default:
		return nil, true // a rename waits for its keys
	}
	if c.Button != tea.MouseLeft {
		return nil, true
	}
	m.leaveCopy()
	m.mode, m.popupShown = modeTab, false
	rows, h, y := m.railRows(), sh.Rail.H-2, c.Y-sh.Rail.Y-1
	top := m.railTop(rows, h)
	above, below, _, _ := hidden(rows, top, h)
	arrow := h > 2 && (y == 0 && above > 0 || y == h-1 && below > 0)
	if i := top + y; y >= 0 && y < h && i < len(rows) && !arrow {
		switch r := rows[i]; {
		case r.Kind == col1Harness:
			return m.GoToFixed("", "harness"), true
		case r.Kind == col1Top, r.isProject():
			cmd := m.SelectProject(r.Project)
			m.Focus(BlockList)
			return cmd, true
		}
	}
	m.focusColumn1()
	return nil, true
}

// focusColumn1 moves focus to the row of column 1 the screen is on, which
// is in the Everything block while Everything is picked.
func (m *Model) focusColumn1() {
	if m.shell.scope == ScopeEverything && m.focusable(BlockEverything) {
		m.Focus(BlockEverything)
		return
	}
	m.Focus(BlockProjects)
}

// focusList is ctrl+shift+b: to column 2 while the columns have a place,
// and otherwise it slides column 1 out, or puts it back when it's out.
func (m *Model) focusList() {
	sh := m.shellLayout()
	switch {
	case sh.Columns():
		m.Focus(BlockList)
	case sh.Over == 1:
		m.Focus(BlockTerminal)
	default:
		m.focusColumn1()
	}
}

// decisionsWaiting is the bottom bar's count of the decisions that wait on
// A in what the key opens (this session's strip, or with no strip every
// session), with that key; with none, the strip's key is named all the same.
// command is what a click on it runs.
func (m *Model) decisionsWaiting(keyStyle lipgloss.Style, withKey bool) (text, command string) {
	strip, hasStrip := m.stripCommand()
	command = m.decisionsCommand()
	if hasStrip {
		command = strip.ID
	}
	key := ""
	if command != "" && withKey {
		if k := m.keymap.KeyFor(keys.Action(command)); k != "" {
			key = keyStyle.Render(m.shortKeys(k))
		}
	}
	_, _, _, n := m.everythingCounts()
	if hasStrip {
		// The key opens this session's strip, so the count is its own.
		n = 0
		if t, ok := m.tabInfo(m.Selection().Tab); ok {
			n = decisionCount(m, []protocol.TabInfo{t})
		}
	}
	if n > 0 {
		text = lipgloss.NewStyle().Foreground(m.theme.NeedsYou).Render("◆ " + strconv.Itoa(n))
		if key != "" {
			text += " " + key
		}
		return text, command
	}
	if hasStrip && key != "" {
		return key + " " + lipgloss.NewStyle().Foreground(m.theme.Muted).Render("decisions"), command
	}
	return "", ""
}
