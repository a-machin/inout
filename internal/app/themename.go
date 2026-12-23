package app

// This file is the name of a theme being typed in the themes pop-up: a copy
// just made, one someone sent, or one of the person's renamed.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/theme"
)

// themeName is a name being typed.
type themeName struct {
	input       *Input
	title, note string
	shows       *theme.Theme // the theme it's for, nil for the selected one
	// save writes the theme under a name and gives its id. use is whether the
	// window then takes it.
	save func(name string) (id string, err error)
	use  bool
}

// nameTheme asks for the name n saves under, with one there to accept.
func (m *Model) nameTheme(n *themeName, name string) tea.Cmd {
	if m.themeDir() == "" {
		m.themes.said = "This window has no folder to keep a theme of yours in."
		return nil
	}
	n.input = NewInput(name, m.set.Vim)
	m.themes.name = n
	return m.previewTheme(m.themes.themeShown())
}

// themeRename is r: another name for one of the person's themes.
func (m *Model) themeRename() {
	p := m.themes
	r := p.all[p.sel]
	if !r.Own || r.err != nil {
		p.said = r.Name + " comes with InOut, so it keeps its name. c makes a copy of it."
		if r.err != nil {
			p.said = r.Name + " can't be renamed until its file is put right."
		}
		return
	}
	dir := m.themeDir()
	m.nameTheme(&themeName{title: "Rename " + r.Name, note: "The file keeps its name, " + r.ID + ".json.",
		save: func(name string) (string, error) { return r.ID, theme.Rename(dir, r.ID, name) }}, r.Name)
}

func (m *Model) themeNameKey(k, text string) tea.Cmd {
	p, n := m.themes, m.themes.name
	switch n.input.Feed(k, text) {
	case Cancelled:
		m.themeUnname()
		return m.previewTheme(p.themeShown())
	case Editing:
		return nil
	}
	name := theme.CleanName(n.input.Value())
	if name == "" {
		p.said = "It needs a name."
		return nil
	}
	id, err := n.save(name)
	if err != nil {
		p.said = "Couldn't save it: " + sentence(err.Error())
		return nil
	}
	if !n.use {
		p.name = nil
		m.themesRead(id)
		return nil
	}
	got := theme.CleanName(themeNamed(m.themeDir(), id))
	said := "Saved as " + got + "."
	if got != name {
		said = "There's already a " + name + ", so it's saved as " + got + "."
	}
	return m.themeSaved(id, said)
}

// themeUnname leaves the name, back to where it was asked for from.
func (m *Model) themeUnname() { m.themes.name = nil }

func (m *Model) themeNameRows(inner int) (title string, rows []string, notes string) {
	p, n, t := m.themes, m.themes.name, m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	shown, _ := settingsInputView(n.input, inner)
	strip := ""
	for _, c := range keyStrip(p.themeShown()) {
		strip += base.Foreground(c).Render("██")
	}
	rows = []string{
		base.Foreground(t.Muted).Render("Its name"),
		fitStyled(lipgloss.NewStyle().Background(t.Selected).Foreground(t.Text).Render(shown), inner, lipgloss.NewStyle().Background(t.Selected)),
		"", strip,
	}
	if notes = p.said; notes == "" {
		notes = strings.TrimSpace(n.note)
	}
	return " " + n.title + " ", rows, notes
}
