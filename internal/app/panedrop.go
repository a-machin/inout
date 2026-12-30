package app

// This file is dragging a tab onto a pane, from its row in column 2 or, in a
// split, by its title. The press on one is kept and does nothing, so a drag
// has nothing to undo: with the button up again before the pointer has left the
// row it's done then, as any other press is.

import (
	"cmp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
)

// heldPress is a press that waits for its release.
type heldPress struct {
	click    tea.MouseClickMsg
	paneTab            // what it would drag
	why      string    // why that can't be a pane, "" when it can
	block    BlockID   // what the press was in
	row      string    // the row it's on (RowKey), "" for a pane's title
	session  bool      // Projects takes it too
	float    Float     // what was open then
	dragging bool      // the pointer has left the row or title
	unsplit  bool      // it's on the button that takes tab out of its split
	edge     *edgeDrag // it's on the edge between two panes, nil for any other
}

// holdPress keeps press c when it's on a tab that can be dragged, and reports
// whether it did.
func (m *Model) holdPress(c tea.MouseClickMsg) bool {
	if c.Button != tea.MouseLeft || !m.takesPress() || m.coveredAt(c.X, c.Y) {
		return false
	}
	held := &heldPress{click: c, float: m.shell.float}
	id, x, y := m.BlockAt(c.X, c.Y)
	held.block = id
	inside := m.insideBlock(id, x, y) && m.focusable(id)
	block := m.blockAt(id) // search may be in column 1
	if b, ok := block.(*listBlock); ok && inside {
		held.paneTab, held.session, held.why = b.dragAt(m, x, y)
		held.row = m.rowPressed(id, x, y)
	} else if b, ok := block.(*projectsBlock); ok && inside {
		held.paneTab, held.why = b.dragAt(m, y)
		held.row = m.rowPressed(id, x, y)
	} else if m.shell.float == nil {
		held.tab = m.titleAt(c.X, c.Y)
	}
	if held.paneTab == (paneTab{}) && held.why == "" {
		return false
	}
	m.shell.list.held, m.shell.drag = held, id
	if held.row == "" {
		m.shell.drag = BlockTerminal
	}
	return true
}

// takesPress reports whether the window is in a mode where a press in a block
// does something.
func (m *Model) takesPress() bool {
	return m.mode == modeTab || m.mode == modeCopy || m.mode == modePrefix
}

// titleAt is the tab whose pane has its title at window cell x, y, "" for none,
// with no split, or on the name of its side view, which is a button.
func (m *Model) titleAt(x, y int) string {
	tab := m.paneAt(x, y)
	if tab == "" || m.sideCovers() || y != m.paneRect(tab).Y || m.onSideMark(x, y) {
		return ""
	}
	if id, _, _ := m.BlockAt(x, y); id != BlockTerminal && id != BlockNone {
		return "" // a column that has slid out over it
	}
	return tab
}

// coveredAt reports whether something is open over the blocks at window cell
// x, y.
func (m *Model) coveredAt(x, y int) bool {
	if f := m.shell.float; f != nil && within(m.slotRect(f), x, y) || m.overPrefixMenu(x, y) {
		return true
	}
	for _, o := range m.shell.overlays {
		if within(m.overlayRect(o), x, y) {
			return true
		}
	}
	return false
}

// stillOn reports whether window cell x, y is on the row or title held is on.
func (m *Model) stillOn(held *heldPress, x, y int) bool {
	if held.row == "" {
		return m.titleAt(x, y) == held.tab
	}
	id, ix, iy := m.BlockAt(x, y)
	return id == held.block && m.rowPressed(id, ix, iy) == held.row
}

// notMoved reports whether window cell x, y is the one pressed, whatever is there
// now, or on that line of the list, where another row may have come under it.
func (m *Model) notMoved(held *heldPress, x, y int) bool {
	if x == held.click.X && y == held.click.Y {
		return true
	}
	id, _, _ := m.BlockAt(x, y)
	return held.row != "" && id == held.block && y == held.click.Y
}

// heldTo is the pointer moving, or the button coming up, after a press that
// was kept. The pointer moving with no button down says that the release was
// lost: a terminal needn't tell of one outside it.
func (m *Model) heldTo(msg tea.MouseMsg) tea.Cmd {
	e, held := msg.Mouse(), m.shell.list.held
	m.shell.dragX, m.shell.dragY = e.X, e.Y
	_, released := msg.(tea.MouseReleaseMsg)
	if !released && e.Button == tea.MouseNone {
		m.endDrag()
		return nil
	}
	if held.edge != nil {
		return m.edgeTo(held, msg)
	}
	if held.unsplit {
		if released {
			m.endDrag()
			if m.unsplitAt(e.X, e.Y) == held.tab {
				m.unsplit(held.tab)
				m.clickedAt = m.now() // a second click would be on the pane that has grown there
			}
		}
		return nil
	}
	if !held.dragging && !m.stillOn(held, e.X, e.Y) && !m.notMoved(held, e.X, e.Y) {
		held.dragging = true
		if held.session {
			m.StartDrag(Drag{From: BlockList, Tab: held.tab})
		}
	}
	if !released {
		return nil
	}
	d, onPane := m.dropPane()
	_, out := m.unsplitDrop()
	session := m.shell.dragged
	m.endDrag()
	switch {
	case !held.dragging:
		return m.letGo(held, msg)
	case out:
		m.unsplit(held.tab)
	case onPane && d.why != "":
		m.notice = d.why
	case onPane:
		if m.notice = ""; m.putInPane(held.paneTab, d.at, d.side) && m.mode == modePrefix {
			m.mode, m.popupShown = modeTab, false
		}
	case session != nil && m.takesPress() && !m.coveredAt(e.X, e.Y):
		id, x, y := m.BlockAt(e.X, e.Y)
		if to, ok := m.blockAt(id).(DropTarget); ok {
			return to.Drop(m, *session, x, y)
		}
	}
	return nil
}

// letGo does the press that was kept, on the row as it is now, and then its
// release. It does nothing when the row has gone, or something has opened since
// that the press wasn't for.
func (m *Model) letGo(held *heldPress, release tea.MouseMsg) tea.Cmd {
	if !m.takesPress() || m.shell.float != held.float {
		return nil
	}
	c := held.click
	if held.row != "" {
		r, _ := m.blockRect(held.block)
		b, ok := m.blockAt(held.block).(rowKeeper)
		if !ok {
			return nil // something else is in its place
		}
		y, ok := b.RowAt(m, held.row, c.X-r.X-1)
		if !ok {
			return nil
		}
		if held.block == BlockList {
			if p, _, _ := m.shell.list.dragAt(m, c.X-r.X-1, y); p.project != held.project {
				return nil // the list is another project's now
			}
		}
		c.Y = r.Y + 1 + y
	}
	if !m.stillOn(held, c.X, c.Y) {
		return nil
	}
	return tea.Batch(m.mouseUnder(c), m.mouse(release))
}

// endDrag forgets the press the mouse is on and what it drags, and reports
// whether there was one that had been kept. There's nothing to put back, and an
// edge stays where it was dragged to.
func (m *Model) endDrag() bool {
	held, edge := m.shell.list.held != nil, m.heldEdge()
	m.showEdge()
	m.shell.drag, m.shell.dragged, m.shell.list.held = BlockNone, nil, nil
	if edge != nil && edge.moved {
		m.changeSplits(m.splits) // even one put back, as splitsAsked has said it's coming
	}
	return held
}

// escDrag is esc while a press is kept: it ends that and nothing else, and what
// the mouse does until the button is up counts for nothing.
func (m *Model) escDrag() bool {
	if d := m.heldEdge(); d != nil {
		d.to = d.from
	}
	if !m.endDrag() {
		return false
	}
	m.deadPress = true
	return true
}

// paneDrop is where what's being dragged would go: on a side of the pane
// showing at, in rect. why is what stops it, "" for nothing.
type paneDrop struct {
	at   string
	pane Rect
	side layout.Side
	rect Rect
	why  string
}

// dropPane is where what's being dragged would go, let go now, and whether the
// pointer is on a pane at all.
func (m *Model) dropPane() (paneDrop, bool) {
	held, x, y := m.shell.list.held, m.shell.dragX, m.shell.dragY
	if held == nil || !held.dragging || m.link != linkUp || !m.takesPress() ||
		m.nothingOpen() || !m.isTab(m.focused) || m.sideCovers() || m.coveredAt(x, y) {
		return paneDrop{}, false
	}
	if id, _, _ := m.BlockAt(x, y); id != BlockTerminal && id != BlockNone {
		return paneDrop{}, false
	}
	tab, ok := m.paneTabNow(held.paneTab)
	if !ok && held.why == "" {
		return paneDrop{}, false
	}
	d := paneDrop{at: m.paneAt(x, y)}
	if d.pane = m.mainSplit().Term; d.at != "" {
		d.pane = m.paneRect(d.at)
	} else if d.at = m.focused; m.panes() != nil || !within(d.pane, x, y) {
		return paneDrop{}, false // the strip, or outside the panel
	}
	switch {
	case held.why != "":
		d.why = held.why
		return d, true
	case d.at == tab:
		d.why = samePane
		return d, true
	}
	sides := m.sidesFor(tab, d.at)
	if len(sides) == 0 {
		d.why = noPaneRoom
		return d, true
	}
	d.side = nearestSide(d.pane, x, y, sides)
	d.rect = m.landing(cmp.Or(tab, "new"), d.at, d.side)
	return d, true
}

// nearestSide is the one of sides that window cell x, y in r is nearest, as a
// share of r's width or height: a cell is taller than it's wide, and a pane
// usually wider than it's tall. The first of those as near.
func nearestSide(r Rect, x, y int, sides []layout.Side) layout.Side {
	far := func(side layout.Side) int { // from the middle of the cell, times 2*W*H
		switch side {
		case layout.SideLeft:
			return (2*(x-r.X) + 1) * r.H
		case layout.SideRight:
			return (2*(r.X+r.W-x) - 1) * r.H
		case layout.SideUp:
			return (2*(y-r.Y) + 1) * r.W
		}
		return (2*(r.Y+r.H-y) - 1) * r.W
	}
	best := sides[0]
	for _, side := range sides[1:] {
		if far(side) < far(best) {
			best = side
		}
	}
	return best
}

// landing is where tab goes when it's put on a side of the pane showing at:
// what paneRect says with that split in place, so it's never another answer.
func (m *Model) landing(tab, at string, side layout.Side) Rect {
	was := m.splits
	defer func() { m.splits = was }()
	m.splits = []layout.Panes{m.besideIn(tab, at, side)}
	return m.paneRect(tab)
}

// dropLayers is layers with where the tab being dragged would go lit over
// them, its name in the middle, or why there's no room for it there. A column
// that would take it out of its split says that.
func (m *Model) dropLayers(layers []*lipgloss.Layer) []*lipgloss.Layer {
	if r, out := m.unsplitDrop(); out {
		return append(layers, m.litDrop(r, unsplitSays).Z(1)) // over a column that has slid out
	}
	d, ok := m.dropPane()
	if !ok || d.why == samePane {
		return layers
	}
	if d.why != "" {
		text := lipgloss.NewStyle().Foreground(m.theme.Text).Render(ansi.Truncate(" "+d.why, d.pane.W-3, "…") + " ")
		w := ansi.StringWidth(text)
		top := lipgloss.NewStyle().Foreground(m.theme.Muted).Render(strings.Repeat(m.theme.Edge.Top, w))
		x, y := d.pane.X+(d.pane.W-w-2)/2, d.pane.Y+(d.pane.H-3)/2
		return append(layers, lipgloss.NewLayer(m.frameRound(top, w, 1, m.theme.Muted)).X(x).Y(y),
			lipgloss.NewLayer(text).X(x+1).Y(y+1))
	}
	return append(layers, m.litDrop(d.rect, m.paneTabName(m.shell.list.held.paneTab)))
}

// litDrop is r lit as the place a drag would end, with words in the middle.
func (m *Model) litDrop(r Rect, words string) *lipgloss.Layer {
	lit := lipgloss.NewStyle().Background(m.theme.Open).Foreground(m.theme.Focus)
	box := lit.Border(m.theme.Edge).BorderForeground(m.theme.Focus).BorderBackground(m.theme.Open).
		Width(r.W).Height(r.H).Align(lipgloss.Center, lipgloss.Center).
		Render(lit.Bold(true).Render(ansi.Truncate(words, r.W-4, "…")))
	return lipgloss.NewLayer(box).X(r.X).Y(r.Y)
}

// dropWords is what the bottom bar says while a tab is dragged, "" when it
// isn't or Projects has its own words for it.
func (m *Model) dropWords() string {
	held := m.shell.list.held
	if held != nil && held.edge != nil && held.edge.moved {
		return m.edgeWords()
	}
	if held == nil || !held.dragging {
		return ""
	}
	if _, ok := m.dropTarget(); ok {
		return ""
	}
	if _, out := m.unsplitDrop(); out {
		return "Take " + m.paneTabName(held.paneTab) + " out of the split · esc cancels"
	}
	if held.why != "" {
		return held.why
	}
	d, ok := m.dropPane()
	switch {
	case !ok && held.row == "" && m.shellLayout().Col2.W > 0:
		return "Let go on a pane to move it, or on the sessions or projects list to take it out · esc cancels"
	case !ok && held.session:
		return "Let go on a pane or a project · esc cancels"
	case !ok:
		return "Let go on a pane · esc cancels"
	case d.why != "":
		return d.why
	}
	at, _ := m.tabInfo(d.at)
	where := map[layout.Side]string{layout.SideLeft: "to the left of", layout.SideRight: "to the right of",
		layout.SideUp: "above", layout.SideDown: "below"}[d.side]
	return "Put " + m.paneTabName(held.paneTab) + " " + where + " " + m.paneName(at) + " · esc cancels"
}
