package app

// This file is the settings place: the Settings tab of the global float, with
// every setting there is and those of the project you're in. Groups are down
// the left, one group's settings in the middle, or what typing has found, and
// the selected one at the right with room to say what it does and change it.
// placekeys.go has its keys and mouse, placeview.go draws it, settingspage.go
// has the rows and saves them, and projectpage.go a project's.
//
// What it shows is worked out when it opens and when the settings, the
// projects or the plugins change (placeTook). Drawing only reads it.

import (
	"cmp"
	"runtime"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/settings"
)

// settingsTab is the tab's name in the global float.
const settingsTab = "settings"

// The groups that aren't in the list of settings: what isn't at its default,
// and the project's.
const (
	groupChanged = "Changed"
	groupProject = "This project"
)

// placeGroups is the order of the groups down the left. One the list of
// settings has and this doesn't comes after them.
var placeGroups = []string{groupChanged, "Look", "Keys", "Notifications", "Sessions", "Agents", "Projects", "Programs", "Plugins", "Setup"}

// movedGroups are settings that go under another group than their own.
var movedGroups = map[string]string{"agent": "Agents", "archiveAfterHours": "Projects", "model": "Agents", "standingProjects": "Projects", "plugins": "Plugins"}

// renamedGroups are the list of settings' groups that the place calls something else.
var renamedGroups = map[string]string{"InOut": "Setup"}

// placeLine is a line of the middle: a heading, a gap with neither, or a row.
type placeLine struct {
	heading string
	note    string // words of their own, over the rows they're about
	row     int    // in rows, -1 for none
}

// placeEditor changes a setting that needs more than a row, such as your own
// keys. It draws and has the keys of the room at the right, for the one of its
// items that's selected, and changes things with changeInPlace.
type placeEditor interface {
	// Took is told as the place opens, and each time the settings or the
	// plugins change. What Items and View need is worked out here.
	Took(m *Model)
	// Items are its rows in the middle. With none the setting has its own row.
	Items() []placeItem
	// Goto is the selection moving to the item with that name.
	Goto(m *Model, name string)

	View(m *Model, w, h int) string // w by h cells
	Hints(m *Model) []Hint
	// Key is every key once the setting has been gone into, the window's own
	// included. False gives it back, and esc then goes back to the list.
	Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd)
	Mouse(m *Model, e BlockMouse) tea.Cmd // X and Y in its own cells
	Wheel(m *Model, delta int)
	Paste(m *Model, text string)
	Cursor(m *Model) (x, y int, ok bool)

	// Unsaved is what leaving it now would lose, in words, or "".
	Unsaved() string
}

// placeStrip is an editor that can be used with the settings moved aside.
type placeStrip interface {
	Strip(m *Model, w int) []string // three lines at most
	StripHit(m *Model, w, x, y int) (placeHit, bool)
}

// placeFills is an editor that needs the room its setting's sentence takes in
// a small window, once it has been gone into.
type placeFills interface{ Fills() bool }

// placeNeeds is an editor that's no use in less than so many lines, once it has
// been gone into: what's said over it is shortened to leave it them.
type placeNeeds interface{ Needs() int }

// placeAdds is an editor whose rows can go from the file while their form is
// being typed in. Add is asked before they do, and what it gives puts what's
// typed in the form that adds another.
type placeAdds interface{ Add(m *Model) func(m *Model) }

// placeHover is an editor that says what a click at x, y of its room would act on.
type placeHover interface {
	Hover(m *Model, x, y int) hoverSpot
}

// placeItem is a row of an editor's.
type placeItem struct {
	settings.Entry        // Name is its own within the setting
	Heading        string // over it, when it isn't the one before's
	Value          string // at the right of its row
	Changed        bool
	Wrong          string // what's wrong with it in the file, with its line
}

// placeEditors is who changes what, by the setting's name. Each makes one for
// the project it's in the settings of, "" for the main ones.
var placeEditors = map[string]func(m *Model, project string) placeEditor{}

// id is what tells r from every other row, the main settings' and a
// project's of the same name included.
func (r settingRow) id() string { return r.project + "/" + r.key + "/" + r.item }

// placeShowing reports whether the place is what's on top.
func (m *Model) placeShowing() bool {
	f := m.openScope()
	return f != nil && f.scope == GlobalFloat && f.on == settingsTab && m.settingsPage != nil
}

// openSettings opens the place on the main settings, and closes it when
// that's what it shows.
func (m *Model) openSettings() tea.Cmd {
	if m.placeShowing() {
		if p := m.settingsPage; p.group == groupProject && !p.finding() {
			m.placeGroup("Look")
			p.aside = false
			p.justType = true // so that no refused form comes back over it
			return nil
		}
		return m.CloseFloat()
	}
	if p := m.settingsPage; p != nil && p.group == groupProject && !m.holdsText() {
		p.group = "Look"
	}
	return m.OpenScope(GlobalFloat, settingsTab)
}

// openPlaceOn opens the place with the row id selected, and gone into when into.
// Something typed there that isn't saved keeps it where it is, and says so.
func (m *Model) openPlaceOn(id string, into bool) tea.Cmd {
	var cmd tea.Cmd
	if !m.placeShowing() {
		if cmd = m.OpenScope(GlobalFloat, settingsTab); !m.placeShowing() {
			return cmd
		}
	}
	p := m.settingsPage
	p.aside = false
	i := slices.IndexFunc(p.rows, func(r settingRow) bool { return r.id() == id })
	if i < 0 { // one that's listed a row for each thing in it
		if i = slices.IndexFunc(p.rows, func(r settingRow) bool { return settingRow{project: r.project, key: r.key}.id() == id }); i >= 0 {
			id, into = p.rows[i].id(), false
		}
	}
	p.justType = true // so that no refused form comes back over what was asked for
	if i < 0 || p.sel == id && p.inside {
		return cmd
	}
	if p.sel != id {
		if !m.mayLeave(id) {
			return cmd
		}
		p.drop()
	}
	if !m.placeGroup(cmp.Or(groupOf(p.rows[i]), p.group)) || p.at(id) < 0 || !m.placeSelect(id) {
		return cmd
	}
	if into {
		if m.placeInto(); p.rows[i].typed() && m.editorNow() == nil {
			m.placeAct(p.rows[i])
		}
	}
	m.placeScroll()
	return cmd
}

// openProjectSettings opens the place on project id's own settings, and closes
// it when that's what it shows. The top level is no project, so it has the main
// settings, and says so.
func (m *Model) openProjectSettings(id string) tea.Cmd {
	if id == "" {
		if !m.placeShowing() {
			cmd := m.openSettings()
			m.notice = cmp.Or(m.notice, "There's no project here, so these are the main settings.")
			return cmd
		}
		return m.CloseFloat()
	}
	if p := m.settingsPage; m.placeShowing() && p.here == id {
		if p.group == groupProject && !p.finding() {
			return m.CloseFloat()
		}
		m.placeGroup(groupProject)
		p.justType, p.aside = true, false
		return nil
	}
	cmd := m.OpenScope(GlobalFloat, settingsTab)
	if p := m.settingsPage; m.placeShowing() {
		if p.here != id && !m.mayLeave("project "+id) {
			return cmd // it's another project's that something is typed for
		}
		if p.here == id && p.beingSaved() {
			return cmd // it's kept until it's known to be saved
		}
		if p.here != id {
			p.drop()
		}
		if p.here != id {
			p.here = id
			m.askProjectAgents(id)
		}
		p.justType, p.aside = true, false
		m.placeTook()
		m.placeGroup(groupProject)
		m.sayRowless()
	}
	return cmd
}

// settingsPlace is the place as a tab the window draws. What it shows is
// Model.settingsPage.
type settingsPlace struct{}

// Shown reads everything again. Where it was, and what was being typed, stay.
func (settingsPlace) Shown(m *Model) {
	m.settingsShut = time.Time{}
	p := m.settingsPageMade()
	p.nav, p.moving, p.aside = keys.NewNav(m.set.Vim), false, false
	p.refused, p.older, p.news = nil, false, ""
	if p.leaving && p.presses != p.closedOn { // what was asked was off the screen meanwhile
		p.leaving, p.said = false, ""
	}
	if _, ok := p.row(); m.unsaved() == "" && !p.beingSaved() && (ok || !p.typing()) {
		p.drop() // letters find again
	}
	p.usual()
	if !p.typing() {
		p.here = m.projectHere()
	}
	m.askProjectAgents(p.here)
	if p.group == groupProject && p.here == "" {
		p.group = "Look"
	}
	m.settingsRead()
	m.placeFactsRead()
	m.readOwnUse()
	m.readWeekly()
	if r, ok := p.row(); p.finding() && !p.typing() && !p.inside && m.unsaved() == "" {
		// The last search is over with, and what it found is where it's in its group.
		m.placeGroup(cmp.Or(groupOf(r), p.group))
		if ok && p.at(r.id()) >= 0 {
			m.placeSelect(r.id())
		}
		m.placeScroll()
	}
	if p.broken != nil && !p.typing() && !p.finding() && !p.inside { // what puts it right
		m.placeSelect(settingRow{key: brokenKey}.id())
		m.placeScroll()
	}
	m.later(fileWork{then: func(m *Model, _ error) tea.Cmd { // it may have changed since it was read
		if m.placeShowing() {
			m.sayRowless()
		}
		return nil
	}})
}

// settingsPageMade is the place's state, made the first time it's needed: as it
// opens, or for the palette.
func (m *Model) settingsPageMade() *settingsPage {
	if m.settingsPage == nil {
		m.settingsPage = &settingsPage{set: m.set, group: "Look", find: NewInput("", false), nav: keys.NewNav(m.set.Vim)}
		m.settingsPage.usual()
	}
	return m.settingsPage
}

// usual takes each setting's default.
func (p *settingsPage) usual() {
	p.usually = map[string]any{}
	for _, set := range settings.List() {
		p.usually[set.Name] = set.Default()
	}
}

// settingsRead has the place show the settings as the window has them now,
// with what is wrong in the file.
func (m *Model) settingsRead() {
	p := m.settingsPage
	p.set = m.set
	if m.settingsFile != "" {
		p.set, p.broken = m.files.settings.Settings(m.set)
		m.pageWrong()
	}
	p.themes = m.themeChoices(p.set.Theme)
	m.placeTook()
}

// placeTook works out the rows again, and keeps the selection on its row.
func (m *Model) placeTook() {
	p := m.settingsPage
	if p == nil || p.usually == nil {
		return
	}
	typed := m.unsaved()
	var add func(m *Model) // puts what's typed in a form in the one that adds another
	gone := m.rowNow()
	if e, ok := m.editorNow().(placeAdds); ok && typed != "" {
		add = e.Add(m)
	}
	for _, e := range p.editors {
		e.Took(m)
	}
	p.moves, p.before = m.placeMoves(), m.placeBefores()
	first := m.terminalHints()[0]
	p.barKeys = first.Key + " " + first.Label
	if k := m.rowKey(keys.NewTab); k != "" {
		p.barKeys += " · " + k + " new shell"
	}
	p.rows = m.settingsRows()
	entries := make([]settings.Entry, len(p.rows))
	for i, r := range p.rows {
		entries[i] = r.entry
	}
	p.finder = settings.NewFinder(entries)
	was := p.sel
	p.stays = p.sel
	p.relist(false)
	p.stays = ""
	if p.sel != was {
		p.drop() // its row has gone
		m.placeGone()
		if typed != "" && gone.fileKey() != "theme" { // a theme being changed goes where its row does
			m.placeTypedGone(gone, add)
		}
	}
	m.placeGiveBack()
}

// placeTypedGone is for what was typed in the setting gone, not saved, when it's
// not in the list any more. add puts it in the form that adds another. With none
// it can't be kept, and that's said.
func (m *Model) placeTypedGone(gone settingRow, add func(m *Model)) {
	p := m.settingsPage
	if slices.ContainsFunc(p.rows, func(r settingRow) bool { return r.project == "" && r.key == gone.key+"."+gone.item }) {
		add = nil // it's still there, as one its plugin says more about now
	}
	if add != nil {
		m.placeGoToItem(gone.key, addItem)
	}
	if add == nil || m.rowNow().item != addItem {
		p.said, p.kept = gone.named()+" isn't in the list as it was, so what you typed for it has gone.", false
		if !m.placeShowing() {
			m.notice = p.said
		}
		return
	}
	add(m)
	p.inside, p.said, p.kept = true, "The file has just been changed, and this isn't in it as it was. What you typed is still here: Save adds it.", false
}

// editor is who changes the setting called name of project, made the first
// time it's asked for, or nil.
func (m *Model) editor(project, name string) placeEditor {
	p, id := m.settingsPage, project+"/"+name
	if e := p.editors[id]; e != nil {
		return e
	}
	make := placeEditors[name]
	if make == nil {
		return nil
	}
	if p.editors == nil {
		p.editors = map[string]placeEditor{}
	}
	e := make(m, project)
	e.Took(m)
	p.editors[id] = e
	return e
}

// finding reports whether what's in the middle is what typing found.
func (p *settingsPage) finding() bool { return strings.TrimSpace(p.find.Value()) != "" }

// busy reports whether A is in the middle of something here, which nothing
// nobody asked for may take the keys from.
func (p *settingsPage) busy() bool { return p.typing() || p.inside || p.finding() }

// field is the one-line text field the keys go to, nil for none.
func (p *settingsPage) field() *Input {
	switch {
	case p.input != nil:
		return p.input
	case p.inside || p.box != nil || p.moving:
		return nil
	}
	return p.find
}

// groupOf is the group row r is in.
func groupOf(r settingRow) string {
	if r.project != "" {
		return groupProject
	}
	return cmp.Or(movedGroups[r.key], renamedGroups[r.group], r.group)
}

// groups is the groups down the left: those with something in them, Changed
// always, and the project's last.
func (p *settingsPage) groups() []string {
	has := map[string]bool{groupChanged: true}
	order := slices.Clone(placeGroups)
	for _, r := range p.rows {
		g := groupOf(r)
		if g == "" {
			continue // on every group
		}
		if has[g] = true; g != groupProject && !slices.Contains(order, g) {
			order = append(order, g)
		}
	}
	return slices.DeleteFunc(append(order, groupProject), func(g string) bool { return !has[g] })
}

// changedIn is how many of a group's settings aren't at their default.
func (p *settingsPage) changedIn(group string) (n int) {
	for _, r := range p.rows {
		if r.changed && (group == groupChanged || groupOf(r) == group) {
			n++
		}
	}
	return n
}

// relist works out the lines in the middle, and has the selection in them: on
// the best match with best, else on the row it was on when that's still there.
func (p *settingsPage) relist(best bool) {
	before := p.list
	p.list = nil
	last := ""
	add := func(heading string, row int) {
		if heading != last {
			if len(p.list) > 0 {
				p.list = append(p.list, placeLine{row: -1})
			}
			if last = heading; heading != "" {
				p.list = append(p.list, placeLine{heading: heading, row: -1})
			}
		}
		p.list = append(p.list, placeLine{row: row})
	}
	first := -1
	switch {
	case p.finding():
		// The groups in the order of the best thing found in each.
		found := slices.DeleteFunc(p.finder.Find(p.find.Value()), func(i int) bool { return p.rows[i].kind == rowChange || p.rows[i].key == olderKey })
		has, none := p.keyRows(p.find.Value())
		if p.noKey = none; none != "" {
			found = nil // the rest is only like how it's written
		}
		if len(has) > 0 {
			found = append(has, slices.DeleteFunc(found, func(i int) bool { return slices.Contains(has, i) })...)
		}
		var order []string
		by := map[string][]int{}
		for _, i := range found {
			g := groupOf(p.rows[i])
			if by[g] == nil {
				order = append(order, g)
			}
			by[g] = append(by[g], i)
		}
		// The selected one stays, in its place, though a change to it means it's
		// no longer found.
		if i := slices.IndexFunc(p.rows, func(r settingRow) bool { return p.stays != "" && r.id() == p.stays }); i >= 0 && !slices.Contains(found, i) {
			g, at := groupOf(p.rows[i]), 0
			for _, l := range before {
				if l.row == i {
					break
				}
				if l.row >= 0 && l.row < len(p.rows) && groupOf(p.rows[l.row]) == g {
					at++
				}
			}
			if by[g] == nil {
				order = append(order, g)
			}
			by[g] = slices.Insert(by[g], min(at, len(by[g])), i)
		}
		p.lastSwitch(by["Notifications"])
		if len(order) > 0 {
			found = by[order[0]]
		}
		for _, g := range order {
			for _, i := range by[g] {
				add(g, i)
			}
		}
		if len(found) > 0 {
			first = found[0]
		}
	case p.group == groupChanged:
		for i, r := range p.rows {
			if r.key == brokenKey {
				add("", i)
			}
		}
		for i, r := range p.rows {
			if r.kind == rowChange || r.key == olderKey {
				add("What changed, latest first", i)
			}
		}
		n := len(p.list)
		for _, g := range p.groups() {
			heading := "Different from the default"
			if g == groupProject {
				heading = g
			}
			for i, r := range p.rows {
				// One that's just been put back stays until it's left.
				back := r.id() == p.stays && r.kind != rowChange && r.kind != rowReset && r.key != olderKey
				if (r.changed || back) && groupOf(r) == g {
					add(heading, i)
				}
			}
		}
		if n > 0 && len(p.list) == n {
			p.list = append(p.list, placeLine{row: -1}, placeLine{heading: "Main settings as InOut comes", row: -1})
		}
		for i, r := range p.rows {
			if r.kind == rowReset {
				add("", i)
			}
		}
	default:
		if p.group == "Keys" {
			p.list = append(p.list, placeLine{note: keySigns(runtime.GOOS), row: -1}, placeLine{row: -1})
		}
		for i, r := range p.rows { // the way to the project's settings first
			if r.key == brokenKey || r.key == projectKey && groupOf(r) == p.group {
				add("", i)
			}
		}
		for i, r := range p.rows {
			if groupOf(r) == p.group && r.key != projectKey {
				add(r.heading, i)
			}
		}
	}
	if !best && p.at(p.sel) >= 0 {
		return
	}
	if first < 0 {
		if i := slices.IndexFunc(p.list, func(l placeLine) bool { return l.row >= 0 }); i >= 0 {
			first = p.list[i].row
		}
	}
	p.sel, p.top = "", 0
	if first >= 0 {
		p.sel = p.rows[first].id()
	}
}

// lastSwitch puts Desktop notifications after what else was found with it, as
// whoever types ping wants less of one kind and not to lose them all, unless
// it's by its own name that it was found.
func (p *settingsPage) lastSwitch(found []int) {
	at := slices.IndexFunc(found, func(i int) bool { return p.rows[i].key == "notify" })
	typed := strings.ToLower(strings.TrimSpace(p.find.Value()))
	if at < 0 || typed == p.rows[found[at]].key || strings.Contains(strings.ToLower(p.rows[found[at]].label), typed) {
		return
	}
	all := found[at]
	copy(found[at:], found[at+1:])
	found[len(found)-1] = all
}

// at is the line in the middle with the row id, or -1.
func (p *settingsPage) at(id string) int {
	return slices.IndexFunc(p.list, func(l placeLine) bool { return l.row >= 0 && p.rows[l.row].id() == id })
}

// row is the selected row, false when nothing is in the middle.
func (p *settingsPage) row() (settingRow, bool) {
	if i := p.at(p.sel); i >= 0 {
		return p.rows[p.list[i].row], true
	}
	return settingRow{}, false
}

// called is the group of what's selected, as a title has it.
func (p *settingsPage) called() string {
	if r, ok := p.row(); ok {
		return groupOf(r)
	}
	return p.group
}

// placeInto puts the keys in the selected setting.
func (m *Model) placeInto() {
	p := m.settingsPage
	if r, ok := p.row(); ok {
		p.inside, p.on, p.mixed = true, max(choiceAt(r, p.now(r)), 0), false
		p.nav = keys.NewNav(m.set.Vim)
	}
}

// placeIntoBy goes into the selected setting by k, and tells its editor so.
func (m *Model) placeIntoBy(k string) {
	m.placeInto()
	if e, ok := m.editorNow().(placeEntered); ok {
		e.Entered(m, k)
	}
}

// rowNow is the selected row.
func (m *Model) rowNow() settingRow {
	r, _ := m.settingsPage.row()
	return r
}

// drop lets go of the selected row: out of it, with nothing being typed.
func (p *settingsPage) drop() {
	p.inside, p.input, p.box, p.mixed = false, nil, nil, false
	p.said, p.leaving = "", false
}

// unsaved is what leaving the selected row would lose, in words, or "".
func (m *Model) unsaved() string {
	p := m.settingsPage
	r, ok := p.row()
	if !ok {
		return ""
	}
	if p.box != nil && strings.TrimSpace(p.typed()) != strings.TrimSpace(p.opened) && !p.beingSaved() {
		return "What you typed"
	}
	if p.input != nil && p.typed() != p.opened && !p.beingSaved() {
		return "What you typed"
	}
	if e := m.editor(r.project, r.key); e != nil && p.inside {
		return e.Unsaved()
	}
	return ""
}

// holdsText reports whether the open text box has something in it that isn't
// saved yet, on its way or not.
func (m *Model) holdsText() bool {
	p := m.settingsPage
	return p.typing() && (m.unsaved() != "" || p.beingSaved())
}

// mayLeave reports whether the selected row can be left for what to names. The
// first time that would lose something it says so instead, and asked for the
// same again, with that still in view, it's let go. Anything else asked for is a
// first time too.
func (m *Model) mayLeave(to string) bool {
	p := m.settingsPage
	lost := m.unsaved()
	if lost == "" {
		return true
	}
	if r, ok := p.row(); ok && r.project != "" {
		lost += " for " + m.projectName(r.project)
	}
	says := upperFirst(lost) + " isn't saved. Do that again to leave without it."
	if p.leaving && p.leavingFor == to && p.said == says { // it's still there to read
		return true
	}
	p.leaving, p.leavingFor, p.said, p.kept = true, to, says, false
	p.aside = false // moved aside, there's nowhere to read it
	return false
}

// shutBox closes the open text box, when there is one, as something else is
// changing the setting it's for. It reports false for one with something in it
// that would be lost, which it says the first time it's for to.
func (m *Model) shutBox(to string) bool {
	p := m.settingsPage
	if !p.typing() {
		return true
	}
	if !m.mayLeave(to) {
		return false
	}
	p.input, p.box, p.leaving, p.said = nil, nil, false, ""
	return true
}

// placeSelect moves the selection to the row id.
func (m *Model) placeSelect(id string) bool {
	p := m.settingsPage
	if id == p.sel {
		return true
	}
	if !m.mayLeave(id) {
		return false
	}
	p.drop()
	p.sel = id
	if r, ok := p.row(); ok && r.item != "" {
		m.editor(r.project, r.key).Goto(m, r.item)
	}
	return true
}

// placeMove moves the selection by n rows, stopping at the ends.
func (m *Model) placeMove(n int) {
	p := m.settingsPage
	var ids []string
	on := 0
	for _, l := range p.list {
		if l.row < 0 {
			continue
		}
		id := p.rows[l.row].id()
		if id == p.sel {
			on = len(ids)
		}
		ids = append(ids, id)
	}
	if len(ids) > 0 {
		m.placeSelect(ids[max(min(on+n, len(ids)-1), 0)])
	}
}

// placeGroup shows a group, with nothing typed. It's false when something typed
// that isn't saved keeps the place where it is.
func (m *Model) placeGroup(group string) bool {
	p := m.settingsPage
	if !m.mayLeave(group) {
		return false
	}
	p.drop()
	p.find, p.group = NewInput("", false), group
	p.relist(p.group != groupChanged)
	m.placeGone()
	return true
}

// placeStep goes to the next group that way, round the ends. From what typing
// found it first goes to the group of the setting that's selected.
func (m *Model) placeStep(by int) {
	p := m.settingsPage
	p.justType = true // so that no refused form comes back over it
	groups := p.groups()
	if r, ok := p.row(); ok && p.finding() {
		if m.placeGroup(cmp.Or(groupOf(r), p.group)); !p.finding() {
			m.placeSelect(r.id())
		}
		return
	}
	at := slices.Index(groups, p.group)
	m.placeGroup(groups[(at+by+len(groups))%len(groups)])
}
