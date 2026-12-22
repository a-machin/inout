// Package boardview is `inout board`: the program in a repo's board tab,
// where A reads the cards of the repo's projects in three columns (todo, in
// progress, done), with a lane for each project, and moves about them.
package boardview

import (
	"errors"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/board"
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
	Update(ref string, column, title, notes *string, take *bool) (board.Card, error)
	Move(ref, project, column string) (board.Card, error)
	Delete(ref string) error
	Send(ref string) (board.Sent, error)
	Fold(project string, folded bool) error
	// EscUnused tells InOut that A pressed esc with nothing in the view to
	// leave, so a float showing it can close.
	EscUnused() error
}

// Colours are the theme's colours by name (text, muted, border, selected,
// working, done), as #rrggbb; one missing is drawn in the terminal's own
// colour.
type Colours map[string]string

// ColoursFrom reads the colours InOut gives a board tab, as it gives a
// plugin panel: INOUT_COLOUR_<NAME>.
func ColoursFrom(getenv func(string) string) Colours {
	c := Colours{}
	for _, name := range []string{"text", "muted", "border", "selected", "working", "done"} {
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
	Vim     func() bool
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

	box     *textbox.Box // the box at the bottom, while one is up
	boxKind boxKind      // what the box is for
	boxID   string       // the ref of the card the edit box is for
	boxText string       // what the edit box opened with
	boxCard board.Card   // the card as it was then, but for what A has been told changed
	boxCol  int          // the column the add box adds to
	boxLane string       // and the project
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
	followed       cursorKey // where follow last took the cursor, so it only follows it when it moves
}

// boxKind is what the text box at the bottom is for.
type boxKind int

const (
	boxAdd boxKind = iota + 1
	boxEdit
	boxSearch
)

// New is the view of the board srv reaches, drawn in colours; now says what
// time it is, for the ages on the cards.
func New(srv Server, colours Colours, now func() time.Time) *Model {
	return &Model{srv: srv, colours: colours, now: now, w: 80, h: 24, drag: -1, allDone: map[string]bool{}}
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
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case readMsg:
		// While a call is out its own read is the one to show: an older one
		// would use up focus. One asked for before that and answered after it
		// would take the new card away again.
		if !m.busy && msg.n >= m.shown {
			m.took(msg)
			m.follow()
		}
		return m, tea.Tick(pollEvery, func(time.Time) tea.Msg { return tickMsg{} })
	case tickMsg:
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
	case tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg:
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

// typed does what a key or a paste does. While a call is out it is dropped,
// as the cursor may be on another card once the board is read again, but for
// a key that opens a box on no card, and all that comes after that: those are
// kept for runQueue. Once a key has been dropped A may be typing for a box
// that isn't there, so the keys after it are too, until none has been typed
// for lateKeys. A box that is up still takes them. An esc with nothing to
// leave is InOut's whatever is out, as it's only of use at once.
func (m *Model) typed(msg tea.Msg) tea.Cmd {
	key, isKey := msg.(tea.KeyPressMsg)
	late := !m.dropped.IsZero() && m.now().Sub(m.dropped) < lateKeys
	switch {
	case isKey && key.String() == "ctrl+c":
		return m.interrupt()
	case m.busy && len(m.queue) < queueMost && (len(m.queue) > 0 || !late && opensBox(msg)):
		m.queue = append(m.queue, msg)
	case m.busy, late && m.box == nil:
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

// interrupt is ctrl+c: it puts away the box, the question or what was typed
// for a box still to come, and quits only with none of them. A box whose text
// is on its way to the server stays.
func (m *Model) interrupt() tea.Cmd {
	switch {
	case m.box != nil:
		if !m.busy {
			if m.boxKind == boxSearch {
				m.filter = ""
				m.show()
			}
			m.closeBox()
		}
	case m.asking():
		m.confirm, m.pick = "", nil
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
	m.paste(msg)
	return nil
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
	for len(m.queue) > 0 {
		msg := m.queue[0]
		if m.box == nil && !opensBox(msg) {
			m.dropQueue()
			return nil
		}
		m.queue = m.queue[1:]
		cmd := m.act(msg)
		m.follow()
		if cmd != nil {
			later := m.queue
			m.queue = nil
			for _, msg := range later {
				m.typed(msg)
			}
			return cmd
		}
	}
	return nil
}

// paste puts what was pasted in the box, if one is up.
func (m *Model) paste(msg tea.Msg) {
	if m.box == nil {
		return
	}
	m.status = ""
	m.box.Update(msg)
	if m.boxKind == boxSearch {
		m.filter = strings.TrimSpace(m.box.Value())
		m.show()
	}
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
	moved := msg.board.From != m.from
	if moved {
		m.touched = time.Time{} // it has just been opened, so the lanes may change places
	}
	m.from = msg.board.From
	m.unfinished, m.archivedIn = msg.board.Unfinished, msg.board.Archived
	m.setLanes(msg.board.Lanes)
	// What was said of a card that waits goes once it no longer does.
	if c, _ := m.card(m.waiting); m.waiting != "" && !c.Waiting {
		if m.status == m.waitingSays {
			m.status = ""
		}
		m.waiting, m.waitingSays = "", ""
	}
	m.show()
	if moved {
		m.goToLane(m.from)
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
	typing := m.box != nil && m.boxKind == boxSearch // from a heading it goes to a match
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
func (m *Model) asking() bool { return m.confirm != "" || m.pick != nil }

// key does what key msg does: move about the board, or work the box or the
// question if one is up. Any key clears the status first.
func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	m.status = ""
	switch {
	case m.box != nil:
		return m.boxKey(msg)
	case m.confirm != "":
		return m.confirmKey(k)
	case m.pick != nil:
		return m.pickKey(k)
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
		m.boxCol, m.boxLane = m.col, ""
		if l := m.laneAt(); l != nil {
			m.boxLane = l.Project
		}
		m.open(boxAdd, "")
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
		if c, ok := m.selected(); ok {
			if to := m.targets(c.lane); len(to) > 0 {
				m.pick = &picker{ref: c.ref, to: to}
			} else {
				m.status = "This repo has no other project to move it to."
			}
		}
	case "e", "enter":
		if e, ok := m.at(); ok && e.head && k == "enter" {
			return m.fold(&m.lanes[e.lane])
		}
		if c, ok := m.selected(); ok {
			m.open(boxEdit, c.Title)
			if c.Notes != "" {
				m.box.SetValue(c.Title + "\n" + c.Notes)
			}
			m.boxID, m.boxCard, m.boxText = c.ref, c.Card, m.box.Value()
		}
	case "L", "shift+right":
		return m.move(1)
	case "H", "shift+left":
		return m.move(-1)
	case "t":
		if c, ok := m.selected(); ok {
			// A card A added may read the same either way, so it is said.
			take, status := c.On != "A", "You're off "+m.say(c.ref)+"."
			if take {
				status = "You're on " + m.say(c.ref) + "."
			}
			return m.call(status, func() (string, error) {
				_, err := m.srv.Update(c.ref, nil, nil, nil, &take)
				return c.ref, err
			})
		}
	case "s":
		if c, ok := m.selected(); ok {
			return m.send(c.ref)
		}
	case "/":
		m.open(boxSearch, m.filter)
	case "d":
		if c, ok := m.selected(); ok {
			m.confirm = c.ref
		}
	}
	return nil
}

// escUnused tells InOut of an esc with nothing to leave: no box, question or
// search, and no box coming with the keys kept for it. One that failed is let
// go, as an older InOut doesn't know the call.
func (m *Model) escUnused() tea.Cmd {
	if m.box != nil || m.asking() || m.filter != "" || len(m.queue) > 0 {
		return nil
	}
	return func() tea.Msg {
		m.srv.EscUnused()
		return nil
	}
}

// open puts up the box for kind, holding text.
func (m *Model) open(kind boxKind, text string) {
	switch kind {
	case boxSearch:
		m.box = textbox.New(textbox.Opts{SingleLine: true, Prompt: "/ "})
	case boxEdit:
		m.box = textbox.New(textbox.Opts{Prompt: "edit " + m.say(m.cardID()) + " › "})
	default:
		prompt := "new card › "
		if l := m.laneAt(); m.multi() && l != nil {
			prompt = "new " + board.Columns[m.boxCol] + " card in " + ansi.Truncate(laneName(l), 40, "…") + " › "
		}
		m.box = textbox.New(textbox.Opts{Prompt: prompt})
	}
	m.boxKind = kind
	if text != "" {
		m.box.SetValue(text)
	}
}

// cardID is the ref of the card under the cursor, or "".
func (m *Model) cardID() string {
	c, _ := m.selected()
	return c.ref
}

// closeBox takes the box down.
func (m *Model) closeBox() {
	m.box, m.boxKind = nil, 0
}

// boxKey sends a key to the box: enter and esc are the board's, the rest
// edit the text. In the search box the filter follows the text.
func (m *Model) boxKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		if m.boxKind == boxSearch {
			m.filter = ""
			m.show()
		}
		m.closeBox()
	case "enter":
		return m.submit()
	default:
		m.box.Update(msg)
		if m.boxKind == boxSearch {
			m.filter = strings.TrimSpace(m.box.Value())
			m.show()
		}
	}
	return nil
}

// submit does what enter does in the box. A card with no title, or one
// that has gone from the board, leaves the box up with what was typed.
func (m *Model) submit() tea.Cmd {
	if m.boxKind == boxSearch {
		m.closeBox()
		return nil
	}
	title, notes := boxParts(m.box.Value())
	if title == "" {
		m.status = "A card needs a title."
		return nil
	}
	// The board would cut what's over, so it's refused while A still has it.
	switch {
	case utf8.RuneCountInString(strings.Join(strings.Fields(title), " ")) > board.MaxTitle:
		m.status = "Not saved: a title holds " + strconv.Itoa(board.MaxTitle) + " characters."
		return nil
	case utf8.RuneCountInString(notes) > board.MaxNotes:
		m.status = "Not saved: notes hold " + strconv.Itoa(board.MaxNotes) + " characters."
		return nil
	}
	if m.boxKind == boxAdd {
		col, project, filter := board.Columns[m.boxCol], m.boxLane, m.filter
		m.busy = true
		multi := m.multi()
		return func() tea.Msg {
			c, err := m.srv.Add(project, title, notes, col)
			status, ref, name := "", refOf(project, c.ID), c.ID
			if multi {
				name = ref
			}
			if !board.Matches(c, filter) {
				status = "Added " + name + ", hidden by the search."
			}
			return doneMsg{err: err, status: status, id: ref}
		}
	}
	// Only what A changed is sent, so what others changed meanwhile stays.
	oldTitle, oldNotes := boxParts(m.boxText)
	if title == oldTitle && notes == oldNotes {
		m.closeBox()
		return nil
	}
	now, found := m.card(m.boxID)
	if !found {
		m.status = m.say(m.boxID) + " was deleted, so the edit wasn't saved."
		return nil
	}
	var t, n *string
	clash := false
	if title != oldTitle && title != now.Title {
		t = &title
		clash = now.Title != m.boxCard.Title
		m.boxCard.Title = now.Title
	}
	if notes != oldNotes && notes != now.Notes {
		n = &notes
		clash = clash || now.Notes != m.boxCard.Notes
		m.boxCard.Notes = now.Notes
	}
	switch {
	case clash:
		m.status = m.say(m.boxID) + " changed while you were editing. Enter again saves yours."
		return nil
	case t == nil && n == nil: // someone else made the same change
		m.closeBox()
		return nil
	}
	return m.change(m.boxID, nil, t, n, nil)
}

// boxParts is the title and the notes in text, what is in the add or edit
// box: its first line and the rest.
func boxParts(text string) (title, notes string) {
	first, rest, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(first), strings.TrimSpace(rest)
}

// card is the card called ref as last read, whether or not it is shown.
func (m *Model) card(ref string) (board.Card, bool) {
	for i := range m.lanes {
		for _, col := range m.lanes[i].cards {
			for _, e := range col {
				if e.ref == ref {
					return e.Card, true
				}
			}
		}
	}
	return board.Card{}, false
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
	c, ok := m.selected()
	if !ok || m.col+by < 0 || m.col+by >= len(board.Columns) {
		return nil
	}
	col := board.Columns[m.col+by]
	return m.change(c.ref, &col, nil, nil, nil)
}

// change updates card id with only what is given, then reads the board with
// the cursor on the card.
func (m *Model) change(id string, column, title, notes *string, take *bool) tea.Cmd {
	return m.call("", func() (string, error) {
		_, err := m.srv.Update(id, column, title, notes, take)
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
