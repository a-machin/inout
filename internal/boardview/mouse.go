package boardview

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// doubleClick is how soon the second press on a card must come to edit it.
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

// rowOf is the row of card id in column col, or -1.
func (m *Model) rowOf(col int, id string) int {
	for i, c := range m.cols[col] {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// mouse does what a mouse message does. The wheel works whatever is up;
// presses and drags wait while a box, the delete question or a call is up.
func (m *Model) mouse(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		m.wheel(msg.Mouse())
		return nil
	case tea.MouseClickMsg:
		m.drag = -1
		m.pressID = ""
		if msg.Button != tea.MouseLeft || m.box != nil || m.confirm != "" || m.busy {
			return nil
		}
		return m.press(msg.X, msg.Y)
	case tea.MouseMotionMsg:
		if m.pressID == "" || msg.Button != tea.MouseLeft || m.box != nil || m.confirm != "" || m.busy {
			return nil
		}
		m.drag = -1
		if col := m.colAt(msg.X); col >= 0 && msg.Y < m.lay.bodyEnd && col != m.pressCol {
			m.drag = col
		}
	case tea.MouseReleaseMsg:
		id, from := m.pressID, m.pressCol
		m.pressID, m.drag = "", -1
		if id == "" || m.box != nil || m.confirm != "" || m.busy {
			return nil
		}
		col := m.colAt(msg.X)
		if col < 0 || col == from || msg.Y >= m.lay.bodyEnd {
			return nil
		}
		to := boardColumn(col)
		return m.change(id, &to, nil, nil, nil)
	}
	return nil
}

// press is a left press at x, y: a card is selected (and a quick second
// press on it edits it), the empty space of a column selects the column.
func (m *Model) press(x, y int) tea.Cmd {
	col, id := m.cardAt(x, y)
	if col < 0 {
		return nil
	}
	m.status = ""
	m.pendingG = false
	m.col = col
	if id == "" {
		m.row = max(len(m.cols[col])-1, 0)
		m.lastID = ""
		return nil
	}
	m.row = m.rowOf(col, id)
	m.pressID, m.pressCol = id, col
	now := m.now()
	double := m.lastID == id && now.Sub(m.lastAt) <= doubleClick
	m.lastID, m.lastAt = id, now
	if double {
		m.lastID = ""
		m.pressID = ""
		return m.key(tea.KeyPressMsg{Code: 'e', Text: "e"})
	}
	// A plain click doesn't scroll to its card, so a second click at the
	// same place is still on the same card.
	m.followed = m.cursorAt()
	return nil
}

// wheel scrolls the column under the pointer, leaving the cursor where it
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
	m.top[col] = max(min(m.top[col]+by, m.laidOut(col).height()-m.bodyRows()), 0)
}
