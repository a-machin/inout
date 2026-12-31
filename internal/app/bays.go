package app

// This file is column 2 grouped by stage: a project's sessions under headings
// that say how far their work has got (internal/stage works that out, in the
// server). It's off until the user turns it on from the palette, and the list by
// parent is what shows without it.
//
// Rows that move by themselves are no good to someone about to press one, so
// what's under which heading is kept (seats) and worked out again only by
// settleBays, after a message has been handled and while nobody is using the
// list. A session whose stage has changed since says its real one on its row
// until then.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/stage"
)

// baysRest is how long the rows stay put after a key, a click, the wheel or
// the pointer moving in the list.
const baysRest = 3 * time.Second

// stopGrouping is what the palette's row is called while it's on.
const stopGrouping = "Stop grouping sessions by stage"

// bayOrder is the headings from top to bottom, by the stage they're for. The
// last, no stage, is for shells, reviewers and whatever else has none.
var bayOrder = []string{stage.Plan, stage.Build, stage.Test, stage.Passed, stage.Batch, stage.In, ""}

// bayGroup starts the Group of a stage's heading: its stage follows.
const bayGroup = "stage "

// baysAgain is how long after a new connection the rows wait for a server that
// has just started to work the stages out again. It does that in a few seconds.
const baysAgain = 30 * time.Second

// noStage is what a row waiting to move says when its session has no stage now.
const noStage = "no stage"

// bays is column 2 grouped by stage.
type bays struct {
	on    bool
	laid  string    // what column 2 listed when seats was worked out (listing), "" for never
	seats []seat    // the project's sessions, from top to bottom
	used  time.Time // when the user last did something in the list
	again time.Time // when the window last connected again, until the stages are back
}

// seat is a session and the stage whose heading it's under.
type seat struct{ tab, stage string }

// bayName is the heading for a stage, in the Session block's words for it.
func bayName(of string) string {
	if of == "" {
		return "OTHER SESSIONS"
	}
	return strings.ToUpper(stageNames[of])
}

// bayOf is the stage whose heading tab t belongs under now.
func bayOf(t *protocol.TabInfo) string {
	if stageNames[t.Stage] == "" {
		return "" // one a newer server knows
	}
	return t.Stage
}

// grouped reports whether column 2 shows sessions by stage now: it's on, and
// it lists a project's.
func (m *Model) grouped() bool {
	return m.shell.list.bays.on && m.shell.scope != ScopeEverything && m.viewed() != ""
}

// seatsNow is the project's sessions by stage as they are now, in the order
// they're numbered under each heading.
func (m *Model) seatsNow() []seat {
	by := map[string][]seat{}
	rows := barorder.Rows(m.allTabs, m.projects, m.viewed())
	for _, r := range rows {
		if i := tabIndex(m.allTabs, r.Tab); i >= 0 {
			of := bayOf(&m.allTabs[i])
			by[of] = append(by[of], seat{r.Tab, of})
		}
	}
	out := make([]seat, 0, len(rows))
	for _, of := range bayOrder {
		out = append(out, by[of]...)
	}
	return out
}

// bayUsed notes when msg is the user using the list, before it's handled: a key
// while it has the keys, or the mouse over it. Filter calls it too, as most of
// the pointer's moves go no further.
func (m *Model) bayUsed(msg tea.Msg) {
	if !m.shell.list.bays.on {
		return
	}
	used := false
	switch msg := msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		used = m.listHasKeys()
	case tea.MouseMsg:
		defer m.keepAnswers()() // where the blocks are is asked for each
		e := msg.Mouse()
		id, _, _ := m.BlockAt(e.X, e.Y)
		used = id == BlockList
	}
	if used {
		m.shell.list.bays.used = m.now()
	}
}

// listHasKeys reports whether column 2 has the keys, or gets them back when
// the open float closes. The Session block counts as it: it's about the
// highlighted row.
func (m *Model) listHasKeys() bool {
	is := func(b BlockID) bool { return b == BlockList || b == BlockSession }
	return is(m.shell.focus) || m.shell.float != nil && is(m.shell.back)
}

// baysHeld reports whether the rows stay where they are for now: the user is using
// the list, has a button down, or has pressed the prefix and not yet its key.
func (m *Model) baysHeld() bool {
	b := m.shell.list
	since := m.now().Sub(b.bays.used)
	return m.listHasKeys() || b.held != nil || m.shell.drag != BlockNone || m.mode == modePrefix ||
		since >= 0 && since < baysRest
}

// settleBays moves the rows to where they belong, once msg has been handled.
// Handling what the user did never moves one, so none goes between a press and what
// it does. A list of something else than before has nothing to keep still.
func (m *Model) settleBays(msg tea.Msg) {
	b := &m.shell.list.bays
	if !b.on || m.rejoining {
		return // a new connection starts at the top level, and is on its way back
	}
	if !m.grouped() {
		b.laid, b.seats = "", nil
		return
	}
	now := listing(m)
	seats := m.seatsNow()
	if b.laid == now {
		input := false
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
			input = true
		}
		if input || m.baysHeld() || m.stagesToCome(seats) {
			b.seats = joined(b.seats, seats) // so two that come don't change places
			return
		}
		if slices.Equal(b.seats, seats) {
			return
		}
	}
	b.laid, b.seats = now, seats
	m.kept.look = nil // msg may be one that leaves the columns as they were
}

// baysDue reports whether a row is waiting to move, so the window's tick has to
// go on for it to.
func (m *Model) baysDue() bool {
	b := &m.shell.list.bays
	return m.grouped() && b.laid == listing(m) && !slices.Equal(b.seats, m.seatsNow())
}

// stagesToCome reports whether the server has just started and hasn't worked
// out again the stage of a session that had one.
func (m *Model) stagesToCome(now []seat) bool {
	b := &m.shell.list.bays
	if b.again.IsZero() {
		return false
	}
	if m.now().Sub(b.again) < baysAgain && slices.ContainsFunc(now, func(s seat) bool {
		return s.stage == "" && slices.ContainsFunc(b.seats, func(was seat) bool { return was.tab == s.tab && was.stage != "" })
	}) {
		return true
	}
	b.again = time.Time{}
	return false
}

// joined is seats with the sessions of now that have none at the very end,
// where they push nothing.
func joined(seats, now []seat) []seat {
	had := make(map[string]bool, len(seats))
	for _, s := range seats {
		had[s.tab] = true
	}
	for _, s := range now {
		if !had[s.tab] {
			seats = append(seats, seat{tab: s.tab})
		}
	}
	return seats
}

// seated is where the sessions go in the list being drawn: where they were,
// less those that have gone.
func (m *Model) seated() []seat {
	b, now := &m.shell.list.bays, m.seatsNow()
	if b.laid != listing(m) {
		return now
	}
	here := make(map[string]bool, len(now))
	for _, s := range now {
		here[s.tab] = true
	}
	out := make([]seat, 0, len(now))
	for _, s := range b.seats {
		if here[s.tab] {
			out = append(out, s)
		}
	}
	return joined(out, now)
}

// bayRow is the place in rows of the folded heading session tab is under, -1
// when it's under none.
func (m *Model) bayRow(rows []listRow, tab string) int {
	if !m.grouped() {
		return -1
	}
	for _, s := range m.seated() {
		if s.tab == tab {
			return slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrHeading && r.Group == bayGroup+s.stage })
		}
	}
	return -1
}

// bayRows is rows, those of tabs as the list by parent has them, under their
// stages' headings. Their numbers go with them.
func (m *Model) bayRows(rows []listRow, tabs []protocol.TabInfo) []listRow {
	at, here := make(map[string]int, len(rows)), make([]seat, len(rows))
	for i := range tabs {
		at[tabs[i].ID], here[i].tab = i, tabs[i].ID
	}
	seats := m.shell.list.bays.seats
	if m.shell.list.bays.laid != listing(m) {
		seats = m.seatsNow()
	}
	out := make([]listRow, 0, len(rows)+len(bayOrder))
	heading, n := -1, 0
	for _, s := range joined(slices.Clip(seats), here) {
		i, ok := at[s.tab]
		if !ok {
			continue
		}
		if group := bayGroup + s.stage; heading < 0 || out[heading].Group != group {
			heading, n = len(out), 0
			out = append(out, listRow{Kind: lrHeading, Group: group, Selectable: true})
		}
		r := rows[i]
		r.Depth = 0
		if r.Stage != mostlyDoneWords {
			r.Stage = "" // the heading says it
		}
		if of := bayOf(&tabs[i]); of != s.stage {
			r.Stage, r.Moving = of, true
			if r.Stage == "" {
				r.Stage = noStage
			}
			out[heading].Leaving++
		}
		out = append(out, r)
		n++
		out[heading].Left = bayName(s.stage) + " " + strconv.Itoa(n)
		if r.Purple {
			out[heading].Waiting++
		}
	}
	return out
}

// isBay reports whether r is a stage's heading, which is under SESSIONS.
func (r listRow) isBay() bool { return r.Kind == lrHeading && strings.HasPrefix(r.Group, bayGroup) }

// groupByStage turns grouping by stage on, or off again, and has that saved.
func (m *Model) groupByStage() {
	b := &m.shell.list.bays
	*b = bays{on: !b.on}
	on := b.on
	m.save(toSave{byStage: &on})
	m.notice = "Sessions are listed by parent again"
	if on {
		m.notice = "Sessions are grouped by stage, in every project"
	}
}
