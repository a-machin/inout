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

// recordFloat is Claude's record of tab.
type recordFloat struct {
	tab    string
	pick   int // the link picked with tab, from 1; 0 for none
	scroll int // how many rows are off the top

	// ask is the ID of the ask for the long parts that hasn't been answered,
	// "" for none. asked says one was made, for the summary written at at
	// (unix seconds). detail is the last answer, which stays while the next
	// is on its way.
	ask    string
	asked  bool
	at     int64
	detail *protocol.RecordDetail
}

// OpenRecord opens Claude's record of tab. It does nothing when tab isn't
// there or isn't a Claude.
func (m *Model) OpenRecord(tab string) tea.Cmd {
	t, ok := m.tabInfo(tab)
	if !ok || !hasClaude(t) {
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

func (*recordFloat) Name() string                          { return "record" }
func (*recordFloat) Rect(m *Model, window, term Rect) Rect { return FloatMedium(term) }
func (*recordFloat) Dims() bool                            { return true }
func (*recordFloat) Closed(m *Model)                       {}

// Hints are the record's keys, in the bottom bar and nowhere else.
func (*recordFloat) Hints(m *Model) []Hint {
	return []Hint{
		{Key: "tab", Label: "links"}, {Key: "⏎", Label: "open"}, {Key: "d", Label: "decision"}, {Key: "y", Label: "copy"},
		{Key: "esc", Label: "close", Action: keys.RecordFloat},
	}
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

// links are what tab walks: the session's branch, its agent's links, then
// the summary's that the agent's don't have (a link is its URL).
func (f *recordFloat) links(m *Model) []sessionLink {
	t, _ := m.tabInfo(f.tab)
	out := sessionLinks(t)
	seen := map[string]bool{}
	for _, l := range out {
		seen[l.URL] = l.URL != ""
	}
	if d := f.detailOf(t); d != nil {
		for _, l := range d.Links {
			if l.URL != "" && !seen[l.URL] {
				seen[l.URL] = true
				out = append(out, linkOf(l))
			}
		}
	}
	return out
}

// wrapSegs is segs on rows of at most w cells, broken between words, and
// inside a word wider than a row. Rows after the first start with indent.
func wrapSegs(segs []lineSeg, w int, indent string) []styledLine {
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
	iw := ansi.StringWidth(indent)
	var out []styledLine
	var cur styledLine
	used, atStart := 0, true
	newRow := func() {
		out = append(out, cur)
		cur, used, atStart = nil, 0, true
		if indent != "" {
			cur, used = styledLine{{text: indent}}, iw
		}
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
		for i, l := range wrapSegs(body, w-ansi.StringWidth(mark.text), "") {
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
	facts, d := m.factsOf(t), f.detailOf(t)
	a := accountOf(t)
	if d != nil && d.Question != "" {
		section("QUESTION", d.Question)
		section("ANSWER", a.Summary)
	} else {
		section("PURPOSE", a.Summary)
	}
	if a.Old {
		section("AT "+clockTime(a.At, facts.Now), a.Now)
	} else {
		section("NOW", a.Now)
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

	heading("DECISIONS")
	if n := openDecisions(facts.Badge); n > 0 {
		add(styledLine{{text: "◆ " + strconv.Itoa(n) + " waiting", style: purple, act: actDecisions}})
	} else if s := decisionText(facts.Badge); s != "" {
		add(styledLine{{text: s, style: muted, act: actDecisions}})
	} else {
		add(styledLine{{text: "None waiting", style: muted}})
	}

	if links := f.links(m); len(links) > 0 {
		heading("LINKS")
		for i, l := range links {
			if l.URL != "" {
				wrote = true
			}
			// The one picked has "› " before it, and its rows after the first
			// are under its text.
			style, first, rest := text, "", ""
			if i+1 == f.pick {
				style, first, rest = lipgloss.NewStyle().Foreground(focusBorder), "› ", "  "
			}
			for j, row := range wrapSegs([]lineSeg{{text: linkLabel(l), style: style}}, max(w-2, 1), "") {
				lead := rest
				if j == 0 {
					lead = first
				}
				out = append(out, recordRow{line: append(styledLine{{text: lead, style: style}}, row...).fit(w), link: i + 1})
			}
		}
	}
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
	if !wrote && w > 0 {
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

// clamp keeps the pick on a link there is and the scroll inside rows, with
// page of them showing.
func (f *recordFloat) clamp(m *Model, rows, page int) {
	f.pick = min(f.pick, len(f.links(m)))
	f.scroll = max(min(f.scroll, rows-page), 0)
}

func (f *recordFloat) View(m *Model, w, h int) string {
	if w < 2 || h < 2 {
		return boxed("", w, h)
	}
	in, page := max(w-4, 0), max(h-recordChrome, 0)
	rows := f.rows(m, in)
	f.clamp(m, len(rows), page)
	line := lipgloss.NewStyle().Foreground(focusBorder)
	e := m.theme.Edge
	name := "Claude"
	if t, ok := m.tabInfo(f.tab); ok {
		name = sessionName(t)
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
	in, page := f.size(m)
	f.scroll += delta
	f.clamp(m, len(f.rows(m, in)), page)
}

// text is the record as plain text, headings included, as long as its
// rows need: for the clipboard.
func (f *recordFloat) text(m *Model) string {
	var out []string
	for _, r := range f.rows(m, 1<<14) {
		out = append(out, strings.TrimRight(r.line.text(), " "))
	}
	return strings.Join(out, "\n")
}

// walk picks the link d after the picked one, going through none picked
// between the last and the first, and scrolls to it.
func (f *recordFloat) walk(m *Model, d int) {
	n := len(f.links(m)) + 1
	f.pick = (f.pick + d + n) % n
	in, page := f.size(m)
	for i, r := range f.rows(m, in) {
		if r.link == 0 || r.link != f.pick {
			continue
		}
		f.scroll = min(f.scroll, i)
		f.scroll = max(f.scroll, i-page+1)
	}
}

// openPicked opens link n of the record, from 1; 0 opens nothing.
func (f *recordFloat) openPicked(m *Model, n int) tea.Cmd {
	links := f.links(m)
	if n < 1 || n > len(links) {
		return nil
	}
	return m.openLink(links[n-1])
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
		m.writeClipboard(f.text(m))
		return true, nil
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
			return true, f.openPicked(m, f.pick)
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
		f.scroll = 0
	case keys.Bottom:
		in, _ := f.size(m)
		f.scroll = len(f.rows(m, in))
		f.Wheel(m, 0)
	default:
		return false, nil
	}
	return true, nil
}

// Mouse opens the link clicked, or the decisions.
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
	return nil
}
