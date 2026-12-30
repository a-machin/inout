// Package notesview is the notes editor: the program in a notes tab,
// two notes as tabs ("project", shared with whoever works on the project,
// and "mine"), saved as A types. It is a small editor of its own so that
// nothing needs saving by hand.
package notesview

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/clipboard"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

const (
	// saveAfter is how long after the last change the notes are written.
	saveAfter = 300 * time.Millisecond
	// pollEvery is how often the files are looked at for changes made
	// elsewhere (Claude editing the project's notes, say).
	pollEvery = 2 * time.Second
	// hangUpQuiet is how long nothing has been typed for when the editor ends
	// as its tab closes: what was typed just before is still on its way.
	// hangUpMost is the longest it takes, as the tab's program is killed 3
	// seconds after it's told.
	hangUpQuiet = 100 * time.Millisecond
	hangUpMost  = 1500 * time.Millisecond
)

// Files is where the notes live. A name is "project" or "mine". Read gives
// the text and when the file last changed (an empty text and the zero time
// for a file that isn't there yet); Write replaces the text, making the
// file's folder if it needs to, and gives when the file now says it changed.
type Files interface {
	Read(name string) (string, time.Time, error)
	Write(name, text string) (time.Time, error)
	// Keep puts text in a new file beside name's whose name says which kind
	// of version it is, and gives that name. Leave puts text that couldn't be
	// saved in a file that Left gives until it's dropped, and gives its path.
	Keep(name, kind, text string) (string, error)
	Leave(name, text string, read time.Time) (string, error)
	Left(name string) []Unsaved
	Drop(path string) error
	// SetPlace keeps where the cursor is in name's, for the next editor, and
	// Place gives it, nil when none is kept.
	SetPlace(name string, p Place) error
	Place(name string) *Place
}

// Messages the model's timers and reads give back.
type (
	readMsg struct {
		texts  [2]string
		mtimes [2]time.Time
		left   [2][]Unsaved
		places [2]*Place
		errs   [2]error
	}
	saveMsg struct{ gen int }
	pollMsg struct{}
	// endMsg is a look at whether the editor can end yet, once its tab is
	// closing (tabprog.HangUp).
	endMsg struct{}
	// typedLineMsg is how typing a line into the session went.
	typedLineMsg struct{ err error }
)

// note is one tab's text and cursor.
type note struct {
	name  string
	lines [][]rune
	crlf  []bool // whether the break after each line is Windows', \r\n; the last has none
	goal  int    // the column up and down keep to, with going
	going bool   // the last key was one of those
	row   int    // the cursor's line
	col   int    // the cursor's place in that line
	top   int    // the first row (as wrapped) shown
	away  bool   // the wheel has scrolled it, so the cursor may be off the screen
	dirty bool
	// loaded is whether a read has worked (a file that isn't there counts);
	// until then the tab can't be saved, so a file that couldn't be read is
	// never written over, and what's typed or pasted waits in held.
	loaded  bool
	held    []tea.Msg
	err     string    // why the tab's file couldn't be read or saved
	mtime   time.Time // when the file was last read or written
	base    string    // the file as it was then
	failed  bool      // the last save failed
	waits   bool      // the file was written over and A's text in the tab is still to be kept
	typed   bool      // A's text has been saved since a change elsewhere was last taken in
	left    []string  // paths of unsaved text taken up, to go once it's saved
	said    string    // where a version was kept, for the footer
	saidAt  time.Time
	under   bool  // the last line is only there for A to type on (see toEnd)
	placed  bool  // the cursor has been put where it belongs, so it's worth keeping
	kept    Place // where the cursor was last kept as being, once wasKept
	wasKept bool
	sel     *selection // nil since the last key, or change of the text
}

// text is the note as its file has it, with each line break as it was there.
func (n *note) text() string {
	last := len(n.lines) - 1
	if n.under {
		last--
	}
	var out strings.Builder
	for i, l := range n.lines[:last+1] {
		out.WriteString(string(l))
		if i < last {
			out.WriteString(n.breakAfter(i))
		}
	}
	return out.String()
}

func (n *note) breakAfter(i int) string {
	if n.crlf[i] {
		return "\r\n"
	}
	return "\n"
}

// split breaks the cursor's line in two at the cursor, which goes to the
// start of the second. The new break is like the one after the line, or
// before it when it's the last.
func (n *note) split() {
	line, crlf := n.lines[n.row], n.crlf[n.row]
	if n.row == len(n.lines)-1 {
		crlf = n.row > 0 && n.crlf[n.row-1]
	}
	n.lines[n.row] = line[:n.col:n.col]
	n.lines = slices.Insert(n.lines, n.row+1, slices.Clone(line[n.col:]))
	n.crlf = slices.Insert(n.crlf, n.row, crlf)
	n.row, n.col = n.row+1, 0
}

// join puts line i and the one after it together, without the break between.
func (n *note) join(i int) {
	n.lines[i] = slices.Concat(n.lines[i], n.lines[i+1])
	n.lines = slices.Delete(n.lines, i+1, i+2)
	n.crlf = slices.Delete(n.crlf, i, i+1)
}

// breaksOf gives n's lines the breaks text has, when it's the same but for
// those.
func (n *note) breaksOf(text string) {
	parts := strings.Split(text, "\n")
	for i := range parts[:len(parts)-1] {
		// A line can end in a carriage return of its own.
		n.crlf[i] = parts[i] == string(n.lines[i])+"\r"
	}
}

func (n *note) set(text string) {
	// Lines can come or go above the cursor, so its place is kept by what's
	// there. At the end it stays at the end, joining no line of the new text.
	if n.placed {
		p := n.place()
		defer n.goTo(&p)
	}
	n.under, n.sel = false, nil
	n.lines = nil
	for _, l := range strings.Split(plainBreaks(text), "\n") {
		n.lines = append(n.lines, []rune(l))
	}
	n.crlf = make([]bool, len(n.lines))
	n.breaksOf(text)
	n.row = min(n.row, len(n.lines)-1)
	n.col, _ = glyphAt(n.lines[n.row], n.col)
}

// Model is the notes editor.
type Model struct {
	files Files
	tabs  [2]*note
	cur   int // the tab shown
	w, h  int
	gen   int  // the last change's number; a save tick for an older one is stale
	asked bool // the first read has come back
	now   func() time.Time
	hung  time.Time          // when the tab began to close, zero while it's open
	typed time.Time          // when a key or a paste last came
	copy  func(string) error // puts text on the clipboard
	// typeLine types a line into the session behind the notes, not sending it.
	typeLine func(string) error
	notice   string    // what came of the last copy, for the footer
	edge     int       // which way a drag scrolls, 0 for not
	edgeX    int       // the pointer's column then
	edging   bool      // there's an edgeMsg to come
	resuming *scrolled // where an older build left off, until the first read
	chose    bool      // the tab to show is settled: the last editor's, or one A has gone to
}

// New is an editor of the project's notes and A's own, read through f.
// project and mine are the names f knows them by.
func New(f Files, project, mine string) *Model {
	m := &Model{files: f, w: 80, h: 24, now: time.Now, copy: clipboard.Copy}
	for i, name := range []string{project, mine} {
		m.tabs[i] = &note{name: name}
		m.tabs[i].set("")
	}
	return m
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(tea.Sequence(joinedEmoji, m.read()), m.pollTick())
}

// joinedEmoji tells Bubble Tea that the terminal draws joined emoji as one,
// as the one a tab runs in does without saying so when asked. Otherwise it
// takes a family to be as wide as its four people, and leaves out what it
// thinks is past the end of the row.
func joinedEmoji() tea.Msg {
	return tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset}
}

// read gives both files as they are on disk.
func (m *Model) read() tea.Cmd {
	return func() tea.Msg {
		var r readMsg
		for i, n := range m.tabs {
			r.texts[i], r.mtimes[i], r.errs[i] = m.files.Read(n.name)
			r.left[i] = m.files.Left(n.name)
			r.places[i] = m.files.Place(n.name)
		}
		return r
	}
}

// Hints is the one key the notes have that isn't an editor's.
func (m *Model) Hints() []protocol.TabHint {
	return []protocol.TabHint{{Key: "^⏎", Label: "type line in session", Press: "ctrl+enter"}}
}

func (m *Model) pollTick() tea.Cmd {
	return tea.Tick(pollEvery, func(time.Time) tea.Msg { return pollMsg{} })
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case readMsg:
		m.asked = true
		for i, n := range m.tabs {
			switch {
			case msg.errs[i] != nil:
				n.err = "can't read the notes: " + msg.errs[i].Error()
			case !n.dirty:
				n.onDisk(msg.texts[i], msg.mtimes[i])
				m.takeLeft(n, msg.left[i])
				n.goTo(msg.places[i])
			}
		}
		m.showLast(msg.places)
		if m.resuming != nil {
			m.goOn()
		}
		cmd = m.typeHeld()
	case tea.InterruptMsg:
		m.save()
		return m, tea.Quit
	case pollMsg:
		if m.asked { // until then the first read is still on its way
			m.retry()
			m.reload()
			if !m.chose {
				m.showLast([2]*Place{m.files.Place(m.tabs[0].name), m.files.Place(m.tabs[1].name)})
			}
			m.keepPlaces()
		}
		cmd = tea.Batch(m.typeHeld(), m.pollTick())
	case saveMsg:
		if msg.gen == m.gen {
			m.save()
			m.keepPlaces()
		}
	case tabprog.HangUp:
		if m.hung.IsZero() {
			m.hung = m.now()
			m.typed = m.hung // what's on its way comes within hangUpQuiet
			cmd = endTick()
		}
	case endMsg:
		if m.canEnd() {
			return m, tea.Quit // Run saves
		}
		cmd = endTick()
	case tea.PasteMsg:
		m.typed = m.now()
		cmd = m.paste(msg)
	case tea.KeyPressMsg:
		m.typed = m.now()
		cmd = m.key(msg)
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			m.click(msg.X, msg.Y)
		}
	case tea.MouseMotionMsg:
		if msg.Button == tea.MouseLeft {
			cmd = m.drag(msg.X, msg.Y)
		}
	case tea.MouseReleaseMsg:
		cmd = m.letGo()
	case edgeMsg:
		cmd = m.scrollEdge()
	case typedLineMsg:
		m.notice = ""
		if msg.err != nil {
			m.notice = msg.err.Error()
		}
	case copiedMsg:
		m.copied(msg)
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.scroll(-wheelstep.Lines())
		case tea.MouseWheelDown:
			m.scroll(wheelstep.Lines())
		}
	}
	m.follow()
	return m, cmd
}

// click puts the cursor at column x of screen row y, or shows the tab whose
// name is there.
func (m *Model) click(x, y int) {
	m.notice = ""
	n := m.tabs[m.cur]
	endLine := n.endLine() // as it's drawn now
	at := m.spotAt(x, n.top+y-1)
	n.sel = nil
	if y == 0 {
		for i, t := range m.tabs {
			w := ansi.StringWidth(tabLabel(t))
			if x >= 0 && x < w {
				m.cur, m.chose = i, true
			}
			x -= w + len(tabBetween)
		}
		return
	}
	if !n.loaded || y > m.bodyRows() {
		return
	}
	n.away, n.going = false, false
	n.row, n.col = at.from.row, at.from.col
	n.sel = &selection{x: x, y: y, held: true, from: at, to: at, endLine: endLine}
}

// scroll moves the notes by rows under the window, and not the cursor.
func (m *Model) scroll(rows int) {
	n := m.tabs[m.cur]
	n.top, n.away = n.top+rows, true // follow keeps it to the rows there are
}

func endTick() tea.Cmd {
	return tea.Tick(hangUpQuiet/4, func(time.Time) tea.Msg { return endMsg{} })
}

// canEnd reports whether the editor has all that was typed at it, or has no
// more time to wait for it.
func (m *Model) canEnd() bool {
	if m.now().Sub(m.hung) >= hangUpMost {
		return true
	}
	reading := slices.ContainsFunc(m.tabs[:], func(n *note) bool { return !n.loaded && n.err == "" })
	return !reading && m.now().Sub(m.typed) >= hangUpQuiet
}

// typeHeld types what was held for each tab that has been read since.
func (m *Model) typeHeld() tea.Cmd {
	cur := m.cur
	defer func() { m.cur = cur }()
	var cmd tea.Cmd // the last change's: one wait saves them all
	for i, n := range m.tabs {
		if !n.loaded {
			continue
		}
		m.cur = i
		held := n.held
		n.held = nil
		for _, msg := range held {
			var c tea.Cmd
			switch msg := msg.(type) {
			case tea.KeyPressMsg:
				c = m.key(msg)
			case tea.PasteMsg:
				c = m.paste(msg)
			}
			if c != nil {
				cmd = c
			}
		}
	}
	return cmd
}

// paste puts pasted text at the cursor, once the tab has been read.
func (m *Model) paste(msg tea.PasteMsg) tea.Cmd {
	if n := m.tabs[m.cur]; !n.loaded {
		n.held = append(n.held, msg)
		return nil
	}
	n := m.tabs[m.cur]
	n.away, n.going, n.sel = false, false, nil
	m.notice = ""
	m.insert(msg.Content)
	return m.changed()
}

// reload takes in a file that changed on disk, for each tab that has no
// unsaved typing (saving that looks at the change), and reads one that
// couldn't be read before.
func (m *Model) reload() {
	for _, n := range m.tabs {
		if !n.dirty {
			m.reloadNote(n)
		}
	}
}

// reloadNote is reload for n. What its file has says whether it changed, not
// its time: a file copied over it can be older.
func (m *Model) reloadNote(n *note) {
	text, mt, err := m.files.Read(n.name)
	if err != nil {
		n.err = "can't read the notes: " + err.Error()
		return
	}
	n.err = ""
	if n.loaded && text == n.base {
		n.mtime, n.waits = mt, false
		return
	}
	var left []Unsaved // taken up as the notes open, so only at the first read
	first := !n.loaded
	if first {
		left = m.files.Left(n.name)
	}
	err = m.takeIn(n, text, mt)
	n.waits = err != nil
	if err != nil {
		n.err = "can't keep your version of the notes: " + err.Error()
		return // it's only here now: tried again at the next check
	}
	m.takeLeft(n, left)
	if first {
		n.goTo(m.files.Place(n.name))
	}
}

// FlushNow writes each tab that has unsaved changes and was read, and gives
// the first failure. What can't be written, or was typed while the file
// couldn't be read, is put by for the next open, and so is A's saved text
// when something has written over it and it can't be kept beside that.
// Run calls it when the program ends, however it ends.
func (m *Model) FlushNow() error {
	if f, ok := m.files.(interface{ endSoon() }); ok {
		f.endSoon()
	}
	err := m.save()
	defer m.keepPlaces()
	if other := 1 - m.cur; !m.chose && len(m.tabs[m.cur].held) > 0 {
		// What A typed is put by for the note they were in. Only the other's
		// place matters, and asking for one can take a while.
		var places [2]*Place
		places[other] = m.files.Place(m.tabs[other].name)
		m.showLast(places)
	}
	for _, n := range m.tabs {
		if n.loaded && !n.dirty {
			m.reloadNote(n)
		}
		if n.loaded && (n.dirty || n.waits) || len(n.held) > 0 && !n.loaded {
			err = errors.Join(err, m.leaveUnsaved(n))
		}
	}
	return err
}

// save writes each tab that has changes.
func (m *Model) save() (first error) {
	for _, n := range m.tabs {
		if !n.dirty || !n.loaded {
			continue
		}
		if err := m.saveNote(n); first == nil {
			first = err
		}
	}
	return first
}

// changed marks the current tab as having unsaved changes and starts the
// wait to save them.
func (m *Model) changed() tea.Cmd {
	m.tabs[m.cur].dirty = true
	m.gen++
	gen := m.gen
	return tea.Tick(saveAfter, func(time.Time) tea.Msg { return saveMsg{gen} })
}

func (m *Model) bodyRows() int { return max(m.h-2, 1) }

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	for _, n := range m.tabs {
		if n.said != "" && m.now().Sub(n.saidAt) >= saidFor {
			n.said = ""
		}
	}
	n := m.tabs[m.cur]
	if msg.String() != "tab" {
		n.away = false
	}
	line := n.lines[n.row]
	switch msg.String() {
	case "up", "down", "pgup", "pgdown":
	default:
		n.going = false
	}
	if !n.loaded {
		// Nothing to edit until the file has been read. A types as soon as
		// the notes open, so the keys wait for it.
		switch msg.String() {
		case "ctrl+c":
			return tea.Quit
		case "tab":
			m.cur, m.chose = 1-m.cur, true
		default:
			n.held = append(n.held, msg)
		}
		return nil
	}
	m.notice = ""
	switch msg.String() {
	case "ctrl+c":
		if cmd := m.copySelected(); cmd != nil {
			return cmd
		}
	case "backspace", "delete":
		if n.cutSelected() {
			return m.changed()
		}
	}
	n.sel = nil
	switch msg.String() {
	case "ctrl+c":
		m.save()
		return tea.Quit
	case "tab":
		m.cur, m.chose = 1-m.cur, true
	case "ctrl+enter":
		if m.typeLine == nil {
			return nil
		}
		typeLine, text := m.typeLine, string(line)
		return func() tea.Msg { return typedLineMsg{typeLine(text)} }
	case "left":
		if n.col > 0 {
			n.col, _ = glyphAt(line, n.col-1)
		} else if n.row > 0 {
			n.row--
			n.col = len(n.lines[n.row])
		}
	case "right":
		if n.col < len(line) {
			_, n.col = glyphAt(line, n.col)
		} else if n.row < len(n.lines)-1 {
			n.row++
			n.col = 0
		}
	case "up":
		m.moveRows(-1)
	case "down":
		m.moveRows(1)
	case "pgup":
		m.moveRows(-m.bodyRows())
	case "pgdown":
		m.moveRows(m.bodyRows())
	// The line and word keys are textbox's, under the names they arrive by.
	case "home", "ctrl+a", "meta+left", "super+left":
		n.col = 0
	case "end", "ctrl+e", "meta+right", "super+right":
		n.col = len(line)
	case "alt+left", "alt+b":
		if n.col > 0 {
			n.col = wordStart(line, n.col)
		} else if n.row > 0 {
			n.row--
			n.col = len(n.lines[n.row])
		}
	case "alt+right", "alt+f":
		if n.col < len(line) {
			n.col = wordEnd(line, n.col)
		} else if n.row < len(n.lines)-1 {
			n.row++
			n.col = 0
		}
	case "alt+backspace", "ctrl+w":
		if n.col == 0 {
			return m.key(tea.KeyPressMsg{Code: tea.KeyBackspace})
		}
		return m.cutBack(wordStart(line, n.col))
	case "ctrl+u", "meta+backspace", "super+backspace":
		if n.col == 0 {
			return m.key(tea.KeyPressMsg{Code: tea.KeyBackspace})
		}
		return m.cutBack(0)
	case "enter", "ctrl+j", "shift+enter", "alt+enter":
		// An Enter typed before the program has the terminal comes as ctrl+j,
		// and so does a line break pasted then.
		n.useUnder()
		n.split()
		return m.changed()
	case "backspace":
		n.useUnder() // it goes
		switch {
		case n.col > 0:
			from, _ := glyphAt(line, n.col-1)
			n.lines[n.row] = append(line[:from:from], line[n.col:]...)
			n.col = from
		case n.row > 0:
			n.row--
			n.col = len(n.lines[n.row])
			n.join(n.row)
		default:
			return nil
		}
		return m.changed()
	case "delete":
		switch {
		case n.col < len(line):
			_, to := glyphAt(line, n.col)
			n.lines[n.row] = append(line[:n.col:n.col], line[to:]...)
		case n.row < len(n.lines)-1:
			n.under = n.under && n.row+1 < len(n.lines)-1
			n.join(n.row)
		default:
			return nil
		}
		return m.changed()
	default:
		if msg.Text == "" {
			return nil
		}
		m.insert(msg.Text)
		return m.changed()
	}
	return nil
}

// cutBack takes out the cursor's line from column from to the cursor.
func (m *Model) cutBack(from int) tea.Cmd {
	n := m.tabs[m.cur]
	n.useUnder()
	line := n.lines[n.row]
	n.lines[n.row] = append(line[:from:from], line[n.col:]...)
	n.col = from
	return m.changed()
}

// wordStart is where the word before column col of line starts, and wordEnd
// where the one after it ends.
func wordStart(line []rune, col int) int {
	for col > 0 && unicode.IsSpace(line[col-1]) {
		col--
	}
	for col > 0 && !unicode.IsSpace(line[col-1]) {
		col--
	}
	return col
}

func wordEnd(line []rune, col int) int {
	for col < len(line) && unicode.IsSpace(line[col]) {
		col++
	}
	for col < len(line) && !unicode.IsSpace(line[col]) {
		col++
	}
	return col
}

// moveRows moves the cursor d rows on the screen, going through each row of a
// line that's wrapped. It keeps the column it had at the first of a run of
// such moves, where the row is long enough.
func (m *Model) moveRows(d int) {
	n := m.tabs[m.cur]
	w := max(m.w, 1)
	gs := layout(n.lines[n.row], w)
	row, x := placeOf(gs, n.col, w)
	if !n.going {
		n.goal, n.going = x, true
	}
	for ; d < 0; d++ {
		if row > 0 {
			row--
		} else if n.row > 0 {
			n.row--
			gs = layout(n.lines[n.row], w)
			row = lastRow(gs)
		}
	}
	for ; d > 0; d-- {
		// A cursor after a full row can be past the last: that row is only
		// there for it.
		if row < lastRow(gs) {
			row++
		} else if n.row < len(n.lines)-1 {
			n.row++
			gs = layout(n.lines[n.row], w)
			row = 0
		}
	}
	n.col = charAt(gs, row, n.goal)
}

// lastRow is the last row of a line laid out as gs.
func lastRow(gs []glyph) int {
	if len(gs) == 0 {
		return 0
	}
	return gs[len(gs)-1].row
}

// insert puts text (which may have line breaks) at the cursor.
func (m *Model) insert(text string) {
	n := m.tabs[m.cur]
	n.useUnder()
	for _, r := range strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n") {
		line := n.lines[n.row]
		if r == '\n' {
			n.split()
			continue
		}
		n.lines[n.row] = append(line[:n.col:n.col], append([]rune{r}, line[n.col:]...)...)
		n.col++
	}
}

// rowsOf is how many screen rows line i takes at width w, laid out as gs.
func (n *note) rowsOf(i int, gs []glyph, w int) int {
	rows := lastRow(gs) + 1
	if i == n.endLine() {
		// A cursor after the last character of a full row needs a row.
		row, _ := placeOf(gs, len(n.lines[i]), w)
		rows = max(rows, row+1)
	}
	return rows
}

// endLine is the line the cursor is at the end of, -1 for none. While there's
// a selection it's as it was at the press, so that the text doesn't move under
// the pointer.
func (n *note) endLine() int {
	switch {
	case n.sel != nil:
		return n.sel.endLine
	case n.col == len(n.lines[n.row]):
		return n.row
	}
	return -1
}

// wrapped is the screen rows n's lines take at width w, as the text of
// each, and the screen row and column of the cursor.
func (n *note) wrapped(w int) (rows []string, cy, cx int) {
	w = max(w, 1)
	for i, l := range n.lines {
		gs := layout(l, w)
		if i == n.row {
			row, x := placeOf(gs, n.col, w)
			cy, cx = len(rows)+row, x
		}
		for k := range n.rowsOf(i, gs, w) {
			rows = append(rows, n.rowText(i, k, gs, w))
		}
	}
	return rows, cy, cx
}

// follow scrolls the current tab so its cursor shows, unless the wheel has
// scrolled it since the last key or the mouse is selecting. There's no room
// left under the notes with more of them above.
func (m *Model) follow() {
	n := m.tabs[m.cur]
	rows, cy, _ := n.wrapped(m.w)
	h := m.bodyRows()
	if !n.away && n.sel == nil {
		if cy >= n.top+h {
			n.top = cy - h + 1
		}
		n.top = min(n.top, cy)
	}
	n.top = max(0, min(n.top, len(rows)-h))
}

// tabLabel is the name of t in the top row, and tabBetween what's between two.
func tabLabel(t *note) string { return " " + t.name + " " }

const tabBetween = "|"

func (m *Model) View() tea.View {
	n := m.tabs[m.cur]
	active := lipgloss.NewStyle().Reverse(true)
	var tabs strings.Builder
	for i, t := range m.tabs {
		label := tabLabel(t)
		if i == m.cur {
			label = active.Render(label)
		}
		if i > 0 {
			tabs.WriteString(tabBetween)
		}
		tabs.WriteString(label)
	}
	// The names the files go by, "project" and "mine", are the tab labels.
	rows, cy, cx := n.wrapped(m.w)
	h := m.bodyRows()
	body := make([]string, 0, h)
	for i := n.top; i < n.top+h; i++ {
		if i < len(rows) {
			body = append(body, rows[i])
		} else {
			body = append(body, "")
		}
	}
	if n.loaded && n.text() == "" && h > 0 {
		about := "Nothing yet. What you type here is saved as you go, and your Claudes can read it."
		if m.cur > 0 {
			about = "Nothing yet. What you type here is saved as you go, and is yours alone."
		}
		for i, l := range strings.Split(ansi.Wordwrap(about, max(m.w, 1), ""), "\n") {
			if i < h {
				body[i] = lipgloss.NewStyle().Faint(true).Render(l)
			}
		}
	}
	state := "saved"
	for _, t := range m.tabs {
		if t.dirty {
			state = "saving"
		}
	}
	if !n.loaded {
		state = "loading"
	}
	foot := state
	for _, t := range m.tabs {
		if t.err != "" {
			foot = t.err + " · " + foot
			break
		}
	}
	for _, t := range m.tabs {
		if t.said != "" {
			foot = t.said + " · " + foot
		}
	}
	if m.notice != "" {
		foot = m.notice + " · " + foot
	}
	v := tea.NewView(strings.Join(append(append([]string{tabs.String()}, body...), foot), "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if _, _, selected := n.selected(); !selected && cy >= n.top && cy < n.top+h {
		v.Cursor = tea.NewCursor(min(cx, max(m.w-1, 0)), cy-n.top+1)
	}
	return v
}
