package app

import (
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// edgeCols is the width of the coloured edge down the left of each tab in the full bar,
// and edgeGlyph what it is drawn with: a thin stripe.
const edgeCols = 1
const edgeGlyph = "▎"

// floatMark ends the first row of a tab with a floating terminal in the full bar.
const floatMark = " ⌗ "

// offeringMark goes before the name of a tab offering a file (inout offer),
// and foundMark before the name of a tab with found files A hasn't acted on
// (nothing picked, or "not opened") once none of its offers is waiting; f in
// the bar brings them back. A tab with an offer waiting shows 📄 alone.
const (
	offeringMark = "📄 "
	foundMark    = "↗ "
)

// staleMark marks a tab whose holder runs another build than the server,
// which reloading the tab would move onto this one.
const staleMark = "↻"

// selectedMark is in front of the number on the row the tab bar's
// highlight is on while it has the keys, and on Home's highlighted row,
// so the selection shows even where its background doesn't.
const selectedMark = "▶"

// tabBar draws the tab bar, barW columns by bodyH rows, border included: the
// full bar, or a rail when barW is that narrow. Under the heading with the
// project's name, each tab takes two rows: its number, fold arrow, emoji
// and name, indented by its depth in the tree, then its live row (a
// Claude's state) or its state and folder. While a tab is dragged its rows
// are muted, and a line in the accent colour shows where it will land.
func (m *Model) tabBar(barW, bodyH int) string {
	if barW == layout.RailCols {
		return m.rail(bodyH)
	}
	inner := barW - 2
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Surface)
	var out []string
	var top, detail string
	for _, r := range m.barLayout(m.barRowsIn(bodyH), false) {
		switch r.kind {
		case rowBack:
			bg, mark := base, " "
			if m.backPicked() {
				bg, mark = base.Background(t.Selected), selectedMark
			}
			out = append(out, fitStyled(bg.Foreground(t.Text).Render(mark+backLabel), inner, bg))
		case rowHeading:
			out = append(out, fitStyled(base.Render(" ")+base.Foreground(t.Text).Bold(true).Render(m.heading()), inner, base))
		case rowProject:
			top, detail = m.barProjectRows(r.project, inner)
			out = append(out, top)
		case rowProjectDetail:
			out = append(out, detail)
		case rowSection:
			out = append(out, fitStyled(base.Render(" ")+base.Foreground(t.Muted).Render(r.section), inner, base))
		case rowBreak:
			out = append(out, base.Render(strings.Repeat(" ", max(inner, 0))))
		case rowName:
			top, detail = m.barTabRows(r.tab, inner-edgeCols)
			if m.dragging(r.tab) {
				top, detail = draggedRow(top, base, t.Muted), draggedRow(detail, base, t.Muted)
			}
			out = append(out, top)
		case rowDetail:
			out = append(out, detail)
		case rowDrop:
			out = append(out, base.Foreground(t.Accent).Render(strings.Repeat(dropGlyph, max(inner, 0))))
		}
	}
	for len(out) < m.barRowsIn(bodyH) {
		out = append(out, base.Render(strings.Repeat(" ", max(inner, 0))))
	}
	return m.barFrame(out)
}

// barTabRows is tab i's two rows in the full bar, textW columns wide beside
// its edge.
func (m *Model) barTabRows(i, textW int) (top, detail string) {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Surface)
	sel := m.barSelection()
	tab := m.tabs[i]
	usual := t.Surface
	if i == sel {
		usual = t.Selected
	}
	bg := base.Background(m.flashed(tab, usual))
	edgeBg := bg
	if tab.Look != "" {
		// Claude lit the tab up: it's stuck on A. The purple stays when
		// it's the selected row; the edge takes the selection colour
		// and the name goes bold, so the cursor is still seen there.
		bg = base.Background(t.LookBackground)
		edgeBg = bg
		if i == sel {
			edgeBg = base.Background(t.Selected)
		}
	}
	name, muted := bg.Foreground(t.Text), bg.Foreground(t.Muted)
	// The name is bold on the row the tab bar's highlight is on, and
	// outside the tab bar on the tab on screen.
	if m.mode == modeTabBar && i == sel || m.mode != modeTabBar && tab.ID == m.focused || tab.Look != "" && i == sel {
		name = name.Bold(true)
	}
	numW := m.numCols()
	num := barNum(numW, m.barNumber(i, ""))
	label := tab.Name
	switch {
	case tab.Offering:
		label = offeringMark + label
	case tab.Found > 0:
		label = foundMark + label
	}
	// A tab whose holder runs another build has ↻ in the cell before its
	// number, so the numbers stay right-aligned.
	pad := " " + num
	marked := i == sel && m.mode == modeTabBar // the highlight A moves
	if marked {
		pad = selectedMark + num // the mark shows where a stale ↻ would
	} else if tab.Stale {
		digits := strings.TrimLeft(pad, " ")
		pad = pad[:len(pad)-len(digits)-1] + staleMark + digits
	}
	// The tree: two columns a level, then while any tab has one the fold
	// arrow and a space, which stand in for the space before the name.
	tree := strings.Repeat(" ", depthCols*m.drawnDepth(i))
	if room := m.foldRoom(); room > 0 {
		tree += fit(m.foldArrow(i), room)
	}
	lead := pad + " " + tree
	if m.foldRoom() == 0 {
		lead += " "
	}
	leadStyled := muted.Render(lead)
	if icon := m.tabIcon(tab); icon != "" {
		lead = pad + " " + tree + icon + " "
		leadStyled = muted.Render(pad+" "+tree) + m.iconRender(tab, bg) + muted.Render(" ")
	}
	if marked {
		// The mark is white, not muted like the number after it.
		leadStyled = bg.Foreground(t.Text).Render(selectedMark) + strings.Replace(leadStyled, selectedMark, "", 1)
	}
	top = leadStyled + name.Render(label)
	// A plugin's label and then the badges take the right end of the row;
	// the name is cut to make room, and they're left out when that would
	// leave it under 3 cells.
	badgeText, badgeW := m.badgeRow(tab, bg)
	if textW-badgeW-ansi.StringWidth(lead) < 3 {
		badgeText, badgeW = "", 0
	}
	fullW := textW
	textW -= badgeW
	role, group, float := "", "", ""
	if label := roleLabel(tab); label != "" {
		role = muted.Render(" " + label + " ")
	}
	if tab.Group != "" {
		group = muted.Render(" " + tab.Group + " ")
	}
	if slices.ContainsFunc(m.FloatingSpaceTabs(), func(t protocol.TabInfo) bool { return t.FloatOf == tab.ID }) {
		// The tab has a floating terminal.
		float = muted.Render(floatMark)
	}
	// The name keeps a blank cell before the marks at the right end, so
	// the role or group never reads as part of it. The group, then the
	// role, give way before the name is cut under minNameRoom cells, the
	// float mark when the bar is narrower still.
	nameRoom := func(mark string) int {
		return textW - ansi.StringWidth(lead) - ansi.StringWidth(mark) - 1
	}
	mark := role + group + float
	if group != "" && nameRoom(mark) < minNameRoom {
		mark = role + float
	}
	if role != "" && nameRoom(mark) < min(ansi.StringWidth(label), minRoleNameRoom) {
		mark = float // the name matters more than its role
	}
	if mark != "" && nameRoom(mark) < 3 {
		mark = ""
	}
	gap := 0
	if mark != "" {
		gap = 1
	}
	top = fitStyled(top, textW-ansi.StringWidth(mark)-gap, bg) + bg.Render(strings.Repeat(" ", gap)) + mark + badgeText
	edge := edgeBg.Foreground(m.repoColour(tab)).Render(strings.Repeat(edgeGlyph, edgeCols))
	indent := numW + 2 + depthCols*m.drawnDepth(i) + max(m.foldRoom(), 1)
	return edge + top, edge + fitStyled(m.tabDetail(tab, indent, fullW, bg), fullW, bg)
}

// barProjectRows is project id's two rows in the full bar, width columns
// wide, laid out as a tab's: its number, ▸ where a fold arrow goes, its
// name and what waits on A at the right, then how many tabs it has. It
// is purple while any of its tabs flagged A.
func (m *Model) barProjectRows(id string, width int) (top, detail string) {
	t := m.theme
	waiting, count, look := projectWaiting(m.allTabs, id)
	bg := lipgloss.NewStyle().Background(t.Surface)
	switch {
	case m.projectPicked(id):
		bg = bg.Background(t.Selected)
	case look:
		bg = bg.Background(t.LookBackground)
	}
	muted := bg.Foreground(t.Muted)
	numW := m.numCols()
	// The edge, then its number where a tab's goes, then ▸ where a tab's
	// fold arrow goes, so the name starts where a tab's does.
	mark := " "
	if m.projectPicked(id) {
		mark = selectedMark
	}
	lead := strings.Repeat(" ", edgeCols) + mark + barNum(numW, m.barNumber(-1, id)) + " " + fit(foldShut, max(m.foldRoom(), 1))
	wait, waitW := "", 0
	if waiting > 0 {
		s := " ● " + strconv.Itoa(waiting)
		wait, waitW = bg.Foreground(t.NeedsYou).Render(s), ansi.StringWidth(s)
	}
	name := muted.Render(strings.Repeat(" ", edgeCols)) + bg.Foreground(t.Text).Render(mark) + muted.Render(strings.TrimPrefix(lead, strings.Repeat(" ", edgeCols)+mark)) + bg.Foreground(t.Text).Bold(true).Render(m.projectName(id))
	top = fitStyled(name, width-waitW, bg) + wait
	indent := edgeCols + numW + 2 + max(m.foldRoom(), 1) // under a tab's name, as its detail row is
	return top, fitStyled(muted.Render(strings.Repeat(" ", indent)+plural(count, "tab")), width, bg)
}

// foldArrowCol is the column of bar tab i's fold arrow inside the bar's
// border: past its edge, its number and a space, and its depth.
func (m *Model) foldArrowCol(i int) int {
	numW := m.numCols()
	return edgeCols + 1 + numW + 1 + depthCols*m.drawnDepth(i)
}

// roleLabel is the label of the role a tab's Claude started as, "" for a
// tab with none.
func roleLabel(tab protocol.TabInfo) string {
	if tab.RoleLabel != "" {
		return cleanLine(tab.RoleLabel)
	}
	return cleanLine(tab.Role)
}

// badgeWidth is the most columns one plugin's badge takes, labelWidth a
// tab's label, and stripTextWidth one plugin's strip text.
const (
	badgeWidth     = 6
	labelWidth     = 8
	stripTextWidth = 40
)

// cleanLine is a plugin's text as one line with no escape codes or control
// characters, whatever the server let through.
func cleanLine(s string) string { return claude.OneLine(ansi.Strip(s)) }

// decorationColour is the theme colour a decoration's style names; muted
// for any other.
func (m *Model) decorationColour(style string) color.Color {
	t := m.theme
	switch style {
	case "accent":
		return t.Accent
	case "needs-you":
		return t.NeedsYou
	case "working":
		return t.Working
	case "done":
		return t.Done
	case "running":
		return t.Running
	}
	return t.Muted
}

// badges are tab's plugin badges in install order, each cut to badgeWidth
// columns, with the colour of its style. A badge with nothing in it is left out.
func (m *Model) badges(tab protocol.TabInfo) (texts []string, colours []color.Color) {
	for _, d := range tab.Decorations {
		if d.Slot != "tab.badge" {
			continue
		}
		text := ansi.Truncate(cleanLine(d.Text), badgeWidth, "")
		if text == "" {
			continue
		}
		texts = append(texts, text)
		colours = append(colours, m.decorationColour(d.Style))
	}
	return texts, colours
}

// label is tab's label (a plugin's word for it, the tab.label slot) cut to
// labelWidth columns, with the colour of its style, or "" for none. The
// server keeps one per tab; were there more, the last would do.
func (m *Model) label(tab protocol.TabInfo) (string, color.Color) {
	text, style := "", ""
	for _, d := range tab.Decorations {
		if d.Slot == "tab.label" {
			text, style = ansi.Truncate(cleanLine(d.Text), labelWidth, ""), d.Style
		}
	}
	if text == "" {
		return "", nil
	}
	return text, m.decorationColour(style)
}

// badgeRow is tab's label and then its badges drawn for the end of its
// first row, a space before each, and their width.
func (m *Model) badgeRow(tab protocol.TabInfo, bg lipgloss.Style) (string, int) {
	texts, colours := m.badges(tab)
	if text, colour := m.label(tab); text != "" {
		texts, colours = append([]string{text}, texts...), append([]color.Color{colour}, colours...)
	}
	out, w := "", 0
	for i, text := range texts {
		out += bg.Render(" ") + bg.Foreground(colours[i]).Render(text)
		w += 1 + ansi.StringWidth(text)
	}
	return out, w
}

// tabDetail is a tab's second row in the bar, indented to line up with its
// name: the look line of a tab Claude flagged; the live row of a tab with a
// Claude in it; "running · <folder>" or "idle · <folder>" for a shell; the
// folder for anything else.
func (m *Model) tabDetail(tab protocol.TabInfo, indent, width int, bg lipgloss.Style) string {
	muted := bg.Foreground(m.theme.Muted)
	s := muted.Render(strings.Repeat(" ", indent))
	room := width - indent - 1
	if tab.Look != "" {
		return s + bg.Foreground(m.theme.LookText).Render(claude.OneLine(tab.Look))
	}
	if live := m.liveRow(tab, bg); live != "" {
		if pct, style, ok := m.contextUsed(tab, bg); ok && room-ansi.StringWidth(pct) >= minLiveRoom {
			return fitStyled(s+live, width-ansi.StringWidth(pct)-2, bg) + bg.Render(" ") + style.Render(pct) + bg.Render(" ")
		}
		return s + live
	}
	if tab.Kind == "shell" {
		status, style := "idle", muted
		if tab.Running {
			status, style = "running", bg.Foreground(m.theme.Running)
		}
		s += style.Render(status)
		room -= len(status) + 3
		if room < 1 || tab.Cwd == "" {
			return s
		}
		s += muted.Render(" · ")
	}
	return s + muted.Render(folder(tab.Cwd, m.home, max(room, 1)))
}

// minNameRoom is the least room a tab's name keeps before its group label
// is left out, and minRoleNameRoom before its role label is (unless the
// whole name fits in less).
const (
	minNameRoom     = 8
	minRoleNameRoom = 12
)

// minLiveRoom is the least room the live row keeps for itself before the
// context figure is left out.
const minLiveRoom = 8

// liveRow is what a tab's Claude is doing, or "" when it has no state:
// "● needs you", "◌ <time working> · <last action>" or "✓ done".
func (m *Model) liveRow(tab protocol.TabInfo, bg lipgloss.Style) string {
	t := m.theme
	switch tab.State {
	case "needs_you":
		return bg.Foreground(t.NeedsYou).Render("● needs you")
	case "working":
		s := "◌ working"
		if tab.Since != 0 {
			s = "◌ " + workingFor(m.now().Sub(time.Unix(tab.Since, 0)))
		}
		out := bg.Foreground(t.Working).Render(s)
		if action := claude.OneLine(tab.LastAction); action != "" {
			out += bg.Foreground(t.Muted).Render(" · " + action)
		}
		return out
	case "done":
		return bg.Foreground(m.flashedText(tab, t.Done)).Render("✓ done")
	}
	return ""
}

// contextUsed is how full a tab's Claude's context is, as "38%", in the
// running colour at 80% and over; ok is false while it isn't known.
func (m *Model) contextUsed(tab protocol.TabInfo, bg lipgloss.Style) (pct string, style lipgloss.Style, ok bool) {
	if tab.ContextWindow <= 0 || tab.ContextUsed <= 0 {
		return "", bg, false
	}
	n := tab.ContextUsed * 100 / tab.ContextWindow
	style = bg.Foreground(m.theme.Muted)
	if n >= 80 {
		style = bg.Foreground(m.theme.Running)
	}
	return strconv.Itoa(n) + "%", style, true
}

// workingFor is how long a Claude has been working, as the bar shows it:
// "45s", "4m", "1h 5m".
func workingFor(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d/time.Second)) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	}
	h, mins := int(d/time.Hour), int(d%time.Hour/time.Minute)
	if mins == 0 {
		return strconv.Itoa(h) + "h"
	}
	return strconv.Itoa(h) + "h " + strconv.Itoa(mins) + "m"
}

// workingTickMsg comes each second while some tab's Claude is working, so
// the time it has been at it goes up.
type workingTickMsg struct{}

// anyWorking reports whether some tab's Claude is working.
func (m *Model) anyWorking() bool {
	for _, tab := range m.allTabs {
		if tab.State == "working" {
			return true
		}
	}
	return false
}

// startTick starts the working tick when some tab is working, or waiting on
// A (column 1 says for how long), and it isn't already running.
func (m *Model) startTick() tea.Cmd {
	if m.ticking || !m.anyWorking() && len(m.waitingOrder()) == 0 {
		return nil
	}
	m.ticking = true
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return workingTickMsg{} })
}

// fitStyled pads or cuts a styled row to exactly width cells, padding with bg.
func fitStyled(s string, width int, bg lipgloss.Style) string {
	if width <= 0 {
		return ""
	}
	s = ansi.Truncate(s, width, "…")
	return s + bg.Render(strings.Repeat(" ", max(width-ansi.StringWidth(s), 0)))
}

// barFrame puts the bar's border round rows.
func (m *Model) barFrame(rows []string) string {
	return lipgloss.NewStyle().Border(m.theme.Edge).BorderForeground(m.theme.Border).Render(strings.Join(rows, "\n"))
}

// repoColour is a tab's repo colour, or the muted colour before the
// server has sent one.
func (m *Model) repoColour(tab protocol.TabInfo) color.Color {
	if tab.Colour == "" {
		return m.theme.Muted
	}
	return lipgloss.Color(tab.Colour)
}

// barRowsIn is how many rows inside the bar's border,
// there are for tabs in a bar bodyH rows high.
func (m *Model) barRowsIn(bodyH int) int { return max(bodyH-2, 0) }

// barRows is barRowsIn for the window's bar.
func (m *Model) barRows() int { return m.barRowsIn(m.bodyRows()) }

// barSelection is the tab the bar highlights: the selection in tab bar
// mode (-1 while that is a row that isn't a tab), otherwise the focused
// tab, or the folded tab it is under.
func (m *Model) barSelection() int {
	if m.mode == modeTabBar {
		if !m.barOnTab() {
			return -1
		}
		return m.barSel
	}
	return m.shownTab(m.focusedIndex())
}

// scrollBar moves the bar's first visible entry (barEntries) so the
// selection is in view and no room is left empty below the last entry
// while earlier ones are hidden. It counts rows as barLayout draws them
// (barSpan), the sections' headings and the rail's rules included.
func (m *Model) scrollBar() {
	if m.drag != nil {
		return // the drag scrolls the bar itself, past its edges
	}
	rail := m.railShown()
	rows := m.barRows() - m.headingRows()
	entries := m.barEntries()
	sel := m.entryAt(entries)
	if sel < 0 {
		m.barTop = 0
		return
	}
	top := min(max(m.barTop, 0), len(entries)-1)
	if sel < top {
		top = sel
	}
	for top < sel && m.barSpan(entries, top, sel, rail) > rows {
		top++
	}
	for top > 0 && m.barSpan(entries, top-1, len(entries)-1, rail) <= rows {
		top--
	}
	m.barTop = top
}

// folder is cwd as the bar shows it: ~ for home, and shortened from the
// left to width cells.
func folder(cwd, home string, width int) string {
	if home != "" && (cwd == home || strings.HasPrefix(cwd, home+"/")) {
		cwd = "~" + cwd[len(home):]
	}
	if ansi.StringWidth(cwd) <= width {
		return cwd
	}
	return "…" + ansi.TruncateLeft(cwd, ansi.StringWidth(cwd)-width+1, "")
}

// fit pads or cuts s to exactly width cells.
func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = ansi.Truncate(s, width, "…")
	return s + strings.Repeat(" ", width-ansi.StringWidth(s))
}

// barNum is n right-aligned in w columns, blank for a row column 2 doesn't
// number (n is 0): the harness, a project, the forum and the main agent.
func barNum(w, n int) string {
	if n == 0 {
		return strings.Repeat(" ", w)
	}
	return fmt.Sprintf("%*d", w, n)
}
