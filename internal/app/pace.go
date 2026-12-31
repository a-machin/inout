package app

import (
	"cmp"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// Bubble Tea draws the window after every message, and with sessions working
// that is dozens of drawings a second, whether or not anyone could see the
// difference. Paced is the window with its drawings spaced out:
//
//   - what the user does (a key, a click, a paste, the wheel, a resize) is drawn at
//     once, and so is the first answer to it, so typing never waits;
//   - what goes to a program changes little until the program answers, so its
//     drawing waits up to frame for the answer to be in it: one drawing for a
//     letter, not two, and the letter isn't kept waiting by the first;
//   - with the themes pop-up open what the user does waits for the last drawing's
//     own time to pass, so holding an arrow draws the themes there's time for
//     and never falls behind;
//   - for inputFor after that, what may be more of the answer waits a frame, or
//     as long as the last drawing took;
//   - anything else, such as a session printing, waits restEvery, or longer
//     when drawings are slow, so that drawing takes at most a quarter of the
//     time.
//
// A drawing put off is always made: a tick comes when it is due.
const (
	inputFor  = 500 * time.Millisecond
	frame     = 16 * time.Millisecond // Bubble Tea writes to the terminal no more often
	restEvery = 33 * time.Millisecond // 30 a second
	restMax   = 250 * time.Millisecond
)

// Paced is a tea.Model for the real program. Tests that call Update and then
// View on a Model see every change.
type Paced struct {
	window pacedWindow
	now    func() time.Time
	tick   func(time.Duration, func(time.Time) tea.Msg) tea.Cmd

	last         tea.View // the last drawing
	began, ended time.Time

	input time.Time // when the user last did something
	owed  string    // the tab whose rows are the answer, "" once they are drawn

	draw bool      // the next View draws
	due  time.Time // when what isn't drawn yet is to be, zero when all is
	wake time.Time // when the next tick comes, zero with none on its way

	timing timing // for the log of slow moments
	hangup bool   // onHangup has been called
}

// pacedWindow is a *Model, or a type with one embedded, as the benchmarks'.
type pacedWindow interface {
	tea.Model
	model() *Model
}

func (m *Model) model() *Model { return m }

// NewPaced is window, a *Model, with its drawings spaced out, and keeping
// what it has drawn that stays the same. What it remembers is saved after the
// drawing, and by Left.
func NewPaced(window pacedWindow) *Paced {
	m := window.model()
	m.kept.on, m.saver.after, m.worker.background = true, saveAfter, true
	return &Paced{window: window, now: time.Now, tick: tea.Tick, draw: true}
}

// paceTickMsg is the tick asked for at a time: one that a sooner tick has
// taken the place of does nothing.
type paceTickMsg struct{ at time.Time }

func (p *Paced) Init() tea.Cmd {
	p.onHangup()
	return p.window.Init()
}

// onHangup has what's waiting saved if the terminal's window is closed. Only
// the first call does anything.
func (p *Paced) onHangup() {
	if p.hangup {
		return
	}
	p.hangup = true
	m := p.window.model()
	m.saver.onHangup(func() { m.worker.finish() }) // the server looks at settings.json itself
}

func (p *Paced) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if t, ok := msg.(paceTickMsg); ok {
		if !t.at.Equal(p.wake) {
			return p, nil
		}
		p.wake = time.Time{}
		if at := p.window.model().edgeDue(); !at.IsZero() && !p.now().Before(at) {
			_, cmd := p.window.Update(edgeDueMsg{})
			return p, tea.Batch(cmd, p.drawBy(p.now()))
		}
		edge := p.wakeForEdge()
		if p.due.IsZero() {
			return p, edge // drawn meanwhile
		}
		return p, tea.Batch(edge, p.drawBy(p.due))
	}
	m := p.window.model()
	sent, was, had, from := m.inputs, m.termID(), m.sentShown, p.timing.begin()
	_, cmd := p.window.Update(msg)
	p.timing.updated(m, msg, from, was, had, m.inputs > sent)
	by := p.drawFor(msg, m.inputs > sent)
	if !p.due.IsZero() && p.due.Before(by) {
		by = p.due
	}
	return p, tea.Batch(cmd, p.drawBy(by), p.wakeForEdge())
}

// drawFor is when what msg changed is to be drawn. passed says that it was
// input a program was given.
func (p *Paced) drawFor(msg tea.Msg, passed bool) time.Time {
	now, took := p.now(), p.ended.Sub(p.began)
	soon := p.ended.Add(max(took, frame-took))
	rest := p.ended.Add(min(max(restEvery, 3*took), restMax))
	switch msg := msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg:
		m := p.window.model()
		p.input, p.owed = now, m.termID()
		if passed {
			p.owed = m.inputTab
			return now.Add(frame)
		}
		if m.themesUp() {
			return soon
		}
		return now
	case tea.WindowSizeMsg:
		p.input, p.owed = now, p.window.model().termID() // which draws again at its new size
		return now
	case tea.MouseMotionMsg: // a drag, or what the pointer is on
		if msg.Button != tea.MouseNone {
			p.input = now
		}
		return soon
	case motionTickMsg: // something sliding
		return soon
	case serverMsg:
		if now.Sub(p.input) >= inputFor || !p.window.model().mayAnswer(msg) {
			return rest
		}
		if p.owed != "" && msg.has(func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == p.owed }) {
			p.owed = ""
			return now
		}
		return soon
	}
	return rest
}

// drawBy draws now when at has come, and otherwise sees that a tick comes
// then.
func (p *Paced) drawBy(at time.Time) tea.Cmd {
	wait := at.Sub(p.now())
	if wait <= 0 {
		p.draw = true
		return nil
	}
	p.due = at
	return p.wakeBy(at)
}

// wakeForEdge sees that a tick comes when the panes are next to follow an edge
// being dragged, as the pointer may have stopped by then.
func (p *Paced) wakeForEdge() tea.Cmd {
	at := p.window.model().edgeDue()
	if at.IsZero() {
		return nil
	}
	return p.wakeBy(at)
}

// wakeBy sees that a tick comes by at.
func (p *Paced) wakeBy(at time.Time) tea.Cmd {
	if !p.wake.IsZero() && !at.Before(p.wake) {
		return nil // one comes by then
	}
	p.wake = at
	return p.tick(at.Sub(p.now()), func(time.Time) tea.Msg { return paceTickMsg{at} })
}

// View is the window, or the last drawing of it when the next isn't due.
func (p *Paced) View() tea.View {
	if !p.draw {
		return p.last
	}
	from := p.timing.drawing()
	p.began = p.now()
	p.last = p.window.View()
	p.ended = p.now()
	p.timing.drew(from)
	p.draw, p.due = false, time.Time{}
	return p.last
}

// tookInput notes the tab msg, on its way to the server, gives a key, a paste
// or the mouse to: its screen is what may answer it. The pointer passing over
// a program isn't it.
func (m *Model) tookInput(msg protocol.Message) {
	switch msg.Type {
	case protocol.TypeMouse:
		if msg.Mouse != nil && msg.Mouse.Kind == protocol.MouseMotion {
			return
		}
	case protocol.TypeKey, protocol.TypePaste, protocol.TypeWheel:
	default:
		return
	}
	m.inputs++
	m.inputTab = cmp.Or(msg.Tab, m.termID())
}

// mayAnswer reports whether msg may be the answer to what the user just did:
// anything but rows of tabs that neither got it nor have the keys now. A tab
// the user has just gone to has been given nothing yet.
func (m *Model) mayAnswer(msg serverMsg) bool {
	term, strip := m.termID(), m.stripIn()
	return msg.has(func(msg protocol.Message) bool {
		return !onlyRows(msg) || msg.Tab == m.inputTab || msg.Tab == term || msg.Tab == strip
	})
}

// has reports whether is holds for any of the messages taken together in s.
func (s serverMsg) has(is func(protocol.Message) bool) bool {
	return slices.ContainsFunc(s.before, is) || is(s.msg)
}
