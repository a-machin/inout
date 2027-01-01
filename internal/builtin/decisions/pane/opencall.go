package pane

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// One of Claude's calls, opened in the strip from their list. It is drawn as
// any decision is. Picking another option and enter overrules it, a agrees
// with it, and b goes back to the list.

const (
	claudesCall  = "Claude's call"
	overruleWith = "Overrule with:"
)

// callTook is the row of what Claude took as its call: its answer, or with
// none what it recommended. 0 for one the user has overruled.
func callTook(d Decision) int {
	switch n := chosenNumber(d); {
	case d.Overruled:
		return 0
	case n == 0 && d.Recommendation != nil:
		return d.Recommendation.Option
	default:
		return n
	}
}

// callNote is the line under an open call's title.
func callNote(d Decision, blurred bool) string {
	if d.Overruled {
		return "You overruled Claude's call."
	}
	took := "its own answer"
	if n := callTook(d); hasOption(d, n) {
		took = fmt.Sprintf("option %d", n)
	}
	note := "Claude took " + took + " as its call"
	if a := ago(d.CreatedAt, timeNow()); a != "" {
		note += " " + a
	}
	note += "."
	if d.AgreedAt != "" {
		note += " You agreed."
	}
	if !blurred {
		note += " Pick another and press enter to overrule it."
	}
	return note
}

func (m Model) openCall(c Call) Model {
	m = m.openDecision(c.Decision)
	m.callsRing, m.dv.call, m.dv.went, m.dv.half = callKey(c), true, "", nil
	if n := callTook(c.Decision); n != 0 {
		m = m.pickOption(n)
	}
	return m
}

// callOpen is whether a call is open that is still among Claude's calls. A held
// send can be showing over it.
func (m Model) callOpen() bool {
	if !m.dv.call {
		return false
	}
	for _, c := range m.snap.Calls {
		if sameDecision(c.Decision, m.dv.dec) {
			return true
		}
	}
	return false
}

// closeCall is back on the list of calls.
func (m Model) closeCall() Model {
	m.screen, m.dv = screenCalls, decisionView{}
	return m
}

func (m Model) openCallKey(k string) (tea.Model, tea.Cmd) {
	d := m.dv.dec
	digit := len(k) == 1 && k >= "0" && k <= "9"
	if digit || k == "enter" || k == "c" || k == "t" {
		m = m.loadDecisionDrafts(d)
	}
	if !digit {
		m.dv.typed = nil
	}
	words := somethingElseNumber(d)
	pick := 0
	switch k {
	case "b":
		return m.closeCall(), nil
	case "t":
		if m.canAsk(d) {
			m.dv.ring = askKey(d)
		} else {
			m.status = askElsewhere
		}
		return m, nil
	case "tab":
		m.dv.expanded = !m.dv.expanded
		return m, nil
	case m.cfg.vi("j"), "down", m.cfg.vi("k"), "up":
		return m.moveOption(k), nil
	case "a", "enter":
		pick = m.dv.highlight
	case "c":
		// A yes or no has no Something else to pick.
		if !isShort(d) {
			return m, nil
		}
		pick = words
	default:
		if !digit {
			return m, nil
		}
		n, typed := highlightFor(k, timeNow(), m.dv.typed, choices(d))
		m.dv.typed = typed
		if n == 0 {
			return m, nil
		}
		m = m.pickOption(n)
		if isShort(d) || n != words {
			return m, nil
		}
		pick = words // its box, as enter opens
	}
	switch {
	case d.Overruled:
		m.status = d.ID + " is already overruled."
	case k == "a":
		m.own = ownNow(d.Folder, d.ID)
		return m.dropCallDrafts(d).closeCall(), m.act(Action{Do: "agree", Folder: d.Folder, ID: d.ID})
	case pick == words:
		m = m.highlightOption(words)
		m.dv.box = &answerBox{kind: "overrule", option: words}
	case pick == callTook(d):
		m.status = "That's what Claude chose. a agrees with it."
	case hasOption(d, pick):
		return m.overruleOpen(pick, Action{Do: "overrule", Folder: d.Folder, ID: d.ID, Option: pick})
	}
	return m, nil
}

// overruleOpen overrules the open call with a, or holds it while the box under
// row asks why.
func (m Model) overruleOpen(row int, a Action) (tea.Model, tea.Cmd) {
	m.dv.box = &answerBox{kind: "reason", option: row, pending: &a}
	m = m.highlightOption(row)
	if overruleAsksWhy(m.dv.dec, a.Option) {
		return m, nil
	}
	return m.sendOverrule(field{})
}

// sendOverrule sends the overrule the reason box holds, with the reason in f
// or without, and goes back to the list.
func (m Model) sendOverrule(f field) (tea.Model, tea.Cmd) {
	d, box := m.dv.dec, *m.dv.box
	if d.Overruled { // elsewhere, since the box opened
		m.dv.box = nil
		m.status = d.ID + " is already overruled."
		return m, nil
	}
	a := *box.pending
	a.Reason = reasonText(f)
	m.own = ownNow(d.Folder, d.ID)
	return m.dropCallDrafts(d).closeCall(), m.act(a)
}

// dropCallDrafts forgets what was typed to overrule d, whichever option it was
// for: settled, there's nowhere left to send it.
func (m Model) dropCallDrafts(d Decision) Model {
	at := pendingKey(d.Folder, d.ID)
	for _, key := range slices.Collect(maps.Keys(m.drafts)) {
		if name, ok := strings.CutSuffix(key, ":"+at); ok && (name == "overrule" || strings.HasPrefix(name, "reason")) {
			m = m.dropField(key)
		}
	}
	return m
}

// callButtons is what the user can do with an open call, with the keys v has.
func callButtons(d Decision, v panelView) []button {
	if d.Overruled || v.Blurred || v.Box != "" {
		return nil
	}
	var bs []button
	switch took := callTook(d); {
	case v.Picked == took:
	case hasOption(d, v.Picked):
		bs = append(bs, button{fmt.Sprintf("Overrule with %d", v.Picked), "⏎", "enter"})
	case !isShort(d) && v.Picked == somethingElseNumber(d):
		bs = append(bs, button{"Type your answer", "⏎", "enter"})
	}
	return append(bs, button{"Agree", "a", "a"})
}

// openCallHints is the keys that act on the open call.
func (m Model) openCallHints() []Hint {
	d := m.dv.dec
	hs := []Hint{keyHint(m.cfg.moveKeys("j/k", "↑/↓"), "options"), pickHint(max(1, choices(d)))}
	if !d.Overruled {
		if m.dv.highlight != callTook(d) {
			hs = append(hs, enterHint("overrule"))
		}
		hs = append(hs, letter("a", "agree"))
	}
	hs = append(hs, m.tabHint()...)
	return append(hs, letter("b", "back to the list"), letter("t", "talk"))
}
