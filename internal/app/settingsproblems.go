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
// its line in settings.json. It's worked out when the settings arrive, never
// while drawing.
func (m *Model) problemsIn(s settings.Settings) []settings.Problem {
	out := slices.Clone(s.Problems)
	// A plugin's command that's here goes by who has the keys, which the
	// settings alone can't tell.
	own := slices.DeleteFunc(keys.OwnProblems(s), func(p keys.OwnProblem) bool {
		_, here := m.pluginCommand(p.Name)
		return here
	})
	own = append(own, m.keymap.PluginProblems...)
	for _, p := range own {
		out = append(out, settings.Problem{Path: m.settingsFile, Line: m.files.settings.LineOf("keys", p.Name),
			Key: "keys." + p.Name, Text: p.Text})
	}
	missing := m.look.missing
	if s.Theme != m.set.Theme {
		_, missing = m.themeWrong(s.Theme)
	}
	if missing != "" {
		out = append(out, settings.Problem{Path: m.settingsFile, Line: m.files.settings.LineOf("theme"), Key: "theme", Text: missing})
	}
	for _, ps := range m.plugins.Settings {
		r := pluginRow(ps)
		if raw, shown := pluginValue(s, r), rowValue(s, r); raw != nil && !sameValue(raw, shown) {
			out = append(out, settings.Problem{Path: m.settingsFile, Line: m.files.settings.LineOf("plugins", r.plugin, r.name),
				Key: r.key, Text: fmt.Sprintf("%s can't be that, so %s is shown", r.named(), said(r, shown))})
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

// mistake is one thing wrong as the strip says it. id is what makes it the
// same one again, though its line has moved.
type mistake struct{ id, text string }

// saySettingsProblems keeps what is wrong in the window's settings, and says
// what wasn't wrong before in the strip, a mistake in the theme's own file
// included. While its notice is up, it says only what is still wrong.
func (m *Model) saySettingsProblems() {
	m.settingsWrong = m.problemsIn(m.set)
	var now []mistake
	for _, p := range m.settingsWrong {
		now = append(now, mistake{p.Key + ": " + p.Text, p.Error()})
	}
	if m.look.wrong != "" && m.look.missing == "" {
		now = append(now, mistake{m.look.wrong, m.look.wrong})
	}
	in := func(all []mistake, one mistake) bool {
		return slices.ContainsFunc(all, func(x mistake) bool { return x.id == one.id })
	}
	var fresh, still []mistake
	for _, x := range now {
		if !in(m.settingsKnown, x) {
			fresh = append(fresh, x)
		}
		if in(m.settingsTold, x) {
			still = append(still, x)
		}
	}
	m.settingsKnown = now
	switch {
	case len(fresh) > 0:
		m.settingsTold = fresh
	case m.settingsSaid != "" && m.notice == m.settingsSaid && len(still) < len(m.settingsTold):
		m.settingsTold = still
	default:
		return
	}
	m.settingsSaid = ""
	if len(m.settingsTold) > 0 {
		var texts []string
		for _, x := range m.settingsTold {
			texts = append(texts, x.text)
		}
		m.settingsSaid = andMore(texts)
	}
	m.notice = m.settingsSaid
}

// pageWrong works out again what is wrong in what the open page shows.
func (m *Model) pageWrong() {
	p := m.settingsPage
	p.wrong = m.problemsIn(p.set)
	p.themeWrong = m.look.wrong
	if p.set.Theme != m.set.Theme {
		p.themeWrong, _ = m.themeWrong(p.set.Theme)
	}
}

// settingsAtStart says what is wrong in the settings the window starts with.
func (m *Model) settingsAtStart() {
	m.saySettingsProblems()
	if p := m.set.Problems; len(p) == 1 && p[0].Key == "" {
		m.settingsSaid = fmt.Sprintf("settings.json can't be read (line %d), so the defaults are in use. Open Settings to fix it", p[0].Line)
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
		return m.settingsPage.themeWrong // a colour in the theme's own file
	}
	return ""
}

// sayRowless says in the strip what is wrong that no row of the page can,
// such as a name that isn't a setting.
func (m *Model) sayRowless() {
	if m.settingsPage.broken != nil {
		return
	}
	rows := m.settingsPage.rows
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
	text := err.Error() + "."
	var p *settings.Problem
	if errors.As(err, &p) {
		text = strings.TrimPrefix(p.Text, settings.NotJSON) + "."
		switch {
		case p.Near != "":
			text = fmt.Sprintf("there's a mistake on line %d, near \"%s\".", p.Line, p.Near)
		case strings.HasPrefix(text, "it stops"):
		case p.Line > 0:
			text = fmt.Sprintf("there's a mistake on line %d.", p.Line)
		}
	}
	return unreadableSettings + text
}
