package pane

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/builtin/decisions/kinds"
)

// An edit and an order: the kinds whose answer the user makes out of what Claude gave.
// An edit is a box with Claude's draft already in it, kept as the answer box
// is. An order is rows the user moves, with the order so far kept as a draft of its
// own, so each view and a program that starts again has it.

func isEdit(d Decision) bool  { return d.Kind == kinds.Edit }
func isOrder(d Decision) bool { return d.Kind == kinds.Order && len(d.Items) > 0 }
func isOwn(d Decision) bool   { return isEdit(d) || isOrder(d) }

// typedOnly is a decision with no numbered rows, only a box.
func typedOnly(d Decision) bool { return d.Kind == "question" || isEdit(d) }

// nothingToSend is enter on an edit the user has emptied.
const nothingToSend = "There's no text to send. esc puts Claude's draft back."

// before is what the user did with d last: the answer it has, the one taken back, or
// the one it had before it was opened again.
func before(d Decision) Answer {
	switch {
	case d.Answer != nil:
		return *d.Answer
	case d.TakenBack != nil:
		return *d.TakenBack
	case d.ReopenedBy != nil && d.ReopenedBy.Was != nil:
		return *d.ReopenedBy.Was
	}
	return Answer{}
}

// startText is the text an edit opens on: the user's own from before, or what they
// had typed when they sent Claude's and took it back, else Claude's draft.
func startText(d Decision) string {
	a := before(d)
	if d.Answer == nil && a.Kept != "" {
		return a.Kept
	}
	if a.Option == nil && a.Text != "" {
		return a.Text
	}
	return d.Draft
}

// settled is whether the user can't change what they did with d any more, so what is
// typed on it isn't drawn as its answer.
func settled(d Decision) bool { return d.State == "sent" || d.Holding || isHidden(d) }

// editRows is the most rows an edit's box grows to. The view it's in scrolls,
// not the box, so what is round it stays where it was.
const editRows = 1000

// editBox is the box an edit's text is in, holding typed, or where it starts
// with none.
func editBox(d Decision, typed string) field {
	f := newField("")
	f.ta.MaxHeight = editRows
	f.start = startText(d)
	f.ta.SetValue(f.start)
	f.from = f.text()
	if typed != "" {
		f.ta.SetValue(typed)
	}
	f.ta.MoveToBegin()
	return f
}

// draft is the text to keep as f's draft: none for an edit as it started.
func (f field) draft() string {
	if f.from != "" && f.text() == f.from {
		return ""
	}
	return f.text()
}

// stale is whether f is an edit's box from before its text was changed by an
// answer, with nothing typed in it since.
func (f field) stale(d Decision) bool { return isEdit(d) && f.start != startText(d) && f.draft() == "" }

// emptied is an edit's box with everything taken out of it.
func (f field) emptied() bool { return f.from != "" && isBlank(f.text()) && len(f.images) == 0 }

// keptBox is an edit's box on what the user had typed before they sent Claude's text.
// It isn't a change to the answer until they type in it.
func keptBox(d Decision) field {
	f := editBox(d, d.Answer.Kept)
	f.from = f.text()
	return f
}

func hasKept(d Decision) bool { return d.Answer != nil && d.Answer.Kept != "" }

// closedText is an edit's box to draw while the keys aren't in it: no cursor,
// and the text it starts on when the user emptied it or typed nothing.
func closedText(d Decision, f field) *field {
	if f.emptied() || settled(d) || f.draft() == "" {
		f = editBox(d, "")
	}
	f.ta.Blur()
	return &f
}

// cursorRow is the row of f the cursor is on, drawn as lines draws it.
func (f field) cursorRow(label string, room int) int {
	if c := f.sized(label, room).ta.Cursor(); c != nil {
		return c.Position.Y
	}
	return 0
}

// cursorTo is f with its cursor at column x of row y, as lines draws it.
func (f field) cursorTo(label string, room, x, y int) field {
	f = f.sized(label, room)
	f.ta.MoveToBegin()
	for range y {
		f.ta.CursorDown()
	}
	info := f.ta.LineInfo()
	line := []rune(strings.Split(f.text(), "\n")[f.ta.Line()])
	at, end := info.StartColumn, min(len(line), info.StartColumn+info.Width)
	if info.RowOffset+1 < info.Height {
		end-- // the end of a wrapped row is the start of the next
	}
	for x -= DisplayWidth(label); at < end; at++ {
		if x -= DisplayWidth(string(line[at])); x < 0 {
			break
		}
	}
	f.ta.SetCursorColumn(at)
	return f
}

// ownAnswer is what the user did with an edit or an order, for the snapshot drawn until
// serve says the same.
func ownAnswer(d Decision, a Action) Answer {
	out := Answer{Text: a.Text, Kept: a.Kept}
	switch {
	case isEdit(d):
		out.Text = kinds.Edited(d.Draft, a.Text)
		out.Says = kinds.SaysEdit(d.Draft, out.Text)
	case isOrder(d) && kinds.IsOrder(a.Order, len(d.Items)):
		out.Order, out.Text, out.Says = a.Order, kinds.OrderText(d.Items, a.Order), kinds.SaysOrder(a.Order)
	}
	return out
}

// The order so far.

// orderBox is the name the order so far is kept under.
const orderBox = "order"

func orderKey(d Decision) string { return orderBox + ":" + pendingKey(d.Folder, d.ID) }

// startOrder is the order an order opens on, as startText is for an edit.
func startOrder(d Decision) []int {
	a := before(d)
	if kept := kinds.OrderFrom(a.Kept, len(d.Items)); d.Answer == nil && kept != nil {
		return kept
	}
	if kinds.IsOrder(a.Order, len(d.Items)) {
		return a.Order
	}
	return kinds.Suggested(len(d.Items))
}

// orderOf is the order kept as draft, or the one d opens on.
func orderOf(d Decision, draft string) []int {
	if out := kinds.OrderFrom(draft, len(d.Items)); out != nil && !settled(d) {
		return out
	}
	return slices.Clone(startOrder(d))
}

// orderDraft is order as it's kept, "" when it's the one d opens on.
func orderDraft(d Decision, order []int) string {
	if slices.Equal(order, startOrder(d)) {
		return ""
	}
	return kinds.OrderWords(order)
}

// movedTo is order with the item at row from (from 1) at row to.
func movedTo(order []int, from, to int) []int {
	n := order[from-1]
	return slices.Insert(slices.Delete(slices.Clone(order), from-1, from), to-1, n)
}

// moveBy is how far k moves an item: up, down, or 0 for any other key.
func (c Config) moveBy(k string) int {
	switch k {
	case c.vi("K"), "shift+up":
		return -1
	case c.vi("J"), "shift+down":
		return 1
	}
	return 0
}

// Drawing.

// ownNote is what the header says after the title of an edit or an order.
func ownNote(d Decision, v panelView) string {
	switch {
	case v.Box == "answer":
		return "your text"
	case isEdit(d) && v.text != nil && v.text.draft() != "", isOrder(d) && orderDraft(d, v.orderOf(d)) != "":
		return noteChanged
	case d.Answer != nil && d.Answer.Says != "":
		return "your answer: " + d.Answer.Says
	case mustPick(d, v.Picked, v.Own, v.orderOf(d)) && !v.Blurred:
		return noteMustPick
	case before(d).Says != "":
		return noteBefore
	case isEdit(d):
		return "correct Claude's draft, or send it as written"
	}
	return noteOrder
}

const (
	noteChanged  = "changed, not sent yet"
	noteMustPick = "a sends Claude's order · enter sends yours once you've picked or moved one"
	noteBefore   = "your answer from before"
	noteOrder    = "put these in your order"
)

// ownNotes is all that ownNote can say of an order while it's open.
func ownNotes(d Decision) []string {
	out := []string{noteChanged, noteBefore, noteOrder}
	if unpicked(d, 1, 0) {
		out = append(out, noteMustPick)
	}
	if d.Answer != nil {
		out = append(out, "your answer: "+d.Answer.Says)
	}
	return out
}

// mustPick is unpicked for an order, where an item moved is as good as a pick.
func mustPick(d Decision, picked, own int, order []int) bool {
	return isOrder(d) && unpicked(d, picked, own) && orderDraft(d, order) == ""
}

func (v panelView) orderOf(d Decision) []int {
	if v.order != nil {
		return v.order
	}
	return startOrder(d)
}

// editIndent is how far in an edit's text sits.
const editIndent = 2

func editRoom(width int) int { return max(1, width-editIndent) }

// editLines is an edit's text, in the box or as the box would have it, so
// nothing moves as it opens.
func editLines(d Decision, v panelView, width int) []Line {
	open := v.Box == "answer"
	var f field
	switch {
	case open && v.field != nil:
		f = *v.field
	case v.text != nil:
		f = *v.text
	default:
		f = *closedText(d, editBox(d, ""))
	}
	st, name := Style{}, optKey(1)
	if open {
		st.Colour = "suggestion"
	}
	var out []Line
	for i, row := range f.lines(boxPrompt, editRoom(width), false) {
		l := Line{Name: name, TextRow: i + 1, Segs: []Seg{{Text: strings.Repeat(" ", editIndent)}}}
		if open {
			name = "" // one zone would light up under the pointer as the user types
		}
		for _, s := range row {
			l.Segs = append(l.Segs, Seg{Text: s.Text, Style: st})
		}
		out = append(out, l)
	}
	out[0].Key = optKey(1)
	if open {
		out[min(f.cursorRow(boxPrompt, editRoom(width)), len(out)-1)].Key = "box"
	}
	return out
}

// orderTags is what follows the item at row at: where Claude had it, once
// it has moved, and on the row the user is on the arrows that move it.
func orderTags(order []int, at int, on bool) []Seg {
	var tags []Seg
	if n := order[at-1]; slices.Contains(kinds.Moved(order), n) {
		tags = append(tags, Seg{Text: "  was " + strconv.Itoa(n), Style: Style{Dim: true}})
	}
	if !on {
		return tags
	}
	arrow := func(text, press string, works bool) Seg {
		if !works {
			return Seg{Text: text, Style: Style{Dim: true}}
		}
		return Seg{Text: text, Style: Style{Colour: "suggestion", Fill: fillCap}, Press: press}
	}
	return append(tags, Seg{Text: "  "}, arrow(" ▲ ", "shift+up", at > 1), Seg{Text: " "}, arrow(" ▼ ", "shift+down", at < len(order)))
}

func hasItem(lines []Line) bool {
	return slices.ContainsFunc(lines, func(l Line) bool { return l.Item })
}

// saysAbove is whether the first of rows rows says how many lines are above,
// with body scrolled to start: when that hides an order's item. With fewer
// than three rows it would leave none for the item the user is on.
func saysAbove(body []Line, start, rows int) bool {
	return rows >= 3 && start > 0 && start < len(body) && hasItem(body[:start+1])
}

// itemsHidden is shown with its first row ending in how many of an order's items
// are out of view above and below, for where there's no row to spare for that.
func itemsHidden(above, shown, below []Line, width int) []Line {
	count := func(lines []Line) (n int) {
		for _, l := range lines {
			if l.Item {
				n++
			}
		}
		return n
	}
	var says []string
	if n := count(above); n > 0 {
		says = append(says, "↑ "+strconv.Itoa(n))
	}
	if n := count(below); n > 0 {
		says = append(says, "↓ "+strconv.Itoa(n))
	}
	if len(says) == 0 || len(shown) == 0 {
		return shown
	}
	text := "  " + strings.Join(says, " ") + " more"
	shown = slices.Clone(shown)
	l := shown[0]
	for n := len(l.Segs); n > 0 && isBlank(l.Segs[n-1].Text); n-- {
		l.Segs = l.Segs[:n-1] // blank to the edge
	}
	l = cutLine(l, max(0, width-DisplayWidth(text)))
	l.Segs = append(slices.Clone(l.Segs), Seg{Text: text, Style: Style{Dim: true}})
	shown[0] = l
	return shown
}

// ownButtons is what the user can do with an edit or an order. An edit's open box has
// Send, as the mouse has no enter.
func ownButtons(d Decision, v panelView) []button {
	key := func(k string) string {
		if v.Blurred {
			return ""
		}
		return k
	}
	talk := button{"Talk", key("t"), "t"}
	switch {
	case v.Done || d.State == "sent" || v.Blurred:
		return []button{talk}
	case v.Box == "answer":
		return []button{{"Send", "⏎", "enter"}}
	case v.Box != "":
		return []button{{"Talk", "", "t"}}
	case isEdit(d):
		return []button{{"Edit", "e", "e"}, {"Send as written", "a", "a"}, talk}
	}
	bs := []button{{"Send this order", "⏎", "enter"}, {"Claude's order", "a", "a"}, talk}
	if mustPick(d, v.Picked, v.Own, v.orderOf(d)) {
		bs = bs[1:]
	}
	return bs
}

// ownFoot is the row of an edit's or an order's buttons and keys. It stays in
// view however long the text is.
func ownFoot(d Decision, v panelView, count string, width int) Line {
	keys := ""
	switch {
	case v.Blurred || v.Done || d.State == "sent":
	case v.Box == "answer":
		keys = "  shift+⏎ new line · esc stop typing"
	case v.Box == "" && isOrder(d):
		keys = "  " + v.MoveKeys
	}
	l := buttonRow(ownButtons(d, v), []Seg{{Text: keys + count, Style: Style{Dim: true}}}, width)
	l.Name, l.Foot = actsRow, true
	return l
}

// moveWords is the keys that pick and move an order's items.
func (c Config) moveWords() string {
	return c.moveKeys("j/k", "↑/↓") + " pick · " + c.moveKeys("J/K", "shift+↑/↓") + " move"
}

// splitFoot is lines without the row that stays in view at the bottom, and
// that row.
func splitFoot(lines []Line) (body, foot []Line) {
	if n := len(lines); n > 0 && lines[n-1].Foot {
		return lines[:n-1], lines[n-1:]
	}
	return lines, nil
}

// ownHints is the keys of an edit or an order, for InOut's bottom bar.
func (c Config) ownHints(d Decision, mustPick bool) []Hint {
	if isEdit(d) {
		return []Hint{letter("e", "edit"), letter("a", "send as written")}
	}
	hs := []Hint{keyHint(c.moveKeys("j/k", "↑/↓"), "pick"), keyHint(c.moveKeys("J/K", "shift+↑/↓"), "move")}
	if !mustPick {
		hs = append(hs, enterHint("send"))
	}
	return append(hs, letter("a", "Claude's order"))
}

// The strip and the docked pane.

// orderNow is the open decision's order so far.
func (m Model) orderNow() []int { return orderOf(m.dv.dec, m.drafts[orderKey(m.dv.dec)]) }

// moveItem is the item the user is on moved to row to, with the user still on it.
func (m Model) moveItem(to int) Model {
	d := m.dv.dec
	if n := len(d.Items); m.dv.highlight < 1 || m.dv.highlight > n || to < 1 || to > n {
		return m
	}
	m = m.setDraft(orderKey(d), orderDraft(d, movedTo(m.orderNow(), m.dv.highlight, to)), nil)
	return m.pickOption(to)
}

// openEdit is an edit with the keys in its text.
func (m Model) openEdit() Model {
	d := m.dv.dec
	if m.openField(answerKey(d)).emptied() {
		m = m.dropField(answerKey(d))
	}
	if hasKept(d) && m.drafts[answerKey(d)] == "" {
		m = m.keepField(answerKey(d), keptBox(d))
	}
	m = m.highlightOption(1)
	m.dv.box = &answerBox{kind: "text", option: 1}
	return m
}

// saveOwn is the answer a to an edit or an order, saved.
func (m Model) saveOwn(a Action) (tea.Model, tea.Cmd) {
	d := m.dv.dec
	a.Do, a.Folder, a.ID = "text", d.Folder, d.ID
	return m.save(d, 0, ownAnswer(d, a), a)
}

// orderNote is the docked pane's line under an order that has an answer.
func orderNote(d Decision, order []int) string {
	switch {
	case d.Answer == nil:
		return ""
	case !settled(d) && orderDraft(d, order) != "":
		return unsaved
	case !settled(d) && d.Answer.Kept != "":
		return "✓ your answer: " + d.Answer.Says + " · e brings back the order you had"
	}
	return "✓ your answer: " + d.Answer.Says
}

// unsaved is said of a saved answer with something else typed or moved since.
const unsaved = "changed, not saved"

// ownKey is a key on an open edit or order. ok is false for one that does what
// it does on any decision.
func (m Model) ownKey(k string) (next tea.Model, cmd tea.Cmd, ok bool) {
	d := m.dv.dec
	digit := len(k) == 1 && k >= "0" && k <= "9"
	if d.State == "sent" || m.dv.call {
		return m, nil, digit || k == "a" || k == "c" || k == "e" || k == "enter"
	}
	by := m.cfg.moveBy(k)
	switch {
	case isEdit(d) && (k == "e" || k == "c" || k == "enter"):
		return m.openEdit(), nil, true
	case isEdit(d) && k == "a":
		next, cmd = m.saveOwn(Action{Text: d.Draft, Kept: keptText(d, m.openField(answerKey(d)))})
		return next, cmd, true
	case isEdit(d):
		return m, nil, digit
	case by != 0:
		return m.moveItem(m.dv.highlight + by), nil, true
	case k == "e":
		if kept := kinds.OrderFrom(keptBefore(d), len(d.Items)); kept != nil {
			m = m.setDraft(orderKey(d), orderDraft(d, kept), nil)
		}
		return m, nil, true
	case k == "a":
		next, cmd = m.saveOwn(Action{Order: kinds.Suggested(len(d.Items)), Kept: keptOrder(d, m.orderNow())})
		return next, cmd, true
	case k == "enter":
		if m.dv.onWent() || mustPick(d, m.dv.highlight, m.dv.own, m.orderNow()) {
			return m, nil, true // the header says what to press
		}
		next, cmd = m.saveOwn(Action{Order: m.orderNow()})
		return next, cmd, true
	case digit:
		if n := int(k[0] - '0'); n >= 1 && n <= len(d.Items) {
			m = m.pickOption(n)
		}
		return m, nil, true
	}
	return m, nil, k == "c"
}

// clickText puts the cursor where the user clicked in an edit's text, opening it.
func (m Model) clickText(l Line, x int) Model {
	if m.dv.box == nil {
		m = m.openEdit()
	}
	key := answerKey(m.dv.dec)
	return m.keepField(key, m.openField(key).cursorTo(boxPrompt, editRoom(m.questionWidth()), x-editIndent, l.TextRow-1))
}

// editing is whether the keys are in an edit's text.
func (m Model) editing() bool {
	return m.screen == screenDecision && isEdit(m.dv.dec) && m.dv.box != nil && m.dv.box.kind == "text"
}

// lineAt is what the open decision has at row y of the strip.
func (m Model) lineAt(y int) (Line, bool) {
	if m.height > 1 {
		y -= len(m.stripCardLines())
	}
	y -= 1 + len(m.foldedCard()) + m.noticeRows()
	body := m.visibleBody(m.out())
	if y < 0 || y >= len(body) {
		return Line{}, false
	}
	return body[y], true
}

// dragged is an order's item following the pointer. It only ever goes the way
// the pointer does, or two items of different heights would swap for ever.
func (m Model) dragged(y int) Model {
	l, ok := m.lineAt(y)
	if to := optOf(l.Name); ok && follows(m.dv.highlight, to, y-m.dv.dragY) {
		m = m.moveItem(to)
	}
	m.dv.dragY = y
	return m
}

func follows(from, to, by int) bool { return to > 0 && (by < 0 && to < from || by > 0 && to > from) }

// The decisions tab.

func (m OverlayModel) orderNow(d Decision) []int { return orderOf(d, m.drafts[orderBox]) }

func (m OverlayModel) moveItem(d Decision, v panelView, to int) (OverlayModel, panelView) {
	if n := len(d.Items); v.Picked < 1 || v.Picked > n || to < 1 || to > n {
		return m, v
	}
	m = m.keepField(orderBox, newField(orderDraft(d, movedTo(m.orderNow(d), v.Picked, to))))
	return m, m.pick(v, to)
}

func (m OverlayModel) openEdit(v panelView) (OverlayModel, panelView) {
	if m.openField("answer").emptied() {
		m = m.dropField("answer")
	}
	if d, _, _ := m.panelDecision(); hasKept(d) && m.drafts["answer"] == "" {
		m = m.keepField("answer", keptBox(d))
	}
	v = m.openBox(v, "answer")
	v.Draft = m.openField("answer").text()
	return m, v
}

// ownKey is as Model's.
func (m OverlayModel) ownKey(d Decision, v panelView, k string) (tea.Model, tea.Cmd, bool) {
	if v.Done || v.Call {
		return m, nil, false
	}
	send := func(a Action) (tea.Model, tea.Cmd, bool) {
		a.Do, a.Folder, a.ID = "answer-send", d.Folder, d.ID
		next, cmd := m.sendAnswer(d, v, a)
		return next, cmd, true
	}
	by, n := m.cfg.moveBy(k), len(d.Items)
	digit := len(k) == 1 && k >= "0" && k <= "9"
	switch {
	case isEdit(d) && (k == "e" || k == "c" || k == "enter"):
		m, v = m.openEdit(v)
	case isEdit(d) && k == "a":
		return send(Action{Text: d.Draft, Kept: keptText(d, m.openField("answer"))})
	case isEdit(d) && (k == m.cfg.vi("j") || k == m.cfg.vi("k")):
		// It has no rows to move through, only text to read.
		body, h := m.panelBody(v)
		step := 1
		if k == "k" {
			step = -1
		}
		v.Follow = false
		v = scrollTo(v, v.Scroll+step, body, h)
	case isEdit(d):
		return m, nil, digit
	case by != 0:
		m, v = m.moveItem(d, v, v.Picked+by)
	case k == "up":
		v = m.pick(v, max(1, v.Picked-1))
	case k == "down":
		v = m.pick(v, min(n, v.Picked+1))
	case digit && k != "0" && int(k[0]-'0') <= n:
		v = m.pick(v, int(k[0]-'0'))
	case k == "a":
		return send(Action{Order: kinds.Suggested(n), Kept: keptOrder(d, m.orderNow(d))})
	case k == "enter":
		if !mustPick(d, v.Picked, v.Own, m.orderNow(d)) {
			return send(Action{Order: m.orderNow(d)})
		}
	case k == "c" || digit:
	default:
		return m, nil, false
	}
	m.panel = &v
	return m, nil, true
}

// keptText is the text f shows when it isn't what Claude wrote, for a to keep,
// or what is kept already.
func keptText(d Decision, f field) string {
	if text := f.sendText(); !f.emptied() && kinds.Edited(d.Draft, text) != d.Draft {
		return text
	}
	return keptBefore(d)
}

func keptBefore(d Decision) string {
	if d.Answer == nil {
		return ""
	}
	return d.Answer.Kept
}

func keptOrder(d Decision, order []int) string {
	if slices.Equal(order, kinds.Suggested(len(order))) {
		return keptBefore(d)
	}
	return kinds.OrderWords(order)
}

// clickText is as Model's, on a row of the panel's body.
func (m OverlayModel) clickText(v panelView, l Line, x int) OverlayModel {
	if v.Box != "answer" {
		v.Box, v.Draft = "", ""
		m, v = m.openEdit(v)
	}
	m = m.keepField("answer", m.openField("answer").cursorTo(boxPrompt, editRoom(m.panelCols()), x-editIndent, l.TextRow-1))
	v = m.showBox(v)
	m.panel = &v
	return m
}

// dragging is whether the user is holding an order's item.
func (m OverlayModel) dragging() bool { return m.panel != nil && m.panel.drag }

// dragged is as Model's, y being a row of the view.
func (m OverlayModel) dragged(y int) OverlayModel {
	d, g, ok := m.panelDecision()
	if !ok || !isOrder(d) {
		return m
	}
	v := *m.panel
	a := m.answerLayout(d, g, v, m.height-len(m.top()))
	v = scrollTo(v, v.Scroll, a.body, a.room)
	row := y - len(m.top()) - len(a.head) - a.gap - len(a.card) - 1
	if i := v.Scroll + row; row >= 0 && row < a.room && i < len(a.body) {
		if to := optOf(a.body[i].Name); follows(v.Picked, to, y-v.dragY) {
			m, v = m.moveItem(d, v, to)
		}
	}
	v.dragY = y
	m.panel = &v
	return m
}

func (m OverlayModel) dropped() OverlayModel {
	if m.dragging() {
		v := *m.panel
		v.drag = false
		m.panel = &v
	}
	return m
}
