// Package forumview is `inout forum <project id>`: the program in a
// project's forum tab, where A reads the project's forum and posts to it.
// Posts show newest last, each as "kind · from · affects" then its text,
// with a line at the bottom to write in. While A is at the bottom, new
// posts are followed as they come.
package forumview

import (
	"image/color"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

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
}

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
	postedMsg struct {
		kind, text string
		err        error
	}
	tickMsg struct{}
)

// Model is the forum tab's view.
type Model struct {
	srv     Server
	colours Colours
	w, h    int

	posts  []work.Post
	seen   map[string]bool
	loaded bool   // the first read has answered
	status string // why the forum can't be read or a post didn't go

	scroll int // lines up from the bottom: 0 follows new posts

	writing bool
	text    []rune
	cur     int // the cursor's place in text
	kind    int // index in kinds
}

// New is the view of the forum srv reaches, drawn in colours.
func New(srv Server, colours Colours) *Model {
	return &Model{srv: srv, colours: colours, w: 80, h: 24, seen: map[string]bool{}}
}

func (m *Model) Init() tea.Cmd { return m.read() }

// read asks for the posts after the newest the view has.
func (m *Model) read() tea.Cmd {
	since := ""
	if n := len(m.posts); n > 0 {
		since = m.posts[n-1].ID
	}
	return func() tea.Msg {
		posts, err := m.srv.Read(since)
		return readMsg{posts, err}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case readMsg:
		m.took(msg)
		return m, tea.Tick(pollEvery, func(time.Time) tea.Msg { return tickMsg{} })
	case tickMsg:
		return m, m.read()
	case postedMsg:
		if msg.err != nil {
			m.status = "Not posted: " + msg.err.Error()
			if len(m.text) == 0 {
				// Put it back to try again.
				m.text, m.cur, m.writing = []rune(msg.text), len([]rune(msg.text)), true
				m.kind = max(slices.Index(kinds, msg.kind), 0)
			}
			return m, nil
		}
		m.status, m.scroll = "", 0
		return m, m.read()
	case tea.PasteMsg:
		m.writing = true
		m.insert(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(msg.Content))
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.scrollBy(3)
		case tea.MouseWheelDown:
			m.scrollBy(-3)
		}
	case tea.KeyPressMsg:
		return m, m.key(msg)
	}
	return m, nil
}

// took adds the posts a read gave that the view hasn't got. While A has
// scrolled up, what they are reading stays where it is.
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
	for _, p := range msg.posts {
		if !m.seen[p.ID] {
			m.seen[p.ID] = true
			m.posts = append(m.posts, p)
		}
	}
	if m.scroll > 0 {
		m.scroll += len(m.lines()) - before
	}
}

// key does what key k does: on the line while writing, otherwise to move
// through the posts or to start writing.
func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	switch k {
	case "ctrl+c":
		if m.writing && len(m.text) > 0 {
			m.text, m.cur = nil, 0
			return nil
		}
		return tea.Quit
	case "tab":
		m.kind = (m.kind + 1) % len(kinds)
		return nil
	case "shift+tab":
		m.kind = (m.kind + len(kinds) - 1) % len(kinds)
		return nil
	case "up":
		m.scrollBy(1)
		return nil
	case "down":
		m.scrollBy(-1)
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
		case k == "i" || k == "enter":
			m.writing = true
		case k == "home":
			m.scroll = m.maxScroll()
		case k == "end":
			m.scroll = 0
		case msg.Text != "" && msg.Mod&^tea.ModShift == 0:
			m.writing = true
			m.insert(msg.Text)
		}
		return nil
	}
	switch k {
	case "esc":
		m.writing = false
	case "enter":
		return m.send()
	case "backspace":
		if m.cur > 0 {
			m.text = slices.Delete(m.text, m.cur-1, m.cur)
			m.cur--
		}
	case "delete", "ctrl+d":
		if m.cur < len(m.text) {
			m.text = slices.Delete(m.text, m.cur, m.cur+1)
		}
	case "left", "ctrl+b":
		m.cur = max(m.cur-1, 0)
	case "right", "ctrl+f":
		m.cur = min(m.cur+1, len(m.text))
	case "home", "ctrl+a":
		m.cur = 0
	case "end", "ctrl+e":
		m.cur = len(m.text)
	case "ctrl+u":
		m.text, m.cur = slices.Clone(m.text[m.cur:]), 0
	case "ctrl+w":
		at := m.cur
		for at > 0 && m.text[at-1] == ' ' {
			at--
		}
		for at > 0 && m.text[at-1] != ' ' {
			at--
		}
		m.text, m.cur = slices.Delete(m.text, at, m.cur), at
	default:
		if msg.Text != "" && msg.Mod&^tea.ModShift == 0 {
			m.insert(msg.Text)
		}
	}
	return nil
}

// insert puts s into the line at the cursor.
func (m *Model) insert(s string) {
	r := []rune(s)
	m.text = slices.Insert(m.text, m.cur, r...)
	m.cur += len(r)
}

// send posts the line as its kind, affecting each @key it mentions, and
// empties the line and sets the kind back to note.
func (m *Model) send() tea.Cmd {
	text := strings.TrimSpace(string(m.text))
	if text == "" {
		return nil
	}
	kind := kinds[m.kind]
	m.text, m.cur, m.kind = nil, 0, 0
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

// scrollBy moves the posts n lines up (down for n < 0), from the bottom
// to the first post.
func (m *Model) scrollBy(n int) {
	m.scroll = max(0, min(m.scroll+n, m.maxScroll()))
}

func (m *Model) maxScroll() int { return max(len(m.lines())-m.bodyRows(), 0) }

// bodyRows is the rows for posts: all but the rule and the line to write in.
func (m *Model) bodyRows() int { return max(m.h-2, 1) }

func (m *Model) colour(name string) color.Color {
	if c := m.colours[name]; c != "" {
		return lipgloss.Color(c)
	}
	return lipgloss.NoColor{}
}

// lines is every post as drawn, oldest first, a blank line between posts.
func (m *Model) lines() []string {
	text := lipgloss.NewStyle().Foreground(m.colour("text"))
	muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
	accent := lipgloss.NewStyle().Foreground(m.colour("accent")).Bold(true)
	var out []string
	for i, p := range m.posts {
		if i > 0 {
			out = append(out, "")
		}
		head := accent.Render(clean(p.Kind)) + muted.Render(" · ") + text.Render(from(p.From))
		if len(p.Affects) > 0 {
			head += muted.Render(" · " + clean(strings.Join(p.Affects, ", ")))
		}
		out = append(out, ansi.Truncate(head, m.w, "…"))
		for _, l := range strings.Split(clean(p.Text), "\n") {
			for _, w := range strings.Split(ansi.Wrap(l, max(m.w, 1), " "), "\n") {
				out = append(out, text.Render(w))
			}
		}
	}
	return out
}

// from is who wrote a post as the forum shows it (see work.From.Name),
// worked out once its key and title are cleaned, so a control character
// can't make a session's name come out as A.
func from(f work.From) string {
	return work.From{Tab: f.Tab, Key: clean(f.Key), Title: clean(f.Title)}.Name()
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
	accent := lipgloss.NewStyle().Foreground(m.colour("accent"))
	text := lipgloss.NewStyle().Foreground(m.colour("text"))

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
		body = append(body, "") // the newest post sits just above the line
	}
	body = append(body, shown...)

	// The rule says what A needs to know: why something failed, or that
	// there are newer posts below.
	note := m.status
	if note == "" && scroll > 0 {
		note = "newer posts below, end to follow"
	}
	rule := border.Render(strings.Repeat("─", max(m.w, 0)))
	if note != "" {
		label := ansi.Truncate(" "+note+" ", max(m.w-2, 0), "…")
		rule = border.Render("──") + muted.Render(label) + border.Render(strings.Repeat("─", max(m.w-2-ansi.StringWidth(label), 0)))
	}

	prompt := kinds[m.kind] + " › "
	line := accent.Render(prompt)
	switch {
	case m.writing && len(m.text) > 0:
		// Scrolled sideways so the cursor shows.
		room := max(m.w-ansi.StringWidth(prompt)-1, 1)
		from := max(ansi.StringWidth(string(m.text[:m.cur]))-room, 0)
		line += text.Render(ansi.Cut(string(m.text), from, from+room))
	case m.writing:
		line += muted.Render("enter posts, tab changes the kind, @1B says who it affects")
	default:
		line += muted.Render("i or type to write")
	}
	line = ansi.Truncate(line, m.w, "")

	v := tea.NewView(strings.Join(append(body, rule, line), "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if m.writing {
		room := max(m.w-ansi.StringWidth(prompt)-1, 1)
		x := ansi.StringWidth(prompt) + min(ansi.StringWidth(string(m.text[:m.cur])), room)
		v.Cursor = tea.NewCursor(min(x, max(m.w-1, 0)), rows+1)
	}
	return v
}
