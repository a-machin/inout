package app

// This file is the settings in the palette: a group after everything else, of
// those that have the words typed in them. Enter on one with a few choices
// lists them there, on the one it has, and enter again changes it. Any other
// opens Settings on it.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/settings"
)

const (
	// paletteSettingsFrom is how much is typed before settings are looked for by
	// the start of a word: two letters start one in most of them. Before that
	// it's a whole word, such as ai.
	paletteSettingsFrom = 3
	// settingScore ranks a setting under a row found by its name or its state,
	// and over one that only has the letters scattered in it.
	settingScore = 400
	// settingNamedScore is for one called what's typed, over an action that's
	// only found by another word for it.
	settingNamedScore = otherWordsScore + 10
	// settingCosts is what's said of one that spends the user's plan.
	settingCosts = "Uses some of your Claude plan: ⏎ opens Settings, which says how much"
	// shortcutsScore is over any row's, for somebody looking for their shortcuts.
	shortcutsScore = 5000
)

// paletteChoosing is a setting whose choices are listed.
type paletteChoosing struct {
	row   settingRow
	typed string // what found it
	sel   int
}

// paletteRowsKept is the settings as the palette lists them, made when they're
// first looked for in it.
type paletteRowsKept struct {
	in     *palette
	here   string
	rows   []settingRow
	finder *settings.Finder
}

// settingsListed is every setting there is to find, with its value now. The
// open palette keeps it until the settings change.
func (m *Model) settingsListed() *paletteRowsKept {
	k := &m.paletteKept
	here := m.viewed()
	if k.in == m.palette && k.here == here && k.finder != nil {
		return k
	}
	*k = paletteRowsKept{in: m.palette, here: here}
	p := m.settingsPageMade()
	if !m.placeShowing() { // it reads them again as it opens
		p.set, p.broken = m.set, nil
		if m.settingsFile != "" {
			p.set, p.broken = m.files.settings.Settings(m.set)
		}
		p.themes = m.themeChoices(p.set.Theme)
	}
	last := ""
	for _, r := range m.mainRows() {
		if r.item != "" { // all of a setting's own rows are one here
			if r.key == last {
				continue
			}
			last = r.key
			r = m.wholeRow(r)
		}
		if r.kind != rowOpens {
			k.rows = append(k.rows, r)
		}
	}
	if here != "" {
		k.rows = append(k.rows, m.projectRowsListed(here)...)
	}
	k.rows = append(k.rows, setupRows()...)
	var entries []settings.Entry
	for _, r := range k.rows {
		entries = append(entries, r.entry)
	}
	k.finder = settings.NewFinder(entries)
	return k
}

// wholeRow is the setting that r is one thing in.
func (m *Model) wholeRow(r settingRow) settingRow {
	all := settings.List()
	i := slices.IndexFunc(all, func(s settings.Setting) bool { return s.Name == r.key })
	if i < 0 {
		return r
	}
	whole := inoutRow(all[i])
	whole.value = settingValue(m.settingsPage.set, r.key)
	return whole
}

func (m *Model) projectRowsListed(id string) (out []settingRow) {
	for _, r := range m.projectPageRows(id) {
		if r.kind != rowFixed && r.kind != rowOpens {
			out = append(out, r)
		}
	}
	return out
}

// asksForShortcuts reports whether q is a word for the keys themselves, from
// its first few letters on.
func asksForShortcuts(q string) bool {
	q = strings.ToLower(strings.Join(strings.Fields(q), " "))
	for _, w := range []struct {
		word string
		from int
	}{{"shortcuts", 5}, {"keys", 3}, {"keyboard shortcuts", 4}, {"keybindings", 4}, {"key bindings", 5}, {"hotkeys", 4}, {"hot keys", 4}} {
		if len(q) >= w.from && strings.HasPrefix(w.word, q) {
			return true
		}
	}
	return false
}

// paletteSettings are the settings with every word of q in them. Moving a setup
// is an action too, so it's only here when that wasn't found.
func (m *Model) paletteSettings(q string, actions []palItem) []palItem {
	n := len([]rune(strings.TrimSpace(q)))
	if n < 2 {
		return nil
	}
	k := m.settingsListed()
	found := k.finder.Whole
	if n < paletteSettingsFrom {
		found = k.finder.Word
	}
	var out []palItem
	for _, i := range found(q) {
		r := k.rows[i]
		if r.kind == rowOpens && slices.ContainsFunc(actions, func(it palItem) bool { return it.label == r.label }) {
			continue
		}
		label := r.label + " · " + groupOf(r)
		if r.project != "" {
			label = r.label + " · " + cleanWhole(m.projectName(r.project))
		}
		score := settingScore
		if wholeFromWord(q, r.label) {
			score = settingNamedScore
		}
		out = append(out, palItem{kind: palSetting, project: r.project, setting: r.id(), label: label, right: m.placeValue(r), score: score})
	}
	return out
}

func (k *paletteRowsKept) row(id string) (settingRow, bool) {
	for _, r := range k.rows {
		if r.id() == id {
			return r, true
		}
	}
	return settingRow{}, false
}

// paletteChoose lists the choices of a setting, and is false for one that's
// changed in Settings: what's typed, the themes, which are seen as they're
// chosen, one that spends the user's plan, as the palette has one line and what
// it costs takes more, and what a file that won't read has.
func (m *Model) paletteChoose(it palItem) bool {
	r, ok := m.settingsListed().row(it.setting)
	if !ok || r.kind != rowBool && r.kind != rowChoice || r.listsThemes() || r.costs || m.settingsPage.stuck(r) {
		return false
	}
	p := m.palette
	p.choosing = &paletteChoosing{row: r, typed: p.input.Value(), sel: p.sel}
	p.input = NewInput("", m.set.Vim)
	p.sel, p.top = max(choiceAt(r, m.settingsPage.now(r)), 0), 0
	m.scrollPalette()
	return true
}

// paletteUnchoose goes back to what was typed.
func (m *Model) paletteUnchoose() {
	p := m.palette
	p.input, p.sel = NewInput(p.choosing.typed, m.set.Vim), p.choosing.sel
	p.choosing = nil
	m.scrollPalette()
}

func (m *Model) paletteChoiceRows(q string) []palItem {
	r := m.palette.choosing.row
	at := choiceAt(r, m.settingsPage.now(r))
	if r.misfit {
		at = -1
	}
	var out []palItem
	for i, c := range r.choices {
		s := 0
		if q != "" {
			if s = matchScore(q, c.label); s < 0 {
				continue
			}
		}
		it := palItem{kind: palChoice, setting: r.id(), choice: i, label: "○ " + c.label, said: r.label, score: s}
		if i == at {
			it.label, it.right = "◉ "+c.label, "now"
		}
		out = append(out, it)
	}
	return out
}

// paletteChose gives r its choice i, and says so in the bar.
func (m *Model) paletteChose(r settingRow, i int) {
	p := m.settingsPage
	if !m.placeShowing() {
		p.said = ""
	}
	from := m.placeValue(r)
	v := r.choices[i].value
	if v == p.now(r) && !r.misfit && !r.keeps() {
		m.notice = r.label + ": it's " + from + " already"
		return
	}
	if err := m.settingGive(r, v); err != nil {
		m.notice = r.label + ": " + sentence(err.Error())
		return
	}
	soundChosen(r, v)
	m.notice = r.label + ": " + r.choices[i].label
	if r.when != "" {
		m.notice += ", " + r.when
	}
}

// paletteSettingSays is the line under the list about a setting.
func (m *Model) paletteSettingSays(it palItem) string {
	r, ok := m.settingsListed().row(it.setting)
	if !ok {
		return ""
	}
	if it.kind == palSetting && m.settingsPage.broken != nil && r.project == "" {
		return "settings.json can't be read: ⏎ opens Settings, which says why"
	}
	if r.costs {
		return settingCosts
	}
	return cleanWhole(r.about)
}

// paletteListAgain has the settings listed again after msg, which isn't a key
// or the mouse, so that drawing the palette never does.
func (m *Model) paletteListAgain(msg tea.Msg) {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
		return
	}
	if m.palette == nil || m.palette.split != nil || m.leavesColumns(msg) {
		return
	}
	m.paletteKept = paletteRowsKept{}
	if len([]rune(m.paletteQuery())) >= 2 || m.palette.choosing != nil {
		m.settingsListed()
	}
}
