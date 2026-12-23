package app

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// oneLook is what one drawing, or one look at what's under the pointer, has
// worked out already: many parts of the window ask who is waiting and how
// many notifications are unread. It lasts only as long as that (keepAnswers),
// while nothing the answers come from changes, so none is ever out of date.
// What it hands out is shared: nobody changes a list they get from it.
type oneLook struct {
	order    []string
	sessions []waitingSession
	unread   int
	atWork   int

	hasOrder, hasSessions, hasUnread, hasAtWork bool
}

// What onWork is told is being worked out.
const (
	askWaitingOrder    = "waitingOrder"
	askWaitingSessions = "waitingSessions"
	askNotesUnread     = "notesUnread"
	askSessionsWorking = "sessionsWorking"
)

// keepAnswers keeps each answer from here until the func it returns is
// called. Inside another keepAnswers it goes on with that one's.
func (m *Model) keepAnswers() (done func()) {
	if m.answers != nil {
		return func() {}
	}
	m.answers = &oneLook{}
	return func() { m.answers = nil }
}

func (m *Model) working(what string) {
	if m.onWork != nil {
		m.onWork(what)
	}
}

// waitingOrder is the tabs waiting on A, their Claude needing A or having
// flagged the tab, blocked decisions then the rest, each oldest first: the
// floats' shells and pins too, by their own ids. A plugin's space stands for
// its tab.
func (m *Model) waitingOrder() []string {
	a := m.answers
	if a == nil {
		return m.findWaitingOrder()
	}
	if !a.hasOrder {
		a.order, a.hasOrder = m.findWaitingOrder(), true
	}
	return a.order
}

func (m *Model) findWaitingOrder() []string {
	m.working(askWaitingOrder)
	ids := waitingIDs(tabRefs(m.allTabs, m.openSpaceTabs()), tabRefs(m.floats))
	// A Claude blocked on a decision is the one to go to first.
	var blocked, rest []string
	for _, id := range ids {
		if i := tabIndex(m.allTabs, id); i >= 0 && decisionBlocked(m.allTabs[i]) {
			blocked = append(blocked, id)
		} else {
			rest = append(rest, id)
		}
	}
	return append(blocked, rest...)
}

// waitingSessions is every session that needs A, the longest waiting
// first, the floats' shells among them. A plugin's space stands for
// its tab.
func (m *Model) waitingSessions() []waitingSession {
	a := m.answers
	if a == nil {
		return m.findWaitingSessions()
	}
	if !a.hasSessions {
		a.sessions, a.hasSessions = m.findWaitingSessions(), true
	}
	return a.sessions
}

func (m *Model) findWaitingSessions() []waitingSession {
	order := m.waitingOrder()
	m.working(askWaitingSessions)
	// The floats that wait, by the tab each stands for.
	waiting := map[string][]*protocol.TabInfo{}
	for i := range m.floats {
		if t := &m.floats[i]; t.NeedsAttention() {
			id := standsFor(t)
			waiting[id] = append(waiting[id], t)
		}
	}
	lists := [][]protocol.TabInfo{m.allTabs, m.openSpaceTabs()} // as toastTab looks
	out := make([]waitingSession, 0, len(order))
	for _, id := range order {
		var tab *protocol.TabInfo
		for _, list := range lists {
			if i := tabIndex(list, id); i >= 0 {
				tab = &list[i]
				break
			}
		}
		if tab == nil {
			continue
		}
		s := waitingSession{tab: *tab, glyph: "✦"}
		count := func(t *protocol.TabInfo) {
			switch {
			case t.State == "needs_you":
				s.glyph = "●"
			case t.State == "error" && s.glyph != "●":
				s.glyph = "✗"
			}
			if at := waitingSince(*t); at != 0 && (s.since == 0 || at < s.since) {
				s.since = at
			}
		}
		if standsFor(tab) == id && tab.NeedsAttention() {
			count(tab)
		}
		for _, t := range waiting[id] {
			count(t)
		}
		if s.glyph == "✦" && decisionBlocked(s.tab) && s.tab.Look == "" {
			s.glyph = "◆"
		}
		out = append(out, s)
	}
	return slices.Clip(out) // so adding to it makes a copy
}

// sessionsWorking is how many sessions are at work, main agents and those that
// also wait on the person included: what every count of them says, and how many
// the overview shows under Working. A float's shell isn't one.
func (m *Model) sessionsWorking() int {
	a := m.answers
	if a == nil {
		return m.countSessionsWorking()
	}
	if !a.hasAtWork {
		a.atWork, a.hasAtWork = m.countSessionsWorking(), true
	}
	return a.atWork
}

func (m *Model) countSessionsWorking() int {
	m.working(askSessionsWorking)
	n := 0
	for i := range m.allTabs {
		if t := &m.allTabs[i]; t.State == "working" && isSession(t.Kind) {
			n++
		}
	}
	return n
}

// notesUnread is how many unread rows the list would show.
// While the list is up it counts as the list's title does.
func (m *Model) notesUnread() int {
	a := m.answers
	if a == nil {
		return m.countNotesUnread()
	}
	if !a.hasUnread {
		a.unread, a.hasUnread = m.countNotesUnread(), true
	}
	return a.unread
}

func (m *Model) countNotesUnread() int {
	m.working(askNotesUnread)
	in := m.notesInputNow()
	in.Count = true
	return noteUnread(noteRows(in))
}
