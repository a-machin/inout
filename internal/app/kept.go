package app

// This file keeps the columns and the top bar from one drawing to the next.
// With sessions working nearly every drawing is a row of the open session
// changing, or the working mark turning, and neither changes a word in them.
// The canvas (canvas.go) finds which rows differ by itself; this saves working
// their text out to compare it.
//
// Stale text is worse than a slow window, so it goes by what is known to
// change nothing, not by what is known to change something: any message but
// the few in leavesColumns starts afresh, one added later too.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/layout"
)

// keptLook is the last look and what the window was like then.
type keptLook struct {
	none    bool // nothing is kept, even within a drawing: what a test compares with
	on      bool // set for the real program: a test that changes a Model by hand sees it at once
	look    *oneLook
	when    lookedAt
	drawing bool // the columns are being drawn to be kept (spin)
}

// lookedAt is what the columns come from that a message leavesColumns lets
// through could still change by what Update does after every message, and the
// second it was, as ages are in seconds.
type lookedAt struct {
	second         int64
	w, h           int
	mode           mode
	link           linkState
	focus          BlockID
	float          Float
	col1           Block
	slide          *barSlide
	dragged        *Drag
	selection      Selection
	focused        string
	zoomed         bool
	overlays       int
	term, side     Rect
	asking, naming bool
	early          int64 // now to the millisecond while a notification is stamped later, as it's read once its time comes
}

func (m *Model) lookedAt() lookedAt {
	split, now, early := m.mainSplit(), m.now(), int64(0)
	for i := range m.notesAll {
		if m.notesAll[i].At > now.UnixMilli() {
			early = now.UnixMilli()
			break
		}
	}
	return lookedAt{
		early: early, second: now.Unix(), w: m.w, h: m.h, mode: m.mode, link: m.link,
		focus: m.shell.focus, float: m.shell.float, col1: m.shell.col1, slide: m.slide, dragged: m.shell.dragged,
		selection: m.Selection(), focused: m.focused, zoomed: m.zoomed, overlays: len(m.shell.overlays), term: split.Term, side: split.Side,
		asking: m.shell.session.asking, naming: m.shell.projects.edit != nil,
	}
}

// lastLook is the last look while it still holds, else a new one.
func (m *Model) lastLook() *oneLook {
	if !m.kept.on {
		return &oneLook{}
	}
	if now := m.lookedAt(); m.kept.look == nil || m.kept.when != now {
		m.kept.look, m.kept.when = &oneLook{}, now
	}
	return m.kept.look
}

// changedBy drops the last look when msg may change what it found: before msg
// is handled, and after it, in the func it returns, as something may have
// looked half way.
func (m *Model) changedBy(msg tea.Msg) (after func()) {
	if m.leavesColumns(msg) {
		return func() {}
	}
	m.kept.look = nil
	return func() { m.kept.look = nil }
}

// leavesColumns reports whether msg changes nothing the columns and the top
// bar are drawn from: rows of a tab's screen, a turn of the working mark, or the pointer
// moving with no button held and nothing of its own up.
func (m *Model) leavesColumns(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case serverMsg:
		if m.shell.projects.made != nil {
			return false // any message may be the one that finds it's here, and unfolds its heading (projectMade)
		}
		for _, screen := range msg.before {
			if !onlyRows(screen) {
				return false
			}
		}
		return onlyRows(msg.msg)
	case spinTickMsg:
		return true
	case tea.MouseMotionMsg:
		return m.freeMove(msg) && m.shell.float == nil && !m.popupMode()
	}
	return false
}

// turning stands for the working mark in columns drawn to be kept: a
// character for private use at the very end of Unicode, a cell wide.
const turning = "\U0010fffd"

// columnsDrawn is the columns' layers and the top bar's, with turning for each
// working mark, and as they last went on screen.
type columnsDrawn struct {
	layers, shown []*lipgloss.Layer // the top bar's last, when it shows
	columns       int               // how many are the columns'
	mark          string            // in shown
}

// columnsAsDrawn is columnLayers and the top bar's layer, if it shows: the
// last drawing's while they hold.
func (m *Model) columnsAsDrawn(sh layout.Shell) (columns, top []*lipgloss.Layer) {
	var c *columnsDrawn
	if m.answers != nil {
		c = m.answers.columns
	}
	if c == nil {
		m.working(askColumns)
		m.kept.drawing = m.kept.on
		c = &columnsDrawn{layers: m.columnLayers(sh)}
		c.columns = len(c.layers)
		if sh.Top.H > 0 {
			c.layers = append(c.layers, lipgloss.NewLayer(m.topRow(sh.Top.W)).Z(1))
		}
		m.kept.drawing = false
		if m.answers != nil {
			m.answers.columns = c
		}
	}
	if mark := m.workingMark(); mark != c.mark {
		c.mark, c.shown = mark, slices.Clone(c.layers)
		for i, l := range c.layers {
			if text := l.GetContent(); strings.Contains(text, turning) {
				c.shown[i] = lipgloss.NewLayer(strings.ReplaceAll(text, turning, mark)).X(l.GetX()).Y(l.GetY()).Z(l.GetZ())
			}
		}
	}
	return slices.Clip(c.shown[:c.columns]), c.shown[c.columns:] // adding to the first makes a copy
}
