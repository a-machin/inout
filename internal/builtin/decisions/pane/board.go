package pane

import (
	"fmt"
	"strings"
)

// The big picture is the decisions tab's second view (tab.go), with every
// open decision across every project. It is Waiting's model with
// board set: the same snapshot, rows, keys, panel and actions, drawn large.
// Serve sends it Waiting's groups with no tab first, kept together by
// project, each with its place. On the left, what needs the user then Claude's
// calls since the user last looked; on the right, about a quarter of the width, the
// counts by project or, after tab, by kind.

const (
	boardNeedYou = "NEED YOU"
	boardCalls   = "CLAUDE'S CALLS SINCE YOU LOOKED"
	boardNothing = "Nothing needs you."
	// boardSep is between the two columns.
	boardSep = " │ "
)

// NewBoard is a big picture waiting for its first snapshot. It draws at
// whatever size InOut gives it.
func NewBoard(cfg Config) OverlayModel {
	m := NewOverlay(cfg)
	m.board = true
	return m
}

// impactGlyph is an impact's mark and colour on the big picture.
func impactGlyph(impact string) (string, Style) {
	switch impact {
	case "changes-outcome":
		return "◐", Style{Colour: "warning"}
	case "leaves-machine":
		return "⇡", Style{Colour: "error"}
	case "easy-to-undo":
		return "○", Style{Colour: "success"}
	case "hard-to-undo":
		return "✕", Style{Colour: "error"}
	}
	return "·", Style{Dim: true}
}

// impactOrder is the order of BY KIND, with each kind's words.
var impactOrder = []struct{ impact, words string }{
	{"changes-outcome", "changes outcome"},
	{"leaves-machine", "leaves machine"},
	{"easy-to-undo", "easy to undo"},
	{"hard-to-undo", "hard to undo"},
}

// boardColumns is the width of the left column and of the right list,
// which is about a quarter of the width.
func (m OverlayModel) boardColumns() (left, right int) {
	right = max(16, m.width/4)
	left = max(10, m.width-right-DisplayWidth(boardSep))
	return left, right
}

// groupPlace is what a group's rows say on their right: the project, then
// the tab's key, else its number, else that it is closed.
func groupPlace(g OverlayGroup) string {
	var p Place
	if g.Place != nil {
		p = *g.Place
	}
	where := p.Key
	switch {
	case where != "":
	case g.Session == "":
		where = "no session"
	case g.Closed:
		where = "closed"
	default:
		where = TabLabel(g.Tab.Number, "")
	}
	return joinPlace(p.Project, where)
}

// callPlace is a call's: its project, then its tab's key, else its number.
func callPlace(c Call) string {
	var p Place
	if c.Place != nil {
		p = *c.Place
	}
	where := p.Key
	if where == "" {
		where = TabLabel(c.TabNumber, "")
	}
	return joinPlace(p.Project, where)
}

func joinPlace(project, where string) string {
	switch {
	case project == "":
		return where
	case where == "":
		return project
	}
	return project + " · " + where
}

func projectOf(p *Place) string {
	if p == nil {
		return ""
	}
	return p.Project
}

// boardState is what a row says before its place when it isn't simply
// waiting: being checked, answered (s sends it) or replied.
func boardState(d Decision) string {
	switch {
	case BeingChecked(d):
		return "being checked"
	case d.State == "ready":
		return "answered"
	case replied(d):
		return "replied"
	}
	return ""
}

// boardRow is one row of the left column: ring, impact glyph, id, title, and
// its state and place right-aligned, as much as leaves the title whole
// (fitRow). The place goes before the state.
func boardRow(key, ring string, focused bool, d Decision, state, place string, width int) Line {
	look := Style{Selected: focused && key == ring}
	glyph, gs := impactGlyph(d.Impact)
	gs.Selected = look.Selected
	head := ringMark(key, ring, focused) + " "
	waits := waitsSeg(d, look.Selected)
	beside, note := Line{Segs: waits}.Text(), strings.TrimSuffix(clarityNote(d), " by a model") // short of room here
	ends := []string{place}
	if state != "" {
		ends = []string{state + " · " + place, state}
	}
	tags := make([]string, 0, len(ends)+1)
	for _, e := range ends {
		tags = append(tags, beside+strings.Repeat(" ", tagGap)+e)
	}
	tags = append(tags, beside)
	id := " " + d.listID() + " "
	if DisplayWidth(head+glyph+id+d.Title+note+tags[0]) > width {
		id = " " + d.shortID() + " "
	}
	room := width - DisplayWidth(head+glyph+id)
	label, at := fitRow(d.Title, note, tags, max(1, room))
	end := ""
	if at < len(ends) {
		end = ends[at]
	}
	if at == len(tags) {
		waits, beside = nil, ""
	}
	gap := max(0, room-DisplayWidth(label+beside+end))
	segs := []Seg{{Text: head, Style: look}, {Text: glyph, Style: gs}, {Text: id + label, Style: look}}
	segs = append(segs, waits...)
	segs = append(segs, Seg{Text: strings.Repeat(" ", gap), Style: look}, Seg{Text: end, Style: Style{Dim: true, Selected: look.Selected}})
	return zone(cutLine(Line{Key: key, Name: "row:" + d.ID, Segs: segs}, width), key, width)
}

func boardHeading(text string, width int) Line {
	return plain(CutToWidth(text, width), Style{Dim: true, Bold: true})
}

// countsHeading is a heading over the counts: tab, or a click, swaps them.
func countsHeading(text string, width int) Line {
	l := boardHeading(text, width)
	l.Segs[0].Press = "tab"
	return l
}

// boardBody is the left column: what needs the user, then Claude's calls.
func (m OverlayModel) boardBody() overlayOut {
	out := overlayOut{At: map[string]overlayStop{}}
	width, _ := m.boardColumns()
	focused := !m.blurred
	var ov Overlay
	if m.snap.Overlay != nil {
		ov = *m.snap.Overlay
	}
	add := func(l Line, at overlayStop) {
		if l.Key != "" {
			out.Stops = append(out.Stops, l.Key)
			out.At[l.Key] = at
		}
		out.Lines = append(out.Lines, l)
	}
	add(boardHeading(boardNeedYou, width), overlayStop{})
	n := 0
	for _, g := range counted(ov.Groups) {
		place := groupPlace(g)
		if g.Since != "" {
			add(sessionHeading(g.Session, place, "", g.Since, width), overlayStop{})
		}
		for _, d := range g.Decisions {
			n++
			add(boardRow(rowStop(d), m.ring, focused, d, m.draftMark(d, boardState(d)), place, width), overlayStop{Dec: d, Group: g})
		}
	}
	if n == 0 {
		add(plain("  "+boardNothing, Style{Dim: true}), overlayStop{})
	}
	if len(ov.Calls) > 0 {
		add(boardHeading(boardCalls, width), overlayStop{})
		for _, c := range ov.Calls {
			add(boardRow(callStop(c.Decision), m.ring, focused, c.Decision, "", callPlace(c), width), overlayStop{Dec: c.Decision, Call: true})
		}
	}
	m.offRows(ov.Groups, width, add, nil, func(g OverlayGroup, d Decision) Line {
		return boardRow(rowStop(d), m.ring, focused, d, m.draftMark(d, ""), groupPlace(g), width)
	})
	return out
}

// rightRow is a row of the right-hand list: an optional glyph, the name cut
// to fit, and the count at the right edge.
func rightRow(glyph []Seg, name string, count []Seg, width int) Line {
	used := 0
	for _, s := range append(append([]Seg(nil), glyph...), count...) {
		used += DisplayWidth(s.Text)
	}
	name = CutToWidth(name, max(1, width-used-1))
	gap := max(1, width-used-DisplayWidth(name))
	segs := append(append([]Seg(nil), glyph...), Seg{Text: name}, Seg{Text: strings.Repeat(" ", gap)})
	return Line{Segs: append(segs, count...)}
}

// boardRight is the right-hand list in width columns: by project (◆ what
// needs the user, ○ Claude's calls) or by kind.
func (m OverlayModel) boardRight(width int) []Line {
	var ov Overlay
	if m.snap.Overlay != nil {
		ov = *m.snap.Overlay
	}
	if m.byKind {
		out := []Line{countsHeading("BY KIND", width)}
		counts := map[string]int{}
		for _, g := range counted(ov.Groups) {
			for _, d := range g.Decisions {
				counts[d.Impact]++
			}
		}
		for _, c := range ov.Calls {
			counts[c.Impact]++
		}
		for _, k := range impactOrder {
			if counts[k.impact] == 0 {
				continue
			}
			glyph, gs := impactGlyph(k.impact)
			out = append(out, rightRow([]Seg{{Text: glyph, Style: gs}}, " "+k.words, []Seg{{Text: fmt.Sprint(counts[k.impact])}}, width))
		}
		return out
	}
	out := []Line{countsHeading("BY PROJECT", width)}
	type tally struct{ need, calls int }
	var order []string
	counts := map[string]*tally{}
	count := func(project string) *tally {
		t := counts[project]
		if t == nil {
			t = &tally{}
			counts[project] = t
			order = append(order, project)
		}
		return t
	}
	for _, g := range counted(ov.Groups) {
		count(projectOf(g.Place)).need += len(g.Decisions)
	}
	for _, c := range ov.Calls {
		count(projectOf(c.Place)).calls++
	}
	for _, p := range order {
		t := counts[p]
		var segs []Seg
		if t.need > 0 {
			segs = append(segs, Seg{Text: fmt.Sprintf("◆%d", t.need), Style: Style{Colour: "you"}})
		}
		if t.calls > 0 {
			if len(segs) > 0 {
				segs = append(segs, Seg{Text: " "})
			}
			segs = append(segs, Seg{Text: fmt.Sprintf("○%d", t.calls), Style: Style{Colour: "success"}})
		}
		name := p
		if name == "" {
			name = "no project"
		}
		out = append(out, rightRow(nil, name, segs, width))
	}
	return out
}

// padTo is l with spaces after it to width columns.
func padTo(l Line, width int) Line {
	if w := DisplayWidth(l.Text()); w < width {
		l.Segs = append(append([]Seg(nil), l.Segs...), Seg{Text: strings.Repeat(" ", width-w)})
	}
	return l
}

// boardRoom is the rows the big picture's columns have under what the
// tab has to say.
func (m OverlayModel) boardRoom() int { return max(1, m.height-len(m.top())) }

// boardLines is the big picture drawn: what the tab has to say, then
// the two columns with the left one scrolled to the ring, filling
// the height.
func (m OverlayModel) boardLines() []Line {
	out := append([]Line(nil), m.top()...)
	room := m.boardRoom()
	lw, rw := m.boardColumns()
	left := window(m.boardBody().Lines, m.ring, room)
	right := m.boardRight(rw)
	rows := min(room, max(len(left), len(right)))
	for i := range rows {
		var l, r Line
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		joined := padTo(l, lw)
		joined.Segs = append(joined.Segs, Seg{Text: boardSep, Style: Style{Colour: "subtle"}})
		joined.Segs = append(joined.Segs, padTo(r, rw).Segs...)
		out = append(out, joined)
	}
	for len(out) < m.height {
		out = append(out, plain("", Style{}))
	}
	return out
}
