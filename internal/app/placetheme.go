package app

// This file is the theme in the settings place: one row for one theme, or with
// the switch over it on, a row for when the computer is light and one for when
// it's dark. All of them are the one setting in settings.json, theme.

import (
	"errors"

	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// The rows that change theme, beside its own.
const (
	pairKey  = "(light and dark)"
	lightKey = "(light)"
	darkKey  = "(dark)"
)

// fileKey is the setting r changes, as settings.json calls it.
func (r settingRow) fileKey() string {
	switch r.key {
	case pairKey, lightKey, darkKey:
		return "theme"
	}
	return r.key
}

// listsThemes reports whether going into r opens the list of themes. Left and
// right do nothing on one that does, as the next theme would be saved unseen.
func (r settingRow) listsThemes() bool {
	return r.fileKey() == "theme" && r.key != pairKey
}

// themeRows is r, the theme's row, with the switch for light and dark. While
// that's on there are two in r's place.
func (m *Model) themeRows(r settingRow) []settingRow {
	now := m.settingsPage.set.Theme
	both := settingRow{key: pairKey, label: "Switch with light and dark mode", kind: rowBool, choices: onOff("on", "off"), group: r.group,
		about: "When your computer changes between light and dark, so does InOut, using a theme you pick for each: once it's on, a row for each shows under this one. Off, one theme is used all the time.",
		value: now.Pair(), changed: now.Pair(), usual: "off"}
	both.entry = settings.Entry{Name: "theme", Label: both.label, About: both.about, Find: "follow system mac appearance auto day night"}
	if !now.Pair() {
		return []settingRow{r, both}
	}
	side := func(key, when, id, usual string) settingRow {
		one := r
		one.key, one.label = key, "Theme in "+when+" mode"
		one.value, one.changed = settings.NamedTheme(id), id != usual
		one.usual = m.settingWords(r, settings.NamedTheme(usual))
		one.entry.Label = one.label
		if (when == "light") == m.light {
			one.wrong = m.wrongWith("theme") // it's of the theme in use
		}
		return one
	}
	return []settingRow{both, side(lightKey, "light", now.Light, "light"), side(darkKey, "dark", now.Dark, "dark")}
}

// oneOfPair reports whether v is a pair of themes made from the pair there is,
// one side of it changed: the other may have been changed by hand since.
func (m *Model) oneOfPair(v any) bool {
	c, ok := v.(settings.ThemeChoice)
	return ok && c.Pair() && m.set.Theme.Pair()
}

// themeFor is what theme becomes when r, one of its rows, is given v, nil for
// its default.
func (m *Model) themeFor(r settingRow, v any) (any, error) {
	c := m.settingsPage.set.Theme
	switch r.key {
	case pairKey:
		if on, _ := v.(bool); !on {
			return settings.NamedTheme(m.look.id), nil // the one that shows
		}
		return m.themePair(m.look.id, theme.IsLight(m.themeUsed()))
	case lightKey, darkKey:
		id := "light"
		if r.key == darkKey {
			id = "dark"
		}
		if one, ok := v.(settings.ThemeChoice); ok {
			id = one.Name
		}
		if r.key == lightKey {
			c.Light = id
		} else {
			c.Dark = id
		}
		return c, nil
	}
	return v, nil
}

// themePair is the pair with theme id, a light one or not, on the side it's
// like. From one theme the other side is the last theme of that kind to show.
func (m *Model) themePair(id string, light bool) (settings.ThemeChoice, error) {
	c := m.set.Theme
	if !c.Pair() {
		other, err := m.lastTheme(!light)
		if err != nil {
			return c, errors.New(sentence(err.Error()) + " It was to be the other one, so put it right first.")
		}
		c = settings.ThemeChoice{Light: other, Dark: other} // one of them is id, below
	}
	if light {
		c.Light = id
	} else {
		c.Dark = id
	}
	return c, nil
}
