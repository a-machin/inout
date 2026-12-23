package app

// This file is the settings page: a page over settings.json, dropped from
// the top centre of the tab area as the tab history is, with the same keys
// and moves. Each change is written to the file straight away and applied.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/textbox"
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
	rowColour                // a choice of a few colours; Enter types another
	rowLong                  // text over a few lines, typed under the rows
	rowFixed                 // words, for one that can't be changed here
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
	count             func(int) string // a number, or how many a table has, in words
	plugin, name      string
	def               any

	// On a project's page (projectpage.go): the value that counts and what
	// says there is none, where it comes from in a word or two at the right
	// and in a sentence under the rows, and whether u puts it back.
	value        any
	empty        string
	from, source string
	back         bool
}

// picks reports whether r's values are in the row to choose from.
func (r settingRow) picks() bool {
	return r.kind == rowChoice || r.kind == rowBool || r.kind == rowColour
}

// What ends the about sentences when a change isn't seen at once.
var whenApplies = map[settings.Applies]string{
	settings.NewTabs:   " Applies to new tabs.",
	settings.NextStart: " Counts after inout restart, which keeps your tabs running.",
}

func onOff(on, off string) []choice { return []choice{{on, true}, {off, false}} }

func words(ws ...string) []choice {
	out := make([]choice, len(ws))
	for i, w := range ws {
		out[i] = choice{w, w}
	}
	return out
}

var rowKinds = map[settings.Kind]rowKind{settings.Pick: rowChoice, settings.Switch: rowBool, settings.Number: rowNumber,
	settings.Text: rowText, settings.Words: rowWords, settings.Key: rowKey, settings.Table: rowShown}

// inoutRow is the row of InOut's own setting set.
func inoutRow(set settings.Setting) settingRow {
	r := settingRow{key: set.Name, label: set.Label, about: strings.TrimSpace(set.About+" "+set.How) + whenApplies[set.Applies], kind: rowKinds[set.Kind],
		min: set.Min, max: set.Max, step: set.Step, count: set.Count, empty: set.Unset}
	if set.Kind == settings.Table {
		r.about = set.About + " Press e to change it in settings.json. If you slip, InOut says where and keeps what it had." + whenApplies[set.Applies]
	}
	if set.Name == "reopenTabs" {
		r.about = set.About // a restart is all it's about
	}
	if set.Choices != nil {
		for _, c := range set.Choices() {
			r.choices = append(r.choices, choice{c.Label, c.Value})
		}
	}
	return r
}

// settingsRows is every row the page shows, in order: InOut's own, from the
// list of settings, with the plugins' before Extra plugin settings. A project's
// page has the project's instead.
func (m *Model) settingsRows() []settingRow {
	if p := m.settingsPage; p != nil && p.project != "" {
		return m.projectPageRows(p.project)
	}
	var rows []settingRow
	for _, set := range settings.List() {
		if set.Name == "plugins" {
			for _, ps := range m.plugins.Settings {
				rows = append(rows, pluginRow(ps))
			}
		}
		r := inoutRow(set)
		if p := m.settingsPage; p != nil && set.Name == "theme" {
			r.choices = p.themes // read as the page opens
		}
		if set.Name == "plugins" {
			r.value = m.extraPlugins()
		}
		rows = append(rows, r)
	}
	return rows
}

// extraPlugins is how many plugins have something set that no row shows.
func (m *Model) extraPlugins() (n int) {
	s := m.set
	if m.settingsPage != nil {
		s = m.settingsPage.set
	}
	for id, raw := range s.Plugins {
		var obj map[string]json.RawMessage
		json.Unmarshal(raw, &obj)
		for _, ps := range m.plugins.Settings {
			if ps.Plugin == id {
				delete(obj, ps.Key)
			}
		}
		if len(obj) > 0 {
			n++
		}
	}
	return n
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
		about: strings.TrimSpace(ps.About), plugin: ps.Plugin, name: ps.Key}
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
// default when not set or not one the row can show; InOut's from settingValue. A
// project's row has its own.
func rowValue(s settings.Settings, r settingRow) any {
	if r.value != nil {
		return r.value
	}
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

// reach is the cells a click takes as the choice labelled label, drawn at s: a
// colour is one cell wide, so the space either side of it counts.
func (r settingRow) reach(s int, label string) (from, n int) {
	if n = ansi.StringWidth(label); r.kind == rowColour && n == 1 {
		return s - 1, 3
	}
	return s, n
}

// fit is a value in room cells: a folder loses its start, as its name is at
// the end.
func (r settingRow) fit(v string, room int) string {
	if over := ansi.StringWidth(v) - room; r.key == "repo" && over > 0 && room > 1 {
		return "…" + ansi.TruncateLeft(v, over+1, "")
	}
	return ansi.Truncate(v, room, "…")
}

// settingValue is the value of the row with key in s: a bool, int, string,
// []string, or for a shown row how many are set.
func settingValue(s settings.Settings, key string) any {
	set, ok := settings.Named(key)
	if !ok {
		return nil
	}
	v := set.Value(s)
	if set.Kind == settings.Table {
		return reflect.ValueOf(v).Len()
	}
	return v
}

// settingsPage is the page while it shows: where it is, the settings it
// shows (the window's when the file won't read), and the text box or the
// wait for a new prefix, while one is up.
type settingsPage struct {
	dropList
	set        settings.Settings
	broken     error              // why settings.json won't read, or nil
	themeWrong string             // what is wrong with the theme it names
	wrong      []settings.Problem // what is wrong in the file, with its lines now
	themes     []choice
	input      *Input // the text box on the selected row
	capture    bool   // the next key is the new prefix

	project string       // whose settings these are, "" for the main ones
	box     *textbox.Box // the text box under the rows, for one too long for a row
	asked   string       // the change the server has been sent and not yet answered
	said    string       // why the last one was refused, until the next key
	sent    string       // what was in the text box as it was sent
	opened  string       // what the text box opened with
	leaving bool         // esc or a click has said what's typed isn't saved, so the next drops it
	hope    any          // the value asked for on row hopeOn, until the answer
	hopeOn  string
	mix     colourDials // the dials under the rows while a colour is typed
	mixLike string      // the state the colour on them could be taken for
}

// typing reports whether a text box is up.
func (p *settingsPage) typing() bool { return p != nil && (p.input != nil || p.box != nil) }

// toggle is the action whose key opened the page, which closes it.
func (p *settingsPage) toggle() keys.Action {
	if p.project != "" {
		return keys.ProjectSettings
	}
	return keys.Settings
}

// The page's width, edges included, at most.
const settingsWidth = 80

// The width of the labels' column, on the main page and a project's.
const settingsLabelW, projectLabelW = 36, 24

// labelW is the width of the labels' column in a page inner cells wide: in a
// narrow one it leaves room for the values.
func (p *settingsPage) labelW(inner int) int {
	if p.project != "" {
		return projectLabelW
	}
	return min(settingsLabelW, max(inner*3/5, 10))
}

// openSettings drops the page, reading settings.json as it is now.
func (m *Model) openSettings() {
	m.settingsPage = &settingsPage{dropList: newDropList(m.set.Vim), set: m.set}
	m.settingsPage.shown = m.settingsShown
	m.settingsRead()
	m.mode, m.popupShown = modeSettings, false
	m.sayRowless()
}

// settingsRead reads settings.json into the page: the window's settings and
// why when it won't read.
func (m *Model) settingsRead() {
	p := m.settingsPage
	if p.project != "" {
		p.set = m.set // the server sends a project's
		return
	}
	if m.settingsFile == "" {
		p.themes = m.themeChoices(p.set.Theme)
		return
	}
	s, err := settings.Reload(m.settingsFile, m.set)
	if s.Theme == m.set.Theme {
		m.takeTheme(s.Theme) // its own file may have changed
	}
	p.set, p.broken = s, err
	m.pageWrong()
	p.themes = m.themeChoices(s.Theme)
}

// closeSettings takes the page down.
func (m *Model) closeSettings() {
	m.settingsPage = nil
	if m.mode == modeSettings {
		m.mode = modeTab
	}
}

// settingsKey is a key while the page shows, with the text it types. A text
// box or the wait for a new prefix takes it first.
func (m *Model) settingsKey(k, text string) tea.Cmd {
	p := m.settingsPage
	r := m.settingsRows()[p.sel]
	p.said, p.leaving = "", false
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
		if p.mixing(r) && m.mixKey(k) {
			return nil
		}
		switch p.input.Feed(k, text) {
		case Accepted:
			return m.settingsTyped(r)
		case Cancelled:
			p.input, p.asked = nil, ""
		default:
			m.mixTyped(r)
		}
		return nil
	}
	if a, ok := m.keymap.Direct(k); ok && a == p.toggle() && text == "" {
		m.closeSettings() // the key that opens it closes it
		return nil
	}
	if k == "e" && !p.prefixed && !p.nav.Pending() {
		m.settingsEditFile()
		return nil
	}
	if k == "u" && p.project != "" && !p.prefixed && !p.nav.Pending() {
		return m.settingsBack()
	}
	var cmd tea.Cmd
	p.side = func(right bool, count int) { cmd = m.settingsSide(right, count) }
	m.dropKey(&p.dropList, k, len(m.settingsRows()), p.toggle(), func(int) { cmd = m.settingsEnter() }, m.closeSettings)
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
	if p.mixing(m.settingsRows()[p.sel]) {
		return append([]Hint{{Key: "←/→", Label: strings.ToLower(dialNames[p.mix.on])}, {Key: "⇥", Label: "next dial", Press: "tab"}}, fieldHints("save")...)
	}
	if p.typing() {
		return fieldHints("save")
	}
	if p.capture {
		return []Hint{{Key: "esc", Label: "cancel", Press: "esc"}}
	}
	side, enter := Hint{Key: m.settingsSideKeys(), Label: "change"}, Hint{Key: "⏎", Label: "edit", Press: "enter"}
	var out []Hint
	r := m.settingsRows()[p.sel]
	switch r.kind {
	case rowChoice, rowBool:
		if enter.Label = "next"; m.settingsRows()[p.sel].key == "theme" {
			enter.Label = "choose"
		}
		out = []Hint{enter, side}
	case rowNumber:
		out = []Hint{enter, side}
	case rowColour:
		enter.Label = "mix one"
		out = []Hint{side, enter}
	case rowText, rowWords, rowKey, rowLong:
		out = []Hint{enter}
	}
	if r.back {
		out = append(out, Hint{Key: "u", Label: "put back", Press: "u"})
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
	v := p.now(r)
	p.asked = "" // an answer still to come isn't about the box that opens now
	defer func() { p.opened, p.leaving = p.typed(), false }()
	switch r.kind {
	case rowChoice, rowBool:
		return m.settingsSave(r, r.choices[(choiceAt(r, v)+1)%len(r.choices)].value)
	case rowNumber:
		p.input = NewInput(strconv.Itoa(v.(int)), m.set.Vim)
	case rowText:
		p.input = NewInput(v.(string), m.set.Vim)
	case rowColour:
		m.mixOpen(v.(string))
	case rowLong:
		p.box = aboutBox(v.(string))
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
	v := p.now(r)
	dir := -count
	if right {
		dir = count
	}
	switch r.kind {
	case rowChoice, rowBool, rowColour:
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
	if p.project != "" {
		m.projectTyped(r, typed)
		return nil
	}
	var v any
	switch r.kind {
	case rowNumber:
		n, err := strconv.Atoi(typed)
		switch {
		case err != nil:
			m.notice = r.named() + " must be a number"
			return nil
		case n < r.min || n > r.max:
			m.notice = r.named() + " must be " + strconv.Itoa(r.min) + " to " + strconv.Itoa(r.max)
			return nil
		}
		v = n
	case rowText:
		if typed == "" && r.empty == "" {
			m.notice = r.named() + " can't be empty"
			return nil
		}
		v = typed
	case rowWords:
		ws := strings.Fields(typed)
		if len(ws) == 0 {
			m.notice = r.named() + " can't be empty"
			return nil
		}
		v = ws
	}
	if set, ok := settings.Named(r.key); ok {
		if err := set.Check(v); err != nil {
			m.notice = r.named() + strings.TrimPrefix(err.Error(), set.Name)
			return nil
		}
	}
	cmd := m.settingsSave(r, v)
	if p.broken == nil && reflect.DeepEqual(rowValue(p.set, r), v) {
		p.input = nil // saved, whatever else the strip has to say
	}
	return cmd
}

// settingsSave writes r's new value v to settings.json, then loads the file
// again, applies it and tells the server. A file that won't read is never
// written: the strip says so.
func (m *Model) settingsSave(r settingRow, v any) tea.Cmd {
	p := m.settingsPage
	if p.project != "" {
		return m.projectSave(r, v)
	}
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
	m.pageWrong()
	p.themes = m.themeChoices(p.set.Theme)
	return m.motionRead()
}

// settingsEditFile opens settings.json in the edit program as a new tab
// after this one, which the window goes to, and closes the page. From a
// project's page it's the project's.
func (m *Model) settingsEditFile() {
	file := m.settingsFile
	if id := m.settingsPage.project; id != "" {
		file = paths.ProjectSettings(id)
	}
	if file == "" {
		m.notice = "This window has no settings.json to open."
		return
	}
	edit := m.set.Edit
	if p := m.settingsPage; p.broken == nil {
		edit = p.set.Edit // the file's, as the page shows it
	}
	m.closeSettings()
	argv := append(slices.Clone(edit), file)
	m.askNewTab(protocol.Message{Kind: "command", Cwd: filepath.Dir(file), Argv: argv})
}

// setupTab opens a tab where inout config does what sub says ("save", "load"
// or "undo") with the user's setup, asking what it needs to.
func (m *Model) setupTab(sub string) {
	exe, err := os.Executable()
	if err != nil {
		m.notice = "Can't find InOut's own program: " + err.Error()
		return
	}
	m.askNewTab(protocol.Message{Kind: "command", Argv: []string{exe, "config", sub, "--wait"}})
}

// settingsPaste is a paste while the page shows: into the text box, if one is up.
func (m *Model) settingsPaste(text string) {
	p := m.settingsPage
	if p != nil {
		p.leaving = false
	}
	if p != nil && p.input != nil {
		p.input.Insert(text)
	} else if p != nil && p.box != nil {
		p.box.Update(tea.PasteMsg{Content: text})
	}
}

// settingsKeeps is a click that would take the text box down: it reports
// whether the box stays, the first time, as it has something not saved.
func (m *Model) settingsKeeps() bool {
	p := m.settingsPage
	if !p.typing() || p.leaving || !p.unsaved() {
		return false
	}
	p.leaving = true
	why := "Not saved. Another click drops what you typed, enter saves it."
	if p.box != nil {
		p.said = why
	} else {
		m.notice = why // under the rows there may be no room, as with a colour's dials
	}
	return true
}

// unsaved reports whether the text box has something that isn't saved or on
// its way to be.
func (p *settingsPage) unsaved() bool {
	saving := p.asked != "" && p.typed() == p.sent
	return !saving && strings.TrimSpace(p.typed()) != strings.TrimSpace(p.opened)
}

// settingsClick is a click while the page shows: a row selects it, one of
// a choice's values picks it, and anywhere outside the box closes the page.
func (m *Model) settingsClick(x, y int) tea.Cmd {
	p := m.settingsPage
	box, bx, by := m.settingsBox()
	if box == "" || x < bx || x >= bx+lipgloss.Width(box) || y < by || y >= by+lipgloss.Height(box) {
		if !m.settingsKeeps() {
			m.closeSettings()
		}
		return nil
	}
	j := y - by - 1
	if p.mixing(m.settingsRows()[p.sel]) && m.mixClick(x-bx-2, j-min(m.settingsShown(), len(m.settingsRows())-p.top)-1) {
		return nil
	}
	if j < 0 || j >= min(m.settingsShown(), len(m.settingsRows())-p.top) || x <= bx || x >= bx+lipgloss.Width(box)-1 {
		return nil
	}
	if p.typing() && p.top+j == p.sel {
		return nil // the box being typed in
	}
	if m.settingsKeeps() {
		return nil
	}
	p.sel, p.input, p.capture = p.top+j, nil, false
	p.box, p.asked, p.said = nil, "", ""
	r := m.settingsRows()[p.sel]
	if r.key == "theme" {
		m.openThemes()
		return nil
	}
	if !r.picks() {
		return nil
	}
	inner, _ := m.settingsInner()
	labels, starts := choiceSpans(r, rowValue(p.set, r), p.room(inner))
	at := x - (bx + 2 + p.labelW(inner))
	for i, s := range starts {
		if s, n := r.reach(s, labels[i]); at >= s && at < s+n {
			if v := r.choices[i].value; v != p.now(r) {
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
	if r.picks() {
		inner, _ := m.settingsInner()
		labels, starts := choiceSpans(r, rowValue(p.set, r), p.room(inner))
		from := bx + 2 + p.labelW(inner)
		for i, s := range starts {
			if s, n := r.reach(s, labels[i]); x >= from+s && x < from+s+n {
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

// settingsAboutMost is the most lines kept for the sentences under the rows.
const settingsAboutMost = 6

// settingsAbout is the selected row's sentence (or why the file won't
// read), wrapped to inner, and how many lines the page keeps for it: as
// many as the longest one needs, up to settingsAboutMost.
func (m *Model) settingsAbout(inner int) (lines []string, keep int) {
	p := m.settingsPage
	if p.project != "" {
		_, tabH := m.tabArea()
		rows, keep := m.settingsRows(), min(projectFootLines(inner), tabH-4)
		return m.projectFoot(rows[max(min(p.sel, len(rows)-1), 0)], inner, keep), keep
	}
	wrap := func(s string) []string { return strings.Split(ansi.Wordwrap(s, inner, ""), "\n") }
	keep = 1
	all := m.settingsRows()
	for _, r := range all {
		keep = max(keep, min(len(wrap(r.about)), settingsAboutMost))
	}
	// A move is measured, for the page it jumps, before it's clamped.
	text := all[max(min(p.sel, len(all)-1), 0)].about
	if p.broken != nil {
		text = settingsUnreadable(p.broken)
	} else if wrong := m.wrongWith(all[max(min(p.sel, len(all)-1), 0)].key); wrong != "" {
		text = wrong
	}
	lines = wrap(text)
	_, tabH := m.tabArea()
	if p.broken != nil {
		keep = max(keep, min(len(lines), settingsAboutMost))
	}
	keep = max(min(keep, tabH-4), 1) // the box's edges, the rule and a row go first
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
	labelW, room := p.labelW(inner), p.room(inner)
	tagW := inner - labelW - room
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
		label := ansi.Truncate(r.label, labelW-1, "…")
		row := text.Render(label + strings.Repeat(" ", labelW-ansi.StringWidth(label)))
		value := m.settingsValue(p, r, i == p.sel, room, bg, text, muted)
		row += value
		if tag := r.tag(tagW); tag != "" {
			style := muted
			if r.back {
				style = text
			}
			row += bg.Render(strings.Repeat(" ", max(inner-labelW-lipgloss.Width(value)-ansi.StringWidth(tag), 0))) + style.Render(tag)
		}
		rows = append(rows, fitStyled(ansi.Truncate(row, inner, "…"), inner, bg))
	}
	about, keep := m.settingsAbout(inner)
	title := " Settings "
	if p.project != "" {
		title = " Settings · " + ansi.Truncate(m.projectName(p.project), max(inner-20, 1), "…") + " "
	}
	rule := len(rows)
	rows = append(rows, "")
	for i := range keep {
		line := ""
		if i < len(about) {
			line = about[i]
		}
		if strings.Contains(line, "\x1b") { // a dial, in its own colours
			rows = append(rows, fitStyled(line, inner, base))
			continue
		}
		rows = append(rows, fitStyled(base.Foreground(t.Muted).Render(line), inner, base))
	}
	box, x, y = m.dropBoxFoot(title, settingsPast(p.top, len(all)-end), inner, rows)
	// The rule runs from edge to edge, as the box's own edges do.
	lines := strings.Split(box, "\n")
	e := t.Edge
	lines[1+rule] = base.Foreground(t.Focus).Render(e.Left + strings.Repeat(e.Top, inner+2) + e.Right)
	return strings.Join(lines, "\n"), x, y
}

// room is how many of a row's inner cells its value has: what the label
// leaves, less where it comes from on a project's page.
func (p *settingsPage) room(inner int) int {
	room := inner - p.labelW(inner)
	switch {
	case p.project == "":
	case inner < 60:
		room -= len(ownTag) + 1
	default:
		room -= len(fromMain) + 1
	}
	return room
}

// ownTag is fromProject on a narrow page, which leaves the others out: the
// sentence under the rows says them.
const ownTag = "own"

// tag is what the right of the row says in w cells of where its value comes from.
func (r settingRow) tag(w int) string {
	switch {
	case w > len(r.from):
		return r.from
	case r.from == fromProject:
		return ownTag
	}
	return ""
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
		return bg.Foreground(m.theme.Focus).Render("Press the new key")
	}
	if v == "" && r.empty != "" {
		return muted.Render(ansi.Truncate(r.empty, room, "…"))
	}
	switch r.kind {
	case rowColour:
		texts, _ := choiceSpans(r, v, room)
		var out []string
		for i, s := range texts {
			hex, _ := r.choices[i].value.(string)
			if len(texts) == 1 {
				hex, _ = v.(string)
			}
			style := muted
			if hex != "" {
				style = bg.Foreground(m.inks.of(m.theme, hex).fg)
			} else if v == "" {
				style = text
			}
			out = append(out, style.Render(s))
		}
		return strings.Join(out, bg.Render("  "))
	case rowLong:
		return text.Render(ansi.Truncate(cleanWhole(v.(string)), room, "…"))
	case rowFixed:
		return muted.Render(r.fit(v.(string), room))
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
		n := numberWords(r, v.(int))
		if selected {
			n = "‹ " + n + " ›"
		}
		return text.Render(n)
	case rowText, rowKey:
		return text.Render(r.fit(v.(string), room))
	case rowWords:
		return text.Render(ansi.Truncate(strings.Join(v.([]string), " "), room, "…"))
	case rowShown:
		if n := v.(int); n > 0 {
			return text.Render(ansi.Truncate(r.count(n), room, "…"))
		}
		return muted.Render(ansi.Truncate(r.count(0), room, "…"))
	}
	return ""
}

// numberWords is n as row r says it: "after 30 quiet minutes", "never".
func numberWords(r settingRow, n int) string {
	if r.count == nil { // a plugin's
		return strconv.Itoa(n)
	}
	return r.count(n)
}

// named is r's name where it's part of a sentence.
func (r settingRow) named() string { return `"` + r.label + `"` }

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
	_, cur := settingsInputView(p.input, p.room(inner))
	return tea.NewCursor(min(bx+2+p.labelW(inner)+cur, m.w-1), by+1+p.sel-p.top)
}
