package app

// This file times what Ash does in the window, for the log of slow moments:
// from the window taking a key to the terminal taking the drawing that
// answers it, and what the time went on.

import (
	"os"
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
)

// timing is what is being timed in a Paced. The terminal is written to in a
// goroutine of Bubble Tea's own.
type timing struct {
	mu   sync.Mutex
	felt *felt // the last thing Ash did, until it's on screen

	// Only the window's own goroutine uses these.
	busy  time.Time // when it last had nothing to do
	ended time.Time // when it last finished something
}

// felt is something Ash did, on its way to the screen.
type felt struct {
	what  perflog.What
	began perflog.Mark
	parts perflog.Entry
	// tab is the tab whose rows are the answer, "" when the next drawing is
	// or once they have come. program says a program has to answer, and may
	// have nothing to say.
	tab     string
	program bool
	at      time.Time // when the last part ended
	drawn   bool
}

func millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// next is the time since the last part, and starts the one after.
func (f *felt) next(now time.Time) float64 {
	d := now.Sub(f.at)
	f.at = now
	return millis(d)
}

// same reports whether f was drawn and looked no different, so the terminal
// was given nothing.
func (f *felt) same(now time.Time) bool { return f.drawn && now.Sub(f.at) > nothingNew }

// inputOf is what msg is, if it's something Ash did that is answered.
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
	if t.busy.IsZero() || m.At.Sub(t.ended) > noBreak {
		// The stretch without a break that ended with the last thing done.
		perflog.Between(perflog.Busy, "", t.busy, t.ended)
		t.busy = m.At
	}
	return m
}

// updated notes that the window, now m, has handled msg, which began at
// from with tab was open. passed says a program was given it.
func (t *timing) updated(m *Model, msg tea.Msg, from perflog.Mark, was string, passed bool) {
	perflog.Updated(msg, from)
	if from.At.IsZero() {
		return // no log
	}
	now := perflog.Now()
	t.ended = now
	if s, ok := msg.(serverMsg); ok {
		perflog.Since(perflog.Waited, s.msg.Type, s.came)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	what, ok := inputOf(msg)
	if !ok {
		s, ok := msg.(serverMsg)
		if f := t.felt; ok && f != nil && f.tab != "" && s.has(func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == f.tab }) {
			f.parts.Answer, f.tab = f.next(now), ""
		}
		return
	}
	t.leave()
	f := &felt{what: what, began: from, at: from.At}
	f.parts.Handle = f.next(now)
	switch open := m.termID(); {
	case open != was && open != "":
		f.what, f.tab = perflog.Switch, open
	case passed:
		f.tab, f.program = m.inputTab, true
	}
	t.felt = f
}

// leave gives up on what was being timed, as Ash has gone on to something
// else. If InOut hadn't answered it for long enough to be slow, that counts.
func (t *timing) leave() {
	f, now := t.felt, perflog.Now()
	t.felt = nil
	if f == nil || f.program && f.tab != "" || f.same(now) || now.Sub(f.began.At) < f.what.Slow() {
		return
	}
	f.parts.Unanswered = true
	perflog.Felt(f.what, f.began, f.parts)
}

// drawing starts timing a drawing.
func (t *timing) drawing() perflog.Mark {
	from := perflog.Begin()
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.felt
	switch {
	case f == nil || from.At.IsZero():
	case f.same(from.At):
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
	t.ended = perflog.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if f := t.felt; f != nil && f.tab == "" && !f.drawn {
		f.parts.Draw, f.drawn = f.next(t.ended), true
	}
}

// wrote notes that the terminal has taken n bytes, given to it at from.
func (t *timing) wrote(n int, from time.Time) {
	perflog.Sent("terminal", n)
	t.mu.Lock()
	defer t.mu.Unlock()
	if f := t.felt; f != nil && f.drawn && !from.Before(f.at) { // else it's an earlier drawing
		f.parts.Write = f.next(perflog.Now())
		perflog.Felt(f.what, f.began, f.parts)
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
	from := perflog.Now()
	n, err := o.File.Write(b)
	o.t.wrote(n, from)
	return n, err
}
