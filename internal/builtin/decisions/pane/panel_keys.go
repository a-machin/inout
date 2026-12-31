package pane

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// The floating panel's state and keys: finding its
// decision in each snapshot, scrolling, its boxes and what each key sends.
// panel.go draws it.

// panelDecision is the decision the panel is on and its group, found in
// the snapshot by folder and id.
func (m OverlayModel) panelDecision() (Decision, OverlayGroup, bool) {
	if m.panel == nil {
		return Decision{}, OverlayGroup{}, false
	}
	if m.have && m.snap.Overlay != nil {
		for _, g := range m.snap.Overlay.Groups {
			for _, d := range g.Decisions {
				if d.Folder == m.panel.Folder && d.ID == m.panel.ID {
					return d, g, true
				}
			}
		}
	}
	if m.given != nil && sameDecision(m.given.Decision, Decision{Folder: m.panel.Folder, ID: m.panel.ID}) {
		return m.given.Decision, m.givenGroup(), true
	}
	return Decision{}, OverlayGroup{}, false
}

// panelCols is the columns the panel draws in.
func (m OverlayModel) panelCols() int { return max(1, m.width) }

// panelBody is the panel's body for v as it would draw now, and the rows
// it has.
func (m OverlayModel) panelBody(v panelView) ([]Line, int) {
	d, g, ok := m.panelDecision()
	h := m.height - len(m.top())
	if !ok {
		return nil, h
	}
	a := m.answerLayout(d, g, v, h)
	return a.body, a.room
}

// lastScroll is the furthest the panel scrolls: to the body's last page.
func lastScroll(body []Line, h int) int { return max(0, len(body)-max(1, h)) }

// scrollTo is v scrolled to line at, kept within the body.
func scrollTo(v panelView, at int, body []Line, h int) panelView {
	v.Scroll = min(max(0, at), lastScroll(body, h))
	return v
}

// showLine is v scrolled as little as it takes to put body line i on
// screen, between the "▲ more" row, when there is one, and the "▼ more" row.
func showLine(v panelView, i int, body []Line, h int) panelView {
	shown := max(1, h-1)
	switch {
	case i < v.Scroll:
		v.Scroll = i
	case i >= v.Scroll+shown:
		v.Scroll = i - shown + 1
	}
	if i == v.Scroll && saysAbove(body, i, h) {
		v.Scroll--
	}
	return scrollTo(v, v.Scroll, body, h)
}

// showBox is v scrolled to put its open box's cursor line on screen.
func (m OverlayModel) showBox(v panelView) panelView {
	body, h := m.panelBody(v)
	for i, l := range body {
		if l.Key == "box" {
			return showLine(v, i, body, h)
		}
	}
	return v
}

// panelAtEnd is whether the panel is scrolled to the end of a body taller
// than it, so a snapshot that adds to the talk keeps the end in view.
func (m OverlayModel) panelAtEnd() bool {
	if m.panel == nil {
		return false
	}
	body, h := m.panelBody(*m.panel)
	last := lastScroll(body, h)
	return last > 0 && m.panel.Scroll >= last
}

// panelFollow keeps the panel's scroll within its new body, at the end
// when it was at the end or is following the talk after an ask.
func (m OverlayModel) panelFollow(atEnd bool) OverlayModel {
	if m.panel == nil {
		return m
	}
	v := *m.panel
	body, h := m.panelBody(v)
	at := v.Scroll
	if atEnd || v.Follow {
		at = lastScroll(body, h)
	}
	v = scrollTo(v, at, body, h)
	m.panel = &v
	return m
}

// panelGone goes back to the list, saying why, when the panel's decision
// is no longer waiting for the user: gone from the groups (serve lists only what
// waits, is being checked or is ready to send), or answered somewhere
// else since the panel opened. While the tab is out of view the line is
// kept in left too, for the focus-in that shows it to put back.
func (m OverlayModel) panelGone() OverlayModel {
	if m.panel == nil {
		return m
	}
	d, _, ok := m.panelDecision()
	id := m.panel.ID
	switch {
	case !ok:
		m.status = m.whyGone(Decision{Folder: m.panel.Folder, ID: id, State: m.panelWas})
	case d.State == "ready" && m.panelWas != "ready":
		m.status = id + " was answered in another window."
	default:
		if waitsForUser(d) {
			m.panelWas = d.State // one opened as answered may have been taken back
		}
		return m
	}
	if m.blurred {
		m.left = m.status
	}
	if !ok && m.mayComeBack(pendingKey(m.panel.Folder, id)) {
		return m.park()
	}
	return m.closePanel()
}

// closePanel goes back to the list, forgetting what was typed, as the
// decision is done with. park is the way out that keeps it.
func (m OverlayModel) closePanel() OverlayModel {
	m.panel, m.panelWas, m.drafts, m.boxes = nil, "", nil, nil
	m.given, m.givenAll = nil, nil
	return m
}

// fieldName is what v's open box is kept under. Each option has a condition
// box of its own, as a condition is on the option it was typed for.
func fieldName(v panelView) string {
	if v.Box == "reason" && v.Pending != nil {
		return reasonName(*v.Pending)
	}
	if v.Box == "condition" {
		return conditionField(v.Picked)
	}
	return v.Box
}

const conditionPrefix = "condition:"

func conditionField(option int) string { return conditionPrefix + strconv.Itoa(option) }

// typedCondition is the condition the user typed for option n, as it goes with the
// answer, and whether the user has opened its box: "" and true is one the user emptied.
func (m OverlayModel) typedCondition(n int) (string, bool) {
	name := conditionField(n)
	if _, ok := m.drafts[name]; !ok {
		return "", false
	}
	f := m.openField(name)
	if isBlank(f.text()) {
		return "", true
	}
	return strings.TrimSpace(f.sendText()), true
}

// condition is the condition that goes with option n of d: the one the panel
// shows under it.
func (m OverlayModel) condition(d Decision, n int) string {
	if typed, ok := m.typedCondition(n); ok {
		return typed
	}
	return storedCondition(d, n)
}

// openField is the panel's box named box: the one the user last left, or a new
// one holding its draft.
func (m OverlayModel) openField(box string) field {
	d, edit := Decision{}, false
	if box == "answer" {
		d, _, _ = m.panelDecision()
		edit = isEdit(d)
	}
	if f, ok := m.boxes[box]; ok && !(edit && f.stale(d)) {
		return f
	}
	if edit {
		return editBox(d, m.drafts[box])
	}
	return newBox(box, m.drafts[box])
}

// keepField keeps f as the panel's box named box, and its text as the
// draft. An empty box with no images is forgotten.
func (m OverlayModel) keepField(box string, f field) OverlayModel {
	boxes := map[string]field{}
	for k, b := range m.boxes {
		boxes[k] = b
	}
	if f.text() == "" && len(f.images) == 0 && f.from == "" {
		delete(boxes, box)
	} else {
		boxes[box] = f
	}
	m.boxes = boxes
	return m.keepDraft(box, f.draft(), f.images)
}

// dropField forgets the panel's box named box, its images and its draft,
// once it is sent or closed empty.
func (m OverlayModel) dropField(box string) OverlayModel {
	return m.keepField(box, newField(""))
}

// boxIndent is how far in the panel draws v's open box: a condition sits
// under its option.
func boxIndent(v panelView) int {
	if v.Box == "condition" && v.Picked > 0 {
		return panelIndent
	}
	return 0
}

// sizedField is v's open box sized as it is drawn, so keys
// that move by rows are judged by the rows the user sees.
func (m OverlayModel) sizedField(v panelView) field {
	room := max(1, m.panelCols()-boxIndent(v))
	f := m.openField(fieldName(v))
	if v.Box == "answer" && f.from != "" {
		room = editRoom(m.panelCols())
	}
	return f.sized(boxPrompt, room)
}

// withField is v as drawn: carrying its open box, cursor and all, and the
// condition typed for the option picked.
func (m OverlayModel) withField(v panelView) panelView {
	if v.Box != "" {
		f := m.openField(fieldName(v))
		v.field = &f
	}
	d, _, _ := m.panelDecision()
	switch {
	case isOwn(d) && v.Done:
		v.text, v.order = nil, nil // as it was answered, whatever was typed since
	case isEdit(d) && v.Box != "answer":
		v.text = closedText(d, m.openField("answer"))
	case isOrder(d):
		v.order, v.MoveKeys = m.orderNow(d), m.cfg.moveWords()
	case v.Box != "answer":
		v.answer = m.drafts["answer"]
	}
	if v.Box != "ask" {
		v.ask = m.drafts["ask"]
	}
	if n := conditionField(v.Picked); v.Picked > 0 {
		if _, ok := m.drafts[n]; ok {
			text := ""
			if f := m.openField(n); !isBlank(f.text()) {
				text = strings.TrimSpace(f.text())
			}
			v.typed = &text
		}
	}
	return v
}

// panelPasted is m with f, pasted into, kept as the open box and the panel
// scrolled to it.
func (m OverlayModel) panelPasted(f field) OverlayModel {
	v := *m.panel
	m = m.keepField(fieldName(v), f)
	v.Draft = f.text()
	v = m.showBox(v)
	m.panel = &v
	return m
}

// keepDraft is m with text kept as box's draft while the box is closed.
func (m OverlayModel) keepDraft(box, text string, pics []string) OverlayModel {
	if m.panel != nil && m.drafts[box] != text {
		key := box + ":" + pendingKey(m.panel.Folder, m.panel.ID)
		m.unsaved = maps.Clone(m.unsaved)
		if m.unsaved == nil {
			m.unsaved = map[string]bool{}
		}
		m.unsaved[key] = !writeDraft(key, text, pics)
	}
	drafts := map[string]string{}
	for k, t := range m.drafts {
		drafts[k] = t
	}
	drafts[box] = text
	m.drafts = drafts
	return m
}

// openBox is v with box open on the draft last typed in it.
func (m OverlayModel) openBox(v panelView, box string) panelView {
	v.Box, v.Follow = box, false
	v.Draft = m.drafts[fieldName(v)]
	return m.showBox(v)
}

// panelKey is a key in the panel. Keys it doesn't use do nothing: the
// list's keys don't reach through it.
func (m OverlayModel) panelKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	d, g, ok := m.panelDecision()
	if !ok {
		return m.closePanel(), nil
	}
	if m.panel.Box == "" {
		switch s := k.String(); {
		case isOwn(d), s == "a", s == "t", s == "c", s == "enter":
			m = m.loadPanelDrafts()
		}
	}
	v := m.asGiven(*m.panel, d)
	body, h := m.panelBody(v)
	v.Scroll = min(max(0, v.Scroll), lastScroll(body, h))
	if v.Box != "" {
		return m.boxKey(d, g, v, k)
	}
	page := max(1, h-1)
	s := k.String()
	if v.Done || v.Call {
		if s == "a" && v.Call {
			return m.agree(d)
		}
		if s = m.settledKey(d, v, s); s == "" {
			return m, nil
		}
	}
	if isOwn(d) {
		if next, cmd, ok := m.ownKey(d, v, s); ok {
			return next, cmd
		}
	}
	switch s {
	case "up", "down", "pgup", "pgdown", "space", "home", "end":
		v.Follow = false
	}
	switch s {
	case "b", "esc":
		return m.park(), nil
	case m.cfg.vi("h"), m.cfg.vi("l"), "left", "right":
		step := 1
		if s == "h" || s == "left" {
			step = -1
		}
		tabs, at := answerTabs(d, g)
		if i := at + step; i >= 0 && i < len(tabs) {
			m.ring = rowStop(tabs[i])
			return m.openDecision(tabs[i]), nil
		}
	case m.cfg.vi("j"), m.cfg.vi("k"):
		if n := choices(d); n > 0 {
			at := v.Picked + 1
			if s == "k" {
				at = v.Picked - 1
			}
			v = m.pick(v, max(1, min(at, n)))
		}
	case "u":
		m.panel, m.own = &v, ownDone{}
		return m, m.act(Action{Do: "undo"})
	case "m":
		if hidden := slices.Contains(m.hideCard, g.Session); !hidden && m.folds(d, g, v) {
			v.Expanded = !v.Expanded
			v = m.showItems(v)
			break
		}
		m.hideCard = append([]string(nil), m.hideCard...)
		if at := slices.Index(m.hideCard, g.Session); at >= 0 {
			m.hideCard = slices.Delete(m.hideCard, at, at+1)
			v.Expanded = v.Expanded || m.folds(d, g, v)
		} else {
			m.hideCard = append(m.hideCard, g.Session)
		}
	case "tab":
		v.Expanded = !v.Expanded
		v = m.showItems(v)
	case "up":
		v = scrollTo(v, v.Scroll-1, body, h)
	case "down":
		v = scrollTo(v, v.Scroll+1, body, h)
	case "pgup":
		v = scrollTo(v, v.Scroll-page, body, h)
	case "pgdown", "space":
		v = scrollTo(v, v.Scroll+page, body, h)
	case "home":
		v = scrollTo(v, 0, body, h)
	case "end":
		v = scrollTo(v, lastScroll(body, h), body, h)
	case "enter":
		switch {
		case d.Kind == "question" || !isShort(d) && v.Picked == somethingElseNumber(d):
			v = m.openBox(v, "answer")
		case unpicked(d, v.Picked, v.Own):
			// The question's header says how to pick.
		case v.Picked == 0:
			m.status = "Pick an option with 1-9 first."
		case v.Call && v.Picked == callTook(d):
			m.status = "That's what Claude chose. a agrees with it."
		case v.Call:
			return m.sendAnswer(d, v, Action{Do: "overrule", Folder: d.Folder, ID: d.ID, Option: v.Picked})
		default:
			return m.sendAnswer(d, v, Action{Do: "answer-send", Folder: d.Folder, ID: d.ID, Option: v.Picked, Condition: m.condition(d, v.Picked)})
		}
	case "c":
		if unpicked(d, v.Picked, v.Own) && !isShort(d) {
			break
		}
		if hasOption(d, v.Picked) && d.Kind != "question" && !isShort(d) {
			if _, ok := m.drafts[conditionField(v.Picked)]; !ok {
				if stored := storedCondition(d, v.Picked); stored != "" {
					m = m.keepField(conditionField(v.Picked), newField(stored))
				}
			}
			v = m.openBox(v, "condition")
			break
		}
		v = m.openBox(v, "answer")
		if v.Draft == "" && d.State == "ready" && d.Answer != nil && d.Answer.Option == nil {
			// Answered in the user's own words: the box starts on them.
			m = m.keepField("answer", newField(d.Answer.Text))
			v.Draft = d.Answer.Text
			v = m.showBox(v)
		}
	case "v":
		if canCheck(d) {
			m.panel = &v
			return m, m.act(Action{Do: "check", Folder: d.Folder, ID: d.ID})
		}
	case "a", "t":
		v = m.openBox(v, "ask")
	case "x":
		if !canWithdraw(d) {
			m.status = d.ID + " is answered already, so it can't be marked not needed."
			if d.State == "clarity-check" {
				m.status = beingCheckedLine(d)
			}
			break
		}
		m = m.dropField("withdraw") // left by a click elsewhere
		v = m.openBox(v, "withdraw")
	case "o":
		return m.openSession(d, g)
	case "p":
		m.panel = &v
		return m, m.act(Action{Do: "open", Folder: d.Folder, ID: d.ID})
	default:
		if len(s) == 1 && s >= "1" && s <= "9" && d.Kind != "question" && int(s[0]-'0') <= choices(d) {
			n := int(s[0] - '0')
			v = m.pick(v, n)
			if !isShort(d) && n == somethingElseNumber(d) {
				v = m.openBox(v, "answer") // as enter does
			}
		}
	}
	m.panel = &v
	return m, nil
}

// pick is v with option n picked and scrolled into view.
func (m OverlayModel) pick(v panelView, n int) panelView {
	v.Picked, v.Own, v.Follow = n, n, false
	body, h := m.panelBody(v)
	for i, l := range body {
		if l.Name == optKey(n) {
			v = showLine(v, i, body, h)
			break
		}
	}
	return v
}

// canWithdraw is whether serve would mark d not needed: only one that is
// still open.
func canWithdraw(d Decision) bool { return d.State == "open" || d.State == "live" }

// beingCheckedLine is what an answer gets while d is being checked, which it
// can go back to while it's open here.
func beingCheckedLine(d Decision) string {
	return d.ID + " is being checked, so it can't be answered yet."
}

// sent is the answer a on its way, back on the list. What went with it is
// forgotten, and anything else typed on the decision is kept for u.
func (m OverlayModel) sent(a Action) (tea.Model, tea.Cmd) {
	v := *m.panel
	m = m.dropField(reasonName(a))
	if d, _, _ := m.panelDecision(); isOwn(d) {
		m = m.dropField("answer").dropField(orderBox)
	} else if a.Option == 0 {
		m = m.dropField("answer")
	} else {
		// Not left as one the user emptied: the stored one shows from now on.
		m = m.dropField(conditionField(a.Option))
		delete(m.drafts, conditionField(a.Option))
	}
	v.Box, v.Draft, v.Pending = "", "", nil
	// u brings it back answered.
	m.panel, m.panelWas = &v, "ready"
	m.finished, m.own = finishAnswered, ownNow(v.Folder, v.ID)
	return m.park(), m.act(a)
}

// sendAnswer is an answer from the panel: sent with the hold, back on the
// list, or, when it goes against Claude's pick, kept while the reason box
// asks why. The box starts on the reason esc left in it for the same option.
func (m OverlayModel) sendAnswer(d Decision, v panelView, a Action) (tea.Model, tea.Cmd) {
	if d.State == "clarity-check" {
		m.status = beingCheckedLine(d)
		m.panel = &v
		return m, nil
	}
	if a.Do == "overrule" && !overruleAsksWhy(d, a.Option) || a.Do != "overrule" && !asksWhy(d, a.Option) {
		return m.sent(a)
	}
	v.Pending = &a
	v = m.openBox(v, "reason")
	m.panel = &v
	return m, nil
}

// closeReason closes a reason box holding no answer: back on the
// decision, nothing answered, and the box forgotten.
func (m OverlayModel) closeReason() OverlayModel {
	v := *m.panel
	m = m.dropField(fieldName(v))
	v.Box, v.Draft, v.Pending = "", "", nil
	m.panel = &v
	return m
}

// boxKey is a key while a box is open: typing goes into the draft and
// enter sends. Enter on an empty box closes it. A condition or the user's own
// answer sends with the hold and goes back to the list; a question to
// Claude closes the box and stays, scrolled to the end where the talk is.
// The reason box sends the answer it holds, with the reason or without,
// takes no ctrl+v (a one-line reason has no images), and on backspace with
// nothing typed goes back to the decision.
// Esc closes the box and keeps what's in it for when it opens again; the
// answer a reason box held stays unsent.
func (m OverlayModel) boxKey(d Decision, g OverlayGroup, v panelView, k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	name := fieldName(v)
	if (v.Box == "reason" || v.Box == "withdraw") && m.openField(name).backsOut(k) {
		m.panel = &v
		return m.closeReason(), nil
	}
	f, did := m.sizedField(v).press(k)
	m = m.keepField(name, f)
	v.Draft = f.text()
	if v.Done && v.Box != "ask" && did == fieldSubmit {
		m.status = d.ID + " has been settled since, so this wasn't sent. Your words are still here."
		m.panel = &v
		return m, nil
	}
	if v.Box == "reason" && did == fieldSubmit {
		if v.Pending == nil {
			m.panel = &v
			return m.closeReason(), nil
		}
		if d.State == "clarity-check" {
			m.status = beingCheckedLine(d)
			m.panel = &v
			return m, nil
		}
		a := *v.Pending
		a.Reason = reasonText(f)
		return m.sent(a)
	}
	if v.Box == "withdraw" && (did == fieldSubmit || did == fieldCancel) {
		m.panel = &v
		m = m.closeReason()
		if did == fieldCancel {
			return m, nil
		}
		if !canWithdraw(d) {
			m.status = d.ID + " is answered already, so it can't be marked not needed."
			if d.State == "clarity-check" {
				m.status = beingCheckedLine(d)
			}
			return m, nil
		}
		// The rest is kept, as u puts it back.
		m.finished, m.own = finishNotNeeded, ownNow(d.Folder, d.ID)
		return m.park(), m.act(Action{Do: "withdraw", Folder: d.Folder, ID: d.ID, Reason: reasonText(f)})
	}
	switch did {
	case fieldPaste:
		if v.Box == "reason" || v.Box == "withdraw" {
			break
		}
		m.panel = &v
		return m, m.readClipboardFor(v)
	case fieldCancel:
		if f.emptied() {
			m = m.dropField(name)
		}
		v.Box, v.Draft = "", ""
		m.panel = &v
		return m, nil
	case fieldSubmit:
		if f.emptied() {
			m.status = nothingToSend
			m.panel = &v
			return m, nil
		}
		if isBlank(v.Draft) {
			m = m.dropField(name)
			v.Box, v.Draft = "", ""
			m.panel = &v
			return m, nil
		}
		text := f.sendText()
		switch v.Box {
		case "condition":
			return m.sendAnswer(d, v, Action{Do: "answer-send", Folder: d.Folder, ID: d.ID, Option: v.Picked, Condition: text})
		case "answer":
			do := "answer-send"
			if v.Call {
				do = "overrule"
			}
			return m.sendAnswer(d, v, Action{Do: do, Folder: d.Folder, ID: d.ID, Text: text})
		case "ask":
			if g.Closed || g.Session == "" {
				// Serve would refuse it, and the text would be gone.
				m.status = "That session has closed, so there's no Claude to ask. s in the list reopens it."
				if g.Session == "" {
					m.status = d.ID + " has no session, so there's no Claude to ask."
				}
				m.panel = &v
				return m, nil
			}
			m = m.dropField("ask")
			v.Box, v.Draft, v.Follow = "", "", true
			body, h := m.panelBody(v)
			v = scrollTo(v, lastScroll(body, h), body, h)
			m.panel = &v
			return m, m.act(Action{Do: "ask", Folder: d.Folder, ID: d.ID, Text: text})
		}
	}
	v = m.showBox(v)
	m.panel = &v
	return m, nil
}

// readClipboardFor reads the clipboard for v's open box.
func (m OverlayModel) readClipboardFor(v panelView) tea.Cmd {
	read := readClipboard(fieldName(v), m.data, timeNow())
	return func() tea.Msg {
		msg := read()
		if r, ok := msg.(clipboardRead); ok {
			r.Decision = pendingKey(v.Folder, v.ID)
			return r
		}
		return msg
	}
}

// clipboardLanded puts what ctrl+v found in the box it was pressed in, which
// esc may have closed since. With another decision open by then it goes
// nowhere.
func (m OverlayModel) clipboardLanded(r clipboardRead) OverlayModel {
	if r.Err != nil {
		m.status = r.Err.Error()
	}
	if m.panel == nil || r.Box == "" || !m.have || r.Decision != "" && r.Decision != pendingKey(m.panel.Folder, m.panel.ID) {
		return m
	}
	v := *m.panel
	if n, ok := strings.CutPrefix(r.Box, conditionPrefix); ok {
		v.Box = "condition"
		v.Picked, _ = strconv.Atoi(n)
	} else {
		v.Box = r.Box
	}
	f := m.sizedField(v)
	switch {
	case r.Image != "":
		f = f.addImage(r.Image)
	case r.Text != "":
		f = f.paste(r.Text, m.data, timeNow())
	default:
		return m
	}
	if fieldName(*m.panel) != r.Box {
		return m.keepField(r.Box, f)
	}
	return m.panelPasted(f)
}
