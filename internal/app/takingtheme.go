package app

// This file is the window taking its theme: read and worked out when the
// settings are taken, never while drawing.

import (
	"errors"
	"log"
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
	id := c.For(m.light)
	r, err := theme.Load(m.themeDir(), id)
	if err != nil && m.look.id == "" {
		r, _ = theme.Start(m.themeDir(), id)
	}
	if r.ID != "" {
		if r.Theme != m.theme {
			m.theme = r.Theme
			m.dropDrawn()
		}
		m.look.id, m.look.name = r.ID, r.Name
		last := &m.look.last.dark
		if theme.IsLight(r.Theme) {
			last = &m.look.last.light
		}
		if *last != r.ID {
			*last = r.ID
			m.saveLastThemes()
		}
	}
	was := m.look.wrong
	m.look.wrong, m.look.missing = "", ""
	if err != nil {
		m.look.wrong = "Theme: " + err.Error() + ". Showing " + m.look.name
		if errors.Is(err, configfile.ErrMissing) {
			m.look.missing = err.Error() + ". Showing " + m.look.name
		}
	} else if len(r.Warnings) > 0 {
		m.look.wrong = "Theme: " + r.Warnings[0].Error()
		if more := len(r.Warnings) - 1; more > 0 {
			m.look.wrong += " (and " + strconv.Itoa(more) + " more)"
		}
	}
	switch {
	case m.look.missing != "":
	case m.look.wrong != "" && (err != nil || m.look.wrong != was):
		m.notice = m.look.wrong
	case was != "" && m.notice == was:
		m.notice = ""
	}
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

// saveLastThemes keeps the last dark and light themes for the next window.
func (m *Model) saveLastThemes() {
	if m.appStatePath == "" {
		return
	}
	st := loadAppState(m.appStatePath)
	if st.LastDark == m.look.last.dark && st.LastLight == m.look.last.light {
		return
	}
	st.LastDark, st.LastLight = m.look.last.dark, m.look.last.light
	if err := saveAppState(m.appStatePath, st); err != nil {
		log.Printf("app: saving %s: %v", m.appStatePath, err)
	}
}

// otherTheme is what "Toggle light and dark" goes to from one theme: the last
// light one that showed from a dark one, and the other way.
func (m *Model) otherTheme() settings.ThemeChoice {
	light := !theme.IsLight(m.theme)
	id, last := "dark", m.look.last.dark
	if light {
		id, last = "light", m.look.last.light
	}
	if last != "" {
		id = last
	}
	return settings.NamedTheme(id)
}

// themeChoices is every theme that can be read, for the settings page. What
// now is comes first when it isn't one of them.
func (m *Model) themeChoices(now settings.ThemeChoice) []choice {
	var out []choice
	found := false
	for _, e := range theme.Files(m.themeDir()).List() {
		c := settings.NamedTheme(e.ID)
		if e.Err != nil {
			continue
		}
		found = found || c == now
		out = append(out, choice{e.Name, c})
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
