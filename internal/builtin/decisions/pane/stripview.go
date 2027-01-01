package pane

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The panel follows the window between sessions. Keep unfinished choices
// and the card preference with the session that owns them.
type stripSession struct {
	at   int
	sel  string
	card cardChoice
}

// The strip's tabs: one for each decision waiting on the user, a blocked one first
// and marked "waits", and this session's before the project's others'. Its lists are keys beside them (stripcaps.go).

// stripTabs are the decisions that wait on the user, those answered but not sent, and
// those on their way: the ones Claude is blocked on first, then in the order
// they were asked.
func stripTabs(all []Decision) []Decision {
	var out []Decision
	for _, d := range all {
		if waitsForUser(d) || !settledOverrule(d) && (d.Holding || len(readyOf([]Decision{d})) > 0) {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		bi, bj := out[i].Waiting == "blocked", out[j].Waiting == "blocked"
		if bi != bj {
			return bi
		}
		if a, b := out[i].From, out[j].From; a != nil || b != nil {
			switch {
			case a == nil || b == nil:
				return a == nil
			case a.Tab != b.Tab:
				return a.Order < b.Order
			}
		}
		return out[i].Number < out[j].Number
	})
	return out
}

func sameDecision(a, b Decision) bool { return a.Folder == b.Folder && a.ID == b.ID }

// stripHeader is the row of tabs, with where each tab is; no segments when there
// is nothing to show.
func (m Model) stripHeader() (Line, []tabSpan) {
	tabs := stripTabs(m.snap.Decisions)
	for i, d := range tabs {
		if h := m.holdOf(tabKey(d)); h != nil {
			tabs[i].sendsIn = secondsLeft(h.Until.Sub(timeNow()))
		}
	}
	if len(tabs) == 0 {
		if !m.onStripList() {
			return Line{}, nil
		}
		return m.nothingLine(), nil
	}
	at := m.stripAt
	if m.onStripList() {
		at = -1
	}
	lead, tail := m.tabEnds(len(tabs))
	x := DisplayWidth(Line{Segs: lead}.Text())
	room := m.width - x - DisplayWidth(Line{Segs: tail}.Text())
	whole, _ := tabRow(tabs, at, nil, allColumns, Line{})
	caps := m.listCaps(m.width - room + DisplayWidth(whole.Text()) + capsGap)
	if w := DisplayWidth(caps.Text()); w > 0 {
		room -= w + capsGap
	}
	row, spans := tabRow(tabs, at, nil, max(1, room), Line{})
	for i := range spans {
		spans[i].from += x
		spans[i].to += x
	}
	if x > 0 {
		// The keys go where they go with a box open too, as the tabs do.
		end := x + DisplayWidth(row.Text())
		spans = append(spans, tabSpan{0, x, m.stripAt - 1}, tabSpan{end, end + x, m.stripAt + 1})
	}
	row.Segs = append(append(lead, row.Segs...), tail...)
	return m.withCaps(row, caps), spans
}

// allColumns is a width no row of tabs reaches.
const allColumns = 99999

// The columns the row of tabs needs for its keys at each end, and to say which
// of the decisions is open.
const tabKeysFrom, tabCountFrom = 40, 60

// tabEnds is what stands each side of the tabs of n decisions: the keys that
// move between them, and which one is open. While h and l go elsewhere only the
// arrows show, in the same columns, so no tab moves under a click.
func (m Model) tabEnds(n int) (lead, tail []Seg) {
	if n < 2 || m.width < tabKeysFrom || m.height <= 1 {
		return nil, nil
	}
	_, typing := m.activeField()
	end := func(letter, arrow, towards, press string) (k, a Seg) {
		k, a = keyCap(m.cfg.moveKeys(letter, arrow)), Seg{Text: " " + towards + " ", Style: Style{Dim: true}}
		if m.blurred || typing || m.onStripList() {
			return Seg{Text: strings.Repeat(" ", DisplayWidth(k.Text))}, a
		}
		k.Press, a.Press = press, press
		return k, a
	}
	k, a := end("h", "←", "‹", "left")
	lead = []Seg{k, a}
	k, a = end("l", "→", "›", "right")
	tail = []Seg{a, k}
	if m.stripAt >= 0 && m.stripAt < n && m.width >= tabCountFrom {
		tail = append(tail, Seg{Text: fmt.Sprintf("  %d of %d", m.stripAt+1, n), Style: Style{Dim: true}})
	}
	return lead, tail
}

func tabKey(d Decision) string { return pendingKey(d.Folder, d.ID) }

// anyHolding reports whether a decision is in a running hold.
func anyHolding(all []Decision) bool {
	for _, d := range all {
		if d.Holding {
			return true
		}
	}
	return false
}

// stripPanel is the open decision as the shared renderer takes it.
func (m Model) stripPanel() panelView {
	v := m.panelBesides()
	v.CaseOnCard = m.caseOnCard()
	return v
}

// panelBesides is stripPanel without what the card shows, which goes by it.
func (m Model) panelBesides() panelView {
	d := m.dv.dec
	v := panelView{Folder: d.Folder, ID: d.ID, Picked: m.dv.highlight, Own: m.dv.own, Expanded: m.dv.expanded, Blurred: m.blurred, Call: m.dv.call}
	key, own := "", answerKey(d)
	if m.dv.call {
		own = overruleKey(d)
	}
	switch box := m.dv.box; {
	case box != nil:
		key = decisionBoxKey(d, *box)
		v.Box = box.kind
		if box.kind == "text" || box.kind == "overrule" {
			v.Box = "answer"
		}
		if box.kind == "condition" {
			v.Picked = box.option
		}
	case isAskKey(m.dv.ring):
		key, v.Box = m.dv.ring, "ask"
	}
	if key != "" {
		f := m.openField(key)
		v.field = &f
	}
	switch {
	case isEdit(d) && v.Box != "answer":
		v.text = closedText(d, m.openField(answerKey(d)))
	case isOrder(d):
		v.order, v.MoveKeys = m.orderNow(), m.cfg.moveWords()
	case v.Box != "answer":
		v.answer = m.drafts[own]
	}
	if v.Box != "ask" {
		v.ask = m.drafts[askKey(d)]
	}
	if draft := m.drafts[conditionField(v.Picked)+":"+pendingKey(d.Folder, d.ID)]; v.Picked > 0 && !isBlank(draft) {
		draft = strings.Join(strings.Fields(draft), " ")
		v.typed = &draft
	}
	return v
}

// stripOut is the open decision under the tabs.
func (m Model) stripOut() listOut {
	d := m.dv.dec
	out := listOut{Lines: questionLines(d, m.stripPanel(), m.questionWidth())}
	for i := range out.Lines {
		if out.Lines[i].Key == "box" {
			out.Lines[i].Key = m.ring()
		}
	}
	if d.State != "sent" || m.dv.call {
		n := choices(d)
		if n == 0 {
			out.Stops = []string{optKey(somethingElseNumber(d))}
		}
		for i := 1; i <= n; i++ {
			out.Stops = append(out.Stops, optKey(i))
		}
	}
	if len(out.Stops) > 0 {
		out.First = out.Stops[0]
	}
	return out
}

// noticeRows is the rows the notice takes in the strip.
func (m Model) noticeRows() int {
	if m.notice() != "" && m.height > 2 {
		return 1
	}
	return 0
}

// visibleBody is shared by drawing and hit testing so resizing or moving
// to a later option never makes a click select the wrong one.
func (m Model) visibleBody(out listOut) []Line {
	room := max(1, m.bodyRows()-len(out.Foot))
	if _, reading := m.listOpen(); reading && m.screen == screenSession {
		start := min(m.all.top, max(0, len(out.Lines)-room))
		return out.Lines[start:min(len(out.Lines), start+room)]
	}
	if m.cfg.Strip && m.screen == screenDecision {
		p := paneOf(spaced(out.Lines, room, questionGaps...), room)
		p.width = m.questionWidth()
		return p.draw(m.dv.top)
	}
	if m.screen == screenHeld {
		return paneOf(out.Lines, room).draw(m.heldTop)
	}
	if m.screen == screenDecision {
		return itemWindow(out.Lines, m.ring(), room)
	}
	return window(out.Lines, m.ring(), room)
}

// doubleClick is how soon after a click on Send another is the same one.
const doubleClick = 500 * time.Millisecond

func (m Model) stripClick(x, y int) (tea.Model, tea.Cmd) {
	if m.blurred { // InOut gives the strip the keys for it
		return m, nil
	}
	if x < 0 || x >= m.width || y < 0 || y >= m.height {
		return m, nil
	}
	switch k := pressAt(m.screenLines(), x, y); k {
	case "":
	case "u":
		return m.key(k) // the undo, over an open box too
	case "enter":
		// The next decision's Send can be where this one's was.
		if now := timeNow(); now.Sub(m.sentAt) < doubleClick {
			return m, nil
		} else {
			m.sentAt = now
		}
		return m.update(keyPress(k))
	default:
		return m.update(keyPress(k))
	}
	if m.height > 1 {
		y -= len(m.stripCardLines())
	}
	if y < 0 {
		return m, nil
	}
	if y == 0 {
		_, spans := m.stripHeader()
		for _, s := range spans {
			if x >= s.from && x < s.to {
				return m.selectTab(s.at).stripShow(), nil
			}
		}
		return m, nil
	}
	if _, typing := m.activeField(); typing && !m.editing() {
		return m, nil
	}
	y--
	if folded := m.foldedCard(); len(folded) > 0 {
		if y == 0 && !m.editing() {
			return m.key("m")
		}
		y--
	}
	y -= m.noticeRows()
	body := m.visibleBody(m.out())
	if y < 0 || y >= len(body) {
		return m, nil
	}
	l := body[y]
	switch m.screen {
	case screenCalls:
		if l.Key != "" {
			m.callsRing = l.Key
		}
	case screenSession:
		return m.listClick(l)
	case screenDecision:
		if l.TextRow > 0 && x < m.questionWidth() {
			if m.dv.dec.State == "sent" {
				return m, nil
			}
			return m.clickText(l, x), nil
		}
		if n := optOf(l.Name); n != 0 && x < m.questionWidth() {
			m = m.pickOption(n)
			if isOrder(m.dv.dec) {
				m.dv.drag = m.dv.dec.State != "sent"
				return m, nil
			}
			if n != somethingElseNumber(m.dv.dec) {
				return m, nil
			}
			if m.dv.call {
				return m.openCallKey("enter")
			}
			return m.choose(n)
		}
	}
	return m, nil
}

func (m Model) stripSend(refs []Ref) tea.Cmd {
	return m.act(Action{Do: "strip-send", Tab: m.snap.Tab.ID, Session: m.snap.Session, Decisions: refs})
}

// stripHints is the strip's keys, for InOut's bottom bar.
func (m Model) stripHints() []Hint {
	back := letter("esc", "back to Claude")
	if m.screen == screenSession {
		return m.listTabHints()
	}
	all := letter("D", "all decisions")
	var list []Hint
	if len(m.listed()) > 0 {
		list = append(list, letter("S", "this session's list"))
	}
	if m.screen == screenDecision {
		if box := m.dv.box; box != nil && box.kind == "withdraw" {
			return []Hint{enterHint("mark not needed"), letter("esc", "keep it")}
		}
		if _, typing := m.activeField(); typing {
			return []Hint{enterHint("send"), {Key: "shift+⏎", Label: "new line", Press: "shift+enter"}, letter("esc", "stop typing")}
		}
	}
	if m.screen == screenDecision && m.dv.call {
		return fitHints(append(append(m.undoHint(), m.openCallHints()...), all))
	}
	if m.screen == screenCalls {
		return m.escLeaves(append(m.undoHint(), keyHint(m.cfg.moveKeys("j/k", "↑/↓"), "calls"), enterHint("open"), letter("a", "agree"), letter("b", "back"), all))
	}
	hs := m.undoHint()
	if m.screen == screenDecision {
		d := m.dv.dec
		n := choices(d)
		if isOwn(d) {
			hs = append(hs, m.cfg.ownHints(d, mustPick(d, m.dv.highlight, m.dv.own, m.orderNow()))...)
		}
		if !isShort(d) && n > 0 && !isOwn(d) {
			hs = append(hs, keyHint(m.cfg.moveKeys("j/k", "↑/↓"), "options"))
		}
		if n > 0 && !isOwn(d) {
			hs = append(hs, pickHint(n))
		}
		if !isOwn(d) && !unpicked(d, m.dv.highlight, m.dv.own) {
			hs = append(hs, enterHint("send"))
		}
		if canCheck(d) {
			hs = append(hs, checkHint)
		}
		hs = append(append(hs, letter("t", "talk")), m.tabHint()...)
		switch m.cardPlace() {
		case cardFolded:
			hs = append(hs, letter("m", "show details"))
		case cardAbove, cardBeside:
			hs = append(hs, letter("m", "hide details"))
		}
	}
	if len(m.stripKeys()) > 1 {
		hs = append(hs, keyHint(m.cfg.moveKeys("h/l", "←/→"), "other decisions"))
	} else {
		hs = append(hs, list...)
	}
	// InOut's row holds eight, and x is the one to go without.
	if m.screen == screenDecision && canWithdraw(m.dv.dec) && len(hs) < 6 {
		hs = append(hs, letter("x", "not needed"))
	}
	return fitHints(append(hs, all, back))
}

// escLeaves is a list's hints, with esc's when there's no decision for it to go
// back to.
func (m Model) escLeaves(hs []Hint) []Hint {
	if len(m.stripKeys()) == 0 {
		hs = append(hs, letter("esc", "back to Claude"))
	}
	return hs
}

// fitHints is hs as InOut's row has room for: without the keys the strip shows
// itself, the ones most easily found first.
func fitHints(hs []Hint) []Hint {
	for _, press := range []string{"pick", "tab", "m"} {
		if len(hs) <= maxHints {
			break
		}
		hs = slices.DeleteFunc(hs, func(h Hint) bool { return h.Label == press || h.Press == press })
	}
	return hs
}

// tabHint is tab, on a decision that has something for it to show.
func (m Model) tabHint() []Hint {
	if len(restLines(m.dv.dec, m.caseOnCard(), m.questionWidth())) == 0 {
		return nil
	}
	return []Hint{moreHint(m.dv.expanded)}
}

// moreHint is tab, as each view says it.
func moreHint(expanded bool) Hint {
	if expanded {
		return letter("tab", "less")
	}
	return letter("tab", "more")
}
