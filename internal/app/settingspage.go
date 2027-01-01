package app

// This file is each setting as a row of the settings place (place.go): what it
// says, how it's changed, and saving it.

import (
	"cmp"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/spend"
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
	rowOpens                 // not a setting: enter opens something
	rowChange                // a change made to one, which enter undoes
	rowReset                 // putting them all back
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
	declared          settings.PluginSetting // what the plugin says it can be
	misfit            bool                   // and the file has something else, so value isn't what's there
	def               any

	project string // whose it is, "" for the main settings
	group   string
	heading string // over it in its group, "" for none
	item    string // for a row of an editor's, which of its items
	shows   string // and what's at the right of it
	entry   settings.Entry

	value   any    // what it is now
	empty   string // what's said when that's nothing
	changed bool   // it isn't at its default, or is the project's own
	usual   string // its default in words, "" for one that has none
	when    string // when a change counts, "" for at once
	wrong   string // what is wrong with it in the file, with its line

	// For a project's (projectpage.go): where its value comes from in a word or
	// two and in a sentence, and whether u puts it back.
	from, source string
	back         bool

	costs bool // turning it on spends the user's plan
	idle  bool // for the one that puts them all back: there's none it can
}

// picks reports whether r's values are in the row to choose from.
func (r settingRow) picks() bool {
	return r.kind == rowChoice || r.kind == rowBool || r.kind == rowColour
}

// typed reports whether r's value is typed. Going into one opens its box, so
// that no letter is a key there.
func (r settingRow) typed() bool {
	return r.kind == rowNumber || r.kind == rowText || r.kind == rowWords || r.kind == rowLong
}

// whenApplies is when a change counts, for one that isn't at once.
var whenApplies = map[settings.Applies]string{
	settings.NewTabs:   "in new tabs",
	settings.NextStart: "when InOut next starts",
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
	r := settingRow{key: set.Name, label: set.Label, about: strings.TrimSpace(set.About + " " + set.How), group: set.Group, kind: rowKinds[set.Kind],
		min: set.Min, max: set.Max, step: set.Step, count: set.Count, empty: set.Unset, when: whenApplies[set.Applies], costs: set.Costs, entry: set.Entry()}
	switch set.Kind {
	case settings.Key:
		r.about = set.About + " The new one needs ctrl or alt in it."
	}
	if set.Choices != nil {
		for _, c := range set.Choices() {
			r.choices = append(r.choices, choice{c.Label, c.Value})
		}
	}
	return r
}

// settingsRows is every row there is: the main settings', then those of the
// project the place is on.
func (m *Model) settingsRows() []settingRow {
	p := m.settingsPage
	rows := append(setupRows(), m.mainRows()...)
	for i := range rows {
		if groupOf(rows[i]) == "Setup" && rows[i].heading == "" {
			rows[i].heading = "This computer" // under those for another
		}
	}
	if p.here != "" {
		name := cleanWhole(m.projectName(p.here)) + "'s own settings"
		rows = append(rows, settingRow{key: projectKey, label: name, kind: rowOpens, group: "Projects", value: "", empty: "›",
			about: "What this project has of its own: its name, colour, agent and the rest.", entry: settings.Entry{Name: projectKey, Label: name}})
	}
	if p.broken != nil {
		rows = append([]settingRow{{key: brokenKey, label: "Open settings.json", kind: rowOpens, value: "", empty: "›", entry: settings.Entry{Name: brokenKey, Label: "Open settings.json"},
			about: "You can still look round. InOut is using the settings it read last, and they can be changed again once the file is put right. Each time InOut starts with it like this, sessions don't share its tools, which takes about 9 MB more for each."}}, rows...)
	}
	for i := range rows {
		if key := rows[i].wrongKey(); key != "" {
			rows[i].wrong = cmp.Or(rows[i].wrong, m.wrongWith(key))
		}
	}
	if p.here != "" {
		rows = append(rows, m.projectPageRows(p.here)...)
	}
	rows = append(rows, m.changeRows()...)
	if _, goes, stays := m.mainChanged(rows); len(goes)+len(stays) > 0 && p.broken == nil {
		about := "There's nothing to put back."
		if len(goes) > 0 {
			about = plural(len(goes), "setting") + " will go back to how InOut came: " + strings.Join(goes, ", ") + ". What you've set for a project stays. It's one change, so one undo brings them all back."
		}
		if len(stays) > 0 {
			about += " Not " + strings.Join(stays, ", ") + ": undo couldn't bring back a value that isn't kept, as it could be a password."
		}
		rows = append(rows, settingRow{key: resetKey, label: "Put all back to how InOut comes…", kind: rowReset, group: groupChanged,
			about: about, idle: len(goes) == 0,
			entry: settings.Entry{Name: resetKey, Label: "Put all back to how InOut comes", Find: "every setting reset defaults factory restore clear all"}})
	}
	return rows
}

// mainRows are the main settings' rows.
func (m *Model) mainRows() []settingRow {
	p := m.settingsPage
	var rows []settingRow
	for _, set := range settings.List() {
		if set.Name == "plugins" {
			for _, ps := range m.plugins.Settings {
				r := pluginRow(ps)
				r.heading, _ = m.pluginName(ps.Plugin)
				r.value = rowValue(p.set, r)
				raw := pluginValue(p.set, r)
				r.misfit = raw != nil && !sameValue(raw, r.value)
				r.changed, r.usual = r.misfit || r.value != r.def, m.settingWords(r, r.def)
				rows = append(rows, r)
			}
		}
		r := inoutRow(set)
		if set.Name == "theme" {
			r.choices = p.themes // read as the place opens
		}
		def := p.usually[set.Name]
		r.value, r.changed = settingValue(p.set, set.Name), set.Changed(p.set, def)
		if set.Kind != settings.Table {
			r.usual = m.settingWords(r, def)
		} else {
			r.usual = r.empty
		}
		switch set.Name {
		case "theme":
			rows = append(rows, m.themeRows(r)...)
			continue
		case "plugins":
			n, _ := m.extraPlugins()
			r.value, r.changed = n, n > 0
		}
		rows = append(rows, m.itemRows(r)...)
	}
	return pluginsTogether(rows)
}

// pluginsTogether is rows with each plugin's under one heading, those it
// declares first, in the order the headings first come.
func pluginsTogether(rows []settingRow) []settingRow {
	is := func(r settingRow) bool { return r.plugin != "" || r.key == "plugins" }
	from := slices.IndexFunc(rows, is)
	if from < 0 {
		return rows
	}
	to := from
	order := map[string]int{}
	for ; to < len(rows) && is(rows[to]); to++ {
		if _, ok := order[rows[to].heading]; !ok {
			order[rows[to].heading] = len(order)
		}
	}
	slices.SortStableFunc(rows[from:to], func(a, b settingRow) int { return order[a.heading] - order[b.heading] })
	return rows
}

// extraPlugins is how many plugins have something set that no row shows, and
// the names of those settings, as gone.token.
func (m *Model) extraPlugins() (n int, names []string) {
	for id, raw := range m.settingsPage.set.Plugins {
		var obj map[string]json.RawMessage
		_ = json.Unmarshal(raw, &obj) // one that isn't an object has nothing in it
		for _, ps := range m.plugins.Settings {
			if ps.Plugin == id {
				delete(obj, ps.Key)
			}
		}
		if len(obj) > 0 {
			n++
		}
		for key := range obj {
			names = append(names, cleanWhole(id+"."+key))
		}
	}
	slices.Sort(names)
	return n, names
}

// The rows that aren't settings: the way to the project's, and to a file that
// won't read.
const (
	projectKey    = "(project)"
	brokenKey     = "(broken)"
	decidesRowKey = "(decides)" // opens the sliders from a project's settings
)

// itemRows is r, or the rows of the editor that changes it when it has some.
func (m *Model) itemRows(r settingRow) []settingRow {
	e := m.editor(r.project, r.key)
	if e == nil || len(e.Items()) == 0 {
		return []settingRow{r}
	}
	var rows []settingRow
	for _, it := range e.Items() {
		one := r
		one.item, one.label, one.about, one.shows, one.entry = it.Name, it.Label, it.About, it.Value, it.Entry
		one.entry.Find += " " + r.label // the setting's own name finds them all
		one.heading, one.changed, one.wrong = it.Heading, it.Changed, it.Wrong
		rows = append(rows, one)
	}
	return rows
}

// pluginRow is a plugin's setting as a row like InOut's own of its kind.
func pluginRow(ps protocol.PluginSetting) settingRow {
	r := settingRow{key: "plugins." + ps.Plugin + "." + ps.Key, label: ps.Title,
		about: ps.About, plugin: ps.Plugin, name: ps.Key, group: "Plugins", heading: ps.Plugin, declared: declaredOf(ps)}
	r.entry = settings.Entry{Name: r.key, Label: ps.Title, About: ps.About, Choices: ps.Choices}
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
		r.kind, r.def, r.empty = rowText, "", "not set"
		if d, ok := ps.Default.(string); ok {
			r.def = d
		}
		if r.key == "plugins.notes.claude" {
			r.empty = "your usual claude"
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
	set        settings.Settings  // the window's when the file won't read
	broken     error              // why settings.json won't read, or nil
	themeWrong string             // what is wrong with the theme it names
	wrong      []settings.Problem // what is wrong in the file, with its lines now
	themes     []choice
	usually    map[string]any // each setting's default
	here       string         // the project whose settings are there too, "" for none

	rows    []settingRow
	editors map[string]placeEditor
	facts   placeFacts
	// entering is whether the click being handled is the one that goes into an
	// editor, which was drawn as it is from outside.
	entering bool
	// giveBack puts back what was typed for changes that weren't saved.
	giveBack  []func(m *Model)
	formsBack []refusedForm     // forms whose changes weren't saved, to put back
	formSaves map[[2]string]int // how many times the form of a setting's entry has been saved
	presses   int               // how many keys, clicks and pastes have come
	justType  bool              // the last of them typed something, or asked for one setting
	finder    *settings.Finder
	find      *Input                 // the finding line
	agents    []protocol.AgentChoice // that agentsOf's sessions could run, as last asked with agentsAsk
	agentsOf  string
	agentsAsk string
	noKey     string // what's said when a key is typed there that nothing has
	group     string // the group in the middle when nothing is typed there
	list      []placeLine
	sel       string // the selected row's id
	top       int    // the first line in the middle that's drawn
	moving    bool   // with vim keys, esc has stopped the typing in the list, so letters move
	inside    bool   // the keys are in the selected setting, where letters are keys
	aside     bool   // the settings are out of the way, in a strip under the window
	on        int    // and on this one of its choices
	nav       *keys.Nav

	input       *Input                // the text box on the selected setting
	box         *textbox.Box          // the text box for one of a few lines
	asks        []settingAsk          // what the server has been asked and hasn't answered, oldest first
	said        string                // why the last one was refused, or when it counts, until the next key
	kept        bool                  // it's the second
	opened      string                // what the text box opened with
	refusedText map[string]settingAsk // by row, what was typed and left while it was being saved, and then wasn't
	barKeys     string                // the bottom bar in the pictures, with the keys as they're set
	mixed       bool                  // a colour's box was the last thing used, not its choices
	leaving     bool                  // leaving has been asked for once, with something unsaved
	leavingFor  string                // and what for: a group, a row, or a word for a way out
	closedOn    int                   // what presses was as the place last closed
	mix         colourDials           // the dials while a colour is typed
	mixLike     string                // the state the colour on them could be taken for

	moves   []placeMove       // what has been changed, newest first (placechanges.go)
	stays   string            // the row kept in Changed though it's back at its default, until it's left
	older   bool              // Changed has them all
	news    string            // what just happened, on the last line until the next key
	refused []string          // the changes that couldn't be undone
	before  map[string]string // what each was before it last changed, by project and name
}

// typing reports whether a text box is up.
func (p *settingsPage) typing() bool { return p != nil && (p.input != nil || p.box != nil) }

// choiceAt is which of r's choices v is, or -1.
func choiceAt(r settingRow, v any) int {
	return slices.IndexFunc(r.choices, func(c choice) bool { return c.value == v })
}

// placeChange is one change to one setting.
type placeChange struct {
	Project string // "" for the main settings
	Name    string // as in settings.json
	To      any    // the whole value, or nil to put it back to the default
	// Whole says To is all of a table that one entry was changed in, made from
	// what the window has. If the file has another by then, it isn't saved.
	Whole bool
	// Refused is what to do when it wasn't saved for that, once the rows show
	// what the file has.
	Refused func(m *Model)
}

var errMeanwhile = errors.New("it was changed in the file just before, so look at it and try again")

// changeWhole is changeSetting for a table that c changes one entry of: what
// was put in the file by hand meanwhile isn't written over.
func (m *Model) changeWhole(c placeChange, next settings.File) error {
	return m.settingChange(next, nil, m.writeWhole(c), func(m *Model, err error) {
		if p := m.settingsPage; p != nil && c.Refused != nil && errors.Is(err, errMeanwhile) {
			p.giveBack = append(p.giveBack, c.Refused)
		}
		m.settingSaved(err)
	})
}

// writeWhole is what writes c, unless the file has another table by then than
// the window has now. It doesn't touch the Model.
func (m *Model) writeWhole(c placeChange) func() error {
	had := m.files.settings.Raw(c.Name)
	file, log, declared := m.settingsFile, m.settingsLog, m.declared()
	return func() error {
		if !settings.SameValue(settings.Read(file).Raw(c.Name), had) {
			return errMeanwhile
		}
		if c.To == nil {
			return makeChange(file, log, settingslog.Change{Move: settings.Move{Name: c.Name}, Declared: declared})
		}
		return makeSetting(file, log, c.Name, c.To, declared)
	}
}

// changeInPlace is the one way the place changes a setting. It shows at once
// and is saved behind the keys. The error is why it can't be, to say beside
// what was typed: a change that would give the file a mistake it hasn't got is
// one.
func (m *Model) changeInPlace(c placeChange) error {
	p := m.settingsPage
	switch {
	case c.Project != "":
		text, clear := "", c.To == nil
		switch v := c.To.(type) {
		case string:
			text = v
		case bool:
			text = strconv.FormatBool(v)
		case int:
			text = strconv.Itoa(v)
		}
		m.askSetting(c.Project, c.Name, text, clear)
		return nil
	case m.settingsFile == "":
		return errors.New("This window has no settings.json to write.")
	case p.broken != nil && c.To == nil: // it may have been put right, so it's tried
		return m.clearSetting(c.Name)
	case p.broken != nil:
		return m.changeSetting(c.Name, c.To)
	}
	next, err := m.files.settings.Without(c.Name)
	if c.To != nil {
		next, err = m.files.settings.With(c.Name, c.To)
	}
	if err != nil {
		return err
	}
	if s, err := next.Settings(m.set); err != nil {
		return err
	} else if wrong, found := m.newMistake(s); found {
		return errors.New(wrong.Text)
	}
	if c.Whole {
		return m.changeWhole(c, next)
	}
	if c.To == nil {
		return m.clearSetting(c.Name)
	}
	return m.changeSetting(c.Name, c.To)
}

// newMistake is what is wrong in s that isn't in the settings the window has.
func (m *Model) newMistake(s settings.Settings) (settings.Problem, bool) {
	for _, now := range m.problemsIn(s) {
		if !slices.ContainsFunc(m.settingsWrong, func(was settings.Problem) bool { return was.Key == now.Key && was.Text == now.Text }) {
			return now, true
		}
	}
	return settings.Problem{}, false
}

// asWritten is what the file has for a main setting that is a table, a mistake
// in it included, for an editor to start from.
func (m *Model) asWritten(name string) json.RawMessage { return m.files.settings.Raw(name) }

// placeWrong is what is wrong with a main setting, each with its line.
func (m *Model) placeWrong(name string) []settings.Problem {
	return slices.DeleteFunc(slices.Clone(m.settingsPage.wrong), func(p settings.Problem) bool { return !about(p, name) })
}

// settingsTyped is Enter in the text box: the value is checked, and saved
// when it will do. One that won't is refused under it, and the box stays for
// another go.
func (m *Model) settingsTyped(r settingRow) {
	p := m.settingsPage
	typed := strings.TrimSpace(p.input.Value())
	if r.project != "" {
		m.projectTyped(r, p.input.Value())
		return
	}
	if typed == strings.TrimSpace(p.opened) && r.wrong == "" && !r.misfit {
		p.input = nil // untouched: a change made meanwhile stands
		return
	}
	if typed == "" && m.emptyPutsBack(r) {
		p.input = nil
		m.settingsBack()
		return
	}
	var v any = typed
	switch r.kind {
	case rowNumber:
		n, err := strconv.Atoi(typed)
		switch {
		case err != nil:
			p.said = r.named() + " must be a number"
			return
		case n < r.min || n > r.max:
			p.said = r.named() + " must be " + strconv.Itoa(r.min) + " to " + strconv.Itoa(r.max)
			return
		}
		v = n
	case rowWords:
		// Not at a no-break or full-width space, which can be in a path.
		v = strings.FieldsFunc(typed, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' })
	}
	if typed == "" && (r.misfit || hides(r, p.now(r))) {
		p.input = nil // what it has stays: "Use default" is what clears it
		return
	}
	if typed == "" && (r.kind == rowWords || r.empty == "") {
		p.said = r.named() + " can't be empty"
		return
	}
	if set, ok := settings.Named(r.key); ok {
		if err := set.Check(v); err != nil {
			p.said = r.named() + strings.TrimPrefix(err.Error(), set.Name)
			return
		}
	}
	if m.settingsSave(r, v); p.broken == nil && (p.said == "" || p.kept) {
		p.input = nil
	}
}

// settingsSave gives r a new value, nil for its default. Why it can't is said
// under it.
func (m *Model) settingsSave(r settingRow, v any) {
	p := m.settingsPage
	p.kept = false
	if r.project != "" {
		m.projectSaid(r, v)
		m.projectSave(r, v)
		return
	}
	from, to, had := m.placeValue(r), r.usual, m.files.settings.Taken(r.fileKey())
	if v != nil {
		to = m.settingWords(r, v)
	}
	if err := m.settingGive(r, v); err != nil {
		p.said = sentence(err.Error())
		return
	}
	if p.broken == nil {
		m.placeSaid(r, from, to, m.undoable(r.fileKey(), had, m.files.settings.Raw(r.fileKey())))
	}
	if r.when != "" && p.broken == nil {
		p.said, p.kept = "Saved. It takes effect "+r.when+".", true
	}
}

// settingGive makes v the value of r. What the server refuses of a project's
// it says itself.
func (m *Model) settingGive(r settingRow, v any) (err error) {
	if r.project != "" {
		m.projectSave(r, v)
		return nil
	}
	if r.fileKey() == "theme" && r.key != "theme" {
		if v, err = m.themeFor(r, v); err != nil {
			return err
		}
	}
	return m.changeInPlace(placeChange{Name: r.fileKey(), To: v, Whole: m.oneOfPair(v)})
}

// settingsBack puts the selected setting back: a main one to its default, and
// a project's to what it is without the project.
func (m *Model) settingsBack() {
	r, ok := m.settingsPage.row()
	switch {
	case !ok || r.item != "" || !m.shutBox("put back"):
	case r.project != "" && r.back:
		m.askSetting(r.project, r.key, "", true)
	case r.project == "" && (r.changed || r.wrong != ""):
		m.settingsSave(r, nil)
	}
}

// settingsEditFile opens settings.json, or a project's for one of its rows, in
// the edit program as a new tab after this one, which the window goes to.
func (m *Model) settingsEditFile() {
	p, file := m.settingsPage, m.settingsFile
	if r, ok := p.row(); ok && r.project != "" {
		file = paths.ProjectSettings(r.project)
	}
	if file == "" {
		m.notice = "This window has no settings.json to open."
		return
	}
	edit := m.set.Edit
	if p.broken == nil {
		edit = p.set.Edit // the file's, as the place shows it
	}
	m.closeFloats()
	m.askNewTab(protocol.Message{Kind: "command", Cwd: filepath.Dir(file), Argv: append(slices.Clone(edit), file)})
}

// wrongKey is what a mistake with r is called: an editor's row has its own.
func (r settingRow) wrongKey() string {
	switch {
	case r.item != "" && r.key != "keys":
		return "" // its editor says which it's on, as a name can start another
	case r.item != "":
		return r.key + "." + r.item
	}
	return r.key
}

// numberWords is n as row r says it: "after 30 idle hours", "never".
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

// mainChanged is the main settings in rows that aren't as InOut comes. names
// are those that can be put back together, by name in the file, and goes is
// what they're called. stays is the rest: undo couldn't bring back a value the
// list of changes doesn't keep, whether or not it's shown.
func (m *Model) mainChanged(rows []settingRow) (names, goes, stays []string) {
	seen := map[string]bool{}
	for _, r := range rows {
		key := r.fileKey()
		if !r.changed || r.project != "" || seen[key] {
			continue
		}
		seen[key] = true
		label := r.label
		if set, ok := settings.Named(key); ok && r.item != "" {
			label = set.Label // r is one of its entries
		}
		if key == "theme" && r.key != key {
			label = "Theme (light and dark)"
		}
		switch {
		case key == "plugins":
			_, extra := m.extraPlugins()
			stays = append(stays, extra...)
		case m.undoable(key, m.files.settings.Taken(key), nil):
			names, goes = append(names, key), append(goes, label)
		case r.plugin != "":
			stays = append(stays, r.plugin+"."+r.name)
		default:
			stays = append(stays, label)
		}
	}
	return names, goes, stays
}

// undoable reports whether the setting called name can be put back to what the
// file had for it, which is had, once it has been given to.
func (m *Model) undoable(name string, had []json.RawMessage, to json.RawMessage) bool {
	return settingslog.Returns(settings.Move{Name: name, To: to}, had, m.declared())
}

// projectSaid is placeSaid of a project's r given v, nil for the main one's.
func (m *Model) projectSaid(r settingRow, v any) {
	to := r.usual
	if v != nil {
		to = m.settingWords(r, v)
	}
	var had []json.RawMessage
	if r.changed {
		raw, _ := settings.Raw(m.settingsPage.now(r))
		had = append(had, raw)
	}
	var next json.RawMessage
	if v != nil {
		next, _ = settings.Raw(v)
	}
	m.placeSaid(r, m.placeValue(r), to, m.undoable(r.key, had, next))
}

// idleWhy is what stops the main setting r from doing anything as things are, or
// "".
func (m *Model) idleWhy(r settingRow) string {
	set, by := m.settingsPage.set, ""
	if r.project == "" && r.key == "improvements.enabled" && set.Improvements.Enabled && set.TokenUse == string(spend.Low) {
		return spend.Off + ", so none starts by itself."
	}
	if r.key == "plugins.notes.record" && summariesOff(set) {
		return spend.Off + ", so none is written by itself."
	}
	switch {
	case r.project != "":
	case strings.HasPrefix(r.key, "notifications.") && !set.Notify:
		by = "notify"
	case strings.HasPrefix(r.key, "improvements.") && r.key != "improvements.enabled" && r.key != "improvements.excerpts" && !set.Improvements.Enabled:
		by = "improvements.enabled"
	}
	other, ok := settings.Named(by)
	if !ok {
		return ""
	}
	why := "This does nothing while \"" + other.Label + "\" is off"
	if by == "notify" {
		why += ", except in a project with its own on"
	}
	return why + "."
}
