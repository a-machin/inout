package pane

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// A decision opened from the Dashboard. It is Waiting that has it open, drawn in
// the Dashboard's place, so the options, the boxes, the keys and the bottom bar
// are the same ones. Closing it goes back to its card, and answering it goes on
// to the next one waiting in that piece of work.
//
// Waiting's groups have what waits and what is answered and not sent. Any other
// decision is given to it as the store has it, to read, and to agree with or
// overrule when it's one of Claude's calls.

// finish is what the user did that closed a decision.
type finish string

const (
	finishAnswered  finish = "Your answer is on its way"
	finishNotNeeded finish = "Being marked not needed"
)

// The list's half: a decision given to it.

// openGiven opens d, which no group has.
func (m OverlayModel) openGiven(d DashDecision, all []DashDecision) OverlayModel {
	m = m.park()
	m.given, m.givenAll = &d, all
	m = m.openDecision(d.Decision)
	v := m.asGiven(*m.panel, d.Decision)
	if v.Call && v.Own == 0 {
		v.Picked = callTook(d.Decision)
	}
	m.panel = &v
	return m
}

// listedAgain is m once serve lists the given decision, when it's one like any
// other: u has brought it back, say. done is that it could only be read before.
func (m OverlayModel) listedAgain(done bool) OverlayModel {
	if m.given == nil || m.panel == nil {
		return m
	}
	for _, g := range m.snap.Overlay.Groups {
		for _, d := range g.Decisions {
			if !sameDecision(d, m.given.Decision) {
				continue
			}
			m.given, m.givenAll = nil, nil
			if done {
				v, fresh := *m.panel, openPanel(d)
				v.Picked, v.Own = fresh.Picked, fresh.Own
				m.panel, m.panelWas = &v, d.State
			}
			return m
		}
	}
	return m
}

// readOnly is whether the open decision is only there to read.
func (m OverlayModel) readOnly() bool {
	return m.given != nil && m.panel != nil && m.asGiven(*m.panel, m.given.Decision).Done
}

// regiven is the open decision as the store has it now.
func (m OverlayModel) regiven(all []DashDecision) OverlayModel {
	if m.given == nil {
		return m
	}
	for i, d := range all {
		if sameDecision(d.Decision, m.given.Decision) {
			atEnd := m.panelAtEnd()
			m.given, m.givenAll = &all[i], all
			return m.panelFollow(atEnd)
		}
	}
	return m
}

// givenGroup is the group the given decision is drawn in: its session's, with it
// among the others, or one of its own.
func (m OverlayModel) givenGroup() OverlayGroup {
	d := m.given.Decision
	ov := m.snap.Overlay
	if ov == nil {
		ov = &Overlay{}
	}
	if d.Session != "" {
		for _, g := range ov.Groups {
			if g.Session == d.Session {
				g.Decisions = append(slices.Clone(g.Decisions), d)
				return g
			}
		}
	}
	g := OverlayGroup{Session: d.Session, Name: d.Group, Decisions: []Decision{d}}
	if c := d.Context; c != nil && c.Title != "" {
		g.Name = c.Title
	}
	if t, ok := ov.Open[d.Session]; ok && d.Session != "" {
		g.Tab = t
		if t.Name != "" {
			g.Name = t.Name
		}
		return g
	}
	g.Closed = true
	return g
}

// asGiven is v with what can still be done with d, when the Dashboard gave it.
// It's worked out each time, as that changes while d is open. Without serve
// nothing can be.
func (m OverlayModel) asGiven(v panelView, d Decision) panelView {
	v.Call, v.Done, v.decided = false, false, nil
	if m.given == nil {
		return v
	}
	going := !m.have || m.given.Going != "" || m.mayBeHeld(d)
	v.Call = !going && canOverrule(d)
	v.Done = !v.Call && (going || isHidden(d) || d.State == "sent" || d.ToldAt != "" || d.HeldFor != nil)
	if v.Done { // a call's own line says it
		v.Picked, v.Own = 0, 0
		if d.State == "superseded" {
			v.decided = []flowRow{supersededRow(*m.given, m.givenAll)}
		}
		v.decided = append(v.decided, decidedRows(*m.given)...)
	}
	return v
}

// mayBeHeld is whether d is in a hold, when serve takes nothing more on it.
func (m OverlayModel) mayBeHeld(d Decision) bool {
	return m.snap.Overlay != nil && slices.ContainsFunc(m.snap.Overlay.Holds, func(h Hold) bool {
		return slices.Contains(h.Keys, pendingKey(d.Folder, d.ID))
	})
}

// canOverrule is whether d is a call of Claude's the user can agree with or overrule,
// as serve has it.
func canOverrule(d Decision) bool {
	return d.DecidedBy == "claude" && !d.Overruled && !isHidden(d) && d.State != "clarity-check"
}

// givenRecord is what goes under a given decision: what came of it and the rest.
func (m OverlayModel) givenRecord(width int) []Line {
	if m.given == nil {
		return nil
	}
	return append([]Line{{}}, RecordLines(*m.given, m.givenAll, width)...)
}

// settledKey is what key s does on a settled decision, "" for nothing: reading
// it, and picking what to overrule one of Claude's calls with.
func (m OverlayModel) settledKey(d Decision, v panelView, s string) string {
	digit := len(s) == 1 && s >= "1" && s <= "9"
	switch {
	case s == "x", s == "c" && (v.Done || !isShort(d)):
		return ""
	case !m.have && (s == "t" || s == "a"):
		return "" // there is nobody to pass it on
	case !v.Done:
	case s == "enter", digit:
		return ""
	case s == m.cfg.vi("j"):
		return "down"
	case s == m.cfg.vi("k"):
		return "up"
	}
	return s
}

// agree is a on one of Claude's calls.
func (m OverlayModel) agree(d Decision) (tea.Model, tea.Cmd) {
	m.own = ownNow(d.Folder, d.ID)
	return m.park(), m.act(Action{Do: "agree", Folder: d.Folder, ID: d.ID})
}

// settledHints is hs, an open decision's keys, as they are on a settled one.
func settledHints(d Decision, v panelView, hs []Hint) []Hint {
	var out []Hint
	for _, h := range hs {
		switch {
		case h.Press == "enter":
			if v.Call && v.Picked != callTook(d) {
				out = append(out, enterHint("overrule"))
			}
			if v.Call {
				out = append(out, letter("a", "agree"))
			}
		case v.Done && (h.Label == "options" || h.Label == "pick"):
		default:
			out = append(out, h)
		}
	}
	if v.Done {
		out = append([]Hint{keyHint("j/k", "scroll")}, out...)
	}
	return withOut(out[:len(out)-1], out[len(out)-1])
}

// The Dashboard's half: which card, and what is next.

func dashKey(folder, id string) string { return filepath.Base(folder) + "/" + id }

func (m DashModel) decision(key string) (DashDecision, bool) {
	for _, d := range m.all {
		if d.Key() == key {
			return d, true
		}
	}
	return DashDecision{}, false
}

// workOf is the piece of work decision key is in.
func (m DashModel) workOf(key string) (Work, bool) {
	for _, w := range m.works {
		if slices.ContainsFunc(w.Decisions, func(d DashDecision) bool { return d.Key() == key }) {
			return w, true
		}
	}
	return Work{}, false
}

// nextWaiting is the decision waiting after key in its piece of work, in the
// order of the cards and round to the first, "" when no other waits.
func (m DashModel) nextWaiting(key string) string {
	w, _ := m.workOf(key)
	before, after := "", ""
	passed := false
	for _, it := range FlowItems(w, m.all, m.filters) {
		k := it.Key()
		switch {
		case k == key:
			passed = true
		case !it.D.Waits():
		case passed && after == "":
			after = k
		case !passed && before == "":
			before = k
		}
	}
	if after != "" {
		return after
	}
	return before
}

// backOn is the Dashboard on decision key's card with the keys on it, scrolled
// as it was when that is the card the user left.
func (m DashModel) backOn(key string) DashModel {
	w, ok := m.workOf(key)
	if !ok {
		return m.settle().fit()
	}
	if w.Key() != m.workKey {
		m = m.onto(w.Key()).onWork(w)
		m.leftFree = false
	}
	if key != m.selKey {
		m.selKey, m.flowFree = key, false
	}
	m.focusLeft = false
	return m.settle().fit()
}

// mark is that the user did what words say with decision key.
func (m DashModel) mark(key, words string) DashModel {
	marks := map[string]going{key: {words: words, at: timeNow()}}
	for k, g := range m.going {
		if k != key {
			marks[k] = g
		}
	}
	m.going = marks
	return m.tagged(m.all).settle().fit()
}

// goingFor is how long serve has to take an answer before the card goes by what
// serve lists.
const goingFor = 2 * time.Second

// checkGoing takes in what serve is holding, from here or from another view, and
// forgets what the user did with a decision that is waiting again: taken back with u, or
// never taken by serve. One that isn't waiting in the files either is forgotten
// too.
func (m DashModel) checkGoing(ov *Overlay, failed bool) DashModel {
	if len(m.going) == 0 && (ov == nil || len(ov.Holds) == 0) {
		return m
	}
	held, listed := map[string]bool{}, map[string]bool{}
	all := maps.Clone(m.going)
	if all == nil {
		all = map[string]going{}
	}
	if ov != nil {
		for _, h := range ov.Holds {
			words := finishAnswered
			if h.Kind == "withdraw" {
				words = finishNotNeeded
			}
			for _, k := range h.Keys {
				key := dashKey(filepath.Dir(k), filepath.Base(k))
				held[key] = true
				all[key] = going{words: string(words), at: timeNow(), held: true}
			}
		}
		for _, g := range ov.Groups {
			for _, d := range g.Decisions {
				listed[dashKey(d.Folder, d.ID)] = waitsForUser(d)
			}
		}
	}
	marks := map[string]going{}
	for k, g := range all {
		d, ok := m.decision(k)
		switch {
		case !ok || !waitsForUser(d.Decision):
		case held[k]:
			marks[k] = g
		case failed && !g.held:
		case listed[k] && (g.held || timeNow().Sub(g.at) > goingFor):
		default:
			marks[k] = g
		}
	}
	m.going = marks
	return m.tagged(m.all).settle().fit()
}

// The tab's half.

// active is the view with the keys: Waiting while it has a decision open for the
// Dashboard.
func (t TabModel) active() tabView {
	if t.answering {
		return viewWaiting
	}
	return t.view
}

// openCard opens the decision the user asked the Dashboard for.
func (t TabModel) openCard() (TabModel, tea.Cmd) {
	key := t.dash.open
	t.dash.open = ""
	d, ok := t.dash.decision(key)
	switch {
	case !ok:
		return t, nil
	case d.State == "clarity-check":
		t.dashStatus = d.ID + " is being checked. It'll be ready in a few seconds."
		return t, nil
	case waitsForUser(d.Decision) && (!t.waiting.have || t.waiting.snap.Overlay == nil):
		t.dashStatus = "decisions serve isn't running, so " + d.ID + " can't be opened."
		return t, nil
	}
	if !t.answering {
		t.ring = t.waiting.ring
	}
	m := t.waiting
	m.blurred, m.marked, m.finished = false, false, ""
	m.status, m.left = "", "" // what they say is about the list
	open := false
	if m.have && m.snap.Overlay != nil {
		for _, g := range m.snap.Overlay.Groups {
			for _, l := range g.Decisions {
				if !open && dashKey(l.Folder, l.ID) == key {
					m, open = m.openDecision(l), true
				}
			}
		}
	}
	if !open {
		m = m.openGiven(d, t.dash.all)
	}
	t.waiting, t.answering, t.card = m, true, key
	t.movedAt = timeNow()
	t = t.shareParked(viewWaiting)
	// Opening a decision is a look at its session.
	if d.Session == "" {
		return t, nil
	}
	return t, forView(viewWaiting, t.waiting.lookAt([]string{d.Session}))
}

// closeCard is back on the cards, on the one that was open. What was typed on it
// is kept.
func (t TabModel) closeCard() TabModel {
	if !t.answering {
		return t
	}
	m := t.waiting.park()
	t.dashStatus = strings.TrimSpace(m.status)
	m.status, m.left, m.finished = "", "", ""
	m.ring, m.blurred = t.ring, true
	t.waiting, t.answering = m.settle(), false
	t = t.shareParked(viewWaiting)
	t.dash = t.dash.backOn(t.card)
	return t
}

// followCard keeps the Dashboard with what happens in the answer view: a card the user
// asked for opens, and once a decision closes the next one waiting opens or the
// cards are back.
func (t TabModel) followCard() (TabModel, tea.Cmd) {
	if t.dash.open != "" {
		return t.openCard()
	}
	if !t.answering {
		return t, nil
	}
	if p := t.waiting.panel; p != nil {
		t.card = dashKey(p.Folder, p.ID) // h and l go to others
		return t, nil
	}
	did := t.waiting.finished
	d, _ := t.dash.decision(t.card)
	if did == "" || !d.Waits() {
		return t.closeCard(), nil
	}
	next := t.dash.nextWaiting(t.card)
	t.dash = t.dash.mark(t.card, string(did))
	t.movedAt = timeNow()
	if next == "" {
		return t.closeCard(), nil
	}
	t.dash = t.dash.backOn(next)
	t.dash.open = next
	return t.openCard()
}

// again is whether an enter or a click is the last one twice, which opened a
// decision or answered one, and not one for what shows in its place.
func (t TabModel) again() bool { return timeNow().Sub(t.movedAt) < doubleClick }

// dashHead is what goes over the Dashboard's cards: what was just sent, with its
// countdown, or what serve has to say, then what the tab has.
func (t TabModel) dashHead() []Line {
	m := t.waiting
	m.status, m.panel = "", nil
	out := m.top()
	if t.dashStatus != "" {
		out = append(out, plain(CutToWidth(t.dashStatus, max(1, t.width)), Style{Colour: "warning"}))
	}
	return out
}
