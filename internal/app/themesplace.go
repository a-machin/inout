package app

// This file is the list of themes as a part of the settings place: the room
// it's drawn in, what a click there does, and the strip while the settings are
// moved aside. themesFollow decides when the window wears a preview.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/theme"
)

func init() {
	for _, key := range []string{"theme", lightKey, darkKey} {
		placeEditors[key] = func(m *Model, project string) placeEditor {
			return &themesEditor{m: m, key: key}
		}
	}
}

// themesEditor chooses the theme for one of the theme's rows.
type themesEditor struct {
	m    *Model
	key  string
	idle themesPop // the list as it shows before it's gone into
}

func (e *themesEditor) Took(m *Model) {
	l := m.themesListed()
	e.idle = themesPop{key: e.key, all: l.all, lines: l.lines, dropList: dropList{sel: max(themeAt(l.all, m.themeOf(e.key)), 0)}}
}

func (e *themesEditor) Items() []placeItem  { return nil }
func (e *themesEditor) Goto(*Model, string) {}
func (e *themesEditor) Fills() bool         { return true }
func (e *themesEditor) Needs() int          { return themesLeastH }

func (e *themesEditor) Hints(m *Model) []Hint {
	if m.themes == nil {
		return nil // it's only just been gone into, and the list comes at the end of the Update
	}
	return m.themesHints()
}

func (e *themesEditor) Unsaved() string {
	switch p := e.m.themes; {
	case p == nil || !p.unsaved():
		return ""
	case p.name != nil:
		return "The name you're typing"
	}
	return "The theme you're changing"
}

// themeOf is the theme that key, one of the theme's rows, has.
func (m *Model) themeOf(key string) string {
	if c := m.set.Theme; c.Pair() && key != "theme" {
		return c.For(key == lightKey)
	}
	return m.look.id
}

// themesFor is the row of the theme's that has been gone into, "" for none.
func (m *Model) themesFor() string {
	if !m.placeShowing() || !m.settingsPage.inside {
		return ""
	}
	if r, ok := m.settingsPage.row(); ok && r.listsThemes() {
		return r.key
	}
	return ""
}

// themesUp reports whether the list has the keys.
func (m *Model) themesUp() bool { return m.themes != nil && !m.themes.away }

// themesFollow has the list up while a row of the theme's has been gone into,
// and the window in the colours it shows. It runs after every message, so
// however the row or the place is left, the theme in use comes back.
func (m *Model) themesFollow() tea.Cmd {
	key, p := m.themesFor(), m.themes
	if p == nil && key == "" {
		return nil
	}
	if key == "" {
		if m.placeShowing() && !p.away && !m.themesRowThere(p.key) {
			m.themesRowAgain() // the row went, and not by being left
			if key = m.themesFor(); key != "" {
				p.key = key // the same list, with what it said
			}
		}
	}
	if key == "" {
		kept := p.away || !m.placeShowing()
		if p.away = true; !kept || !p.unsaved() && !p.waiting {
			m.themes = nil
		}
		m.themesTakeOff(p)
		return nil
	}
	if p == nil || p.key != key && !p.unsaved() {
		if p != nil {
			m.themesTakeOff(p)
		}
		p = &themesPop{dropList: newDropList(m.set.Vim), base: m.theme, key: key}
		m.themes = p
		m.themesRead(m.themeOf(key))
	}
	p.key, p.away = key, false
	m.themesShown = 1
	if r := m.themesRoomAt(); r.H > 0 {
		m.themesShown = themesListH(r.W, r.H)
	}
	m.themesClamp()
	show := p.base // too small to show it's a preview
	if p.fits = m.themesFit(); p.fits {
		show = p.themeShown()
	}
	return m.themesWear(p, show)
}

func (m *Model) themesRowThere(key string) bool {
	return slices.ContainsFunc(m.settingsPage.rows, func(r settingRow) bool { return r.project == "" && r.key == key })
}

// themesRowAgain goes into the row there is now for the theme in use.
func (m *Model) themesRowAgain() {
	key, said := m.themesRow(), m.settingsPage.said // why a change wasn't saved, it may be
	defer func() { m.settingsPage.said = said }()
	m.placeGroup("Look")
	if m.placeSelect(settingRow{key: key}.id()) {
		m.placeInto()
		m.placeScroll()
	}
}

// themesRow is the row that has the theme in use.
func (m *Model) themesRow() string {
	switch {
	case !m.set.Theme.Pair():
		return "theme"
	case m.light:
		return lightKey
	}
	return darkKey
}

// themesWear puts the window in t. What's slow to draw again waits until it
// has stayed.
func (m *Model) themesWear(p *themesPop, t theme.Theme) tea.Cmd {
	if t == m.theme {
		return nil
	}
	m.theme, p.wore = t, true
	p.moves++
	moves := p.moves
	return tea.Tick(themesSettle, func(time.Time) tea.Msg { return themeSettledMsg{moves} })
}

// themesTakeOff has the window in the theme in use again, all of it at once.
func (m *Model) themesTakeOff(p *themesPop) {
	if m.theme != p.base || p.wore {
		m.theme, p.wore = p.base, false
		m.dropDrawn()
	}
}

// openThemes opens the place on the theme in use, and closes it when that's
// what it shows.
func (m *Model) openThemes() tea.Cmd {
	if m.themesFor() != "" {
		return m.CloseFloat()
	}
	cmd := m.openPlaceOn(settingRow{key: m.themesRow()}.id(), true)
	return tea.Batch(cmd, m.themesFollow())
}

// themesRoomAt is the room the list has, from the place's top left.
func (m *Model) themesRoomAt() Rect {
	if m.settingsPage.aside {
		return Rect{}
	}
	return m.placeLayout().editor(m)
}

// themesFit reports whether there's room to show what the keys do.
func (m *Model) themesFit() bool {
	if m.settingsPage.aside {
		return true
	}
	r := m.themesRoomAt()
	return r.W >= themesLeast && r.H >= themesLeastH
}

// themesFeet is how many lines are under the list in a room w by h: the rule,
// the sample, the note, and with room for them the words to click.
func themesFeet(w, h int) int {
	if h < themesLeastH+7 {
		return 4
	}
	return 9
}

func themesListH(w, h int) int { return max(h-themesFeet(w, h), 1) }

// themesRoom is what's drawn in the list's room.
type themesRoom struct {
	lines  []detailLine
	x, y   int
	cursor bool
}

func (e *themesEditor) room(m *Model, w, h int) (d themesRoom) {
	t := m.theme
	plain := lipgloss.NewStyle()
	text, muted := plain.Foreground(t.Text), plain.Foreground(t.Muted)
	add := func(s string, hits ...placeHit) { d.lines = append(d.lines, detailLine{s, hits}) }
	p := m.themes
	if !m.themesUp() || p.key != e.key {
		p = nil
	}
	if p == nil {
		if h < themesLeastH {
			if len(e.idle.all) == 0 {
				return d
			}
			now := "◉ " + e.idle.all[e.idle.sel].Name
			more := " · " + strconv.Itoa(len(e.idle.all)-1) + " others, ⏎ to see them"
			add(plain.Foreground(t.Focus).Bold(true).Render(now)+muted.Render(more), placeHit{0, ansi.StringWidth(now + more), func(*Model) tea.Cmd { return nil }})
			return d
		}
		p = &e.idle
	} else if !m.themesFit() {
		for _, l := range noteLines("Make the window bigger to see the themes.", w, min(h, 2)) {
			add(muted.Render(l))
		}
		return d
	}
	note := func(s string, n int) {
		for _, l := range noteLines(s, w, n) {
			add(text.Render(l))
		}
	}
	// words are what the keys do, to click. They go only where there's room.
	words := func(all ...themeWord) {
		row, hits := "", []placeHit(nil)
		for _, one := range all {
			label := " " + one.label + " "
			at := ansi.StringWidth(row)
			if at > 0 && at+ansi.StringWidth(label) > w {
				add(row, hits...)
				row, hits, at = "", nil, 0
			}
			hits = append(hits, placeHit{at, ansi.StringWidth(label), func(m *Model) tea.Cmd {
				if one.key == "esc" && m.escStops(m.themesField()) {
					m.themesKey("esc", "") // which only stops the typing
				}
				cmd, back := m.themesKey(one.key, "")
				if back {
					m.settingsPage.inside = false
				}
				return cmd
			}})
			row += plain.Background(t.Button).Foreground(t.Text).Render(label) + " "
		}
		add(row, hits...)
	}
	switch {
	case p.name != nil:
		title, rows, notes := m.themeNameRows(w)
		add(text.Bold(true).Render(strings.TrimSpace(title)))
		add("")
		_, at := settingsInputView(p.name.input, w)
		d.x, d.y, d.cursor = at, len(d.lines)+1, true
		for _, r := range rows {
			add(r)
		}
		add("")
		note(notes, 3)
		if h >= len(d.lines)+2 {
			add("")
			words(themeWord{"Save", "enter"}, themeWord{"Cancel", "esc"})
		}
	case p.edit != nil:
		e := p.edit
		title, rows, notes := m.themeEditRows(w)
		tall := h >= themesLeastH+5
		if tall {
			add(text.Bold(true).Render(strings.TrimSpace(title)))
			add("")
		}
		first := len(d.lines)
		if e.input != nil {
			_, at := settingsInputView(e.input, hexW)
			d.x, d.y, d.cursor = keyLabelW+3+at, first+e.sel, true
		}
		for i, r := range rows {
			var hits []placeHit
			if spot := m.themeEditSpot(i); spot > 0 {
				click := func(x int) func(*Model) tea.Cmd {
					return func(m *Model) tea.Cmd { m.themeEditClick(x, i); return nil }
				}
				hits = append(hits, placeHit{0, spot, click(0)})
				for x := spot; x < w; x++ {
					hits = append(hits, placeHit{x, 1, click(x)})
				}
			}
			add(r, hits...)
		}
		if !tall {
			note(notes, max(h-len(d.lines), 1))
			break
		}
		add("")
		note(notes, 3)
		if h < len(d.lines)+2 {
			break
		}
		add("")
		all := []themeWord{{"Type a colour", "enter"}}
		if e.draft.Changed("") {
			all = append([]themeWord{{"Save", "s"}}, all...)
		}
		if k := e.key(); len(e.alike[k]) > 0 || e.drawn[k] != e.draft.Colour(k) {
			all = append(all, themeWord{"Fix it", "f"})
		}
		if e.draft.Changed(e.key()) {
			all = append(all, themeWord{"Put it back", "r"})
		}
		back := "Back"
		if e.draft.Changed("") {
			back = "Cancel"
		}
		words(append(all, themeWord{back, "esc"})...)
	default:
		if len(p.all) == 0 {
			return d
		}
		idle := p == &e.idle
		shown := themesListH(w, h)
		top := p.top
		if idle {
			top = themesTop(p, shown)
		}
		m.themesRows(p, top, w, shown, idle, add)
		for len(d.lines) < shown {
			add("")
		}
		more := moreThemes("↑", p.lines[:top]) + moreThemes("↓", p.lines[min(top+shown, len(p.lines)):])
		line := plain.Foreground(t.Border)
		add(line.Render(strings.Repeat(t.Edge.Top, max(w-ansi.StringWidth(more), 0))) + muted.Render(more))
		add(ansi.Truncate(m.themeSample(plain), w, ""))
		if idle {
			note("Go into it to try one on this window.", 2)
			break
		}
		note(m.themesNote(), 2)
		if themesFeet(w, h) == 4 {
			break
		}
		add("")
		r := p.all[p.sel]
		var all []themeWord
		switch {
		case p.deleting:
			all = []themeWord{{"Delete it", "y"}, {"Keep it", "esc"}}
		case r.err != nil:
			all = []themeWord{{"Delete", "x"}, {"Paste one", "p"}}
		default:
			all = []themeWord{{"Use it", "enter"}, {"Change its colours", "c"}, {"Copy", "y"}, {"Paste one", "p"}, {"Use in " + r.mode() + " mode", "a"}}
			if r.Own {
				all = append(all, themeWord{"Rename", "r"}, themeWord{"Delete", "x"})
			}
		}
		words(all...)
	}
	return d
}

// themeWord is something to click, and the key it stands for.
type themeWord struct{ label, key string }

// themesTop is where the list starts so that the selected theme is in view.
func themesTop(p *themesPop, shown int) int {
	at := slices.IndexFunc(p.lines, func(l themeLine) bool { return l.row == p.sel })
	first := at
	if at > 0 && p.lines[at-1].row < 0 && shown > 1 {
		first--
	}
	top := max(min(p.top, first), at-shown+1)
	return max(min(top, len(p.lines)-shown), 0)
}

// themesRows are the lines of the list that show.
func (m *Model) themesRows(p *themesPop, top, w, shown int, idle bool, add func(string, ...placeHit)) {
	t := m.theme
	base := lipgloss.NewStyle()
	nameW := w - 2*len(theme.KeyNames()) - 1
	for _, l := range p.lines[top:min(top+shown, len(p.lines))] {
		if l.row < 0 {
			add(base.Foreground(t.Muted).Bold(true).Render(l.heading))
			continue
		}
		r, bg := p.all[l.row], base
		if l.row == p.sel && !idle {
			bg = base.Background(t.Selected)
		}
		mark := "  "
		if c := m.set.Theme; r.ID == m.themeOf(p.key) || p.key == "theme" && c.Pair() && (r.ID == c.Light || r.ID == c.Dark) {
			mark = "✓ "
		}
		words := bg.Foreground(t.Text)
		if r.err != nil {
			words = bg.Foreground(t.Muted)
		}
		name := ansi.Truncate(mark+r.Name, nameW, "…")
		row := words.Render(name + strings.Repeat(" ", max(nameW+1-ansi.StringWidth(name), 0)))
		if r.err != nil {
			row += bg.Foreground(t.Red).Render("can't be read")
		}
		for _, c := range r.strip {
			row += bg.Foreground(c).Render("██")
		}
		add(fitStyled(row, w, bg), placeHit{0, w, func(m *Model) tea.Cmd { m.themesPick(l.row); return nil }})
	}
}

// themesPick is a click on theme i: it shows, and clicked again it's kept.
func (m *Model) themesPick(i int) {
	p := m.themes
	switch {
	case p == nil || p.waiting || i >= len(p.all):
	case p.deleting:
		p.deleting = false
	case i == p.sel && p.tried:
		m.themeKeep()
	default:
		p.sel = i
	}
	if p != nil {
		p.tried = true
	}
}

func (e *themesEditor) View(m *Model, w, h int) string {
	var out []string
	for _, l := range e.room(m, w, h).lines {
		out = append(out, l.text)
	}
	return strings.Join(out, "\n")
}

func (e *themesEditor) Cursor(m *Model) (x, y int, ok bool) {
	r := m.themesRoomAt()
	d := e.room(m, r.W, r.H)
	return d.x, d.y, d.cursor
}

// hitAt is what's to click at x, y of the room.
func (e *themesEditor) hitAt(m *Model, x, y int) (placeHit, bool) {
	r := m.themesRoomAt()
	if lines := e.room(m, r.W, r.H).lines; y >= 0 && y < len(lines) {
		for _, h := range lines[y].hits {
			if x >= h.x && x < h.x+h.w {
				return h, true
			}
		}
	}
	return placeHit{}, false
}

// hitAsDrawn is hitAt for a press, by what was on screen before the press itself
// went into the editor and gave it more room.
func (m *Model) hitAsDrawn(hitAt func(m *Model, x, y int) (placeHit, bool), x, y int) (placeHit, bool) {
	p := m.settingsPage
	if p.entering {
		p.inside = false
		defer func() { p.inside = true }()
	}
	return hitAt(m, x, y)
}

func (e *themesEditor) Hover(m *Model, x, y int) hoverSpot {
	h, ok := e.hitAt(m, x, y)
	if !ok || m.themesUp() && m.themes.name == nil && m.themes.edit != nil && h.w == 1 {
		return hoverSpot{} // lighting a colour would change it
	}
	if w := m.themesRoomAt().W; h.w == w { // a theme, less its colours
		h.w = max(w-2*len(theme.KeyNames())-1, 1)
	}
	return rowSpot(h.x, y, h.w)
}

func (e *themesEditor) Mouse(m *Model, b BlockMouse) tea.Cmd {
	if b.Kind != MousePress || b.Button != tea.MouseLeft {
		return nil
	}
	hit, ok := m.hitAsDrawn(e.hitAt, b.X, b.Y) // by what's drawn, before the list comes up
	was := m.themesUp()
	cmd := m.themesFollow()
	p := m.themes
	if p == nil || p.waiting {
		return cmd
	}
	if was && !m.themesFit() {
		return cmd
	}
	m.settingsPage.said, m.settingsPage.leaving, p.said = "", false, ""
	if !ok {
		p.deleting = false
		if p.edit != nil {
			p.edit.leaving = false
		}
		return cmd
	}
	return tea.Batch(cmd, hit.do(m))
}

// Wheel moves through the list.
func (e *themesEditor) Wheel(m *Model, delta int) {
	p := m.themes
	if !m.themesUp() || !m.themesFit() || p.name != nil || p.edit != nil || p.deleting || p.waiting {
		return
	}
	p.said, p.tried = "", true
	p.sel += max(min(delta, 1), -1)
	m.themesClamp()
}

func (e *themesEditor) Paste(m *Model, text string) {
	if m.themesUp() {
		m.themesPaste(text)
	}
}

func (e *themesEditor) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name := k.String()
	follow := m.themesFollow() // it may have been gone into just now
	if m.themes == nil {
		return false, follow
	}
	typing := m.themesField() != nil
	if m.windowKey(name) && !(typing && name != m.keymap.Prefix()) {
		return false, follow
	}
	if name == "ctrl+z" && !typing && !m.themes.deleting && !m.themes.waiting {
		m.themes.said = "" // it may say what's being undone
		m.editorUndo(e.Unsaved())
		return true, follow
	}
	m.themes.tried = true
	cmd, back := m.themesKey(name, k.Text)
	return !back, tea.Batch(follow, cmd)
}

// themesField is the text box that has the keys, or nil.
func (m *Model) themesField() *Input {
	switch p := m.themes; {
	case !m.themesUp():
	case p.name != nil:
		return p.name.input
	case p.edit != nil:
		return p.edit.input
	}
	return nil
}

// Strip is the list with the settings moved aside: the theme and its colours,
// the ones beside it, and what there is to know. While its colours are being
// changed it's the selected one with its dial.
func (e *themesEditor) Strip(m *Model, w int) []string {
	p, t := m.themes, m.theme
	if !m.themesUp() {
		return nil
	}
	plain := lipgloss.NewStyle()
	text, muted := plain.Foreground(t.Text), plain.Foreground(t.Muted)
	if ed := p.edit; ed != nil {
		k := ed.key()
		return []string{
			" " + text.Bold(true).Render(strings.TrimSpace(ed.title)) + muted.Render("  "+keyLabels[k][0]+"  ") + ed.strip[ed.sel].Render("██") + text.Render(" "+ed.draft.Colour(k)),
			" " + ed.dials.rows(t, max(w-2, 1))[ed.dials.on],
			" " + text.Render(ansi.Truncate(m.themeEditNote(), max(w-2, 1), "…")),
		}
	}
	r := p.all[p.sel]
	place := strconv.Itoa(p.sel+1) + " of " + strconv.Itoa(len(p.all)) + " "
	name := " " + text.Bold(true).Render(r.Name) + "  "
	for _, c := range r.strip {
		name += plain.Foreground(c).Render("██")
	}
	row := ""
	for _, c := range m.themesStripChoices(w) {
		row += c.text
	}
	return []string{
		fitStyled(name, max(w-len(place), 0), plain) + muted.Render(place),
		"   " + row,
		"   " + text.Render(ansi.Truncate(m.themesNote(), max(w-4, 1), "…")),
	}
}

// themesStripChoices is the themes side by side, from the one before the
// selected one.
func (m *Model) themesStripChoices(w int) (out []stripChoice) {
	p, t := m.themes, m.theme
	x := 3
	for i := max(p.sel-1, 0); i < len(p.all); i++ {
		dot, style := "○ ", lipgloss.NewStyle().Foreground(t.Text)
		if i == p.sel {
			dot, style = "◉ ", lipgloss.NewStyle().Foreground(t.Focus).Bold(true)
		}
		label := dot + ansi.Truncate(p.all[i].Name, 24, "…")
		n := ansi.StringWidth(label)
		if x+n > w {
			break
		}
		out = append(out, stripChoice{style.Render(label) + "    ", placeHit{x, n, func(m *Model) tea.Cmd {
			m.themes.said = ""
			m.themesPick(i)
			return nil
		}}})
		x += n + 4
	}
	return out
}

func (e *themesEditor) StripHit(m *Model, w, x, y int) (placeHit, bool) {
	p := m.themes
	switch {
	case !m.themesUp() || y != 1:
	case p.edit != nil:
		if i := p.edit.dials.cellAt(x - 1); i >= 0 {
			return placeHit{x, 1, func(m *Model) tea.Cmd {
				m.themeEditClick(x-1, len(theme.KeyNames())+1+p.edit.dials.on)
				return nil
			}}, true
		}
	default:
		for _, c := range m.themesStripChoices(w) {
			if x >= c.x && x < c.x+c.w {
				return c.placeHit, true
			}
		}
	}
	return placeHit{}, false
}
