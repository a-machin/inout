package pane

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// S in the strip: every decision this session has asked, in four groups,
// answered ones too. enter opens one, a waiting one on its own tab and any
// other to read.

// sessionList is where the user is in the list: the row the ring is on, the decision
// open to read ("" for the list) and how far that is scrolled.
type sessionList struct {
	ring, open string
	top        int
}

// listGroup is one heading of the list and its decisions, newest first.
type listGroup struct {
	name, note string
	decisions  []Decision
}

// sessionGroups is the four groups, empty ones left out. A superseded or
// withdrawn decision is in none. A parked one was set aside as needing no
// answer, so it is with the answered ones.
func sessionGroups(all []Decision) []listGroup {
	waiting := listGroup{name: "WAITING ON YOU"}
	calls := listGroup{name: "CLAUDE'S CALLS", note: "taken as Claude's call; you can overrule"}
	sending := listGroup{name: "SENDING"}
	answered := listGroup{name: "ANSWERED"}
	for _, d := range all {
		g := &answered
		switch {
		case isHidden(d):
			continue
		case d.Holding:
			g = &sending
		case d.ClaudesCall():
			g = &calls
		case d.State == "ready":
			g = &sending
		case waitsForUser(d) || BeingChecked(d):
			g = &waiting
		}
		g.decisions = append(g.decisions, d)
	}
	var out []listGroup
	for _, g := range []listGroup{waiting, calls, sending, answered} {
		if len(g.decisions) == 0 {
			continue
		}
		ds := g.decisions
		sort.SliceStable(ds, func(i, j int) bool {
			a, b := lastMoved(ds[i]), lastMoved(ds[j])
			if !a.Equal(b) {
				return a.After(b)
			}
			return ds[i].Number > ds[j].Number
		})
		out = append(out, g)
	}
	return out
}

// lastMoved is when a decision was answered, or asked while it wasn't.
func lastMoved(d Decision) time.Time {
	if d.Answer != nil {
		if t := dashTime(d.Answer.AnsweredAt); !t.IsZero() {
			return t
		}
	}
	return dashTime(d.CreatedAt)
}

// listed is the decisions in the order the list draws them.
func (m Model) listed() []Decision {
	var out []Decision
	for _, g := range sessionGroups(m.snap.Decisions) {
		out = append(out, g.decisions...)
	}
	return out
}

// leaveList is the user leaving the strip: next time it is on what waits.
func (m Model) leaveList() Model {
	m = m.backToDecision()
	m.all = sessionList{}
	return m
}

// pickedText is an answer as the list says it: "1 Count only", or typed words.
// A call with no answer of its own is what Claude recommended.
func pickedText(d Decision) string {
	n := 0
	switch {
	case d.Answer != nil && d.Answer.Option != nil:
		n = *d.Answer.Option
	case d.Answer != nil:
		return strings.Join(strings.Fields(d.Answer.inBrief()), " ")
	case d.Recommendation != nil:
		n = d.Recommendation.Option
	default:
		return ""
	}
	return strings.TrimSpace(fmt.Sprintf("%d %s", n, optionLabel(d, n)))
}

// listMark is a row's symbol and what it says after the title.
func (m Model) listMark(d Decision) (glyph Seg, note Seg) {
	dim, purple := Style{Dim: true}, Style{Colour: "claude"}
	glyph = Seg{Text: "◇", Style: purple}
	asked := ""
	if at := when(d.CreatedAt, timeNow()); at != "" {
		asked = "asked " + at
	}
	switch {
	case d.Holding:
		text := "sending"
		if h := m.holdOf(tabKey(d)); h != nil {
			if h.Kind == "withdraw" {
				text = "marking not needed"
			}
			text += " in " + secondsLeft(h.Until.Sub(timeNow()))
			if !m.blurred {
				text += " · u undo"
			}
		}
		return glyph, Seg{Text: text, Style: Style{Colour: "warning"}}
	case d.ClaudesCall():
		who := "Claude's call"
		if d.Overruled {
			who = "you overruled it"
		}
		return Seg{Text: "✦", Style: purple}, Seg{Text: joinPlace(who, pickedText(d)), Style: dim}
	case d.State == "ready":
		return glyph, Seg{Text: joinPlace("saved, not sent yet", pickedText(d)), Style: Style{Colour: "success"}}
	case d.State == "parked":
		return glyph, Seg{Text: joinPlace("parked", asked), Style: dim}
	case BeingChecked(d):
		return glyph, Seg{Text: joinPlace("being checked", asked), Style: dim}
	case waitsForUser(d):
		state := ""
		if d.Waiting == "blocked" {
			glyph.Text, state = "◆", "blocked"
		}
		return glyph, Seg{Text: joinPlace(state, asked), Style: dim}
	}
	answer := pickedText(d)
	if d.Answer != nil {
		answer = joinPlace(answer, when(d.Answer.AnsweredAt, timeNow()))
	}
	return Seg{Text: "✓", Style: Style{Colour: "success"}}, Seg{Text: answer, Style: dim}
}

// listOpen is the decision open to read.
func (m Model) listOpen() (Decision, bool) {
	for _, d := range m.listed() {
		if m.all.open != "" && tabKey(d) == m.all.open {
			return d, true
		}
	}
	return Decision{}, false
}

// listRing is the row the ring is on: the first when it was on none, or on one
// that has gone.
func (m Model) listRing() string {
	ds := m.listed()
	for _, d := range ds {
		if tabKey(d) == m.all.ring {
			return m.all.ring
		}
	}
	if len(ds) > 0 {
		return tabKey(ds[0])
	}
	return ""
}

// keepRow keeps the ring on the row the user was on, in before, as a snapshot puts a new
// one on top. Once the user has left the strip it starts at the first again.
func (m Model) keepRow(before Model, msg tea.Msg) Model {
	if _, snapshot := msg.(Snapshot); !snapshot || m.blurred || m.screen != screenSession || before.screen != screenSession {
		return m
	}
	if m.all.ring == "" {
		m.all.ring = before.listRing()
	}
	m.all.ring = m.listRing()
	return m
}

func (m Model) sessionListOut() listOut {
	if d, ok := m.listOpen(); ok {
		return listOut{Lines: m.readLines(d)}
	}
	var out listOut
	dim := Style{Dim: true}
	ring := m.listRing()
	groups := sessionGroups(m.snap.Decisions)
	if len(groups) == 0 {
		out.Lines = wrapped("Nothing from this session yet. Decisions Claude asks you here show up in this list, answered ones too.", 0, m.width, dim, "")
		if !m.blurred {
			out.Lines = append(out.Lines, keyLine([]Hint{letter("D", fmt.Sprintf("every session (%d waiting)", m.snap.Total))}, m.width))
		}
		return out
	}
	for _, g := range groups {
		head := Line{Segs: []Seg{{Text: g.name, Style: Style{Bold: true, Dim: true}}}}
		if g.note != "" {
			head.Segs = append(head.Segs, Seg{Text: "   " + g.note, Style: dim})
		}
		out.Lines = append(out.Lines, head)
		for _, d := range g.decisions {
			key := tabKey(d)
			lead, look := "  ", Style{}
			if key == ring && !m.blurred {
				lead, look = "› ", Style{Colour: "suggestion", Bold: true}
			}
			glyph, note := m.listMark(d)
			id := " " + d.listID() + " "
			// The title gives way to what is said after it, down to a point.
			room := m.width - DisplayWidth(lead+glyph.Text+id)
			title := CutToWidth(d.Title, max(room-3-DisplayWidth(note.Text), min(room, 24)))
			l := Line{Key: key, Name: "row:" + d.ID, Segs: []Seg{{Text: lead, Style: look}, glyph, {Text: id, Style: Style{Colour: "claude"}}, {Text: title, Style: look}}}
			if note.Text != "" {
				note.Text = "   " + note.Text
				l.Segs = append(l.Segs, note)
			}
			l = cutLine(l, m.width)
			if key == ring && !m.blurred {
				l = band(l, m.width)
			}
			out.Lines = append(out.Lines, zone(l, key, m.width))
			out.Stops = append(out.Stops, key)
		}
	}
	if !m.blurred {
		keys := []Hint{enterHint("open"), keyHint(m.cfg.moveKeys("j/k", "↑/↓"), "move")}
		out.Lines = append(out.Lines, keyLine(append(keys, letter("b", "back")), m.width))
	}
	return out
}

// readLines is one decision to read: what was asked, the answer and what
// Claude did with it.
func (m Model) readLines(d Decision) []Line {
	width := m.width
	dim := Style{Dim: true}
	out := wrapped(d.ID+" "+d.Title, 0, width, Style{Bold: true}, "")
	var times []string
	if at := when(d.CreatedAt, timeNow()); at != "" {
		times = append(times, "asked "+at)
	}
	if d.Answer != nil {
		if at := when(d.Answer.AnsweredAt, timeNow()); at != "" {
			times = append(times, "answered "+at)
		}
	}
	if at := when(d.SentAt, timeNow()); at != "" {
		times = append(times, "read by Claude "+at)
	}
	if len(times) > 0 {
		out = append(out, wrapped(strings.Join(times, " · "), 0, width, dim, "")...)
	}
	if h := m.holdOf(tabKey(d)); h != nil && h.Kind == "withdraw" {
		out = append(out, plain("You: not needed", Style{}))
	} else {
		for _, r := range answerRows(DashDecision{Decision: d}) {
			out = append(out, wrapped(r.text, 0, width, r.style, "")...)
		}
	}
	if a := d.Answer; a != nil && a.Says != "" {
		text := newField(a.Text)
		text.ta.MaxHeight = editRows
		text.ta.Blur()
		for _, row := range text.lines("", max(1, width-2), false) {
			out = append(out, cutLine(Line{Segs: append([]Seg{{Text: "  "}}, row...)}, width))
		}
	}
	if a := d.Answer; a != nil && a.OverruleReason != "" {
		out = append(out, wrapped("Why: "+a.OverruleReason, 0, width, Style{}, "")...)
	}
	if !d.Holding {
		out = append(out, Line{}, plain("What came of it", Style{Bold: true}))
		if len(d.Outcomes) == 0 {
			out = append(out, plain("Nothing recorded yet", dim))
		}
	}
	for _, o := range d.Outcomes {
		out = append(out, wrapped(joinPlace(when(o.At, timeNow()), o.Did), 2, width, Style{}, "")...)
	}
	if d.Problem != "" || d.Scenario != "" {
		out = append(out, Line{})
		out = append(out, wrapped(d.Problem, 0, width, dim, "")...)
		out = append(out, wrapped(d.Scenario, 0, width, dim, "")...)
	}
	if !m.blurred {
		keys := []Hint{letter("b", "back to the list")}
		if d.Holding {
			keys = []Hint{letter("u", "undo")}
		}
		out = append(out, keyLine(keys, width))
	}
	return out
}

// listKeyPress is a key on the list, or on the decision open from it.
func (m Model) listKeyPress(k string) Model {
	by := 0
	switch k {
	case m.cfg.vi("j"), "down":
		by = 1
	case m.cfg.vi("k"), "up":
		by = -1
	}
	if _, reading := m.listOpen(); reading {
		if k == "b" {
			m.all.open = ""
		}
		m.all.top = min(max(0, m.all.top+by), max(0, len(m.sessionListOut().Lines)-m.bodyRows()))
		return m
	}
	if k == "b" {
		return m.backToDecision()
	}
	stops := m.sessionListOut().Stops
	if by != 0 && len(stops) > 0 {
		at := slices.Index(stops, m.listRing()) + by
		m.all.ring = stops[min(max(at, 0), len(stops)-1)]
	}
	if k == "enter" {
		return m.openListed(m.listRing())
	}
	return m
}

// openListed opens the decision key: on its own tab when it has one, on
// Claude's calls when it's there to overrule, else here to read.
func (m Model) openListed(key string) Model {
	if key == "" {
		return m
	}
	m.all.ring = key
	if slices.Contains(m.stripKeys(), key) {
		m.stripSel = key
		return m
	}
	for _, c := range m.snap.Calls {
		if tabKey(c.Decision) == key {
			m.stripSel = callsSel
			return m.openCall(c)
		}
	}
	m.all.open, m.all.top = key, 0
	return m
}

// listClick is a click on row l of the list.
func (m Model) listClick(l Line) (tea.Model, tea.Cmd) {
	if l.Key == "" {
		return m, nil
	}
	return m.openListed(l.Key), nil
}

// listHints is the list's keys for InOut's bottom bar.
func (m Model) listTabHints() []Hint {
	move := keyHint(m.cfg.moveKeys("j/k", "↑/↓"), "move")
	if _, reading := m.listOpen(); reading {
		move.Label = "scroll"
		hs := []Hint{move, letter("b", "back to the list")}
		hs = append(hs, m.undoHint()...)
		return append(hs, letter("D", "all decisions"))
	}
	hs := []Hint{move, enterHint("open")}
	hs = append(hs, m.undoHint()...)
	return m.escLeaves(append(hs, letter("b", "back"), letter("D", "all decisions")))
}
