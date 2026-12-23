package app

// This file is the settings page: a page over settings.json, dropped from
// the top centre of the tab area as the tab history is, with the same keys
// and moves. Each change is written to the file straight away and applied.

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// rowKind is how a row shows its value and what its keys do to it.
type rowKind int

const (
	rowChoice rowKind = iota // one of choices: ←/→ step, Enter goes round
	rowBool                  // a choice of two, true first
	rowNumber                // min to max by step; Enter types one
	rowText                  // a string; Enter types it
	rowWords                 // a list of words, typed split on spaces
	rowKey                   // a key: Enter, then press it
	rowShown                 // how many are set; edited in the file
)

// choice is one value a choice row can take, and how the page says it.
type choice struct {
	label string
	value any
}

// settingRow is one setting on the page. key is its name in settings.json
// (dotted for one inside an object), and about the sentence under the rows
// when it is selected, which says when a change takes effect. A plugin's
// row has plugin and name (its key under plugins.<plugin>) and def, the
// value it shows until set.
type settingRow struct {
	key, label, about string
	kind              rowKind
	choices           []choice
	min, max, step    int
	plugin, name      string
	def               any
}

// appliesNow, fromNow and editInFile end the about sentences.
const (
	appliesNow = " Applies now."
	fromNow    = " Applies to tabs opened from now on."
	editInFile = " Edit in settings.json (e opens it), then Reload settings in the palette."
)

func onOff(on, off string) []choice { return []choice{{on, true}, {off, false}} }

func words(ws ...string) []choice {
	out := make([]choice, len(ws))
	for i, w := range ws {
		out[i] = choice{w, w}
	}
	return out
}

// inoutRows is InOut's own rows in the order the page shows them. A later
// setting is one more entry here and one more case in settingValue.
var inoutRows = []settingRow{
	{key: "vim", label: "Vim keys", kind: rowBool, choices: onOff("on", "off"),
		about: "h/j/k/l, gg and G in lists, copy mode and text fields." + appliesNow},
	{key: "prefix", label: "Prefix", kind: rowKey,
		about: "The key pressed before InOut's other keys. Enter, then press the new one; it needs ctrl or alt." + appliesNow},
	{key: "reopenTabs", label: "Reopen tabs on start", kind: rowBool, choices: onOff("yes", "no"),
		about: "Whether tabs whose program was lost (after a restart or a crash) start again. Applies the next time InOut's server starts."},
	{key: "topBar", label: "Top bar", kind: rowBool, choices: onOff("shown", "hidden"),
		about: "The row of buttons along the top. A short or zoomed window never has it." + appliesNow},
	{key: "keyHints", label: "Key hints", kind: rowBool, choices: onOff("shown", "hidden"),
		about: "The keys listed in the strip along the bottom. The waiting count, notices and a mode's own keys still show." + appliesNow},
	{key: "tabIcons", label: "Tab icons", kind: rowChoice, choices: words("emoji", "symbols", "off"),
		about: "Each tab's emoji, a coloured shape instead (for terminals that draw emoji badly), or none. Applies now, but tabs opened while it was off stay without one."},
	{key: "lineNumbers", label: "Line numbers", kind: rowChoice, choices: words("copy", "always", "off"),
		about: "Relative line numbers beside a tab: in copy mode and scrolled back, always, or never." + appliesNow},
	{key: "keyPopup.corner", label: "Key popup corner", kind: rowChoice, choices: words("bottom-left", "bottom-right", "top-right", "top-left"),
		about: "Where the list of keys shows after the prefix." + appliesNow},
	{key: "keyPopup.delayMs", label: "Key popup delay (ms)", kind: rowNumber, min: 0, max: settings.MaxKeyPopupDelay, step: 100,
		about: "How long after the prefix the list of keys shows, 0 to 2000 ms." + appliesNow},
	{key: "motion", label: "Motion", kind: rowChoice, choices: words("auto", "on", "off"),
		about: "Whether the window moves (a column sliding out, pop-ups easing in); auto follows macOS Reduce motion." + appliesNow},
	{key: "theme", label: "Theme", kind: rowChoice, // its choices are read as the page opens
		about: "The window's colours. Enter shows each one, and lets you change its colours or paste one from someone. The forum, board and notes take it when they next start."},
	{key: "frames", label: "Frames", kind: rowChoice, choices: words("focused", "all"),
		about: "A frame round only the place your keys go to, with space between the rest, or round every block." + appliesNow},
	{key: "layout", label: "Layout", kind: rowChoice, choices: words("full", "compact"),
		about: "Compact keeps the projects column to its narrow strip." + appliesNow},
	{key: "notify", label: "Desktop notifications", kind: rowBool, choices: onOff("on", "off"),
		about: "A notification when a Claude needs you, finishes or stops and no window is on its tab." + appliesNow},
	{key: "shell", label: "Shell", kind: rowText,
		about: "The program a new shell tab runs." + fromNow},
	{key: "scrollback", label: "Scrollback lines", kind: rowNumber, min: settings.MinScrollback, max: settings.MaxScrollback, step: 1000,
		about: "How many lines each tab keeps to scroll back through, 1000 to 100000." + fromNow},
	{key: "view", label: "View program", kind: rowWords,
		about: "The program a found file opens in to read, split on spaces." + appliesNow},
	{key: "edit", label: "Edit program", kind: rowWords,
		about: "The program a found file and settings.json open in to edit, split on spaces." + appliesNow},
	{key: "harness.freshAfterMinutes", label: "Harness fresh after", kind: rowNumber, min: 0, max: settings.MaxHarnessFreshAfter, step: 5,
		about: "How long the harness can sit idle before opening it starts a fresh Claude in its tab, 0 to 1440 minutes." + appliesNow},
	{key: "sleepAfterHours", label: "Sleep after (hours)", kind: rowNumber, min: 0, max: settings.MaxSleepAfter, step: 6,
		about: "Ends the Claude of a session idle this long, to free its memory. Opening it resumes it. 0, as it is until you change it, is never." + appliesNow},
	{key: "keys", label: "Keys", kind: rowShown,
		about: "Your own keys for InOut's actions and plugins' commands." + editInFile},
	{key: "contextWindows", label: "Context windows", kind: rowShown,
		about: "Each model's context window in tokens, for a Claude tab's context figure." + editInFile},
	{key: "plugins", label: "Plugins' settings", kind: rowShown,
		about: "Each plugin's own settings, for plugins that don't list them here." + editInFile},
}

// settingsRows is every row the page shows, in order: InOut's own, with
// the plugins' after Edit program and Harness fresh after, before Keys.
func (m *Model) settingsRows() []settingRow {
	at := slices.IndexFunc(inoutRows, func(r settingRow) bool { return r.key == "keys" })
	rows := slices.Clone(inoutRows[:at])
	if p := m.settingsPage; p != nil {
		i := slices.IndexFunc(rows, func(r settingRow) bool { return r.key == "theme" })
		rows[i].choices = p.themes
		if m.look.wrong != "" {
			rows[i].about = m.look.wrong
		}
	}
	for _, ps := range m.plugins.Settings {
		rows = append(rows, pluginRow(ps))
	}
	return append(rows, inoutRows[at:]...)
}

// settingsRowsChanged keeps the open page on the row with key selected
// when the plugins' rows change under it. A row that went takes its text
// box or prefix wait with it.
func (m *Model) settingsRowsChanged(selected string) {
	p := m.settingsPage
	if p == nil {
		return
	}
	rows := m.settingsRows()
	if at := slices.IndexFunc(rows, func(r settingRow) bool { return r.key == selected }); at >= 0 {
		p.sel = at
	} else {
		p.input, p.capture = nil, false
	}
	p.clamp(len(rows), m.settingsShown())
}

// pluginRow is a plugin's setting as a row like InOut's own of its kind.
func pluginRow(ps protocol.PluginSetting) settingRow {
	r := settingRow{key: "plugins." + ps.Plugin + "." + ps.Key, label: ps.Title,
		about: strings.TrimSpace(ps.About + appliesNow), plugin: ps.Plugin, name: ps.Key}
	switch {
	case ps.Type == "bool":
		r.kind, r.choices, r.def = rowBool, onOff("on", "off"), false
		if len(ps.Choices) == 2 { // its off and on words
			r.choices = onOff(ps.Choices[1], ps.Choices[0])
		}
		if d, ok := ps.Default.(bool); ok {
			r.def = d
		}
	case ps.Type == "choice" && len(ps.Choices) > 0:
		r.kind, r.choices = rowChoice, words(ps.Choices...)
		r.def = ps.Choices[0]
		if d, ok := ps.Default.(string); ok && slices.Contains(ps.Choices, d) {
			r.def = d
		}
	case ps.Type == "number" && ps.Min < ps.Max:
		r.kind, r.min, r.max, r.step = rowNumber, ps.Min, ps.Max, 1
		r.def = min(max(0, r.min), r.max)
		if d, ok := wholeNumber(ps.Default); ok {
			r.def = min(max(d, r.min), r.max)
		}
	default:
		r.kind, r.def = rowText, ""
		if d, ok := ps.Default.(string); ok {
			r.def = d
		}
	}
	return r
}

// wholeNumber is v as an int when it is a whole number: from JSON a
// float64, from a manifest an int64.
func wholeNumber(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
	}
	return 0, false
}

// rowValue is r's value in s: a plugin row's from its plugin's object, its
// default when not set or not one the row can show; InOut's from settingValue.
func rowValue(s settings.Settings, r settingRow) any {
	if r.plugin == "" {
		return settingValue(s, r.key)
	}
	var obj map[string]any
	if json.Unmarshal(s.Plugins[r.plugin], &obj) != nil {
		return r.def
	}
	v, set := obj[r.name]
	if !set {
		return r.def
	}
	switch r.kind {
	case rowBool:
		if b, ok := v.(bool); ok {
			return b
		}
	case rowChoice:
		if c, ok := v.(string); ok && choiceAt(r, c) >= 0 {
			return c
		}
	case rowNumber:
		if n, ok := wholeNumber(v); ok {
			return min(max(n, r.min), r.max)
		}
	case rowText:
		if t, ok := v.(string); ok {
			return t
		}
	}
	return r.def
}

// settingValue is the value of the row with key in s: a bool, int, string,
// []string, or for a shown row how many are set.
func settingValue(s settings.Settings, key string) any {
	switch key {
	case "vim":
		return s.Vim
	case "prefix":
		return s.Prefix
	case "reopenTabs":
		return s.ReopenTabs
	case "topBar":
		return s.TopBar
	case "keyHints":
		return s.KeyHints
	case "tabIcons":
		return s.TabIcons
	case "lineNumbers":
		return s.LineNumbers
	case "keyPopup.corner":
		return s.KeyPopup.Corner
	case "keyPopup.delayMs":
		return s.KeyPopup.DelayMs
	case "motion":
		return s.Motion
	case "theme":
		return s.Theme
	case "frames":
		return s.Frames
	case "layout":
		return s.Layout
	case "notify":
		return s.Notify
	case "shell":
		return s.Shell
	case "scrollback":
		return s.Scrollback
	case "view":
		return s.View
	case "edit":
		return s.Edit
	case "harness.freshAfterMinutes":
		return s.Harness.FreshAfterMinutes
	case "sleepAfterHours":
		return s.SleepAfterHours
	case "keys":
		return len(s.Keys)
	case "contextWindows":
		return len(s.ContextWindows)
	case "plugins":
		return len(s.Plugins)
	}
	return nil
}

// settingsPage is the page while it shows: where it is, the settings it
// shows (the defaults when the file won't read), and the text box or the
// wait for a new prefix, while one is up.
type settingsPage struct {
	dropList
	set     settings.Settings
	broken  error // why settings.json won't read, or nil
	themes  []choice
	input   *Input // the text box on the selected row
	capture bool   // the next key is the new prefix
}

// The page's width, edges included, at most.
const settingsWidth = 80

// The width of the labels' column.
const settingsLabelW = 24

// openSettings drops the page, reading settings.json as it is now.
func (m *Model) openSettings() {
	m.settingsPage = &settingsPage{dropList: newDropList(m.set.Vim), set: m.set}
	m.settingsPage.shown = m.settingsShown
	m.settingsRead()
	m.mode, m.popupShown = modeSettings, false
}

// settingsRead reads settings.json into the page: the defaults and why
// when it won't read.
func (m *Model) settingsRead() {
	p := m.settingsPage
	if m.settingsFile == "" {
		p.themes = m.themeChoices(p.set.Theme)
		return
	}
	s, err := settings.Load(m.settingsFile)
	p.set, p.broken = s, err
	p.themes = m.themeChoices(s.Theme)
}

// closeSettings takes the page down.
func (m *Model) closeSettings() {
	m.settingsPage = nil
	if m.mode == modeSettings {
		m.mode = modeTab
	}
}

// settingsUnreadable is what the page and the strip say when the file won't read.
func settingsUnreadable(err error) string {
	if inner := errors.Unwrap(err); inner != nil {
		err = inner // the JSON's own error, without the path
	}
	return unreadableSettings + err.Error() + ". e to fix it"
}

// settingsKey is a key while the page shows, with the text it types. A text
// box or the wait for a new prefix takes it first.
func (m *Model) settingsKey(k, text string) tea.Cmd {
	p := m.settingsPage
	r := m.settingsRows()[p.sel]
	if p.capture {
		p.capture = false
		switch {
		case k == "esc":
		case !keys.ValidName(k) || !strings.Contains(k, "ctrl+") && !strings.Contains(k, "alt+"):
			m.notice = "The prefix needs ctrl or alt in it, as ctrl+b does."
		case m.directKeyOf(k) != "":
			m.notice = k + " is " + m.directKeyOf(k) + "'s key"
		default:
			return m.settingsSave(r, k)
		}
		return nil
	}
	if p.input != nil {
		switch p.input.Feed(k, text) {
		case Accepted:
			return m.settingsTyped(r)
		case Cancelled:
			p.input = nil
		}
		return nil
	}
	if a, ok := m.keymap.Direct(k); ok && a == keys.Settings && text == "" {
		m.closeSettings() // the key that opens it closes it
		return nil
	}
	if k == "e" && !p.prefixed && !p.nav.Pending() {
		m.settingsEditFile()
		return nil
	}
	var cmd tea.Cmd
	p.side = func(right bool, count int) { cmd = m.settingsSide(right, count) }
	m.dropKey(&p.dropList, k, len(m.settingsRows()), keys.Settings, func(int) { cmd = m.settingsEnter() }, m.closeSettings)
	if m.settingsPage != nil {
		m.settingsPage.clamp(len(m.settingsRows()), m.settingsShown())
	}
	return cmd
}

// settingsHints are the bottom bar's buttons while the page shows: what the
// keys do to the selected row, or those of the text box or the wait for a new
// prefix.
func (m *Model) settingsHints() []Hint {
	p := m.settingsPage
	if p.input != nil {
		return fieldHints("save")
	}
	if p.capture {
		return []Hint{{Key: "esc", Label: "cancel", Press: "esc"}}
	}
	side, enter := Hint{Key: m.settingsSideKeys(), Label: "change"}, Hint{Key: "⏎", Label: "edit", Press: "enter"}
	var out []Hint
	switch m.settingsRows()[p.sel].kind {
	case rowChoice, rowBool:
		if enter.Label = "next"; m.settingsRows()[p.sel].key == "theme" {
			enter.Label = "choose"
		}
		out = []Hint{enter, side}
	case rowNumber:
		out = []Hint{enter, side}
	case rowText, rowWords, rowKey:
		out = []Hint{enter}
	}
	return append(out, Hint{Key: "e", Label: "settings.json", Press: "e"},
		Hint{Key: m.dropMoves(), Label: "move"}, Hint{Key: "esc", Label: "close", Press: "esc"})
}

// settingsEnter is Enter on the selected row: a choice goes round, a
// number or text opens the box, the prefix waits for a key.
func (m *Model) settingsEnter() tea.Cmd {
	p := m.settingsPage
	r := m.settingsRows()[p.sel]
	if r.key == "theme" {
		m.openThemes()
		return nil
	}
	v := rowValue(p.set, r)
	switch r.kind {
	case rowChoice, rowBool:
		return m.settingsSave(r, r.choices[(choiceAt(r, v)+1)%len(r.choices)].value)
	case rowNumber:
		p.input = NewInput(strconv.Itoa(v.(int)), m.set.Vim)
	case rowText:
		p.input = NewInput(v.(string), m.set.Vim)
	case rowWords:
		p.input = NewInput(strings.Join(v.([]string), " "), m.set.Vim)
	case rowKey:
		p.capture = true
	}
	return nil
}

// settingsSide is ←/→ (h/l) count times: the next choice that way,
// stopping at the ends, or a step, kept in bounds.
func (m *Model) settingsSide(right bool, count int) tea.Cmd {
	p := m.settingsPage
	r := m.settingsRows()[p.sel]
	v := rowValue(p.set, r)
	dir := -count
	if right {
		dir = count
	}
	switch r.kind {
	case rowChoice, rowBool:
		at := min(max(choiceAt(r, v)+dir, 0), len(r.choices)-1)
		if r.choices[at].value != v {
			return m.settingsSave(r, r.choices[at].value)
		}
	case rowNumber:
		if n := min(max(v.(int)+dir*r.step, r.min), r.max); n != v.(int) {
			return m.settingsSave(r, n)
		}
	}
	return nil
}

// choiceAt is which of r's choices v is, or -1.
func choiceAt(r settingRow, v any) int {
	return slices.IndexFunc(r.choices, func(c choice) bool { return c.value == v })
}

// settingsTyped is Enter in the text box: the value is checked, and saved
// when it will do. One that won't is refused in the strip, and the box
// stays for another go.
func (m *Model) settingsTyped(r settingRow) tea.Cmd {
	p := m.settingsPage
	typed := strings.TrimSpace(p.input.Value())
	var v any
	switch r.kind {
	case rowNumber:
		n, err := strconv.Atoi(typed)
		switch {
		case err != nil:
			m.notice = r.label + " must be a number"
			return nil
		case n < r.min || n > r.max:
			m.notice = r.label + " must be " + strconv.Itoa(r.min) + " to " + strconv.Itoa(r.max)
			return nil
		}
		v = n
	case rowText:
		if typed == "" {
			m.notice = r.label + " can't be empty"
			return nil
		}
		v = typed
	case rowWords:
		ws := strings.Fields(typed)
		if len(ws) == 0 {
			m.notice = r.label + " can't be empty"
			return nil
		}
		v = ws
	}
	cmd := m.settingsSave(r, v)
	if m.notice == "" {
		p.input = nil
	}
	return cmd
}

// settingsSave writes r's new value v to settings.json, then loads the file
// again, applies it and tells the server. A file that won't read is never
// written: the strip says so.
func (m *Model) settingsSave(r settingRow, v any) tea.Cmd {
	p := m.settingsPage
	switch {
	case p.broken != nil:
		m.notice = settingsUnreadable(p.broken)
		return nil
	case m.settingsFile == "":
		m.notice = "This window has no settings.json to write."
		return nil
	}
	if err := settings.Set(m.settingsFile, r.key, v); err != nil {
		if errors.Is(err, settings.ErrUnreadable) {
			m.settingsRead()
			if p.broken != nil {
				m.notice = settingsUnreadable(p.broken)
				return nil
			}
		}
		m.notice = "Couldn't save settings.json: " + err.Error()
		return nil
	}
	if err := m.reloadSettings(true); err != nil {
		p.broken = err
		return nil
	}
	p.set = m.set
	p.themes = m.themeChoices(p.set.Theme)
	return m.motionRead()
}

// settingsEditFile opens settings.json in the edit program as a new tab
// after this one, which the window goes to, and closes the page.
func (m *Model) settingsEditFile() {
	if m.settingsFile == "" {
		m.notice = "This window has no settings.json to open."
		return
	}
	edit := m.set.Edit
	if p := m.settingsPage; p.broken == nil {
		edit = p.set.Edit // the file's, as the page shows it
	}
	m.closeSettings()
	argv := append(slices.Clone(edit), m.settingsFile)
	m.askNewTab(protocol.Message{Kind: "command", Cwd: filepath.Dir(m.settingsFile), Argv: argv})
}

// settingsPaste is a paste while the page shows: into the text box, if one is up.
func (m *Model) settingsPaste(text string) {
	if p := m.settingsPage; p != nil && p.input != nil {
		p.input.Insert(text)
	}
}

// settingsClick is a click while the page shows: a row selects it, one of
// a choice's values picks it, and anywhere outside the box closes the page.
func (m *Model) settingsClick(x, y int) tea.Cmd {
	p := m.settingsPage
	box, bx, by := m.settingsBox()
	if box == "" || x < bx || x >= bx+lipgloss.Width(box) || y < by || y >= by+lipgloss.Height(box) {
		m.closeSettings()
		return nil
	}
	j := y - by - 1
	if j < 0 || j >= min(m.settingsShown(), len(m.settingsRows())-p.top) || x <= bx || x >= bx+lipgloss.Width(box)-1 {
		return nil
	}
	if p.input != nil && p.top+j == p.sel {
		return nil // the box being typed in
	}
	p.sel, p.input, p.capture = p.top+j, nil, false
	r := m.settingsRows()[p.sel]
	if r.key == "theme" {
		m.openThemes()
		return nil
	}
	if r.kind != rowChoice && r.kind != rowBool {
		return nil
	}
	inner, _ := m.settingsInner()
	labels, starts := choiceSpans(r, rowValue(p.set, r), inner-settingsLabelW)
	at := x - (bx + 2 + settingsLabelW)
	for i, s := range starts {
		if at >= s && at < s+ansi.StringWidth(labels[i]) {
			if v := r.choices[i].value; v != rowValue(p.set, r) {
				return m.settingsSave(r, v)
			}
		}
	}
	return nil
}

// settingsHover is what a click at x, y would act on: a value of a choice, or
// the row.
func (m *Model) settingsHover(x, y int) hoverSpot {
	p := m.settingsPage
	box, bx, by := m.settingsBox()
	j, w := y-by-1, lipgloss.Width(box)
	if box == "" || j < 0 || j >= min(m.settingsShown(), len(m.settingsRows())-p.top) || x <= bx || x >= bx+w-1 {
		return hoverSpot{}
	}
	r := m.settingsRows()[p.top+j]
	if r.kind == rowChoice || r.kind == rowBool {
		inner, _ := m.settingsInner()
		labels, starts := choiceSpans(r, rowValue(p.set, r), inner-settingsLabelW)
		from := bx + 2 + settingsLabelW
		for i, s := range starts {
			if n := ansi.StringWidth(labels[i]); x >= from+s && x < from+s+n {
				return rowSpot(from+s, y, n)
			}
		}
	}
	return rowSpot(bx+1, y, w-2)
}

// choiceSpans is how a choice row's value is drawn in room cells: each
// choice's text (the current one in ‹ ›) and where it starts. When they
// don't all fit only the current one is there, and starts is nil.
func choiceSpans(r settingRow, v any, room int) (texts []string, starts []int) {
	cur := choiceAt(r, v)
	at := 0
	for i, c := range r.choices {
		t := c.label
		if i == cur {
			t = "‹ " + t + " ›"
		}
		if i > 0 {
			at += 2
		}
		texts, starts = append(texts, t), append(starts, at)
		at += ansi.StringWidth(t)
	}
	if at > room && cur >= 0 {
		return []string{texts[cur]}, nil
	}
	return texts, starts
}

// settingsInner is the width the page's rows are drawn to, and false when
// the tab area has no room for it: at most settingsWidth, as wide as a
// toast or wider when there is room.
func (m *Model) settingsInner() (int, bool) {
	tabW, tabH := m.tabArea()
	limit := min(settingsWidth, tabW-toastMargin)
	if limit < 12 || tabH < 6 {
		return 0, false
	}
	return limit - 4, true
}

// settingsAbout is the selected row's sentence (or why the file won't
// read), wrapped to inner, and how many lines the page keeps for it: as
// many as the longest sentence needs, one or two.
func (m *Model) settingsAbout(inner int) (lines []string, keep int) {
	p := m.settingsPage
	wrap := func(s string) []string { return strings.Split(ansi.Wordwrap(s, inner, ""), "\n") }
	keep = 1
	all := m.settingsRows()
	for _, r := range all {
		keep = max(keep, min(len(wrap(r.about)), 2))
	}
	// A move is measured, for the page it jumps, before it's clamped.
	text := all[max(min(p.sel, len(all)-1), 0)].about
	if p.broken != nil {
		text = settingsUnreadable(p.broken)
	}
	lines = wrap(text)
	if p.broken != nil {
		keep = max(keep, min(len(lines), 2))
	}
	if len(lines) > keep {
		lines = append(lines[:keep-1], ansi.Truncate(strings.Join(lines[keep-1:], " "), inner, "…"))
	}
	return lines, keep
}

// settingsShown is how many rows show at once: as many as the other
// dropped lists show (about half the window), less the rule and the
// sentence under it when the tab area is too short for them as well.
func (m *Model) settingsShown() int {
	_, tabH := m.tabArea()
	keep := 2
	if inner, ok := m.settingsInner(); ok {
		_, keep = m.settingsAbout(inner)
	}
	return max(min(m.dropShown(len(m.settingsRows())), tabH-3-keep), 1)
}

// directKeyOf is the name of the action or plugin command whose direct key
// is k, or "".
func (m *Model) directKeyOf(k string) string {
	a, ok := m.keymap.Direct(k)
	if !ok {
		return ""
	}
	if m.keymap.IsPlugin(a) {
		for _, c := range m.plugins.Commands {
			if c.ID == string(a) {
				return c.Title
			}
		}
	}
	return a.Label()
}

// settingsSideKeys is how the bottom bar names ←/→.
func (m *Model) settingsSideKeys() string {
	if m.set.Vim {
		return "h/l"
	}
	return "←/→"
}

// settingsBox draws the page, and where its top left goes: the top centre
// of the tab area, as the tab history. It is "" when the area has no room.
func (m *Model) settingsBox() (box string, x, y int) {
	p := m.settingsPage
	if p == nil {
		return "", 0, 0
	}
	t := m.theme
	inner, ok := m.settingsInner()
	if !ok {
		return "", 0, 0
	}
	base := lipgloss.NewStyle().Background(t.Raised)
	room := inner - settingsLabelW
	shown := m.settingsShown()
	all := m.settingsRows()
	end := min(p.top+shown, len(all))
	var rows []string
	for i := p.top; i < end; i++ {
		r := all[i]
		bg := base
		if i == p.sel {
			bg = lipgloss.NewStyle().Background(t.Selected)
		}
		text, muted := bg.Foreground(t.Text), bg.Foreground(t.Muted)
		label := ansi.Truncate(r.label, settingsLabelW-1, "…")
		row := text.Render(label + strings.Repeat(" ", settingsLabelW-ansi.StringWidth(label)))
		row += m.settingsValue(p, r, i == p.sel, room, bg, text, muted)
		rows = append(rows, fitStyled(ansi.Truncate(row, inner, "…"), inner, bg))
	}
	about, keep := m.settingsAbout(inner)
	rule := len(rows)
	rows = append(rows, "")
	for i := range keep {
		line := ""
		if i < len(about) {
			line = about[i]
		}
		rows = append(rows, fitStyled(base.Foreground(t.Muted).Render(line), inner, base))
	}
	box, x, y = m.dropBoxFoot(" Settings ", settingsPast(p.top, len(all)-end), inner, rows)
	// The rule runs from edge to edge, as the box's own edges do.
	lines := strings.Split(box, "\n")
	e := t.Edge
	lines[1+rule] = base.Foreground(t.Focus).Render(e.Left + strings.Repeat(e.Top, inner+2) + e.Right)
	return strings.Join(lines, "\n"), x, y
}

// settingsPast says how many rows are past the page's top and bottom, for
// its bottom edge, and is "" with none.
func settingsPast(above, below int) string {
	var out []string
	if above > 0 {
		out = append(out, strconv.Itoa(above)+" more above")
	}
	if below > 0 {
		out = append(out, strconv.Itoa(below)+" more below")
	}
	if out == nil {
		return ""
	}
	return " " + strings.Join(out, " · ") + " "
}

// settingsValue is row r's value as the page draws it in room cells.
func (m *Model) settingsValue(p *settingsPage, r settingRow, selected bool, room int, bg, text, muted lipgloss.Style) string {
	v := rowValue(p.set, r)
	if selected && p.input != nil {
		shown, _ := settingsInputView(p.input, room)
		s := text.Render(shown)
		if m.set.Vim && p.input.Normal() {
			if tag := "normal"; ansi.StringWidth(shown)+len(tag)+2 <= room {
				s += bg.Render(strings.Repeat(" ", room-ansi.StringWidth(shown)-len(tag))) + muted.Render(tag)
			}
		}
		return s
	}
	if selected && p.capture {
		return bg.Foreground(m.theme.Focus).Render("Press the new prefix")
	}
	switch r.kind {
	case rowChoice, rowBool:
		texts, _ := choiceSpans(r, v, room)
		cur := choiceAt(r, v)
		var out []string
		for i, s := range texts {
			if len(texts) == 1 || i == cur {
				out = append(out, text.Render(s))
			} else {
				out = append(out, muted.Render(s))
			}
		}
		return strings.Join(out, bg.Render("  "))
	case rowNumber:
		n := strconv.Itoa(v.(int))
		if selected {
			n = "‹ " + n + " ›"
		}
		return text.Render(n)
	case rowText, rowKey:
		return text.Render(ansi.Truncate(v.(string), room, "…"))
	case rowWords:
		return text.Render(ansi.Truncate(strings.Join(v.([]string), " "), room, "…"))
	case rowShown:
		if n := v.(int); n > 0 {
			return text.Render(strconv.Itoa(n) + " set")
		}
		return muted.Render("none")
	}
	return ""
}

// settingsInputView is the part of the box's text that fits in room cells,
// and where the cursor is in it.
func settingsInputView(in *Input, room int) (shown string, cursor int) {
	runes := []rune(in.Value())
	before := ansi.StringWidth(string(runes[:min(in.Cursor(), len(runes))]))
	offset := max(before-(room-1), 0)
	return ansi.Truncate(ansi.TruncateLeft(string(runes), offset, ""), room, ""), before - offset
}

// settingsCursor is where the terminal's cursor goes: in the text box, as
// in the rename, or nowhere.
func (m *Model) settingsCursor() *tea.Cursor {
	p := m.settingsPage
	if p == nil || p.input == nil {
		return nil
	}
	box, bx, by := m.settingsBox()
	if box == "" || p.sel < p.top || p.sel >= p.top+m.settingsShown() {
		return nil
	}
	inner, _ := m.settingsInner()
	_, cur := settingsInputView(p.input, inner-settingsLabelW)
	return tea.NewCursor(min(bx+2+settingsLabelW+cur, m.w-1), by+1+p.sel-p.top)
}
