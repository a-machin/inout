package pane

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Claude's calls: the decisions Claude took as its
// own call under a project's step since the user last looked, newest first, with
// the ones the user has since overruled kept in the list. a agrees with the ringed
// call, a digit overrules it with that option and e with typed words; an
// overrule goes to the call's session at once. Opening the list counts as
// looking.

func callKey(c Call) string { return "call:" + c.Folder + "/" + c.ID }

// callAnswer is what a call answered: option 1, its label, or typed words.
func callAnswer(d Decision) string {
	switch {
	case d.Answer == nil:
		return "no answer"
	case d.Answer.Option != nil:
		return fmt.Sprintf("option %d, %s", *d.Answer.Option, optionLabel(d, *d.Answer.Option))
	}
	return d.Answer.inBrief()
}

// callRow is a call's row: d7 Title · option 1, <label> · tab 3 · 2m ago,
// then whether the user agreed.
func callRow(c Call, now time.Time) string {
	answer := callAnswer(c.Decision)
	if c.Overruled {
		answer = "↩ overruled: " + answer
	}
	tab := "no tab open"
	if c.TabNumber > 0 {
		tab = TabLabel(c.TabNumber, c.TabProject)
	}
	parts := []string{c.ID + " " + c.Title, answer, tab}
	if a := ago(c.CreatedAt, now); a != "" {
		parts = append(parts, a)
	}
	if c.AgreedAt != "" && !c.Overruled {
		parts = append(parts, "✓ you agreed")
	}
	return strings.Join(parts, " · ")
}

// callsLines draws Claude's calls, with the ringed call's options under it.
func callsLines(calls []Call, ring string, width int, focused bool, now time.Time) listOut {
	var out listOut
	add := func(l Line) {
		if l.Key != "" {
			out.Stops = append(out.Stops, l.Key)
		}
		out.Lines = append(out.Lines, l)
	}
	if len(calls) == 0 {
		add(plain("No calls since you last looked.", Style{Dim: true}))
	}
	for _, c := range calls {
		k := callKey(c)
		look := Style{Selected: focused && ring == k, Dim: c.Overruled}
		for i, l := range wrapLines(callRow(c, now), max(8, width-3)) {
			if i == 0 {
				add(Line{Key: k, Segs: []Seg{bar(c.Decision), {Text: ringMark(k, ring, focused) + " "}, {Text: l, Style: look}}})
				continue
			}
			add(Line{Segs: []Seg{bar(c.Decision), {Text: "  " + l, Style: look}}})
		}
		if ring == k && !c.Overruled {
			var opts []string
			for _, o := range c.Options {
				opts = append(opts, strconv.Itoa(o.ID)+" "+o.Label)
			}
			for _, l := range wrapLines(strings.Join(opts, " · "), max(8, width-4)) {
				add(Line{Segs: []Seg{bar(c.Decision), {Text: "   " + l, Style: Style{Dim: true}}}})
			}
		}
	}
	keys := "a agree · 1-9 overrule · e type an answer · b back · h hide"
	out.Foot = []Line{rule(width), plain(CutToWidth(keys, width), Style{Dim: true})}
	if len(out.Stops) > 0 {
		out.First = out.Stops[0]
	}
	return out
}

func (m Model) callsOut() listOut {
	out := callsLines(m.snap.Calls, m.callsRing, m.width, !m.blurred, timeNow())
	if m.cfg.Strip {
		out.Foot = []Line{plain(CutToWidth("enter open · a agree · b back", m.width), Style{Dim: true})}
	}
	return out
}

// ringedCall is the call the ring is on.
func (m Model) ringedCall() (Call, bool) {
	for _, c := range m.snap.Calls {
		if callKey(c) == m.callsRing {
			return c, true
		}
	}
	return Call{}, false
}

// openCalls shows Claude's calls and tells serve the user looked.
func (m Model) openCalls() (tea.Model, tea.Cmd) {
	m.screen = screenCalls
	m.callsRing = ""
	return m.settle(), m.act(Action{Do: "looked"})
}

func (m Model) callsKey(k string) (tea.Model, tea.Cmd) {
	c, ok := m.ringedCall()
	switch k {
	case "b":
		if m.cfg.Strip {
			return m.backToDecision(), nil
		}
		m.screen = screenList
		m.overruling = nil
		return m.settle(), m.act(Action{Do: "leftCalls"})
	case "h":
		return m, m.act(Action{Do: "hide"})
	case m.cfg.vi("j"), "down", m.cfg.vi("k"), "up":
		by := 1
		if k == "k" || k == "up" {
			by = -1
		}
		stops := m.callsOut().Stops
		at := 0
		for i, s := range stops {
			if s == m.callsRing {
				at = i
			}
		}
		if len(stops) > 0 {
			m.callsRing = stops[min(max(at+by, 0), len(stops)-1)]
		}
		return m, nil
	}
	if !ok {
		return m, nil
	}
	if m.cfg.Strip && k != "a" { // j, k and b are done with
		// Overruling one takes opening it.
		if k == "enter" {
			m = m.openCall(c)
		}
		return m, nil
	}
	if c.Overruled && (k == "a" || k == "e" || (len(k) == 1 && k >= "0" && k <= "9")) {
		m.status = c.ID + " is already overruled."
		return m, nil
	}
	switch {
	case k == "a":
		m.own = ownNow(c.Folder, c.ID)
		return m, m.act(Action{Do: "agree", Folder: c.Folder, ID: c.ID})
	case k == "e":
		d := c.Decision
		m.overruling = &d
	case len(k) == 1 && k >= "0" && k <= "9":
		n, _ := strconv.Atoi(k)
		if k == "0" {
			n = 10
		}
		if hasOption(c.Decision, n) {
			return m.overrule(c.Decision, Action{Do: "overrule", Folder: c.Folder, ID: c.ID, Option: n})
		}
	}
	return m, nil
}

// overruleField is the box for overruling a call with typed words.
func (m Model) overruleField(f field, done fieldDone) (tea.Model, tea.Cmd) {
	d := *m.overruling
	switch done {
	case fieldCancel:
		m.overruling, m.overruleWhy = nil, nil
	case fieldSubmit:
		m.overruling = nil
		if isBlank(f.text()) {
			return m.dropField(overruleKey(d)), nil
		}
		// The words stay as the box's draft until the overrule goes, so
		// esc in the reason box loses nothing.
		return m.overrule(d, Action{Do: "overrule", Folder: d.Folder, ID: d.ID, Text: f.sendText()})
	}
	return m, nil
}

// overrule sends an overrule of Claude's call d, or, when it goes against
// the call, holds it while the reason box asks why.
func (m Model) overrule(d Decision, a Action) (tea.Model, tea.Cmd) {
	if !overruleAsksWhy(d, a.Option) {
		m.own = ownNow(d.Folder, d.ID)
		return m, m.act(a)
	}
	m = m.dropField(reasonKey(d))
	m.overruleWhy = &a
	return m, nil
}

// overruleReasonField is the reason box under Claude's calls: enter sends
// the overrule it holds, with the reason or without.
func (m Model) overruleReasonField(f field, done fieldDone) (tea.Model, tea.Cmd) {
	if done != fieldSubmit {
		return m, nil
	}
	a := *m.overruleWhy
	d := Decision{Folder: a.Folder, ID: a.ID}
	m.overruleWhy = nil
	m = m.dropField(reasonKey(d))
	if a.Text != "" {
		m = m.dropField(overruleKey(d))
	}
	a.Reason = reasonText(f)
	m.own = ownNow(d.Folder, d.ID)
	return m, m.act(a)
}

func overruleLabel(d Decision) string { return "Overrule " + d.ID + " with " }
func overruleRoom(width int) int      { return max(4, width-4) }

// overruleBox is the box drawn under the keys while the user types an overrule.
func (m Model) overruleBox() []Line {
	if a := m.overruleWhy; a != nil {
		d := Decision{Folder: a.Folder, ID: a.ID}
		inner := overruleRoom(m.width)
		inside := reasonInside(m.openField(reasonKey(d)), inner, "enter overrules it · esc or backspace on empty goes back to the calls")
		return boxLines(Seg{}, 0, m.width, "claude", reasonKey(d), inside)
	}
	if m.overruling == nil {
		return nil
	}
	inner := overruleRoom(m.width)
	inside := m.openField(overruleKey(*m.overruling)).lines(overruleLabel(*m.overruling), inner, false)
	inside = append(inside, []Seg{{Text: CutToWidth("enter overrules it · esc leaves the box · enter on empty closes", inner), Style: Style{Dim: true}}})
	return boxLines(Seg{}, 0, m.width, "claude", overruleKey(*m.overruling), inside)
}
