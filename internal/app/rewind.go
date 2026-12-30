package app

// This file is stepping back through what the open session's screen showed,
// drawn over since or not. It is copy mode's frozen view with a past screen in
// it, so nothing typed or clicked reaches the program, and what's on it can be
// copied. The server keeps the screens (internal/past) and hands over one at a
// time. This window holds no more than the one it shows.

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/timetext"
)

// rewind is where among the past screens the frozen view is.
type rewind struct {
	step           int // the screen shown, 0 before the first answer
	oldest, newest int // those there were at the last answer
	at             time.Time
	gone           bool   // the session has drawn something else since
	reading        bool   // copy mode's cursor is on the screen: arrows move that
	asked          string // the ask not yet answered

	next []move // what was pressed while an answer was on its way
}

// move is steps, or an amount of time, back (less than 0) or forward.
type move struct {
	by int
	d  time.Duration
}

const (
	rewindFar   = 10 * time.Second
	rewindPage  = time.Minute
	rewindToEnd = 1 << 30 // steps, more than are ever held
)

// stepping reports whether keys step through past screens.
func (m *Model) stepping() bool { return m.copy != nil && m.copy.past != nil && !m.copy.past.reading }

// startRewind freezes the open session's screen, to step back from.
func (m *Model) startRewind() {
	if m.copy != nil {
		m.leaveCopy()
	}
	if m.screens[m.termID()] == nil || m.link != linkUp || m.nothingOpenTerm() {
		return
	}
	m.toLive()
	m.startCopy()
	if m.copy == nil {
		return
	}
	m.copy.past, m.copy.bare, m.copy.pan = &rewind{}, true, 0
	m.rewindBy(0, 0)
}

// rewindBy asks for the screen by steps and then d on from the one shown.
func (m *Model) rewindBy(by int, d time.Duration) {
	p := m.copy.past
	if p.asked != "" {
		last := len(p.next) - 1
		switch {
		case by == rewindToEnd || by == -rewindToEnd:
			p.next = []move{{by: by}} // wherever the others would have come to
		case last >= 0 && d == 0 && p.next[last].d == 0 && max(p.next[last].by, -p.next[last].by) != rewindToEnd:
			p.next[last].by += by
		case last >= 0 && by == 0 && (d < 0) == (p.next[last].d < 0) && p.next[last].d != 0:
			p.next[last].d += d
		default:
			p.next = append(p.next, move{by, d})
		}
		return
	}
	m.reqSeq++
	p.asked = "rewind-" + strconv.Itoa(m.reqSeq)
	m.send(protocol.Message{Type: protocol.TypeRewind, ID: p.asked, Tab: m.scroll.tab,
		Rewind: &protocol.Rewind{Step: p.step, By: by, Ms: d.Milliseconds()}})
}

// rewound shows the past screen that came.
func (m *Model) rewound(msg protocol.Message) {
	c := m.copy
	if c == nil || c.past == nil || msg.ID != c.past.asked || msg.Rewind == nil {
		return // left meanwhile
	}
	p, r := c.past, msg.Rewind
	p.asked = ""
	if r.Oldest == 0 {
		m.leaveCopy()
		m.notice = "Nothing of this session's screen is kept to go back to"
		return
	}
	if p.reading {
		return // asked for before the cursor went on the one shown
	}
	p.gone = p.gone && r.Step != r.Newest
	p.step, p.oldest, p.newest, p.at = r.Step, r.Oldest, r.Newest, time.UnixMilli(r.At)
	c.freeze(r.Rows, r.Cols, len(c.snapshot))
	if len(p.next) > 0 {
		to := p.next[0]
		p.next = p.next[1:]
		m.rewindBy(to.by, to.d)
	}
}

// freeze puts rows, drawn cols wide, in the frozen view, which has room for
// height of them. Of more than that it has the last with something on them.
func (c *copyMode) freeze(rows []string, cols, height int) {
	for len(rows) > height && strings.TrimSpace(ansi.Strip(rows[len(rows)-1])) == "" {
		rows = rows[:len(rows)-1]
	}
	rows = rows[max(len(rows)-height, 0):]
	c.snapshot, c.snapText = make([]string, height), make([]protocol.PlainLine, height)
	c.cols, c.pan, c.sel, c.dragging = max(cols, 1), 0, selNone, false
	copy(c.snapshot, rows)
	for i, l := range c.snapshot {
		text := strings.TrimRight(ansi.Strip(l), " ")
		// A row that fills the width runs on into the next, as the server judges history rows.
		c.snapText[i] = protocol.PlainLine{Text: text, Wrapped: ansi.StringWidth(text) >= c.cols}
	}
}

// rewindRefused ends rewinding if id is its ask, which the server refused: one
// from before this, say.
func (m *Model) rewindRefused(id string) bool {
	if id == "" || m.copy == nil || m.copy.past == nil || m.copy.past.asked != id {
		return false
	}
	m.leaveCopy()
	m.notice = "This session's screen can't be rewound now"
	return true
}

// rewindKey is a key while stepping. None of them reaches the program.
func (m *Model) rewindKey(k string) tea.Cmd {
	switch k {
	case "left", "h":
		m.rewindBy(-1, 0)
	case "right", "l":
		m.rewindBy(1, 0)
	case "up", "k":
		m.rewindBy(0, -rewindFar)
	case "down", "j":
		m.rewindBy(0, rewindFar)
	case "pgup":
		m.rewindBy(0, -rewindPage)
	case "pgdown":
		m.rewindBy(0, rewindPage)
	case "home", "g":
		m.rewindBy(-rewindToEnd, 0)
	case "end", "G", "shift+g":
		m.rewindBy(rewindToEnd, 0)
	case "enter":
		m.readRewound()
	case "esc", "q":
		m.leaveCopy()
	case m.keymap.Prefix():
		m.leaveCopy()
		return m.startPrefix()
	default:
		if a, ok := m.keymap.Direct(k); ok && a == keys.CopyMode {
			m.readRewound()
		} else if d, moves := focusDir(a); ok && moves && m.shell.float == nil && m.paneTowards(d) != "" {
			return m.moveFocus(d)
		}
	}
	return nil
}

// readRewound puts copy mode's cursor on the past screen, on its last row with
// something on it, to select and copy.
func (m *Model) readRewound() {
	c := m.copy
	c.past.reading, c.past.next = true, nil
	c.cur = pos{c.base, 0}
	for i, row := range c.snapText {
		if row.Text != "" {
			c.cur.row = c.base + i
		}
	}
	m.showCursor()
}

// rewindWheel steps for a wheel notch, n over 0 being up, and reports whether
// it was one for this.
func (m *Model) rewindWheel(n int) bool {
	if !m.stepping() {
		return false
	}
	if n > 0 {
		m.rewindBy(-1, 0)
	} else if n < 0 {
		m.rewindBy(1, 0)
	}
	return true
}

// rewindSays is when the screen shown is from, "40 s ago, 14:03:22", and at the
// earliest that it's the end, and whether there were others before it.
func (m *Model) rewindSays() string {
	if m.copy == nil || m.copy.past == nil || m.copy.past.step == 0 {
		return ""
	}
	p := m.copy.past
	if p.step == p.newest && !p.gone {
		if p.step == p.oldest {
			return "now, with nothing earlier kept"
		}
		return "now"
	}
	says := agoText(m.now().Sub(p.at)) + ", " + timetext.Seconds(p.at)
	switch {
	case p.step != p.oldest:
	case p.oldest > 1: // they're numbered from 1
		says += ", the end: earlier ones have gone"
	default:
		says += ", the earliest kept"
	}
	return says
}

func agoText(d time.Duration) string {
	s := int(max(d, 0) / time.Second)
	if s == 0 {
		return "just now"
	}
	if s < 60 {
		return strconv.Itoa(s) + " s ago"
	}
	return strconv.Itoa(s/60) + " min " + strconv.Itoa(s%60) + " s ago"
}

// rewindGone follows msg, which ended rewinding. When Ash didn't, their typing
// stops, and none of it is held for the program: up and enter were for the past
// screens, and in a shell they would run the last command again.
func (m *Model) rewindGone(was keysAt, msg tea.Msg) {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg:
		return
	}
	if m.stoppedAt.IsZero() {
		why := "Rewinding stopped: the session has redrawn"
		if _, sized := msg.(tea.WindowSizeMsg); sized {
			why = "Rewinding stopped: the window changed size"
		}
		if m.notice != "" && m.notice != was.notice {
			why = m.notice
		}
		m.stopTyping(why)
	}
	m.stopped.tab = ""
}

func (m *Model) rewindHints() []Hint {
	return []Hint{
		{Key: "←", Label: "back", Press: "left"}, {Key: "→", Label: "forward", Press: "right"},
		{Key: "↑ ↓", Label: "10 s"}, {Key: "pgup pgdn", Label: "a minute"}, {Key: "⏎", Label: "copy", Press: "enter"},
		{Key: "home", Label: "earliest", Press: "home"}, {Key: "esc", Label: "back to now", Press: "esc"},
	}
}
