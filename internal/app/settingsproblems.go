package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/settings"
)

// This file is what the window says of mistakes in settings.json: a notice
// when there's a new one, and the line beside the setting on the page.

// problemsIn is what is wrong in s, the person's own keys included, each with
// its line in settings.json. It reads the file, so it's for when the settings
// arrive, never while drawing.
func (m *Model) problemsIn(s settings.Settings) []settings.Problem {
	out := slices.Clone(s.Problems)
	for _, p := range keys.OwnProblems(s) {
		out = append(out, settings.Problem{Path: m.settingsFile, Line: settings.LineOf(m.settingsFile, "keys", p.Name),
			Key: "keys." + p.Name, Text: p.Text})
	}
	if m.look.missing != "" && s.Theme == m.set.Theme {
		out = append(out, settings.Problem{Path: m.settingsFile, Line: settings.LineOf(m.settingsFile, "theme"), Key: "theme", Text: m.look.missing})
	}
	for _, ps := range m.plugins.Settings {
		r := pluginRow(ps)
		if raw, shown := pluginValue(s, r), rowValue(s, r); raw != nil && !sameValue(raw, shown) {
			out = append(out, settings.Problem{Path: m.settingsFile, Line: settings.LineOf(m.settingsFile, "plugins", r.plugin, r.name),
				Key: r.key, Text: fmt.Sprintf("%s can't be that, so %s is shown", r.label, said(r, shown))})
		}
	}
	return out
}

// pluginValue is what settings.json has for r, a plugin's row, or nil.
func pluginValue(s settings.Settings, r settingRow) any {
	var obj map[string]any
	json.Unmarshal(s.Plugins[r.plugin], &obj)
	return obj[r.name]
}

// sameValue reports whether raw, from JSON, is the value v of a row.
func sameValue(raw, v any) bool {
	if n, ok := wholeNumber(raw); ok {
		return n == v
	}
	return raw == v
}

// said is v, a value of r, in the page's words.
func said(r settingRow, v any) string {
	if i := choiceAt(r, v); i >= 0 {
		return r.choices[i].label
	}
	return fmt.Sprint(v)
}

// saySettingsProblems keeps what is wrong in the window's settings, and says
// what wasn't wrong before in the strip. A notice it put there goes when
// nothing is wrong any more.
func (m *Model) saySettingsProblems() {
	was := m.settingsWrong
	m.settingsWrong = m.problemsIn(m.set)
	var said []string
	for _, p := range m.settingsWrong {
		if !slices.ContainsFunc(was, func(w settings.Problem) bool { return w.Key == p.Key && w.Text == p.Text }) {
			said = append(said, p.Error())
		}
	}
	switch {
	case len(said) > 0:
		m.settingsSaid = andMore(said)
	case len(m.settingsWrong) == 0 && m.settingsSaid != "" && m.notice == m.settingsSaid:
		m.notice, m.settingsSaid = "", ""
		return
	default:
		return
	}
	m.notice = m.settingsSaid
}

// settingsAtStart says what is wrong in the settings the window starts with.
func (m *Model) settingsAtStart() {
	m.saySettingsProblems()
	if p := m.set.Problems; len(p) == 1 && p[0].Key == "" {
		m.settingsSaid = fmt.Sprintf("settings.json can't be read (line %d), so the defaults are in use. Settings then e to fix it", p[0].Line)
		if p[0].Line == 0 {
			m.settingsSaid = "settings.json can't be opened, so the defaults are in use"
		}
		m.notice = m.settingsSaid
	}
}

// about reports whether p is about the setting called key: that one, an entry
// in it, or the object it's in.
func about(p settings.Problem, key string) bool {
	return p.Key == key || strings.HasPrefix(p.Key, key+".") || strings.HasPrefix(key, p.Key+".")
}

// wrongWith is what is wrong with the setting called key in the file the open
// page read, or "".
func (m *Model) wrongWith(key string) string {
	for _, p := range m.settingsPage.wrong {
		if about(p, key) {
			return p.Error()
		}
	}
	if key == "theme" {
		return m.look.wrong // a colour in the theme's own file
	}
	return ""
}

// sayRowless says in the strip what is wrong that no row of the page can,
// such as a name that isn't a setting.
func (m *Model) sayRowless() {
	if m.settingsPage.broken != nil {
		return
	}
	rows := m.settingsRows()
	var said []string
	for _, p := range m.settingsPage.wrong {
		if !slices.ContainsFunc(rows, func(r settingRow) bool { return about(p, r.key) }) {
			said = append(said, p.Error())
		}
	}
	if len(said) > 0 {
		m.notice = andMore(said)
	}
}

// andMore is the first of said, and how many more there are.
func andMore(said []string) string {
	if n := len(said) - 1; n > 0 {
		return fmt.Sprintf("%s (and %d more)", said[0], n)
	}
	return said[0]
}

// settingsUnreadable is what the page and the strip say when the file won't read.
func settingsUnreadable(err error) string {
	text := err.Error()
	var p *settings.Problem
	if errors.As(err, &p) {
		text = strings.TrimPrefix(p.Text, settings.NotJSON)
		if p.Line > 0 {
			text = fmt.Sprintf("line %d: %s", p.Line, text)
		}
	}
	return unreadableSettings + text + ". e to fix it"
}
