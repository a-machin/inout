package boardview

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/board"
)

// doubleClick is how soon the second press on a heading must come to fold it.
const doubleClick = 400 * time.Millisecond

// wheelLines is how many card-lines the wheel scrolls a column by.
const wheelLines = 3

// layout is where the last View drew things, which the mouse is read
// against.
type layout struct {
	colX, colW int // column i starts at x = i*(colW+1)
	bodyTop    int // the first line of cards
	bodyEnd    int // the line after the last line of cards
	cards      [3][]drawn
	lanes      []drawnLane // those shown, top to bottom; none with only one
	lanesEnd   int         // the line after the last lane
}

// drawnLane is a lane and the line its heading is on, which is off the board
// for one scrolled out of it.
type drawnLane struct {
	project  string
	archived bool
	y        int
}

// laneOf is the lane line y is in, if there are lanes.
func (l layout) laneOf(y int) (drawnLane, bool) {
	var in drawnLane
	ok := false
	for _, x := range l.lanes {
		if x.y <= y {
			in, ok = x, true
		}
	}
	return in, ok
}

// drawn is a card as drawn: its row in its column, and its lines y0 to y1.
type drawn struct {
	id     string
	row    int
	y0, y1 int
}

// colAt is the column x is over, or -1 between and beside them.
func (m *Model) colAt(x int) int {
	l := m.lay
	if l.colW < 1 || x < 0 {
		return -1
	}
	i, off := x/(l.colW+1), x%(l.colW+1)
	if i > 2 || off >= l.colW {
		return -1
	}
	return i
}

// cardAt is the column the point is over and the card it is on, or "" for
// the empty space of the column. The column is -1 off the columns.
func (m *Model) cardAt(x, y int) (column int, id string) {
	column = m.colAt(x)
	if column < 0 || y < m.lay.bodyTop || y >= m.lay.bodyEnd {
		return -1, ""
	}
	for _, c := range m.lay.cards[column] {
		if y >= c.y0 && y < c.y1 {
			return column, c.id
		}
	}
	return column, ""
}

// rowOf is the row of the card or heading called id in column col, or -1.
func (m *Model) rowOf(col int, id string) int {
	for i, c := range m.cols[col] {
		if c.ref == id {
			return i
		}
	}
	return -1
}

// mouse does what a mouse message does. The wheel works whatever is up;
// presses and drags wait while a box, a question or a call is up. A press on a
// card let go of where it was opens it, and elsewhere moves it.
func (m *Model) mouse(msg tea.Msg) tea.Cmd {
	switch {
	case m.edit != nil:
		if !m.discard && !m.busy {
			m.editMouse(msg)
		}
		return nil
	case m.reading != "":
		return m.pageMouse(msg)
	}
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		m.wheel(msg.Mouse())
		return nil
	case tea.MouseClickMsg:
		m.drag, m.dragLane = -1, ""
		m.pressID = ""
		if msg.Button != tea.MouseLeft || m.box != nil || m.asking() || m.busy {
			return nil
		}
		return m.press(msg.X, msg.Y)
	case tea.MouseMotionMsg:
		if m.pressID == "" || msg.Button != tea.MouseLeft || m.box != nil || m.asking() || m.busy {
			return nil
		}
		m.drag, m.dragLane = -1, ""
		if col, lane, ok := m.dropAt(msg.X, msg.Y); ok {
			m.drag, m.dragLane = col, lane
		}
	case tea.MouseReleaseMsg:
		id := m.pressID
		col, lane, ok := m.dropAt(msg.X, msg.Y)
		m.pressID, m.drag, m.dragLane = "", -1, ""
		if id == "" || m.box != nil || m.asking() || m.busy {
			return nil
		}
		if msg.X == m.pressX && msg.Y == m.pressY {
			if c, found := m.entry(id); found {
				m.openCard(c)
			}
			return nil
		}
		if !ok {
			return nil
		}
		to := boardColumn(col)
		if lane != "" {
			return m.moveTo(id, lane, to)
		}
		return m.change(id, &to, nil)
	}
	return nil
}

// dropAt is where the card held goes when it is let go of at x, y: the
// column, and the project when that is another. It isn't ok where it would
// stay as it is. An archived project takes none.
func (m *Model) dropAt(x, y int) (col int, project string, ok bool) {
	col = m.colAt(x)
	if col < 0 || y >= m.lay.bodyEnd {
		return -1, "", false
	}
	if l, in := m.lay.laneOf(y); in && y >= m.lay.bodyTop && y < m.lay.lanesEnd && l.project != m.pressLane {
		return col, l.project, !l.archived
	}
	return col, "", col != m.pressCol
}

// pressHead is a left press on project's heading: it is selected, and folded
// or unfolded by a press on its arrow or a quick second one.
func (m *Model) pressHead(project string, x int) tea.Cmd {
	m.status, m.pendingG = "", false
	id := board.Ref(project, "")
	if m.row = m.rowOf(m.col, id); m.row < 0 {
		m.clamp()
		return nil
	}
	m.followed = m.cursorAt()
	now := m.now()
	double := m.lastID == id && now.Sub(m.lastAt) <= doubleClick
	m.lastID, m.lastAt = id, now
	if double || x < 2 {
		m.lastID = ""
		return m.fold(m.laneAt())
	}
	return nil
}

// press is a left press at x, y: a card is selected, the empty space of a column selects the column, or
// with lanes the last card the lane has there.
func (m *Model) press(x, y int) tea.Cmd {
	in, lanes := m.lay.laneOf(y)
	if lanes && in.y == y && y >= m.lay.bodyTop && y < m.lay.bodyEnd {
		return m.pressHead(in.project, x)
	}
	col, id := m.cardAt(x, y)
	if col < 0 {
		return nil
	}
	m.status = ""
	m.pendingG = false
	m.col = col
	if id == "" {
		m.row = max(len(m.cols[col])-1, 0)
		if head := m.rowOf(col, board.Ref(in.project, "")); lanes && head >= 0 {
			_, cards := m.inLane(col, m.cols[col][head].lane)
			m.row = head + cards
		}
		m.lastID = ""
		return nil
	}
	m.row = m.rowOf(col, id)
	m.pressID, m.pressCol, m.pressLane = id, col, in.project
	m.pressX, m.pressY = x, y
	m.lastID = ""
	// A press doesn't scroll to its card, so letting go is still on it.
	m.followed = m.cursorAt()
	return nil
}

// wheel scrolls the column under the pointer (all of them with lanes), leaving the cursor where it
// is.
func (m *Model) wheel(ms tea.Mouse) {
	col := m.colAt(ms.X)
	if col < 0 {
		return
	}
	by := wheelLines
	switch ms.Button {
	case tea.MouseWheelUp:
		by = -by
	case tea.MouseWheelDown:
	default:
		return
	}
	m.scrollTo(col, max(min(m.top[col]+by, m.laidOut(col).height-m.bodyRows()), 0))
}

// point lights the card or heading under the pointer, and reports whether
// that is another than before. Nothing is while something is up that takes the
// clicks.
func (m *Model) point(x, y int) bool {
	if m.edit != nil {
		return false
	}
	if m.reading != "" {
		return m.pointPage(x, y)
	}
	on := ""
	if !m.typing() && !m.asking() && y >= m.lay.bodyTop && y < m.lay.bodyEnd && x < m.w {
		if in, lanes := m.lay.laneOf(y); lanes && in.y == y {
			on = board.Ref(in.project, "")
		} else {
			_, on = m.cardAt(x, y)
		}
	}
	if on == m.hover {
		return false
	}
	m.hover = on
	return true
}
