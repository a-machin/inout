package app

// This file is what each block, float and page has under the pointer: the
// other half of its Mouse, which acts on the same rows.

import "github.com/charmbracelet/x/ansi"

func (b *everythingBlock) HoverAt(m *Model, _, y int) hoverSpot {
	r, _ := m.blockRect(BlockEverything)
	if rows := b.rows(m); y < 0 || y >= len(rows) || rows[y].kind == evNothing {
		return hoverSpot{}
	}
	return rowSpot(0, y, r.W-2)
}

// HoverAt is the row, or on a repo's heading its arrow or the rest, as they do
// different things.
func (b *projectsBlock) HoverAt(m *Model, x, y int) hoverSpot {
	r, _ := m.blockRect(BlockProjects)
	rows := m.col1Shown()
	if b.edit != nil {
		return hoverSpot{}
	}
	if b.arrowAt(m, rows, y) == 0 {
		i := b.rowAt(m, rows, y)
		if i < 0 {
			return hoverSpot{}
		}
		if !m.col1Strip() {
			folds := rows[i].folds(x)
			return spanSpot(x, y, 0, r.W-2, func(x int) bool { return rows[i].folds(x) == folds })
		}
	}
	return rowSpot(0, y, r.W-2)
}

// HoverAt is the row, or +new on a heading and a session's decision, which
// do something else.
func (b *listBlock) HoverAt(m *Model, x, y int) hoverSpot {
	r, _ := m.blockRect(BlockList)
	rows := b.rows(m)
	i := b.top + y
	if y >= 0 && i < len(rows) && rows[i].button() && !b.renaming(m) {
		return m.buttonLine(rows[i]).hoverAt(x, y, 1)
	}
	if y < 0 || i >= len(rows) || !rows[i].Selectable && !rows[i].name(m) && rows[i].Server == "" || b.renaming(m) {
		return hoverSpot{}
	}
	w := r.W - 2
	isNew := func(x int) bool { return b.newAt(m, rows[i], len(rows), x) }
	decision := func(x int) bool { return rows[i].Kind == lrSession && b.decisionAt(m, rows[i], len(rows), x) }
	mark := func(x int) bool { return b.serverMark(m, rows, i, x) != "" }
	switch {
	case mark(x):
		is := b.serverMark(m, rows, i, x)
		return spanSpot(x, y, 0, w, func(x int) bool { return b.serverMark(m, rows, i, x) == is })
	case isNew(x):
		return spanSpot(x, y, 0, w, isNew)
	case decision(x):
		return spanSpot(x, y, 0, w, decision)
	}
	return rowSpot(0, y, w)
}

func (b *sessionBlock) HoverAt(m *Model, x, y int) hoverSpot {
	r, _ := m.blockRect(BlockSession)
	lines := b.lines(m, r.W-4, r.H-2)
	if y < 0 || y >= len(lines) {
		return hoverSpot{}
	}
	if lines[y].actAt(x-1) == actDecisions && m.Selection().Tab != b.tab {
		return hoverSpot{}
	}
	return lines[y].hoverAt(x, y, 1)
}

// hoverAt is the part of the line at cell x that does something, the line
// drawn from cell left of row y.
func (l styledLine) hoverAt(x, y, left int) hoverSpot {
	act := l.actAt(x - left)
	if act == actNone || act == actBorder {
		return hoverSpot{}
	}
	return spanSpot(x, y, left, left+ansi.StringWidth(l.text()), func(x int) bool { return l.actAt(x-left) == act })
}

func (b *findBlock) HoverAt(m *Model, _, y int) hoverSpot {
	r, _ := m.blockRect(BlockProjects)
	lines := b.lines(b.h)
	if i := b.top + y - 1; y < 1 || y > b.h || i >= len(lines) || lines[i].hit < 0 {
		return hoverSpot{}
	}
	return rowSpot(0, y, r.W-2)
}

func (f *scopeFloat) HoverAt(m *Model, x, y int) hoverSpot {
	r, col, in := m.slotRect(f), f.column(m), f.Inner(m)
	wx, wy := x+r.X, y+r.Y
	switch {
	case wy == in.Y-1:
		on, _ := f.topAt(m, x, r.W)
		return spanSpot(x, y, 0, r.W, func(x int) bool {
			at, _ := f.topAt(m, x, r.W)
			return on != topNothing && at == on
		})
	case within(col, wx, wy):
		if _, ok := floatRowAt(f.rows(m), f.top, wy-col.Y, col.H); ok {
			return rowSpot(col.X-r.X, y, col.W)
		}
	case within(in, wx, wy) && f.page(m) != nil:
		return hoverOf(m, f.page(m), Rect{X: in.X - r.X, Y: in.Y - r.Y, W: in.W, H: in.H}, x, y)
	case f.page(m) == nil:
		return m.programHover(f.tab, x, y, r.W, r.H)
	}
	return hoverSpot{}
}

func (notesPage) HoverAt(m *Model, _, y int) hoverSpot {
	lines, h := m.notesLines(), m.notesHeight()
	i := y + notesTop(m.notes.scroll, len(lines), h)
	if y < 0 || y >= h || i >= len(lines) || lines[i].Heading != "" {
		return hoverSpot{}
	}
	return rowSpot(0, y, m.openScope().Inner(m).W)
}

func (p *overviewPage) HoverAt(m *Model, x, y int) hoverSpot {
	if y == 0 {
		return m.pageCloseHover(p, x, y)
	}
	if y == 1 {
		for _, s := range p.filterSpans(m) {
			if x-1 >= s.from && x-1 < s.to {
				return rowSpot(s.from+1, y, s.to-s.from)
			}
		}
		return hoverSpot{}
	}
	if y == 2 && p.finishedLine(m) != "" {
		return rowSpot(1, y, m.slotRect(p).W-2)
	}
	i, ok := p.cardAt(m, x, y)
	if !ok {
		return p.pickHover(m, x, y)
	}
	if p.onPeek(m, i, x, y) {
		return hoverSpot{Rect: p.peekRect(m, i)}
	}
	return hoverSpot{Rect: p.cardRect(m, i), frame: true}
}

func (p *catchupPage) HoverAt(m *Model, x, y int) hoverSpot {
	if y == 0 {
		return m.pageCloseHover(p, x, y)
	}
	if y == catchupTop {
		return rowSpot(1, y, m.slotRect(p).W-2)
	}
	i := p.rowAt(m, y)
	if i < 0 {
		return hoverSpot{}
	}
	s := rowSpot(1, y, m.slotRect(p).W-2)
	if rows := p.lines(m); rows[i].second {
		s.Y, s.H = y-1, 2
	} else if i+1 < len(rows) && rows[i+1].second {
		s.H = 2
	}
	return s
}

func (f *changesFloat) HoverAt(m *Model, _, y int) hoverSpot {
	w, page := f.size(m)
	lines := f.list(m, w)
	i := f.top + y - 2
	if f.busy() || y != 1 && (y < 2 || y-2 >= page || i < 0 || i >= len(lines) || !lines[i].head) {
		return hoverSpot{}
	}
	return rowSpot(1, y, m.slotRect(f).W-2)
}

func (f *activityFloat) HoverAt(m *Model, x, y int) hoverSpot {
	r := m.slotRect(f)
	if f.tracked(r.H) && y == r.H-2 {
		to := f.trackAt(x, r.W)
		return spanSpot(x, y, 0, r.W, func(x int) bool { return to >= 0 && f.trackAt(x, r.W) == to })
	}
	if f.detail || f.busy || y < 1 || y >= r.H-1 || y > 1 && f.top+y-2 >= len(f.matches) {
		return hoverSpot{}
	}
	return rowSpot(1, y, r.W-2)
}

func (f *recordFloat) HoverAt(m *Model, x, y int) hoverSpot {
	in, page := f.size(m)
	rows := f.rows(m, in)
	i := f.scroll + y - 1
	if y < 1 || y-1 >= page || i >= len(rows) {
		return hoverSpot{}
	}
	if rows[i].link > 0 {
		return rowSpot(1, y, m.slotRect(f).W-2)
	}
	return rows[i].line.hoverAt(x, y, 2)
}

func (paletteFloat) HoverAt(m *Model, x, y int) hoverSpot {
	r := m.slotRect(paletteFloat{})
	px, py, pw, _ := m.paletteRect()
	wx, row := x+r.X, y+r.Y-py-headedBoxTop
	lines := m.paletteList(m.paletteResults())
	at := m.palette.top + row
	if wx <= px || wx >= px+pw-1 || row < 0 || row >= m.paletteRows() || at >= len(lines) || lines[at].item < 0 {
		return hoverSpot{}
	}
	return rowSpot(px+1-r.X, y, pw-2)
}

func (p *movePicker) HoverAt(m *Model, _, y int) hoverSpot {
	r := m.slotRect(p)
	list, hasNew := split(p.rows(m))
	at := y - p.listTop(m)
	i := p.top + at
	onList := at >= 0 && at < p.room(m, r.H) && i < len(list) && list[i].picks()
	if p.naming || !onList && !(hasNew && y == r.H-2) {
		return hoverSpot{}
	}
	return rowSpot(1, y, r.W-2)
}

func (toastOverlay) HoverAt(m *Model, _, _ int) hoverSpot {
	r := m.overlayRect(toastOverlay{})
	return hoverSpot{Rect: Rect{W: r.W, H: r.H}, frame: true}
}
