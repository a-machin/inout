package app

// This file is the mouse on the shell: a press focuses the block it's in
// and goes to it, motion and the release go to the block the press went
// to (so a drag can end over another block, which may take the drop), a
// click on a bottom bar hint runs it, and the wheel scrolls the block
// under it. The terminal's own clicks are copy mode's (selection.go).

import (
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// blockRect is where block id is drawn, border included, and whether it
// shows now: from the blank row under its title when it has one, so what's in
// it always starts on the second row. The terminal isn't a block here.
func (m *Model) blockRect(id BlockID) (Rect, bool) {
	r, gap, ok := m.blockPlace(id)
	return Rect{X: r.X, Y: r.Y + gap, W: r.W, H: r.H - gap}, ok
}

// blockPlace is the whole of where block id is drawn, how many blank rows
// are under its title, and whether it shows now.
func (m *Model) blockPlace(id BlockID) (r Rect, gap int, ok bool) {
	if id == BlockSide {
		r := m.mainSplit().Side
		return r, 0, r.W > 0 && r.H > 0
	}
	sh := m.shellLayout()
	for _, c := range []struct {
		r   Rect
		col column
	}{{sh.Col1, column1}, {sh.Col2, column2}} {
		if c.r.W == 0 {
			continue
		}
		rects, gap := m.columnStack(c.r, c.col)
		for i, r := range rects {
			if c.col[i] == id {
				if r.H < 3+gap {
					gap = 0
				}
				return r, gap, r.W > 0 && r.H > 0
			}
		}
	}
	return Rect{}, 0, false
}

// within reports whether window cell x, y is in r.
func within(r Rect, x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// BlockAt is the block under window cell x, y and the cell inside it: for
// a block from inside its border (so -1 on its left or top border),
// for the terminal from the top left of what its program draws, the strip's
// box under it included. The bottom bar, column 1's foot, a pane without the
// keys (paneAt) and anything else are
// BlockNone.
func (m *Model) BlockAt(x, y int) (id BlockID, ix, iy int) {
	for _, b := range []BlockID{BlockEverything, BlockProjects, BlockList, BlockSession, BlockSide} {
		if r, gap, ok := m.blockPlace(b); ok && within(r, x, y) {
			return b, x - r.X - 1, y - r.Y - gap - 1
		}
	}
	if _, box := m.dockSplit(m.dockOver()); within(m.mainSplit().Term, x, y) || within(box, x, y) && !m.sideCovers() {
		ox, oy := m.sessionOrigin()
		return BlockTerminal, x - ox, y - oy
	}
	return BlockNone, 0, 0
}

// StartDrag is the block a press went to starting to drag d, once the
// mouse has moved: on the release over another block that is a
// DropTarget, that block gets d. The release ends the drag either way.
func (m *Model) StartDrag(d Drag) {
	m.shell.dragged = &d
}

// insideBlock reports whether x, y (inside coordinates from BlockAt) is
// inside column block id's border, not on it.
func (m *Model) insideBlock(id BlockID, x, y int) bool {
	r, ok := m.blockRect(id)
	return ok && x >= 0 && y >= 0 && x < r.W-2 && y < r.H-2
}

// blockMouse is mouse event msg as column block id gets it: X/Y from
// inside the block's border, which may be outside the block while
// dragging.
func (m *Model) blockMouse(id BlockID, msg tea.MouseMsg, kind BlockMouseKind) BlockMouse {
	e := msg.Mouse()
	r, _ := m.blockRect(id)
	return BlockMouse{X: e.X - r.X - 1, Y: e.Y - r.Y - 1, WinX: e.X, WinY: e.Y, Kind: kind, Button: e.Button, Mod: e.Mod}
}

// shellPress is a press outside a pop-up at c: inside a column block it
// focuses the block and, inside its border, gives the press to it (a
// press on its border or title only focuses); in another pane it gives that
// the keys and goes on as one in the terminal; on a bottom bar hint it runs
// the hint; on the foot's help it opens help; in the terminal it focuses
// the terminal (putting away a column that had slid out) and leaves the rest to the terminal's own handling, which
// handled false says, but for its hidden side view's title, which goes to that.
func (m *Model) shellPress(c tea.MouseClickMsg) (cmd tea.Cmd, handled bool) {
	m.dock.handed = "" // they've picked where to go, so nothing they type is for what left the strip
	id, ix, iy := m.BlockAt(c.X, c.Y)
	if id == BlockNone && m.pressPane(c.X, c.Y) {
		m.Focus(BlockTerminal)
		return nil, false // nothing on its border is a button until it has the keys
	}
	switch id {
	case BlockTerminal:
		if c.Button == tea.MouseLeft && m.onSideMark(c.X, c.Y) {
			switch m.mode {
			case modeTab, modeCopy, modePrefix:
				m.leaveCopyHere()
				m.mode, m.popupShown = modeTab, false
				m.goToSide()
			}
			return nil, true
		}
		m.Focus(BlockTerminal)
		if _, box := m.dockSplit(m.dockOver()); within(box, c.X, c.Y) {
			if cmd, ok := m.pressDockDecides(c, box); ok {
				return cmd, true
			}
			m.pressDock(c) // map the click before expanding the strip
			m.dockEnter()
			return nil, true
		}
		if m.dock.in && m.copy != nil && m.copy.past != nil && within(m.progArea(), c.X, c.Y) {
			return nil, false // to select there: stepping out would redraw the session, and end rewinding
		}
		if m.dock.in {
			if m.onDockCard(c.X, c.Y) {
				return nil, true
			}
			// A press on the chat steps back out. Its program gets the press
			// before the size that follows, so it's on what A saw there. One
			// on the border or a view scrolled back does no more: at the new
			// size another cell is under it.
			live := within(m.progArea(), c.X, c.Y) && !m.offLive()
			took := m.pressProgram(c)
			m.dockLeave()
			return nil, took || !live
		}
		return nil, false
	case BlockNone:
		if cmd, ok := m.railPress(c); ok {
			return cmd, true
		}
		return m.bottomPress(c), true
	}
	switch m.mode {
	case modeTab, modeCopy, modePrefix:
	default:
		return nil, true // a rename waits for its keys
	}
	pressed := m.rowPressed(id, ix, iy)
	if id == BlockEverything {
		m.closeSearch(true) // Everything can't take focus under it
	}
	blk := m.blockAt(id)
	if !m.focusable(id) {
		return nil, true
	}
	// A press in a block is A's own input there: copy mode and the
	// prefix end, as a click on a tab always did. One in the side view leaves
	// the session beside it scrolled back, as its keys do.
	if id == BlockSide {
		m.leaveCopyHere()
	} else {
		m.leaveCopy()
	}
	m.mode, m.popupShown = modeTab, false
	m.shell.pressFrom = m.shell.focus
	m.Focus(id)
	if !m.insideBlock(id, ix, iy) {
		return nil, true
	}
	m.shell.drag = id
	e := m.blockMouse(id, c, MousePress)
	if b, ok := blk.(rowKeeper); ok {
		// The row that was under the pointer, wherever it is now.
		e.Y = -1
		if y, ok := b.RowAt(m, pressed, ix); ok && pressed != "" {
			e.Y = y
		}
	}
	return blk.Mouse(m, e), true
}

// rowKeeper is a block whose rows can move when it takes the focus: another
// block shrinks as it loses it, or there's room for a blank row again. A press
// is for the row that was drawn there.
type rowKeeper interface {
	// RowKey names the row at x, y inside the border, "" for one that does
	// nothing.
	RowKey(m *Model, x, y int) string
	// RowAt is where the row of that name is now.
	RowAt(m *Model, key string, x int) (y int, ok bool)
}

func (m *Model) rowPressed(id BlockID, x, y int) string {
	if b, ok := m.blockAt(id).(rowKeeper); ok && m.insideBlock(id, x, y) {
		return b.RowKey(m, x, y)
	}
	return ""
}

// The rows of the blocks in the columns, for a press.

func (b *everythingBlock) RowKey(m *Model, _, y int) string {
	if rows := b.rows(m); y >= 0 && y < len(rows) {
		return rows[y].key()
	}
	return ""
}

func (b *everythingBlock) RowAt(m *Model, key string, _ int) (int, bool) {
	y := slices.IndexFunc(b.rows(m), func(r evRow) bool { return r.key() == key })
	return y, y >= 0
}

func (b *projectsBlock) RowKey(m *Model, _, y int) string {
	rows := m.col1Shown()
	if b.arrowAt(m, rows, y) != 0 {
		return "arrow " + strconv.Itoa(b.arrowAt(m, rows, y))
	}
	if i := b.rowAt(m, rows, y); i >= 0 {
		return rows[i].key()
	}
	return ""
}

func (b *projectsBlock) RowAt(m *Model, key string, _ int) (int, bool) {
	rows := m.col1Shown()
	r, _ := m.blockRect(BlockProjects)
	for y := range max(r.H-2, 0) {
		if way := b.arrowAt(m, rows, y); way != 0 && key == "arrow "+strconv.Itoa(way) {
			return y, true
		}
		if i := b.rowAt(m, rows, y); i >= 0 && rows[i].key() == key {
			return y, true
		}
	}
	return 0, false
}

func (r listRow) pressKey() string {
	if r.Kind == lrText && r.Bold {
		return "name"
	}
	if r.Server != "" {
		return "server " + strconv.FormatBool(r.Selectable) + " " + r.Server // what it's doing may change under a press
	}
	if r.Opens != "" { // from an InOut server that gives it no key
		return "opens " + strconv.FormatBool(r.Dim) + " " + r.Opens
	}
	if r.button() {
		return "button " + strconv.Itoa(int(r.Kind))
	}
	if !r.Selectable {
		return ""
	}
	if fixedRow(r.Kind) != "" && r.Group == "" {
		return strconv.Itoa(int(r.Kind)) // its tab may open, and what it says change, under a press
	}
	if r.Tab != "" {
		return strconv.Itoa(int(r.Kind)) + " " + r.Tab
	}
	return strconv.Itoa(int(r.Kind)) + " " + r.Group + " " + r.Left
}

func (b *listBlock) RowKey(m *Model, _, y int) string {
	if rows, i := b.rows(m), b.top+y; y >= 0 && i < len(rows) {
		return rows[i].pressKey()
	}
	return ""
}

func (b *listBlock) RowAt(m *Model, key string, _ int) (int, bool) {
	i := slices.IndexFunc(b.rows(m), func(r listRow) bool { return r.pressKey() == key })
	return i - b.top, i >= 0
}

// The Session block's lines are named by what a click on them does.
func (b *sessionBlock) RowKey(m *Model, x, y int) string {
	r, _ := m.blockRect(BlockSession)
	if lines := b.lines(m, r.W-4, r.H-2); y >= 0 && y < len(lines) {
		if act := lines[y].actAt(x - 1); act != actNone {
			return strconv.Itoa(int(act))
		}
	}
	return ""
}

func (b *sessionBlock) RowAt(m *Model, key string, x int) (int, bool) {
	r, _ := m.blockRect(BlockSession)
	y := slices.IndexFunc(b.lines(m, r.W-4, r.H-2), func(l styledLine) bool { return strconv.Itoa(int(l.actAt(x-1))) == key })
	return y, y >= 0
}

// unpress gives the keys back to the block that had them before the press,
// for a click that opens a float or a plugin's window: closing that puts
// them back where they were.
func (m *Model) unpress() {
	if m.shell.pressFrom != BlockNone {
		m.Focus(m.shell.pressFrom)
	}
}

// bottomPress is a left press on the bottom bar or column 1's foot: a hint
// runs, a plugin badge runs its command, and the foot's ^⇧? help opens help. Focus stays where it is.
func (m *Model) bottomPress(c tea.MouseClickMsg) tea.Cmd {
	if c.Button != tea.MouseLeft {
		return nil
	}
	sh := m.shellLayout()
	if within(sh.Bar, c.X, c.Y) {
		return m.barPress(c.X)
	}
	if within(sh.Foot, c.X, c.Y) && m.mode == modeTab {
		if x := c.X - sh.Foot.X; x >= 1 && x < 1+m.footButton() {
			return m.do(keys.Help)
		}
	}
	return nil
}

// footButton is how wide the foot's button is, from its second cell: it
// reads " ^⇧? help", and the key and the word are the button.
func (m *Model) footButton() int {
	return ansi.StringWidth(shortKey(m.keymap.KeyFor(keys.Help)) + " help")
}

// dragTo gives motion or a release to the block the press went to, X/Y
// from inside it (wherever the mouse is now). A release ends the press,
// and when the block started a drag (StartDrag) and the mouse is over
// another block that takes drops, that block gets it. A press that was kept is
// heldTo's (panedrop.go).
func (m *Model) dragTo(msg tea.MouseMsg) tea.Cmd {
	if m.shell.list.held != nil {
		return m.heldTo(msg)
	}
	id := m.shell.drag
	kind := MouseMotion
	_, released := msg.(tea.MouseReleaseMsg)
	if released {
		kind = MouseRelease
	}
	var cmds []tea.Cmd
	if blk := m.blockAt(id); blk != nil {
		cmds = append(cmds, blk.Mouse(m, m.blockMouse(id, msg, kind)))
	}
	if !released {
		at := msg.Mouse()
		m.shell.dragX, m.shell.dragY = at.X, at.Y
		return tea.Batch(cmds...)
	}
	d := m.shell.dragged
	m.shell.drag, m.shell.dragged = BlockNone, nil
	if d == nil {
		return tea.Batch(cmds...)
	}
	e := msg.Mouse()
	if to, ix, iy := m.BlockAt(e.X, e.Y); to != id {
		if t, ok := m.blockAt(to).(DropTarget); ok {
			cmds = append(cmds, t.Drop(m, *d, ix, iy))
		}
	}
	return tea.Batch(cmds...)
}

// blockWheel is a wheel notch msg over a block: the block scrolls
// as far as the setting says, focus staying where it is. It reports whether the wheel
// was anywhere but the terminal, or the session that would get it is covered.
func (m *Model) blockWheel(msg tea.MouseWheelMsg) bool {
	if m.dockWheel(msg) {
		return true
	}
	id, _, _ := m.BlockAt(msg.X, msg.Y)
	if tab := m.paneAt(msg.X, msg.Y); id == BlockNone && tab != "" && m.shell.float == nil {
		if m.copy != nil && m.copy.dragging {
			return false // the pane the drag started in
		}
		m.paneWheel(tab, msg)
		return true
	}
	blk := m.blockAt(id)
	if blk == nil {
		return id != BlockTerminal || m.sideCovers()
	}
	switch msg.Button {
	case tea.MouseWheelDown:
		blk.Wheel(m, wheelstep.Lines())
	case tea.MouseWheelUp:
		blk.Wheel(m, -wheelstep.Lines())
	}
	return true
}
