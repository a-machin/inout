// Package forumview is `inout forum <project id>`: the program in a
// project's forum tab, where A follows what the project's sessions tell each
// other. The posts are a list to scan, a line or two each: what's new since A
// last looked, then the rest by day, with replies under what they answer
// (list.go). One opens on a page to be read (open.go). A box at the bottom is
// where A writes a post, or a reply to the one that's open.
package forumview

import (
	"image/color"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/reader"
	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/textbox"
	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

const (
	// pollEvery is how often the forum is read for new posts.
	pollEvery = time.Second
	// slipWait is how soon after a letter that moves another has to come for
	// both to be typing: "k" then "eep".
	slipWait = 400 * time.Millisecond
)

// kinds are the kinds a post can be, in the order tab steps through them:
// a note first, as enter posts a note unless A picks another.
var kinds = []string{"note", "decision", "contract", "status", "question", "challenge"}

// Server is how the view reaches the forum: Read gives the posts after
// since ("" for all, oldest first) and where new ones start, Post adds one from
// A, answering replyTo unless it's "", and gives what the server said: the
// post's id, and anything to know about it.
type Server interface {
	Read(since string) (work.ForumView, error)
	Post(kind, text string, affects []string, replyTo string) (string, error)
	// OpenSpace opens a plugin's space (a popover) and tells it arg.
	OpenSpace(plugin, space, arg string) error
	// ProjectPath is the project's folder, where pasted images are kept.
	ProjectPath() (string, error)
	// EscUnused tells InOut that A pressed esc with nothing in the view to
	// leave, so a float showing it can close.
	EscUnused() error
}

// The decisions plugin's overlay space (its inout-plugin.toml [[spaces]] id).
const decisionsPlugin, decisionsSpace = "decisions", "decisions.overlay"

// Colours are the theme's colours by name, as #rrggbb; one missing is drawn in
// the terminal's own colour.
type Colours map[string]string

// ColoursFrom reads the colours InOut gives a forum tab, as it gives a
// plugin panel: INOUT_COLOUR_<NAME>.
func ColoursFrom(getenv func(string) string) Colours {
	c := Colours{}
	for _, name := range []string{"text", "muted", "accent", "border", "selected", "hover", "hover_row", "raised", "needs_you"} {
		if v := getenv("INOUT_COLOUR_" + strings.ToUpper(name)); v != "" {
			c[name] = v
		}
	}
	return c
}

// draft is a post being written, but for its text, which is in the box.
type draft struct{ kind, text, replyTo string }

// Messages the view's commands give back.
type (
	readMsg struct {
		work.ForumView
		err error
	}
	// reloadMsg is a read A's own post asked for. Unlike readMsg it doesn't
	// schedule the next tick: the poll loop is already running.
	reloadMsg readMsg
	postedMsg struct {
		draft
		said string // what the server said: its id, then anything to know
		err  error
	}
	tickMsg struct{}
	pathMsg struct{ dir string } // the project folder; "" if it can't be found
)

// Failed is for tabprog.WithHints, which sends the hints again after a call
// that did.
func (m readMsg) Failed() bool   { return m.err != nil }
func (m reloadMsg) Failed() bool { return m.err != nil }
func (m postedMsg) Failed() bool { return m.err != nil }

// Model is the forum tab's view.
type Model struct {
	srv     Server
	colours Colours
	w, h    int
	now     func() time.Time
	// Vim says whether vim keys are on, as the settings have it now; nil is on.
	Vim func() bool
	// Clock is the clock setting as it is now; nil leaves the clock alone.
	Clock func() string

	posts   []work.Post // for reading: the notes of who was woken are left out
	heads   []string    // their headlines, as far as they've been asked for
	at      map[string]int
	newest  string     // the newest post read, left out or not
	newFrom string     // the first post that is new to A
	fixes   work.Fixes // the corrections among them, as of fixesOf posts
	fixesOf int
	also    map[string][]int     // which show in the row of a post, by its id
	told    map[string]work.Told // who has been told of each, by its id
	loaded  bool                 // the first read has answered
	status  string               // why the forum can't be read or a post didn't go

	list     *list
	folds    int             // goes up when a conversation is folded or unfolded
	unfolded map[string]bool // by the id of its first post
	read     map[string]bool // the posts opened since the view started
	cursor   string          // the row the cursor is on (see row.id)
	goTo     string          // a post to put the cursor on once it's been read
	top      int             // the first line of the list that shows

	open  string // the post that is open, "" for the list
	pager *reader.View
	links []link // what the facts of the open post go to

	hover, pressed spot
	slip           slip

	st, stSelected, stHover styles

	writing bool
	begun   bool // there was something in the box at the last read
	box     *textbox.Box
	kind    int     // index in kinds
	replyTo string  // the post the box answers
	failed  []draft // posts that didn't go, waiting for the box to be empty
	sending int     // posts on their way, which come back if they don't go

	resuming *place // where an older build left off, until the first read
}

// slip is a letter that moved, and where from: when another letter follows at
// once it was the start of a word.
type slip struct {
	letter       string
	at           time.Time
	cursor, open string
	top          int
}

// New is the view of the forum srv reaches, drawn in colours.
func New(srv Server, colours Colours) *Model {
	m := &Model{srv: srv, w: 80, h: 24, at: map[string]int{}, now: time.Now,
		unfolded: map[string]bool{}, read: map[string]bool{}, pager: reader.New(colours), box: textbox.New(textbox.Opts{})}
	m.setColours(colours)
	m.setKind(0)
	return m
}

// setColours has everything drawn in colours from now on. The list keeps its
// rows as drawn, so it's laid out again.
func (m *Model) setColours(colours Colours) {
	m.colours, m.list = colours, nil
	m.st, m.stSelected, m.stHover = m.stylesOn(""), m.stylesOn("selected"), m.stylesOn("hover_row")
	m.pager.SetColours(colours)
}

func (m *Model) vim() bool { return m.Vim == nil || m.Vim() }

// setKind picks the kind the next post is, which the box's prompt shows, with
// who a reply is for.
func (m *Model) setKind(i int) {
	m.kind = (i + len(kinds)) % len(kinds)
	name := kinds[m.kind]
	if at, ok := m.at[m.replyTo]; ok {
		if m.kind == 0 {
			name = "reply"
		}
		if to := answerTo(m.posts[at]); len(to) > 0 {
			name += " → " + clean(strings.Join(to, ", "))
		}
	}
	m.box.SetPrompt(name + " › ")
}

// answerTo is who a reply to p is for: whoever wrote it, or who it was for when
// that was A. The main agent answers for one with no key, or from another
// project.
func answerTo(p work.Post) []string {
	switch {
	case own(p.From):
		return p.Affects
	case p.From.Key == "" || p.From.Key == "InOut" || p.From.Home != "":
		return []string{"main"}
	}
	return []string{p.From.Key}
}

func (m *Model) Init() tea.Cmd {
	srv := m.srv
	return tea.Batch(m.fetch(false), func() tea.Msg {
		dir, err := srv.ProjectPath()
		if err != nil || dir == "" {
			return pathMsg{}
		}
		return pathMsg{filepath.Join(dir, "images")}
	})
}

// fetch asks for the posts after the newest the view has. A reload (after A
// posts) doesn't keep the poll loop going.
func (m *Model) fetch(reload bool) tea.Cmd {
	since, srv := m.newest, m.srv
	return func() tea.Msg {
		got, err := srv.Read(since)
		if reload {
			return reloadMsg{got, err}
		}
		return readMsg{got, err}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.Clock != nil && timetext.Use(m.Clock()) {
		m.list = nil // its rows have times in them
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.setCursor(m.cursorRow())
	case tabprog.Theme:
		m.setColours(ColoursFrom(msg.Getenv))
	case readMsg:
		m.took(msg)
		return m, tea.Tick(pollEvery, func(time.Time) tea.Msg { return tickMsg{} })
	case reloadMsg:
		m.took(readMsg(msg))
		return m, nil
	case tickMsg:
		return m, m.fetch(false)
	case pathMsg:
		m.box.SetImageDir(msg.dir)
	case postedMsg:
		m.sending--
		if msg.err != nil {
			m.status = "Not posted: " + msg.err.Error()
			// Put it back to try again: above anything begun since that
			// answers the same post, else once the box is empty.
			switch since := m.box.Value(); {
			case strings.TrimSpace(since) == "":
				m.box.Reset()
				m.failed = append(m.failed, msg.draft)
				m.writing = true
				m.settle()
			case m.replyTo == msg.replyTo:
				m.box.SetValue(msg.text + "\n" + since)
				m.begun = true
			default:
				m.failed = append(m.failed, msg.draft)
				m.status += " (it comes back after this one)"
			}
			return m, nil
		}
		m.status = ""
		id, more, _ := strings.Cut(msg.said, ", ")
		if more != "" { // nobody has the name it was for
			m.status = "Posted, " + more
		}
		if _, came := m.at[id]; came { // the poll was quicker
			m.landOn(id)
		} else {
			m.goTo = id
		}
		return m, m.fetch(true)
	case tea.PasteMsg:
		m.write()
		m.box.Update(msg)
	case tea.MouseWheelMsg:
		m.wheel(msg.Button)
	case tea.MouseMotionMsg:
		m.point(msg.X, msg.Y)
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			m.pressed = m.spotAt(msg.X, msg.Y)
		}
	case tea.MouseReleaseMsg:
		if s := m.spotAt(msg.X, msg.Y); s == m.pressed {
			m.click(s)
		}
		m.pressed = spot{}
	case tea.KeyPressMsg:
		return m, m.key(msg)
	}
	return m, nil
}

// took adds the posts a read gave that the view hasn't got. What A is looking
// at stays where it is on screen. When some have waited for A since they last
// looked, they come back to the top of the list, where those are.
func (m *Model) took(msg readMsg) {
	again := m.newest != "" // else these may have been read in the view before a reload
	m.loaded = true
	begun := m.begun
	m.begun = strings.TrimSpace(m.box.Value()) != ""
	if msg.err != nil {
		m.status = "Can't read the forum: " + msg.err.Error()
		return
	}
	if strings.HasPrefix(m.status, "Can't read") {
		m.status = ""
	}
	m.told = msg.Told
	if len(msg.Posts) == 0 && msg.NewFrom == m.newFrom && m.resuming == nil && msg.GoTo == "" {
		return
	}
	above := 0 // lines from the top of the window to the cursor's row
	if i := m.cursorRow(); i >= 0 {
		m.cursor = m.laid().rows[i].id
		above = m.laid().rows[i].y - m.top
	}
	for _, p := range msg.Posts {
		m.newest = p.ID
		if _, has := m.at[p.ID]; has || p.Woke() {
			continue
		}
		m.at[p.ID] = len(m.posts)
		m.posts = append(m.posts, p)
		if again {
			m.unread(p)
		}
	}
	if m.resuming != nil {
		above = m.goOn()
	}
	back := m.newFrom != "" && msg.NewFrom != m.newFrom && !m.writing
	m.newFrom = msg.NewFrom
	_, there := m.at[msg.GoTo]
	switch _, came := m.at[m.goTo]; {
	case there:
		m.goTo = ""
		m.cameFor(msg.GoTo, begun)
	case came && m.goTo != "":
		m.landOn(m.goTo)
		m.goTo = ""
	case back || m.cursor == "":
		m.open = ""
		m.toTop()
	case m.top > 0:
		if i := m.cursorRow(); i >= 0 {
			m.top = m.laid().rows[i].y - above
		}
		m.scrollBy(0)
	}
}

// cameFor opens the post with id, which the user went to in the window. What's
// typed next answers it, unless something was half written: that's left, still an
// answer to what it was begun on. Something begun since the last read, with begun
// false, was typed after they went, so it's for the post.
func (m *Model) cameFor(id string, begun bool) {
	typed := m.begun && !begun && m.writing
	if m.begun && !typed {
		m.writing = false
	}
	m.show(id)
	if typed {
		m.replyTo = m.open
		m.setKind(m.kind)
	}
	m.settle()
}

// landOn puts the list's cursor on a post A has just made, unless one is open.
func (m *Model) landOn(id string) {
	if m.open == "" {
		m.cursor = id
		m.setCursor(m.cursorRow())
	}
}

// key does what key k does: in the box while writing, otherwise in the list or
// the open post. Any letter that doesn't move starts a post, or a reply to the
// open one, and is the first of it.
func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if strings.HasPrefix(m.status, "Couldn't open") || strings.HasPrefix(m.status, "Posted") {
		m.status = ""
	}
	switch k {
	case "ctrl+c":
		if m.box.Value() != "" { // a draft left with esc is lost too
			m.box.Reset()
			m.settle()
			return nil
		}
		return tea.Quit
	case "tab":
		m.setKind(m.kind + 1)
		return nil
	case "shift+tab":
		m.setKind(m.kind - 1)
		return nil
	}
	if m.writing {
		switch k {
		case "esc":
			m.writing = false
			m.settle()
		case "enter":
			return m.send()
		case "pgup", "pgdown":
			m.move(k)
		case "ctrl+v":
			// Pasting from the clipboard is the terminal's job: it sends a paste.
		default:
			m.settle()
			m.box.Update(msg)
			m.settle()
		}
		return nil
	}
	typed := msg.Text != "" && msg.Mod&^tea.ModShift == 0 && k != "space"
	if typed && m.moves(k) {
		was := slip{k, m.now(), m.cursor, m.open, m.top}
		if m.slip.letter != "" && m.now().Sub(m.slip.at) < slipWait {
			was = slip{} // a run of them is moving, not a word
		}
		m.move(k)
		m.slip = was
		return nil
	}
	first := m.slip
	m.slip = slip{}
	if m.move(k) {
		return nil
	}
	switch {
	case k == "enter":
		m.enter()
	case k == "esc" && m.open != "":
		m.close()
	case k == "esc":
		// Nothing to leave, so it's for InOut. One that failed is let go,
		// as an older InOut doesn't know the call.
		return func() tea.Msg {
			m.srv.EscUnused()
			return nil
		}
	case typed:
		if first.letter != "" && m.now().Sub(first.at) < slipWait {
			m.cursor, m.open, m.top = first.cursor, first.open, first.top
			m.write()
			m.box.Update(tea.KeyPressMsg{Code: []rune(first.letter)[0], Text: first.letter})
		}
		m.write()
		m.box.Update(msg)
	}
	return nil
}

// moves is whether the letter k moves, which it does with vim's keys on.
func (m *Model) moves(k string) bool {
	return m.vim() && (strings.Contains("jkgG", k) || m.open != "" && strings.Contains("hl", k))
}

// move does what k does to move in the list or the open post, and reports
// whether it is a key that does.
func (m *Model) move(k string) bool {
	if m.open != "" {
		switch {
		case k == "left" || k == "h" && m.vim():
			m.step(-1)
		case k == "right" || k == "l" && m.vim():
			m.step(1)
		default:
			return m.pager.Key(k, m.vim())
		}
		return true
	}
	if m.vim() {
		if to, ok := map[string]string{"j": "down", "k": "up", "g": "home", "G": "end", "ctrl+d": "pgdown", "ctrl+u": "pgup"}[k]; ok {
			k = to
		}
	}
	switch k {
	case "up":
		m.moveCursor(-1)
	case "down":
		m.moveCursor(1)
	case "pgup":
		m.page(-1)
	case "pgdown":
		m.page(1)
	case "home":
		m.toTop()
	case "end":
		l := m.laid()
		m.setCursor(l.next(len(l.rows)-1, -1))
	default:
		return false
	}
	return true
}

// enter opens the post the cursor is on, or the decision the open one names.
// In a forum with no posts it starts one.
func (m *Model) enter() {
	if m.open != "" {
		if d := m.decision(); d != "" {
			m.openDecision(d)
			return
		}
		m.write()
		return
	}
	i := m.cursorRow()
	if i < 0 {
		m.write()
		return
	}
	switch r := m.laid().rows[i]; r.kind {
	case rowPost:
		m.show(r.id)
	case rowMore:
		m.fold(r.post)
	}
}

func (m *Model) openDecision(d string) {
	if err := m.srv.OpenSpace(decisionsPlugin, decisionsSpace, d); err != nil {
		m.status = "Couldn't open " + d + ". It's in the Decisions tab"
	}
}

// write starts writing, or carries on with what was left in the box. With
// nothing in it, what is written answers the open post, if there is one.
func (m *Model) write() {
	m.settle()
	m.writing = true
	m.box.Focus()
}

// settle says what the box is for while there's nothing in it: a post that
// didn't go and couldn't be put back before, else an answer to the open post,
// if there is one. What has been begun stays an answer to the post it was
// begun on.
func (m *Model) settle() {
	if m.box.Value() != "" {
		return
	}
	if len(m.failed) > 0 {
		d := m.failed[0]
		m.failed = m.failed[1:]
		m.box.SetValue(d.text)
		m.replyTo, m.begun = d.replyTo, true // long before this, so cameFor leaves it with its post
		m.setKind(max(slices.Index(kinds, d.kind), 0))
		return
	}
	if m.replyTo != m.open {
		m.replyTo = m.open
		m.setKind(m.kind)
	}
}

// send posts the box's text as its kind, affecting whoever it answers and each
// @key it mentions, and empties the box and sets the kind back to note.
func (m *Model) send() tea.Cmd {
	text := m.box.SendText()
	if text == "" {
		return nil
	}
	m.sending++
	d := draft{kinds[m.kind], text, m.replyTo}
	affects := Mentions(text)
	if at, ok := m.at[d.replyTo]; ok {
		for _, to := range answerTo(m.posts[at]) {
			if !slices.Contains(affects, to) {
				affects = append(affects, to)
			}
		}
	}
	m.box.Reset()
	m.setKind(0)
	m.settle()
	srv := m.srv
	return func() tea.Msg {
		said, err := srv.Post(d.kind, d.text, affects, d.replyTo)
		return postedMsg{d, said, err}
	}
}

// mention is @ and a key (1B, 1B1, main, all) at the start of the text or
// after a space or opening bracket, so an email address isn't one.
var mention = regexp.MustCompile(`(?:^|[\s(\[])@([A-Za-z0-9]+)`)

// Mentions is who text affects: each @key in it, once, in order.
func Mentions(text string) []string {
	var out []string
	for _, m := range mention.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

var decision = regexp.MustCompile(`\bd[0-9]+\b`)

// decisionLink is the first decision a text names ("d201"), or "".
func decisionLink(text string) string { return decision.FindString(text) }

// composerRows is the rows the bottom takes: the box while writing, a row for
// a draft left there, else none.
func (m *Model) composerRows() int {
	if m.writing {
		return m.box.Lines(m.w)
	}
	if m.draft() != "" {
		return 1
	}
	return 0
}

// draft is what's in the box while A isn't writing, on one line: a post left
// half written, "" for none.
func (m *Model) draft() string {
	if m.writing {
		return ""
	}
	return strings.Join(strings.Fields(clean(m.box.Value())), " ")
}

// bodyRows is the rows for the list, or for the open post and its replies: all
// but the composer, and the rule above it, which an open post has of its own.
func (m *Model) bodyRows() int { return max(m.h-m.ruleRows()-m.composerRows(), 1) }

// ruleRows is 1 for the rule under the posts. An open post ends in one itself,
// so there it's only for a status, or between its replies and the box.
func (m *Model) ruleRows() int {
	if m.open != "" && m.status == "" && (m.composerRows() == 0 || len(m.replies()) == 0) {
		return 0
	}
	return 1
}

func (m *Model) colour(name string) color.Color {
	if c := m.colours[name]; c != "" {
		return lipgloss.Color(c)
	}
	return lipgloss.NoColor{}
}

// clean is s with escape sequences and control characters taken out, as
// a post is anyone's text: tabs become spaces, and line breaks stay.
func clean(s string) string {
	s = strings.ReplaceAll(unseen.Said(ansi.Strip(s)), "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func (m *Model) View() tea.View {
	rows := m.bodyRows()
	var body []string
	switch {
	case !m.loaded && m.status == "":
		body = []string{m.st.muted.Render("Reading the forum…")}
	case len(m.posts) == 0:
		body = []string{m.st.muted.Render("No posts yet. Type to write one.")}
	case m.open != "":
		body = m.drawOpen(rows)
	default:
		body = m.drawList(rows)
	}
	lines := make([]string, 0, m.h)
	lines = append(lines, body...)
	for len(lines) < rows {
		lines = append(lines, "")
	}
	if m.ruleRows() > 0 {
		lines = append(lines, m.rule())
	}
	if m.writing {
		lines = append(lines, strings.Split(m.box.View(m.w), "\n")...)
	} else if d := m.draft(); d != "" {
		lines = append(lines, m.st.muted.Render(ansi.Truncate("draft › "+d, m.w, "…")))
	}

	if over := len(lines) - max(m.h, 1); over > 0 { // a window too low for it all
		if m.writing {
			lines = lines[over:]
		} else {
			lines = lines[:len(lines)-over]
		}
	}

	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	return v
}

// rule is the line under the posts. It says what A needs to know: why
// something failed, or how much more of the list there is.
func (m *Model) rule() string {
	border := lipgloss.NewStyle().Foreground(m.colour("border"))
	note := m.status
	if l := m.laid(); note == "" && m.open == "" {
		up, down := m.top > 0, m.top+m.bodyRows() < l.height
		switch {
		case up && down:
			note = "newer above, older below"
		case up:
			note = "newer above"
		case down:
			note = "older below"
		}
	}
	if note == "" {
		return border.Render(strings.Repeat("─", max(m.w, 0)))
	}
	label := ansi.Truncate(" "+work.OneLine(note)+" ", max(m.w-2, 0), "…")
	return border.Render("──") + m.st.muted.Render(label) + border.Render(strings.Repeat("─", max(m.w-2-ansi.StringWidth(label), 0)))
}
