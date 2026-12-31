package app

import (
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// oneLook is what one drawing, or one look at what's under the pointer, has
// worked out already: many parts of the window ask who is waiting, how many
// notifications are unread, what the columns list and where their blocks go.
// It lasts only as long as that (keepAnswers), while nothing the answers come
// from changes, so none is ever out of date. In the real program it goes on
// through messages that change none of it (kept.go).
// What it hands out is shared: nobody changes a list they get from it.
type oneLook struct {
	order    []string
	sessions []waitingSession
	unread   int
	atWork   int
	outside  outside // waitingOutside

	hasOrder, hasSessions, hasUnread, hasAtWork, hasOutside bool

	stacks     []stackAnswer
	list       []listAnswer
	col1       []col1Answer
	everything []everythingAnswer

	columns *columnsDrawn // the columns as drawn (kept.go)
}

// The answers that depend on what was asked, or on something of a block's
// that drawing it changes: each is kept with that.
type (
	stackAnswer struct {
		r     Rect
		top   BlockID // the column's first block
		rects []Rect
		gap   int
	}
	listAnswer struct {
		w      int
		fitted bool // rows, rather than every row there is
		rows   []listRow
	}
	col1Answer struct {
		all, naming bool
		rows        []col1Row
	}
	everythingAnswer struct {
		fits int
		rows []evRow
	}
)

// answered is the answer in list that is the one asked for, which find works
// out and adds the first time.
func answered[T any](list *[]T, is func(*T) bool, find func() T) T {
	for i := range *list {
		if is(&(*list)[i]) {
			return (*list)[i]
		}
	}
	a := find()
	*list = append(*list, a)
	return a
}

// What onWork is told is being worked out.
const (
	askWaitingOrder    = "waitingOrder"
	askWaitingSessions = "waitingSessions"
	askNotesUnread     = "notesUnread"
	askListRows        = "listRows"
	askColumn1Rows     = "column1Rows"
	askEverythingRows  = "everythingRows"
	askColumnStack     = "columnStack"
	askColumns         = "columns"
	askSessionsWorking = "sessionsWorking"
)

// keepAnswers keeps each answer from here until the func it returns is
// called, going on with the last look's while that still holds. Inside another
// keepAnswers it goes on with that one's.
func (m *Model) keepAnswers() (done func()) {
	if m.answers != nil || m.kept.none {
		return func() {}
	}
	m.answers = m.lastLook()
	return func() { m.answers = nil }
}

func (m *Model) working(what string) {
	if m.onWork != nil {
		m.onWork(what)
	}
}

// waitingOrder is the tabs waiting on A, their Claude needing A or having
// flagged the tab, blocked decisions, then the rest, then those they've been to, each oldest first: the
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
	ids := waitingIDs(tabRefs(m.focusTabs(m.allTabs), m.focusTabs(m.openSpaceTabs())), tabRefs(m.focusTabs(m.floats)))
	// A Claude blocked on a decision is the one to go to first, and one the user has
	// been to and left the last.
	var blocked, rest, seen []string
	for _, id := range ids {
		switch i := tabIndex(m.allTabs, id); {
		case i >= 0 && decisionBlocked(m.allTabs[i]):
			blocked = append(blocked, id)
		case i >= 0 && m.allTabs[i].LookSeen && len(m.allTabs[i].Attention) == 1 && m.allTabs[i].State != "needs_you" && m.allTabs[i].State != "error":
			seen = append(seen, id)
		default:
			rest = append(rest, id)
		}
	}
	return slices.Concat(blocked, rest, seen)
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
		if t := &m.allTabs[i]; t.State == "working" && isSession(t.Kind) && m.tabInFocus(t) {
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
