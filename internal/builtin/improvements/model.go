package improvements

import (
	"errors"
	"fmt"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// pollEvery is how often the run is read again while the tab shows.
const pollEvery = 3 * time.Second

// Window is how the tab reaches InOut.
type Window interface {
	// Goto takes the user to tab, which closes the float.
	Goto(tab string) error
	// Open says whether tab still exists.
	Open(tab string) (bool, error)
	// EscUnused tells InOut that esc had nothing to close here, so the
	// float can.
	EscUnused() error
}

// Colours are the theme's colours by name, as #rrggbb; one missing is drawn
// in the terminal's own colour.
type Colours map[string]string

// ColoursFrom reads the colours InOut gives a plugin's tab.
func ColoursFrom(getenv func(string) string) Colours {
	c := Colours{}
	for _, name := range []string{"text", "muted", "border", "selected", "done", "red"} {
		if v := getenv("INOUT_COLOUR_" + strings.ToUpper(name)); v != "" {
			c[name] = v
		}
	}
	return c
}

// Messages the model's commands give back.
type (
	readMsg struct {
		r    Review
		now  keep // what the tab showed as the read went out
		open bool // the session's tab is there
		runs *Runs
		err  error
	}
	tickMsg struct{}
	// appliedMsg answers an apply of the changes in sent.
	appliedMsg struct {
		a    Applied
		sent []change
		err  error
	}
	// turnedOnMsg is how turning the weekly run on went.
	turnedOnMsg struct {
		day string
		err error
	}
	// wentMsg is how a call to the window went: what says what failed.
	wentMsg struct {
		what string
		err  error
	}
)

// Failed is for tabprog.WithHints, which sends the hints again after a call
// to InOut that did.
func (m wentMsg) Failed() bool { return m.err != nil }

// Model is the Weekly suggestions tab.
type Model struct {
	// Vim says whether vim keys are on, as the settings have it now; nil is on.
	Vim func() bool
	// Clock is the clock setting as it is now; nil leaves the clock alone.
	Clock func() string
	// Weekly is the weekly run's switch; without one the tab doesn't mention it.
	Weekly  Weekly
	dir     string // the folder of runs
	im      Improve
	win     Window
	colours Colours
	tick    func(time.Duration) tea.Cmd
	w, h    int

	review Review
	list   []change // the changes of review.Diff
	open   bool     // the session's tab is there
	loaded bool     // a read has answered
	failed string   // why the last read failed, "" once one works

	cur, top int
	marks    map[string]string // the verdicts picked and not applied yet, by change key
	skipped  map[string]string // why the last apply left a change out, by change key
	status   string            // shown until the next key
	confirm  bool              // the question before applying is up
	unasked  bool              // a read took the question down, and no key has come since
	busy     bool              // an apply is out
	runs     *Runs             // the weekly run's settings, nil until they are read
	askOn    bool              // the question before turning the weekly run on is up

	shown   bool // the tab is in sight
	reading bool // a read is out
	again   bool // read once more when it answers

	doc      *doc      // the diff as laid out, nil when it has changed
	followed followKey // where follow last scrolled for
}

// New is the tab on the runs in dir. tick gives a tickMsg after a while.
func New(dir string, im Improve, win Window, c Colours, tick func(time.Duration) tea.Cmd) *Model {
	return &Model{dir: dir, im: im, win: win, colours: c, tick: tick, shown: true, marks: map[string]string{}, skipped: map[string]string{}}
}

// after is the tick a real program uses.
func after(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *Model) Init() tea.Cmd { return tea.Batch(m.read(), m.tick(pollEvery)) }

// read reads the run again. One read is out at a time.
func (m *Model) read() tea.Cmd {
	if m.reading {
		m.again = true
		return nil
	}
	m.reading = true
	dir, im, win, weekly := m.dir, m.im, m.win, m.Weekly
	var now keep
	if m.review.Run != nil {
		now = keep{m.review.Run.ID, len(m.marks) > 0 || len(m.skipped) > 0}
	}
	return func() tea.Msg {
		r, err := readReview(dir, im, now)
		msg := readMsg{r: r, now: now, err: err}
		if tab := r.session(); tab != "" {
			open, err := win.Open(tab)
			msg.open = open || err != nil // going there will say
		}
		if weekly != nil {
			runs := weekly.Runs()
			msg.runs = &runs
		}
		return msg
	}
}

// session is the tab of the session to ask, "" when there is none.
func (r Review) session() string {
	switch {
	case r.Run != nil:
		return r.Run.Session.Tab
	case r.Newer != nil:
		return r.Newer.Session.Tab
	}
	return ""
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.Clock != nil {
		timetext.Use(m.Clock())
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.doc = nil
	case tabprog.Theme:
		m.colours, m.doc = ColoursFrom(msg.Getenv), nil
	case tickMsg:
		if m.shown {
			return m, tea.Batch(m.read(), m.tick(pollEvery))
		}
		return m, m.tick(pollEvery)
	case tea.FocusMsg:
		m.shown = true
		return m, m.read()
	case tea.BlurMsg:
		m.shown = false
		m.focus() // best effort: nobody is looking, and s says when it fails
	case readMsg:
		m.reading = false
		m.takeRuns(msg.runs)
		switch {
		case m.busy:
			// Its verdicts may be half of an apply's. One goes out when
			// that's answered.
		case len(m.marks) > 0 && !msg.now.stay:
			m.again = true // marked since it went out, so it may be of another run
		default:
			m.take(msg)
		}
		if m.again {
			m.again = false
			return m, m.read()
		}
	case appliedMsg:
		m.answered(msg)
		return m, m.read()
	case turnedOnMsg:
		m.turnedOn(msg)
		return m, m.read()
	case wentMsg:
		if msg.err != nil {
			m.status = msg.what + ": " + clean(msg.err.Error())
		}
	case tea.KeyPressMsg:
		return m, m.key(msg.String())
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.scroll(-wheelstep.Lines())
		case tea.MouseWheelDown:
			m.scroll(wheelstep.Lines())
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft && !m.confirm && !m.askOn {
			m.click(msg.Y)
		}
	}
	return m, nil
}

// take shows what a read gave. The cursor and the marks stay with their
// changes; a mark whose change has gone, or has been settled, goes.
func (m *Model) take(msg readMsg) {
	if msg.err != nil {
		m.failed = clean(msg.err.Error())
		return
	}
	at := ""
	if m.cur < len(m.list) {
		at = m.list[m.cur].key
	}
	old := m.review
	was := map[string]string{} // the verdicts before
	for _, c := range m.list {
		was[c.key] = c.hunk.Verdict
	}
	m.review, m.open, m.loaded, m.failed = msg.r, msg.open, true, ""
	m.list, m.doc = changes(m.review.Diff), nil
	if old.Run == nil || m.review.Run == nil || old.Run.ID != m.review.Run.ID {
		switch {
		case old.Run != nil && len(m.marks) > 0:
			m.say(old.Run.ID + " is no longer there to review, so your marks are off.")
		case old.Run != nil && m.review.Run != nil:
			m.say("This is now " + m.review.Run.ID + ", the newest run.")
		}
		m.marks, m.skipped = map[string]string{}, map[string]string{}
		m.unasked = m.unasked || m.confirm
		m.cur, m.top, m.confirm = 0, 0, false
		return
	}
	marks := map[string]string{}
	gone, decided := len(m.marks), 0 // marks whose change isn't there, or can't have them any more
	here := at == ""                 // the cursor's change is still there
	for i, c := range m.list {
		if c.key == at {
			m.cur, here = i, true
		}
		if v := m.marks[c.key]; v != "" {
			gone--
			if now := c.hunk.Verdict; c.cant(v) == "" && (now == "" || now == was[c.key]) {
				marks[c.key] = v
			} else {
				decided++
			}
		}
	}
	if m.confirm && (old.Diff.Head != m.review.Diff.Head || len(marks) != len(m.marks)) {
		m.confirm, m.unasked = false, true
		if old.Diff.Head != m.review.Diff.Head {
			m.say("The session has changed the diff. Check it and press enter again.")
		}
	}
	switch {
	case gone == 1:
		m.say("1 mark is off: its change was rewritten or dropped.")
	case gone > 1:
		m.say(fmt.Sprintf("%d marks are off: their changes were rewritten or dropped.", gone))
	}
	switch {
	case decided == 1:
		m.say("1 mark is off: its change has been decided already.")
	case decided > 1:
		m.say(fmt.Sprintf("%d marks are off: their changes have been decided already.", decided))
	}
	if !here && m.marks[at] == "" {
		m.say("The change you were on has been rewritten or dropped.")
	}
	m.marks = marks
	m.cur = max(min(m.cur, len(m.list)-1), 0)
}

// say adds s to what's shown until the next key.
func (m *Model) say(s string) { m.status = strings.TrimSpace(m.status + " " + s) }

// cant is why c can't be given verdict v ("" for any), "" when it can.
func (c change) cant(v string) string {
	switch {
	case c.file.Blocked != "":
		return "This can't be applied: " + clean(c.file.Blocked)
	case c.hunk.Verdict == accepted:
		return "Already accepted, and in your files."
	case v != "" && c.hunk.Verdict == v:
		return "Already " + v + "."
	}
	return ""
}

// left says c still needs a verdict: it can have one, and has none and no
// mark.
func (m *Model) left(c change) bool {
	return c.file.Blocked == "" && c.hunk.Verdict == "" && m.marks[c.key] == ""
}

func (m *Model) key(k string) tea.Cmd {
	unasked := m.unasked
	m.unasked = false
	if unasked && (k == "y" || k == "n" || k == "esc") {
		return nil // an answer to a question that has just gone: leave why on the screen
	}
	m.status = ""
	if m.confirm {
		m.confirm = false
		if k == "y" {
			return m.apply()
		}
		return nil
	}
	if m.askOn {
		m.askOn = false
		if k == "y" {
			return m.turnOn()
		}
		return nil
	}
	if m.Vim != nil && !m.Vim() {
		switch k {
		case "j", "k", "J", "K":
			return nil // vim's moves: the arrows are left
		}
	}
	switch k {
	case "esc":
		win := m.win
		return func() tea.Msg { return wentMsg{"Couldn't close", win.EscUnused()} }
	case "j", "down":
		m.moveTo(m.cur + 1)
	case "k", "up":
		m.moveTo(m.cur - 1)
	case "J", "shift+down":
		m.moveFile(1)
	case "K", "shift+up":
		m.moveFile(-1)
	case "pgdown":
		m.scroll(m.bodyRows() / 2)
	case "pgup":
		m.scroll(-m.bodyRows() / 2)
	case "s":
		return m.ask()
	case "M":
		m.askOn = m.canTurnOn() && !m.busy
	case "a", "r", "A", "R", "E", "enter":
		if m.busy || len(m.list) == 0 {
			return nil
		}
		m.markKey(k)
	}
	return nil
}

func (m *Model) markKey(k string) {
	switch k {
	case "a":
		m.mark(accepted)
	case "r":
		m.mark(rejected)
	case "A":
		m.markFile(accepted)
	case "R":
		m.markFile(rejected)
	case "E":
		m.markAll()
	case "enter":
		if len(m.marks) == 0 {
			m.status = "Nothing marked yet."
			return
		}
		m.confirm = true
	}
}

// moveTo puts the cursor on change i, if there is one.
func (m *Model) moveTo(i int) {
	if i >= 0 && i < len(m.list) {
		m.cur = i
	}
}

// moveFile moves to the first change of the next file (by is 1) or the one
// before (-1). Inside a file, going back goes to its first change.
func (m *Model) moveFile(by int) {
	if len(m.list) == 0 {
		return
	}
	first := m.cur
	for first > 0 && m.list[first-1].file == m.list[m.cur].file {
		first--
	}
	if by < 0 {
		if first == m.cur && first > 0 {
			first--
			for first > 0 && m.list[first-1].file == m.list[first].file {
				first--
			}
		}
		m.cur = first
		return
	}
	for i := m.cur; i < len(m.list); i++ {
		if m.list[i].file != m.list[m.cur].file {
			m.cur = i
			return
		}
	}
}

// mark marks the change under the cursor v and goes to the next, or takes
// the mark off when that is v already.
func (m *Model) mark(v string) {
	c := m.list[m.cur]
	if why := c.cant(v); why != "" {
		m.status = why
		return
	}
	m.doc = nil
	if m.marks[c.key] == v {
		delete(m.marks, c.key)
		m.status = "Mark taken off."
		return
	}
	m.marks[c.key] = v
	m.moveTo(m.cur + 1)
}

// markFile marks what's left of the file under the cursor v. Accepting leaves
// out what is on lines where the user rejected a change before.
func (m *Model) markFile(v string) {
	n, before := 0, 0
	for _, c := range m.list {
		switch {
		case c.file != m.list[m.cur].file || !m.left(c):
		case v == accepted && c.hunk.RejectedBefore:
			before++
		default:
			m.marks[c.key] = v
			n++
		}
	}
	m.doc = nil
	m.sayBefore(before)
	if n+before == 0 {
		m.status = "Nothing left to mark in this file."
	}
}

// sayBefore says n changes were left out for a change rejected before.
func (m *Model) sayBefore(n int) {
	switch {
	case n == 1:
		m.say("1 change is to lines where you rejected one before, so it's left for you to mark.")
	case n > 1:
		m.say(fmt.Sprintf("%d changes are to lines where you rejected one before, so they're left for you to mark.", n))
	}
}

// markAll marks everything left to accept, but for the files that need a
// closer look, content that can't be shown, and lines where the user rejected
// a change before: they are marked one by one.
func (m *Model) markAll() {
	n, look, unseen, before := 0, 0, 0, 0
	for _, c := range m.list {
		switch {
		case !m.left(c):
		case c.file.CloserLook:
			look++
		case c.hunk.unseen():
			unseen++
		case c.hunk.RejectedBefore:
			before++
		default:
			m.marks[c.key] = accepted
			n++
		}
	}
	m.doc = nil
	switch {
	case look == 1:
		m.say("1 change that can run something on this machine is left for you to look at.")
	case look > 1:
		m.say(fmt.Sprintf("%d changes that can run something on this machine are left for you to look at.", look))
	}
	switch {
	case unseen == 1:
		m.say("1 change can't be shown here, so it's left for you to mark.")
	case unseen > 1:
		m.say(fmt.Sprintf("%d changes can't be shown here, so they're left for you to mark.", unseen))
	}
	m.sayBefore(before)
	if n+look+unseen+before == 0 {
		m.say("Nothing left to mark.")
	}
}

// apply sends every mark in one call.
func (m *Model) apply() tea.Cmd {
	ch := Choice{Head: m.review.Diff.Head}
	var sent []change
	for _, c := range m.list {
		switch m.marks[c.key] {
		case accepted:
			ch.Accept = append(ch.Accept, c.ref())
		case rejected:
			ch.Reject = append(ch.Reject, c.ref())
		default:
			continue
		}
		sent = append(sent, c)
	}
	if len(sent) == 0 {
		return nil
	}
	m.busy, m.skipped, m.doc = true, map[string]string{}, nil
	im, id := m.im, m.review.Run.ID
	return func() tea.Msg {
		a, err := im.Apply(id, ch)
		return appliedMsg{a, sent, err}
	}
}

func (m *Model) answered(msg appliedMsg) {
	m.busy, m.doc = false, nil
	if errors.Is(msg.err, errMoved) {
		m.status = "The session has changed the diff, so nothing was written. Check it and press enter again."
		return
	}
	if msg.err != nil {
		m.status = "The apply didn't finish: " + clean(msg.err.Error())
		return
	}
	why := map[Ref]string{}
	for _, s := range msg.a.Skipped {
		why[Ref{s.Path, s.Hunk}] = clean(s.Reason)
	}
	left := false
	for _, c := range m.list {
		left = left || m.left(c)
	}
	for _, c := range msg.sent {
		delete(m.marks, c.key)
		if w, ok := why[c.ref()]; ok {
			m.skipped[c.key], left = w, true
		}
	}
	// To the first that couldn't be applied, so its reason is in view.
	for i, c := range m.list {
		if m.skipped[c.key] != "" {
			m.cur = i
			break
		}
	}
	var did []string
	if n := len(msg.a.Accepted); n > 0 {
		did = append(did, "wrote "+count(n, "change")+" to your files")
	}
	if n := len(msg.a.Rejected); n > 0 {
		did = append(did, fmt.Sprintf("rejected %d", n))
	}
	if len(did) > 0 {
		s := strings.Join(did, ", ") + "."
		m.status = strings.ToUpper(s[:1]) + s[1:]
	}
	if n := len(msg.a.Skipped); n > 0 {
		m.status = strings.TrimSpace(fmt.Sprintf("%s %d couldn't be applied, and says why.", m.status, n))
	}
	// Said and not asked: the y that applied, pressed twice, would answer it.
	if !left && m.canTurnOn() {
		m.say(m.runs.Day + " runs are still off: M turns them on.")
	}
}

// focus writes which change the cursor is on, for the session to read.
func (m *Model) focus() error {
	if m.review.Run == nil || len(m.list) == 0 {
		return nil
	}
	c := m.list[m.cur]
	return writeFocus(m.dir, m.review.Run.ID, Focus{c.file.Path, c.hunk.Hunk, c.hunk.Header})
}

// ask goes to the session, once it can tell which change is meant.
func (m *Model) ask() tea.Cmd {
	tab := m.review.session()
	if tab == "" || !m.open {
		return nil
	}
	if err := m.focus(); err != nil {
		m.status = "Couldn't tell the session which change you're on: " + clean(err.Error())
		return nil
	}
	win := m.win
	return func() tea.Msg { return wentMsg{"Couldn't go to the session", win.Goto(tab)} }
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func (m *Model) colour(name string) color.Color {
	if c := m.colours[name]; c != "" {
		return lipgloss.Color(c)
	}
	return lipgloss.NoColor{}
}
