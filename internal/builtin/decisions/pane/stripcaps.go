package pane

import (
	"fmt"
	"slices"
	"strings"
)

// Claude's calls, this session's list and every decision there is are keys at
// the far end of the row of tabs: C, S and D. C and S show their list in place
// of the open decision, and b, esc or the same key goes back to it.

// callsSel and listSel are stripSel on those lists.
const (
	callsSel = "calls"
	listSel  = "list"
)

const nothingWaiting = "Nothing waiting from this session"

// onStripList is whether one of the two lists is open, or something from it.
func (m Model) onStripList() bool { return m.stripSel == callsSel || m.stripSel == listSel }

// toggleList is C and S: to the list sel, or back when it's open. A list with
// nothing in it doesn't open.
func (m Model) toggleList(sel string) Model {
	switch {
	case m.stripSel == sel:
		return m.backToDecision()
	case sel == callsSel && len(m.snap.Calls) == 0, sel == listSel && len(m.listed()) == 0:
		return m
	}
	if !m.onStripList() {
		m.backSel, m.backTo = m.stripSel, m.dv
	}
	m.dv.call, m.all.open, m.stripSel, m.screen = false, "", sel, screenList
	return m
}

// backToDecision is leaving the lists for the decision the user was on, as the user left it.
func (m Model) backToDecision() Model {
	if !m.onStripList() {
		return m
	}
	m.stripSel, m.screen, m.dv, m.all = m.backSel, screenList, decisionView{}, sessionList{}
	if d, ok := m.findDecision(m.backTo.dec.Folder, m.backTo.dec.ID); ok && tabKey(d) == m.stripSel {
		m.screen, m.dv = screenDecision, m.backTo
		m.dv.dec, m.dv.toShow = d, map[toShowAt]int{}
	}
	m.backSel, m.backTo = "", decisionView{}
	return m
}

// listBack is esc on the lists, one step at a time: from what was opened to its
// list, then to the decision. false when there's none to go back to.
func (m Model) listBack() (Model, bool) {
	switch _, reading := m.listOpen(); {
	case !m.cfg.Strip || !m.onStripList():
		return m, false
	case m.stripSel == listSel && reading:
		m.all.open = ""
	case m.stripSel == callsSel && m.callOpen():
		m = m.closeCall()
	case len(m.stripKeys()) == 0:
		return m, false
	default:
		m = m.backToDecision()
	}
	return m, true
}

// capHints is the keys to the lists, in words as long as form has: 0 the
// whole of them, 1 short ones, 2 only the counts.
func (m Model) capHints(form int) []Hint {
	var hs []Hint
	add := func(key, long, short string, n int) {
		label := []string{long, short, ""}[form]
		if n > 0 {
			label = strings.TrimSpace(fmt.Sprintf("%s %d", label, n))
		}
		hs = append(hs, letter(key, label))
	}
	if n := len(m.snap.Calls); n > 0 {
		add("C", "Claude's calls", "calls", n)
	}
	if n := len(m.listed()); n > 0 {
		add("S", "this session's list", "list", n)
	}
	add("D", "all decisions", "all", 0)
	return hs
}

// capsFrom is the columns the row needs for the caps, and wordsFrom from which
// they keep a word each when the tabs want the room.
const capsFrom, wordsFrom = 40, 100

// listCaps is the caps beside tabs columns of tabs. While a box is open or the
// keys are elsewhere they keep their place and name no key.
func (m Model) listCaps(tabs int) Line {
	if m.width < capsFrom {
		return Line{}
	}
	_, typing := m.activeField()
	var l Line
	for form := range 3 {
		l = Line{}
		for i, h := range m.capHints(form) {
			if i > 0 {
				l.Segs = append(l.Segs, Seg{Text: "  "})
			}
			k, label := keyCap(h.Key), Seg{Style: Style{Dim: true}}
			if h.Label != "" {
				label.Text = " " + h.Label
			}
			switch {
			case m.blurred || typing:
				k = Seg{Text: strings.Repeat(" ", DisplayWidth(k.Text))}
			default:
				k.Press, label.Press = h.Press, h.Press
			}
			if h.Key == "C" && m.stripSel == callsSel || h.Key == "S" && m.stripSel == listSel {
				label.Style = Style{Bold: true, Selected: true}
			}
			l.Segs = append(l.Segs, k, label)
		}
		if tabs+DisplayWidth(l.Text()) <= m.width || form == 1 && m.width >= wordsFrom {
			break
		}
	}
	return l
}

// withCaps is row with caps at the far end, cut to leave them room.
func (m Model) withCaps(row, caps Line) Line {
	w := DisplayWidth(caps.Text())
	if w == 0 {
		return cutLine(row, m.width)
	}
	row = padLine(cutLine(row, max(0, m.width-w-capsGap)), m.width-w)
	row.Segs = append(row.Segs, caps.Segs...)
	return cutLine(row, m.width)
}

// nothingLine is the row with no decision in it, and the caps.
func (m Model) nothingLine() Line {
	row := plain(nothingWaiting, Style{})
	return m.withCaps(row, m.listCaps(DisplayWidth(row.Text())+capsGap))
}

// capsGap is the space kept before the caps.
const capsGap = 2

// stripKeys is what each tab in the row is, in order: a decision's key.
func (m Model) stripKeys() []string {
	var keys []string
	for _, d := range stripTabs(m.snap.Decisions) {
		keys = append(keys, tabKey(d))
	}
	return keys
}

// selectTab is the user choosing the tab at i, by h, l or a click.
func (m Model) selectTab(i int) Model {
	keys := m.stripKeys()
	if m.stripAt = min(max(i, 0), max(len(keys)-1, 0)); len(keys) > 0 {
		if m.stripSel != keys[m.stripAt] {
			m.heldTop = 0
		}
		m.stripSel, m.dv.call = keys[m.stripAt], false
	}
	return m
}

// stripShow puts the screen of what is selected under the row. One whose
// answer is on its way is there to read. The selection is a decision, so tabs arriving
// or moving never put another under the keys, and nothing changes under an open
// box.
func (m Model) stripShow() Model {
	keys := m.stripKeys()
	if _, typing := m.activeField(); typing {
		open := callsSel
		if m.screen == screenDecision && !m.dv.call {
			open = tabKey(m.dv.dec)
		}
		if m.stripSel == open {
			if d, ok := m.findDecision(m.dv.dec.Folder, m.dv.dec.ID); ok && d.Holding && m.screen == screenDecision && !m.dv.call {
				return m.closeBox().stripShow() // answered from another view; the words stay as its draft
			}
			if at := slices.Index(keys, open); at >= 0 {
				m.stripAt = at
			}
			if len(keys) > 0 || open == callsSel {
				return m
			}
			m = m.closeBox() // there's no row left to draw it under
		}
	}
	if m.stripSel == listSel {
		// One opened to read while a send was held can be answered now.
		if d, reading := m.listOpen(); !reading || !slices.Contains(keys, tabKey(d)) {
			m.screen = screenSession
			return m
		}
		m.stripSel, m.all.open = m.all.open, ""
	}
	if m.stripSel == callsSel {
		if len(m.snap.Calls) > 0 {
			m.screen = screenCalls
			if m.callOpen() {
				m.screen = screenDecision
			}
			return m
		}
		m = m.backToDecision()
	}
	if len(keys) == 0 {
		m.screen = screenList
		return m
	}
	at := slices.Index(keys, m.stripSel)
	if at < 0 {
		at = m.stripAt // it has gone: whatever is now where it was
	}
	m = m.selectTab(at)
	d := stripTabs(m.snap.Decisions)[m.stripAt]
	if d.Holding {
		m.screen, m.dv = screenHeld, decisionView{}
		return m
	}
	if m.screen != screenDecision || !sameDecision(m.dv.dec, d) {
		m = m.openDecision(d)
	}
	return m
}

// stripMove is h and l: to the decision before or after, with no box open. On
// the lists they do nothing.
func (m Model) stripMove(k string) (Model, bool) {
	back, on := k == "left" || k == m.cfg.vi("h"), k == "right" || k == m.cfg.vi("l")
	// Without vim h is still not the pane's, which hides it.
	if !m.cfg.Strip || !back && !on && k != "h" {
		return m, false
	}
	if _, typing := m.activeField(); typing {
		return m, false
	}
	switch {
	case !back && !on:
		return m, true
	case m.screen != screenDecision && m.screen != screenHeld || m.dv.call:
		return m, true
	case back:
		return m.selectTab(m.stripAt - 1).stripShow(), true
	}
	return m.selectTab(m.stripAt + 1).stripShow(), true
}
