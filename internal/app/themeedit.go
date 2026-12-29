package app

// This file is changing a theme's seven key colours in the list of themes' room,
// each called by what it's for. What InOut works out from them shows in the
// window as they change, and nothing is written until they're saved.

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// themeEdit is a theme being changed.
type themeEdit struct {
	dropList // the key colours
	draft    *theme.Draft
	title    string
	dropped  []string // overrides that saving clears
	of       string   // the id of the theme it started as
	dials    colourDials
	input    *Input // the box a colour is typed in
	leaving  bool   // esc again drops the changes

	// What the colours come to, worked out as they change.
	now   theme.Resolved
	drawn map[string]string
	alike map[string][]string
	strip []lipgloss.Style
}

const (
	keyLabelW = 15 // a key colour's name
	hexW      = 9  // #rrggbb, and room for the cursor after it
)

// themeChange is c: the selected theme's colours.
func (m *Model) themeChange() {
	p := m.themes
	r := p.all[p.sel]
	switch {
	case r.err != nil:
		p.said = r.Name + " can't be changed here until its file is put right."
		return
	case m.themeDir() == "":
		p.said = "This window has no folder to keep a theme of yours in."
		return
	}
	d, err := theme.Edit(m.files.themes, r.ID)
	if err != nil {
		p.said = sentence(err.Error())
		return
	}
	title := " Change " + r.Name + " "
	if d.New {
		title = " Your copy of " + r.Name + " "
	}
	p.edit = &themeEdit{dropList: newDropList(m.set.Vim), draft: d, title: title, of: r.ID}
	p.edit.pick(0)
	m.themeWork()
}

func (e *themeEdit) key() string { return theme.KeyNames()[e.sel] }

// pick selects the key colour at i, with the dials on it.
func (e *themeEdit) pick(i int) {
	e.sel = max(min(i, len(theme.KeyNames())-1), 0)
	on := e.dials.on
	e.dials = newColourDials(e.draft.Colour(e.key()))
	e.dials.on = on
}

// themeWork works the theme out from the colours as they are, and shows it.
func (m *Model) themeWork() {
	e := m.themes.edit
	r, err := e.draft.Preview()
	if err != nil {
		m.themes.said = sentence(err.Error())
		return
	}
	e.dropped = e.draft.Dropped()
	e.now, e.drawn, e.alike, e.strip = r, theme.Keys(r.Theme), theme.Alike(r.Theme), nil
	for _, k := range theme.KeyNames() {
		e.strip = append(e.strip, lipgloss.NewStyle().Foreground(lipgloss.Color(e.drawn[k])))
	}
}

// themeEditKey is a key while the colours show.
func (m *Model) themeEditKey(k, text string) tea.Cmd {
	p, e := m.themes, m.themes.edit
	if e.input != nil {
		switch e.input.Feed(k, text) {
		case Accepted:
			m.themeTyped(e.input.Value())
		case Cancelled:
			e.input = nil
		}
		return nil
	}
	if k == "esc" && !e.prefixed {
		m.themeUnedit()
		return nil
	}
	e.leaving = false
	if !e.prefixed && !e.nav.Pending() {
		switch k {
		case "tab":
			e.dials.next(1)
			return nil
		case "shift+tab":
			e.dials.next(-1)
			return nil
		case "s":
			m.themeSave()
			return nil
		case "f":
			m.themeFix()
			return nil
		case "r":
			e.draft.Reset(e.key())
			e.pick(e.sel)
			m.themeWork()
			return nil
		case "space", " ":
			m.settingsPage.aside = !m.settingsPage.aside
			return nil
		case "ctrl+v", "super+v":
			return m.themeReadClipboard()
		}
	}
	was := e.sel
	e.side = func(right bool, count int) {
		if !right {
			count = -count
		}
		e.dials.turn(count)
		m.themeTurned()
	}
	n := len(theme.KeyNames())
	e.shown = func() int { return n }
	m.dropKey(&e.dropList, k, n, keys.Themes, func(int) {
		e.input = NewInput(e.draft.Colour(e.key()), m.set.Vim)
		m.settingsPage.aside = false
	}, m.themeUnedit)
	if p.edit != e {
		return nil
	}
	if e.sel != was {
		e.pick(e.sel)
	}
	return nil
}

// themeTurned takes the colour the dials are at.
func (m *Model) themeTurned() {
	e := m.themes.edit
	e.leaving = false
	e.draft.Set(e.key(), e.dials.hex())
	m.themeWork()
}

// themeTyped takes a colour typed or pasted. One that isn't leaves the box as
// it is.
func (m *Model) themeTyped(typed string) {
	e := m.themes.edit
	hex, err := theme.ReadColour(typed)
	if err != nil {
		m.themes.said = sentence(err.Error())
		return
	}
	e.input = nil
	e.draft.Set(e.key(), hex)
	e.pick(e.sel)
	m.themeWork()
}

// themeFix is f: the nearest colour to the selected one that can be read and
// isn't like another.
func (m *Model) themeFix() {
	e, k := m.themes.edit, m.themes.edit.key()
	to := e.drawn[k]
	if len(e.alike[k]) > 0 {
		near, ok := theme.Nearest(e.now.Theme, k)
		if !ok {
			m.themes.said = "Nothing near it works. Turn its hue or lightness further."
			return
		}
		to = near
	}
	if to == e.draft.Colour(k) {
		m.themes.said = "There's nothing wrong with this one."
		return
	}
	e.draft.Set(k, to)
	e.pick(e.sel)
	m.themeWork()
}

// themeUnedit is esc: back to the list, asking once when there are changes to
// lose.
func (m *Model) themeUnedit() {
	p, e := m.themes, m.themes.edit
	if e.input != nil {
		e.input = nil
		return
	}
	if e.draft.Changed("") && !e.leaving {
		e.leaving, m.settingsPage.aside = true, false
		return
	}
	p.edit = nil
}

// themeSave is s: a changed shipped theme asks for a name, and the person's
// own goes to its file.
func (m *Model) themeSave() {
	p, e := m.themes, m.themes.edit
	if !e.draft.Changed("") {
		p.said = "Nothing has changed yet."
		return
	}
	if e.draft.New {
		m.nameTheme(&themeName{title: "Name your theme", note: "It's a copy, so the one you started from stays as it was.", shows: &e.now.Theme, save: e.draft.Save, use: true}, e.draft.Name)
		return
	}
	draft := *e.draft
	m.themeWrite(func() (string, error) { return draft.Save("") }, func(string) string { return "Saved." })
}

// themeWrite has save write a theme, which the window then uses, and shows the
// list on it. One that's half of a pair stays that. said is given its name.
func (m *Model) themeWrite(save func() (id string, err error), said func(name string) string) {
	p, was, file, log := m.themes, m.set.Theme, m.settingsFile, m.settingsLog
	var id string
	var c settings.ThemeChoice
	var notSet error
	m.themesDo("Couldn't save it: ", func() (err error) {
		if id, err = save(); err != nil {
			return err
		}
		if c = was; !c.Pair() || c.Light != id && c.Dark != id {
			c = settings.NamedTheme(id)
		}
		notSet = makeSetting(file, log, "theme", c, nil)
		return nil
	}, func() {
		p.edit, p.name = nil, nil
		m.settingSaved(notSet)
		m.themesRead(id)
		p.said = said(theme.CleanName(themeNamed(m.files.themes, id)))
		switch {
		case m.set.Theme != c:
		case m.look.id == id:
			p.said += " It's what your windows use now."
		default:
			p.said += " It's for when your computer is " + map[bool]string{true: "light", false: "dark"}[c.Light == id] + "."
		}
	})
}

func (m *Model) themeEditHints() []Hint {
	e := m.themes.edit
	if e.input != nil {
		return m.fieldTyping(e.input, "set it")
	}
	esc := "back"
	if e.draft.Changed("") {
		esc = "cancel"
	}
	if m.settingsPage.aside && !e.leaving {
		return []Hint{{Key: m.sideKeys(), Label: strings.ToLower(dialNames[e.dials.on])}, {Key: "⇥", Label: strings.ToLower(dialNames[(e.dials.on+1)%dials]), Press: "tab"},
			{Key: m.dropMoves(), Label: "another colour"}, {Key: "space", Label: "bring settings back", Press: "space"}, {Key: "esc", Label: esc, Press: "esc"}}
	}
	if e.leaving {
		return []Hint{{Key: "s", Label: "save", Press: "s"}, {Key: "esc", Label: "drop the changes", Press: "esc"}}
	}
	out := []Hint{{Key: "⏎", Label: "type a colour", Press: "enter"}, {Key: m.sideKeys(), Label: strings.ToLower(dialNames[e.dials.on])},
		{Key: "⇥", Label: strings.ToLower(dialNames[(e.dials.on+1)%dials]), Press: "tab"}}
	if e.draft.Changed("") {
		out = append([]Hint{{Key: "s", Label: "save", Press: "s"}}, out...)
	}
	k := e.key()
	if len(e.alike[k]) > 0 || e.drawn[k] != e.draft.Colour(k) {
		out = append(out, Hint{Key: "f", Label: "fix", Press: "f"})
	}
	if e.draft.Changed(k) {
		out = append(out, Hint{Key: "r", Label: "put back", Press: "r"})
	}
	return append(out, Hint{Key: m.dropMoves(), Label: "move"}, Hint{Key: "space", Label: "see the window", Press: "space"}, Hint{Key: "esc", Label: esc, Press: "esc"})
}

// themeEditRows draws the key colours and the dials for the selected one.
func (m *Model) themeEditRows(inner int) (title string, rows []string, notes string) {
	e, t := m.themes.edit, m.theme
	for i, k := range theme.KeyNames() {
		bg := lipgloss.NewStyle()
		if i == e.sel {
			bg = lipgloss.NewStyle().Background(t.Selected)
		}
		words, muted := bg.Foreground(t.Text), bg.Foreground(t.Muted)
		label := keyLabels[k][0]
		row := words.Render(label+strings.Repeat(" ", keyLabelW-ansi.StringWidth(label))) + e.strip[i].Inherit(bg).Render("██") + bg.Render(" ")
		value := e.draft.Colour(k)
		if i == e.sel && e.input != nil {
			value, _ = settingsInputView(e.input, hexW)
		}
		row += words.Render(value + strings.Repeat(" ", max(hexW-ansi.StringWidth(value), 0)))
		switch {
		case len(e.alike[k]) > 0:
			row += words.Render("! too alike")
		case e.draft.Changed(k):
			row += muted.Render("changed")
		case e.drawn[k] != e.draft.Colour(k):
			row += muted.Render("shown " + e.drawn[k])
		}
		rows = append(rows, fitStyled(ansi.Truncate(row, inner, "…"), inner, bg))
	}
	rows = append(rows, "")
	return e.title, append(rows, e.dials.rows(t, inner)...), m.themeEditNote()
}

// themeEditNote is what to know about the selected colour, most needed first.
func (m *Model) themeEditNote() string {
	p, e := m.themes, m.themes.edit
	k := e.key()
	if e.leaving {
		return "Your changes aren't saved. s saves them, and esc again drops them."
	}
	if p.said != "" {
		return p.said
	}
	var out []string
	about := keyLabels[k][1]
	moved := e.drawn[k] != e.draft.Colour(k)
	if with := e.alike[k]; len(with) > 0 {
		if moved {
			out = append(out, "Shown as "+e.drawn[k]+" so it can be read.")
		}
		out = append(out, "It's hard to tell apart from \""+keyLabels[with[0]][0]+"\". f uses the nearest colour that isn't.")
		about = ""
	} else if moved {
		out = append(out, "Shown as "+e.drawn[k]+" so it can be read. f makes that the colour.")
	}
	if n := len(e.dropped); n > 0 && e.draft.Changed(k) {
		out = append(out, "Saving also clears "+strconv.Itoa(n)+" colours the file set to match the old one.")
	}
	if k == "background" && e.of == "dark" && e.draft.New {
		out = append(out, "InOut's Dark keeps your terminal's own background, and a copy has this one.")
	}
	if about != "" {
		out = append(out, about)
	}
	return strings.Join(out, " ")
}

// themeEditClick is a click in the box while the colours show: a colour is
// selected, its value typed over, and a dial put where it was clicked.
func (m *Model) themeEditClick(col, row int) {
	e := m.themes.edit
	n := len(theme.KeyNames())
	switch dial := row - n - 1; {
	case row >= 0 && row < n:
		e.leaving = false
		again := row == e.sel && e.input == nil && col >= keyLabelW
		e.input = nil
		if e.pick(row); again {
			e.input = NewInput(e.draft.Colour(e.key()), m.set.Vim)
		}
	case dial >= 0 && dial < dials:
		e.input = nil
		if i := e.dials.cellAt(col); i >= 0 {
			e.dials.put(dial, i)
			m.themeTurned()
		}
		e.dials.on = dial
	}
}

// themeEditSpot is how much of a row of the box lights under the pointer:
// its name, as lighting a colour would change it.
func (m *Model) themeEditSpot(row int) int {
	n := len(theme.KeyNames())
	switch {
	case row >= 0 && row < n:
		return keyLabelW
	case row > n && row <= n+dials:
		return dialLabelW
	}
	return 0
}

// sideKeys is how the bottom bar names ←/→.
func (m *Model) sideKeys() string {
	if m.set.Vim {
		return "h/l"
	}
	return "←/→"
}
