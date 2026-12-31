package pane

import (
	"slices"
	"sort"
	"strings"
)

// panelBodyMin is the fewest rows the question keeps over the keys.
const panelBodyMin = 3

// answerParts is an open decision in the decisions tab, top to bottom: the
// project and session where the conversation would be, then what the session
// strip shows: the card, the tabs and the question, then the keys the bottom
// bar has no room for.
type answerParts struct {
	head, card, body []Line
	tabLine          Line
	tabs             []Decision
	spans            []tabSpan
	gap, room        int
	keyLines         []Line
	folded           bool // the boxes are a line each, for an order to have the room
}

// barFits is the width from which the bottom bar has room for all eight of an
// open decision's hints. It drops the last ones when it's short of room.
const barFits = 100

// panelKeys is the keys of an open decision that the bottom bar doesn't name,
// as it takes eight, and on a narrow screen those it drops too, so a click can
// do all a key can. The question's own buttons have enter, t, and c for words
// of the user's own. There are none while a box is open, as the keys are typed.
func (m OverlayModel) panelKeys(d Decision, g OverlayGroup, v panelView) []Hint {
	if v.Box != "" {
		return nil
	}
	settled := v.Done || v.Call
	var out []Hint
	add := func(key, label string) { out = append(out, letter(key, label)) }
	narrow := m.panelCols() < barFits
	if !settled && d.Kind != "question" && !isShort(d) && hasOption(d, v.Picked) && !unpicked(d, v.Picked, v.Own) {
		add("c", "condition")
	}
	if canWithdraw(d) && !settled {
		add("x", "not needed")
	}
	if canCheck(d) && !settled {
		out = append(out, checkHint)
	}
	out = append(out, moreHint(v.Expanded))
	if narrow {
		if !isShort(d) {
			add("m", "details")
		}
		if g.Session != "" && !g.Closed {
			add("o", "session")
		}
	}
	add("p", "pane")
	return out
}

func (m OverlayModel) answerLayout(d Decision, g OverlayGroup, v panelView, height int) answerParts {
	width := m.panelCols()
	height = max(1, height)
	v = m.asGiven(v, d)
	var a answerParts
	if height >= 18 {
		a.head = answerSummaries(d, g, width)
		if len(a.head) > height/3 {
			a.head = a.head[:height/3]
		}
	}
	tabs, sel := answerTabs(d, g)
	a.tabs = tabs
	const back = "back to the list"
	for _, room := range []int{width, DisplayWidth("esc " + back)} { // a cap, else the bare key
		a.tabLine, a.spans = tabRow(tabs, sel, nil, width, keyLine([]Hint{letter("esc", back)}, room))
		if strings.HasSuffix(a.tabLine.Text(), back) {
			break
		}
	}
	var foot []Line
	a.body, foot = splitFoot(questionLines(d, m.withField(v), width))
	a.body = append(a.body, m.givenRecord(width)...)
	if v.Done || v.Call {
		d.Waiting = "" // nor is Claude, any more
	}
	tight := len(a.body)
	if isOrder(d) {
		tight = m.orderRows(d, v, width)
	}
	if height >= 18 && !slices.Contains(m.hideCard, g.Session) {
		a.card = cardBox(d, width, height-len(a.head)-1-min(tight, height/3), false, !v.Expanded)
	}
	available := max(1, height-len(a.head)-len(a.card)-1)
	if isEdit(d) && len(a.head) > 0 && tight > available {
		// A long text needs the rows more than the session's card does.
		available += len(a.head)
		a.head = nil
	}
	if isOrder(d) && !v.Expanded && !v.Done && !v.Call && len(a.head)+len(a.card) > 0 && tight+3 > available { // its buttons and two rows of keys
		a.folded = true
		if len(a.card) > 0 {
			a.card = foldedLine("details", width)
		}
		if len(a.head) > 0 { // in the card's place, so no gap comes between them
			a.head, a.card = nil, append(foldedLine(joinPlace(projectName(d, g), groupLabel(g)), width), a.card...)
		}
		available = max(1, height-len(a.head)-len(a.card)-1)
	}
	if available > 1 {
		a.keyLines = foot
		available -= len(foot)
	}
	closed := v
	if len(foot) > 0 && v.Box == "answer" {
		closed.Box = ""
	}
	keys := m.panelKeys(d, g, closed)
	if b := questionButtons(d, v)[0]; len(keys) > 0 && b.press == "enter" && len(foot) == 0 && len(a.body) > available-1 {
		// The button itself can be out of view.
		keys = append([]Hint{{Key: b.key, Label: strings.ToLower(b.words), Press: b.press}}, keys...)
	}
	if rows := keyRows(keys, width); len(rows) > 0 && available >= len(rows)+panelBodyMin {
		if closed.Box != v.Box {
			rows = make([]Line, len(rows)) // an edit's text stays put as it opens
		}
		a.keyLines = append(a.keyLines, rows...)
		available -= len(rows)
	}
	a.body = spaced(a.body, available, questionGaps...)
	a.room = min(available, max(len(a.body), height/3))
	a.gap = available - a.room
	return a
}

// orderRows is the most rows an open order takes: whichever item the user is on,
// wherever they've moved, and with no box open. So nothing the user does with it folds
// or unfolds what's above.
func (m OverlayModel) orderRows(d Decision, v panelView, width int) int {
	v.Box = ""
	v = m.withField(v)
	v.ask = "" // a question being typed to Claude has a line once its box is closed
	body, _ := splitFoot(questionLines(d, v, width))
	rows := len(m.givenRecord(width))
	for _, l := range body {
		if l.Name != headRow && optOf(l.Name) == 0 {
			rows++
		}
	}
	// An item with its arrows, and where it was: the widest orderTags are.
	tags := DisplayWidth("  was 9   ▲   ▼ ")
	for _, item := range d.Items {
		rows += max(1, len(wrapLines(item, max(8, width-DisplayWidth("› 1 ")-tags))))
	}
	head := 0
	for _, note := range ownNotes(d) {
		n := 1
		if DisplayWidth(d.Title)+DisplayWidth(note)+3 > width {
			n = len(wrapped(d.Title, 0, width, Style{}, "")) + len(wrapped(note, 2, width, Style{}, ""))
		}
		head = max(head, n)
	}
	return rows + head
}

// folds is whether d's boxes are a line each unless tab has shown them.
func (m OverlayModel) folds(d Decision, g OverlayGroup, v panelView) bool {
	v.Expanded = false
	return m.answerLayout(d, g, v, m.height-len(m.top())).folded
}

// foldedLine is a box folded to what it's about and the key that shows it.
func foldedLine(what string, width int) []Line {
	key := keyCap("tab")
	key.Press = "tab"
	name := CutToWidth("▸ "+what, max(1, width-1-DisplayWidth(key.Text)))
	return []Line{{Segs: []Seg{{Text: name, Style: Style{Dim: true}}, {Text: " "}, key}}}
}

// orderShown is the items an order shows when it opens, or all it has if that's
// fewer.
const orderShown = 5

// showItems is v scrolled so the item the user is on is in view, with as many of the
// others round it as make orderShown.
func (m OverlayModel) showItems(v panelView) panelView {
	d, _, ok := m.panelDecision()
	if !ok || !isOrder(d) || v.Expanded || v.Box != "" {
		return v
	}
	body, h := m.panelBody(v)
	n := len(d.Items)
	first := min(max(1, v.Picked), max(1, n-orderShown+1))
	for _, at := range []int{min(n, first+orderShown-1), first, v.Picked} {
		if i := slices.IndexFunc(body, func(l Line) bool { return l.Item && l.Key == optKey(at) }); i >= 0 {
			v = showLine(v, i, body, h)
		}
	}
	return v
}

// itemsInView is showItems on the open decision.
func (m OverlayModel) itemsInView() OverlayModel {
	if m.panel != nil {
		v := m.showItems(*m.panel)
		m.panel = &v
	}
	return m
}

// answerTabs is the open decision's session's tabs, in the strip's order, and
// which one is open.
func answerTabs(d Decision, g OverlayGroup) ([]Decision, int) {
	var tabs []Decision
	for _, t := range g.Decisions {
		if sameDecision(d, t) || waitsForUser(t) && t.State != "clarity-check" {
			tabs = append(tabs, t)
		}
	}
	sort.SliceStable(tabs, func(i, j int) bool {
		bi, bj := tabs[i].Waiting == "blocked", tabs[j].Waiting == "blocked"
		if bi != bj {
			return bi
		}
		return tabs[i].Number < tabs[j].Number
	})
	return tabs, slices.IndexFunc(tabs, func(t Decision) bool { return sameDecision(d, t) })
}

// groupLabel is how a session is named: its key and name.
func groupLabel(g OverlayGroup) string {
	name := g.Name
	if g.Tab.Key == "main" {
		name = strings.TrimPrefix(name, "main ")
	}
	if key := g.Tab.Key; key != "" && key != "main" && !strings.HasPrefix(name, key+" ") && name != key {
		name = strings.TrimSpace(key + " " + name)
	}
	return name
}

// crumb is where the open decision is, "" on the list.
func (m OverlayModel) crumb() string {
	d, g, ok := m.panelDecision()
	if !ok {
		return ""
	}
	return "Global › Decisions › " + groupLabel(g) + " › " + d.ID
}
