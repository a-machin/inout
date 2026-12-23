package app

// This file is a project's settings page: the settings page (settingspage.go)
// with a project's rows in it. Each says whether its value is the project's
// own or comes from the main settings, and u puts it back. The server writes
// every change and tells every window, this one too.

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/textbox"
	"github.com/AaronMachin/inout/internal/theme"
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
const noColour = "off"

// openProjectSettings drops the settings page of project id. The top level is
// no project, so it has the main settings, and says so.
func (m *Model) openProjectSettings(id string) {
	if id == "" {
		m.openSettings()
		m.notice = "There's no project here, so these are the main settings."
		return
	}
	p := &settingsPage{dropList: newDropList(m.set.Vim), set: m.set, project: id}
	m.settingsPage = p
	p.shown = m.settingsShown
	m.mode, m.popupShown = modeSettings, false
	// What is wrong in the file that no row can say.
	rows := m.settingsRows()
	var said []string
	for _, problem := range m.projectProblems(id) {
		if !slices.ContainsFunc(rows, func(r settingRow) bool { return problemAbout(problem, r.key) }) {
			said = append(said, problem)
		}
	}
	if len(said) > 0 {
		m.notice = andMore(said)
	}
}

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
	name := settingRow{key: "name", label: "Name", kind: rowText, value: cleanLine(info.Name),
		about: "What the project is called everywhere in InOut."}
	if isHome(info) {
		name.kind, name.value, name.about = rowFixed, m.projectName(id), "This is the repo's own project, so it's named after the repo's folder."
	}
	rows := []settingRow{name}
	got, _ := m.settingsOf(id)
	for _, set := range settings.ProjectList() {
		v := settings.Value{Name: set.Name, Value: set.Default(), From: settings.FromDefault}
		if i := slices.IndexFunc(got.Settings, func(v settings.Value) bool { return v.Name == set.Name }); i >= 0 {
			v = got.Settings[i]
		}
		r := m.projectSettingRow(set, v, got.Settings)
		if isHome(info) && set.Name == "archiveAfterHours" {
			r = settingRow{key: set.Name, label: set.Label, kind: rowFixed, value: "never", about: "A repo's own project always stays in the list."}
		}
		rows = append(rows, r)
		if set.Name == "colour" {
			rows = append(rows, repoSettingRow(info))
		}
	}
	return rows
}

// repoSettingRow is the row of the repo project p belongs to.
func repoSettingRow(p protocol.ProjectInfo) settingRow {
	r := settingRow{key: "repo", label: "Git repo", kind: rowText, value: underHome(p.Repo), empty: "no repo",
		about: "The code folder it belongs to, which is the heading it's under in the list on the left. Type a repo's name, or any folder in it."}
	switch {
	case isHome(p):
		r.kind, r.value, r.about = rowFixed, underHome(p.Home), "This is the repo's own project, so its repo can't change."
	case p.RepoStored:
		r.from, r.back, r.source = fromProject, true, "Chosen for this project. u goes back to the one its sessions are in."
	case p.RepoUnsure:
		r.from, r.source = fromWorked, "Its sessions are in several repos and InOut isn't sure which."
	case p.Repo != "":
		r.from, r.source = fromWorked, "Worked out from the folders its sessions are in."
	}
	return r
}

// projectSettingRow is setting set as the row of a project that has it as v,
// among all the project's.
func (m *Model) projectSettingRow(set settings.Setting, v settings.Value, all []settings.Value) settingRow {
	r := inoutRow(set)
	r.value = v.Value
	if n, ok := wholeNumber(v.Value); ok {
		r.value = n // it came as JSON
	}
	if set.Name == "agent" && v.From == settings.FromDefault {
		r.value = "" // nobody chose it, so it's said as what a session gets
	}
	bare := false // with nothing behind it in the main settings
	switch set.Name {
	case "about":
		r.kind, r.empty, bare = rowLong, set.Unset, true
	case "colour":
		r.kind, r.choices, bare = rowColour, colourChoices(r.value), true
	}
	if r.kind == rowChoice && choiceAt(r, r.value) < 0 {
		label, _ := r.value.(string)
		r.choices = append(r.choices, choice{label, r.value}) // one that isn't installed here
	}
	switch v.From {
	case settings.FromProject:
		r.from, r.back = fromProject, true
		r.source = "This project's own. u takes it off."
		if !bare {
			back, main := set.Default(), "the default"
			agent, _ := ownText(all, "agent")
			if v.Main != nil && !(set.Name == "agent" && v.Main == "") && !(set.Name == "model" && agent != "") {
				back, main = v.Main, "from the main settings"
			}
			r.source = "This project's own. u puts it back to " + m.settingWords(r, back) + ", " + main + "."
		}
	case settings.FromMain:
		r.from, r.source = fromMain, "This comes from the main settings. Changing it here changes it for this project only."
	default:
		if !bare {
			r.from, r.source = fromDefault, "Neither this project nor the main settings have set it."
		}
	}
	for _, problem := range m.projectProblems(m.settingsPage.project) {
		if problemAbout(problem, set.Name) {
			r.about = problem
		}
	}
	if set.Name == "colour" && r.value != "" {
		if like := m.inks.like(m.theme, r.value.(string)); like != "" {
			r.about = "This looks like the theme's colour for \"" + like + "\", so it could be taken for that."
		}
	}
	return r
}

func ownText(all []settings.Value, name string) (string, bool) {
	return settings.Project{Values: all}.OwnText(name)
}

// settingWords is value v of row r in words, for a sentence.
func (m *Model) settingWords(r settingRow, v any) string {
	if n, ok := wholeNumber(v); ok {
		return numberWords(r, n)
	}
	if i := choiceAt(r, v); i >= 0 {
		return r.choices[i].label
	}
	if text, _ := v.(string); text != "" {
		return text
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
		out = append(out, choice{"■", hex})
	}
	if !known {
		out = append(out, choice{"■ " + v.(string), v})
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

// projectAsk sends the server the open page's change of r: to text, or put
// back.
func (m *Model) projectAsk(r settingRow, text string, clear bool) {
	p := m.settingsPage
	m.askSeq++
	p.asked, p.sent = "project-set-"+strconv.Itoa(m.askSeq), p.typed()
	p.hopeOn = ""
	m.send(protocol.Message{Type: protocol.TypeProjectSet, ID: p.asked, Project: p.project, Name: r.key, Text: text, Clear: clear})
}

// projectSave is settingsSave on a project's page.
func (m *Model) projectSave(r settingRow, v any) tea.Cmd {
	defer func() { m.settingsPage.hope, m.settingsPage.hopeOn = v, r.key }()
	switch v := v.(type) {
	case bool:
		m.projectAsk(r, strconv.FormatBool(v), false)
	case int:
		m.projectAsk(r, strconv.Itoa(v), false)
	case string:
		m.projectAsk(r, v, r.kind == rowColour && v == "")
	}
	return nil
}

// projectTyped is enter in a text box of a project's page. What won't do is
// said under the rows and what was typed stays, as it does until the server
// has taken it.
func (m *Model) projectTyped(r settingRow, typed string) {
	p := m.settingsPage
	if typed == strings.TrimSpace(p.opened) {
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
	m.projectAsk(r, typed, back)
}

// settingsBack is u on the selected row: it goes back to what it is without
// the project.
func (m *Model) settingsBack() tea.Cmd {
	r := m.settingsRows()[m.settingsPage.sel]
	if r.back {
		m.projectAsk(r, "", true)
	}
	return nil
}

// projectSetAnswered is the server's answer to a change made on a project's
// page: why is "" when it was taken. It reports whether the open page asked.
func (m *Model) projectSetAnswered(id, why string) bool {
	p := m.settingsPage
	if p == nil || id == "" || id != p.asked {
		return false
	}
	p.asked, p.said, p.hopeOn = "", why, ""
	switch {
	case why != "" || !p.typing():
	case p.typed() == p.sent:
		p.input, p.box = nil, nil
	default:
		p.opened = p.sent // more was typed since, which isn't saved yet
	}
	return true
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
	if p.asked != "" && p.hopeOn == r.key {
		return p.hope
	}
	return rowValue(p.set, r)
}

// settingsBoxKey is a key in the text box under the rows.
func (m *Model) settingsBoxKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.settingsPage
	p.said = ""
	leaving := p.leaving
	p.leaving = false
	switch k.String() {
	case "enter", "ctrl+m":
		m.projectTyped(m.settingsRows()[p.sel], strings.TrimSpace(p.box.Value()))
		return nil
	case "esc":
		saving := p.asked != "" && p.typed() == p.sent
		if !leaving && !saving && strings.TrimSpace(p.typed()) != strings.TrimSpace(p.opened) {
			p.leaving, p.said = true, "Not saved. esc again drops what you typed, enter saves it."
			return nil
		}
		p.box, p.asked = nil, ""
		return nil
	}
	_, cmd := p.box.Update(k)
	return cmd
}

// projectFootLines is how many lines a project's page keeps under its rows:
// what the setting does and where its value comes from, or the text box.
func projectFootLines(inner int) int {
	if inner < 60 {
		return 8
	}
	return 6
}

// projectFoot is what's under the rows of a project's page with r selected,
// at most keep lines: the box being typed in, why something was refused, or
// what r is and where its value comes from.
func (m *Model) projectFoot(r settingRow, inner, keep int) []string {
	p := m.settingsPage
	wrap := func(s string, most int) []string {
		if s == "" || most < 1 {
			return nil
		}
		lines := strings.Split(ansi.Wrap(s, inner, ""), "\n")
		if len(lines) > most {
			lines = append(lines[:most-1], ansi.Truncate(strings.Join(lines[most-1:], " "), inner, "…"))
		}
		return lines
	}
	switch {
	case p.box != nil && p.said == "":
		p.box.SetMaxLines(keep)
		return strings.Split(ansi.Strip(p.box.View(inner)), "\n")
	case p.box != nil:
		p.box.SetMaxLines(keep - 1)
		return append(strings.Split(ansi.Strip(p.box.View(inner)), "\n"), wrap(p.said, 1)...)
	case p.mixing(r):
		note := p.said
		switch {
		case note != "":
		case p.input.Value() == "":
			note = "None yet: type a colour, or turn a dial."
		case p.mixLike != "":
			note = "Looks like the theme's colour for \"" + p.mixLike + "\"."
		}
		top := p.mixTop(keep)
		return append(p.mix.rows(m.theme, inner)[top:min(top+keep, dials)], wrap(note, keep-dials)...)
	case p.said != "":
		return wrap(p.said, keep)
	}
	about := r.about
	if text, _ := r.value.(string); r.kind == rowLong && text != "" && !strings.HasPrefix(about, "settings.json") {
		about = cleanWhole(text) // all of it, as the row has room for its start
	}
	source := wrap(r.source, min(2, keep-1))
	return append(wrap(about, keep-len(source)), source...)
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
	m.openProjectSettings(m.viewed())
	return nil
}

// mixing reports whether a colour is being chosen on row r: typed in its box,
// or turned to on the dials under the rows. Each follows the other.
func (p *settingsPage) mixing(r settingRow) bool { return p.input != nil && r.kind == rowColour }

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

// mixClick is a click at column x of line line under the rows, and reports
// whether it was on a dial.
func (m *Model) mixClick(x, line int) bool {
	inner, _ := m.settingsInner()
	_, keep := m.settingsAbout(inner)
	if line < 0 || line >= min(keep, dials) {
		return false
	}
	d := &m.settingsPage.mix
	line += m.settingsPage.mixTop(keep)
	d.on = line
	if i := d.cellAt(x); i >= 0 {
		d.put(line, i)
		m.mixTurned()
	}
	return true
}

// mixTop is the first dial drawn: in a short window they don't all fit in keep
// lines, and the one the keys turn has to be there.
func (p *settingsPage) mixTop(keep int) int {
	if keep >= dials {
		return 0
	}
	return min(p.mix.on, dials-keep)
}

// mixTurned types the colour the dials are at.
func (m *Model) mixTurned() {
	m.settingsPage.said = ""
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
