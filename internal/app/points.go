package app

// This file is what the user said in messages that had several things in them,
// and what the session says of each: the lines in the Session block, the mark
// on its row, and the full list as a float. The server keeps them (its
// points.go).

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/points"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/theme"
)

// pointsKey opens the list from the Session block, and closes it.
const pointsKey = "p"

// pointsMark is on a session's row, with how many of his points it finished
// without answering ("?1").
const pointsMark = "?"

// pointsOff is said where the answers would be on low token use, and
// pointsOffWhy after it where there's room.
const (
	pointsOff    = spend.Off
	pointsOffWhy = ", so the session isn't asked to answer each"
)

// pointLook is how a point is drawn and counted.
type pointLook struct {
	mark, word string
	settled    bool
}

// lookOf is p of list l.
func lookOf(l protocol.PointList, p protocol.Point) pointLook {
	switch points.State(p.State) {
	case points.Done:
		return pointLook{"✓", "done", true}
	case points.Disagreed:
		return pointLook{"≠", "disagreed", true}
	case points.NotDone:
		return pointLook{"!", "not done", false}
	case points.Doing:
		return pointLook{"◌", "being done", false}
	}
	switch {
	case !l.Ended:
		return pointLook{"◌", "being done", false}
	case !l.Asked:
		return pointLook{"·", "not matched", false}
	}
	return pointLook{pointsMark, "no answer", false}
}

// pointWords is every word lookOf has, in the order they're counted: what he
// has to look at first.
var pointWords = []string{"no answer", "not matched", "not done", "being done", "disagreed", "done"}

// style is the colour of a point's mark.
func (l pointLook) style(th theme.Theme) lipgloss.Style {
	c := th.Muted
	switch l.word {
	case "done":
		c = th.Done
	case "being done":
		c = th.Working
	case "not done", "no answer":
		c = th.Running
	case "disagreed":
		c = th.Text
	}
	return lipgloss.NewStyle().Foreground(c)
}

// pointsRight is t's mark for its row: how many points of his last message had
// no answer once its session finished, "" for none.
func pointsRight(t protocol.TabInfo) string {
	if len(t.Points) == 0 {
		return ""
	}
	l, n := t.Points[len(t.Points)-1], 0
	if !l.Current {
		return ""
	}
	for _, p := range l.Points {
		if !p.Gone && lookOf(l, p).word == "no answer" {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return pointsMark + strconv.Itoa(n)
}

// pointLines is t's points for the Session block, w wide: what they come to,
// then each that isn't settled, those from earlier messages first. Both are nil
// when it has none.
func pointLines(th theme.Theme, t protocol.TabInfo, w int) (head, open []styledLine) {
	if len(t.Points) == 0 {
		return nil, nil
	}
	muted, text := lipgloss.NewStyle().Foreground(th.Muted), lipgloss.NewStyle().Foreground(th.Text)
	newest := t.Points[len(t.Points)-1]
	before := 0
	for i, l := range t.Points {
		for n, p := range l.Points {
			look := lookOf(l, p)
			if p.Gone || look.settled {
				continue
			}
			if i < len(t.Points)-1 || !l.Current {
				before++
			}
			open = append(open, styledLine{{text: look.mark + " ", style: look.style(th), act: actPoints},
				{text: strconv.Itoa(n+1) + " " + cleanWhole(p.Text), style: text, act: actPoints}})
		}
	}
	says := styledLine{{text: plural(before, "point") + " from before not settled", style: text, act: actPoints}}
	if newest.Current {
		says = styledLine{{text: "You said " + strconv.Itoa(len(newest.Points)) + " things", style: text, act: actPoints}}
		for _, c := range pointCounts(newest) {
			says = append(says, lineSeg{text: " · ", style: muted, act: actPoints}, lineSeg{text: c.text, style: c.look.style(th), act: actPoints})
		}
		if before > 0 {
			says = append(says, lineSeg{text: " · " + strconv.Itoa(before) + " from before", style: muted, act: actPoints})
		}
	}
	for _, l := range wrapSegs(says, w) {
		for i := range l {
			l[i].act = actPoints
		}
		head = append(head, l)
	}
	if newest.Current && !newest.Asked {
		open = append([]styledLine{{{text: pointsOff, style: muted, act: actTokenUse}}}, open...)
	}
	return head, open
}

// pointsRoom is how many lines the block needs for more than one of points.
const pointsRoom = 10

// firstCounts is head cut to its first row, and to the last whole count on it.
func firstCounts(head []styledLine) []styledLine {
	if len(head) < 2 || !strings.Contains(head[0].text(), "·") || strings.HasPrefix(strings.TrimSpace(head[1].text()), "·") {
		return head[:min(len(head), 1)]
	}
	row := slices.Clone(head[0])
	for i := len(row) - 1; i >= 0; i-- {
		if at := strings.LastIndex(row[i].text, "·"); at >= 0 {
			row[i].text = strings.TrimRight(row[i].text[:at], " ")
			return []styledLine{row[:i+1]}
		}
	}
	return []styledLine{row}
}

// pointCount is how many points of a list have one look: "4 done".
type pointCount struct {
	text string
	look pointLook
}

// pointCounts is what l comes to, "all done" when that's all there is.
func pointCounts(l protocol.PointList) []pointCount {
	n, looks, left := map[string]int{}, map[string]pointLook{}, 0
	for _, p := range l.Points {
		if p.Gone {
			continue
		}
		look := lookOf(l, p)
		n[look.word]++
		looks[look.word] = look
		left++
	}
	var out []pointCount
	for _, w := range pointWords {
		switch {
		case n[w] == 0:
		case n[w] == len(l.Points) && w == "done":
			out = append(out, pointCount{"all done", looks[w]})
		default:
			out = append(out, pointCount{strconv.Itoa(n[w]) + " " + w, looks[w]})
		}
	}
	if gone := len(l.Points) - left; gone > 0 {
		out = append(out, pointCount{strconv.Itoa(gone) + " dismissed", pointLook{}})
	}
	return out
}

// pointsFloat is every point of tab in full.
type pointsFloat struct {
	tab     string
	list    string // the list and point (from 1) the cursor is on
	point   int
	message bool // his whole message shows instead
	scroll  int

	ask    string               // the ID of the ask that hasn't been answered, "" for none
	starts []protocol.PointList // the tab list's when it was asked
	lists  []protocol.PointList // in full, as last answered
}

// openPoints opens the list for tab, on the first point that isn't settled.
func (m *Model) openPoints(tab string) tea.Cmd {
	t, ok := m.tabInfo(tab)
	if !ok || len(t.Points) == 0 {
		return nil
	}
	f := &pointsFloat{tab: tab, lists: t.Points}
	f.follow(m)
	all := f.shown()
	at := slices.IndexFunc(all, func(r pointRef) bool { return !r.look.settled })
	if len(all) > 0 {
		f.list, f.point = all[max(at, 0)].list.ID, all[max(at, 0)].n
	}
	return m.OpenFloat(f)
}

func (m *Model) pointsFloats() []*pointsFloat {
	var out []*pointsFloat
	for _, f := range append(slices.Clone(m.shell.under), m.shell.float) {
		if p, ok := f.(*pointsFloat); ok {
			out = append(out, p)
		}
	}
	return out
}

// pointsTabs is the tab list changing: an open list asks again when its tab's
// points have changed.
func (m *Model) pointsTabs() {
	for _, f := range m.pointsFloats() {
		f.follow(m)
	}
}

// pointsArrived is the server's answer to an ask.
func (m *Model) pointsArrived(msg protocol.Message) {
	for _, f := range m.pointsFloats() {
		if f.ask != "" && msg.ID == f.ask && msg.Tab == f.tab {
			f.ask, f.lists = "", msg.Points
		}
	}
}

// pointsReconnected forgets what the old connection never answered.
func (m *Model) pointsReconnected() {
	for _, f := range m.pointsFloats() {
		f.ask, f.starts = "", nil
	}
}

func (f *pointsFloat) follow(m *Model) {
	t, _ := m.tabInfo(f.tab)
	if len(t.Points) == 0 {
		f.ask, f.starts, f.lists = "", nil, nil
		return
	}
	if reflect.DeepEqual(f.starts, t.Points) {
		return
	}
	m.reqSeq++
	f.ask, f.starts = "points-"+strconv.Itoa(m.reqSeq), t.Points
	m.send(protocol.Message{Type: protocol.TypePoints, ID: f.ask, Tab: f.tab})
}

func (*pointsFloat) Name() string                          { return "points" }
func (*pointsFloat) Rect(m *Model, window, term Rect) Rect { return FloatMedium(term) }
func (*pointsFloat) Dims() bool                            { return true }
func (*pointsFloat) Closed(m *Model)                       {}

func (f *pointsFloat) Hints(m *Model) []Hint {
	if f.message {
		return []Hint{{Key: "m", Label: "back to your points", Press: "m"}, {Key: m.dropMoves(), Label: "scroll"}, {Key: "esc", Label: "close", Press: "esc"}}
	}
	return []Hint{{Key: m.dropMoves(), Label: "move"}, {Key: "m", Label: "your whole message", Press: "m"}, {Key: "x", Label: "dismiss it", Press: "x"},
		{Key: "X", Label: "dismiss them all", Press: "X"}, {Key: "esc", Label: "close", Press: "esc"}}
}

// pointRef is a point the list shows: point n of list.
type pointRef struct {
	list protocol.PointList
	n    int
	look pointLook
}

// shown is the points in the order they're drawn: every one of his last
// message, and those of earlier ones that aren't settled.
func (f *pointsFloat) shown() []pointRef {
	var out []pointRef
	for _, l := range f.lists {
		for i, p := range l.Points {
			if look := lookOf(l, p); !p.Gone && (l.Current || !look.settled) {
				out = append(out, pointRef{l, i + 1, look})
			}
		}
	}
	return out
}

// at is the place in all of the point the cursor is on, the first when it has
// gone, -1 when there are none.
func (f *pointsFloat) at(all []pointRef) int {
	i := slices.IndexFunc(all, func(r pointRef) bool { return r.list.ID == f.list && r.n == f.point })
	if i < 0 && len(all) > 0 {
		// The one that took its place: the next of its list, else the last.
		i = slices.IndexFunc(all, func(r pointRef) bool { return r.list.ID == f.list && r.n > f.point })
		if i < 0 {
			i = len(all) - 1
		}
	}
	return i
}

// pointRow is a row of the float, and the place in shown of the point it's
// about, -1 for none.
type pointRow struct {
	line styledLine
	ref  int
}

func (f *pointsFloat) rows(m *Model, w int) []pointRow {
	th := m.theme
	muted, text := lipgloss.NewStyle().Foreground(th.Muted), lipgloss.NewStyle().Foreground(th.Text)
	var out []pointRow
	add := func(ref int, l styledLine) { out = append(out, pointRow{l.fit(w), ref}) }
	para := func(ref int, lead string, s string, st lipgloss.Style) {
		for _, l := range strings.Split(ansi.Wrap(cleanWhole(s), max(w-ansi.StringWidth(lead), 1), ""), "\n") {
			add(ref, styledLine{{text: lead}, {text: l, style: st}})
		}
	}
	all := f.shown()
	at := f.at(all)
	if at < 0 {
		add(-1, styledLine{{text: "None of your points are left here.", style: muted}})
		return out
	}
	if f.message {
		l := all[at].list
		add(-1, styledLine{{text: "YOUR MESSAGE · " + clockTime(l.At, m.now()), style: muted}})
		for _, line := range strings.Split(l.Message, "\n") {
			if strings.TrimSpace(line) == "" {
				add(-1, nil)
				continue
			}
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			para(-1, strings.ReplaceAll(indent, "\t", "  "), line, text)
		}
		return out
	}
	list := ""
	for i, r := range all {
		if r.list.ID != list {
			if list != "" {
				add(-1, nil)
			}
			list = r.list.ID
			title := "YOU SAID " + strconv.Itoa(len(r.list.Points)) + " THINGS · " + clockTime(r.list.At, m.now())
			if !r.list.Current {
				title += " · not settled"
			}
			add(-1, styledLine{{text: title, style: muted}})
			if r.list.Current && !r.list.Asked {
				for _, l := range wrapSegs([]lineSeg{{text: pointsOff + pointsOffWhy, style: muted}}, w) {
					for j := range l {
						l[j].act = actTokenUse
					}
					add(-1, l)
				}
			}
			if r.list.Intro != "" {
				para(-1, "", r.list.Intro, muted)
			}
		}
		p := r.list.Points[r.n-1]
		cursor := "  "
		if i == at {
			cursor = "› "
		}
		lead := styledLine{{text: cursor, style: lipgloss.NewStyle().Foreground(th.Focus)}, {text: r.look.mark + " ", style: r.look.style(th)}, {text: strconv.Itoa(r.n) + " ", style: muted}}
		hang := strings.Repeat(" ", ansi.StringWidth(lead.text()))
		for j, l := range strings.Split(ansi.Wrap(cleanWhole(p.Text), max(w-len(hang), 1), ""), "\n") {
			if j > 0 {
				lead = styledLine{{text: hang}}
			}
			add(i, append(slices.Clone(lead), lineSeg{text: l, style: text}))
		}
		if said := cleanWhole(p.Said); said != "" {
			para(i, hang, said, muted)
		} else {
			para(i, hang, r.look.word, r.look.style(th))
		}
	}
	return out
}

// size is the width inside the margins and how many rows show.
func (f *pointsFloat) size(m *Model) (in, page int) {
	r := m.slotRect(f)
	return max(r.W-4, 0), max(r.H-recordChrome, 0)
}

func (f *pointsFloat) View(m *Model, w, h int) string {
	if w < 2 || h < 2 {
		return boxed("", w, h)
	}
	in, page := max(w-4, 0), max(h-recordChrome, 0)
	rows := f.rows(m, in)
	f.scroll = max(min(f.scroll, len(rows)-page), 0)
	line, e := lipgloss.NewStyle().Foreground(m.theme.Focus), m.theme.Edge
	name := "Claude"
	if t, ok := m.tabInfo(f.tab); ok {
		name = sessionName(m.projects, t)
	}
	out := []string{line.Render(e.TopLeft) + m.edgeTitle(name+" · your points", "", w-2, line) + line.Render(e.TopRight)}
	for i := range page {
		row := ""
		if at := f.scroll + i; at < len(rows) {
			row = " " + rows[at].line.render()
		}
		out = append(out, line.Render(e.Left)+fit(row, w-2)+line.Render(e.Right))
	}
	return strings.Join(append(out, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, w-2)+e.BottomRight)), "\n")
}

// Wheel scrolls the list.
func (f *pointsFloat) Wheel(m *Model, delta int) {
	in, page := f.size(m)
	f.scroll = max(min(f.scroll+delta, len(f.rows(m, in))-page), 0)
}

// moveTo puts the cursor on point i of those shown, and scrolls to it.
func (f *pointsFloat) moveTo(m *Model, i int) {
	all := f.shown()
	if len(all) == 0 {
		return
	}
	i = max(min(i, len(all)-1), 0)
	f.list, f.point = all[i].list.ID, all[i].n
	in, page := f.size(m)
	first, last := -1, 0
	for y, r := range f.rows(m, in) {
		if r.ref == i {
			if first < 0 {
				first = y
			}
			last = y
		}
	}
	if i == 0 {
		first = 0 // with its heading
	}
	f.scroll = max(f.scroll, last-page+1)
	f.scroll = max(min(f.scroll, first), 0)
}

// dismiss takes the point the cursor is on off the list, or its whole list.
func (f *pointsFloat) dismiss(m *Model, whole bool) {
	all := f.shown()
	at := f.at(all)
	if at < 0 {
		return
	}
	n := all[at].n
	if whole {
		n = 0
	}
	f.list, f.point = all[at].list.ID, all[at].n // where the cursor goes on from
	m.send(protocol.Message{Type: protocol.TypePointsDismiss, Tab: f.tab, Name: all[at].list.ID, Index: n})
}

func (f *pointsFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name := k.String()
	switch name {
	case "esc":
		return false, nil
	case pointsKey, "q":
		return true, m.CloseFloat()
	case "m":
		f.message, f.scroll = !f.message, 0
		if !f.message {
			f.moveTo(m, f.at(f.shown()))
		}
		return true, nil
	case "x", "X":
		if !f.message {
			f.dismiss(m, name == "X")
		}
		return true, nil
	}
	move, n, ok := m.nav.Feed(name)
	if !ok {
		return m.nav.Pending(), nil
	}
	_, page := f.size(m)
	step := map[keys.Move]int{keys.Down: n, keys.Up: -n, keys.HalfPageDown: n * max(page/2, 1), keys.HalfPageUp: -n * max(page/2, 1),
		keys.Top: -unbounded, keys.Bottom: unbounded}[move]
	switch {
	case step == 0:
		return false, nil
	case f.message, move == keys.HalfPageDown, move == keys.HalfPageUp:
		f.Wheel(m, step)
	default:
		f.moveTo(m, f.at(f.shown())+step)
	}
	return true, nil
}

// Mouse puts the cursor on the point clicked, or opens Settings from the line
// that says why no session was asked.
func (f *pointsFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	in, page := f.size(m)
	rows, y := f.rows(m, in), e.Y-1
	if y < 0 || y >= page || f.scroll+y >= len(rows) {
		return nil
	}
	r := rows[f.scroll+y]
	if r.line.actAt(e.X-2) == actTokenUse {
		return m.openTokenUse()
	}
	if r.ref >= 0 {
		f.moveTo(m, r.ref)
	}
	return nil
}
