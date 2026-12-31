package pane

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Clicks and the wheel in each of the decisions tab's views (tab.go). Rows
// and columns count from the view's own top left.

// wheelRows is how far one step of the wheel scrolls an open decision or the
// dashboard. A list moves one row.
const wheelRows = 3

// click is a click on the list, the big picture or an open decision: a row
// opens and an option is picked. Anywhere else it does nothing.
func (m OverlayModel) click(x, y int) (OverlayModel, tea.Cmd) {
	if !m.have {
		return m, nil
	}
	m.marked = false
	y -= len(m.top())
	if m.panel != nil {
		return m.clickPanel(x, y)
	}
	rows := window(m.body().Lines, m.ring, m.listRoom())
	if m.board {
		rows = window(m.body().Lines, m.ring, m.boardRoom())
		if left, _ := m.boardColumns(); x >= left {
			if y == 0 && x >= left+DisplayWidth(boardSep) {
				// The counts' heading, as tab.
				m.status = ""
				to, cmd := m.key("tab")
				return to.(OverlayModel), cmd
			}
			return m, nil
		}
	}
	if y < 0 || y >= len(rows) || rows[y].Key == "" {
		return m, nil
	}
	m.status = ""
	m.ring = rows[y].Key
	to, cmd := m.key("enter")
	return to.(OverlayModel), cmd
}

// clickPanel picks the tab or option drawn at x, y of an open decision. A box
// that is open closes, as esc closes it, keeping what's in it. The buttons and
// key caps are pressed before it gets here (TabModel).
func (m OverlayModel) clickPanel(x, y int) (OverlayModel, tea.Cmd) {
	d, g, ok := m.panelDecision()
	if !ok || x >= m.panelCols() {
		return m, nil
	}
	v := *m.panel
	a := m.answerLayout(d, g, v, m.height-len(m.top()))
	pointed := y + len(m.top())
	y -= len(a.head) + a.gap + len(a.card)
	if y == 0 {
		for _, s := range a.spans {
			if x >= s.from && x < s.to && s.at < len(a.tabs) {
				m.ring = rowStop(a.tabs[s.at])
				return m.openDecision(a.tabs[s.at]), nil
			}
		}
		return m, nil
	}
	y--
	editing := isEdit(d) && v.Box == "answer"
	if y >= a.room {
		if editing && pressAt(a.keyLines, x, y-a.room) == "enter" {
			m.status = ""
			to, cmd := m.panelKey(keyPress("enter"))
			return to.(OverlayModel), cmd
		}
		return m, nil
	}
	v = scrollTo(v, v.Scroll, a.body, a.room)
	i := v.Scroll + y
	if y < 0 || i >= len(a.body) || y == a.room-1 && i < len(a.body)-1 || y == 0 && saysAbove(a.body, v.Scroll, a.room) {
		// Nothing there, or the row that says how many more there are.
		return m, nil
	}
	press := "enter"
	n := optOf(a.body[i].Name)
	switch {
	case a.body[i].TextRow > 0 && !m.asGiven(v, d).Done:
		if v.Box == "withdraw" {
			m = m.closeReason()
			v = *m.panel
		}
		m.status = ""
		return m.clickText(v, a.body[i], x), nil
	case a.body[i].Name == actsRow:
		if press = pressAt(a.body, x, i); press == "" {
			return m, nil
		}
	case n > 0 && d.Kind == "question":
	case m.asGiven(v, d).Done:
		return m, nil
	case n > 9:
		// Past the digits.
		v.Box, v.Draft = "", ""
		v = m.pick(v, n)
		if !isShort(d) && n == somethingElseNumber(d) {
			v = m.openBox(v, "answer")
		}
		m.status, m.panel = "", &v
		return m, nil
	case n > 0:
		press = strconv.Itoa(n)
	default:
		return m, nil
	}
	m.status = ""
	if v.Box == "withdraw" {
		m = m.closeReason()
	}
	v.Box, v.Draft = "", ""
	v.drag, v.dragY = isOrder(d) && n > 0, pointed
	m.panel = &v
	to, cmd := m.panelKey(keyPress(press))
	return to.(OverlayModel), cmd
}

// wheel is one step of the wheel, by -1 for up and 1 for down.
func (m OverlayModel) wheel(by int) OverlayModel {
	if !m.have {
		return m
	}
	m.marked = false
	if m.panel == nil {
		return m.move(by)
	}
	v := *m.panel
	body, h := m.panelBody(v)
	v.Follow = false
	v = scrollTo(v, v.Scroll+by*wheelRows, body, h)
	m.panel = &v
	return m
}

// dashTop is the rows over the dashboard's two sides: the title and the line
// under it.
const dashTop = 2

// side is whether column x is on the left side of the dashboard, which on a
// narrow one is the side that shows.
func (m DashModel) side(x int) bool {
	if l := m.layout(); l.narrow {
		return m.focusLeft
	}
	return x < dashLeftWidth
}

// click is a click on the dashboard: a piece of work or a decision is
// selected and its side gets the keys, a week or the fold opens or closes, a
// filter turns on or off, and a decision opens.
func (m DashModel) click(x, y int) DashModel {
	l := m.layout()
	y -= dashTop
	if !m.loaded || y < 0 || y >= l.body {
		return m
	}
	if m.side(x) {
		return m.clickLeft(y, l).settle().fit()
	}
	m.focusLeft = false
	items := m.items()
	if len(items) == 0 {
		return m
	}
	lines, boxes := FlowLines(items, l.rw)
	rows := m.flowRows(l)
	y -= len(m.head(l.rw))
	if y < 0 || y >= rows {
		return m
	}
	at := max(0, min(m.flowTop, len(lines)-rows)) + y
	for i, b := range boxes {
		if at < b.Top || at >= b.Top+b.Height {
			continue
		}
		m = m.choose(items[i])
		m.flowFree = true // it stays under the pointer
		break
	}
	return m.settle().fit()
}

// clickLeft is a click on row y of the left side.
func (m DashModel) clickLeft(y int, l dashLayout) DashModel {
	rows, room := m.leftRows(), l.leftRoom()
	if y >= room {
		// The filters: a blank row, then one each (leftLines).
		return m.key([]string{"", "a", "c", "s"}[y-room])
	}
	i := m.leftTop + y
	if i >= len(rows) || rows[i].id == "" {
		return m
	}
	r := rows[i]
	m.cursor, m.focusLeft, m.leftFree = r.id, true, true
	if strings.HasPrefix(r.id, "wk:") {
		m.opened[r.id] = !m.opened[r.id]
	} else if r.work != m.workKey {
		m = m.onto(r.work)
	}
	return m
}

// wheel is one step of the wheel over column x: what is under it scrolls,
// and the selection and the keys stay where they are.
func (m DashModel) wheel(x, by int) DashModel {
	if !m.loaded {
		return m
	}
	if m.side(x) {
		m.leftTop, m.leftFree = m.leftTop+by*wheelRows, true
	} else {
		m.flowTop, m.flowFree = m.flowTop+by*wheelRows, true
	}
	return m.fit()
}
