package app

// This file is copy mode's selections: drawing them, and copying a region
// of rows to the clipboard or pinning it.

import (
	"cmp"
	"math"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/clipboard"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// maxCol stands for "to the end of the row".
const maxCol = math.MaxInt32

// region is rows to copy, top to bottom. For selChars, start is the first
// column on the top row and end the column after the last on the bottom
// row; for selBlock they are the columns taken from every row.
type region struct {
	kind        selection
	top, bottom int
	start, end  int
}

// region is the selection as a region, when there is one.
func (c *copyMode) region() (region, bool) {
	a, b := c.anchor, c.cur
	switch c.sel {
	case selLines:
		return region{kind: selLines, top: min(a.row, b.row), bottom: max(a.row, b.row)}, true
	case selBlock:
		return region{kind: selBlock, top: min(a.row, b.row), bottom: max(a.row, b.row),
			start: min(a.col, b.col), end: max(a.col, b.col) + 1}, true
	case selChars:
		if b.row < a.row || b.row == a.row && b.col < a.col {
			a, b = b, a
		}
		end := b.col
		if c.inclusive {
			end++
		}
		return region{kind: selChars, top: a.row, bottom: b.row, start: a.col, end: end}, true
	}
	return region{}, false
}

// columns is the columns [from, to) the region takes from row, whose text
// is width columns wide.
func (r region) columns(row, width int) (from, to int, ok bool) {
	if row < r.top || row > r.bottom {
		return 0, 0, false
	}
	switch r.kind {
	case selBlock:
		from, to = r.start, r.end
	case selChars:
		to = max(width, 1)
		if row == r.top {
			from = r.start
			to = max(to, from+1)
		}
		if row == r.bottom {
			to = min(r.end, max(width, from+1))
		}
	default:
		to = max(width, 1)
	}
	return from, to, to > from
}

// wholeCells widens [from, to) so it doesn't split a wide character of
// text: a start on a character's second half moves back onto it, and an
// end inside one moves past it.
func wholeCells(text string, from, to int) (int, int) {
	row := cells(text)
	if from > 0 && from < len(row) && row[from] == "" {
		from--
	}
	if to > 0 && to < len(row) && row[to] == "" {
		to++
	}
	return from, to
}

// highlight draws the selection over a styled row.
func (c *copyMode) highlight(row int, line string, t theme.Theme) string {
	r, ok := c.region()
	if !ok {
		return line
	}
	text := strings.TrimRight(ansi.Strip(line), " ")
	from, to, ok := r.columns(row, ansi.StringWidth(text))
	if !ok {
		return line
	}
	from, to = wholeCells(text, from, to)
	mid := ansi.Strip(ansi.Cut(line, from, to))
	mid += strings.Repeat(" ", max(to-from-ansi.StringWidth(mid), 0))
	style := lipgloss.NewStyle().Background(t.Focus).Foreground(t.Background)
	return ansi.Cut(line, 0, from) + "\x1b[m" + style.Render(mid) + ansi.TruncateLeft(line, to, "")
}

// termMouse handles a press, drag and release of the left button in the
// tab's terminal: a drag in the tab area selects, and letting go copies. A
// press starts copy mode; a click that selects nothing ends it again. A
// press on a program that tracks the mouse is the program's instead.
func (m *Model) termMouse(msg tea.MouseMsg) {
	if c, ok := msg.(tea.MouseClickMsg); ok && m.pressProgram(c) {
		return
	}
	e := msg.Mouse()
	if e.Button != tea.MouseLeft && !(m.copy != nil && m.copy.dragging) {
		return
	}
	tabW, _ := m.termArea()
	tabH := m.termShownRows()
	ox, oy := m.termOrigin()
	x, y := e.X-ox-m.gutter, e.Y-oy
	at := func(c *copyMode) pos {
		return pos{m.scroll.top + max(min(y, tabH-1), 0), max(min(x+c.pan, c.cols-1), 0)}
	}
	switch msg.(type) {
	case tea.MouseClickMsg:
		if m.link != linkUp || x < 0 || x >= tabW-m.gutter || y < 0 || y >= tabH || m.termID() == "" {
			return
		}
		switch m.mode {
		case modeTab:
			// In a split a click is how a pane gets the keys: the user is still reading.
			bare, back := m.gutter == 0, m.scroll.on && m.openTabFloat() == nil && m.panes() != nil
			m.startCopy()
			if m.copy == nil {
				return
			}
			// The text stays where it is under the pointer.
			m.copy.mouse, m.copy.bare, m.copy.back, m.copy.pan = true, bare, back, 0
		case modeCopy:
		default:
			return
		}
		c := m.copy
		c.cur = at(c)
		c.anchor, c.sel, c.dragging = c.cur, selNone, true
	case tea.MouseMotionMsg:
		if c := m.copy; c != nil && c.dragging {
			c.cur, c.sel = at(c), selChars
		}
	case tea.MouseReleaseMsg:
		c := m.copy
		if c == nil || !c.dragging {
			return
		}
		c.dragging = false
		if r, ok := c.region(); ok {
			m.takeRegion(r, takeDrag)
		} else if c.back {
			m.leaveCopyHere()
		} else if c.mouse {
			m.leaveCopy()
		}
	}
}

// take is what a region taken in copy mode is for.
type take int

const (
	takeCopy    take = iota // copied with the keys
	takeDrag                // copied by a mouse drag, so it can be pinned after
	takePin                 // pinned to the tab
	takeCommand             // sent to a plugin's command
)

// copyJob is a copy or pin waiting for history rows from the server.
type copyJob struct {
	id     string
	tab    string // the terminal the rows come from
	owner  string // the tab a pin goes to (pinsTab), else the focused tab
	use    take
	region region
	screen []protocol.PlainLine // the region's rows on the frozen screen
	// command, for takeCommand, is the plugin command the text goes to, and
	// source where it came from: the terminal's running command, else its
	// name.
	command, source string
}

// takeRegion copies or pins r and leaves copy mode.
func (m *Model) takeRegion(r region, use take) {
	owner := m.pinsTab()
	if use == takePin && owner == "" {
		m.noPins()
		return
	}
	m.takeJob(&copyJob{tab: m.scroll.tab, owner: owner, use: use, region: r})
}

// noPins leaves copy mode where there's no tab to pin to, saying so.
func (m *Model) noPins() {
	m.leftWith.took = true // the user may not have seen that it has left
	m.leaveCopy()
	m.notice = noPinsHere
}

// takeRegionFor sends r's text to plugin command id, as y copies it, and
// leaves copy mode.
func (m *Model) takeRegionFor(r region, id string) {
	m.takeJob(&copyJob{tab: m.scroll.tab, owner: m.focused, use: takeCommand, region: r,
		command: id, source: cmp.Or(m.sourceOf(m.scroll.tab), "a selection")}) // with none it counts as typed
}

// sourceOf is where text from terminal id comes from: its running command,
// else its name.
func (m *Model) sourceOf(id string) string {
	for _, list := range [][]protocol.TabInfo{m.tabs, m.floats} {
		for _, t := range list {
			if t.ID == id {
				if c := runningCommand(t); c != "" {
					return c
				}
				return cleanWhole(t.Name)
			}
		}
	}
	return ""
}

// runningCommand is the command a tab runs, a long one cut, or "" when nothing runs
// in it (an idle shell) or the server hasn't said.
func runningCommand(tab protocol.TabInfo) string {
	if !tab.Running {
		return ""
	}
	return cleanWhole(tab.Command)
}

// takeJob takes job's region and leaves copy mode. Rows on the frozen
// screen are taken straight away; history rows are asked for first.
func (m *Model) takeJob(job *copyJob) {
	c := m.copy
	m.leftWith = leftWith{took: true}
	if cmd, ok := m.pluginCommand(job.command); ok && job.use == takeCommand {
		m.leftWith.sent = cmd.Plugin
	}
	r, tab, base := job.region, job.tab, c.base
	for row := max(r.top, base); row <= r.bottom && row-base < len(c.snapText); row++ {
		job.screen = append(job.screen, c.snapText[row-base])
	}
	m.leaveCopy()
	if r.top >= base {
		m.finishTake(job, regionText(r, job.screen))
		return
	}
	m.reqSeq++
	job.id = "copy-" + strconv.Itoa(m.reqSeq)
	m.pendingCopy = job
	m.send(protocol.Message{Type: protocol.TypeHistory, ID: job.id, Tab: tab, Plain: true,
		From: r.top, Count: min(r.bottom, base-1) - r.top + 1})
}

// finishCopy copies or pins a region once its history rows have come.
// Lines that dropped off the history meanwhile are left out.
func (m *Model) finishCopy(msg protocol.Message) {
	job := m.pendingCopy
	m.pendingCopy = nil
	r := job.region
	if msg.From > r.top {
		r.top, r.start = msg.From, 0
	}
	rows := append(append([]protocol.PlainLine(nil), msg.PlainLines...), job.screen...)
	m.finishTake(job, regionText(r, rows))
}

// finishTake does with a region's text what job took it for.
func (m *Model) finishTake(job *copyJob, text string) {
	switch job.use {
	case takePin:
		m.pinText(job.owner, text)
		return
	case takeCommand:
		m.asksForJump()
		m.send(protocol.Message{Type: protocol.TypeCommand, Name: job.command, Tab: job.owner, Text: text, Source: job.source})
		return
	}
	pin := ""
	if job.use == takeDrag {
		pin = job.owner
	}
	m.writeClipboard(text, pin)
}

// shortPrefixKey writes a key as the strip does, the prefix part and all:
// "ctrl+b P" is "^b P".
func shortPrefixKey(k string) string {
	parts := strings.Fields(k)
	for i, p := range parts {
		parts[i] = shortKey(p)
	}
	return strings.Join(parts, " ")
}

// regionText is the text r takes from rows (its rows, top to bottom). A
// row that wraps joins the next into one line, and lines lose their
// trailing spaces. A block takes its columns from each row as a line.
func regionText(r region, rows []protocol.PlainLine) string {
	var lines []string
	var line strings.Builder
	for i, row := range rows {
		text := row.Text
		if r.kind != selLines {
			from, to, ok := r.columns(r.top+i, ansi.StringWidth(text))
			text = ""
			if ok {
				from, to = wholeCells(row.Text, from, to)
				text = ansi.Cut(row.Text, from, to)
			}
		}
		line.WriteString(text)
		if r.kind != selBlock && row.Wrapped && i < len(rows)-1 {
			continue
		}
		lines = append(lines, strings.TrimRight(line.String(), " "))
		line.Reset()
	}
	return strings.Join(lines, "\n")
}

// writeClipboard has text put on the clipboard, and says so in the strip once
// it is. A mouse copy offered for pinning is forgotten, and this one offered to
// the tab pin, "" for none.
func (m *Model) writeClipboard(text, pin string) { m.copySaying(text, pin, "") }

// copySaying is writeClipboard with what the strip says, "" for how many lines.
func (m *Model) copySaying(text, pin, says string) {
	m.lastCopy = nil
	m.copyText(text, func(err error) {
		// What's typed is being held back, and the notice has to go on saying so.
		held := strings.HasSuffix(m.notice, typeAgain)
		if err != nil {
			m.notice = "Couldn't copy: " + err.Error()
			if held {
				m.notice += ". " + typeAgain
			}
			return
		}
		if pin != "" {
			m.lastCopy = &copied{tab: pin, text: text}
		}
		if held {
			// The copy is why the past screen went, so that says it.
			if rest, ok := strings.CutPrefix(m.notice, backToNow); ok {
				m.notice = cmp.Or(says, saidLines(text)) + rest
			}
			return
		}
		m.notice = cmp.Or(says, saidLines(text))
		if k := m.keymap.KeyFor(keys.Pins); k != "" && pin != "" {
			m.notice += " · " + shortPrefixKey(k) + " then ⏎ pins it"
		}
	})
}

// saidLines is how a copy of text is said.
func saidLines(text string) string {
	if n := strings.Count(text, "\n") + 1; n > 1 {
		return "Copied " + strconv.Itoa(n) + " lines"
	}
	return "Copied 1 line"
}

// systemCopy writes text to the system clipboard: pbcopy on macOS, wl-copy,
// xclip or xsel on Linux. A variable so tests never write to the clipboard of
// whoever runs them.
var systemCopy = func(text string) error { return clipboard.Copy(text) }

// systemPaste is the text on the system clipboard.
var systemPaste = func() (string, error) { return clipboard.Paste() }
