package app

// This file is the second press of a double click. The first can put something
// else under the pointer, such as "Load it" where "Read on" was, or a question
// that the same button answers. Nobody has read that yet, so the second press
// does nothing. It's asked for every press (mouse), so a new button needs
// nothing of its own.

import (
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// lastPress is the mouse's last press, and what it was on before it did anything.
type lastPress struct {
	at   time.Time // zero for none, or one that a key came after
	x, y int
	on   pressedOn
}

// pressedOn is what a press is on.
type pressedOn struct {
	takes string // what has the clicks there: a pop-up, a float, a block
	says  string // the words that a click there acts on, as they're drawn
	asked string // the question that's up, which can be answered by a button that says the same as before
}

// pressSlip is how many columns the pointer can move between the two presses
// of a double click.
const pressSlip = 2

// changedUnder reports whether press c does nothing: it's within doubleClick of
// the last, in the same place, and what's there has changed since. More that
// follow as quickly do nothing either. A double click on what stays the same,
// such as a word in a terminal, is as it was.
func (m *Model) changedUnder(c tea.MouseClickMsg) bool {
	now, last := m.now(), m.pressed
	on := m.pressOn(c.X, c.Y)
	again := !last.at.IsZero() && now.Sub(last.at) < doubleClick && c.Y == last.y && max(c.X-last.x, last.x-c.X) <= pressSlip
	if again && on != last.on {
		m.pressed.at = now
		return true
	}
	m.pressed = lastPress{at: now, x: c.X, y: c.Y, on: on}
	return false
}

// pressOn is what a press at x, y is on now.
func (m *Model) pressOn(x, y int) pressedOn {
	return pressedOn{takes: m.pressTaker(x, y), says: m.saysAt(x, y), asked: m.askedInSettings()}
}

// pressTaker names what has the clicks at x, y, in the order that mouse and
// hoverAt look in.
func (m *Model) pressTaker(x, y int) string {
	sh := m.shellLayout()
	switch {
	case m.overPrefixMenu(x, y):
		return "menu"
	case within(sh.Bar, x, y):
		return "bar"
	case m.popupMode():
		return "pop-up"
	case within(sh.Top, x, y):
		return "top"
	}
	for i := len(m.shell.overlays) - 1; i >= 0; i-- {
		if o := m.shell.overlays[i]; within(m.overlayRect(o), x, y) {
			return "overlay " + o.Name()
		}
	}
	if f := m.shell.float; f != nil {
		if within(m.slotRect(f), x, y) {
			return "float " + f.Name()
		}
		if !m.onChanges() {
			return "outside a float"
		}
	}
	return "" // the columns and the terminals, where a click moves only the keys
}

// saysAt is the words on what a click at x, y acts on, "" for nothing to click.
// The marks round them, which show what's selected, aren't words.
func (m *Model) saysAt(x, y int) string {
	s := m.hoverAt(x, y)
	if s.W == 0 || s.frame {
		return "" // a card is clicked again to open it
	}
	m.View() // what's on screen can be older than what a click acts on
	var out strings.Builder
	for y := s.Y; y < s.Y+s.H; y++ {
		for x := s.X; x < s.X+s.W; x++ {
			if c := m.canvas.CellAt(x, y); c != nil {
				out.WriteString(c.Content)
			}
		}
	}
	return strings.TrimFunc(ansi.Strip(out.String()), func(r rune) bool {
		return unicode.IsSpace(r) || r >= '\u2500' && r <= '\u259f' || r == '✓'
	})
}

// askedInSettings is the question that's up in Settings, "" for none.
func (m *Model) askedInSettings() string {
	p := m.settingsPage
	switch {
	case p == nil:
	case p.leaving:
		return "leave for " + p.leavingFor
	case m.themes != nil && m.themes.deleting:
		return "delete the theme"
	case m.themes != nil && m.themes.edit != nil && m.themes.edit.leaving:
		return "drop the colours"
	default:
		if e := m.setupUp(); e != nil && e.replace {
			return "replace the setup"
		}
	}
	return ""
}
