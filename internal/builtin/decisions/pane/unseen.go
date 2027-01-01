package pane

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// When the decision the user is on goes without the user having answered it (taken as the
// session's own call, answered in another window, withdrawn), what takes its
// place is one the user hasn't read, and a key already on its way would answer it. So
// nothing pressed or clicked counts until the user has paused, and the notice says why
// the first one went. After the user's own answer it goes on at once.

// lookFirst is the pause: from the change, and again from each press during it.
// It's as long as InOut's own (typingPause there). InOut keeps the keys itself
// when no decision is left (whyLeft), so the two never follow each other.
const lookFirst = time.Second

// ownFor is how long after the user did something with a decision its going is the user's.
// It covers the wait in which it can be taken back (UndoWindow), which ends this
// too, and the next look at the files.
const ownFor = UndoWindow + 5*time.Second

const pauseFirst = " Pause before you answer another."

// pauseAtAll is for one there's nothing to answer after: it's on its way, and
// the keys there take it back or scroll.
const pauseAtAll = " Pause before you press anything else."

// unseen is what holds the keys back, until until. why is what happened, and text
// what the notice says: that, and to pause while it lasts. typing is that a box was open as it changed, so letters are more of its text.
type unseen struct {
	until     time.Time
	why, text string
	typing    bool
	// again is that the pane has just started in the place of another, rather than
	// that a decision went.
	again bool
}

func unseenAfter(why string, typing bool) unseen {
	return unseen{until: timeNow().Add(lookFirst), why: strings.TrimSuffix(why, "."), text: why + pauseFirst, typing: typing}
}

// unseenTyping is the wait as the box of the only one closes under what the user types.
func unseenTyping(why string) unseen {
	u := unseenAfter(why, true)
	u.text = u.why + "." + pauseAtAll
	return u
}

// unseenOver comes once a wait may be over, so the notice stops asking for one.
type unseenOver struct{}

// endsAfter sends unseenOver for the wait u, when it's a later one than before.
func (u unseen) endsAfter(before unseen) tea.Cmd {
	if !u.until.After(before.until) {
		return nil
	}
	return later(u.until.Sub(timeNow()), func(time.Time) tea.Msg { return unseenOver{} })
}

// over is u and the notice status once the wait is over: only what happened.
func (u unseen) over(status string) (unseen, string) {
	if u.why == "" || u.waits() {
		return u, status
	}
	was := u.text
	u.text = u.why + "."
	if status == was {
		status = u.text
	}
	return u, status
}

func (u unseen) waits() bool { return timeNow().Before(u.until) }

// stops is whether msg is a press to drop, and u after it. The keys that leave
// go through, and so does u: they answer nothing, and an answer can only be
// taken back for a few seconds.
func (u unseen) stops(msg tea.Msg) (unseen, bool) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if k := msg.String(); k == "esc" || k == "ctrl+c" || k == "u" && !u.typing {
			return u, false
		}
	case tea.MouseClickMsg:
	default:
		return u, false
	}
	if !u.waits() {
		return u, false
	}
	u.until = timeNow().Add(lookFirst)
	return u, true
}

// ownDone is the decision the user last did something with that takes it away, and
// when.
type ownDone struct {
	key string
	at  time.Time
}

func ownNow(folder, id string) ownDone { return ownDone{pendingKey(folder, id), timeNow()} }

func (o ownDone) is(d Decision) bool {
	return o.key == pendingKey(d.Folder, d.ID) && timeNow().Sub(o.at) < ownFor
}

// did is whether the user has just done something that takes d away as it was, in this
// program or another of InOut's (Did).
func (s Snapshot) did(d Decision) bool {
	x, ok := s.Did[pendingKey(d.Folder, d.ID)]
	return ok && !(x.Saved && d.State == "ready") && timeNow().Sub(x.At) < ownFor
}

func (m Model) mine(d Decision) bool        { return m.own.is(d) || m.snap.did(d) }
func (m OverlayModel) mine(d Decision) bool { return m.own.is(d) || m.snap.did(d) }

// refused is whether serve has something new to say and o's decision still waits
// among ds, or is still Claude's call, so what the user did with it may not have been
// done.
func (o ownDone) refused(was, notice string, ds []Decision) bool {
	return notice != "" && notice != was && slices.ContainsFunc(ds, func(d Decision) bool {
		return o.key == pendingKey(d.Folder, d.ID) && (waitsForUser(d) || d.DecidedBy == "claude" && !d.Overruled && d.AgreedAt == "")
	})
}

func decisionsOf(cs []Call) []Decision {
	var out []Decision
	for _, c := range cs {
		out = append(out, c.Decision)
	}
	return out
}

// whyGone is why was isn't waiting any more, from the copy of it among now.
func whyGone(was Decision, now []Decision) string {
	i := slices.IndexFunc(now, func(d Decision) bool { return sameDecision(d, was) })
	if i < 0 {
		return was.ID + " isn't waiting any more."
	}
	switch d := now[i]; {
	case d.State == "withdrawn" && was.Holding:
		return d.ID + " is marked not needed."
	case d.State == "withdrawn":
		return d.ID + " was withdrawn."
	case d.State == "superseded":
		return d.ID + " was replaced by another decision."
	case d.State == "parked":
		return d.ID + " was put aside."
	case (was.Holding || was.State == "ready") && !waitsForUser(d):
		return "Your answer to " + d.ID + " has gone."
	case BeingChecked(d):
		return d.ID + " is being checked again."
	case d.ClaudesCall() && !d.Overruled:
		return d.ID + " was taken as the session's own call."
	case waitsForUser(d):
		return "The list has changed."
	case d.Holding:
		return d.ID + " was answered in another window."
	case d.Answer != nil:
		return d.ID + " was answered." // in another window, or in the chat
	}
	return was.ID + " isn't waiting any more."
}

// The strip and the pane.

// under is the decision the user's keys act on, if any: the one open, or the row the
// ring is on in a list.
func (m Model) under() (Decision, bool) {
	switch m.screen {
	case screenDecision:
		return m.dv.dec, true
	case screenCalls:
		if m.overruling != nil {
			return *m.overruling, true
		}
		if a := m.overruleWhy; a != nil {
			return Decision{Folder: a.Folder, ID: a.ID}, true
		}
		c, ok := m.ringedCall()
		return c.Decision, ok
	case screenHeld, screenSession:
		key := m.stripSel
		if m.screen == screenSession {
			if d, reading := m.listOpen(); reading {
				return d, true
			}
			key = m.listRing()
		}
		for _, d := range m.snap.Decisions {
			if tabKey(d) == key {
				return d, true
			}
		}
		return Decision{}, false
	}
	if m.cfg.Strip {
		return Decision{}, false
	}
	if m.every {
		for _, p := range m.snap.Every {
			for _, t := range p.Tabs {
				for _, d := range t.Decisions {
					if everyKey(d) == m.everyRing {
						return d, true
					}
				}
			}
		}
		return Decision{}, false
	}
	id, on := strings.CutPrefix(m.list.Ring, "row:")
	for _, d := range m.snap.Decisions {
		if on && d.ID == id {
			return d, true
		}
	}
	return Decision{}, false
}

// answering is whether the user is on a decision, not a call or a list.
func (m Model) answering() bool { return m.screen == screenDecision && !m.dv.call }

// changedUnder holds the user's keys back when msg has put another decision under them
// than before had. That's a snapshot's doing, or a key's that closed the box of
// one that had gone already: it stays while its box is open.
func (m Model) changedUnder(before Model, msg tea.Msg) Model {
	_, typing := before.activeField()
	s, snapshot := msg.(Snapshot)
	if snapshot && before.dv.went == "" && m.dv.went != "" && m.unseen.waits() {
		return m // wentElsewhere has said why
	}
	if snapshot {
		if s.View != "" && s.View != "open" || s.Session != before.snap.Session || s.Tab.ID != before.snap.Tab.ID {
			if m.unseen.again && m.unseen.waits() {
				return m // serve has only now found where the window is
			}
			if m.status == m.unseen.text {
				m.status = ""
			}
			m.unseen = unseen{}
			return m // the user went there
		}
		if m.own.refused(before.snap.Notice, s.Notice, append(decisionsOf(m.snap.Calls), m.snap.Decisions...)) {
			m.own = ownDone{}
		}
		if s.View == "open" && !(before.answering() && m.answering()) {
			return m // stepping in is no look at what has just come up: a wait goes on
		}
	} else if _, still := m.activeField(); !typing || still && m.screen == screenCalls ||
		!(before.answering() && m.answering() && m.cfg.Strip) && !(before.screen == screenCalls && m.screen == screenCalls) {
		return m
	}
	was, had := before.under()
	is, has := m.under()
	if snapshot && typing && had && has && sameDecision(was, is) && m.screen == screenHeld && !m.mine(was) {
		// Answered elsewhere, its box has closed under what the user was typing.
		m.unseen = unseenTyping(m.whyGone(was))
		if !m.blurred {
			m.status = m.unseen.text
		}
		return m
	}
	// One on its way had nothing to answer, so what comes after it is unread.
	// And one on its way takes no answer.
	if !had || !has || sameDecision(was, is) || m.mine(was) && !was.Holding || was.Holding && is.Holding {
		return m
	}
	switch {
	case m.cfg.Strip && (!m.blurred || s.View == "open") && m.stillThere(was):
		return m // on the one u took back, or stepping in after a jump elsewhere
	case m.screen == screenSession && slices.ContainsFunc(m.listed(), func(d Decision) bool { return sameDecision(d, was) }):
		return m // away from the strip, a new one came in at the top
	}
	why := m.whyGone(was)
	if !before.answering() && before.screen != screenHeld && was.ClaudesCall() {
		why = was.ID + " isn't in the list any more."
	}
	m.unseen = unseenAfter(why, typing)
	if !m.blurred {
		m.status = m.unseen.text
	}
	return m
}

// whyLeft is why the last decision went, for InOut to say as it holds what is
// typed next. "" when it was the user's own doing: an answer sent, or marked not needed.
// Never in the middle of a word, whoever's doing it was.
func (m Model) whyLeft(before Model) string {
	if before.unseen.waits() {
		return before.unseen.why // The user was told, and has yet to pause
	}
	was, had := before.under()
	_, typing := before.activeField()
	if !had || was.Holding || m.mine(was) && !typing {
		return ""
	}
	return strings.TrimSuffix(m.whyGone(was), ".")
}

// stillThere is whether d has its tab, with no answer on its way.
func (m Model) stillThere(d Decision) bool {
	return slices.ContainsFunc(stripTabs(m.snap.Decisions), func(x Decision) bool { return sameDecision(x, d) && !x.Holding })
}

func (m Model) whyGone(was Decision) string {
	if h := m.holdOf(tabKey(was)); h != nil && h.Kind == "withdraw" {
		return was.ID + " was marked not needed in another window."
	}
	return whyGone(was, m.snap.Decisions)
}

// The decisions tab's lists, and a decision open in one.

// ringed is the decision the ring is on in the list.
func (m OverlayModel) ringed() (Decision, bool) {
	if m.snap.Overlay == nil {
		return Decision{}, false
	}
	at, on := m.body().At[m.ring]
	return at.Dec, on && at.Fold == ""
}

// whyGone is why d isn't in the list any more, as far as the list knows.
func (m OverlayModel) whyGone(d Decision) string {
	o := m.snap.Overlay
	if o == nil {
		return whyGone(d, nil)
	}
	key := pendingKey(d.Folder, d.ID)
	for _, h := range o.Holds {
		switch {
		case !slices.Contains(h.Keys, key):
		case h.Kind == "withdraw":
			return d.ID + " was marked not needed in another window."
		default:
			return d.ID + " was answered in another window."
		}
	}
	for _, c := range o.Calls {
		if sameDecision(c.Decision, d) {
			return whyGone(d, []Decision{c.Decision})
		}
	}
	for _, g := range o.Groups {
		if slices.ContainsFunc(g.Decisions, func(x Decision) bool { return sameDecision(x, d) }) {
			return "The list has changed."
		}
	}
	return whyGone(d, o.Gone)
}

// changedUnder holds the user's keys back when a snapshot has closed the decision open
// before, or put the ring on another row.
func (m OverlayModel) changedUnder(before OverlayModel) OverlayModel {
	if o := m.snap.Overlay; o != nil {
		for _, g := range o.Groups {
			if m.own.refused(before.snap.Notice, m.snap.Notice, g.Decisions) {
				m.own = ownDone{}
			}
		}
		if m.own.refused(before.snap.Notice, m.snap.Notice, decisionsOf(o.Calls)) {
			m.own = ownDone{}
		}
	}
	if before.panel != nil {
		if m.panel == nil && m.mine(Decision{Folder: before.panel.Folder, ID: before.panel.ID}) {
			m.status, m.left = "", "" // The user's own answer, opened again before serve had it
			return m
		}
		if m.panel == nil { // panelGone has said why
			m.unseen = unseenAfter(m.status, before.panel.Box != "")
			if !m.blurred {
				m.status = m.unseen.text
			}
		}
		return m
	}
	was, had := before.ringed()
	is, has := m.ringed()
	if m.blurred || !had || !has || sameDecision(was, is) || m.mine(was) {
		return m
	}
	why := m.whyGone(was)
	if was.ClaudesCall() {
		why = was.ID + " isn't in the list any more."
	}
	m.unseen = unseenAfter(why, false)
	m.status = m.unseen.text
	return m
}

// selected is the card the Dashboard's keys are on.
func (m DashModel) selected() (Decision, bool) {
	items := m.items()
	if m.focusLeft || len(items) == 0 {
		return Decision{}, false
	}
	it := items[m.selIndex(items)]
	return it.D.Decision, it.Fold == 0
}

// cardChanged holds the user's keys back when serve or a look at the files has put them
// on another card than before had. Not as the user comes to the cards, nor when a new
// one came in over one that was settled.
func (t TabModel) cardChanged(before DashModel) TabModel {
	was, had := before.selected()
	is, has := t.dash.selected()
	if t.blurred || !t.cardsSeen || t.active() != viewDash || !had || !waitsForUser(was) || !has || sameDecision(was, is) || t.waiting.mine(was) {
		return t
	}
	var all []Decision
	for _, d := range t.dash.all {
		all = append(all, d.Decision)
	}
	why := whyGone(was, all)
	if t.waiting.mayBeHeld(was) { // the files don't say so yet
		why = t.waiting.whyGone(was)
	}
	t.waiting.unseen = unseenAfter(why, false)
	t.dashStatus = t.waiting.unseen.text
	return t
}

// holdsBack is whether msg is a press the view that shows drops, as what it was
// for has gone.
func (t TabModel) holdsBack(msg tea.Msg) (TabModel, bool) {
	m := &t.waiting // the Dashboard's decisions open in it
	if t.active() == viewBoard {
		m = &t.board
	}
	u, stop := m.unseen.stops(msg)
	if !stop {
		return t, false
	}
	m.unseen = u
	if t.active() == viewDash {
		t.dashStatus = u.text
	} else {
		m.status = u.text
	}
	return t, true
}
