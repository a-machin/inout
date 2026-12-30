// Package boardview is `inout board`: the program in a repo's board tab,
// where A reads the cards of the repo's projects in three columns (todo, in
// progress, done), with a lane for each project, and moves about them.
package boardview

import (
	"errors"
	"image/color"
	"reflect"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/reader"
	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/textbox"
)

// pollEvery is how often the board is read for changes.
const pollEvery = time.Second

// queueMost is how many keys and pastes are kept during a call to the server;
// any more are dropped.
const queueMost = 64

// lateKeys is how long A must type nothing, once a key has been dropped, for
// keys to reach the board again (see typed).
const lateKeys = 400 * time.Millisecond

const notReadYet = "A card can't be added until the board has been read."

// Server is how the view reaches the board. List gives the lanes, with those
// of archived projects when asked. A card is named by its ref: "one/b1", or
// "b1" for one of the project the board was opened from. Move gives the card
// as it is in the other project. Send gives the card as it then
// is, Waiting when it goes once the main agent stops, or in a moment when
// Cleared is set too; its error text is
// shown on the status line as it is.
type Server interface {
	List(archived bool) (board.Lanes, error)
	Add(project, title, notes, column string) (board.Card, error)
	Update(ref string, column *string, take *bool) (board.Card, error)
	// Edit changes the title or the notes, or both, of a card that says was. It
	// is refused, with board.ErrChanged's text, when what it changes has
	// changed by then.
	Edit(ref string, was board.Text, title, notes *string) (board.Card, error)
	Move(ref, project, column string) (board.Card, error)
	Delete(ref string) error
	Send(ref string) (board.Sent, error)
	Fold(project string, folded bool) error
	// EscUnused tells InOut that A pressed esc with nothing in the view to
	// leave, so a float showing it can close.
	EscUnused() error
}

// Colours are the theme's colours by name (see colourNames), as #rrggbb; one
// missing is drawn in the terminal's own colour.
type Colours map[string]string

var colourNames = []string{"text", "muted", "border", "selected", "working", "done", "needs_you", "raised", "button", "hover", "hover_row"}

// ColoursFrom reads the colours InOut gives a board tab, as it gives a
// plugin panel: INOUT_COLOUR_<NAME>.
func ColoursFrom(getenv func(string) string) Colours {
	c := Colours{}
	for _, name := range colourNames {
		if v := getenv("INOUT_COLOUR_" + strings.ToUpper(name)); v != "" {
			c[name] = v
		}
	}
	return c
}

// Messages the view's commands give back.
type (
	// readMsg is what a read of the board came back with. n is its number:
	// reads are numbered as they are asked for.
	readMsg struct {
		n     int
		board board.Lanes
		err   error
	}
	tickMsg struct{}

	// doneMsg is what a call to the server came back with: the status to
	// show if it worked, and the ref of the card or lane the cursor goes to.
	doneMsg struct {
		err    error
		status string
		id     string
		waits  bool // the status says id waits for the main agent
	}
	// reloadMsg is a read after a change. It is not the poll's, so it
	// doesn't start another tick.
	reloadMsg readMsg
)

// Failed is for tabprog.WithHints, which sends the hints again after a call
// that did.
func (m readMsg) Failed() bool   { return m.err != nil }
func (m reloadMsg) Failed() bool { return m.err != nil }
func (m doneMsg) Failed() bool   { return m.err != nil }

// Model is the board tab's view.
type Model struct {
	// Vim says whether vim keys are on, as the settings have it now; nil is on.
	Vim func() bool
	// Drafts is where what's typed is kept until it's on a card.
	Drafts  Drafts
	srv     Server
	colours Colours
	now     func() time.Time
	w, h    int

	lanes                  []lane          // the projects and their cards, as List gave them
	cols                   [3][]entry      // what each column lists of them (see listed)
	from                   string          // the project the board was last opened from
	touched                time.Time       // when A last pressed or clicked something
	allDone                map[string]bool // the projects whose done cards all show
	archived               bool            // the archived projects show too
	unfinished, archivedIn int             // the cards to do in archived projects, and how many those are in
	pick                   *picker         // the list of projects to move a card to, while it is up
	laid                   [3]*laid        // cols as laid out, nil once they change (see laidOut)
	placed                 bool            // and whether each has its line (see place)
	idW                    int             // the width of the longest id
	loaded                 bool            // the first read has answered
	status                 string          // what A needs to know, until the next key
	// waiting is the card status last said waits for the main agent, and
	// waitingSays what it said.
	waiting, waitingSays string
	failed               string // why the last read failed, shown until one works

	col, row int    // the selected card; row is 0 in an empty column
	top      [3]int // the first line of each column drawn, for scrolling
	pendingG bool   // a g waits for the second

	reading  string           // the ref of the card that is open, or "" (see page.go)
	page     *reader.View     // what it is drawn on
	openedAt time.Time        // when it was opened
	edit     *editor          // the editor, while it is up (see edit.go)
	discard  bool             // the question is up whether to throw away what's in it
	kept     map[string]Draft // what was typed and isn't on its card, by Draft.key
	drafted  map[string]bool  // the projects whose drafts are in kept

	hover    string // the card or heading under the pointer, or ""
	hoverCol int    // the column under it on an open card, or -1

	box     *textbox.Box // the search box at the bottom, while it is up
	filter  string       // the words the cards shown must have, or ""
	confirm string       // the card the delete question is about, or ""
	focus   string       // the card the cursor goes to at the next read
	busy    bool         // a call to the server, or the read after it, is out
	queue   []tea.Msg    // what was typed meanwhile that opens a box, and into it (see typed)

	dropped time.Time // when a key was last dropped (see typed)
	reads   int       // how many reads have been asked for
	shown   int       // the number of the read shown

	lay            layout    // where the last View drew things
	pressID        string    // the card the left button went down on, until it comes up
	pressCol       int       // the column that card is in
	pressX, pressY int       // and where it went down
	pressLane      string    // and its project
	drag           int       // the column a dragged card is over, or -1
	dragLane       string    // the other project it is over, or ""
	lastID         string    // the card the last press was on, for a double click
	lastAt         time.Time // when
	wraps          int       // how many titles have been wrapped, for the tests
	stale          bool      // something may show that didn't when drawn was drawn
	drawn          string    // the last View
	drawnAt        int64     // the minute it was drawn in, as the ages go by that
	got            board.Lanes
	followed       cursorKey // where follow last took the cursor, so it only follows it when it moves
	resuming       *place    // where an older build left off, until the first read
}

// New is the view of the board srv reaches, drawn in colours; now says what
// time it is, for the ages on the cards.
func New(srv Server, colours Colours, now func() time.Time) *Model {
	return &Model{srv: srv, colours: colours, now: now, w: 80, h: 24, drag: -1, hoverCol: -1, allDone: map[string]bool{}, kept: map[string]Draft{}, drafted: map[string]bool{},
		Drafts: noDrafts{}, page: reader.New(colours), stale: true}
}

func (m *Model) Init() tea.Cmd { return m.read() }

func (m *Model) read() tea.Cmd {
	m.reads++
	n, archived := m.reads, m.archived
	return func() tea.Msg {
		b, err := m.srv.List(archived)
		return readMsg{n, b, err}
	}
}

// reread reads the board again after a change, so it shows at once.
func (m *Model) reread() tea.Cmd {
	read := m.read()
	return func() tea.Msg { return reloadMsg(read().(readMsg)) }
}

// call runs f, a call to the server, off the update loop. f gives the id of
// the card the cursor goes to.
func (m *Model) call(status string, f func() (string, error)) tea.Cmd {
	m.busy = true
	return func() tea.Msg {
		id, err := f()
		return doneMsg{err: err, status: status, id: id}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	was := m.stale
	m.stale = true
	switch msg := msg.(type) {
	case draftMsg:
		m.keepDraft()
		return m, nil
	case tea.MouseMotionMsg:
		if msg.Button == tea.MouseNone {
			m.stale = m.point(msg.X, msg.Y) || was
			return m, nil
		}
		m.touched = m.now()
		cmd := m.mouse(msg)
		m.follow()
		return m, cmd
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tabprog.Theme:
		m.colours = ColoursFrom(msg.Getenv)
		m.page.SetColours(m.colours)
	case readMsg:
		// While a call is out its own read is the one to show: an older one
		// would use up focus. One asked for before that and answered after it
		// would take the new card away again.
		if !m.busy && msg.n >= m.shown {
			if msg.err == nil && m.loaded && m.failed == "" && !m.held() && reflect.DeepEqual(msg.board, m.got) {
				m.shown, m.stale = msg.n, was // as it was a second ago
			} else {
				m.took(msg)
				m.follow()
			}
		}
		tick := tea.Tick(pollEvery, func(time.Time) tea.Msg { return tickMsg{} })
		if !m.busy && len(m.lanes) > 0 {
			return m, tea.Batch(tick, m.runQueue()) // what was typed before it could be read
		}
		return m, tick
	case tickMsg:
		m.stale = was
		return m, m.read()
	case reloadMsg:
		m.took(readMsg(msg))
		m.follow()
		m.busy = false
		if msg.err != nil {
			m.dropQueue()
		}
		return m, m.runQueue()
	case doneMsg:
		if msg.err != nil {
			// The board isn't as A thought, so what was typed next isn't run.
			m.busy = false
			m.dropQueue()
			m.status = msg.err.Error()
			break
		}
		m.closeBox()
		if m.edit != nil {
			m.dropDraft(m.edit.draft())
			m.closeEditor()
		}
		if m.reading != "" {
			m.reading = msg.id // one moved to another project has a new name there
		}
		m.status = msg.status
		if m.waiting, m.waitingSays = "", ""; msg.waits {
			m.waiting, m.waitingSays = msg.id, msg.status
		}
		m.focus = msg.id
		m.follow()
		return m, m.reread()
	case tea.KeyPressMsg, tea.PasteMsg:
		m.touched = m.now()
		cmd := m.typed(msg)
		m.follow()
		return m, cmd
	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg:
		m.touched = m.now()
		cmd := m.mouse(msg)
		if _, ok := msg.(tea.MouseWheelMsg); ok {
			return m, cmd
		}
		m.follow()
		return m, cmd
	}
	m.follow()
	return m, nil
}

// typed does what a key or a paste does. While a call is out, or until the
// board has first been read, it is dropped, as the cursor may be on another
// card once the board is read again, but for a key that opens a box on no
// card, and all that comes after that: those are kept for runQueue. Once a
// key has been dropped A may be typing for a box that isn't there, so the
// keys after it are too, until none has been typed for lateKeys. A box that
// is up still takes them. An esc with nothing to leave is InOut's whatever is
// out, as it's only of use at once.
func (m *Model) typed(msg tea.Msg) tea.Cmd {
	key, isKey := msg.(tea.KeyPressMsg)
	out := m.busy || len(m.lanes) == 0 // or the board hasn't been read yet
	late := !m.dropped.IsZero() && m.now().Sub(m.dropped) < lateKeys
	switch {
	case isKey && key.String() == "ctrl+c":
		return m.interrupt()
	case m.reading != "" && !m.typing() && !m.asking() && isKey && m.onlyReads(key.String()):
		return m.act(msg)
	case out && len(m.queue) < queueMost && (len(m.queue) > 0 || !late && m.reading == "" && opensBox(msg)):
		if m.queue = append(m.queue, msg); !m.busy && m.failed == "" {
			m.status = notReadYet
		}
	case out, late && !m.typing():
		if isKey {
			m.dropped = m.now()
		}
		if isKey && key.String() == "esc" {
			return m.escUnused()
		}
	default:
		return m.act(msg)
	}
	return nil
}

// onlyReads reports whether k only reads the open card, so it works while a call
// is out.
func (m *Model) onlyReads(k string) bool {
	switch k {
	case "esc":
		return true
	case "ctrl+c", "left", "right", "h", "l", "e", "enter", "m", "s", "t", "d", "H", "L", "shift+left", "shift+right":
		return false
	}
	return true
}

// interrupt is ctrl+c: it puts away the box, the question or what was typed
// for a box still to come, and quits only with none of them. A box whose text
// is on its way to the server stays.
func (m *Model) interrupt() tea.Cmd {
	switch {
	case m.box != nil:
		if !m.busy {
			m.filter = ""
			m.show()
			m.closeBox()
		}
	case m.discard:
		m.discard = false
	case m.edit != nil:
		if !m.busy {
			if m.discard = m.edit.changed(); !m.discard {
				m.dropDraft(m.edit.draft())
				m.closeEditor()
			}
		}
	case m.asking():
		m.confirm, m.pick = "", nil
	case m.reading != "":
		m.back()
	case len(m.queue) > 1: // more than the key that opens the box
		m.dropQueue()
	default:
		return tea.Quit
	}
	return nil
}

// act does what msg, a key or a paste, does now.
func (m *Model) act(msg tea.Msg) tea.Cmd {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		return m.key(key)
	}
	return m.paste(msg)
}

// dropQueue drops what was kept during a call.
func (m *Model) dropQueue() {
	if len(m.queue) > 0 {
		m.queue, m.dropped = nil, m.now()
	}
}

// opensBox reports whether msg is a key that opens a box that is about no
// card: a new card's, or the search.
func opensBox(msg tea.Msg) bool {
	key, ok := msg.(tea.KeyPressMsg)
	return ok && slices.Contains([]string{"a", "n", "/"}, key.String())
}

// runQueue runs what was kept during a call, now that it is done. Once the
// box is closed again, only a key that opens one is run; any other is dropped
// with all that follows, so none of it acts on a card. Once it makes a call of
// its own, the rest is as if typed during that.
func (m *Model) runQueue() tea.Cmd {
	var cmds []tea.Cmd
	for len(m.queue) > 0 {
		msg := m.queue[0]
		if !m.typing() && (m.reading != "" || !opensBox(msg)) {
			m.dropQueue()
			break
		}
		m.queue = m.queue[1:]
		cmd := m.act(msg)
		m.follow()
		if m.busy {
			later := m.queue
			m.queue = nil
			for _, msg := range later {
				m.typed(msg)
			}
			return tea.Batch(append(cmds, cmd)...)
		}
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// paste puts what was pasted in the box or the editor, if one is up.
func (m *Model) paste(msg tea.Msg) tea.Cmd {
	paste, ok := msg.(tea.PasteMsg)
	if !ok || !m.typing() || m.discard {
		return nil
	}
	m.status = ""
	if m.edit != nil {
		return m.editPaste(paste)
	}
	m.box.Update(paste)
	m.filter = strings.TrimSpace(m.box.Value())
	m.show()
	return nil
}

// note is the status line: what A needs to know, else why the board can't be
// read.
func (m *Model) note() string {
	if m.status != "" {
		return m.status
	}
	return m.failed
}

// took puts the cards a read gave in their columns; one that failed leaves
// those there are. The cursor stays on the
// same card if it is still on the board, even in another column, otherwise
// on the card now at its place, or the last one.
func (m *Model) took(msg readMsg) {
	m.shown = msg.n
	m.loaded = true
	m.failed = ""
	if b := msg.board; msg.err == nil && len(b.Lanes) == 1 && b.Lanes[0].Err != "" {
		msg.err = errors.New(b.Lanes[0].Err) // the whole of the board
	}
	if msg.err != nil {
		m.failed = msg.err.Error()
		if !strings.HasPrefix(m.failed, board.Unreadable) {
			m.failed = "Can't read the board: " + m.failed
		}
		return
	}
	from := m.resuming
	if from != nil {
		m.resuming = nil
		m.goOn(from)
	}
	moved := msg.board.From != m.from
	if moved {
		m.touched = time.Time{} // it has just been opened, so the lanes may change places
		if m.reading != "" {
			m.back() // to the lane it was opened for
		}
	}
	m.from = msg.board.From
	m.unfinished, m.archivedIn = msg.board.Unfinished, msg.board.Archived
	m.got = msg.board
	m.setLanes(msg.board.Lanes)
	m.sortDrafts()
	// What was said of a card that waits goes once it no longer does.
	if c, _ := m.card(m.waiting); m.waiting != "" && !c.Waiting {
		if m.status == m.waitingSays {
			m.status = ""
		}
		m.waiting, m.waitingSays = "", ""
	}
	m.show()
	if m.reading != "" && !m.has(m.reading) {
		if m.edit == nil || m.edit.ref != m.reading {
			m.status = m.say(m.reading) + " is no longer on the board."
		}
		m.reading = ""
	}
	if moved {
		m.goToLane(m.from)
	} else if from != nil {
		m.scrollBack(from)
	}
}

// show lists in the columns what the lanes, folds and search say. The cursor
// goes to the card or heading in focus, else stays on the one it is on if
// that still shows, even in another column. A card that is only folded away or
// left out leaves it on its lane's heading, and a search takes it to a match.
// Otherwise it is on what is now at its place, or the last.
func (m *Model) show() {
	ref := m.focus
	m.focus = ""
	if e, ok := m.at(); ok && ref == "" {
		ref = e.ref
	}
	for i, in := range m.listed() {
		if !slices.Equal(in, m.cols[i]) {
			m.cols[i], m.laid[i] = in, nil
		}
	}
	m.placed = false
	typing := m.box != nil // from a heading it goes to a match
	if ref != "" && !(typing && m.filter != "" && strings.HasSuffix(ref, "/")) && m.find(ref) {
		return
	}
	if _, there := m.card(ref); m.multi() && m.filter != "" {
		for _, col := range []int{m.col, 0, 1, 2} {
			if row := slices.IndexFunc(m.cols[col], func(e entry) bool { return !e.head }); row >= 0 {
				m.col, m.row = col, row
				return
			}
		}
	} else if project, _ := board.SplitRef(ref); m.multi() && there && m.find(board.Ref(project, "")) {
		return
	}
	m.clamp()
}

// find puts the cursor on ref, in the column it is in if that has it, and
// reports whether any has.
func (m *Model) find(ref string) bool {
	for _, col := range []int{m.col, 0, 1, 2} {
		if row := slices.IndexFunc(m.cols[col], func(e entry) bool { return e.ref == ref }); row >= 0 {
			m.col, m.row = col, row
			return true
		}
	}
	return false
}

// clamp keeps the cursor on a card, or at row 0 of an empty column.
func (m *Model) clamp() {
	m.row = max(min(m.row, len(m.cols[m.col])-1), 0)
}

// at is what the cursor is on, if the column has anything.
func (m *Model) at() (entry, bool) {
	if m.row < len(m.cols[m.col]) {
		return m.cols[m.col][m.row], true
	}
	return entry{}, false
}

// selected is the card the cursor is on, if it is on one.
func (m *Model) selected() (entry, bool) {
	if e, ok := m.at(); ok && !e.head {
		return e, true
	}
	return entry{}, false
}

// asking reports whether a question is up: a delete, or where to move a card.
func (m *Model) asking() bool { return m.confirm != "" || m.pick != nil || m.discard }

// key does what key msg does: move about the board, or work the box or the
// question if one is up. Any key clears the status first.
func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	m.status = ""
	switch {
	case m.box != nil:
		return m.boxKey(msg)
	case m.discard:
		m.discardKey(k)
		return nil
	case m.edit != nil:
		return m.editKey(msg)
	case m.confirm != "":
		return m.confirmKey(k)
	case m.pick != nil:
		return m.pickKey(k)
	}
	if m.reading != "" && m.pageKey(k) {
		return nil
	}
	g := m.pendingG
	m.pendingG = false
	switch k {
	case "h", "j", "k", "l", "g", "G":
		if m.Vim != nil && !m.Vim() {
			return nil // vim's moves: the arrows are left
		}
	}
	switch k {
	case "esc":
		if m.filter != "" {
			m.filter = ""
			m.show()
			return nil
		}
		return m.escUnused()
	case "j", "down":
		m.row = min(m.row+1, max(len(m.cols[m.col])-1, 0))
	case "k", "up":
		m.row = max(m.row-1, 0)
	case "h", "left":
		m.toColumn(m.col - 1)
	case "l", "right":
		m.toColumn(m.col + 1)
	case "g":
		if g {
			m.row = 0
		} else {
			m.pendingG = true
		}
	case "G":
		m.row = max(len(m.cols[m.col])-1, 0)
	case "a", "n":
		m.addCard()
	case "z":
		return m.fold(m.laneAt())
	case "D":
		if l := m.laneAt(); m.doneTooMany(l) {
			m.allDone[l.Project] = !m.allDone[l.Project]
			m.show()
		}
	case "v":
		if m.unfinished > 0 || m.archived {
			m.archived, m.busy = !m.archived, true // until it has been read: things change place
			return m.reread()
		}
	case "m":
		if c, ok := m.current(); ok {
			if to := m.targets(c.lane); len(to) > 0 {
				m.pick = &picker{ref: c.ref, to: to}
			} else {
				m.status = "This repo has no other project to move it to."
			}
		}
	case "e", "enter":
		if e, ok := m.at(); ok && e.head && k == "enter" && m.reading == "" {
			return m.fold(&m.lanes[e.lane])
		}
		if c, ok := m.current(); ok {
			if k == "enter" && m.reading == "" {
				m.openCard(c)
			} else {
				m.editCard(c)
			}
		}
	case "L", "shift+right":
		return m.move(1)
	case "H", "shift+left":
		return m.move(-1)
	case "t":
		if c, ok := m.current(); ok {
			// A card A added may read the same either way, so it is said.
			take, status := c.On != "A", "You're off "+m.say(c.ref)+"."
			if take {
				status = "You're on " + m.say(c.ref) + "."
			}
			return m.call(status, func() (string, error) {
				_, err := m.srv.Update(c.ref, nil, &take)
				return c.ref, err
			})
		}
	case "s":
		if c, ok := m.current(); ok {
			return m.send(c.ref)
		}
	case "/":
		m.box = textbox.New(textbox.Opts{SingleLine: true, Prompt: "/ "})
		m.box.SetValue(m.filter)
	case "d":
		if c, ok := m.current(); ok {
			m.confirm = c.ref
		}
	}
	return nil
}

// escUnused tells InOut of an esc with nothing to leave: no box, question or
// search, and no box coming with the keys kept for it. One that failed is let
// go, as an older InOut doesn't know the call.
func (m *Model) escUnused() tea.Cmd {
	if m.typing() || m.reading != "" || m.asking() || m.filter != "" || len(m.queue) > 0 {
		return nil
	}
	return func() tea.Msg {
		m.srv.EscUnused()
		return nil
	}
}

// cardID is the ref of the card under the cursor, or "".
func (m *Model) cardID() string {
	c, _ := m.selected()
	return c.ref
}

// closeBox takes the search box down.
func (m *Model) closeBox() { m.box = nil }

// boxKey sends a key to the search box: enter and esc are the board's, the
// rest edit the text, which the filter follows.
func (m *Model) boxKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.filter = ""
		m.show()
		m.closeBox()
	case "enter":
		m.closeBox()
	default:
		m.box.Update(msg)
		m.filter = strings.TrimSpace(m.box.Value())
		m.show()
	}
	return nil
}

// card is the card called ref as last read, whether or not it is shown.
func (m *Model) card(ref string) (board.Card, bool) {
	e, ok := m.entry(ref)
	return e.Card, ok
}

// doneTooMany reports whether l has more done cards than it shows unless
// asked.
func (m *Model) doneTooMany(l *lane) bool {
	return l != nil && m.multi() && m.filter == "" && !l.Folded && l.n[2] > doneShown(l)
}

// confirmKey answers the delete question: y deletes, and any other key
// cancels and does nothing else, so typing can't delete a card by accident.
func (m *Model) confirmKey(k string) tea.Cmd {
	id := m.confirm
	m.confirm = ""
	if k != "y" {
		return nil
	}
	return m.call("", func() (string, error) { return "", m.srv.Delete(id) })
}

// move moves the selected card one column over, if there is one.
func (m *Model) move(by int) tea.Cmd {
	c, ok := m.current()
	to := slices.Index(board.Columns, c.Column) + by
	if !ok || to < 0 || to >= len(board.Columns) {
		return nil
	}
	return m.change(c.ref, &board.Columns[to], nil)
}

// change updates card id with only what is given, then reads the board with
// the cursor on the card.
func (m *Model) change(id string, column *string, take *bool) tea.Cmd {
	return m.call("", func() (string, error) {
		_, err := m.srv.Update(id, column, take)
		return id, err
	})
}

// send sends card id to the main agent, and says whether it went or waits
// for the main agent to stop.
func (m *Model) send(id string) tea.Cmd {
	m.busy = true
	name := m.say(id)
	return func() tea.Msg {
		c, err := m.srv.Send(id)
		if errors.Is(err, errNoAnswer) {
			// The card may be typed after the board gave up waiting.
			err = errors.New("InOut didn't answer in time, so " + name + " may still be sent.")
		}
		status := "Sent " + name + " to the main agent."
		switch {
		case c.Waiting && c.Cleared:
			status = "The main agent has just been cleared. It gets " + name + " in a moment."
		case c.Waiting:
			status = "The main agent is working. It gets " + name + " when it stops."
		}
		return doneMsg{err, status, id, c.Waiting}
	}
}

// boardColumn is the name of column i.
func boardColumn(i int) string { return board.Columns[i] }

// toColumn moves the cursor to column i, if there is one, keeping its row
// when the column has it and going to the last card when not. With lanes it
// stays in its lane, going to the heading when that has no card in the column.
func (m *Model) toColumn(i int) {
	if i < 0 || i >= len(m.cols) {
		return
	}
	e, ok := m.at()
	if ok && m.multi() {
		head, _ := m.inLane(m.col, e.lane)
		under := max(m.row-head, 1)
		m.col = i
		to, cards := m.inLane(i, e.lane)
		m.row = to + min(under, cards)
		return
	}
	m.col = i
	m.clamp()
}

func (m *Model) colour(name string) color.Color {
	if c := m.colours[name]; c != "" {
		return lipgloss.Color(c)
	}
	return lipgloss.NoColor{}
}
