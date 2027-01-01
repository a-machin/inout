package app

// This file is a project's own settings in the settings place (place.go). Each says whether its value is the project's
// own or comes from the main settings, and u puts it back. The server writes
// every change and tells every window, this one too.

import (
	"cmp"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/textbox"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/unseen"
)

// What the right of a row says of where its value comes from.
const (
	fromProject = "this project"
	fromMain    = "main settings"
	fromDefault = "default"
	fromWorked  = "worked out"
)

// projectMark goes before a project with a colour of its own in column 1.
const projectMark = "▪"

// noColour is a colour row's first choice.
const noColour = "no colour"

// pageProject is the project column 2 is on, "" for the top level, the main
// harness and Everything.
func (m *Model) pageProject() string {
	if m.shell.scope == ScopeEverything || m.onMainHarness() {
		return ""
	}
	return m.viewed()
}

// settingsOf is project id's settings as the server last sent them.
func (m *Model) settingsOf(id string) (protocol.ProjectSettings, bool) {
	for _, p := range m.projectSettings {
		if p.ID == id {
			return p, true
		}
	}
	return protocol.ProjectSettings{}, false
}

func (m *Model) projectProblems(id string) []string {
	p, _ := m.settingsOf(id)
	return p.Problems
}

// problemAbout reports whether problem, a line about a settings file, is
// about the setting called key.
func problemAbout(problem, key string) bool { return strings.Contains(problem, ": "+key+" ") }

// projectPageRows is the rows of project id's settings page: what its record
// has, its name and repo, among the settings a project can have.
func (m *Model) projectPageRows(id string) []settingRow {
	info := m.projectInfo(id)
	name := settingRow{key: "name", label: "Name", kind: rowText, value: unseen.TypedLine(info.Name),
		about: "What the project is called everywhere in InOut."}
	if isHome(info) {
		name.kind, name.value, name.about = rowFixed, m.projectName(id), "This is the repo's own project, so it's named after the repo's folder."
	}
	rows := []settingRow{name}
	got, _ := m.settingsOf(id)
	for _, set := range settings.ProjectList() {
		v := settings.Value{Name: set.Name, Value: set.Default(), From: settings.FromDefault}
		if i := slices.IndexFunc(got.Settings, func(v settings.Value) bool { return v.Name == set.Name }); i >= 0 {
			if v = got.Settings[i]; v.Value == nil {
				v.Value = set.Default() // the palette lists them too, so it mustn't fall over one sent without
			}
		}
		r := m.projectSettingRow(id, set, v, got.Settings)
		if isHome(info) && set.Name == "archiveAfterHours" {
			r = settingRow{key: set.Name, label: set.Label, kind: rowFixed, value: "never", about: "A repo's own project always stays in the list."}
		}
		rows = append(rows, r)
		if set.Name == whenStuck {
			rows = append(rows, m.decidesSettingRow(id))
		}
		if set.Name == "colour" {
			rows = append(rows, repoSettingRow(info))
		}
	}
	slices.SortStableFunc(rows, func(a, b settingRow) int { return cmp.Compare(ownFirst(a), ownFirst(b)) })
	for i := range rows {
		r := &rows[i]
		r.project, r.changed, r.heading = id, r.back || r.key == decidesRowKey && r.changed, headOwn
		if ownFirst(*r) > 0 {
			r.heading = headMain
		}
		if r.entry.Name == "" {
			r.entry = settings.Entry{Name: r.key, Label: r.label, About: r.about}
		}
	}
	return rows
}

// decidesSettingRow opens the sliders for project id's sessions. How much they
// decide is the Decisions plugin's, so it isn't a setting that's changed here, and
// u doesn't put it back.
func (m *Model) decidesSettingRow(id string) settingRow {
	r := settingRow{key: decidesRowKey, label: "What its sessions decide", kind: rowOpens, value: "", empty: "›",
		about: "How much this project's sessions settle without you, from nothing to everything that stays on this computer. A session can have its own."}
	if m.decides != nil {
		n, _ := m.projectDecides(id)
		_, r.changed = m.decides.Projects[id]
		r.empty = strings.ToLower(decideStops[n-1].name) + " ›"
	}
	return r
}

// What's over a project's rows.
const (
	headOwn  = "Its own"
	headMain = "From the main settings"
)

// ownFirst is 0 for a row that only the project can have, or that it has its
// own of, and 1 for one that follows the main settings.
func ownFirst(r settingRow) int {
	if r.back || r.from == "" || r.from == fromWorked {
		return 0
	}
	return 1
}

// repoWorked is a project's repo when none was chosen for it.
const repoWorked = "the one its sessions are in"

// repoSettingRow is the row of the repo project p belongs to.
func repoSettingRow(p protocol.ProjectInfo) settingRow {
	r := settingRow{key: "repo", label: "Git repo", kind: rowText, value: underHome(p.Repo), empty: "no repo",
		about: "The code folder it belongs to, which is the heading it's under in the list on the left. Type a repo's name, or any folder in it."}
	switch {
	case isHome(p):
		r.kind, r.value, r.about = rowFixed, underHome(p.Home), "This is the repo's own project, so its repo can't change."
	case p.RepoStored:
		r.from, r.back, r.source, r.usual = fromProject, true, "Chosen for this project.", repoWorked
	case p.RepoUnsure:
		r.from, r.source = fromWorked, "Its sessions are in several repos and InOut isn't sure which."
	case p.Repo != "":
		r.from, r.source = fromWorked, "Worked out from the folders its sessions are in."
	}
	return r
}

// projectSettingRow is setting set as the row of a project that has it as v,
// among all the project's.
func (m *Model) projectSettingRow(id string, set settings.Setting, v settings.Value, all []settings.Value) settingRow {
	r := inoutRow(set)
	r.value = v.Value
	if n, ok := wholeNumber(v.Value); ok {
		r.value = n // it came as JSON
	}
	if set.Name == "agent" && v.From == settings.FromDefault {
		r.value = "" // nobody chose it, so it's said as what a session gets
	}
	if set.Name == "agent" {
		r = m.agentRow(id, r)
	}
	bare := false // with nothing behind it in the main settings
	switch set.Name {
	case "about":
		r.kind, r.empty, bare = rowLong, set.Unset, true
	case "colour":
		r.kind, r.choices, r.empty, bare = rowColour, colourChoices(r.value), noColour, true
	}
	if r.kind == rowChoice && choiceAt(r, r.value) < 0 {
		label, _ := r.value.(string)
		r.choices = append(r.choices, choice{label, r.value}) // one that isn't installed here
	}
	switch v.From {
	case settings.FromProject:
		r.from, r.back = fromProject, true
		r.source, r.usual = "This project's own.", r.empty
		if !bare {
			back, main := set.Default(), "the default"
			agent, _ := ownText(all, "agent")
			if v.Main != nil && !(set.Name == "agent" && v.Main == "") && !(set.Name == "model" && agent != "") {
				back, main = v.Main, "from the main settings"
			}
			r.usual, r.source = m.settingWords(r, back)+", "+main, "This project's own."
		}
	case settings.FromMain:
		r.from, r.source = fromMain, "From the main settings. A change here is for this project only."
	default:
		if !bare && !settings.OnlyAProjects(set.Name) {
			r.from, r.source = fromDefault, "Neither this project nor the main settings have set it."
		}
	}
	for _, problem := range m.projectProblems(id) {
		if problemAbout(problem, set.Name) {
			r.wrong = problem
		}
	}
	if set.Name == "colour" && r.value != "" {
		if like := m.inks.like(m.theme, r.value.(string)); like != "" {
			r.about = "This looks like the theme's colour for \"" + like + "\", so it could be taken for that."
		}
	}
	return r
}

// agentRow is r, project id's agent, to choose from the agents installed here
// once the server has said which those are. Until then it's typed.
func (m *Model) agentRow(id string, r settingRow) settingRow {
	p := m.settingsPage
	if p.agentsOf != id || p.input != nil && p.sel == (settingRow{project: id, key: r.key}).id() { // or it's being typed
		return r
	}
	var there []choice
	for _, a := range p.agents {
		switch label := cleanWhole(a.Name); {
		case a.Why == "":
			there = append(there, choice{label, a.ID})
		case a.ID == r.value && a.ID != "":
			there = append(there, choice{label + ", " + cantStart(a), a.ID}) // it's chosen, so it's shown
		}
	}
	if len(there) == 0 {
		return r
	}
	r.kind, r.choices = rowChoice, there
	if r.value == "" {
		r.value = r.empty
	}
	r.empty = m.settingWords(r, r.empty)
	return r
}

// keeps reports whether choosing what r has now does something: a project's
// agent, which it then keeps whatever the main settings come to have.
func (r settingRow) keeps() bool {
	return r.key == "agent" && r.project != "" && r.picks() && !r.back
}

// cantStart is why a, which can't start, can't, in a word or two.
func cantStart(a protocol.AgentChoice) string {
	if a.Why == notInstalled {
		return a.Why
	}
	return "can't start"
}

// askProjectAgents asks which agents a session in project id could run, for its
// page to list.
func (m *Model) askProjectAgents(id string) {
	if id == "" {
		return
	}
	m.agentsSeq++
	p := m.settingsPage
	p.agentsAsk = "page-" + agentsAsk + strconv.Itoa(m.agentsSeq)
	if p.agentsOf != id {
		p.agentsOf, p.agents = id, nil
	}
	m.send(protocol.Message{Type: protocol.TypeAgents, ID: p.agentsAsk, Project: id})
}

// projectAgentsCame is the server's answer to ask, if that's the page's.
func (m *Model) projectAgentsCame(ask string, rows []protocol.AgentChoice) {
	if p := m.settingsPage; p != nil && ask != "" && p.agentsAsk == ask {
		p.agentsAsk, p.agents = "", rows
		m.placeTook()
	}
}

func ownText(all []settings.Value, name string) (string, bool) {
	return settings.Project{Values: all}.OwnText(name)
}

// settingWords is value v of row r in words, for a sentence.
func (m *Model) settingWords(r settingRow, v any) string {
	if hides(r, v) {
		return hiddenText
	}
	if n, ok := wholeNumber(v); ok {
		return numberWords(r, n)
	}
	if i := choiceAt(r, v); i >= 0 {
		return r.choices[i].label
	}
	switch v := v.(type) {
	case string:
		if r.project != "" && r.key == "name" {
			v = cleanLine(v) // it's kept as it was typed
		}
		return cmp.Or(v, r.empty)
	case []string:
		return strings.Join(v, " ")
	}
	return r.empty
}

// colourChoices is no colour, the short set, and v when it's another.
func colourChoices(v any) []choice {
	out := []choice{{noColour, ""}}
	known := v == ""
	for _, hex := range theme.RepoColours {
		same := strings.EqualFold(hex, v.(string))
		if same {
			known, hex = true, v.(string)
		}
		out = append(out, choice{colourWord(hex), hex})
	}
	if !known {
		out = append(out, choice{colourWord(v.(string)), v})
	}
	return out
}

// underHome is path with the home folder written ~.
func underHome(path string) string {
	home, err := os.UserHomeDir()
	if rest, ok := strings.CutPrefix(path, home+"/"); err == nil && ok {
		return "~/" + rest
	}
	return path
}

// settingAsk is a change the server has been asked for.
type settingAsk struct {
	id, row, label string
	undoes         *placeMove // the change it takes back, nil for one that makes one
	value          any        // what the row shows until the answer, with hoped
	hoped          bool
	input          *Input // the text box it was typed in, if it was
	box            *textbox.Box
	sent           string // what was in that
}

// askProject sends the server a change of one of project's settings: to text,
// or put back.
func (m *Model) askSetting(project, name, text string, clear bool) {
	p := m.settingsPage
	m.askSeq++
	a := settingAsk{id: "project-set-" + strconv.Itoa(m.askSeq), row: settingRow{project: project, key: name}.id()}
	if r, ok := p.row(); ok && r.id() == a.row { // the palette changes one that isn't selected
		a.label, a.input, a.box, a.sent = r.label, p.input, p.box, p.typed()
	}
	p.asks = append(p.asks, a)
	m.send(protocol.Message{Type: protocol.TypeProjectSet, ID: a.id, Project: project, Name: name, Text: text, Clear: clear})
}

// beingSaved reports whether what's in the open text box is on its way to the
// server as it is.
func (p *settingsPage) beingSaved() bool {
	return slices.ContainsFunc(p.asks, func(a settingAsk) bool { return a.ofBox(p) && a.sent == p.typed() })
}

// ofBox reports whether a was typed in the text box that's open.
func (a settingAsk) ofBox(p *settingsPage) bool {
	return a.box != nil && a.box == p.box || a.input != nil && a.input == p.input
}

// projectSave is settingsSave for a project's.
func (m *Model) projectSave(r settingRow, v any) {
	if r.kind == rowColour && v == "" {
		v = nil // no colour is the project having none
	}
	_ = m.changeInPlace(placeChange{Project: r.project, Name: r.key, To: v}) // the server says what it refuses
	if v == nil {
		v = ""
	}
	if asks := m.settingsPage.asks; len(asks) > 0 {
		asks[len(asks)-1].value, asks[len(asks)-1].hoped, asks[len(asks)-1].label = v, true, r.label
	}
}

// projectTyped is enter in a text box of a project's page. What won't do is
// said under the rows and what was typed stays, as it does until the server
// has taken it.
func (m *Model) projectTyped(r settingRow, typed string) {
	p := m.settingsPage
	tidy := strings.TrimSpace
	if r.key == "name" {
		tidy = unseen.TypedLine // a name can begin with a space of its own
	}
	typed = tidy(typed)
	if typed == tidy(p.opened) {
		// Untouched: what's from the main settings stays theirs, and a change
		// made elsewhere meanwhile stands.
		p.input, p.box = nil, nil
		return
	}
	empty := strings.TrimSpace(typed) == ""
	switch r.key {
	case "name":
	case "repo":
		if home, err := os.UserHomeDir(); err == nil && (typed == "~" || strings.HasPrefix(typed, "~/")) {
			typed = filepath.Join(home, typed[1:])
		}
	default:
		if r.kind == rowColour && !empty {
			hex, err := theme.ReadColour(typed)
			if err != nil {
				p.said = err.Error()
				return
			}
			typed = hex
		}
		if !empty {
			if _, err := settings.ParseProject(r.key, typed); err != nil {
				p.said = r.named() + strings.TrimPrefix(err.Error(), r.key)
				return
			}
		}
	}
	// Nothing typed is the project having none, for what can be empty (a
	// description, a model), and the way back for the rest.
	back := empty && r.key != "name" && r.kind != rowLong && r.key != "model"
	m.askSetting(r.project, r.key, typed, back)
}

// projectSetAnswered is the server's answer to a change made on a project's
// page: err is nil when it was taken, and settingslog.ErrNotNoted when it was
// but isn't in the list of changes. It reports whether the place asked.
func (m *Model) projectSetAnswered(id string, err error) bool {
	p := m.settingsPage
	if p == nil || id == "" {
		return false
	}
	i := slices.IndexFunc(p.asks, func(a settingAsk) bool { return a.id == id })
	if i < 0 {
		return false
	}
	a := p.asks[i]
	p.asks = slices.Delete(p.asks, i, i+1)
	// The list of changes has it now, and is read before the next undo.
	m.savesDue++
	m.later(fileWork{then: func(m *Model, _ error) tea.Cmd { m.savedOne(); return nil }})
	if a.undoes != nil {
		m.undone(*a.undoes, err)
		return true
	}
	if errors.Is(err, settingslog.ErrNotNoted) {
		m.placeNews(sentence(err.Error()))
	} else if err != nil {
		why := err.Error()
		kept := ""
		if p.keepText(a) {
			kept = " What you typed is still in its box."
		}
		if m.notice = ""; p.sel == a.row && m.placeShowing() { // that it changed
			p.said = why
			if kept != "" {
				p.said = sentence(why) + kept
			}
		} else if m.notice = a.label + " wasn't changed: " + why; kept != "" {
			m.notice = a.label + " wasn't changed: " + strings.TrimSuffix(why, ".") + "." + kept
		}
		return true
	}
	delete(p.refusedText, a.row)
	if a.ofBox(p) {
		p.said = ""
		if p.typed() == a.sent {
			p.input, p.box = nil, nil
		} else {
			p.opened = a.sent // more was typed since, which isn't saved yet
		}
	}
	return true
}

// keepText keeps what a sent for when the box it was typed in was left before
// the answer, and reports whether it did: the setting's box has it when it's
// next opened.
func (p *settingsPage) keepText(a settingAsk) bool {
	if a.ofBox(p) || a.box == nil && a.input == nil {
		return false
	}
	if p.refusedText == nil {
		p.refusedText = map[string]settingAsk{}
	}
	p.refusedText[a.row] = a
	return true
}

// asksLost forgets what the server had been asked, as another took its place.
func (m *Model) asksLost() {
	p := m.settingsPage
	if p == nil || len(p.asks) == 0 {
		return
	}
	for _, a := range p.asks {
		p.keepText(a)
	}
	p.asks = nil
	m.notice = "InOut's server started again, so your last change to the project may not have been saved."
	m.placeTook()
}

// typed is what's in the open text box.
func (p *settingsPage) typed() string {
	switch {
	case p.box != nil:
		return p.box.Value()
	case p.input != nil:
		return p.input.Value()
	}
	return ""
}

// now is row r's value: the one asked for and not yet answered, so that the
// next step is taken from there, else what it has.
func (p *settingsPage) now(r settingRow) any {
	for _, a := range slices.Backward(p.asks) {
		if a.hoped && a.row == r.id() {
			return a.value
		}
	}
	return rowValue(p.set, r)
}

// aboutBox is a box holding text, for a description of a few lines.
func aboutBox(text string) *textbox.Box {
	b := textbox.New(textbox.Opts{MaxLines: 4})
	b.SetValue(text)
	return b
}

// projectInks is projects' own colours as this theme draws them, worked out
// once for each colour, and again when the theme changes.
type projectInks struct {
	theme theme.Theme
	by    map[string]projectInk
}

type projectInk struct {
	fg   color.Color
	like string // the state it could be taken for
}

func (p *projectInks) of(t theme.Theme, hex string) projectInk {
	if p.by == nil || p.theme != t {
		p.theme, p.by = t, map[string]projectInk{}
	}
	ink, ok := p.by[hex]
	if !ok {
		c := lipgloss.Color(hex)
		ink = projectInk{theme.Readable(c, t.Hardest), theme.LikeState(t, c)}
		p.by[hex] = ink
	}
	return ink
}

func (p *projectInks) like(t theme.Theme, hex string) string { return p.of(t, hex).like }

// projectColour is project id's own colour as it's drawn, nil when it has
// none.
func (m *Model) projectColour(id string) color.Color {
	for i := range m.projectSettings {
		if m.projectSettings[i].ID != id {
			continue
		}
		for _, v := range m.projectSettings[i].Settings {
			if hex, _ := v.Project.(string); v.Name == "colour" && hex != "" {
				return m.inks.of(m.theme, hex).fg
			}
		}
		break
	}
	return nil
}

// name reports whether row r is the project's name at the top of column 2: a
// click on it opens the project's settings.
func (r listRow) name(m *Model) bool {
	return r.Kind == lrText && r.Bold && m.shell.scope != ScopeEverything && m.viewed() != ""
}

// settingsFromName opens them, and leaves the keys where they were.
func (m *Model) settingsFromName() tea.Cmd {
	m.unpress()
	return m.openProjectSettings(m.viewed())
}

// mixOpen starts choosing, from hex or from none.
func (m *Model) mixOpen(hex string) {
	p := m.settingsPage
	p.input = NewInput(hex, m.set.Vim)
	if hex == "" {
		hex = theme.RepoColours[0]
	}
	p.mix = newColourDials(hex)
	m.mixLook()
}

// mixKey is a key for the dials, and reports whether it was one: arrows and
// tab, as every other key types.
func (m *Model) mixKey(k string) bool {
	d := &m.settingsPage.mix
	switch k {
	case "tab", "down":
		d.next(1)
	case "shift+tab", "up":
		d.next(-1)
	case "right":
		d.turn(1)
		m.mixTurned()
	case "left":
		d.turn(-1)
		m.mixTurned()
	default:
		return false
	}
	return true
}

// mixTurned types the colour the dials are at.
func (m *Model) mixTurned() {
	m.settingsPage.said, m.settingsPage.leaving = "", false
	m.settingsPage.input = NewInput(m.settingsPage.mix.hex(), m.set.Vim)
	m.mixLook()
}

// mixTyped puts the dials on what's typed, once it's a colour.
func (m *Model) mixTyped(r settingRow) {
	p := m.settingsPage
	if !p.mixing(r) {
		return
	}
	if hex, err := theme.ReadColour(p.input.Value()); err == nil && hex != p.mix.hex() {
		on := p.mix.on
		p.mix = newColourDials(hex)
		p.mix.on = on
		m.mixLook()
	}
}

func (m *Model) mixLook() {
	p := m.settingsPage
	p.mixLike = theme.LikeState(m.theme, lipgloss.Color(p.mix.hex()))
}
