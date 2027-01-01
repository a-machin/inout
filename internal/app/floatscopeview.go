package app

// This file is how the two floats (floatscope.go) are drawn, and the mouse in
// them: the one frame, the column of tabs down its left, a line, and the tab.

import (
	"cmp"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

func (f *scopeFloat) Rect(m *Model, window, term Rect) Rect { return f.frame(m, window) }

// column is the tab column in the window, inside the border.
func (f *scopeFloat) column(m *Model) Rect {
	window, _ := m.floatAreas()
	r := f.frame(m, window)
	// A blank row parts the tabs from the title.
	gap := columnGap(r)
	return Rect{X: r.X + 1, Y: r.Y + 1 + gap, W: f.columnW(r.W - 2), H: max(r.H-2-gap, 1)}
}

// columnGap is the rows left blank over the tab column of a float at r.
func columnGap(r Rect) int {
	if r.H < 8 {
		return 0
	}
	return 1
}

// columnW is the tab column's width for a frame inner cells wide. The settings
// have a list down the left of their own, so there it's always the narrow one.
func (f *scopeFloat) columnW(inner int) int {
	if f.scope == GlobalFloat && f.on == settingsTab {
		return floatColNarrow
	}
	return floatColumn(inner)
}

// Inner is the tab: what's right of the column and its line.
func (f *scopeFloat) Inner(m *Model) Rect {
	window, _ := m.floatAreas()
	r, col := f.frame(m, window), f.column(m)
	if f.aside(m) {
		return Rect{X: r.X + 1, Y: r.Y + 1, W: max(r.W-2, 1), H: max(r.H-2, 1)}
	}
	x := col.X + col.W + 1
	return Rect{X: x, Y: r.Y + 1, W: max(r.X+r.W-1-x, 1), H: max(r.H-2, 1)}
}

// rows is the tab column's rows: the permanent tabs, then the shells and
// pins under their heading.
func (f *scopeFloat) rows(m *Model) []floatRow {
	var rows []floatRow
	for i, t := range f.tabs(m) {
		r := floatRow{Key: t.Name, N: i + 1, Mark: t.Mark, Title: t.Title, Hint: m.rowKey(t.Key)}
		if t.Find != nil {
			if tab, ok := m.tabInfo(t.Find(m, f.project)); ok {
				if mark, _ := stateRight(tab, m.now()); wantsYou(mark) {
					r.Mark, r.Waiting = mark, true
				}
			}
		}
		switch {
		case t.Count != nil:
			r.Count = t.Count(m)
		case t.plugin != "":
			r.Count = waitingCount(t.Mark, m.PluginTopbar(t.plugin))
			r.Waiting = r.Waiting || r.Count > 0
		}
		rows = append(rows, r)
	}
	rows = append(rows, floatRow{}, floatRow{Title: "SHELLS"})
	for i, t := range shellTabs(m, f.scope, f.project) {
		r := floatRow{Key: t.ID, N: len(f.tabs(m)) + i + 1, Mark: "⌗", Title: t.Name + ranBefore(t)}
		if t.Pin != "" {
			r.Mark = "📌"
		} else if isOldNotes(t) {
			r.Mark, r.Title = "✎", t.Name+" (old)"
		}
		if mark, _ := stateRight(t, m.now()); wantsYou(mark) {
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

// titlePart is a run of the float's title: a scope's name, which a click
// opens, or what's between and after them.
type titlePart struct {
	text  string
	other bool       // opens scope
	scope FloatScope // when other
}

// title is the float's top edge: both scopes, "Global │ InOut", the open one
// in the accent with the tab showing after it, "InOut › Notes". At the top
// level and in an archived project there's only Global. With the narrow
// column, which has no names, a permanent tab's key follows. A harness with a
// side view has that and its key. The float is w cells wide.
func (f *scopeFloat) title(m *Model, w int) []titlePart {
	t, _ := f.named(m, f.on)
	tab := " › " + f.tabTitle(m)
	if program, ok := f.programTitle(m); ok {
		crumb := cleanLine(program.Crumb)
		if f.scope == GlobalFloat {
			crumb = strings.TrimPrefix(crumb, "Global › ") // the edge says it
		}
		tab = " › " + crumb
	} else if k := m.rowKey(t.Key); k != "" && f.column(m).W == floatColNarrow {
		tab += "  " + k
	}
	project := f.project
	if f.scope == GlobalFloat {
		if project = m.projectHere(); m.isArchived(project) {
			project = ""
		}
	}
	var parts []titlePart
	for _, scope := range []FloatScope{GlobalFloat, ProjectFloat} {
		name := "Global"
		if scope == ProjectFloat {
			if project == "" {
				continue
			}
			name = cleanWhole(m.projectName(project))
		}
		if len(parts) > 0 {
			parts = append(parts, titlePart{text: " │ "})
		}
		if scope != f.scope {
			// What waits there is counted beside it.
			there := &scopeFloat{scope: scope}
			if scope == ProjectFloat {
				there.project = project
			}
			n := 0
			for _, r := range there.rows(m) {
				if r.Waiting {
					n++
				}
			}
			if n > 0 {
				name += " ●" + strconv.Itoa(n)
			}
			parts = append(parts, titlePart{text: name, other: true, scope: scope})
			continue
		}
		open := scope
		parts = append(parts, titlePart{text: name, scope: open}, titlePart{text: tab})
	}
	if f.onHarness() && m.sideViewHidden(f.tab) {
		// Less the corners, the spaces by the title and the ×.
		_, mark := withSideMark(partsText(parts), cleanWhole(m.sideInfo(f.tab).Title), m.sideKey(), w-4-closeWidth)
		parts = append(parts, titlePart{text: " " + mark})
	}
	return parts
}

func partsText(parts []titlePart) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.text)
	}
	return b.String()
}

// closeWidth is the cells " × " takes at the right of the top edge.
const closeWidth = 3

// topEdge is the float's top border, w cells wide.
func (f *scopeFloat) topEdge(m *Model, w int) string {
	e := m.theme.Edge
	line := lipgloss.NewStyle().Foreground(m.theme.Focus)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	open := lipgloss.NewStyle().Foreground(m.theme.Focus).Bold(true)
	text := lipgloss.NewStyle().Foreground(m.theme.Text).Bold(true)
	room := max(w-2-closeWidth, 0)
	title := " "
	for _, p := range f.title(m, w) {
		style := text
		switch {
		case p.other || p.text == " │ ":
			style = muted
		case strings.HasPrefix(p.text, " "):
		default:
			style = open
		}
		title += style.Render(p.text)
	}
	title = ansi.Truncate(title+" ", room, "…")
	aside := ""
	if t, ok := f.programTitle(m); ok {
		aside = cleanLine(t.Aside)
	}
	if aside != "" && ansi.StringWidth(title)+ansi.StringWidth(aside)+3 <= room {
		aside = " " + aside + " "
	} else {
		aside = ""
	}
	fill := max(room-ansi.StringWidth(title)-ansi.StringWidth(aside), 0)
	return line.Render(e.TopLeft) + title + line.Render(strings.Repeat(e.Top, fill)) + muted.Render(aside) +
		" " + muted.Render("×") + " " + line.Render(e.TopRight)
}

// topPress is a press on the top edge, x cells along it: on × it closes the
// float, and on the other scope's name it opens that one.
func (f *scopeFloat) topPress(m *Model, x, w int) tea.Cmd {
	switch on, scope := f.topAt(m, x, w); on {
	case topClose:
		return m.CloseFloat()
	case topScope:
		return m.OpenScope(scope, "")
	}
	return nil
}

// What a cell of the top edge is.
const (
	topNothing = iota
	topClose   // ×
	topScope   // the other float's name
)

// topAt is what cell x of the top edge is, and the other float when it's
// that one's name.
func (f *scopeFloat) topAt(m *Model, x, w int) (on int, scope FloatScope) {
	if x >= w-1-closeWidth && x < w-1 {
		return topClose, scope
	}
	at := 2 // the corner and the space
	for _, p := range f.title(m, w) {
		n := ansi.StringWidth(p.text)
		if p.other && x >= at && x < at+n && at+n <= w-1-closeWidth {
			return topScope, p.scope
		}
		at += n
	}
	return topNothing, scope
}

func (f *scopeFloat) View(m *Model, w, h int) string {
	col, in := f.column(m), f.Inner(m)
	if f.aside(m) {
		return m.frameBox("Settings › "+m.settingsPage.called(), "", w, h, f.page(m).View(m, in.W, in.H), true)
	}
	var body []string
	switch why := f.missing(m); {
	case f.page(m) != nil:
		body = strings.Split(boxed(f.page(m).View(m, in.W, in.H), in.W, in.H), "\n")
	case why != "":
		body = m.startingBody(why+".", in.W, in.H)
	case f.tab != "" && !m.comesBack(f.tab):
		body = m.termBody(in.W, in.H)
	case f.onHarness():
		body = m.startingBody(harnessStarting, in.W, in.H)
	case f.coming == newShellTitle:
		body = m.startingBody(shellStarting, in.W, in.H)
	default:
		body = m.startingBody(spaceStarting, in.W, in.H)
	}
	line := lipgloss.NewStyle().Foreground(m.theme.Border).Render(m.theme.Edge.Left)
	gap := col.Y - in.Y
	rows := m.drawFloatRows(f.rows(m), f.on, f.top, col.W, col.H)
	for y := range body {
		row := strings.Repeat(" ", col.W)
		if i := y - gap; i >= 0 && i < len(rows) {
			row = rows[i]
		}
		body[y] = row + line + body[y]
	}
	out := m.frameBox("", "", w, h, strings.Join(body, "\n"), true)
	_, rest, _ := strings.Cut(out, "\n")
	if f.page(m) == nil {
		foot, _ := m.programDecides(f.tab, w)
		rest = m.withFoot(rest, foot, w, true)
	}
	return f.topEdge(m, w) + "\n" + rest
}

// Mouse is a press on a tab in the column, which shows it, or on + New shell,
// and otherwise the page's or the terminal's. A drag that began in the terminal
// stays its own over the column.
func (f *scopeFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	col, in := f.column(m), f.Inner(m)
	if e.Kind == MousePress {
		f.esc = false
	}
	if f.aside(m) && e.Kind == MousePress && !within(in, e.WinX, e.WinY) {
		m.settingsPage.aside = false // a press on its frame brings the settings back
		return nil
	}
	if e.Kind == MousePress && e.WinY == in.Y-1 {
		if e.Button != tea.MouseLeft {
			return nil
		}
		window, _ := m.floatAreas()
		r := f.frame(m, window)
		return f.topPress(m, e.WinX-r.X, r.W)
	}
	if f.page(m) == nil {
		window, _ := m.floatAreas()
		if cmd, ok := m.pressProgramDecides(f.tab, f.frame(m, window), e); ok {
			return cmd
		}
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
	delta := wheelstep.Lines()
	switch msg.Button {
	case tea.MouseWheelDown:
	case tea.MouseWheelUp:
		delta = -wheelstep.Lines()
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
		m.hover.x, m.hover.y = msg.X, msg.Y // a page with rooms scrolls the one it's over
		f.page(m).Wheel(m, delta)
	}
}

func (f *scopeFloat) Cursor(m *Model) (x, y int, ok bool) {
	if p := f.page(m); p != nil {
		c, has := p.(FloatCursor)
		if !has {
			return 0, 0, false
		}
		in, r := f.Inner(m), m.slotRect(f)
		x, y, ok = c.Cursor(m)
		return x + in.X - r.X, y + in.Y - r.Y, ok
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
		if f.on == settingsTab {
			return hints // it has enough of its own, and says how it closes
		}
	}
	add := func(a keys.Action, label string) {
		if k := m.rowKey(a); k != "" {
			hints = append(hints, Hint{Key: k, Label: label, Action: a})
		}
	}
	add(keys.NewTab, "new shell")
	if f.onHarness() && m.sideInfo(f.tab) != nil {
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
		add(keys.PrevTab, "previous tab")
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
