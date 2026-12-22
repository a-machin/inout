package app

// This file is how the two floats (floatscope.go) are drawn, and the mouse in
// them: the one frame, the column of tabs down its left, a line, and the tab.

import (
	"cmp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

func (f *scopeFloat) Rect(m *Model, window, term Rect) Rect { return FloatFrame(window) }

// column is the tab column in the window, inside the border.
func (f *scopeFloat) column(m *Model) Rect {
	window, _ := m.floatAreas()
	r := FloatFrame(window)
	return Rect{X: r.X + 1, Y: r.Y + 1, W: floatColumn(r.W - 2), H: max(r.H-2, 1)}
}

// Inner is the tab: what's right of the column and its line.
func (f *scopeFloat) Inner(m *Model) Rect {
	window, _ := m.floatAreas()
	r, col := FloatFrame(window), f.column(m)
	x := col.X + col.W + 1
	return Rect{X: x, Y: col.Y, W: max(r.X+r.W-1-x, 1), H: col.H}
}

// rows is the tab column's rows: the permanent tabs, then the shells and
// pins under their heading.
func (f *scopeFloat) rows(m *Model) []floatRow {
	var rows []floatRow
	for i, t := range f.tabs(m) {
		r := floatRow{Key: t.Name, N: i + 1, Mark: t.Mark, Title: t.Title, Hint: m.rowKey(t.Key)}
		if t.Find != nil {
			if tab, ok := m.tabInfo(t.Find(m, f.project)); ok {
				if mark, _ := stateRight(tab, m.now()); mark == "●" || mark == "✦" {
					r.Mark, r.Waiting = mark, true
				}
			}
		}
		switch {
		case t.Count != nil:
			r.Title = countTitle(t.Title, t.Count(m))
		case t.plugin != "":
			n := waitingCount(t.Mark, m.PluginTopbar(t.plugin))
			r.Title, r.Waiting = countTitle(t.Title, n), r.Waiting || n > 0
		}
		rows = append(rows, r)
	}
	rows = append(rows, floatRow{}, floatRow{Title: "SHELLS"})
	for i, t := range shellTabs(m, f.scope, f.project) {
		r := floatRow{Key: t.ID, N: len(f.tabs(m)) + i + 1, Mark: "⌗", Title: t.Name}
		if t.Pin != "" {
			r.Mark = "📌"
		} else if isOldNotes(t) {
			r.Mark, r.Title = "✎", t.Name+" (old)"
		}
		if mark, _ := stateRight(t, m.now()); mark == "●" || mark == "✦" {
			r.Mark, r.Waiting = mark, true
		}
		rows = append(rows, r)
	}
	return append(rows, floatRow{New: true})
}

// scroll has the row of the tab showing in view.
func (f *scopeFloat) scroll(m *Model) {
	f.top = floatTop(f.rows(m), f.on, f.top, f.column(m).H)
}

// tabTitle is what the tab showing is called, or the one to come.
func (f *scopeFloat) tabTitle(m *Model) string {
	if t, ok := f.named(m, f.on); ok {
		return t.Title
	}
	t, _ := f.shellTab(m, f.on)
	return cmp.Or(cleanLine(t.Name), f.coming)
}

// title is "<project> › Project harness" or "Global › Main harness". With the
// narrow column, which has no names, a permanent tab's key follows. A harness
// with a side view has that and its key last. The float is w cells wide.
func (f *scopeFloat) title(m *Model, w int) string {
	t, _ := f.named(m, f.on)
	of := "Global"
	if f.scope == ProjectFloat {
		of = m.projectName(f.project)
	}
	title := of + " › " + f.tabTitle(m)
	if k := m.rowKey(t.Key); k != "" && f.column(m).W == floatColNarrow {
		title += "  " + k
	}
	if f.on == "harness" && m.sideViewHidden(f.tab) {
		// Less the corners and the spaces by the title.
		head, mark := withSideMark(title, cleanWhole(m.sideInfo(f.tab).Title), m.sideKey(), w-4)
		title = head + " " + mark
	}
	return title
}

func (f *scopeFloat) View(m *Model, w, h int) string {
	col, in := f.column(m), f.Inner(m)
	var body []string
	switch why := f.missing(m); {
	case f.page(m) != nil:
		body = strings.Split(boxed(f.page(m).View(m, in.W, in.H), in.W, in.H), "\n")
	case why != "":
		body = m.startingBody(why+".", in.W, in.H)
	case f.tab != "" && !m.comesBack(f.tab):
		body = m.termBody(in.W, in.H)
	case f.on == "harness":
		body = m.startingBody(harnessStarting, in.W, in.H)
	case f.coming == newShellTitle:
		body = m.startingBody(shellStarting, in.W, in.H)
	default:
		body = m.startingBody(spaceStarting, in.W, in.H)
	}
	line := lipgloss.NewStyle().Foreground(m.theme.Border).Render(m.theme.Edge.Left)
	for y, row := range m.drawFloatRows(f.rows(m), f.on, f.top, col.W, col.H) {
		body[y] = row + line + body[y]
	}
	title, aside := f.title(m, w), ""
	if t, ok := f.programTitle(m); ok {
		title, aside = cleanLine(t.Crumb), cleanLine(t.Aside)
	}
	return m.frameBox(title, aside, w, h, strings.Join(body, "\n"), true)
}

// Mouse is a press on a tab in the column, which shows it, or on + New shell,
// and otherwise the page's or the terminal's. A drag that began in the terminal
// stays its own over the column.
func (f *scopeFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	col, in := f.column(m), f.Inner(m)
	if e.Kind == MousePress {
		f.esc = false
	}
	if e.Kind == MousePress && e.WinX < in.X {
		r, ok := floatRowAt(f.rows(m), f.top, e.WinY-col.Y, col.H)
		switch {
		case !ok || e.Button != tea.MouseLeft || !within(col, e.WinX, e.WinY):
		case r.New:
			f.newShell(m)
		default:
			f.show(m, r.Key)
		}
		return nil
	}
	if p := f.page(m); p != nil {
		// A press on the border is nothing of the page's.
		if e.Kind == MousePress && !within(in, e.WinX, e.WinY) {
			return nil
		}
		e.X, e.Y = e.WinX-in.X, e.WinY-in.Y
		return p.Mouse(m, e)
	}
	m.tabFloatMouse(e)
	return nil
}

// wheel is a wheel notch with the float up: the column's, the page's or the
// terminal's, whichever it's over.
func (f *scopeFloat) wheel(m *Model, msg tea.MouseWheelMsg) {
	delta := wheelLines
	switch msg.Button {
	case tea.MouseWheelDown:
	case tea.MouseWheelUp:
		delta = -wheelLines
	default:
		delta = 0 // sideways is only a program's
	}
	col := f.column(m)
	switch {
	case within(col, msg.X, msg.Y):
		f.top = floatTop(f.rows(m), "", f.top+delta, col.H)
	case !within(f.Inner(m), msg.X, msg.Y):
	case f.page(m) == nil:
		m.wheel(msg)
	case delta != 0:
		f.page(m).Wheel(m, delta)
	}
}

func (f *scopeFloat) Cursor(m *Model) (x, y int, ok bool) {
	if f.page(m) != nil {
		return 0, 0, false
	}
	return m.tabFloatCursor(f)
}

// Hints are the page's own, the keys about the float's tabs, the window's,
// then the key that closes the float, as the bar keeps the last one when it's
// short of room.
func (f *scopeFloat) Hints(m *Model) []Hint {
	var hints []Hint
	if p := f.page(m); p != nil {
		hints = p.Hints(m)
	}
	add := func(a keys.Action, label string) {
		if k := m.rowKey(a); k != "" {
			hints = append(hints, Hint{Key: k, Label: label, Action: a})
		}
	}
	add(keys.NewTab, "new shell")
	if f.on == "harness" && m.sideInfo(f.tab) != nil {
		add(keys.SideView, "side view")
	}
	t, shell := f.shellTab(m, f.on)
	if shell && t.Pin != "" {
		add(keys.CloseTab, "close pin")
	} else if isOldNotes(t) {
		add(keys.CloseTab, "close notes")
	} else if shell {
		add(keys.CloseTab, "close shell")
	}
	if len(f.tabs(m))+len(f.shells) > 1 {
		add(keys.NextTab, "next tab")
		add(keys.PrevTab, "previous")
	}
	if f.tab != "" {
		add(keys.CopyMode, "copy mode")
	}
	hints = append(hints, m.terminalHints()...)
	own := keys.Float
	if f.scope == GlobalFloat {
		own = keys.GlobalFloat
	}
	add(own, "close")
	return hints
}

// programTitle is the tab showing in the global float when its program says
// where it is: the float's title and bottom bar are then its own.
func (f *scopeFloat) programTitle(m *Model) (protocol.TabInfo, bool) {
	if f.scope == ProjectFloat || f.tab == "" || f.page(m) != nil {
		return protocol.TabInfo{}, false
	}
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats, m.panelTabs} {
		if i := tabIndex(list, f.tab); i >= 0 && list[i].Crumb != "" {
			return list[i], true
		}
	}
	return protocol.TabInfo{}, false
}
