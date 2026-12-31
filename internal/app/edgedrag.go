package app

// This file is dragging the edge between two panes with the mouse. The panes
// and their programs change size together as it moves, at most every
// edgeEvery, and the server is told of the new split once, as it's let go.

import (
	"reflect"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/layout"
)

// edgeEvery is the least time between two sizes of the panes while an edge is
// dragged: as often as a held resize key, which programs keep up with.
const edgeEvery = 33 * time.Millisecond

// What the bottom bar says of an edge.
const (
	edgeSays     = "Drag to resize · double-click makes the two the same size"
	edgeDragSays = "Let go to keep this size · esc puts it back"
	edgeStopSays = noFurther + " · esc puts it back"
)

// edgeDrag is an edge between two panes, from the press on it to the release.
type edgeDrag struct {
	layout.Edge
	area    Rect         // what the split is shown in
	from    layout.Panes // the split as it was pressed
	now     layout.Panes // as it's shown now
	to      layout.Panes // where the pointer has it: shown once it's due
	stopped bool         // the pointer has gone further than the edge can
	moved   bool         // it has been dragged, not only pressed
	shown   time.Time    // when the panes last changed size
	twice   bool         // the press is a double-click's second
}

// edgeClick is the last press on an edge that wasn't a drag.
type edgeClick struct {
	layout.Edge
	at time.Time
}

// edgeDueMsg is the time having come for the panes to follow the pointer.
type edgeDueMsg struct{}

// shownArea is what the panes on screen share.
func (m *Model) shownArea() Rect {
	area, _ := m.dockSplit(m.shellLayout().Term) // the user may be in the strip
	return area
}

// edgeAt is the edge under window cell x, y that a press there would take, and
// false for none: with something over it, or on a pane's title, which has a
// drag of its own.
func (m *Model) edgeAt(x, y int) (layout.Edge, bool) {
	if len(m.splits) == 0 || m.link != linkUp || m.shell.float != nil || !m.takesPress() && m.mode != modeArrange ||
		m.sideCovers() || m.coveredAt(x, y) || m.titleAt(x, y) != "" {
		return layout.Edge{}, false
	}
	if id, _, _ := m.BlockAt(x, y); id != BlockTerminal && id != BlockNone {
		return layout.Edge{}, false // a column that has slid out over it
	}
	split, shown := m.shownSplit()
	if !shown {
		return layout.Edge{}, false
	}
	return split.EdgeAt(m.shownArea(), x, y)
}

// heldEdge is the edge the mouse has hold of, nil for none.
func (m *Model) heldEdge() *edgeDrag {
	if held := m.shell.list.held; held != nil {
		return held.edge
	}
	return nil
}

// litEdge is where the edge is that the mouse has hold of, or that the pointer
// at window cell x, y would take, and false for none. While the mouse is held
// for anything else, letting go on one does nothing.
func (m *Model) litEdge(x, y int) (Rect, bool) {
	if d := m.heldEdge(); d != nil {
		return d.now.EdgeRect(d.area, d.Edge), m.edgeStays(d)
	}
	if m.shell.drag != BlockNone || m.progPress != nil || m.copy != nil && m.copy.dragging {
		return Rect{}, false
	}
	e, ok := m.edgeAt(x, y)
	if !ok {
		return Rect{}, false
	}
	split, _ := m.shownSplit()
	return split.EdgeRect(m.shownArea(), e), true
}

// edgeStays reports whether the split is still as d last showed it: a pane may
// have closed, or the window changed size.
func (m *Model) edgeStays(d *edgeDrag) bool {
	split, shown := m.shownSplit()
	return shown && m.shownArea() == d.area && reflect.DeepEqual(split, d.now)
}

// holdEdge keeps press c when it's on an edge, and reports whether it did.
func (m *Model) holdEdge(c tea.MouseClickMsg) bool {
	if c.Button != tea.MouseLeft {
		return false
	}
	e, ok := m.edgeAt(c.X, c.Y)
	if !ok {
		return false
	}
	split, _ := m.shownSplit()
	last, now := m.edgeClicked, m.now()
	m.edgeClicked = edgeClick{Edge: e, at: now}
	d := &edgeDrag{Edge: e, area: m.shownArea(), from: split, now: split, to: split,
		twice: last.Edge == e && !last.at.IsZero() && now.Sub(last.at) < doubleClick}
	if d.twice {
		m.edgeClicked = edgeClick{} // a third is a click again
	}
	m.shell.list.held, m.shell.drag = &heldPress{click: c, edge: d}, BlockTerminal
	return true
}

// edgeTo is the pointer moving, or the button coming up, with held on an edge.
func (m *Model) edgeTo(held *heldPress, msg tea.MouseMsg) tea.Cmd {
	d, e := held.edge, msg.Mouse()
	_, released := msg.(tea.MouseReleaseMsg)
	if !m.edgeStays(d) {
		m.endDrag()
		m.deadPress = !released // the rest of it is for a split that has gone
		return nil
	}
	cells := e.X - held.click.X
	if d.Stacked {
		cells = e.Y - held.click.Y
	}
	if cells != 0 && !d.moved {
		d.moved, m.edgeClicked, m.notice = true, edgeClick{}, ""
		m.prefixOver()
	}
	if d.moved {
		went := 0
		d.to, went = d.from.EdgeMoved(d.area, d.Edge, cells)
		d.stopped = went != cells
		if released || !m.now().Before(m.edgeDue()) {
			m.showEdge()
		}
	}
	if !released {
		return nil
	}
	m.endDrag()
	switch {
	case d.moved:
	case d.twice:
		if to := d.from.EdgeEven(d.area, d.Edge); !reflect.DeepEqual(to, d.from) {
			m.prefixOver()
			m.rearrange(to)
		}
	case m.takesPress() && m.shell.float == nil: // one opened since isn't what was clicked
		return tea.Batch(m.mouseUnder(held.click), m.mouse(msg)) // a click on a border, as on any other
	}
	return nil
}

// prefixOver ends a prefix that was waiting for its key.
func (m *Model) prefixOver() {
	if m.mode == modePrefix {
		m.mode, m.popupShown = modeTab, false
	}
}

// edgeDue is when the panes are to follow the pointer, zero when they have.
func (m *Model) edgeDue() time.Time {
	d := m.heldEdge()
	if d == nil || reflect.DeepEqual(d.to, d.now) || !m.edgeStays(d) {
		return time.Time{}
	}
	return d.shown.Add(edgeEvery)
}

// showEdge has the panes, and their programs, take the sizes the pointer has
// given them, if there are any to take.
func (m *Model) showEdge() {
	d := m.heldEdge()
	if d == nil || reflect.DeepEqual(d.to, d.now) || !m.edgeStays(d) {
		return
	}
	m.splits = slices.Clone(m.splits)
	m.splits[m.splitWith(m.focused)] = d.to
	d.now, d.shown = d.to, m.now()
	m.syncShow()
}

// edgeBack puts the edge being dragged back where it was pressed, even when the
// window has changed size since or shows another tab.
func (m *Model) edgeBack() {
	d := m.heldEdge()
	if d == nil {
		return
	}
	i := slices.IndexFunc(m.splits, func(p layout.Panes) bool { return reflect.DeepEqual(p, d.now) })
	if d.to = d.now; i < 0 || !d.moved {
		return // it's another split now
	}
	m.splits = slices.Clone(m.splits)
	m.splits[i] = d.from
	d.now, d.to = d.from, d.from
	m.syncShow()
}

// withDragged is splits, as the server has them, with the one whose edge is
// being dragged as it's shown here: the server isn't told of that until it's
// let go. One that has other panes now is left, which ends the drag.
func (m *Model) withDragged(splits []layout.Panes) []layout.Panes {
	d := m.heldEdge()
	if d == nil || !d.moved {
		return splits
	}
	splits = slices.Clone(splits)
	for i, p := range splits {
		if samePanes(p, d.now) {
			splits[i] = d.now
		}
	}
	return splits
}

// samePanes reports whether a and b are the same panes in the same places,
// whatever their sizes.
func samePanes(a, b layout.Panes) bool {
	return a.Tab == b.Tab && a.Stacked == b.Stacked && slices.EqualFunc(a.Kids, b.Kids, samePanes)
}

// edgeLayers is layers with the edge under the pointer, or being dragged, drawn
// heavy with a handle in its middle. What opens over the panes goes over it.
func (m *Model) edgeLayers(layers []*lipgloss.Layer) []*lipgloss.Layer {
	colour := m.theme.Focus
	if m.heldEdge() == nil {
		if colour = m.theme.Text; !m.hover.on {
			return layers
		}
	}
	r, ok := m.litEdge(m.hover.x, m.hover.y)
	if !ok {
		return layers
	}
	line := strings.Repeat("━", (r.W-2)/2) + "▴▾" + strings.Repeat("━", r.W-2-(r.W-2)/2)
	if r.H > 1 {
		rows := slices.Repeat([]string{"┃┃"}, r.H)
		rows[r.H/2] = "◂▸"
		line = strings.Join(rows, "\n")
	}
	return append(layers, lipgloss.NewLayer(lipgloss.NewStyle().Foreground(colour).Render(line)).X(r.X).Y(r.Y))
}

// edgeWords is what the bottom bar says of the edge being dragged, or the one
// under the pointer, "" for neither.
func (m *Model) edgeWords() string {
	d := m.heldEdge()
	switch {
	case d != nil && !m.edgeStays(d):
		return "" // the drag ends as the mouse next moves
	case d != nil && d.stopped:
		return edgeStopSays
	case d != nil && d.moved:
		return edgeDragSays
	}
	if _, ok := m.litEdge(m.hover.x, m.hover.y); ok && m.hover.on {
		return edgeSays
	}
	return ""
}
