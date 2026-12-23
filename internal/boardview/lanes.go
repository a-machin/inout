package boardview

import (
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/board"
)

// This file is the board's lanes, one for each project of the repo. Each
// column is one list down the board: a lane's heading, then the lane's cards
// in that column, then the next lane's. The headings are in all three, on the
// same line, and drawn once across them. With one lane there are none.

// doneLeast is how many done cards a lane shows at least, unless A asks for
// all of them.
const doneLeast = 3

// keepOrder is how long A must have done nothing for the lanes to change
// places.
const keepOrder = time.Minute

// entry is what the cursor can be on: a card, or a lane's heading.
type entry struct {
	board.Card
	ref  string // the card's project and id, "one/b1", or "one/" for a heading, however many lanes there are
	lane int    // its place in Model.lanes
	head bool
}

// lane is a project's lane.
type lane struct {
	board.Lane
	cards  [3][]entry // its cards by column
	n      [3]int     // how many of them match the search
	hidden int        // how many done cards are left out (see doneLeast)
	shown  bool       // a search leaves out a lane with no match
	y      int        // the line its heading is on, from the top of the board
}

func (l *lane) matches() int { return l.n[0] + l.n[1] + l.n[2] }

// multi reports whether there is more than one lane, so they have headings.
func (m *Model) multi() bool { return len(m.lanes) > 1 }

// refOf is the ref of card id of project, "" being one there's no name for.
func refOf(project, id string) string {
	if project == "" {
		return id
	}
	return board.Ref(project, id)
}

// say is how A is told of card ref: with one lane there is nothing to tell
// its id from.
func (m *Model) say(ref string) string {
	if _, id := board.SplitRef(ref); !m.multi() {
		return id
	}
	return ref
}

// setLanes puts what a read gave in the lanes, in the order given, or the one
// they have while A is at work on them: one whose card A has just changed
// would move away from under the cursor.
func (m *Model) setLanes(from []board.Lane) {
	from = slices.Clone(from)
	if len(m.lanes) > 0 && m.now().Sub(m.touched) < keepOrder {
		place := map[string]int{}
		for i, l := range m.lanes {
			place[l.Project] = i
		}
		slices.SortStableFunc(from, func(a, b board.Lane) int {
			i, aWas := place[a.Project]
			j, bWas := place[b.Project]
			switch {
			case a.Archived != b.Archived: // one just asked for, or come back
				if a.Archived {
					return 1
				}
				return -1
			case aWas && bWas:
				return i - j
			case aWas:
				return -1
			case bWas:
				return 1
			}
			return 0
		})
	}
	m.lanes = make([]lane, len(from))
	m.idW = 0
	for i, l := range from {
		m.lanes[i].Lane = l
		for _, c := range l.Cards {
			col := slices.Index(board.Columns, c.Column)
			if col < 0 {
				continue
			}
			m.lanes[i].cards[col] = append(m.lanes[i].cards[col], entry{Card: c, ref: refOf(l.Project, c.ID), lane: i})
			m.idW = max(m.idW, ansi.StringWidth(clean(c.ID)))
		}
	}
}

// held reports whether the lanes aren't in the order the last read gave them.
func (m *Model) held() bool {
	return !slices.EqualFunc(m.lanes, m.got.Lanes, func(a lane, b board.Lane) bool { return a.Project == b.Project })
}

// listed is what each column lists: the lanes' headings and the cards that
// match the search, but for a folded lane's and the older done ones. A search
// looks in those too.
func (m *Model) listed() (cols [3][]entry) {
	for i := range m.lanes {
		l := &m.lanes[i]
		l.hidden = 0
		var in [3][]entry
		for col := range l.cards {
			for _, e := range l.cards[col] {
				if board.Matches(e.Card, m.filter) {
					in[col] = append(in[col], e)
				}
			}
			l.n[col] = len(in[col])
		}
		l.shown = !m.multi() || m.filter == "" || l.matches() > 0
		if !l.shown {
			continue
		}
		if m.multi() {
			head := entry{ref: board.Ref(l.Project, ""), lane: i, head: true}
			for col := range cols {
				cols[col] = append(cols[col], head)
			}
			if l.Folded && m.filter == "" {
				continue
			}
			if most := doneShown(l); m.filter == "" && !m.allDone[l.Project] && l.n[2] > most {
				l.hidden = l.n[2] - most
				in[2] = in[2][:most]
			}
		}
		for col := range cols {
			cols[col] = append(cols[col], in[col]...)
		}
	}
	return cols
}

// doneShown is how many done cards l shows unless A asks for them all: as
// many as its other columns have, so they don't make it taller.
func doneShown(l *lane) int { return max(doneLeast, l.n[0], l.n[1]) }

// laneAt is the lane the cursor is in, or with nothing under it the one the
// board was opened from; nil before the first read.
func (m *Model) laneAt() *lane {
	if e, ok := m.at(); ok {
		return &m.lanes[e.lane]
	}
	for i := range m.lanes {
		if m.lanes[i].Project == m.from {
			return &m.lanes[i]
		}
	}
	if len(m.lanes) > 0 {
		return &m.lanes[0]
	}
	return nil
}

// inLane is the row of lane i's heading in column col, and how many cards
// come under it.
func (m *Model) inLane(col, i int) (head, cards int) {
	head = slices.IndexFunc(m.cols[col], func(e entry) bool { return e.head && e.lane == i })
	for r := head + 1; r < len(m.cols[col]) && !m.cols[col][r].head; r++ {
		cards++
	}
	return head, cards
}

// goToLane puts the cursor on project's first card, in the column it is in or
// else the first with one, or on its heading, which goes to the top of the
// board.
func (m *Model) goToLane(project string) {
	i := slices.IndexFunc(m.lanes, func(l lane) bool { return l.Project == project && l.shown })
	if i < 0 || !m.multi() {
		return
	}
	row, _ := m.inLane(m.col, i)
	for _, col := range []int{m.col, 0, 1, 2} {
		if head, cards := m.inLane(col, i); cards > 0 {
			m.col, row = col, head+1
			break
		}
	}
	m.row = row
	m.laidOut(0) // so the lane knows its line
	m.scrollTo(m.col, m.lanes[i].y)
}

// scrollTo has column col start at line top. Lanes run across the columns, so
// with those all three do.
func (m *Model) scrollTo(col, top int) {
	if !m.multi() {
		m.top[col] = top
		return
	}
	m.top = [3]int{top, top, top}
}

// fold folds or unfolds l and leaves the cursor on its heading. One with no
// cards isn't folded: a card added later would be out of sight.
func (m *Model) fold(l *lane) tea.Cmd {
	if l == nil || !m.multi() || m.filter != "" || l.matches() == 0 && !l.Folded {
		return nil
	}
	project, folded := l.Project, !l.Folded
	return m.call("", func() (string, error) { return board.Ref(project, ""), m.srv.Fold(project, folded) })
}

// picker is the list of projects a card can be moved to.
type picker struct {
	ref string // the card
	to  []board.Lane
	at  int
}

// targets is the lanes a card of l can go to.
func (m *Model) targets(l int) []board.Lane {
	var to []board.Lane
	for i := range m.lanes {
		if i != l && !m.lanes[i].Archived {
			to = append(to, m.lanes[i].Lane)
		}
	}
	return to
}

// pickKey works the list of projects: a number moves the card there at once.
func (m *Model) pickKey(k string) tea.Cmd {
	p := m.pick
	switch k {
	case "j", "down":
		p.at = min(p.at+1, len(p.to)-1)
	case "k", "up":
		p.at = max(p.at-1, 0)
	case "esc":
		m.pick = nil
	case "enter":
		m.pick = nil
		return m.moveTo(p.ref, p.to[p.at].Project, "")
	default:
		if n, err := strconv.Atoi(k); err == nil && n >= 1 && n <= len(p.to) {
			m.pick = nil
			return m.moveTo(p.ref, p.to[n-1].Project, "")
		}
	}
	return nil
}

// moveTo moves card ref to project's lane, in column ("" for the one it is
// in), and says what it is called there.
func (m *Model) moveTo(ref, project, column string) tea.Cmd {
	m.busy = true
	return func() tea.Msg {
		c, err := m.srv.Move(ref, project, column)
		now := board.Ref(project, c.ID)
		return doneMsg{err: err, status: ref + " is now " + now + ".", id: now}
	}
}

// pickLines is the list as the bottom shows it: as many projects round the
// one picked as fit in a third of the board.
func (m *Model) pickLines(text, muted lipgloss.Style) []string {
	p := m.pick
	lines := []string{text.Render("move " + clean(p.ref) + " to")}
	rows := min(len(p.to), max(min(m.h/3, m.h-5), 1))
	first := max(min(p.at-rows/2, len(p.to)-rows), 0)
	for i := first; i < first+rows; i++ {
		num, name := muted, text
		if i == p.at {
			num, name = num.Background(m.colour("selected")), name.Background(m.colour("selected"))
		}
		n := "  "
		if i < 9 {
			n = strconv.Itoa(i+1) + " "
		}
		lines = append(lines, num.Render(" "+n)+name.Render(clean(p.to[i].Name)+" "))
	}
	return lines
}

// laneName is what a heading calls l.
func laneName(l *lane) string {
	name := clean(l.Name)
	if l.Archived {
		name += " (archived)"
	}
	return name
}

// headLine is lane i's heading, as wide as the board: whether it is folded,
// its name and how many cards it has.
func (m *Model) headLine(i int, selected, hovered bool) string {
	l := &m.lanes[i]
	bg := color.Color(lipgloss.NoColor{})
	if selected {
		bg = m.colour("selected")
	} else if hovered {
		bg = m.colour("hover_row")
	}
	style := func(name string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(m.colour(name)).Background(bg)
	}
	mark, counts := "▾ ", "no cards"
	switch {
	case l.Err != "":
		mark, counts = "  ", clean(l.Err)
	case l.matches() == 0:
		mark = "  "
	default:
		var parts []string
		for col, name := range board.Columns {
			if l.n[col] > 0 {
				parts = append(parts, strconv.Itoa(l.n[col])+" "+name)
			}
		}
		counts = strings.Join(parts, ", ")
		if l.Folded && m.filter == "" {
			mark = "▸ "
		}
	}
	// A long name gives way to the counts.
	name := ansi.Truncate(laneName(l), max(m.w-ansi.StringWidth(mark)-ansi.StringWidth(counts)-4, 8), "…")
	line := style("muted").Render(mark) + style("text").Bold(true).Render(name) + style("muted").Render("  "+counts+" ")
	line = ansi.Truncate(line, m.w, "")
	return line + style("border").Render(strings.Repeat("─", max(m.w-ansi.StringWidth(line), 0)))
}

// moreLine says that n done cards are left out, on line y.
type moreLine struct{ y, n int }

// place gives each card and heading its line. With lanes, one starts under
// the longest column of the one before, with an empty line between when that
// has cards.
func (m *Model) place() {
	for _, l := range m.laid {
		l.more = nil
	}
	if !m.multi() {
		for _, l := range m.laid {
			l.height = 0
			for i := range l.cards {
				l.cards[i].y = l.height
				l.height += l.cards[i].lines()
			}
		}
		return
	}
	y, gap := 0, 0
	var next [3]int
	for i := range m.lanes {
		if !m.lanes[i].shown {
			continue
		}
		y += gap
		m.lanes[i].y = y
		end := y + 1
		for col, l := range m.laid {
			at, line := next[col], y
			for first := at; at < len(l.cards) && (at == first || !l.cards[at].head); at++ {
				l.cards[at].y = line
				line += l.cards[at].lines()
			}
			next[col] = at
			if hidden := m.lanes[i].hidden; col == 2 && hidden > 0 {
				l.more = append(l.more, moreLine{line, hidden})
				line++
			}
			end = max(end, line)
		}
		gap = min(end-y-1, 1)
		y = end
	}
	for _, l := range m.laid {
		l.height = y
	}
}

// rule is the line under the headings. Once the heading of the lane at the
// top has been scrolled away, it says which lane that is.
func (m *Model) rule(cw int) string {
	border := lipgloss.NewStyle().Foreground(m.colour("border"))
	line := border.Render(strings.Repeat("─", cw))
	first := line
	if m.multi() {
		var on *lane
		for i := range m.lanes {
			if l := &m.lanes[i]; l.shown && l.y < m.top[0] {
				on = l
			}
		}
		if on != nil && !m.headOn(m.top[0]) {
			name := ansi.Truncate(laneName(on), max(cw-4, 1), "…")
			first = border.Render("─ ") + lipgloss.NewStyle().Foreground(m.colour("muted")).Render(name) + " "
			first = ansi.Truncate(first+border.Render(strings.Repeat("─", max(cw-ansi.StringWidth(first), 0))), cw, "")
		}
	}
	return strings.Join([]string{first, line, line}, " ")
}

// headOn reports whether a lane's heading is on line.
func (m *Model) headOn(line int) bool {
	return slices.ContainsFunc(m.lanes, func(l lane) bool { return l.shown && l.y == line })
}

// foot says how many unfinished cards the archived projects have, while they
// aren't shown.
func (m *Model) foot() string {
	if m.unfinished == 0 || m.archived {
		return ""
	}
	count := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %ss", n, one)
	}
	return count(m.unfinished, "unfinished card") + " in " + count(m.archivedIn, "archived project")
}
