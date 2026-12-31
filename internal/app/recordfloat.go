package app

// This file is Claude's record as a float: everything a session says about
// itself, from its agent's own record and from the summary InOut writes
// after each turn (what it's for, what it's on, the agent's notes, each
// step of its plan, its open decisions, its links, what was decided and the
// details). The Session block sums it up. o on a session and ctrl+shift+o
// from anywhere open it, for any Claude session.

import (
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// decisionsCommand opens the decisions overlay.
const decisionsCommand = "decisions.overlay"

// askCommand is the notes plugin's command that asks a question. With
// recordSource as its source it's asked in the Ask that's open, not a new one.
const (
	askCommand   = "notes.ask"
	recordSource = "record"
)

// recordFloat is Claude's record of tab.
type recordFloat struct {
	tab    string
	pick   string // the link picked with tab (see linkKey), "" for none
	scroll int    // how many rows are off the top
	// top is the text of the row at the top of the view and topNth which of
	// its twins that is (from 0), so a changed record can keep it there.
	top    string
	topNth int

	// ask is the ID of the ask for the long parts that hasn't been answered,
	// "" for none. asked says one was made, for the summary written at at
	// (unix seconds). detail is the last answer, which stays while the next
	// is on its way.
	ask    string
	asked  bool
	at     int64
	detail *protocol.RecordDetail
}

// OpenRecord opens Claude's record of tab. With none to show it says
// why.
func (m *Model) OpenRecord(tab string) tea.Cmd {
	t, ok := m.tabInfo(tab)
	if !ok || !hasClaude(t) {
		switch {
		case !ok:
			m.notice = "No session is open"
		case otherAgent(t):
			m.notice = "No record: " + unread(t)
		default:
			m.notice = "No record: only Claude sessions have one"
		}
		return nil
	}
	f := &recordFloat{tab: tab}
	f.follow(m)
	return m.OpenFloat(f)
}

// toggleRecord is ctrl+shift+o: the open session's record, or away with
// it when one is up.
func (m *Model) toggleRecord() tea.Cmd {
	if _, up := m.shell.float.(*recordFloat); up {
		return m.CloseFloat()
	}
	return m.OpenRecord(m.Selection().Tab)
}

// recordFloats are the records that are open: the top float, and any it is
// over (the decisions overlay goes over a record).
func (m *Model) recordFloats() []*recordFloat {
	var out []*recordFloat
	for _, f := range append(append([]Float(nil), m.shell.under...), m.shell.float) {
		if r, ok := f.(*recordFloat); ok {
			out = append(out, r)
		}
	}
	return out
}

// recordTabs is the tab list changing: each open record asks again when
// its tab's summary is a new one.
func (m *Model) recordTabs() {
	for _, f := range m.recordFloats() {
		f.follow(m)
	}
}

// recordArrived is the server's answer to an ask for the long parts. One
// for another tab or ask than the record's last is ignored.
func (m *Model) recordArrived(msg protocol.Message) {
	for _, f := range m.recordFloats() {
		if f.ask != "" && msg.ID == f.ask && msg.Tab == f.tab {
			f.ask, f.detail = "", msg.Detail
		}
	}
}

// recordReconnected forgets the asks the old connection never answered, so
// the next tabs message asks again.
func (m *Model) recordReconnected() {
	for _, f := range m.recordFloats() {
		f.ask, f.asked = "", false
	}
}

// follow asks the server for the long parts of the tab's summary when it
// hasn't yet, or when the summary has changed since. A tab with no summary
// has no detail to ask for, and loses the one it had.
func (f *recordFloat) follow(m *Model) {
	t, ok := m.tabInfo(f.tab)
	if !ok || t.Auto == nil {
		f.ask, f.asked, f.detail = "", false, nil
		return
	}
	if f.asked && f.at == t.Auto.UpdatedAt {
		return
	}
	m.reqSeq++
	f.ask, f.asked, f.at = "record-"+strconv.Itoa(m.reqSeq), true, t.Auto.UpdatedAt
	m.send(protocol.Message{Type: protocol.TypeRecord, ID: f.ask, Tab: f.tab})
}

// openDecisions opens the decisions overlay over the open session, and
// over the record when that's where it was asked for.
func (m *Model) openDecisions() tea.Cmd {
	return m.RunCommandOver(decisionsPlugin, decisionsCommand)
}

// decisionsOn is whether the Decisions plugin is running, so there's a pane
// for openDecisions to open.
func (m *Model) decisionsOn() bool {
	c, ok := m.pluginCommand(decisionsCommand)
	return ok && c.Plugin == decisionsPlugin
}

func (*recordFloat) Name() string                          { return "record" }
func (*recordFloat) Rect(m *Model, window, term Rect) Rect { return FloatMedium(term) }
func (*recordFloat) Dims() bool                            { return true }
func (*recordFloat) Closed(m *Model)                       {}

// Hints are the record's keys, in the bottom bar and nowhere else.
func (f *recordFloat) Hints(m *Model) []Hint {
	var hints []Hint
	if len(f.links(m)) > 0 {
		hints = append(hints, Hint{Key: "tab", Label: "links", Press: "tab"})
	}
	if f.picked(m) > 0 {
		hints = append(hints, Hint{Key: "⏎", Label: "open", Press: "enter"})
	}
	if m.Selection().Tab == f.tab && m.decisionsOn() { // d opens the open session's
		hints = append(hints, Hint{Key: "d", Label: "decisions", Press: "d"})
	}
	if m.summariesOff {
		hints = append(hints, Hint{Key: "r", Label: "summarise once", Press: "r"})
	}
	return append(hints, Hint{Key: "y", Label: "copy it all", Press: "y"},
		Hint{Key: m.dropMoves(), Label: "scroll"}, Hint{Key: "esc", Label: "close", Action: keys.RecordFloat})
}

// recordRow is one row of the record: its line, and the link it's for,
// from 1.
type recordRow struct {
	line styledLine
	link int
}

// detailOf is the long parts of t's summary the server has sent, none when
// t has no summary.
func (f *recordFloat) detailOf(t protocol.TabInfo) *protocol.RecordDetail {
	if t.Auto == nil {
		return nil
	}
	return f.detail
}

// links are what tab walks, in the order they're drawn: what A may ask an Ask
// next, the session's branch, its agent's links, then the summary's that the
// agent's don't have (a link is its URL).
func (f *recordFloat) links(m *Model) []sessionLink {
	t, _ := m.tabInfo(f.tab)
	var out []sessionLink
	seen := map[string]bool{}
	add := func(l sessionLink) {
		if l.URL != "" {
			if seen[l.URL] {
				return
			}
			seen[l.URL] = true
		}
		out = append(out, l)
	}
	d := f.detailOf(t)
	if d != nil {
		for _, q := range d.FollowUps {
			add(sessionLink{Label: q, Ask: q})
		}
	}
	for _, l := range sessionLinks(t) {
		add(l)
	}
	if d != nil {
		for _, l := range d.Links {
			if l.URL != "" {
				add(linkOf(l))
			}
		}
	}
	return out
}

// linkKey is what says which link l is, whatever its place in the list: its
// URL, or the folder a branch opens.
func linkKey(l sessionLink) string {
	switch {
	case l.Ask != "":
		return "a:" + l.Ask
	case l.URL != "":
		return "u:" + l.URL
	case l.Path != "":
		return "p:" + l.Path
	}
	return "l:" + l.Label
}

// picked is the place, from 1, of the link picked among links now, 0 when
// none is picked or it has gone.
func (f *recordFloat) picked(m *Model) int {
	if f.pick == "" {
		return 0
	}
	for i, l := range f.links(m) {
		if linkKey(l) == f.pick {
			return i + 1
		}
	}
	return 0
}

// wrapSegs is segs on rows of at most w cells, broken between words, and
// inside a word wider than a row.
func wrapSegs(segs []lineSeg, w int) []styledLine {
	type word struct {
		text  string
		style lipgloss.Style
		space bool // a space comes before it
	}
	var words []word
	trailing := false
	for _, s := range segs {
		lead := strings.HasPrefix(s.text, " ") || trailing
		for i, f := range strings.Fields(s.text) {
			words = append(words, word{f, s.style, i > 0 || lead})
		}
		if s.text != "" {
			trailing = strings.HasSuffix(s.text, " ")
		}
	}
	var out []styledLine
	var cur styledLine
	used, atStart := 0, true
	newRow := func() {
		out = append(out, cur)
		cur, used, atStart = nil, 0, true
	}
	for _, wd := range words {
		text := wd.text
		for text != "" {
			gap := 0
			if wd.space && !atStart {
				gap = 1
			}
			if tw := ansi.StringWidth(text); used+gap+tw <= w {
				cur = append(cur, lineSeg{text: strings.Repeat(" ", gap) + text, style: wd.style})
				used, atStart = used+gap+tw, false
				break
			}
			if !atStart {
				newRow()
				continue
			}
			// A word wider than a row is broken where the row ends.
			part := ansi.Truncate(text, max(w-used, 1), "")
			if part == "" {
				part, _ = ansi.FirstGraphemeCluster(text, ansi.GraphemeWidth)
			}
			cur = append(cur, lineSeg{text: part, style: wd.style})
			text = text[len(part):]
			newRow()
		}
	}
	if !atStart {
		out = append(out, cur)
	}
	return out
}

// rows is everything the record says, w cells wide, each text in full over
// as many rows as it needs. A heading with nothing under it is left out,
// but DECISIONS.
func (f *recordFloat) rows(m *Model, w int) []recordRow {
	th := m.theme
	muted := lipgloss.NewStyle().Foreground(th.Muted)
	text := lipgloss.NewStyle().Foreground(th.Text)
	purple := lipgloss.NewStyle().Foreground(th.NeedsYou)
	var out []recordRow
	add := func(l styledLine) { out = append(out, recordRow{line: l.fit(w)}) }
	heading := func(s string) { add(styledLine{{text: s, style: muted}}) }
	// hang is body after mark, its rows after the first under it.
	hang := func(mark lineSeg, body []lineSeg) {
		for i, l := range wrapSegs(body, w-ansi.StringWidth(mark.text)) {
			lead := lineSeg{text: strings.Repeat(" ", ansi.StringWidth(mark.text))}
			if i == 0 {
				lead = mark
			}
			add(append(styledLine{lead}, l...))
		}
	}
	wrote := false
	section := func(title, s string) {
		if s = cleanWhole(s); s == "" || w <= 0 {
			return
		}
		wrote = true
		heading(title)
		for _, l := range strings.Split(ansi.Wrap(s, w, ""), "\n") {
			add(styledLine{{text: l, style: text}})
		}
	}
	// bullets is a list under a heading, a "- " before each item.
	bullets := func(title string, list []string) {
		var items []string
		for _, s := range list {
			if s = cleanWhole(s); s != "" {
				items = append(items, s)
			}
		}
		if len(items) == 0 || w <= 0 {
			return
		}
		wrote = true
		heading(title)
		for _, s := range items {
			hang(lineSeg{text: "- ", style: text}, []lineSeg{{text: s, style: text}})
		}
	}

	t, ok := m.tabInfo(f.tab)
	if !ok {
		heading("This session has closed.")
		return out
	}
	// walked is the links tab walks that are questions to ask next, or those
	// that aren't, under a heading.
	links, picked := f.links(m), f.picked(m)
	walked := func(title string, asks bool) {
		headed := false
		for i, l := range links {
			if (l.Ask != "") != asks {
				continue
			}
			if !headed {
				heading(title)
				headed = true
			}
			if l.Ask != "" || l.URL != "" {
				wrote = true
			}
			// The one picked has "› " before it, and its rows after the first
			// are under its text.
			style, first, rest := text, "", ""
			if i+1 == picked {
				style, first, rest = lipgloss.NewStyle().Foreground(m.theme.Focus), "› ", "  "
			}
			for j, row := range wrapSegs([]lineSeg{{text: linkLabel(l), style: style}}, max(w-2, 1)) {
				lead := rest
				if j == 0 {
					lead = first
				}
				out = append(out, recordRow{line: append(styledLine{{text: lead, style: style}}, row...).fit(w), link: i + 1})
			}
		}
	}
	facts, d := m.factsOf(t), f.detailOf(t)
	a := accountOf(t)
	off := summaryOff(facts)
	if off == "" && d != nil && t.Auto.UpdatedAt > 0 && m.summariesOff { // its agent wrote the summary, and the rest is InOut's
		off = "What InOut wrote is from " + clockTime(t.Auto.UpdatedAt, facts.Now) + ". Not updated: token use is low"
	}
	if off != "" {
		for _, l := range wrapSegs([]lineSeg{{text: off + ". r summarises it once.", style: muted}}, max(w, 1)) {
			for i := range l {
				l[i].act = actTokenUse
			}
			add(l)
		}
	}
	if d != nil && d.Question != "" {
		section("QUESTION", d.Question)
		// An Ask's answer is InOut's, whatever its agent's record says it is for.
		section("ANSWER", t.Auto.Summary)
		walked("ASK NEXT", true)
	} else {
		section("PURPOSE", a.Summary)
	}
	for i, answer := range closingAnswers(t) {
		section(strings.ToUpper(closingLabel(t, i)), answer)
	}
	if cost := closingCostText(t); cost != "" {
		section("CLOSING QUESTIONS, ASKED AT "+clockTime(t.Closing.Cost.At, facts.Now), cost)
	}
	if summaryOff(facts) == "" && notUpdated(t, a.Now, m.summariesOff, facts.Now) != "" {
		section(clockTime(a.At, facts.Now)+", NOT UPDATED", a.Now)
	} else if a.Old {
		section("AT "+clockTime(a.At, facts.Now), a.Now)
	} else {
		section("NOW", a.Now)
	}
	if l := t.LooseEnds; l != nil && len(l.Ends) > 0 { // its closing answers have what it didn't test
		title := "LOOSE ENDS"
		if l.At > 0 {
			title += " · " + clockTime(l.At, facts.Now)
		}
		bullets(title, l.Ends)
	}
	if len(t.AgentNotes) > 0 {
		title := "CLAUDE'S NOTES"
		if t.AgentNotesAt > 0 {
			title += " · " + clockTime(t.AgentNotesAt, facts.Now)
		}
		bullets(title, t.AgentNotes)
	}

	// The plan is the agent's when it has steps, else the summary's.
	steps, done, total := []protocol.PlanStep(nil), a.PlanDone, a.PlanTotal
	switch {
	case t.Record != nil && len(t.Record.Plan) > 0:
		steps, done, total = t.Record.Plan, t.Record.PlanDone, t.Record.PlanTotal
	case d != nil && len(d.Plan) > 0:
		steps = d.Plan
		done, total = t.Auto.PlanDone, max(t.Auto.PlanTotal, len(steps))
	}
	if total > 0 {
		wrote = true
		heading("PLAN · " + planCount(&protocol.SessionRecord{PlanDone: done, PlanTotal: total}))
		// A blocked step is purple only where purple already says a decision
		// is waiting: it may not be waiting on A.
		blocked := th.Running
		if openDecisions(facts.Badge) > 0 {
			blocked = th.NeedsYou
		}
		for i, s := range steps {
			mark, body := planStep(m, i+1, s, blocked)
			hang(mark, body)
		}
		if more := total - len(steps); more > 0 && len(steps) > 0 {
			heading("  and " + strconv.Itoa(more) + " more")
		}
	}

	if m.decisionsOn() {
		heading("DECISIONS")
	}
	if n := openDecisions(facts.Badge); !m.decisionsOn() {
		// Nothing keeps any.
	} else if n > 0 {
		add(styledLine{{text: "◆ " + strconv.Itoa(n) + " waiting", style: purple, act: actDecisions}})
	} else if s := decisionText(facts.Badge); s != "" {
		add(styledLine{{text: s, style: muted, act: actDecisions}})
	} else {
		add(styledLine{{text: "None waiting", style: muted}})
	}

	walked("LINKS", false)
	if d != nil {
		bullets("DECIDED", d.Decided)
		bullets("DETAILS", d.Details)
	}

	var times []string
	if t.Created != 0 {
		times = append(times, "STARTED "+clockTime(t.Created, facts.Now))
	}
	if t.PromptAt != 0 {
		times = append(times, "last prompt "+workingFor(facts.Now.Sub(time.Unix(t.PromptAt, 0)))+" ago")
	}
	if len(times) > 0 {
		heading(strings.Join(times, " · "))
	}
	if !wrote && w > 0 && off == "" {
		out = append([]recordRow{{line: styledLine{{text: "Nothing written yet. It comes after its next turn.", style: muted}}.fit(w)}}, out...)
	}
	return out
}

// planStep is step n of a plan: its mark and what follows it. Ticked when
// done, the one it's on marked (now), a blocked one with a "!" in blocked,
// the rest dim, and its note after it in muted.
func planStep(m *Model, n int, s protocol.PlanStep, blocked color.Color) (lineSeg, []lineSeg) {
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	say := strconv.Itoa(n) + " " + cleanWhole(s.Text)
	var mark lineSeg
	body := []lineSeg{{text: say, style: text}}
	switch s.Status {
	case "done":
		mark = lineSeg{text: "✓ ", style: lipgloss.NewStyle().Foreground(m.theme.Done)}
	case "active":
		mark = lineSeg{text: "◌ ", style: lipgloss.NewStyle().Foreground(m.theme.Working)}
		body = append(body, lineSeg{text: " (now)", style: muted})
	case "blocked":
		mark = lineSeg{text: "! ", style: lipgloss.NewStyle().Foreground(blocked)}
	default:
		mark, body[0].style = lineSeg{text: "  "}, muted
	}
	if note := cleanWhole(s.Note); note != "" {
		body = append(body, lineSeg{text: " · " + note, style: muted})
	}
	return mark, body
}

// recordChrome is the rows the border takes.
const recordChrome = 2

// relocate moves the scroll so the row that was at the top still is, when
// the record has changed above it. At the very top it stays there.
func (f *recordFloat) relocate(rows []recordRow) {
	if f.top == "" {
		return
	}
	n := 0
	for i, r := range rows {
		if r.line.text() != f.top {
			continue
		}
		if n == f.topNth {
			f.scroll = i
			return
		}
		n++
	}
}

// settle keeps the scroll inside rows, with page of them showing, and notes
// the row at the top.
func (f *recordFloat) settle(rows []recordRow, page int) {
	f.scroll = max(min(f.scroll, len(rows)-page), 0)
	f.top, f.topNth = "", 0
	if f.scroll == 0 || f.scroll >= len(rows) {
		return
	}
	f.top = rows[f.scroll].line.text()
	for _, r := range rows[:f.scroll] {
		if r.line.text() == f.top {
			f.topNth++
		}
	}
}

// move sets the scroll to to(current), with the record as it is now.
func (f *recordFloat) move(m *Model, to func(rows []recordRow) int) {
	in, page := f.size(m)
	rows := f.rows(m, in)
	f.relocate(rows)
	f.scroll = to(rows)
	f.settle(rows, page)
}

func (f *recordFloat) View(m *Model, w, h int) string {
	if w < 2 || h < 2 {
		return boxed("", w, h)
	}
	in, page := max(w-4, 0), max(h-recordChrome, 0)
	rows := f.rows(m, in)
	f.relocate(rows)
	f.settle(rows, page)
	line := lipgloss.NewStyle().Foreground(m.theme.Focus)
	e := m.theme.Edge
	name := "Claude"
	if t, ok := m.tabInfo(f.tab); ok {
		name = sessionName(m.projects, t)
	}
	side := func(s string) string { return line.Render(e.Left) + fit(s, w-2) + line.Render(e.Right) }
	out := []string{line.Render(e.TopLeft) + m.edgeTitle(name+" · record", "", w-2, line) + line.Render(e.TopRight)}
	for i := range page {
		row := ""
		if at := f.scroll + i; at < len(rows) {
			row = " " + rows[at].line.render()
		}
		out = append(out, side(row))
	}
	out = append(out, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, w-2)+e.BottomRight))
	return strings.Join(out, "\n")
}

// size is the width inside the record's margins and how many rows show.
func (f *recordFloat) size(m *Model) (in, page int) {
	r := m.slotRect(f)
	return max(r.W-4, 0), max(r.H-recordChrome, 0)
}

// Wheel scrolls the record, stopping at its ends.
func (f *recordFloat) Wheel(m *Model, delta int) {
	f.move(m, func([]recordRow) int { return f.scroll + delta })
}

// text is the record as plain text, headings included, as long as its
// rows need: for the clipboard. A link has its URL after its label.
func (f *recordFloat) text(m *Model) string {
	was := f.pick
	f.pick = "" // no mark on the one picked
	rows, links := f.rows(m, 1<<14), f.links(m)
	f.pick = was
	var out []string
	for _, r := range rows {
		line := strings.TrimRight(r.line.text(), " ")
		if r.link > 0 && links[r.link-1].URL != "" {
			line += " " + links[r.link-1].URL
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// walk picks the link d after the picked one, going through none picked
// between the last and the first, and scrolls to it.
func (f *recordFloat) walk(m *Model, d int) {
	links := f.links(m)
	n := len(links) + 1
	at := (f.picked(m) + d + n) % n
	f.pick = ""
	if at > 0 {
		f.pick = linkKey(links[at-1])
	}
	_, page := f.size(m)
	f.move(m, func(rows []recordRow) int {
		scroll := f.scroll
		for i, r := range rows {
			if r.link == 0 || r.link != at {
				continue
			}
			scroll = min(scroll, i)
			scroll = max(scroll, i-page+1)
		}
		return scroll
	})
}

// openPicked opens link n of the record, from 1; 0 opens nothing. A question
// to ask next goes to the Ask, where the notes plugin asks A before typing it.
func (f *recordFloat) openPicked(m *Model, n int) tea.Cmd {
	links := f.links(m)
	if n < 1 || n > len(links) {
		return nil
	}
	l := links[n-1]
	if l.Ask == "" {
		return m.openLink(l)
	}
	cmd := m.goTo(f.tab)
	m.send(protocol.Message{Type: protocol.TypeCommand, Name: askCommand, Tab: f.tab, Text: l.Ask, Source: recordSource})
	return cmd
}

// decisions opens the overlay, which is about the open session, so only
// while that's the one the record is of.
func (f *recordFloat) decisions(m *Model) tea.Cmd {
	if m.Selection().Tab != f.tab {
		return nil
	}
	if _, ok := m.tabInfo(f.tab); !ok {
		return nil
	}
	return m.openDecisions()
}

// Key is the record's keys. What it doesn't know (esc, the prefix, the
// window's direct keys, ctrl+shift+o among them) is the shell's.
func (f *recordFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name := k.String()
	switch name {
	case "d":
		return true, f.decisions(m)
	case "y":
		m.writeClipboard(f.text(m), "")
		return true, nil
	case "r":
		if m.summariesOff {
			return true, f.summarise(m)
		}
	case "esc":
		return false, nil
	}
	if a, ok := m.keymap.List(name); ok {
		switch a {
		case keys.NextLink:
			f.walk(m, 1)
			return true, nil
		case keys.PrevLink:
			f.walk(m, -1)
			return true, nil
		case keys.ListOpen:
			return true, f.openPicked(m, f.picked(m))
		case keys.Record, keys.ListBack:
			return true, m.CloseFloat()
		}
	}
	move, n, ok := m.nav.Feed(name)
	if !ok {
		return m.nav.Pending(), nil
	}
	_, page := f.size(m)
	switch move {
	case keys.Down:
		f.Wheel(m, n)
	case keys.Up:
		f.Wheel(m, -n)
	case keys.HalfPageDown:
		f.Wheel(m, n*max(page/2, 1))
	case keys.HalfPageUp:
		f.Wheel(m, -n*max(page/2, 1))
	case keys.Top:
		f.move(m, func([]recordRow) int { return 0 })
	case keys.Bottom:
		f.move(m, func(rows []recordRow) int { return len(rows) })
	default:
		return false, nil
	}
	return true, nil
}

// Mouse opens the link clicked, asks the question clicked, or opens the
// decisions.
func (f *recordFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	in, page := f.size(m)
	rows := f.rows(m, in)
	y := e.Y - 1
	if y < 0 || y >= page || f.scroll+y >= len(rows) {
		return nil
	}
	r := rows[f.scroll+y]
	if r.link > 0 {
		return f.openPicked(m, r.link)
	}
	if r.line.actAt(e.X-2) == actDecisions {
		return f.decisions(m)
	}
	if r.line.actAt(e.X-2) == actTokenUse {
		m.unpress()
		return m.openTokenUse()
	}
	return nil
}
