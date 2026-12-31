package app

// This file is taking something off the screen by its letter: prefix h, then
// a letter copies what it's for and its capital types it into the session.
// What can be taken is found by internal/grab. The view is frozen meanwhile,
// and the letters are drawn on the frame to its left, so no text moves.

import (
	"image/color"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/grab"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// grabLetters are the letters things get, the lowest on screen first. q
// leaves.
const grabLetters = "asdfghjklwertyuiopzxcvbnm"

const nothingToGrab = "Nothing here to copy by letter"

// grabbing is the letters while they're up.
type grabbing struct {
	tab  string // the terminal they're for
	w, h int    // its size, as at another the program draws again
	rows []string
	// marks are the letters of each row, in the order of its things.
	marks map[int][]grabMark
	texts map[string]string // what each letter takes
	of    int               // how many things there are, with those left out
	save  bool              // the next letter saves what it takes as a command
}

// grabMark is a letter by a row, in the colour of what it takes.
type grabMark struct {
	letter string
	colour color.Color
}

// startGrab puts letters on what the focused terminal shows, scrolled back or
// not.
func (m *Model) startGrab() {
	if m.screens[m.termID()] == nil || m.link != linkUp || m.nothingOpenTerm() {
		return
	}
	if m.shellLayout().Over != 0 || m.openTabFloat() == nil && m.sideCovers() {
		m.Focus(BlockTerminal) // puts away what's over it, as copy mode does
	}
	w, h := m.termArea()
	view := grab.Screen{Cols: w - m.sentShrink}
	shown := min(h, m.termShownRows())
	if m.openTabFloat() == nil {
		shown -= m.dockCardRows() // the strip's card is over these
	}
	rows := slices.Clone(m.tabRows(max(shown, 0)))
	for _, row := range rows {
		text := strings.TrimRight(ansi.Strip(row), " ")
		view.Rows = append(view.Rows, grab.Row{Text: text, Wrapped: ansi.StringWidth(text) >= view.Cols})
	}
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats} {
		for _, t := range list {
			if t.ID == m.termID() {
				view.Agent = hasClaude(t) || otherAgent(t)
			}
			if t.Branch != "" && !slices.Contains(view.Branches, t.Branch) {
				view.Branches = append(view.Branches, t.Branch)
			}
		}
	}
	things := view.Things()
	if len(things) == 0 {
		m.notice = nothingToGrab
		return
	}
	letters, of := lettersFor(things)
	g := &grabbing{tab: m.termID(), w: w, h: h, marks: map[int][]grabMark{}, texts: map[string]string{}, of: of}
	for i, row := range rows {
		rows[i] = dimWith(row, behindDim, m.theme) + "\x1b[m"
	}
	colours, used := grabColours(m.theme), map[int][]int{}
	for _, t := range things {
		letter := letters[t.Text]
		if letter == "" {
			continue
		}
		g.texts[letter] = t.Text
		c := freeColour(t.Parts, used, len(colours))
		for _, p := range t.Parts {
			used[p.Row] = append(used[p.Row], c)
			rows[p.Row] = lit(rows[p.Row], p, colours[c], m.theme)
		}
		first := t.Parts[0].Row
		g.marks[first] = append(g.marks[first], grabMark{letter, colours[c]})
	}
	g.rows = rows
	m.grab, m.mode = g, modeGrab
}

// lettersFor is the letter of each text in things, the lowest row's first and
// left to right along it, and how many texts there are. The same text twice
// has one letter.
func lettersFor(things []grab.Thing) (letters map[string]string, of int) {
	order := slices.Clone(things)
	slices.SortStableFunc(order, func(a, b grab.Thing) int { return b.Parts[0].Row - a.Parts[0].Row })
	letters = map[string]string{}
	seen := map[string]bool{}
	for _, t := range order {
		if seen[t.Text] {
			continue
		}
		if len(seen) < len(grabLetters) {
			letters[t.Text] = string(grabLetters[len(seen)])
		}
		seen[t.Text] = true
	}
	return letters, len(seen)
}

// freeColour is the first of n colours that nothing on parts' rows has yet, so
// two things on a row can be told apart.
func freeColour(parts []grab.Part, used map[int][]int, n int) int {
	most := 0
	for _, p := range parts {
		most = max(most, len(used[p.Row]))
	}
	for c := range n {
		if !slices.ContainsFunc(parts, func(p grab.Part) bool { return slices.Contains(used[p.Row], c) }) {
			return c
		}
	}
	return most % n // more things than colours: their order still tells
}

// lit is row with p's cells on a block of colour.
func lit(row string, p grab.Part, colour color.Color, t theme.Theme) string {
	text := ansi.Strip(ansi.Cut(row, p.From, p.To))
	return ansi.Cut(row, 0, p.From) + "\x1b[m" + onColour(t, colour).Render(text) + ansi.TruncateLeft(row, p.To, "")
}

func onColour(t theme.Theme, colour color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Background(colour).Foreground(t.Background).Bold(true)
}

// grabColours are the theme's symbol colours that can be told from purple,
// which only means a session needs the user, and from each other. There is always
// at least one.
func grabColours(t theme.Theme) []color.Color {
	const apart = 60
	var out []color.Color
	for _, i := range []int{6, 1, 4, 5, 3, 7, 2, 0} { // the ones furthest apart in the dark theme first
		c := t.Symbols[i]
		if c == nil || colourGap(c, t.NeedsYou) < apart ||
			slices.ContainsFunc(out, func(o color.Color) bool { return colourGap(c, o) < apart }) {
			continue
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		out = append(out, t.Focus)
	}
	return out
}

// colourGap is how far apart two colours are, 255 being all the way in one of
// red, green and blue.
func colourGap(a, b color.Color) int {
	r1, g1, b1, _ := a.RGBA()
	r2, g2, b2, _ := b.RGBA()
	gap := 0
	for _, d := range []int{int(r1>>8) - int(r2>>8), int(g1>>8) - int(g2>>8), int(b1>>8) - int(b2>>8)} {
		gap = max(gap, d, -d)
	}
	return gap
}

// grabKey is a key while the letters are up. None of them reaches the program.
func (m *Model) grabKey(k string) tea.Cmd {
	switch k {
	case "esc", "q":
		m.leaveGrab()
		return nil
	case "+", "shift++", "shift+=":
		m.grab.save = !m.grab.save
		return nil
	case m.keymap.Prefix():
		m.leaveGrab() // or the key after it would take something
		return m.startPrefix()
	}
	if after, ok := strings.CutPrefix(k, "shift+"); ok && len(after) == 1 {
		k = strings.ToUpper(after)
	}
	letter := strings.ToLower(k)
	if len(k) != 1 || letter < "a" || letter > "z" {
		return nil
	}
	text, ok := m.grab.texts[letter]
	if !ok {
		m.notice = "Nothing has the letter " + letter
		return nil
	}
	save := m.grab.save
	m.leaveGrab()
	if save {
		return m.saveCommandForm(text)
	}
	if k == letter {
		m.copySaying(text, "", "Copied "+ansi.Truncate(text, 60, "…"))
		return nil
	}
	m.typeGrabbed(text)
	return nil
}

// typeGrabbed types text into the focused terminal, without Enter, and leaves
// the keys there for what the user types next.
func (m *Model) typeGrabbed(text string) {
	if m.keysNowhere() {
		return
	}
	m.toLive()
	if m.shell.float == nil {
		m.Focus(BlockTerminal)
		m.dockLeave()
	}
	m.toProgram("", protocol.Message{Type: protocol.TypePaste, Text: text})
	if m.openTabFloat() != nil {
		m.drafts(tea.PasteMsg{Content: text}) // the float stays while it's unsent
	}
	m.nowTyping("")
}

// leaveGrab takes the letters away. The view stays where it was, scrolled back
// or live.
func (m *Model) leaveGrab() {
	m.grab = nil
	if m.mode == modeGrab {
		m.mode = modeTab
	}
}

// syncGrab takes the letters away, after every update, once what they're on
// isn't what's there: another terminal, or another size.
func (m *Model) syncGrab() {
	if m.grab == nil && m.mode != modeGrab {
		return
	}
	g := m.grab
	w, h := m.termArea()
	if g == nil || m.mode != modeGrab || g.tab != m.termID() || g.w != w || g.h != h {
		m.leaveGrab()
	}
}

// grabGone follows msg, which came while the letters were up. When they went
// by themselves, the next letter would go to whatever has the keys now, so
// the user's typing stops.
func (m *Model) grabGone(msg tea.Msg) {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg:
		return // the user's own doing
	}
	// What's held for a session that's still here goes to it after a pause, and
	// a letter never should.
	switch {
	case m.grab != nil:
	case m.stoppedAt.IsZero() || strings.HasPrefix(m.notice, "Copying stopped"):
		m.stopTyping("The letters went: the session changed")
	default:
		m.stopped.tab = "" // the bar says already what took them
	}
}

// grabLayers is layers with the letters over them, each row's ending just left
// of the terminal's text. With no room there they go over the row's start.
func (m *Model) grabLayers(layers []*lipgloss.Layer) []*lipgloss.Layer {
	if m.grab == nil {
		return layers
	}
	x, y := m.termOrigin()
	for row := range m.grab.rows {
		marks, text := m.grab.marks[row], ""
		if len(marks) == 0 {
			continue
		}
		for _, mark := range marks {
			text += onColour(m.theme, mark.colour).Render(mark.letter)
		}
		layers = append(layers, lipgloss.NewLayer(text).X(max(x+m.gutter-len(marks), 0)).Y(y+row).Z(1))
	}
	return layers
}

// grabSays is the bottom bar's name for the mode, with how many things have no
// letter.
func (m *Model) grabSays() string {
	if m.grab.save {
		return "Save a command by letter"
	}
	if n := len(m.grab.texts); n < m.grab.of {
		return "Copy by letter · " + strconv.Itoa(n) + " of " + strconv.Itoa(m.grab.of) + ", the lowest"
	}
	return "Copy by letter"
}

func (m *Model) grabHints() []Hint {
	if m.grab != nil && m.grab.save {
		return []Hint{{Key: "a-z", Label: "save as a command"}, {Key: "+", Label: "copy instead", Press: "+"}, {Key: "esc", Label: "leave", Press: "esc"}}
	}
	return []Hint{{Key: "a-z", Label: "copy"}, {Key: "A-Z", Label: "type it in"}, {Key: "+", Label: "save as a command", Press: "+"}, {Key: "esc", Label: "leave", Press: "esc"}}
}
