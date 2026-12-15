package app

// This file is a harness as a float: the main one (ctrl+space) or a
// project's main agent (ctrl+shift+s), over nearly the whole window so only
// the columns' edges show round it. Every key but the window's own goes to
// its Claude. The tab under it stays the open session, and closing the
// float goes back to it. harness.go opens and closes it.

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// escEscWithin is how close together two escs are to close a harness.
const escEscWithin = 400 * time.Millisecond

// harnessTooSmall is the notice when the window can't fit a harness.
const harnessTooSmall = "The window is too small for the harness"

// harnessStarting is the line the float shows until the server says the
// harness is ready, which can take a few seconds when it starts fresh.
const harnessStarting = "Starting the harness…"

// harnessFloat is a harness over the screen.
type harnessFloat struct {
	tab     string    // its tab, "" until the server has said which it is
	project string    // the project it's the harness of, "" for the main one
	ask     string    // the id of the harness message waiting on the server's answer
	lastEsc time.Time // when an esc that could be the first of two went to it
}

func (f *harnessFloat) Name() string {
	if f.project == "" {
		return "harness:main"
	}
	return "harness:" + f.project
}

func (f *harnessFloat) Tab() string { return f.tab }
func (f *harnessFloat) Dims() bool  { return true }

// Closed has nothing to do: the show that follows tells the server the
// harness isn't shown, and its tab keeps running.
func (f *harnessFloat) Closed(m *Model) {}

func (f *harnessFloat) Rect(m *Model, window, term Rect) Rect { return FloatHarness(window) }

// Inner is the terminal inside the border, which has the title on it.
func (f *harnessFloat) Inner(m *Model) Rect {
	window, term := m.floatAreas()
	r := f.Rect(m, window, term)
	return Rect{X: r.X + 1, Y: r.Y + 1, W: max(r.W-2, 1), H: max(r.H-2, 1)}
}

// harnessFits reports whether the window has room for a harness.
func (m *Model) harnessFits() bool {
	window, _ := m.floatAreas()
	r := FloatHarness(window)
	return r.W >= spaceMinW && r.H >= spaceMinH
}

func (f *harnessFloat) View(m *Model, w, h int) string {
	title, key := "✳ Harness", keys.TopHarness
	if f.project != "" {
		title, key = m.projectName(f.project)+" › "+title, keys.Harness
	}
	right := "keys go to the harness"
	if k := shortPrefixKey(m.keymap.KeyFor(key)); k != "" {
		right += " · " + k + " close"
	}
	inner, rows := max(w-2, 1), max(h-2, 1)
	body := m.startingBody(harnessStarting, inner, rows)
	if f.tab != "" {
		body = m.termBody(inner, rows)
	}
	return m.frameBox(title, right, w, h, strings.Join(body, "\n"), true)
}

// Key sends every key to the harness's Claude but the window's own: the
// prefix and the direct keys. Of the keys that move focus between blocks
// only left is the window's, which closes the harness and goes to column 2.
// An esc while its Claude isn't busy may be the first of two: a second
// within escEscWithin closes the harness and goes nowhere, whatever the
// first did to Claude meanwhile. While it is busy every esc is Claude's (it
// interrupts, or declines what Claude asked).
func (f *harnessFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name, last := k.String(), f.lastEsc
	f.lastEsc = time.Time{}
	if m.windowKey(name) {
		switch a, _ := m.keymap.Direct(name); a {
		case keys.FocusDown, keys.FocusUp, keys.FocusRight:
		default:
			return false, nil
		}
	}
	if name == "esc" {
		now := m.now()
		if !last.IsZero() && now.Sub(last) <= escEscWithin {
			return true, m.CloseFloat()
		}
		if !f.busy(m) {
			f.lastEsc = now
		}
	}
	m.sendKey(k)
	return true, nil
}

// busy reports whether its Claude is working or waiting on A, where esc is
// its own. Done or with no state yet it isn't, nor is it until the server
// says which tab it is.
func (f *harnessFloat) busy(m *Model) bool {
	t, _ := m.tabInfo(f.tab)
	return t.State == "working" || t.State == "needs_you"
}

func (f *harnessFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	m.tabFloatMouse(e)
	return nil
}

func (f *harnessFloat) Cursor(m *Model) (x, y int, ok bool) { return m.tabFloatCursor(f) }

// Hints are the window's: the float's own line says how to close it.
func (f *harnessFloat) Hints(m *Model) []Hint { return m.terminalHints() }

// openHarnessFloat is the open float when it's a harness, else nil.
func (m *Model) openHarnessFloat() *harnessFloat {
	f, _ := m.shell.float.(*harnessFloat)
	return f
}

// mainHarnessUp reports whether the open float is the main harness.
func (m *Model) mainHarnessUp() bool {
	f := m.openHarnessFloat()
	return f != nil && f.project == ""
}

// takeDownHarness closes the harnesses gone says to, wherever they are
// among the floats.
func (m *Model) takeDownHarness(gone func(*harnessFloat) bool) {
	m.takeDownFloats(func(f Float) bool {
		hf, is := f.(*harnessFloat)
		return is && gone(hf)
	})
}

// hideHarnessIfTooSmall closes a harness, saying why in the bottom bar,
// when the window has shrunk below what it needs.
func (m *Model) hideHarnessIfTooSmall() {
	if m.harnessFits() {
		return
	}
	m.takeDownHarness(func(*harnessFloat) bool {
		m.notice = harnessTooSmall
		return true
	})
}

// followHarness follows a new list of tabs: a harness whose tab has gone
// closes.
func (m *Model) followHarness() {
	m.takeDownHarness(func(f *harnessFloat) bool { return f.tab != "" && !m.isTab(f.tab) })
}

// harnessAsked is the harness waiting on the answer to harness message id,
// wherever it is among the floats, nil for none.
func (m *Model) harnessAsked(id string) *harnessFloat {
	for _, f := range append([]Float{m.shell.float}, m.shell.under...) {
		if hf, is := f.(*harnessFloat); is && id != "" && hf.ask == id {
			return hf
		}
	}
	return nil
}

// harnessArrived is the server's answer to a harness message: the harness
// is ready, and is tab msg.Tab. An answer for a harness A has since closed
// or swapped away from shows nothing.
func (m *Model) harnessArrived(msg protocol.Message) {
	if msg.Tab == "" {
		m.harnessRefused(msg.ID) // nothing to show
		return
	}
	if s := m.spaceWaitsOn(msg.ID); s != nil {
		s.harnessCame(m, msg.Tab)
		return
	}
	if m.notesHarnessCame(msg.ID, msg.Tab) {
		m.sendShow() // the server counts the harness as shown from its answer
		return
	}
	f := m.harnessAsked(msg.ID)
	if f == nil {
		// The server counts it as shown from its answer: say it isn't.
		m.sendShow()
		return
	}
	f.ask, f.tab = "", msg.Tab
	if msg.Tab == m.topHarnessID() {
		f.project = "" // the project's main agent has gone: what came is what it is
	}
	m.syncShow()
	m.sendHeld()
}

// harnessRefused closes the harness asked for with id, which the server
// couldn't open (the bottom bar says why), or the floating space or the
// notes waiting on it.
func (m *Model) harnessRefused(id string) {
	m.floatSpaceRefused(id)
	m.notesHarnessRefused(id)
	if asked := m.harnessAsked(id); asked != nil {
		m.takeDownHarness(func(f *harnessFloat) bool { return f == asked })
	}
}
