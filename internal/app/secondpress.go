package app

// This file is the second press of a double click, and enter pressed twice or
// held down. The first can put something else under the pointer, such as "Load
// it" where "Read on" was, or a question that the same button answers. Nobody
// has read that yet, so the second does nothing. It's asked for every press
// (afterAnswer) and key, so a new button needs nothing of its own.

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// lastPress is the mouse's last press, and what it was on before it did anything.
type lastPress struct {
	at    time.Time
	x, y  int
	on    pressedOn
	keyed bool   // a key has come since, so the next isn't a double click's second
	enter string // the question that enter would have answered then
	drag  bool   // it became a drag, so the next isn't one either, and can still answer nothing
}

// pressedOn is what a press is on.
type pressedOn struct {
	takes string // what has the clicks there: a pop-up, a float, a block
	says  string // the words that a click there acts on, as they're drawn
	row   string // the row of Settings' list that it's on
	asked string // the question that's up, which can be answered by a button that says the same as before
}

// pressSlip is how many columns the pointer can move between the two presses
// of a double click. The pointer moving never makes the second count by itself.
const pressSlip = 2

// clickedFast is what in Settings is there to be clicked as fast as anyone
// likes, while it stays the same thing: the arrows beside a value, and what
// brings up the next part of something long.
var clickedFast = []string{"‹", "›", "Read on", "⇟ see the rest first", "more"}

// changedUnder reports whether press c does nothing: it's within doubleClick of
// the last, in the same place, and what's there has changed since. More that
// follow as quickly do nothing either. A double click on what stays the same,
// such as a word in a terminal, is as it was. In Settings and the palette the
// second does nothing even then, but for clickedFast: a button there can say
// the same and be for something else, such as "Remove it" for the next one.
//
// Before any of that, a press that soon never answers a question that has come
// up since the last, wherever it is and whatever it's on. Nothing is let off: a
// quick click that's lost is all right, and an answer nobody meant isn't.
func (m *Model) changedUnder(c tea.MouseClickMsg) bool {
	now, last := m.now(), m.pressed
	quick := !last.at.IsZero() && !last.keyed && now.Sub(last.at) < doubleClick
	on := m.pressOn(c.X, c.Y)
	if quick && on.asked != "" && on.asked != last.on.asked {
		m.pressed.at = now
		return true
	}
	if e := m.entered; on.asked != "" && on.asked != e.asked && !e.at.IsZero() && now.Sub(e.at) < doubleClick {
		m.entered.at = now
		return true // enter brought it up
	}
	dx, dy := max(c.X-last.x, last.x-c.X), max(c.Y-last.y, last.y-c.Y)
	near := dy == 0 && (dx <= pressSlip || on.says != "" && on == last.on)
	if m.inSettings(on) && dy == 1 && dx <= pressSlip {
		// A line off, unless it's the next line of a list, with the first still
		// where it was.
		next := on.says != last.on.says && last.on.says != "" && m.saysAt(last.x, last.y) == last.on.says
		near = !next && (on.row == "" || last.on.row == "" || on.row == last.on.row)
	}
	if quick && near && !last.drag && (on != last.on || m.inSettings(on) && !slices.Contains(clickedFast, on.says)) {
		m.pressed.at = now
		return true
	}
	m.pressed = lastPress{at: now, x: c.X, y: c.Y, on: on, enter: m.enterAnswers()}
	return false
}

// pressMoved is the pointer at x, y with the button of the last press down, or
// just let go. Further than a hand slips, it's a drag.
func (m *Model) pressMoved(x, y int) {
	if p := &m.pressed; max(x-p.x, p.x-x) > pressSlip || max(y-p.y, p.y-y) > 1 {
		p.drag = true
	}
}

// inSettings reports whether a press on on is in Settings or the palette, or on
// the bottom bar's buttons for one. The top bar's own button opens and closes
// them however quickly.
func (m *Model) inSettings(on pressedOn) bool {
	return (m.placeShowing() || m.paletteUp()) && on.takes != "top"
}

// enterHeld is how long after an enter the next can be the same one held down:
// some computers wait 660 ms before a key repeats, and a terminal doesn't say.
const enterHeld = 750 * time.Millisecond

// lastEnter is the last enter, and the question that was up before it did
// anything.
type lastEnter struct {
	at    time.Time // zero once another key has come
	asked string    // as pressedOn has it
	enter string    // and with where the keys are (enterAnswers)
}

// enterAnswers is askedInSettings, and the setting whose own lines have the
// keys, where they may be on a button straight away.
func (m *Model) enterAnswers() string {
	asked := m.askedInSettings()
	if p := m.settingsPage; m.placeShowing() && p.inside && m.editorNow() != nil {
		asked += " in " + p.sel
	}
	return asked
}

// answersUnread reports whether the key called k does nothing: it's an enter
// within enterHeld of the last, or of a click, and it would answer a question
// that has come up since.
func (m *Model) answersUnread(k string) bool {
	if k != "enter" {
		m.entered = lastEnter{} // whoever moves has read it
		return false
	}
	now, enter := m.now(), m.enterAnswers()
	last := m.entered
	if p := m.pressed; !p.keyed && p.at.After(last.at) {
		last = lastEnter{p.at, p.on.asked, p.enter} // a click brought it up
	}
	if enter != "" && enter != last.enter && !last.at.IsZero() && now.Sub(last.at) < enterHeld {
		last.at = now
		m.entered = last
		return true
	}
	m.entered = lastEnter{now, m.askedInSettings(), enter}
	return false
}

// pressOn is what a press at x, y is on now.
func (m *Model) pressOn(x, y int) pressedOn {
	on := pressedOn{takes: m.pressTaker(x, y), says: m.saysAt(x, y), row: m.settingAt(x, y), asked: m.askedInSettings()}
	if on.asked == "" && m.placeShowing() && strings.Contains(strings.ToLower(on.says), "undo") {
		if c, ok := m.settingsPage.toUndo(); ok {
			on.asked = "undo " + c.ID // the next one, once that's undone
		}
	}
	return on
}

// settingAt is the row of Settings' list at x, y, "" for none.
func (m *Model) settingAt(x, y int) string {
	if !m.placeShowing() || m.settingsPage.aside {
		return ""
	}
	l, in := m.placeLayout(), m.openScope().Inner(m)
	if x, y = x-in.X, y-in.Y; !within(l.list, x, y) || m.editorNow() != nil && within(l.editor(m), x, y) {
		return ""
	}
	p := m.settingsPage
	i := m.placeTop(l.list.H) + y - l.list.Y
	if i >= len(p.list) || p.list[i].row < 0 {
		return ""
	}
	return p.rows[p.list[i].row].id()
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

// withoutCount is says without how many are further on, which changes when what
// a click there does doesn't: "12 more", or an arrow with how many are that way
// and a mark.
func withoutCount(says string) string {
	digit := func(r rune) bool { return r >= '0' && r <= '9' }
	if strings.TrimLeftFunc(says, digit) == " more" {
		return "more"
	}
	for _, arrow := range []string{"↑", "↓"} {
		if rest, ok := strings.CutPrefix(says, arrow); ok && strings.TrimLeftFunc(rest, digit) != rest {
			return arrow
		}
	}
	return says
}

// saysAt is the words on what a click at x, y acts on, "" for nothing to click.
// The marks round them, which show what's selected or folded, aren't words.
func (m *Model) saysAt(x, y int) string {
	s := m.hoverAt(x, y)
	if s.W == 0 || s.frame {
		return "" // a card is clicked again to open it
	}
	if m.undrawn {
		m.View() // what's on screen is older than what a click acts on
	}
	var out strings.Builder
	for y := s.Y; y < s.Y+s.H; y++ {
		for x := s.X; x < s.X+s.W; x++ {
			if c := m.canvas.CellAt(x, y); c != nil {
				out.WriteString(c.Content)
			}
		}
	}
	said := strings.Join(strings.FieldsFunc(ansi.Strip(out.String()), func(r rune) bool {
		return unicode.IsSpace(r) || r >= '\u2500' && r <= '\u259f' || strings.ContainsRune("✓▾▸○◉", r)
	}), " ")
	return withoutCount(said)
}

// askedInSettings is the y/n question that's up, or the one in Settings or the
// palette, or what would be undone, loaded or taken out there, "" for none. A button that goes on
// to the next thing asks about each by its own name.
func (m *Model) askedInSettings() string {
	if m.mode == modeConfirm {
		return "y/n " + m.confirm.asked + " " + m.confirm.title
	}
	if m.paletteUp() && m.palette.choosing != nil {
		return "which " + m.palette.choosing.row.id()
	}
	p := m.settingsPage
	if p == nil || !m.placeShowing() {
		return ""
	}
	if t := m.themes; t != nil && t.deleting {
		return "delete the theme"
	} else if t != nil && t.edit != nil && t.edit.leaving {
		return "drop the colours"
	}
	if p.leaving {
		return "leave for " + p.leavingFor
	}
	r, _ := p.row()
	if r.kind == rowChange || r.kind == rowReset {
		if !p.inside {
			return "go into " + r.id()
		}
		return "undo " + r.id()
	}
	switch e := m.editorNow().(type) {
	case *setupsEditor:
		if e.replace {
			return "replace the setup"
		}
		if e.asks() && e.seen {
			return "do it: " + r.id()
		}
	case *pluginsEditor:
		return "take out " + r.id()
	case *keyEditor:
		switch e.step {
		case keyAsk:
			return e.ask.title
		case keyWait:
			return "press the new key" // which enter could be
		}
	case *standingEditor:
		if e.sure {
			return "remove " + r.id() + ", which can't be undone"
		}
		return fmt.Sprintf("remove %s, one of %d", r.id(), len(e.list)) // two can have the same name, or none
	}
	return ""
}
