package app

// This file is copy mode: the view frozen where it was, a cursor moved by
// keys.Nav, and the keys that select and copy. The moves are in
// copymoves.go, selections and copying in selection.go, searching in
// search.go.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pos is a place in copy mode: a line number (see scroll.go) and a column.
type pos struct{ row, col int }

type selection int

const (
	selNone  selection = iota
	selChars           // v, Shift+arrows, a mouse drag
	selLines           // V
	selBlock           // Ctrl+v
)

type copyMode struct {
	snapshot []string             // the screen's styled rows when copy mode started
	snapText []protocol.PlainLine // the same rows as text
	base     int                  // the line number of the snapshot's first row
	cols     int                  // the width the program drew it at

	cur, anchor pos
	sel         selection
	inclusive   bool // vim on: a selection takes the cell under the cursor too
	pan         int  // columns the view is panned right to show the cursor
	nav         *keys.Nav
	op          string // "y", "yi", "p" or "pi" waiting for the rest of an operator
	search      *Input // the search being typed
	query       string // the last search
	mouse       bool   // started by a mouse press, so a click that selects nothing ends it
	back        bool   // and that click leaves the view scrolled back, as it was
	bare        bool   // the mouse started it with no gutter showing, so none comes up
	dragging    bool
	past        *rewind // what the screen showed earlier is shown in its place (rewind.go)
}

// startCopy freezes the focused terminal's view where it is, scrolled back or
// not, and starts copy mode with the cursor where the program has it.
func (m *Model) startCopy() {
	s := m.screens[m.termID()]
	if s == nil || m.link != linkUp {
		return
	}
	if m.shellLayout().Over != 0 || m.openTabFloat() == nil && m.sideCovers() {
		m.Focus(BlockTerminal) // puts away the column or side view over what's being copied
	}
	tabW, tabH := m.termArea()
	c := &copyMode{
		base: s.top(), nav: keys.NewTextNav(m.set.Vim), inclusive: m.set.Vim,
		cur: pos{s.top() + s.cursor.Y, s.cursor.X},
	}
	c.freeze(s.lines[:min(len(s.lines), tabH)], tabW-m.sentShrink, tabH)
	if !m.scroll.on {
		m.scrollFrom(c.base)
	}
	m.copy, m.mode = c, modeCopy
	c.cur.col = max(min(c.cur.col, c.cols-1), 0)
	c.keepInView(m)
	m.showCursor()
	m.fetch()
}

// leaveCopy ends copy mode and goes back to the live screen.
func (m *Model) leaveCopy() {
	m.leaveGrab() // what ends the one ends the other
	m.copy, m.find = nil, nil
	if m.mode == modeCopy {
		m.mode = modeTab
	}
	m.toLive()
}

// leaveCopyHere ends copy mode and leaves the open session on the lines A was
// reading, scrolled back, when those aren't its live screen's.
func (m *Model) leaveCopyHere() {
	sb, past := m.scroll, m.copy != nil && m.copy.past != nil
	m.leaveCopy()
	if past {
		return // those lines were never the history's
	}
	s := m.screens[m.termID()]
	if !sb.on || sb.tab != m.termID() || s == nil {
		return
	}
	// Copy mode keeps rows the session has let go of since it started.
	if sb.top = max(sb.top, m.oldest()); sb.top < s.top() {
		m.scroll = sb
		m.fetch()
	}
}

// firstRow and lastRow are the lines the cursor can reach: the oldest line
// the tab still holds (or the frozen screen's first row, see floor), and the
// frozen screen's last row.
func (m *Model) firstRow() int { return m.floor() }
func (m *Model) lastRow() int  { return m.copy.base + len(m.copy.snapshot) - 1 }

// keepInView moves the cursor into the view after the view moved.
func (c *copyMode) keepInView(m *Model) {
	_, tabH := m.termArea()
	top := m.scroll.top
	c.cur.row = max(min(c.cur.row, top+tabH-1), top)
}

// showCursor moves the view to show the cursor after it moved: up or down,
// and sideways when the gutter leaves too little room for the frozen rows.
func (m *Model) showCursor() {
	c := m.copy
	tabW, tabH := m.termArea()
	top := m.scroll.top
	if c.cur.row < top {
		top = c.cur.row
	} else if c.cur.row >= top+tabH {
		top = c.cur.row - tabH + 1
	}
	m.scroll.top = max(min(top, c.base), m.floor())
	room := max(tabW-m.gutterWidth(), 1)
	if c.cur.col < c.pan {
		c.pan = c.cur.col
	} else if c.cur.col >= c.pan+room {
		c.pan = c.cur.col - room + 1
	}
}

// rowText is a line's text: the frozen screen's, or the history row's when
// the window holds it.
func (m *Model) rowText(row int) protocol.PlainLine {
	c := m.copy
	if row >= c.base {
		if i := row - c.base; i < len(c.snapText) {
			return c.snapText[i]
		}
		return protocol.PlainLine{}
	}
	return m.scroll.plain[row]
}

// copyHints are the bottom bar's buttons in copy mode, the plugins' selection
// keys after pin as copy mode's own. A key that is several does its first.
func (m *Model) copyHints() []Hint {
	if m.stepping() {
		return m.rewindHints()
	}
	if m.copy.search != nil {
		return fieldHints("find")
	}
	switch m.copy.op { // y or p was pressed, and waits for what to take
	case "y":
		return []Hint{{Key: "y", Label: "copy line", Press: "y"}, {Key: "$", Label: "to its end", Press: "$"}, {Key: "iw ip", Label: "word, paragraph"}}
	case "p":
		return []Hint{{Key: "p", Label: "pin line", Press: "p"}, {Key: "$", Label: "to its end", Press: "$"}, {Key: "iw ip", Label: "word, paragraph"}}
	case "yi", "pi":
		return []Hint{{Key: "w", Label: "word", Press: "w"}, {Key: "p", Label: "paragraph", Press: "p"}}
	}
	// With nothing selected twice is the line.
	copies, pins := Hint{Key: "yy", Label: "copy line", Press: "yy"}, Hint{Key: "pp", Label: "pin line", Press: "pp"}
	_, selected := m.copy.region()
	if selected {
		copies, pins = Hint{Key: "y", Label: "copy", Press: "y"}, Hint{Key: "p", Label: "pin", Press: "p"}
	}
	hints := []Hint{
		copies, {Key: "v V ^v", Label: "select", Press: "v"},
		pins, {Key: "/ n N", Label: "search", Press: "/"},
		{Key: "hjkl w b e f {}", Label: "move"}, {Key: "q", Label: "leave", Press: "q"},
	}
	if !m.set.Vim {
		if selected {
			copies = Hint{Key: "⏎", Label: "copy", Press: "enter"}
		}
		hints = []Hint{
			copies, {Key: "shift+arrows", Label: "select"},
			pins, {Key: "/ n N", Label: "search", Press: "/"},
			{Key: "arrows", Label: "move"}, {Key: "esc", Label: "leave", Press: "esc"},
		}
	}
	if last := &hints[len(hints)-1]; m.copy.past != nil && last.Key == "esc" {
		last.Label = "back"
	}
	if !selected {
		return hints // a plugin's key needs something to be sent
	}
	pin := slices.IndexFunc(hints, func(h Hint) bool { return h.Press == "p" })
	return slices.Insert(hints, pin+1, m.selectionHints()...)
}

// copyKey handles a key in copy mode.
func (m *Model) copyKey(msg tea.KeyPressMsg) tea.Cmd {
	c, k := m.copy, msg.String()
	if m.stepping() {
		return m.rewindKey(k)
	}
	if c.search != nil {
		switch c.search.Feed(k, msg.Text) {
		case Accepted:
			if q := c.search.Value(); q != "" {
				c.query = q
				m.search(q, true)
			}
			c.search = nil
		case Cancelled:
			c.search = nil
		}
		return nil
	}
	if c.op != "" {
		m.operator(k)
		return nil
	}
	if c.nav.Pending() {
		// A count, gg or a find waiting for its character comes first: f v finds a v.
		if move, count, ok := c.nav.Feed(k); ok {
			m.move(move, count)
			return nil
		}
		if c.nav.Pending() {
			return nil
		}
	}
	if a, ok := m.keymap.Direct(k); ok && a == keys.CopyMode {
		if c.past != nil {
			c.stepOn() // where the same key came from
			return nil
		}
		m.leaveCopy()
		return nil
	} else if d, moves := focusDir(a); ok && moves && m.shell.float == nil && m.paneTowards(d) != "" {
		return m.moveFocus(d)
	}
	if cmd, ok := m.selectionCommand(k); ok {
		// A plugin's key that sends it the selection. Its plugin says what
		// came of it, so the strip says nothing here.
		if r, ok := c.region(); ok && m.holds(cmd.Plugin, cmd.When) {
			m.takeRegionFor(r, cmd.ID)
		}
		return nil
	}
	switch k {
	case "q":
		if c.past != nil {
			c.stepOn()
			return nil
		}
		m.leaveCopy()
		return nil
	case "v", "V", "ctrl+v":
		kind := map[string]selection{"v": selChars, "V": selLines, "ctrl+v": selBlock}[k]
		if c.sel == kind {
			c.sel = selNone
		} else {
			if c.sel == selNone {
				c.anchor = c.cur
			}
			c.sel = kind
		}
		return nil
	case "o":
		c.anchor, c.cur = c.cur, c.anchor
		m.showCursor()
		m.fetch()
		return nil
	case "y", "p":
		use := map[string]take{"y": takeCopy, "p": takePin}[k]
		if r, ok := c.region(); ok {
			m.takeRegion(r, use)
		} else {
			c.op = k
		}
		return nil
	case "/":
		c.search = NewInput("", m.set.Vim)
		return nil
	case "[", "]":
		if c.past != nil {
			return nil // the prompts' lines are those of now
		}
		m.jumpPrompt(k == "[")
		return nil
	case "n", "N":
		if c.query != "" {
			m.search(c.query, k == "n")
		}
		return nil
	case "shift+up", "shift+down", "shift+left", "shift+right":
		if c.sel == selNone {
			c.sel, c.anchor = selChars, c.cur
		}
		k = strings.TrimPrefix(k, "shift+")
	}
	if move, count, ok := c.nav.Feed(k); ok {
		m.move(move, count)
	}
	return nil
}

// operator finishes y (copy) or p (pin): yy the line, y$ to the line's
// end, yiw the word, yip the paragraph, and pp, p$, piw and pip the same.
func (m *Model) operator(k string) {
	c := m.copy
	op := c.op
	c.op = ""
	row := c.cur.row
	verb := op[:1]
	use := takeCopy
	if verb == "p" {
		use = takePin
	}
	switch strings.TrimPrefix(op+k, verb) {
	case verb:
		m.takeRegion(region{kind: selLines, top: row, bottom: row}, use)
	case "$":
		m.takeRegion(region{kind: selChars, top: row, bottom: row, start: c.cur.col, end: maxCol}, use)
	case "i":
		c.op = verb + "i"
	case "iw":
		start, end := wordAround(cells(m.rowText(row).Text), c.cur.col)
		m.takeRegion(region{kind: selChars, top: row, bottom: row, start: start, end: end}, use)
	case "ip":
		top, bottom := m.paragraphAround(row)
		m.takeRegion(region{kind: selLines, top: top, bottom: bottom}, use)
	}
}
