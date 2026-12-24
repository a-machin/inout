package app

// This file is the window taking its theme: worked out from the copy of the
// files (filework.go) when the settings are taken, never while drawing.

import (
	"errors"
	"path/filepath"
	"strconv"

	"github.com/AaronMachin/inout/internal/configfile"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// look is the theme the window has. m.theme has its colours.
type look struct {
	id, name string // of the theme that shows; "" before the first
	// wrong is what's wrong with the one the settings name, or worth knowing
	// about it, "" for nothing.
	wrong string
	// missing is wrong when the settings name a theme that isn't there, which
	// saySettingsProblems says with its line, "" otherwise.
	missing string
	// last is the last dark theme and the last light one that showed, which
	// "Toggle light and dark" goes between.
	last struct{ dark, light string }
}

// themeDir is the folder the person's themes folder is in, "" for none.
func (m *Model) themeDir() string {
	if m.settingsFile == "" {
		return ""
	}
	return filepath.Dir(m.settingsFile)
}

// takeTheme makes the theme c names the window's. One that can't be read
// leaves the theme that shows, or at the start the shipped one of its name or
// dark, and says why.
func (m *Model) takeTheme(c settings.ThemeChoice) {
	if m.themes != nil {
		m.wear(m.themes.base) // not the one it's previewing
		defer m.themesTook()
	}
	id := c.For(m.light)
	r, err := theme.LoadFrom(m.files.themes, id)
	if err != nil && m.look.id == "" {
		r, _ = theme.Start(m.themeDir(), id)
	}
	if r.ID != "" {
		m.wear(r.Theme)
		m.look.id, m.look.name = r.ID, r.Name
		// The next window has these too.
		if last := &m.look.last; theme.IsLight(r.Theme) {
			if last.light != r.ID {
				last.light = r.ID
				m.save(toSave{lastLight: r.ID})
			}
		} else if last.dark != r.ID {
			last.dark = r.ID
			m.save(toSave{lastDark: r.ID})
		}
	}
	m.look.wrong, m.look.missing = m.themeSays(c, r, err)
}

// themeSays is what is wrong with the theme c names, read as r and err, or
// worth knowing about it, and missing the same when it's that there's no such
// theme.
func (m *Model) themeSays(c settings.ThemeChoice, r theme.Resolved, err error) (wrong, missing string) {
	showing := ". Showing " + m.look.name
	if err == nil && c.Pair() {
		if _, otherErr := theme.LoadFrom(m.files.themes, c.For(!m.light)); otherErr != nil {
			err, showing = otherErr, ". It's for when the computer is "+map[bool]string{true: "dark", false: "light"}[m.light]
		}
	}
	switch {
	case errors.Is(err, configfile.ErrMissing):
		missing = err.Error() + showing
		return "Theme: " + missing, missing
	case err != nil:
		return "Theme: " + err.Error() + showing, ""
	case len(r.Warnings) > 0:
		wrong = "Theme: " + r.Warnings[0].Error()
		if more := len(r.Warnings) - 1; more > 0 {
			wrong += " (and " + strconv.Itoa(more) + " more)"
		}
	}
	return wrong, ""
}

// themeWrong is themeSays for the theme c names as its file is now, without
// taking it.
func (m *Model) themeWrong(c settings.ThemeChoice) (wrong, missing string) {
	r, err := theme.LoadFrom(m.files.themes, c.For(m.light))
	return m.themeSays(c, r, err)
}

// dropDrawn lets go of what's kept already drawn in the theme's colours.
func (m *Model) dropDrawn() {
	if m.help != nil {
		m.help.lines = nil
	}
	for _, st := range m.sides {
		st.doc, st.docOf = nil, nil
		if st.shown != nil {
			// A copy, so one being formatted in the old colours isn't taken.
			again := *st.shown
			st.shown = &again
		}
	}
}

// otherTheme is what "Toggle light and dark" goes to from one theme: the last
// light one that showed from a dark one, and the other way.
func (m *Model) otherTheme() (settings.ThemeChoice, error) {
	id, err := m.lastTheme(!theme.IsLight(m.themeUsed()))
	return settings.NamedTheme(id), err
}

// themeUsed is the theme in use, whatever the list of themes is showing.
func (m *Model) themeUsed() theme.Theme {
	if m.themes != nil {
		return m.themes.base
	}
	return m.theme
}

// lastTheme is the last light theme that showed, or dark one, or the shipped
// one when there's none or it has gone since. err is why its file can't be
// read, when it's there.
func (m *Model) lastTheme(light bool) (string, error) {
	id, last := "dark", m.look.last.dark
	if light {
		id, last = "light", m.look.last.light
	}
	if last != "" {
		r, err := theme.LoadFrom(m.files.themes, last)
		switch {
		case err == nil && theme.IsLight(r.Theme) == light:
			return last, nil
		case err != nil && !errors.Is(err, configfile.ErrMissing):
			return last, err
		}
	}
	return id, nil
}

// themeChoices is every theme that can be read, for the settings page. What
// now is comes first when it isn't one of them.
func (m *Model) themeChoices(now settings.ThemeChoice) []choice {
	var out []choice
	found := false
	for _, e := range m.files.themes.List() {
		c := settings.NamedTheme(e.ID)
		if e.Err != nil {
			continue
		}
		found = found || c == now
		out = append(out, choice{theme.CleanName(e.Name), c})
	}
	if found {
		return out
	}
	label := now.Name
	if now.Pair() {
		label = now.Dark + " (" + now.Light + " in light)"
	}
	return append([]choice{{label, now}}, out...)
}
