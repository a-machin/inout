package app

// This file is what changes under the pointer. Whatever a click would act on
// lights up: a row, a button, a tab, a card's border. The pointer's cell is
// all the window keeps, and what's under it is worked out as it draws, so
// rows moving under a still pointer never leave the wrong one lit. A move
// that stays on the same thing never reaches the window (Filter), so moving
// the pointer costs a drawing only when what's under it changes.

import (
	"image/color"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/theme"
)

// hoverSpot is what a click would act on, where it's drawn: frame lights its
// border only, for something as big as a card.
type hoverSpot struct {
	Rect
	frame bool
	edge  bool // the edge between two panes, which edgeLayers lights
}

// hoverer is a block, float, page or overlay with things to click. HoverAt is
// what a click at x, y would act on, the zero hoverSpot for nothing, both in
// the cells its Mouse gets.
type hoverer interface {
	HoverAt(m *Model, x, y int) hoverSpot
}

// hoverState is where the pointer is, and what it was last on.
type hoverState struct {
	on   bool // the pointer is over the window, and has moved since a key
	x, y int
	spot hoverSpot
}

// Filter drops the pointer's moves that change nothing, before they cost an
// update and a drawing. It's the program's tea.WithFilter.
// A program under the pointer that wants its moves gets them here, as passing
// one on changes nothing of the window's own.
func Filter(model tea.Model, msg tea.Msg) tea.Msg {
	if o, ok := model.(*Opening); ok {
		if o.opening() {
			return msg
		}
		model = o.window
	}
	if p, ok := model.(*Paced); ok {
		model = p.window.model()
	}
	m, ok := model.(*Model)
	move, moved := msg.(tea.MouseMotionMsg)
	if !ok || !moved || !m.freeMove(move) {
		return msg
	}
	defer m.keepAnswers()() // where the pointer is depends on them, asked here twice
	m.moveProgram(move)
	m.bayUsed(move)
	if m.hover.on && m.hoverAt(move.X, move.Y) == m.hover.spot {
		return nil
	}
	return msg
}

// freeMove reports whether move is the pointer moving with no button held,
// and not the end of a drag whose release got lost.
func (m *Model) freeMove(move tea.MouseMotionMsg) bool {
	return move.Button == tea.MouseNone && m.progPress == nil && m.shell.drag == BlockNone && (m.copy == nil || !m.copy.dragging)
}

// pointerMoved notes where the pointer is.
func (m *Model) pointerMoved(x, y int) {
	m.hover = hoverState{on: true, x: x, y: y, spot: m.hoverAt(x, y)}
}

// rowSpot is a target a row high: w cells from x.
func rowSpot(x, y, w int) hoverSpot { return hoverSpot{Rect: Rect{X: x, Y: y, W: w, H: 1}} }

// spanSpot is the target round cell x of row y: the cells from lo up to hi
// that are the same thing, as same says.
func spanSpot(x, y, lo, hi int, same func(x int) bool) hoverSpot {
	if x < lo || x >= hi || !same(x) {
		return hoverSpot{}
	}
	from, to := x, x+1
	for from > lo && same(from-1) {
		from--
	}
	for to < hi && same(to) {
		to++
	}
	return rowSpot(from, y, to-from)
}

// moved is s with its cells counted from dx, dy further back.
func (s hoverSpot) moved(dx, dy int) hoverSpot {
	if s.W == 0 {
		return hoverSpot{}
	}
	s.X, s.Y = s.X+dx, s.Y+dy
	return s
}

// hoverAt is what a click at window cell x, y would act on, in window cells.
func (m *Model) hoverAt(x, y int) hoverSpot {
	defer m.keepAnswers()()
	if m.w <= 0 || m.h <= 0 || m.link != linkUp || m.overPrefixMenu(x, y) {
		return hoverSpot{}
	}
	if _, out := m.unsplitDrop(); out {
		return hoverSpot{} // the whole column is lit
	}
	sh := m.shellLayout()
	if within(sh.Bar, x, y) {
		return m.barHover(x)
	}
	if m.outsideBox(x, y) {
		return hoverSpot{} // a click there only closes what's open
	}
	if s := m.unsplitHover(x, y); s.W > 0 {
		return s
	}
	if r, ok := m.litEdge(x, y); ok {
		return hoverSpot{Rect: r, frame: true, edge: true}
	}
	if m.popupMode() {
		return m.popupHover(x, y)
	}
	if within(sh.Top, x, y) {
		if b, ok := m.topButtonAt(x); ok {
			return rowSpot(b.x, y, b.w)
		}
		return hoverSpot{}
	}
	for i := len(m.shell.overlays) - 1; i >= 0; i-- {
		o := m.shell.overlays[i]
		if r := m.overlayRect(o); within(r, x, y) {
			return hoverOf(m, o, r, x, y)
		}
	}
	if f := m.shell.float; f != nil {
		if r := m.slotRect(f); within(r, x, y) {
			return hoverOf(m, f, r, x, y)
		}
	}
	if m.mode == modeRename {
		return hoverSpot{}
	}
	if s := m.dockHover(x, y); s.W > 0 {
		return s
	}
	switch id, ix, iy := m.BlockAt(x, y); {
	case id == BlockTerminal:
		return spanSpot(x, y, 0, m.w, func(x int) bool { return m.onSideMark(x, y) })
	case id != BlockNone:
		r, _ := m.blockRect(id)
		if !m.insideBlock(id, ix, iy) || !m.focusable(id) {
			return hoverSpot{}
		}
		return hoverOf(m, m.blockAt(id), Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, x, y)
	}
	if within(sh.Rail, x, y) && y > sh.Rail.Y && y < sh.Rail.Y+sh.Rail.H-1 {
		return rowSpot(sh.Rail.X+1, y, sh.Rail.W-2)
	}
	if w := m.footButton(); within(sh.Foot, x, y) && x > sh.Foot.X && x <= sh.Foot.X+w {
		return rowSpot(sh.Foot.X+1, y, w)
	}
	return hoverSpot{}
}

// hoverOf is what thing, drawn in r, has under window cell x, y.
func hoverOf(m *Model, thing any, r Rect, x, y int) hoverSpot {
	h, ok := thing.(hoverer)
	if !ok {
		return hoverSpot{}
	}
	s := h.HoverAt(m, x-r.X, y-r.Y).moved(r.X, r.Y)
	if !within(s.Rect, x, y) {
		return hoverSpot{} // on the border beside a row
	}
	return s
}

// barHover is the bottom bar's hint or count at window column x. A hint with
// nothing to press is no button.
func (m *Model) barHover(x int) hoverSpot {
	bar := m.shellLayout().Bar
	lead, hints, _ := m.barParts()
	at := bar.X + ansi.StringWidth(lead)
	for _, h := range hints {
		if x >= at && x < at+h.width() {
			if h.Press == "" && h.Action == "" {
				return hoverSpot{}
			}
			return rowSpot(at, bar.Y, h.width())
		}
		at += h.width() + ansi.StringWidth(hintSep)
	}
	if m.popupMode() {
		return hoverSpot{}
	}
	_, spans := m.barRow()
	for _, sp := range spans {
		if from := bar.X + sp.x; x >= from && x < from+sp.w && (sp.jump || sp.away || sp.opened || sp.leave || sp.cmd != "") {
			return rowSpot(from, bar.Y, sp.w)
		}
	}
	return hoverSpot{}
}

// popupHover is what a click at x, y picks in the pop-up that's up.
func (m *Model) popupHover(x, y int) hoverSpot {
	// A list's rows, each the width of its box: n of them show, from first.
	rows := func(box string, bx, first, n int) hoverSpot {
		w := lipgloss.Width(box)
		if box == "" || y < first || y >= first+n || x <= bx || x >= bx+w-1 {
			return hoverSpot{}
		}
		return rowSpot(bx+1, y, w-2)
	}
	dropped := func(box string, bx, by, top, n int) hoverSpot {
		return rows(box, bx, by+1, min(m.dropShown(n), n-top))
	}
	switch m.mode {
	case modeOffer:
		box := m.offerBox()
		bx, by := m.centred(box)
		return rows(box, bx, by+m.offerTop(), len(offerChoices))
	case modeTabHistory:
		box, bx, by := m.tabHistoryBox()
		return dropped(box, bx, by, m.tabHist.top, len(m.closed))
	case modeOpened:
		box, bx, by := m.openedBox()
		return dropped(box, bx, by, m.opened.list.top, len(m.opened.rows))
	case modeAgentPicker:
		box, bx, by := m.agentPickerBox()
		return dropped(box, bx, by, m.agents.list.top, len(m.agents.rows))
	case modeProjectPicker:
		box, bx, by := m.pickerBox()
		return dropped(box, bx, by, m.picker.list.top, len(m.picker.rows))
	case modePluginList:
		box, bx, by := m.pluginListBox()
		return dropped(box, bx, by, m.plist.top, len(m.visibleRows(m.plist.id)))
	case modePins:
		box, bx, by := m.pinsBox()
		n := len(m.pinRows())
		return rows(box, bx, by+1, min(m.pinsShown(n), n-m.pins.top))
	case modeCopyMenu:
		box := m.copyMenuBox()
		bx, by := m.centred(box)
		return rows(box, bx, by+1, len(m.copyRows()))
	case modePluginPopup:
		box := m.pluginPopupBox()
		bx, by := m.centred(box)
		n := len(m.pluginPop.choices)
		return rows(box, bx, by+lipgloss.Height(box)-1-n, n)
	case modeConfirm:
		box := m.confirmBox()
		bx, by := m.centred(box)
		on := m.confirmAnswerAt(box, bx, by, x, y)
		return spanSpot(x, y, 0, m.w, func(x int) bool { return on != "" && m.confirmAnswerAt(box, bx, by, x, y) == on })
	}
	return hoverSpot{}
}

// hoverLit lights the cells of what's under the pointer on the drawn canvas:
// a button or a chosen row, which has a colour of its own behind it, a step
// more than a plain row.
func (m *Model) hoverLit() {
	if !m.hover.on {
		return
	}
	s := m.hoverAt(m.hover.x, m.hover.y)
	m.hover.spot = s
	if s.edge {
		return
	}
	for y := s.Y; y < s.Y+s.H; y++ {
		for x := s.X; x < s.X+s.W; x++ {
			c := m.canvas.CellAt(x, y)
			if c == nil || c.Width == 0 {
				continue
			}
			lit := *c
			switch {
			case s.frame:
				if x > s.X && x < s.X+s.W-1 && y > s.Y && y < s.Y+s.H-1 {
					continue
				}
				switch {
				case c.Style.Fg == nil:
				case colourIs(c.Style.Fg, m.theme.Border):
					lit.Style.Fg = m.theme.Muted
				case colourIs(c.Style.Fg, m.theme.Focus): // the chosen one
					lit.Style.Fg = m.theme.Text
				}
			case c.Style.Bg == nil || colourIs(c.Style.Bg, m.theme.Bar) || colourIs(c.Style.Bg, m.theme.Background) || colourIs(c.Style.Bg, m.theme.Raised) || colourIs(c.Style.Bg, m.theme.Surface):
				lit.Style.Bg = m.theme.HoverRow
			default:
				lit.Style.Bg = m.theme.Hover
			}
			if !s.frame && lit.Style.Fg != nil {
				lit.Style.Fg = theme.Readable(lit.Style.Fg, lit.Style.Bg)
			}
			m.canvas.SetCell(x, y, &lit)
		}
	}
}

func colourIs(a, b color.Color) bool {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	return ar == br && ag == bg && ab == bb
}
