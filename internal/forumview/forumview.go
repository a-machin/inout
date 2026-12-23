// Package forumview is `inout forum <project id>`: the program in a
// project's forum tab, where A reads the project's forum and posts to it.
// Posts show oldest first, each as "time key kind → affects" then its text
// indented, with a box at the bottom while A writes. While A is at the bottom,
// new posts are followed as they come.
package forumview

import (
	"image/color"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/textbox"
	"github.com/AaronMachin/inout/internal/work"
)

// pollEvery is how often the forum is read for new posts.
const pollEvery = time.Second

// kinds are the kinds a post can be, in the order tab steps through them:
// a note first, as enter posts a note unless A picks another.
var kinds = []string{"note", "decision", "contract", "status", "question", "challenge"}

// Server is how the view reaches the forum: Read gives the posts after
// since ("" for all, oldest first), Post adds one from A.
type Server interface {
	Read(since string) ([]work.Post, error)
	Post(kind, text string, affects []string) error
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

// Colours are the theme's colours by name (text, muted, accent, border),
// as #rrggbb; one missing is drawn in the terminal's own colour.
type Colours map[string]string

// ColoursFrom reads the colours InOut gives a forum tab, as it gives a
// plugin panel: INOUT_COLOUR_<NAME>.
func ColoursFrom(getenv func(string) string) Colours {
	c := Colours{}
	for _, name := range []string{"text", "muted", "accent", "border"} {
		if v := getenv("INOUT_COLOUR_" + strings.ToUpper(name)); v != "" {
			c[name] = v
		}
	}
	return c
}

// Messages the view's commands give back.
type (
	readMsg struct {
		posts []work.Post
		err   error
	}
	// reloadMsg is a read A's own post asked for. Unlike readMsg it doesn't
	// schedule the next tick: the poll loop is already running.
	reloadMsg readMsg
	postedMsg struct {
		kind, text string
		err        error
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

	posts  []work.Post
	seen   map[string]bool
	loaded bool   // the first read has answered
	status string // why the forum can't be read or a post didn't go

	scroll int // lines up from the bottom: 0 follows new posts
	cursor int // the post the cursor is over (the last by default)

	writing bool
	box     *textbox.Box
	kind    int // index in kinds

	// laid is the lines layout last made and what they were made from.
	laid laidOut
}

// laidOut is a layout of the posts, which stays right while from does: posts
// are only ever added, and new colours drop it.
type laidOut struct {
	from   laidFrom
	lines  []string
	starts []int
}

type laidFrom struct{ w, posts, selected, year, day int }

// New is the view of the forum srv reaches, drawn in colours.
func New(srv Server, colours Colours) *Model {
	m := &Model{srv: srv, colours: colours, w: 80, h: 24, seen: map[string]bool{}, now: time.Now,
		box: textbox.New(textbox.Opts{})}
	m.setKind(0)
	return m
}

// setKind picks the kind the next post is, which the box's prompt shows.
func (m *Model) setKind(i int) {
	m.kind = (i + len(kinds)) % len(kinds)
	m.box.SetPrompt(kinds[m.kind] + " › ")
}

func (m *Model) Init() tea.Cmd {
	srv := m.srv
	return tea.Batch(m.read(false), func() tea.Msg {
		dir, err := srv.ProjectPath()
		if err != nil || dir == "" {
			return pathMsg{}
		}
		return pathMsg{filepath.Join(dir, "images")}
	})
}

// read asks for the posts after the newest the view has. A reload read (after
// A posts) doesn't keep the poll loop going.
func (m *Model) read(reload bool) tea.Cmd {
	since := ""
	if n := len(m.posts); n > 0 {
		since = m.posts[n-1].ID
	}
	return func() tea.Msg {
		posts, err := m.srv.Read(since)
		if reload {
			return reloadMsg{posts, err}
		}
		return readMsg{posts, err}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tabprog.Theme:
		m.colours, m.laid = ColoursFrom(msg.Getenv), laidOut{}
	case readMsg:
		m.took(msg)
		return m, tea.Tick(pollEvery, func(time.Time) tea.Msg { return tickMsg{} })
	case reloadMsg:
		m.took(readMsg(msg))
		return m, nil
	case tickMsg:
		return m, m.read(false)
	case pathMsg:
		m.box.SetImageDir(msg.dir)
	case postedMsg:
		if msg.err != nil {
			m.status = "Not posted: " + msg.err.Error()
			// Put it back to try again, above anything begun since.
			if since := m.box.Value(); strings.TrimSpace(since) != "" {
				m.box.SetValue(msg.text + "\n" + since)
			} else {
				m.box.SetValue(msg.text)
				m.writing = true
				m.setKind(max(slices.Index(kinds, msg.kind), 0))
			}
			return m, nil
		}
		m.status, m.scroll, m.cursor = "", 0, max(len(m.posts)-1, 0)
		return m, m.read(true)
	case tea.PasteMsg:
		m.writing = true
		m.box.Update(msg)
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.scrollBy(3)
		case tea.MouseWheelDown:
			m.scrollBy(-3)
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			m.click(msg.X, msg.Y)
		}
	case tea.KeyPressMsg:
		return m, m.key(msg)
	}
	return m, nil
}

// click acts on a left click at column x, row y of the view: on the rule or
// the composer under it it starts writing, on a post it selects it, and on the
// " → d201" cells ending a linked post's header it opens the decision.
func (m *Model) click(x, y int) {
	rows := m.bodyRows()
	if y >= rows {
		m.writing = true
		m.box.Focus()
		return
	}
	lines, starts := m.layout()
	if len(starts) == 0 {
		return
	}
	scroll := max(0, min(m.scroll, max(len(lines)-rows, 0)))
	end := len(lines) - scroll
	idx := max(end-rows, 0) + y - (rows - min(rows, end))
	if idx < 0 || idx >= end {
		return
	}
	post := sort.Search(len(starts), func(i int) bool { return starts[i] > idx }) - 1
	if post < 0 {
		return
	}
	m.cursor = post
	if m.writing && m.box.Value() == "" {
		m.writing = false
	}
	if idx != starts[post] {
		return
	}
	if d := decisionLink(clean(m.posts[post].Text)); d != "" {
		head := ansi.Strip(lines[idx])
		if i := strings.LastIndex(head, " → "+d); i >= 0 && x >= ansi.StringWidth(head[:i]) && x < ansi.StringWidth(head) {
			if err := m.srv.OpenSpace(decisionsPlugin, decisionsSpace, d); err != nil {
				m.status = "open it with ^⇧d"
			}
		}
	}
}

// took adds the posts a read gave that the view hasn't got. While A has
// scrolled up, what they are reading stays where it is, and the cursor
// follows the newest post only if it was on it.
func (m *Model) took(msg readMsg) {
	m.loaded = true
	if msg.err != nil {
		m.status = "Can't read the forum: " + msg.err.Error()
		return
	}
	if strings.HasPrefix(m.status, "Can't read") {
		m.status = ""
	}
	before := len(m.lines())
	onLast := m.cursor >= len(m.posts)-1
	for _, p := range msg.posts {
		if !m.seen[p.ID] {
			m.seen[p.ID] = true
			m.posts = append(m.posts, p)
		}
	}
	if onLast {
		m.cursor = max(len(m.posts)-1, 0)
	}
	if m.scroll > 0 {
		m.scroll += len(m.lines()) - before
	}
}

// key does what key k does: in the box while writing, otherwise to move
// through the posts or open a decision. Any letter starts writing, and is
// the first of the post, so none has another use here.
func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if strings.HasPrefix(m.status, "open it") {
		m.status = ""
	}
	switch k {
	case "ctrl+c":
		if m.box.Value() != "" { // a draft left with esc is lost too
			m.box.Reset()
			return nil
		}
		return tea.Quit
	case "tab":
		m.setKind(m.kind + 1)
		return nil
	case "shift+tab":
		m.setKind(m.kind - 1)
		return nil
	case "pgup":
		m.scrollBy(max(m.bodyRows()/2, 1))
		return nil
	case "pgdown":
		m.scrollBy(-max(m.bodyRows()/2, 1))
		return nil
	}
	if !m.writing {
		switch {
		case k == "up":
			m.moveCursor(-1)
		case k == "down":
			m.moveCursor(1)
		case k == "enter":
			if m.cursor < len(m.posts) {
				if d := decisionLink(m.posts[m.cursor].Text); d != "" {
					if err := m.srv.OpenSpace(decisionsPlugin, decisionsSpace, d); err != nil {
						m.status = "open it with ^⇧d"
					}
					return nil
				}
			}
			m.writing = true
		case k == "home":
			m.scroll = m.maxScroll()
		case k == "end":
			m.scroll, m.cursor = 0, max(len(m.posts)-1, 0)
		case k == "esc":
			// Nothing to leave, so it's for InOut. One that failed is let go,
			// as an older InOut doesn't know the call.
			return func() tea.Msg {
				m.srv.EscUnused()
				return nil
			}
		case msg.Text != "" && msg.Mod&^tea.ModShift == 0:
			m.writing = true
			m.box.Update(msg)
		}
		return nil
	}
	switch k {
	case "esc":
		m.writing = false
	case "enter":
		return m.send()
	case "ctrl+v":
		// Pasting from the clipboard is the terminal's job: it sends a paste.
	default:
		m.box.Update(msg)
	}
	return nil
}

// moveCursor moves the cursor n posts, and scrolls so its post shows: all
// of it when it fits, else its start.
func (m *Model) moveCursor(n int) {
	if len(m.posts) == 0 {
		return
	}
	m.cursor = max(0, min(m.cursor+n, len(m.posts)-1))
	_, starts := m.layout()
	total, rows, s := len(m.lines()), m.bodyRows(), starts[m.cursor]
	last := total // the line after the post's last
	if m.cursor+1 < len(starts) {
		last = starts[m.cursor+1]
	}
	last = min(last, s+rows)
	end := total - m.scroll
	switch {
	case s < end-rows:
		m.scroll = total - s - rows
	case last > end:
		m.scroll = total - last
	}
	m.scrollBy(0)
}

// send posts the box's text as its kind, affecting each @key it mentions,
// and empties the box and sets the kind back to note.
func (m *Model) send() tea.Cmd {
	text := m.box.SendText()
	if text == "" {
		return nil
	}
	kind := kinds[m.kind]
	m.box.Reset()
	m.setKind(0)
	srv := m.srv
	return func() tea.Msg {
		return postedMsg{kind: kind, text: text, err: srv.Post(kind, text, Mentions(text))}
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

// scrollBy moves the posts n lines up (down for n < 0), from the bottom
// to the first post.
func (m *Model) scrollBy(n int) {
	m.scroll = max(0, min(m.scroll+n, m.maxScroll()))
}

func (m *Model) maxScroll() int { return max(len(m.lines())-m.bodyRows(), 0) }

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

// bodyRows is the rows for posts: all but the rule and the composer.
func (m *Model) bodyRows() int { return max(m.h-1-m.composerRows(), 1) }

func (m *Model) colour(name string) color.Color {
	if c := m.colours[name]; c != "" {
		return lipgloss.Color(c)
	}
	return lipgloss.NoColor{}
}

// lines is every post as drawn, oldest first, with no blank line between.
func (m *Model) lines() []string {
	l, _ := m.layout()
	return l
}

// layout is lines and the line each post's header is on. The view asks for it
// several times a second, so it is only made again when something in it has
// changed. The caller mustn't change what it gets.
func (m *Model) layout() (out []string, starts []int) {
	now := m.now()
	from := laidFrom{m.w, len(m.posts), m.cursor, now.Year(), now.YearDay()}
	if m.writing {
		from.selected = -1
	}
	if from != m.laid.from {
		out, starts = m.layOut()
		m.laid = laidOut{from, out, starts}
	}
	return m.laid.lines, m.laid.starts
}

func (m *Model) layOut() (out []string, starts []int) {
	text := lipgloss.NewStyle().Foreground(m.colour("text"))
	muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
	accent := lipgloss.NewStyle().Foreground(m.colour("accent"))
	selected := !m.writing
	for i, p := range m.posts {
		affects := "all"
		if len(p.Affects) > 0 {
			affects = clean(strings.Join(p.Affects, ", "))
		}
		head := muted.Render(m.postTime(p.At)) + " " + accent.Render(posterKey(p.From)) + "  " +
			text.Render(clean(p.Kind)+" → "+affects)
		if d := decisionLink(clean(p.Text)); d != "" {
			head += muted.Render(" → " + d)
		}
		head = ansi.Truncate(head, m.w, "…")
		if selected && i == m.cursor {
			head = lipgloss.NewStyle().Reverse(true).Render(ansi.Strip(head))
		}
		starts = append(starts, len(out))
		out = append(out, head)
		if strings.TrimSpace(p.Text) == "" {
			continue
		}
		for _, l := range strings.Split(clean(p.Text), "\n") {
			for _, w := range strings.Split(ansi.Wrap(l, max(m.w-2, 1), " "), "\n") {
				out = append(out, "  "+text.Render(w))
			}
		}
	}
	return out, starts
}

// postTime is when a post was made: HH:MM today, else "Mon 14 10:12".
func (m *Model) postTime(at int64) string {
	now := m.now()
	t := time.Unix(at, 0).In(now.Location())
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("Mon 2 15:04")
}

// posterKey is the key of who wrote a post, else the first word of their
// title; the user's own, kept under the key A, say "you".
func posterKey(f work.From) string {
	if f.Key == "A" && f.Tab == "" {
		return "you"
	}
	if k := strings.TrimSpace(clean(f.Key)); k != "" {
		return k
	}
	if w := strings.Fields(clean(f.Title)); len(w) > 0 {
		return w[0]
	}
	return "someone"
}

// clean is s with escape sequences and control characters taken out, as
// a post is anyone's text: tabs become spaces, and line breaks stay.
func clean(s string) string {
	s = strings.ReplaceAll(ansi.Strip(s), "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func (m *Model) View() tea.View {
	muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
	border := lipgloss.NewStyle().Foreground(m.colour("border"))

	rows := m.bodyRows()
	all := m.lines()
	switch {
	case !m.loaded:
		all = []string{muted.Render("Reading the forum…")}
	case len(all) == 0:
		all = []string{muted.Render("No posts yet.")}
	}
	scroll := max(0, min(m.scroll, max(len(all)-rows, 0)))
	end := len(all) - scroll
	shown := all[max(end-rows, 0):end]
	body := make([]string, 0, rows)
	for range rows - len(shown) {
		body = append(body, "") // the newest post sits just above the rule
	}
	body = append(body, shown...)

	// The rule says what A needs to know: why something failed, or that
	// there are newer posts below.
	note := m.status
	if note == "" && scroll > 0 {
		note = "newer posts below"
	}
	rule := border.Render(strings.Repeat("─", max(m.w, 0)))
	if note != "" {
		label := ansi.Truncate(" "+note+" ", max(m.w-2, 0), "…")
		rule = border.Render("──") + muted.Render(label) + border.Render(strings.Repeat("─", max(m.w-2-ansi.StringWidth(label), 0)))
	}

	lines := append(body, rule)
	if m.writing {
		lines = append(lines, m.box.View(m.w))
	} else if d := m.draft(); d != "" {
		lines = append(lines, muted.Render(ansi.Truncate("draft › "+d, m.w, "…")))
	}

	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}
