package forumview

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/reader"
	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/wheelstep"
	"github.com/AaronMachin/inout/internal/work"
)

// repliesMost is the most replies listed under an open post.
const repliesMost = 3

// textMost is the most bytes of a post that are laid out to be read.
const textMost = 100_000

// link is what a line of the open post's heading goes to: a post, or a
// decision.
type link struct{ post, decision string }

// show opens the post with id, and has the list's cursor on it to go back to.
func (m *Model) show(id string) {
	if _, ok := m.at[id]; !ok {
		return
	}
	m.open, m.cursor, m.read[id] = id, id, true
	m.hover = spot{}
}

// close goes back to the list, where the post that was open is.
func (m *Model) close() {
	m.open, m.hover = "", spot{}
	m.setCursor(m.cursorRow())
}

// step opens the post n on from the open one in the list's order.
func (m *Model) step(n int) {
	order := m.laid().order
	if i := slices.Index(order, m.at[m.open]) + n; i >= 0 && i < len(order) {
		m.show(m.posts[order[i]].ID)
	}
}

// decision is the decision the open post names, or "".
func (m *Model) decision() string {
	if at, ok := m.at[m.open]; ok {
		return decisionLink(clean(m.posts[at].Text))
	}
	return ""
}

// post is the open post as the reader shows it, and what its facts go to.
func (m *Model) post() (reader.Page, []link) {
	at := m.at[m.open]
	p := &m.posts[at]
	st := m.st
	affects := "all"
	if len(p.Affects) > 0 {
		affects = work.OneLine(clean(strings.Join(p.Affects, ", ")))
	} else if p.Corrects != "" {
		affects = "whoever read it"
	}
	kind := st.muted.Render(clean(p.Kind))
	if stands(p.Kind) {
		kind = st.accent.Render(clean(p.Kind))
	}
	if m.laid().needs[at] {
		kind += st.muted.Render(" · ") + st.needs.Render("needs you")
	}
	facts := []string{kind + st.muted.Render(" · ") + st.text.Render(poster(p.From)) +
		st.muted.Render(" → "+affects+" · "+m.moment(p.At)+" · "+work.OneLine(p.ID))}
	links := []link{{}}
	fact := func(label, said string, to link) {
		s := st
		if m.hover.kind == onFact && m.hover.n == len(facts) {
			s = m.stHover
		}
		facts = append(facts, s.muted.Render(label+" ")+s.text.Render(said))
		links = append(links, to)
	}
	if to, ok := m.at[p.ReplyTo]; ok && to < at {
		label := "answers"
		if p.Corrects == p.ReplyTo {
			label = "corrects"
		}
		fact(label, poster(m.posts[to].From)+": "+m.headline(to), link{post: p.ReplyTo})
	}
	if d := m.decision(); d != "" {
		fact("names", d+", in your decisions", link{decision: d})
	}
	m.correctionFacts(p, fact)
	if p.Corrects != "" {
		m.toldFacts(p.ID, fact)
	}
	page := reader.Page{ID: p.ID, Title: m.headline(at), Struck: m.fixed().TakenBack(p.ID), Facts: facts, Text: m.strikeText(p.ID, p.Text), Empty: "Nothing more was said."}
	if work.OneLine(p.Text) == page.Title && page.Text == p.Text {
		page.Text = "" // the title says all of it
	}
	if slices.ContainsFunc(m.posts[at+1:], func(q work.Post) bool { return q.ReplyTo == p.ID }) {
		page.Empty = "" // the replies are under it
	}
	if len(page.Text) > textMost {
		page.Text = strings.ToValidUTF8(page.Text[:textMost], "") + "\n\n(cut here: the rest is in the project's forum.jsonl)"
	}
	return page, links
}

// moment is when a post was made, with its day unless that's today.
func (m *Model) moment(at int64) string {
	t := time.Unix(at, 0).In(m.now().Location())
	if sameDay(t, m.now()) {
		return timetext.Time(t)
	}
	return t.Format("Mon ") + timetext.DayTime(t)
}

// replies is the posts that answer the open one, the newest repliesMost of
// them, fewer in a low window.
func (m *Model) replies() []int {
	var out []int
	for i := m.at[m.open] + 1; i < len(m.posts); i++ {
		if m.posts[i].ReplyTo == m.open && m.posts[i].Corrects == "" { // those are in the heading
			out = append(out, i)
		}
	}
	return out[max(len(out)-min(repliesMost, m.h/5), 0):]
}

// drawOpen is the open post in rows, with its replies under it.
func (m *Model) drawOpen(rows int) []string {
	page, links := m.post()
	m.links = links
	m.pager.Open(page)
	replies := m.replies()
	if len(replies) == 0 {
		return m.pager.Rows(m.w, rows)
	}
	out := slices.Clone(m.pager.Rows(m.w, rows-len(replies)))
	for _, i := range replies {
		p := &m.posts[i]
		st := m.st
		if m.hover == (spot{kind: onReply, id: p.ID}) {
			st = m.stHover
		}
		when := m.when(p.At, "")
		who := "↳ " + poster(p.From)
		if w := m.whoWidth(); ansi.StringWidth(who) > w {
			who = ansi.Truncate(who, w, "…")
		}
		said := max(m.w-1-ansi.StringWidth(who)-2-2-timeCells-1, 0)
		line := st.pad.Render(" ") + st.muted.Render(who+"  ") + st.text.Render(fit(m.headline(i), said)) +
			st.muted.Render("  "+strings.Repeat(" ", max(timeCells-ansi.StringWidth(when), 0))+when) + st.pad.Render(" ")
		out = append(out, ansi.Truncate(line, max(m.w, 0), ""))
	}
	return out
}

// spot is something the pointer can be on.
type spot struct {
	kind spotKind
	id   string // the row's or the reply's
	n    int    // which fact
}

type spotKind int

const (
	nowhere spotKind = iota
	onRow
	onBox
	onClose
	onFact
	onReply
)

// spotAt is what is at column x, row y.
func (m *Model) spotAt(x, y int) spot {
	rows := m.bodyRows()
	switch {
	case x < 0 || y < 0 || x >= m.w || y >= m.h:
		return spot{}
	case y >= rows:
		return spot{kind: onBox}
	case len(m.posts) == 0:
		return spot{}
	case m.open == "":
		l := m.laid()
		if i := l.rowAt(m.top + y); i >= 0 && l.rows[i].picks() {
			return spot{kind: onRow, id: l.rows[i].id}
		}
		return spot{}
	}
	replies := m.replies()
	if i := y - (rows - len(replies)); i >= 0 {
		return spot{kind: onReply, id: m.posts[replies[i]].ID}
	}
	if m.pager.OnClose(x, y) {
		return spot{kind: onClose}
	}
	if n, _, ok := m.pager.FactAt(x, y); ok && n < len(m.links) && m.links[n] != (link{}) {
		return spot{kind: onFact, n: n}
	}
	return spot{}
}

// point is the pointer moving to column x, row y.
func (m *Model) point(x, y int) {
	m.hover = m.spotAt(x, y)
	if m.open != "" {
		m.pager.Point(x, y)
	}
}

// click acts on s, pressed and let go of.
func (m *Model) click(s spot) {
	if s.kind == nowhere {
		return
	}
	if s.kind == onBox {
		m.write()
		return
	}
	m.writing = false
	switch s.kind {
	case onRow:
		m.cursor = s.id
		m.enter()
	case onClose:
		m.close()
	case onReply:
		m.show(s.id)
	case onFact:
		if to := m.links[s.n]; to.post != "" {
			m.show(to.post)
		} else {
			m.openDecision(to.decision)
		}
	}
}

// wheel scrolls the list or the open post, and what the pointer is on moves
// under it.
func (m *Model) wheel(b tea.MouseButton) {
	if m.open != "" {
		m.pager.Wheel(b)
		return
	}
	switch b {
	case tea.MouseWheelUp:
		m.scrollBy(-wheelstep.Lines())
	case tea.MouseWheelDown:
		m.scrollBy(wheelstep.Lines())
	}
	m.hover = spot{}
}
