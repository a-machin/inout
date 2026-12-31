package app

// This file times what the user does in the window, for the log of slow moments:
// from the window taking a key to the terminal taking the drawing that
// answers it, and what the time went on.

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
)

const (
	// noBreak is the longest gap between two messages with which the window
	// still counts as busy: a key pressed in it had to wait.
	noBreak = 2 * time.Millisecond
	// nothingNew is how long after a drawing the terminal would have been
	// given it, if it had been any different from the last.
	nothingNew = 3 * frame
	// inARow is the longest gap between two keys with which the second is
	// still part of the wait for an answer to the first.
	inARow = time.Second
	// noAnswer is how long after a key what a program draws isn't its answer:
	// the program ignored the key, and has now drawn something of its own.
	noAnswer = 30 * time.Second
	// ignored is how long after a click or a scroll with nothing new the program
	// has most likely ignored it, and they're counted apart.
	ignored = time.Second
)

// timing is what is being timed in a Paced. The terminal is written to in a
// goroutine of Bubble Tea's own.
type timing struct {
	mu   sync.Mutex
	felt *felt // what the user did, until it's on screen
	// writing is that the terminal is still taking what it was given.
	writing bool
	// opening times InOut opening, nil once it has. next is what the terminal
	// is to be given next that's part of it, and going what it's taking.
	opening     *perflog.Opening
	next, going showing

	// Only the window's own goroutine uses these.
	busy  perflog.Mark // when it last had nothing to do
	ended perflog.Mark // when it last finished something
}

// showing is what a drawing puts on screen while InOut opens.
type showing int

const (
	showsNothing showing = iota
	showsLoading         // the loading screen
	showsWindow          // the window itself
)

// felt is something the user did, on its way to the screen.
type felt struct {
	what  perflog.What
	began perflog.Mark
	parts perflog.Entry
	// tab is the tab whose rows are the answer, "" when the next drawing is
	// or once they have come. program says a program has to answer, and may
	// have nothing to say.
	tab     string
	program bool
	last    time.Time // when the user last gave that program something
	at      time.Time // when the last part ended
	drawn   bool

	keys, wheels, clicks, pastes int // how many of each it is
}

func millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// next is the time since the last part, and starts the one after.
func (f *felt) next(now time.Time) float64 {
	d := now.Sub(f.at)
	f.at = now
	return millis(d)
}

// add counts one more thing the user did, a what.
func (f *felt) add(what perflog.What) {
	switch what {
	case perflog.Key:
		f.keys++
	case perflog.Wheel:
		f.wheels++
	case perflog.Click:
		f.clicks++
	case perflog.Paste:
		f.pastes++
	}
}

// log gives f to the log, now that it's over.
func (f *felt) log() {
	what := f.what
	if what == perflog.Several {
		f.parts.Keys, f.parts.Wheels, f.parts.Clicks, f.parts.Pastes = f.keys, f.wheels, f.clicks, f.pastes
	}
	if f.program && f.keys+f.pastes == 0 && f.parts.Answer >= millis(ignored) {
		f.parts.Name, what = what.String(), perflog.Nothing
	}
	perflog.Felt(what, f.began, f.parts)
}

// same reports whether what the user did was drawn and looked no different, so the terminal
// was given nothing.
func (t *timing) same(now time.Time) bool {
	return t.felt.drawn && !t.writing && now.Sub(t.felt.at) > nothingNew
}

// inputOf is what msg is, if it's something the user did that is answered.
func inputOf(msg tea.Msg) (perflog.What, bool) {
	switch msg.(type) {
	case tea.KeyPressMsg:
		return perflog.Key, true
	case tea.MouseClickMsg:
		return perflog.Click, true
	case tea.MouseWheelMsg:
		return perflog.Wheel, true
	case tea.PasteMsg:
		return perflog.Paste, true
	}
	return 0, false
}

// begin starts timing the handling of a message.
func (t *timing) begin() perflog.Mark {
	m := perflog.Begin()
	if t.busy.At.IsZero() || m.At.Sub(t.ended.At) > noBreak {
		// The stretch without a break that ended with the last thing done.
		perflog.Stretch(perflog.Busy, "", t.busy, t.ended)
		t.busy = m
	}
	return m
}

// updated notes that the window, now m, has handled msg, which began at
// from with tab was open and had on screen. passed says a program was given
// it.
func (t *timing) updated(m *Model, msg tea.Msg, from perflog.Mark, was string, had []protocol.ShownTab, passed bool) {
	perflog.Updated(msg, from)
	if from.At.IsZero() {
		return // no log
	}
	t.ended = perflog.Begin()
	now := t.ended.At
	if s, ok := msg.(serverMsg); ok {
		perflog.Since(perflog.Waited, s.msg.Type, s.came)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	what, ok := inputOf(msg)
	if !ok {
		s, ok := msg.(serverMsg)
		if f := t.felt; ok && f != nil && f.tab != "" && s.has(func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == f.tab }) {
			if f.program && now.Sub(f.last) > noAnswer {
				t.felt = nil
				return
			}
			f.parts.Answer, f.tab = f.next(now), ""
		}
		return
	}
	open := m.termID()
	if f := t.felt; f != nil && passed && open == was && f.program && f.tab == m.inputTab && now.Sub(f.last) < inARow {
		// The first is still waiting, and what comes next answers it before
		// this one.
		f.what, f.last = perflog.Several, now
		f.parts.More++
		f.add(what)
		return
	}
	t.leave()
	f := &felt{what: what, began: from, at: from.At, last: now}
	f.parts.Handle = f.next(now)
	f.add(what)
	switch {
	case open != was && open != "":
		f.what = perflog.Switch
		if !stillThere(open, had, m.sentShown) {
			f.tab = open
		}
	case passed:
		f.tab, f.program = m.inputTab, true
		f.parts.Tab = m.sortOf(f.tab)
	}
	t.felt = f
}

// sortOfTab is what sort of tab t is, for the log: one of InOut's own words,
// and never a name the tab or its agent has.
func sortOfTab(t *protocol.TabInfo) string {
	agent := t.OtherAgent
	if startedAgent(*t) {
		agent = cmp.Or(t.Agent, agent)
	}
	switch {
	case strings.EqualFold(agent, "codex"):
		return "codex"
	case agent != "" && !hasClaude(*t) || startedAgent(*t):
		return "other"
	case hasClaude(*t):
		return "claude"
	case t.Kind == "shell":
		return "shell"
	}
	return "other"
}

// sortOf is sortOfTab for the tab, float or panel id.
func (m *Model) sortOf(id string) string {
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats} {
		if i := tabIndex(list, id); i >= 0 {
			return sortOfTab(&list[i])
		}
	}
	return "other"
}

// stillThere reports whether tab was on screen already, at the size it has
// now, as one under a float is. The server has nothing to send for it.
func stillThere(tab string, had, now []protocol.ShownTab) bool {
	is := func(s protocol.ShownTab) bool { return s.Tab == tab }
	i, j := slices.IndexFunc(had, is), slices.IndexFunc(now, is)
	return i >= 0 && j >= 0 && had[i].Cols == now[j].Cols && had[i].Rows == now[j].Rows
}

// leave gives up on what was being timed, as the user has gone on to something
// else. If InOut hadn't answered it for long enough to be slow, that counts.
func (t *timing) leave() {
	f, now := t.felt, perflog.Now()
	if f == nil {
		return
	}
	same := t.same(now)
	t.felt = nil
	if f.program && f.tab != "" || same || now.Sub(f.began.At) < f.what.Slow() {
		return
	}
	if f.drawn {
		f.parts.Write = f.next(now) // so far
	}
	f.parts.CutShort = true
	f.log()
}

// step is what InOut waits for next while it opens.
func (t *timing) step(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.opening.Step(name)
}

// shows notes what the drawing just made puts on screen while InOut opens.
func (t *timing) shows(what showing) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.opening != nil {
		t.next = max(t.next, what)
	}
}

// drawing starts timing a drawing.
func (t *timing) drawing() perflog.Mark {
	from := t.begin()
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.felt
	switch {
	case f == nil || from.At.IsZero():
	case t.same(from.At):
		t.felt = nil
	case f.tab == "" && !f.drawn:
		f.parts.Hold = f.next(from.At)
	}
	return from
}

// drew notes that the drawing begun at from is done.
func (t *timing) drew(from perflog.Mark) {
	perflog.End(perflog.Draw, "", from)
	if from.At.IsZero() {
		return
	}
	t.ended = perflog.Begin()
	t.mu.Lock()
	defer t.mu.Unlock()
	if f := t.felt; f != nil && f.tab == "" && !f.drawn {
		f.parts.Draw, f.drawn = f.next(t.ended.At), true
	}
}

// write notes that the terminal is being given something.
func (t *timing) write() time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.writing = true
	t.going, t.next = t.next, showsNothing
	return perflog.Now()
}

// wrote notes that the terminal has taken n bytes, given to it at from.
func (t *timing) wrote(n int, from time.Time) {
	perflog.Sent("terminal", n)
	perflog.Since(perflog.Write, "", from)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.writing = false
	switch t.going {
	case showsLoading:
		t.opening.Shown()
	case showsWindow:
		t.opening.Shown()
		t.opening.Done(true)
		t.opening = nil
	}
	t.going = showsNothing
	if f := t.felt; f != nil && f.drawn && !from.Before(f.at) { // else it's an earlier drawing
		f.parts.Write = f.next(perflog.Now())
		f.log()
		t.felt = nil
	}
}

// Terminal is the terminal the window is drawn in, for tea.WithOutput: file,
// with what p draws timed until it's written there.
func (p *Paced) Terminal(file *os.File) *Terminal { return &Terminal{file, &p.timing} }

// Terminal is a terminal whose writes are timed.
type Terminal struct {
	*os.File
	t *timing
}

func (o *Terminal) Write(b []byte) (int, error) {
	from := o.t.write()
	n, err := o.File.Write(b)
	o.t.wrote(n, from)
	return n, err
}
