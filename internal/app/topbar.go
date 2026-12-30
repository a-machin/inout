package app

// This file is the top bar: the app's name, then buttons for what's used from
// anywhere. What waits on A isn't here, as the bottom bar says that.

import (
	"image/color"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
)

// topButton is a button in the top bar: its mark, what it's called and its
// key. on is that what it opens is open now.
type topButton struct {
	name       string
	mark, text string
	key        string
	fg         color.Color // the mark's and the text's, nil for plain text
	on         bool
	press      func(m *Model) tea.Cmd
	x, w       int // where topButtons put it
}

// The palette's button is as wide as a search field, given the room.
const (
	paletteButtonMax = 44
	topGap           = 1 // between two buttons
)

// topShown reports whether the top bar shows.
func (m *Model) topShown() bool { return m.shellLayout().Top.H > 0 }

// topButtons are the bar's buttons where they go in w columns, the last of
// them against the right edge. Short of room they lose their words first, then
// the ones that have a row or key elsewhere go, then the keys on the rest.
func (m *Model) topButtons(w int) []topButton {
	atWork := m.sessionsWorking()
	for level := 0; ; level++ {
		left, right := m.topButtonsAt(level, atWork)
		used := ansi.StringWidth(topLogoText) + 1
		for _, b := range append(slices.Clone(left), right...) {
			used += b.width() + topGap
		}
		if used > w && level < topLevels {
			continue
		}
		left, right, used = m.topSettings(left, right, w-used, used)
		// What's spare goes to the palette, the last at the left.
		p := &left[len(left)-1]
		if grow := min(w-used, paletteButtonMax-p.width()); level == 0 && grow > 0 {
			p.text += strings.Repeat(" ", grow)
		}
		x := ansi.StringWidth(topLogoText) + 1
		for i := range left {
			left[i].x, left[i].w = x, left[i].width()
			x += left[i].w + topGap
		}
		x = w
		for i := len(right) - 1; i >= 0; i-- {
			right[i].w = right[i].width()
			x -= right[i].w
			right[i].x = x
			x -= topGap
		}
		return append(left, right...)
	}
}

// topSettings is the bar with Settings beside Help, in the cells spare once
// everything else is where it goes, so that nothing moves for it. With too
// few, Search has fewer words, then none, before Settings is left out.
func (m *Model) topSettings(left, right []topButton, spare, used int) (l, r []topButton, now int) {
	b := topButton{name: "settings", on: m.placeShowing(), press: func(m *Model) tea.Cmd {
		if m.placeShowing() {
			return m.CloseFloat()
		}
		return m.do(keys.Settings)
	}}
	mark, key := "⚙", m.rowKey(keys.Settings)
	if m.files.settings.Err() != nil {
		mark, b.fg = "!", m.theme.Red // as its row has it
	}
	at := slices.IndexFunc(right, func(b topButton) bool { return b.name == "notifications" }) + 1
	search := &left[len(left)-1]
	short := []string{"Search", ""}
	if search.text == "Search" {
		short = short[1:]
	}
	for whole := search.text; ; short = short[1:] {
		for _, as := range [][2]string{{" Settings", key}, {" Settings", ""}, {"", key}, {"", ""}} {
			b.mark, b.text, b.key = mark, strings.TrimSpace(as[0]), as[1]
			if n := b.width() + topGap; n <= spare {
				return left, slices.Insert(right, at, b), used + n
			}
		}
		was := search.width()
		if len(short) == 0 {
			search.text = whole
			return left, right, used + search.width() - was
		}
		search.text = short[0]
		was -= search.width()
		spare, used = spare+was, used-was
	}
}

// topLevels is how many times the bar can shrink.
const topLevels = 6

func (m *Model) topButtonsAt(level, atWork int) (left, right []topButton) {
	page, up := m.pageShowing()
	do := func(a keys.Action) func(*Model) tea.Cmd { return func(m *Model) tea.Cmd { return m.do(a) } }
	overview := topButton{name: "overview", mark: "▦", text: "Overview", key: m.rowKey(keys.Overview), press: do(keys.Overview),
		on: up && page == lrOverview}
	catchUp := topButton{name: "catchup", mark: "◎", text: "Catch me up", key: m.rowKey(keys.CatchUp), press: do(keys.CatchUp),
		on: up && page == lrCatchUp}
	been := m.beenAway()
	if been != "" {
		catchUp.text = been
	}
	palette := topButton{name: "palette", mark: "⌕", text: "Search or run a command", key: shortKey(paletteKeys(m.keymap)[0]), on: m.paletteUp(),
		press: func(m *Model) tea.Cmd {
			if m.paletteUp() {
				return m.CloseFloat()
			}
			return m.do(keys.Palette)
		}}
	count := topButton{name: "working", mark: working, text: plural(atWork, "session") + " working", fg: m.theme.Working, press: (*Model).openWorking}
	notes := topButton{name: "notifications", mark: "🔔", text: "Notifications", key: m.rowKey(keys.Notifications), press: do(keys.Notifications),
		on: m.notesShowing()}
	if n := m.notesUnread(); n > 0 {
		notes.text = strconv.Itoa(n) + " new"
	}
	help := topButton{name: "help", text: "Help", key: shortKey(m.keymap.KeyFor(keys.Help)), on: m.helpUp(),
		press: func(m *Model) tea.Cmd {
			if m.helpUp() {
				return m.CloseFloat()
			}
			return m.do(keys.Help)
		}}
	if level >= 1 {
		count.text = strconv.Itoa(atWork) + " working"
		palette.text = "Search"
		if notes.text == "Notifications" {
			notes.text = ""
		}
	}
	left = []topButton{overview, catchUp, palette}
	if level >= 2 && been == "" {
		left = []topButton{overview, palette}
	}
	if atWork > 0 && level < 3 {
		right = append(right, count)
	}
	right = append(right, notes)
	if level < 4 {
		right = append(right, help)
	}
	if level >= 5 {
		right[len(right)-1].key = ""
	}
	if level >= 6 {
		for i := range left {
			left[i].key = ""
		}
	}
	return left, right
}

// openWorking opens the overview on the sessions at work, and closes it when
// that's what shows.
func (m *Model) openWorking() tea.Cmd {
	if p, ok := m.shell.float.(*overviewPage); ok {
		if m.overviewFilter == overviewWorking {
			return m.CloseFloat()
		}
		p.lend(m)
		return nil
	}
	cmd := m.openOverview()
	if p, ok := m.shell.float.(*overviewPage); ok {
		p.lend(m)
	}
	return cmd
}

// words is the button's text before its key.
func (b topButton) words() string {
	if b.mark == "" || b.text == "" {
		return b.mark + b.text
	}
	return b.mark + " " + b.text
}

func (b topButton) width() int {
	w := ansi.StringWidth(b.words()) + 2
	if b.key != "" {
		w += ansi.StringWidth(b.key) + 2
	}
	return w
}

func (b topButton) draw(m *Model) string {
	bg, fg := m.theme.Button, b.fg
	if fg == nil {
		fg = m.theme.Text
	}
	if b.on {
		bg, fg = m.theme.Open, m.theme.Focus
	}
	return m.button(b.words(), b.key, fg, bg, b.on)
}

// button is a button: its words, then its key on a cap of its own.
func (m *Model) button(words, key string, fg, bg color.Color, bold bool) string {
	s := lipgloss.NewStyle().Foreground(fg).Background(bg).Bold(bold).Render(" " + words + " ")
	if key == "" {
		return s
	}
	return s + m.keyCap(key)
}

// keyCap is a key as every button shows it.
func (m *Model) keyCap(key string) string {
	return lipgloss.NewStyle().Foreground(m.theme.Focus).Background(m.theme.KeyCap).Render(" " + key + " ")
}

// topLogoText is the app's mark and name.
const topLogoText = " ⇄  InOut "

func (m *Model) topLogo() string {
	mark := lipgloss.NewStyle().Foreground(m.theme.Background).Background(m.theme.Focus).Bold(true).Render(" ⇄ ")
	return mark + lipgloss.NewStyle().Foreground(m.theme.Text).Background(m.theme.Bar).Bold(true).Render(" InOut ")
}

// topRow is the top bar as drawn, w wide.
func (m *Model) topRow(w int) string {
	bar := lipgloss.NewStyle().Background(m.theme.Bar)
	out, x := m.topLogo(), ansi.StringWidth(topLogoText)
	for _, b := range m.topButtons(w) {
		out += bar.Render(strings.Repeat(" ", max(b.x-x, 0))) + b.draw(m)
		x = b.x + b.w
	}
	return m.spin(fitStyled(out, w, bar))
}

// topButtonAt is the button drawn at window column x of the top bar.
func (m *Model) topButtonAt(x int) (topButton, bool) {
	for _, b := range m.topButtons(m.shellLayout().Top.W) {
		if x >= b.x && x < b.x+b.w {
			return b, true
		}
	}
	return topButton{}, false
}

// topPress is a press at c, and whether it was on the top bar. A button does
// what its key does. The keys stay where they were otherwise.
func (m *Model) topPress(c tea.MouseClickMsg) (tea.Cmd, bool) {
	if !within(m.shellLayout().Top, c.X, c.Y) {
		return nil, false
	}
	switch m.mode {
	case modeTab, modeCopy, modePrefix:
	default:
		return nil, true // a rename waits for its keys
	}
	b, ok := m.topButtonAt(c.X)
	if !ok || c.Button != tea.MouseLeft {
		return nil, true
	}
	m.leaveCopy()
	m.mode, m.popupShown = modeTab, false
	return b.press(m), true
}
