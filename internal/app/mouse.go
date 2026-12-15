package app

// This file is the mouse outside the tab's terminal: clicking a tab in the
// bar goes to it, dragging one up or down the bar moves it, and clicking a
// row in the palette, an offer's pop-up or the found list picks it as its
// key would. The terminal's own clicks are copy mode's (selection.go).

import (
	"image/color"
	"slices"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// dropGlyph draws the line that shows where a dragged tab will land.
const dropGlyph = "━"

// barDrag is a tab pressed in the bar, from the press until it is let go.
// It is a click unless it is let go on another tab.
type barDrag struct {
	id   string // the pressed tab
	over int    // the tab under the pointer: the dragged tab takes its place
}

type barLineKind int

const (
	rowName          barLineKind = iota // a tab's first row (its only row in the rail)
	rowDetail                           // a tab's second row in the full bar
	rowRule                             // the rail's rule before a new repo's first tab
	rowDrop                             // where the dragged tab will land
	rowHeading                          // the heading: the project's name, or "Top level"
	rowBack                             // "Back to top level", above a project's heading
	rowProject                          // a project's first row at the top level (its only row in the rail)
	rowProjectDetail                    // a project's second row in the full bar: its tab count
	rowSection                          // a section's heading, PROJECT or TABS, inside a project (full bar only)
	rowBreak                            // the empty row ending the Project section
)

// barLine is one row inside the bar's border: what it shows, for a tab's
// rows and a rule which tab (-1 for the heading, the Back row, a
// project's rows, a section's heading and the break), for a project's rows
// which project, and for a section's heading its words.
type barLine struct {
	tab     int
	kind    barLineKind
	project string
	section string
}

// The section headings inside a project: the forum and main agent under
// headingProject, everything else under headingTabs.
const (
	headingProject = "PROJECT"
	headingTabs    = "TABS"
)

// sectionLines is the rows drawn before entries[k] when the bar shows a
// project in sections (barOwn above 0) and top is the first entry shown:
// PROJECT before the first tab, and before the first tab under Tabs the
// break, then TABS. The break is left out when that tab is the first shown,
// and the rail, with no room for words, has the break alone.
func (m *Model) sectionLines(entries []barEntry, k, top int, rail bool) []barLine {
	if m.barOwn <= 0 || entries[k].project != "" {
		return nil
	}
	i := entries[k].tab
	var out []barLine
	switch {
	case i < m.barOwn:
		if k == 0 && !rail {
			out = append(out, barLine{tab: -1, kind: rowSection, section: headingProject})
		}
	case k == 0 || entries[k-1].project != "" || entries[k-1].tab < m.barOwn:
		if k > top {
			out = append(out, barLine{tab: -1, kind: rowBreak})
		}
		if !rail {
			out = append(out, barLine{tab: -1, kind: rowSection, section: headingTabs})
		}
	}
	return out
}

// barLayout is the bar's rows, rows high: inside a project the Back row,
// the heading with the project's name, then from its first visible entry
// (barEntries) the full bar's two rows a tab or project, or the rail's one
// with rules between repos, the sections' headings and break
// (sectionLines), and the drop line while a tab is dragged onto another. Tabs under a folded tab are left out. Drawing and the mouse
// both go by it, so a click lands on the row drawn there.
func (m *Model) barLayout(rows int, rail bool) []barLine {
	from, over, dropping := m.dropAt()
	per := 2
	if rail {
		per = 1
	}
	var out []barLine
	add := func(r barLine) bool {
		if len(out) >= rows {
			return false
		}
		out = append(out, r)
		return true
	}
	if m.backShown() && !add(barLine{tab: -1, kind: rowBack}) {
		return out
	}
	if m.headingRows() > 0 && !add(barLine{tab: -1, kind: rowHeading}) {
		return out
	}
	entries := m.barEntries()
	top := min(max(m.barTop, 0), len(entries))
	prev := -1 // the tab drawn last, -1 after a project's row
	for k := top; k < len(entries); k++ {
		e := entries[k]
		// A section's heading and the break go with the entry after them:
		// both are drawn, or neither.
		if sec := m.sectionLines(entries, k, top, rail); len(sec) > 0 {
			if len(out)+len(sec)+per > rows {
				break
			}
			out = append(out, sec...)
			if rail {
				prev = -1 // the break stands in for the rule between repos
			}
		}
		if e.project != "" {
			prev = -1
			if len(out)+per > rows {
				break
			}
			out = append(out, barLine{tab: -1, kind: rowProject, project: e.project})
			if !rail {
				out = append(out, barLine{tab: -1, kind: rowProjectDetail, project: e.project})
			}
			continue
		}
		i := e.tab
		if rail && prev >= 0 && m.tabs[i].Repo != m.tabs[prev].Repo && !add(barLine{tab: i, kind: rowRule}) {
			break
		}
		prev = i
		if dropping && i == over && over < from {
			if len(out)+1+per > rows {
				break
			}
			out = append(out, barLine{tab: i, kind: rowDrop})
		}
		if len(out)+per > rows {
			break
		}
		out = append(out, barLine{tab: i, kind: rowName})
		if !rail {
			out = append(out, barLine{tab: i, kind: rowDetail})
		}
		if dropping && i == over && over > from && !add(barLine{tab: i, kind: rowDrop}) {
			break
		}
	}
	return out
}

// dropAt is where a drag would move its tab: from its place to over's.
// dropping is false with no drag, or while it is over its own tab.
func (m *Model) dropAt() (from, over int, dropping bool) {
	d := m.drag
	if d == nil {
		return 0, 0, false
	}
	from = m.tabIndex(d.id)
	return from, d.over, m.dropsOnto(from, d.over)
}

// dragging reports whether tab i is being dragged onto another tab, so its
// rows are drawn muted.
func (m *Model) dragging(i int) bool {
	from, _, dropping := m.dropAt()
	return dropping && i == from
}

// draggedRow is a row of the dragged tab: its text in colour, without its
// own styling.
func draggedRow(row string, base lipgloss.Style, colour color.Color) string {
	return base.Foreground(colour).Render(ansi.Strip(row))
}

func (m *Model) tabIndex(id string) int {
	return slices.IndexFunc(m.tabs, func(t protocol.TabInfo) bool { return t.ID == id })
}

// barTabAt is the tab drawn on window row y of the bar, or -1 for the
// heading, the Back row, a project's row, a section's heading, the break,
// a rule, the drop line, the border or the room below the last tab.
func (m *Model) barTabAt(y int) int {
	rows := m.barLayout(m.barRows(), m.railShown())
	r := y - 1 // the bar's top border
	if r < 0 || r >= len(rows) || rows[r].kind != rowName && rows[r].kind != rowDetail {
		return -1
	}
	return rows[r].tab
}

// barProjectAt is the project whose row is drawn on window row y of the
// bar, "" for any other row.
func (m *Model) barProjectAt(y int) string {
	rows := m.barLayout(m.barRows(), m.railShown())
	if r := y - 1; r >= 0 && r < len(rows) { // the bar's top border
		return rows[r].project
	}
	return ""
}

// barRowIsntTab reports whether window row y of the bar is the heading, the
// Back row, a project's row (or its count), a section's heading or the
// break: rows a tab isn't dropped on.
func (m *Model) barRowIsntTab(y int) bool {
	rows := m.barLayout(m.barRows(), m.railShown())
	r := y - 1 // the bar's top border
	if r < 0 || r >= len(rows) {
		return false
	}
	switch rows[r].kind {
	case rowBack, rowHeading, rowProject, rowProjectDetail, rowSection, rowBreak:
		return true
	}
	return false
}

// barBackAt reports whether window row y of the bar is the Back row.
func (m *Model) barBackAt(y int) bool {
	rows := m.barLayout(m.barRows(), m.railShown())
	r := y - 1 // the bar's top border
	return r >= 0 && r < len(rows) && rows[r].kind == rowBack
}

// inBar reports whether window cell x, y is on the bar, border included.
func (m *Model) inBar(x, y int) bool {
	return x >= 0 && x < m.barWidth() && y >= 0 && y < m.bodyRows()
}

// mouse handles a press, drag and release: in a pop-up it picks a row; a
// press anywhere else is the shell's (shellPress: it focuses the block
// it's in, runs a bottom bar hint); motion and the release go to the
// block the press went to; and in the tab's terminal it is the program's
// when that tracks the mouse (progmouse.go), else copy mode's drag-select.
func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	c, press := msg.(tea.MouseClickMsg)
	if press {
		// The last press's release never came: this is a new press.
		m.drag = nil
		m.shell.drag, m.shell.dragged = BlockNone, nil
		m.endProgPress()
	} else if m.progPress != nil {
		m.progPressTo(msg)
		return nil
	} else if m.shell.drag != BlockNone {
		return m.dragTo(msg)
	}
	e := msg.Mouse()
	if press && e.Button == tea.MouseLeft {
		if cmd, handled := m.popupClick(c.X, c.Y); handled {
			return cmd
		}
	}
	if m.mode == modeHelp || m.mode == modeOffer || m.mode == modeFound || m.mode == modePluginPopup || m.mode == modeNotifications || m.mode == modeTabHistory || m.mode == modeProjectPicker || m.mode == modePluginList || m.mode == modePluginInput || m.mode == modeSettings || m.mode == modeConfirm || m.mode == modeCommand || m.mode == modePins {
		return nil
	}
	var closed tea.Cmd
	if cmd, handled := m.overlayMouse(msg); handled {
		return cmd // an overlay's own, and the float under it stays
	}
	if m.shell.float != nil && press && c.Button == tea.MouseLeft && within(m.shellLayout().Bar, c.X, c.Y) {
		// The bottom bar shows the float's hints: a click on one runs it,
		// and the float stays up unless the action closes it.
		return m.bottomPress(c)
	}
	if m.shell.float != nil {
		cmd, handled := m.floatMouse(msg)
		if handled {
			return cmd
		}
		closed = cmd // a press outside closed it: on as if it weren't up
	}
	if press {
		if id, _, _ := m.BlockAt(c.X, c.Y); m.harnessUp && (id == BlockList || id == BlockSession) {
			// A click in column 2 puts the harness drop-down away and goes
			// to the row, as a press outside any float does (decided.md, Floats).
			m.hideHarness()
			m.syncShow()
		}
		if cmd, handled := m.shellPress(c); handled {
			return tea.Batch(closed, cmd)
		}
	}
	if press && c.Button == tea.MouseLeft {
		if id := m.spaceTabAt(c.X, c.Y); id != "" {
			m.setPanelFocus(false)
			m.pickSpaceTab(id)
			return nil
		}
		m.setPanelFocus(false) // a click on the tab takes the keys back
	}
	m.termMouse(msg)
	return closed
}

// popupClick is a click while a pop-up or the docked help panel shows:
// a row of the palette, an offer's pop-up or the found list picks it, as
// Enter (or the row's key) would. Help has nothing to pick. handled is
// false when the click is for the bar or the tab.
func (m *Model) popupClick(x, y int) (cmd tea.Cmd, handled bool) {
	switch m.mode {
	case modePalette:
		return m.paletteClick(x, y), true
	case modeOffer:
		box := m.offerBox()
		bx, by := m.centred(box)
		first := by + 3 // the border, the path and the blank row
		if m.offer.line > 0 {
			first++ // the line number's row
		}
		if j := y - first; j >= 0 && j < len(offerChoices) && x > bx && x < bx+lipgloss.Width(box)-1 {
			return m.offerKey(offerChoices[j].key), true
		}
		return nil, true
	case modeNotifications:
		m.notifyClick(x, y)
		return nil, true
	case modeTabHistory:
		m.tabHistoryClick(x, y)
		return nil, true
	case modeProjectPicker:
		m.pickerClick(x, y)
		return nil, true
	case modePluginList:
		m.pluginListClick(x, y)
		return nil, true
	case modePluginInput:
		return nil, true // the field waits for its own keys, as the rename does
	case modeSettings:
		return m.settingsClick(x, y), true
	case modeHome:
		return nil, true // the home page is moved through with keys
	case modeCommand:
		m.commandClick(x, y)
		return nil, true
	case modePins:
		m.pinsClick(x, y)
		return nil, true
	case modeFound:
		box := m.foundBox()
		bx, by := m.centred(box)
		if j := y - by - 1; j >= 0 && j < len(m.found.items) && x > bx && x < bx+lipgloss.Width(box)-1 {
			m.askOffer(m.found.tab, m.found.items[j])
		}
		return nil, true
	case modePluginPopup:
		if j := m.popupChoiceAt(x, y); j >= 0 {
			return m.pluginPopupKey(m.pluginPop.choices[j].Key), true
		}
		return nil, true
	case modeConfirm:
		// A click outside the box says no; one on it does nothing.
		box := m.confirmBox()
		bx, by := m.centred(box)
		w, h := lipgloss.Width(box), lipgloss.Height(box)
		if x < bx || x >= bx+w || y < by || y >= by+h {
			return m.confirmKey("n"), true
		}
		return nil, true
	case modeHelp:
		if !m.helpPanelShown() {
			return nil, true
		}
	}
	if pw := m.panelWidth(); pw > 0 && x >= m.w-pw && y < m.bodyRows() {
		// The docked panel: never the tab. Clicking a plugin's panel gives it the keys.
		if m.pluginPanelShown() {
			switch m.mode {
			case modeTab, modePrefix, modeTabBar, modeCopy:
				m.leaveCopy()
				m.mode, m.popupShown = modeTab, false
				m.setPanelFocus(true)
			}
		}
		return nil, true
	}
	return nil, false
}

// paletteClick picks the palette row at x, y; a section title, the query
// and anywhere outside the box do nothing.
func (m *Model) paletteClick(x, y int) tea.Cmd {
	px, py, pw, ph := m.paletteRect()
	if x <= px || x >= px+pw-1 || y < py+2 || y >= py+ph-1 {
		return nil
	}
	res := m.paletteResults()
	lines := paletteLines(res)
	at := m.palette.top + y - (py + 2) // below the border and the query
	if at >= len(lines) || lines[at].header != "" {
		return nil
	}
	m.palette.sel = lines[at].item
	return m.paletteAccept(res)
}

// paletteWheel scrolls the palette's list three rows a notch, keeping the
// highlighted row in view.
func (m *Model) paletteWheel(up bool) {
	p := m.palette
	lines := paletteLines(m.paletteResults())
	rows := m.paletteRows()
	step := wheelLines
	if up {
		step = -step
	}
	p.top = max(min(p.top+step, len(lines)-rows), 0)
	// A row in view with its section title in view too, so the palette's
	// own scrolling leaves the list where the wheel put it.
	shown := func(i int) bool {
		return i >= p.top && i < p.top+rows && lines[i].header == "" && (i == 0 || lines[i-1].header == "" || i-1 >= p.top)
	}
	if at := slices.IndexFunc(lines, func(l palLine) bool { return l.header == "" && l.item == p.sel }); at >= 0 && shown(at) {
		return
	}
	for i := range lines {
		if shown(i) {
			p.sel = lines[i].item
			if !up {
				return // the first row in view, scrolling down
			}
		}
	}
}

// dragKept reports whether a drag can go on in the mode the window is in:
// one the bar takes presses in, help only while docked.
func (m *Model) dragKept() bool {
	switch m.mode {
	case modeTab, modeTabBar, modePrefix, modeCopy:
		return true
	case modeHelp:
		return m.helpPanelShown()
	}
	return false
}

// barPress is a press at x, y: on a tab in the bar it starts what is a
// click or a drag once it is let go, on the Back row it shows the top
// level, and on a project's row that project's tabs. It reports whether the press was the bar's (on the bar, or
// ignored while the bar slides).
func (m *Model) barPress(x, y int) bool {
	if m.slide != nil {
		return x < max(m.slide.from, m.slide.to) && y < m.bodyRows()
	}
	if !m.inBar(x, y) {
		return false
	}
	switch m.mode {
	case modeTab, modeTabBar, modePrefix, modeCopy, modeHelp:
	default:
		return true // a question or a rename in the strip waits for its keys
	}
	if m.barBackAt(y) {
		// Out to the top level.
		m.leaveCopy()
		m.popupShown = false
		m.setPanelFocus(false)
		if m.mode != modeTabBar {
			m.mode = modeTab
		}
		m.goBack(m.barProject())
		return true
	}
	if p := m.barProjectAt(y); p != "" {
		m.landProject(p)
		return true
	}
	if i := m.barTabAt(y); i >= 0 {
		if m.onFoldArrow(i, x, y) {
			m.setFold(i, !m.folded[m.tabs[i].ID])
			return true
		}
		m.drag = &barDrag{id: m.tabs[i].ID, over: i}
	}
	return true
}

// onFoldArrow reports whether window cell x, y is bar tab i's fold arrow,
// on its first row in the full bar.
func (m *Model) onFoldArrow(i, x, y int) bool {
	if m.railShown() || m.foldArrow(i) == "" {
		return false
	}
	rows := m.barLayout(m.barRows(), false)
	r := y - 1 // the bar's top border
	return r >= 0 && r < len(rows) && rows[r].kind == rowName && x == 1+m.foldArrowCol(i)
}

// dragMouse is the pointer moving or let go while a tab is pressed: the
// drop line follows it, the bar scrolls past its top and bottom edges, and
// letting go moves the tab (or goes to it, let go on itself). Letting go
// outside the bar, or on the heading, the Back row or a project's row,
// cancels.
func (m *Model) dragMouse(msg tea.MouseMsg) {
	d := m.drag
	e := msg.Mouse()
	switch msg.(type) {
	case tea.MouseMotionMsg:
		m.dragOver(e.X, e.Y)
	case tea.MouseReleaseMsg:
		if e.X < 0 || e.X >= m.barWidth() || m.slide != nil {
			m.drag = nil
			return
		}
		m.dragOver(e.X, e.Y)
		m.drag = nil
		if m.barRowIsntTab(e.Y) {
			return
		}
		from := m.tabIndex(d.id)
		switch {
		case from < 0:
		case d.over == from:
			m.clickTab(from)
		case m.dropsOnto(from, d.over):
			m.moveOnto(d.id, m.tabs[d.over].ID)
		}
	}
}

// dragOver follows the pointer at x, y: past the bar's top or bottom edge
// the bar scrolls a row, and the tab under it is where the drag lands. A
// project's row is never where it lands: the drag stays on the tab it
// was last over.
func (m *Model) dragOver(x, y int) {
	if x < 0 || x >= m.barWidth() {
		return // outside the bar: letting go here cancels
	}
	inner := m.barRows()
	switch {
	case y <= 0 && m.barTop > 0:
		m.barTop--
	case y >= inner+1 && m.barScrollsDown():
		m.barTop++
	}
	y = max(min(y, inner), 1+m.headingRows())
	if i := m.barTabAt(y); i >= 0 {
		m.drag.over = i
	} else if rows := m.barLayout(inner, m.railShown()); y > len(rows) {
		// Below the last row: to the end of the tabs shown.
		for r := len(rows) - 1; r >= 0; r-- {
			if rows[r].kind == rowName {
				m.drag.over = rows[r].tab
				break
			}
		}
	}
}

// barScrollsDown reports whether rows are hidden below the bar's last
// one: entries (tabs or projects) after the last drawn.
func (m *Model) barScrollsDown() bool {
	drawn := 0
	for _, r := range m.barLayout(m.barRows(), m.railShown()) {
		if r.kind == rowName || r.kind == rowProject {
			drawn++
		}
	}
	return max(m.barTop, 0)+drawn < len(m.barEntries())
}

// clickTab goes to tab i, as A's own input in this window: tab bar mode,
// the prefix, copy mode and keys going to docked help all end.
func (m *Model) clickTab(i int) {
	m.leaveCopy()
	m.mode, m.popupShown = modeTab, false
	m.setPanelFocus(false)
	m.focusAsInput(m.tabs[i].ID)
}
