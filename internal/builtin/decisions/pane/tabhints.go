package pane

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The tab's keys go to InOut's bottom bar when they change, when the tab
// comes into view, and after a call to InOut that failed, as it may have
// started again. While InOut refuses them the tab draws them as its last row
// and tries again.

// hintsFirstWait and hintsLongestWait are how long the tab waits to send
// hints again: the first after one refusal, doubling up to the second.
// Variables so a test needn't wait.
var hintsFirstWait, hintsLongestWait = time.Second, 30 * time.Second

// hintSender is what InOut has been told.
type hintSender struct {
	sent hintsNow
	// known is whether sent is what InOut has.
	known bool
	// busy is a send on its way: one goes at a time, so they land in order.
	// waiting is the wait after a refusal, numbered seq.
	busy, waiting bool
	// owed is set when InOut may need them again while a send is on its way:
	// that one may have gone before, so another follows it.
	owed bool
	seq  int
	wait time.Duration
	// refused is set while InOut hasn't taken them, when the tab draws them.
	refused bool
}

// hintsSent is how a send went, and hintsAgain wait seq being over.
// hintsNow is what InOut shows of a program: its keys, and for a float its
// title and what goes at the title's far end.
type hintsNow struct {
	Hints []Hint `json:"hints"`
	Crumb string `json:"crumb,omitempty"`
	Aside string `json:"aside,omitempty"`
	About *about `json:"about,omitempty"`
}

// about is the session or project being looked at, for InOut's line that says how
// much it decides: the session's tab, and its project for one with no tab open.
type about struct {
	Tab     string `json:"tab,omitempty"`
	Project string `json:"project,omitempty"`
}

func (h hintsNow) same(o hintsNow) bool {
	return h.Crumb == o.Crumb && h.Aside == o.Aside && (h.About == nil) == (o.About == nil) && (h.About == nil || *h.About == *o.About) && slices.Equal(h.Hints, o.Hints)
}

func sendHintsNow(cfg Config, now hintsNow) tea.Cmd {
	return func() tea.Msg { return hintsSent{now, callInOut(cfg, "tab-hints", now)} }
}

type (
	hintsSent struct {
		hints hintsNow
		err   error
	}
	hintsAgain struct{ seq int }
)

// again is h with the hints to send once more, now.
func (h hintSender) again() hintSender {
	h = h.forget()
	h.waiting = false
	h.seq++
	return h
}

// forget is h with InOut perhaps not having the hints any more.
func (h hintSender) forget() hintSender {
	h.known, h.owed = false, h.busy
	return h
}

// Hints is the keys that do something in the view showing.
func (t TabModel) Hints() []Hint {
	if list := t.list(); list != nil {
		return list.Hints()
	}
	hs := t.dash.Hints()
	if len(t.waiting.running()) > 0 {
		hs = withOut(append([]Hint{letter("u", "undo")}, hs[:len(hs)-1]...), hs[len(hs)-1])
	}
	return hs
}

// sendHints sends the hints when InOut hasn't got them as they are now.
func (t TabModel) sendHints() (TabModel, tea.Cmd) {
	now := hintsNow{Hints: t.Hints()}
	now.Crumb, now.Aside = t.title()
	now.About = t.about()
	if t.hints.busy || t.hints.waiting || t.hints.known && t.hints.sent.same(now) {
		return t, nil
	}
	t.hints.busy = true
	return t, sendHintsNow(t.cfg, now)
}

// tabCrumb is the float's title over its views.
const tabCrumb = "Global › Decisions"

// title is the float's title and its far end: the views', or where an open
// decision is.
func (t TabModel) title() (crumb, aside string) {
	list := t.list()
	if list == nil {
		return tabCrumb, ""
	}
	if c := list.crumb(); c != "" {
		return c, ""
	}
	if t.view == viewWaiting {
		return tabCrumb, "grouped by session"
	}
	return tabCrumb, ""
}

// about is the session of the decision the user is on, else the one they came from.
func (t TabModel) about() *about {
	o := t.waiting.snap.Overlay
	of := func(d Decision) *about {
		a := about{Project: d.ProjectID}
		if o != nil && d.Session != "" {
			a.Tab = o.Open[d.Session].ID
		}
		if a == (about{}) {
			return nil
		}
		return &a
	}
	if list := t.list(); list != nil {
		if d, _, ok := list.panelDecision(); ok {
			return of(d)
		}
		if at, on := list.body().At[list.ring]; on && at.Fold == "" && at.Dec.ID != "" {
			return of(at.Dec)
		}
	} else if items := t.dash.items(); len(items) > 0 {
		if it := items[t.dash.selIndex(items)]; it.Fold == 0 {
			return of(it.D.Decision)
		}
	}
	if o == nil || o.Here == "" {
		return nil
	}
	return &about{Tab: o.Here}
}

// hintsLanded is a send done: taken, or refused and tried again in a while.
func (t TabModel) hintsLanded(msg hintsSent) (TabModel, tea.Cmd) {
	var cmd tea.Cmd
	t.hints, cmd = t.hints.landed(msg)
	return t, cmd
}

func (h hintSender) landed(msg hintsSent) (hintSender, tea.Cmd) {
	owed := h.owed
	h.busy, h.owed = false, false
	if msg.err == nil {
		h.sent, h.known, h.refused, h.wait = msg.hints, !owed, false, 0
		return h, nil
	}
	h.known, h.refused, h.waiting = false, true, true
	h.wait = min(max(2*h.wait, hintsFirstWait), hintsLongestWait)
	h.seq++
	again := hintsAgain{h.seq}
	return h, later(h.wait, func(time.Time) tea.Msg { return again })
}

// hintLine is hints on one row of width columns. Short of room, the ones
// before the way out go first.
func hintLine(hs []Hint, width int) Line {
	text := func(hs []Hint) string {
		s := ""
		for i, h := range hs {
			if i > 0 {
				s += " · "
			}
			s += h.Key + " " + h.Label
		}
		return s
	}
	for len(hs) > 1 && DisplayWidth(text(hs)) > width {
		hs = append(slices.Clone(hs[:len(hs)-2]), hs[len(hs)-1])
	}
	return plain(text(hs), Style{Dim: true})
}

// sendStripHints sends the strip's keys when InOut hasn't got them as they are
// now. A pane with no InOut to tell has nothing to send.
func (m Model) sendStripHints() (Model, tea.Cmd) {
	if m.cfg.Socket == "" || !m.have || m.snap.Tab.ID == "" {
		return m, nil
	}
	now := hintsNow{Hints: m.stripHints()}
	if !m.cfg.Strip {
		now.Hints = m.paneHints()
		if !m.every {
			now.About = &about{Tab: m.snap.Tab.ID}
		}
	}
	h := &m.hints
	if h.busy || h.waiting || h.known && h.sent.same(now) {
		return m, nil
	}
	h.busy = true
	return m, sendHintsNow(m.cfg, now)
}

func (m Model) stripHintsLanded(msg hintsSent) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.hints, cmd = m.hints.landed(msg)
	m, send := m.sendStripHints()
	return m, batch(cmd, send)
}
