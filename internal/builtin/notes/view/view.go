// Package view is the ✳ Claude tab's program (`inout builtin notes
// record`): Claude's record of a tab's session, drawn in InOut's colours as
// the floatterm's large view drew it, or an Ask's answer card. It reads the
// record beside the tab's notes and checks it for changes every 1.5 s.
package view

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/clipboard"
	"github.com/AaronMachin/inout/internal/keys"
)

// checkEvery is how often the record is read again for changes, as the
// floatterm did.
const checkEvery = 1500 * time.Millisecond

// Colours are InOut's colours by name (text, muted, accent, needs_you and
// the rest), as #rrggbb.
type Colours map[string]string

// colourNames are the colours the view draws with.
var colourNames = []string{"background", "border", "muted", "text", "accent", "selected", "highlight",
	"running", "needs_you", "working", "done", "red"}

// ColoursFrom reads the colours InOut gives a space tab, as it gives a
// panel: INOUT_COLOUR_<NAME>.
func ColoursFrom(getenv func(string) string) Colours {
	c := Colours{}
	for _, name := range colourNames {
		if v := getenv("INOUT_COLOUR_" + strings.ToUpper(name)); v != "" {
			c[name] = v
		}
	}
	return c
}

// Tab is a tab as InOut's list gives it: what the record needs of it.
type Tab struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Parent   string `json:"parent"`
	State    string `json:"state"`
	NeedsYou string `json:"needsYou"`
	Notes    string `json:"notes"`
}

// Source is how the view reaches InOut: the tab's notes file, the tabs,
// going to one, and asking an Ask a follow-up.
type Source interface {
	NotesPath() (string, error)
	Tabs() ([]Tab, error)
	Goto(id string) error
	Ask(text string) error
}

// Options are the view's settings.
type Options struct {
	Owner    string // the tab whose record this is
	Vim      bool   // the vim setting: vim keys move
	AskHours int    // how long after its last answer an Ask closes
	DataDir  string // the data folder, with asks.json and the Ask's socket
	Now      func() time.Time
	// Settings, when set, reads the vim and "Asks close after" settings
	// again; each check applies them, so they apply straight away.
	Settings func() (vim bool, askHours int)
}

// Messages the view's commands give back.
type (
	loadedMsg snapshot
	tickMsg   struct{}
	// doneMsg is what an action had to say: "" when there's nothing.
	doneMsg struct{ notice string }
)

// Model is the Claude tab's view.
type Model struct {
	src    Source
	p      palette
	o      Options
	nav    *keys.Nav
	w, h   int
	snap   snapshot
	loaded bool
	top    int    // the first line shown
	sel    int    // the target picked, -1 for none
	notice string // what the last action said, until the next key
}

// New is the record view of o.Owner's record, reached through src.
func New(src Source, c Colours, o Options) *Model {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.AskHours <= 0 {
		o.AskHours = askHours
	}
	return &Model{src: src, p: paletteOf(c), o: o, nav: keys.NewNav(o.Vim), w: 80, h: 24, sel: -1}
}

func (m *Model) Init() tea.Cmd { return m.load() }

// applySettings takes the settings as they are now.
func (m *Model) applySettings() {
	if m.o.Settings == nil {
		return
	}
	vim, hours := m.o.Settings()
	if vim != m.o.Vim {
		m.o.Vim, m.nav = vim, keys.NewNav(vim)
	}
	if hours <= 0 {
		hours = askHours
	}
	m.o.AskHours = hours
}

// load reads the record, its folds and the tabs, in the background.
func (m *Model) load() tea.Cmd {
	path, src, o := m.snap.path, m.src, m.o
	return func() tea.Msg { return loadedMsg(read(src, o, path)) }
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case loadedMsg:
		path := m.snap.path
		m.snap, m.loaded = snapshot(msg), true
		if m.snap.path == "" {
			m.snap.path = path
		}
		if path != "" && m.snap.path != path {
			// Another note: nothing of the old one stays picked.
			m.sel, m.top = -1, 0
		}
		m.sel = min(m.sel, len(m.targets())-1)
		return m, tea.Tick(checkEvery, func(time.Time) tea.Msg { return tickMsg{} })
	case tickMsg:
		m.applySettings()
		return m, m.load()
	case doneMsg:
		m.notice = msg.notice
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.scroll(-3)
		case tea.MouseWheelDown:
			m.scroll(3)
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			for i, t := range m.targets() {
				if t.line == m.top+msg.Y && msg.X >= t.col && msg.X < t.col+t.width {
					m.sel = i
					return m, m.act()
				}
			}
		}
	case tea.KeyPressMsg:
		m.notice = ""
		return m, m.key(msg.String())
	}
	return m, nil
}

// key does what key k does.
func (m *Model) key(k string) tea.Cmd {
	switch k {
	case "ctrl+c", "tab", "shift+tab", "d", "t", "y":
		m.nav.Reset() // a count or g typed before one of these is dropped
	}
	switch k {
	case "ctrl+c":
		return tea.Quit
	case "tab":
		m.step(1)
		return nil
	case "shift+tab":
		m.step(-1)
		return nil
	case "d":
		m.toggle("decisions")
		return nil
	case "t":
		m.toggle("details")
		return nil
	case "y":
		return m.copy()
	}
	move, count, ok := m.nav.Feed(k)
	if !ok {
		return nil
	}
	switch move {
	case keys.Up:
		m.scroll(-count)
	case keys.Down:
		m.scroll(count)
	case keys.HalfPageUp:
		m.scroll(-count * max(m.rows()/2, 1))
	case keys.HalfPageDown:
		m.scroll(count * max(m.rows()/2, 1))
	case keys.Top:
		m.top = 0
	case keys.Bottom:
		m.top = m.maxTop()
	case keys.Accept:
		return m.act()
	case keys.Cancel:
		m.sel = -1
	}
	return nil
}

// draw lays the record out at the view's width with the picked target.
func (m *Model) draw() ([]string, []target) {
	c := &canvas{w: max(m.w-1, 10), p: m.p, sel: m.sel}
	s := m.snap
	switch {
	case !m.loaded:
	case s.err != nil:
		c.row().put(" "+fit("Couldn't find this tab's notes: "+s.err.Error(), c.w-1), c.p.fg("muted")).end()
	case s.kind == kindDossier:
		c.dossier(s.dossier, s)
	case s.kind == kindAsk:
		c.card(s.card, s)
	case s.kind == kindText:
		for _, line := range strings.Split(s.text, "\n") {
			for _, part := range strings.Split(ansi.Wrap(notesfile.Clean(line), c.w, " "), "\n") {
				c.row().put(part, c.p.fg("text")).end()
			}
		}
	default:
		c.row().put(" Claude's record appears after its next turn", c.p.fg("muted")).end()
	}
	return c.lines, c.targets
}

func (m *Model) targets() []target { _, t := m.draw(); return t }

// rows is the rows the record has: all but the footer.
func (m *Model) rows() int { return max(m.h-1, 1) }

func (m *Model) maxTop() int {
	lines, _ := m.draw()
	return max(len(lines)-m.rows(), 0)
}

// scroll moves the record n lines on (back for n < 0).
func (m *Model) scroll(n int) { m.top = max(0, min(m.top+n, m.maxTop())) }

// step picks the next target (dir 1) or the one before (dir -1), going
// round, and scrolls it into view. With none picked, Tab starts from the
// first in view.
func (m *Model) step(dir int) {
	ts := m.targets()
	if len(ts) == 0 {
		return
	}
	switch {
	case m.sel >= 0:
		m.sel = (m.sel + dir + len(ts)) % len(ts)
	case dir > 0:
		m.sel = 0
		for i, t := range ts {
			if t.line >= m.top {
				m.sel = i
				break
			}
		}
	default:
		m.sel = len(ts) - 1
		for i := len(ts) - 1; i >= 0; i-- {
			if ts[i].line < m.top+m.rows() {
				m.sel = i
				break
			}
		}
	}
	line := ts[m.sel].line
	if line < m.top {
		m.top = line
	} else if line >= m.top+m.rows() {
		m.top = line - m.rows() + 1
	}
}

// act does what Enter does on the picked target.
func (m *Model) act() tea.Cmd {
	ts := m.targets()
	if m.sel < 0 || m.sel >= len(ts) {
		return nil
	}
	t, src := ts[m.sel], m.src
	switch t.kind {
	case targetLink:
		return m.openLink(t.url)
	case targetFold:
		m.toggle(t.fold)
	case targetTab:
		return func() tea.Msg {
			if err := src.Goto(t.tab); err != nil {
				return doneMsg{"Couldn't go to " + t.title + ": " + err.Error()}
			}
			return doneMsg{}
		}
	case targetFollowUp:
		return func() tea.Msg {
			if err := src.Ask(t.text); err != nil {
				return doneMsg{err.Error()}
			}
			return doneMsg{"Asked"}
		}
	}
	return nil
}

// openLink opens url in the browser: only http and https links open.
func (m *Model) openLink(url string) tea.Cmd {
	return func() tea.Msg {
		if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
			return doneMsg{"Only web links open"}
		}
		if err := openURL(url); err != nil {
			return doneMsg{"Couldn't open the link: " + err.Error()}
		}
		return doneMsg{}
	}
}

// toggle opens or folds fold, when the record has it, and keeps which are
// open beside the note. The fold's button stays picked if it was.
func (m *Model) toggle(name string) {
	ts := m.targets()
	picked := m.sel >= 0 && m.sel < len(ts) && ts[m.sel].fold == name
	found := false
	for _, t := range ts {
		found = found || t.fold == name
	}
	if !found {
		return
	}
	if m.snap.folds == nil {
		m.snap.folds = map[string]bool{}
	}
	m.snap.folds[name] = !m.snap.folds[name]
	if err := writeFolds(notesfile.Folds(m.snap.path), m.snap.folds); err != nil {
		m.notice = "Couldn't keep the fold: " + err.Error()
	}
	if picked {
		for i, t := range m.targets() {
			if t.fold == name {
				m.sel = i
			}
		}
	}
}

// copy puts the record's text on the clipboard, and through the terminal
// too (OSC 52).
func (m *Model) copy() tea.Cmd {
	var text string
	switch m.snap.kind {
	case kindDossier:
		text = m.snap.dossier.Text()
	case kindAsk:
		text = m.snap.card.Text()
	case kindText:
		text = m.snap.text
	default:
		return nil
	}
	n := strings.Count(text, "\n") + 1
	said := "Copied " + strconv.Itoa(n) + " lines"
	if n == 1 {
		said = "Copied 1 line"
	}
	return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
		if err := copyText(text); err != nil && err != clipboard.ErrNoTool {
			return doneMsg{"Couldn't copy: " + err.Error()}
		}
		return doneMsg{said}
	})
}

// footer is the keys line, as InOut's own lists name their keys; with a
// target picked, what Enter does on it; after an action, what it said.
func (m *Model) footer(ts []target) string {
	key, word := m.p.fg("accent"), m.p.fg("muted")
	if m.notice != "" {
		return word.Render(fit(" "+m.notice, m.w))
	}
	if m.sel >= 0 && m.sel < len(ts) {
		t := ts[m.sel]
		var what string
		switch t.kind {
		case targetLink:
			what = " open " + t.url
		case targetTab:
			what = " go to " + t.title
		case targetFollowUp:
			what = " ask this"
		}
		if what != "" {
			return ansi.Truncate(" "+key.Render("enter")+word.Render(what), m.w, "…")
		}
	}
	type item struct{ key, word string }
	var items []item
	if len(ts) > 0 {
		enter := "open"
		if m.snap.kind == kindAsk {
			enter = "ask"
		}
		items = append(items, item{"tab", "move"}, item{"enter", enter})
	}
	if m.snap.kind == kindDossier {
		if len(m.snap.dossier.Decisions) > 0 {
			items = append(items, item{"d", "decisions"})
		}
		if len(m.snap.dossier.Details) > 0 {
			items = append(items, item{"t", "details"})
		}
	}
	if m.snap.kind != kindNone {
		items = append(items, item{"y", "copy"})
	}
	if len(items) == 0 {
		return ""
	}
	var parts []string
	for _, it := range items {
		parts = append(parts, key.Render(it.key)+word.Render(" "+it.word))
	}
	return ansi.Truncate(" "+strings.Join(parts, "   "), m.w, "")
}

func (m *Model) View() tea.View {
	lines, ts := m.draw()
	rows := m.rows()
	m.top = max(0, min(m.top, max(len(lines)-rows, 0)))
	shown := lines[m.top:min(m.top+rows, len(lines))]
	body := make([]string, 0, rows+1)
	body = append(body, shown...)
	for len(body) < rows {
		body = append(body, "")
	}
	body = append(body, m.footer(ts))
	v := tea.NewView(strings.Join(body, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}
