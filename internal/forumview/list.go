package forumview

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

const (
	// foldOver is the most replies a conversation shows before the earlier
	// ones are folded, and foldTo how many it shows then.
	foldOver, foldTo = 3, 2
	// headRows is the most rows a post's headline takes.
	headRows = 2
	// kindsFrom is the width from which the kinds have a column.
	kindsFrom = 90
	// timeCells is the width of the time: "10:12", or "21 Dec".
	timeCells = 6
)

type rowKind int

const (
	rowBlank rowKind = iota
	rowHead          // a section's heading
	rowPost
	rowMore // stands for the replies that are folded, and folds them again
)

// row is one row of the list: a heading, a post, or the folded replies.
type row struct {
	kind  rowKind
	id    string // the post's, or for rowMore "+" and the conversation's
	post  int    // which post; for rowMore the first of its conversation
	reply bool
	text  string   // a heading, or what a rowMore says
	lines []string // the headline, and then any corrections of it
	// labels is what the lines of the corrections start with, "" for none.
	labels []string
	also   []int // the corrections that show in it
	when   string
	y      int // its first line, from the top of the list

	drawn []string // as it was last drawn, looking as look says
	look  look
}

func (r *row) height() int { return max(len(r.lines), 1) }

// picks is whether the cursor can be on the row.
func (r *row) picks() bool { return r.kind == rowPost || r.kind == rowMore }

// look is what a row's drawing depends on besides what it says.
type look struct{ selected, hover, read, drawn bool }

// list is the forum laid out: its rows, how many lines they take, and every
// post in the order of the list, folded ones included.
type list struct {
	from   listFrom
	rows   []row
	height int
	order  []int
	needs  map[int]bool // the posts that still need the user
}

// listFrom is what a list is made from. Posts are only ever added.
type listFrom struct {
	w, posts, folds, year, day int
	newFrom                    string
}

// laid is the forum's list. The view asks for it several times a second, so it
// is only made again when something in it has changed.
func (m *Model) laid() *list {
	now := m.now()
	from := listFrom{m.w, len(m.posts), m.folds, now.Year(), now.YearDay(), m.newFrom}
	if m.list == nil || m.list.from != from {
		m.list = m.layOut(from)
	}
	return m.list
}

// conversation is a post and what was said in answer to it.
type conversation struct {
	posts []int
	last  int  // its newest post
	fresh bool // it has a post that is new to the user
	needs bool // a new post of it needs them
	picks bool // a new post of it is a decision, question or challenge
}

// conversations is the forum's, the one with the newest post first.
func (m *Model) conversations(needs map[int]bool) []*conversation {
	roots := work.Roots(m.posts)
	by := map[int]*conversation{}
	var all []*conversation
	newFrom, isNew := m.at[m.newFrom]
	for i := range m.posts {
		c := by[roots[i]]
		if c == nil {
			c = &conversation{}
			by[roots[i]] = c
			all = append(all, c)
		}
		c.posts, c.last = append(c.posts, i), i
	}
	for _, c := range all {
		for n, i := range c.posts {
			p := &m.posts[i]
			if p.NeedsUser && !m.dealtWith(p, c.posts[n+1:]) {
				needs[i] = true
			}
			if isNew && i >= newFrom && !own(p.From) {
				c.fresh = true
				c.needs = c.needs || needs[i]
				c.picks = c.picks || stands(p.Kind)
			}
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].last > all[j].last })
	return all
}

// dealtWith is whether p, which needed the user, no longer does: they have
// answered in its conversation, its author has said something since, or a main
// agent has said it's settled. Anyone else's word on it isn't the user's, and
// putting some of its words right answers nothing.
func (m *Model) dealtWith(p *work.Post, later []int) bool {
	return slices.ContainsFunc(later, func(i int) bool {
		f := m.posts[i].From
		if m.posts[i].Corrects != "" && m.posts[i].Wrong != "" {
			return false
		}
		return own(f) || f == p.From || f.Key == "main" && m.posts[i].SaysSettled()
	})
}

// stands is whether a post of kind stands out from the news: something was
// settled, or asked.
func stands(kind string) bool { return kind == "decision" || kind == "question" || kind == "challenge" }

// layOut lays the forum out: what's new first, in three groups, and then the
// rest by day.
func (m *Model) layOut(from listFrom) *list {
	l := &list{from: from, needs: map[int]bool{}}
	var needs, picks, news, rest []*conversation
	for _, c := range m.conversations(l.needs) {
		switch {
		case c.needs:
			needs = append(needs, c)
		case c.fresh && c.picks:
			picks = append(picks, c)
		case c.fresh:
			news = append(news, c)
		default:
			rest = append(rest, c)
		}
	}
	also := "NEW"
	if len(needs)+len(picks) > 0 {
		also = "ALSO NEW"
	}
	m.section(l, "NEEDS YOU", needs, true)
	m.section(l, "NEW DECISIONS AND QUESTIONS", picks, true)
	m.section(l, also, news, true)
	for len(rest) > 0 {
		day := m.day(m.posts[rest[0].last].At)
		n := slices.IndexFunc(rest, func(c *conversation) bool { return m.day(m.posts[c.last].At) != day })
		if n < 0 {
			n = len(rest)
		}
		m.section(l, day, rest[:n], false)
		rest = rest[n:]
	}
	for i := range l.rows {
		l.rows[i].y = l.height
		l.height += l.rows[i].height()
	}
	return l
}

// section adds a heading, with how many there are when counted, and the
// conversations under it, if there are any.
func (m *Model) section(l *list, name string, cs []*conversation, counted bool) {
	if len(cs) == 0 {
		return
	}
	if len(l.rows) > 0 {
		l.rows = append(l.rows, row{kind: rowBlank})
	}
	heading := name
	if counted {
		heading += fmt.Sprintf(" %d", len(cs))
	}
	l.rows = append(l.rows, row{kind: rowHead, text: heading})
	for _, c := range cs {
		l.order = append(l.order, c.posts...)
		first, replies := c.posts[0], m.withoutCorrections(c.posts[1:])
		l.rows = append(l.rows, m.postRow(first, false, name))
		if len(replies) > foldOver {
			id, hidden := m.posts[first].ID, len(replies)-foldTo
			more := row{kind: rowMore, id: "+" + id, post: first, text: fmt.Sprintf("%d earlier replies", hidden)}
			if m.unfolded[id] {
				more.text = fmt.Sprintf("fold %d earlier replies", hidden)
			} else {
				replies = replies[hidden:]
			}
			l.rows = append(l.rows, more)
		}
		for _, i := range replies {
			l.rows = append(l.rows, m.postRow(i, true, name))
		}
	}
}

func (m *Model) postRow(i int, reply bool, day string) row {
	p := &m.posts[i]
	said := m.headline(i)
	if !m.kindColumn() && stands(p.Kind) {
		said = clean(p.Kind) + ": " + said
	}
	lines := strings.Split(ansi.Wrap(said, m.saidWidth(), ""), "\n")
	lines = m.struck(p.ID, lines)
	if len(lines) > headRows {
		lines = lines[:headRows]
		lines[headRows-1] = ansi.Truncate(lines[headRows-1]+"…", m.saidWidth(), "…")
	}
	r := row{kind: rowPost, id: p.ID, post: i, reply: reply, lines: lines, when: m.when(p.At, day)}
	m.fixed()
	if r.also = m.also[p.ID]; len(r.also) > 0 {
		more, labels := m.correctionRows(p.ID)
		r.labels = append(make([]string, len(r.lines)), labels...)
		r.lines = append(r.lines, more...)
	}
	return r
}

// headline is post i in a line, worked out once.
func (m *Model) headline(i int) string {
	for len(m.heads) <= i {
		p := m.posts[len(m.heads)]
		var hidden, more int
		p.Summary, hidden = unseen.Count(ansi.Strip(p.Summary))
		p.Text, more = unseen.Count(ansi.Strip(p.Text))
		h := p.Headline()
		if h == "" {
			h = "(empty)"
		}
		h += unseen.Note(hidden + more) // of all of it, as opening it is what shows the rest
		m.heads = append(m.heads, h)
	}
	return m.heads[i]
}

func (m *Model) kindColumn() bool { return m.w >= kindsFrom }

// whoWidth is the cells for who wrote a post.
func (m *Model) whoWidth() int {
	switch {
	case m.w >= 110:
		return 24
	case m.w >= kindsFrom:
		return 18
	case m.w >= 60:
		return 14
	}
	return 9
}

// kindWidth is the cells for a post's kind, with the gap after it.
func (m *Model) kindWidth() int {
	if m.kindColumn() {
		return 11
	}
	return 0
}

// saidWidth is the cells for a headline: what the mark, who, the kind and the
// time leave, with a gap on each side.
func (m *Model) saidWidth() int {
	return max(m.w-2-m.whoWidth()-2-m.kindWidth()-2-timeCells-1, 8)
}

// day is the heading of the day a post was made on.
func (m *Model) day(at int64) string {
	now := m.now()
	t := time.Unix(at, 0).In(now.Location())
	switch {
	case sameDay(t, now):
		return "TODAY"
	case sameDay(t, now.AddDate(0, 0, -1)):
		return "YESTERDAY"
	case t.Year() == now.Year():
		return strings.ToUpper(t.Format("Monday 2 January"))
	}
	return strings.ToUpper(t.Format("2 January 2006"))
}

func sameDay(a, b time.Time) bool { return a.Year() == b.Year() && a.YearDay() == b.YearDay() }

// when is a post's time in the list: 15:04 today, and under the heading of
// the day it was made, else the day.
func (m *Model) when(at int64, under string) string {
	t := time.Unix(at, 0).In(m.now().Location())
	if day := m.day(at); day == "TODAY" || day == under {
		return timetext.Time(t)
	}
	return timetext.Day(t)
}

// own is whether a post is the user's.
func own(f work.From) bool { return f.Key == "A" && f.Tab == "" }

// poster is who wrote a post: their key and title, and their project when it
// isn't this one. The user's own, kept under the key A, say "you".
func poster(f work.From) string {
	if own(f) {
		return "you"
	}
	name := work.OneLine(clean(f.Key + " " + f.Title))
	if f.Home != "" {
		name = work.OneLine(clean(f.Home) + ": " + name)
	}
	if name == "" {
		return "someone"
	}
	return name
}

// index is the row with id, or -1.
func (l *list) index(id string) int {
	return slices.IndexFunc(l.rows, func(r row) bool { return r.picks() && r.id == id })
}

// rowAt is the row line y of the list is in, or -1.
func (l *list) rowAt(y int) int {
	if y < 0 || y >= l.height {
		return -1
	}
	return sort.Search(len(l.rows), func(i int) bool { return l.rows[i].y+l.rows[i].height() > y })
}

// next is the first row from i on, going by step, that the cursor can be on,
// or -1.
func (l *list) next(i, step int) int {
	for ; i >= 0 && i < len(l.rows); i += step {
		if l.rows[i].picks() {
			return i
		}
	}
	return -1
}

// cursorRow is the row the cursor is on, or -1 in an empty forum. A post
// folded away since is stood for by the row that says so.
func (m *Model) cursorRow() int {
	l := m.laid()
	if i := l.index(m.shownAs(m.cursor)); i >= 0 {
		return i
	}
	if at, ok := m.at[m.cursor]; ok {
		root := m.posts[work.Roots(m.posts)[at]].ID
		if i := l.index("+" + root); i >= 0 {
			return i
		}
	}
	return l.next(0, 1)
}

// setCursor puts the cursor on row i and scrolls so that it shows, with the
// heading above it.
func (m *Model) setCursor(i int) {
	l := m.laid()
	if i < 0 || i >= len(l.rows) {
		return
	}
	m.cursor = l.rows[i].id
	from, to := l.rows[i].y, l.rows[i].y+l.rows[i].height()
	for j := i - 1; j >= 0 && !l.rows[j].picks(); j-- {
		from = l.rows[j].y
	}
	if rows := m.bodyRows(); to-from > rows {
		from = l.rows[i].y
	} else if to > m.top+rows {
		m.top = to - rows
	}
	m.top = min(m.top, from)
	m.scrollBy(0)
}

// moveCursor moves the cursor n rows it can be on.
func (m *Model) moveCursor(n int) {
	l, i := m.laid(), m.cursorRow()
	for ; n != 0 && i >= 0; n -= sign(n) {
		next := l.next(i+sign(n), sign(n))
		if next < 0 {
			break
		}
		i = next
	}
	m.setCursor(i)
}

// page moves the cursor half a window up (-1) or down (1).
func (m *Model) page(way int) {
	l, i := m.laid(), m.cursorRow()
	if i < 0 {
		return
	}
	half := max(m.bodyRows()/2, 1)
	to := l.rowAt(max(min(l.rows[i].y+way*half, l.height-1), 0))
	if next := l.next(to, way); next >= 0 {
		to = next
	} else {
		to = l.next(to, -way)
	}
	m.setCursor(to)
	if way < 0 && to == l.next(0, 1) {
		m.top = 0
	}
}

func sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}

// scrollBy scrolls the list n lines down (up for n < 0), as far as it goes.
func (m *Model) scrollBy(n int) {
	m.top = max(0, min(m.top+n, m.laid().height-m.bodyRows()))
}

// toTop goes to the first post, which is the newest or the one that most
// needs the user.
func (m *Model) toTop() {
	m.cursor, m.top = "", 0
	if l := m.laid(); len(l.rows) > 0 {
		m.setCursor(l.next(0, 1))
	}
}

// fold folds or unfolds the conversation that begins with post i.
func (m *Model) fold(i int) {
	id := m.posts[i].ID
	m.unfolded[id] = !m.unfolded[id]
	m.folds++
	m.setCursor(m.laid().index("+" + id))
}

// styles are the colours a row is drawn in, on one background.
type styles struct{ text, muted, accent, needs, bold, pad lipgloss.Style }

func (m *Model) stylesOn(background string) styles {
	on := func(name string) lipgloss.Style {
		s := lipgloss.NewStyle()
		if background != "" {
			s = s.Background(m.colour(background))
		}
		if name != "" {
			s = s.Foreground(m.colour(name))
		}
		return s
	}
	return styles{text: on("text"), muted: on("muted"), accent: on("accent"), needs: on("needs_you"), bold: on("text").Bold(true), pad: on("")}
}

// drawList is the lines of the list that show in rows.
func (m *Model) drawList(rows int) []string {
	l := m.laid()
	out := make([]string, 0, rows)
	cursor := -1
	if !m.writing {
		cursor = m.cursorRow()
	}
	for i := l.rowAt(m.top); i >= 0 && i < len(l.rows) && len(out) < rows; i++ {
		r := &l.rows[i]
		lines := m.drawRow(l, r, look{selected: i == cursor, hover: r.picks() && r.id == m.hover.id, read: m.read[r.id], drawn: true})
		out = append(out, lines[max(m.top-r.y, 0):]...)
	}
	return out[:min(len(out), rows)]
}

// drawRow is a row's lines, as they were drawn last when nothing about them
// has changed.
func (m *Model) drawRow(l *list, r *row, k look) []string {
	if r.look == k {
		return r.drawn
	}
	r.look, r.drawn = k, nil
	st := m.st
	switch {
	case k.selected:
		st = m.stSelected
	case k.hover:
		st = m.stHover
	}
	add := func(line string) {
		line = ansi.Truncate(line, max(m.w, 0), "")
		r.drawn = append(r.drawn, line+st.pad.Render(strings.Repeat(" ", max(m.w-ansi.StringWidth(line), 0))))
	}
	switch r.kind {
	case rowBlank:
		add("")
		return r.drawn
	case rowHead:
		add("  " + st.muted.Bold(true).Render(r.text))
		return r.drawn
	case rowMore:
		add(st.pad.Render("  ") + st.muted.Render("↳ "+r.text))
		return r.drawn
	}
	p := &m.posts[r.post]
	from, newFromIs := m.at[m.newFrom]
	isNew := newFromIs && r.post >= from && !own(p.From)
	needs := l.needs[r.post]
	for _, i := range r.also {
		isNew = isNew || newFromIs && i >= from && !own(m.posts[i].From)
		needs = needs || l.needs[i]
	}
	mark := "  "
	if needs || isNew && !k.read {
		mark = "● "
	}
	markSt, kindSt, kind := st.accent, st.muted, clean(p.Kind)
	if stands(p.Kind) {
		kindSt = st.accent
	}
	if needs {
		markSt, kindSt, kind = st.needs, st.needs, "needs you"
	}
	said := st.text
	if isNew && !k.read {
		said = st.bold
	}
	who := poster(p.From)
	if r.reply {
		who = "↳ " + who
	}
	for i, text := range r.lines {
		if i > 0 {
			mark, who, kind = "  ", "", ""
		}
		line := markSt.Render(mark) + st.muted.Render(fit(who, m.whoWidth())) + st.pad.Render("  ")
		if m.kindColumn() {
			line += kindSt.Render(fit(kind, m.kindWidth()))
		}
		label := ""
		if i < len(r.labels) {
			label = r.labels[i]
		}
		if label != "" {
			line += st.accent.Render(label)
		}
		line += said.Render(fit(text, m.saidWidth()-ansi.StringWidth(label))) + st.pad.Render("  ")
		if i == 0 {
			line += st.muted.Render(strings.Repeat(" ", max(timeCells-ansi.StringWidth(r.when), 0)) + r.when)
		}
		add(line)
	}
	return r.drawn
}

// fit is s in exactly w cells.
func fit(s string, w int) string {
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}
