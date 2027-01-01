package app

// This file is the editor of standingProjects: the projects InOut makes sure
// are there, with a session running each, every time it starts.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/unseen"
)

func init() {
	placeEditors["standingProjects"] = func(*Model, string) placeEditor { return &standingEditor{} }
	tableMoves["standingProjects"] = standingMove
}

const (
	noFolder    = "empty: InOut's folder for the project"
	usualRole   = "empty: the one InOut has for this"
	noMessage   = "empty: it's told nothing"
	standingUse = "Each time InOut starts, it starts a session for this project unless it has one, and gives it the first message. That uses some of your plan, even on days you don't open it."
)

// The fields of a standing project's form.
const (
	standName = iota
	standFolder
	standRole
	standMessage
)

type standingEditor struct {
	list  []json.RawMessage // as the file has them
	of    []settings.StandingProject
	items []placeItem
	names []string        // the items' names, in the order of the list
	name  string          // the selected item (see standingItems)
	was   json.RawMessage // what the form was made from, nil for one that's added
	form  *placeForm
	looks *endingSave // the save whose folder and role are being looked for
	sure  bool        // Remove it has been pressed once, where it can't be undone
}

const savedStanding = "Saved. It takes effect when InOut next starts."

const standingLost = "One of these projects has something like a password or key in it, so InOut doesn't keep the old list and a change here can't be undone."

// lost reports whether changing the list to one with to in it can't be undone,
// as the list of changes doesn't keep what could be a password.
func (e *standingEditor) lost(to json.RawMessage) bool {
	all, err := json.Marshal(append(slices.Clone(e.list), to))
	return err != nil || !settingslog.Keeps(settings.Move{Name: "standingProjects", From: all}, nil)
}

func (e *standingEditor) Took(m *Model) {
	p := m.settingsPage
	raw := m.asWritten("standingProjects")
	if p.broken != nil {
		if raw, _ = settings.Raw(p.set.StandingProjects); e.list != nil {
			raw, _ = json.Marshal(e.list) // as they were read last, one with a mistake too
		}
	}
	list, ok := settings.Items(raw)
	names := standingItems(list)
	if at := e.at(); renamed(e.list, list, at) && names[at] != e.name { // by an undo, say
		to := names[at]
		if id := (settingRow{key: "standingProjects", item: e.name}).id(); p.sel == id {
			p.sel = settingRow{key: "standingProjects", item: to}.id()
		}
		e.name = to
	}
	e.list, e.of, e.items, e.names = list, nil, nil, names
	wrong := m.placeWrong("standingProjects") // in the order of the list
	set, _ := settings.Named("standingProjects")
	find := strings.Join([]string{set.Name, set.Label, set.Find}, " ")
	for i, one := range e.list {
		var is settings.StandingProject
		err := json.Unmarshal(one, &is)
		e.of = append(e.of, is)
		it := placeItem{Heading: set.Label, Value: cmp.Or(cleanWhole(is.Cwd), "no folder"), Changed: true,
			Entry: settings.Entry{Name: e.names[i], Label: cmp.Or(cleanWhole(is.Name), "One with no name"), About: standingAbout, Find: find}}
		if err != nil || strings.TrimSpace(is.Name) == "" {
			it.Value, it.Wrong = "a mistake", "InOut can't use this one."
			if len(wrong) > 0 {
				it.Wrong, wrong = wrong[0].Error(), wrong[1:]
			}
		}
		e.items = append(e.items, it)
	}
	add := placeItem{Heading: set.Label, Value: "›", Entry: settings.Entry{Name: addItem, Label: "+ Add a project", About: standingAbout, Find: "new " + find}}
	if !ok && len(wrong) > 0 {
		add.Wrong = wrong[0].Error()
	}
	e.items = append(e.items, add)
	if form := e.form; form == nil || !form.changed() {
		e.Goto(m, e.name)
		e.form.again(form)
	} else if i := slices.IndexFunc(e.list, func(one json.RawMessage) bool { return settings.SameValue(one, e.was) }); i >= 0 {
		e.was = e.list[i] // as the file writes it, which saving looks for: a broken one's list isn't written so
	}
}

// renamed reports whether the project at place at is the only one that differs
// between was and is, so that it's the same one, with another name perhaps.
func renamed(was, is []json.RawMessage, at int) bool {
	if at < 0 || len(was) != len(is) {
		return false
	}
	for i := range was {
		if i != at && !sameJSON(was[i], is[i]) {
			return false
		}
	}
	return true
}

func sameJSON(a, b json.RawMessage) bool {
	var one, two bytes.Buffer
	return json.Compact(&one, a) == nil && json.Compact(&two, b) == nil && bytes.Equal(one.Bytes(), two.Bytes())
}

// standingItems is what the projects in list go by as items: their names, so
// that one stays itself when another is added or removed before it.
func standingItems(list []json.RawMessage) []string {
	out := make([]string, len(list))
	seen := map[string]int{}
	for i, one := range list {
		var is settings.StandingProject
		_ = json.Unmarshal(one, &is) // one with a mistake goes by what it has
		name := strings.ToLower(strings.TrimSpace(is.Name))
		if out[i] = "=" + name; seen[name] > 0 {
			out[i] += "=" + strconv.Itoa(seen[name])
		}
		seen[name]++
	}
	return out
}

const standingAbout = "A project InOut makes sure is there each time it starts, with a session to run it. It's never archived for being quiet."

func (e *standingEditor) Items() []placeItem { return e.items }

// at is the selected project's place in the list, -1 for none.
func (e *standingEditor) at() int { return slices.Index(e.names, e.name) }

func (e *standingEditor) Goto(m *Model, name string) {
	e.name, e.form, e.was, e.sure = name, nil, nil, false
	var is settings.StandingProject
	i := e.at()
	switch {
	case i >= 0:
		is, e.was = e.of[i], e.list[i]
	case name != addItem:
		return
	}
	role := newField(m, "Role", "The saved instructions its session starts with. InOut has two for this: \"standing\" does whatever you ask it, and \"repo\" looks after the git repo in its folder. Yours are in InOut's roles folder.", usualRole, is.Role)
	role.offers = m.settingsPage.facts.roles
	e.form = &placeForm{
		fields: []*formField{
			newField(m, "Name", "If you already have a project of that name, InOut uses that one.", "such as Admin", is.Name),
			newField(m, "Folder", "Where its session works, such as ~/code/garden. In a git repo, it becomes that repo's own project.", noFolder, is.Cwd),
			role,
			newBoxField("First message", "What its session is told when it starts.", noMessage, is.Prompt),
		},
		note:    standingUse,
		buttons: []formButton{{"Save", e.save}, {"Cancel", leaveForm}},
	}
	if i >= 0 {
		e.form.buttons = append(e.form.buttons, formButton{"Remove it", e.remove})
		e.form.note += " Removing it here leaves the project itself as it is."
	}
	if e.lost(json.RawMessage("null")) {
		e.form.note += " " + standingLost
	}
}

func (e *standingEditor) Add(*Model) func(m *Model) {
	form := e.form
	return func(*Model) { e.toAdd(form) }
}

// toAdd has form, made for a project that isn't in the list any more, add it.
func (e *standingEditor) toAdd(form *placeForm) {
	e.form, e.was, form.buttons, form.note = form, nil, form.buttons[:2], standingUse
	form.on = min(form.on, len(form.fields)) // Save, when it was on Remove it
}

// save is Save. The folder and the role are looked for first, off the keys.
func (e *standingEditor) save(m *Model) tea.Cmd {
	p, form, was, at := m.settingsPage, e.form, e.was, e.at()
	v := form.values()
	name, folder, role := v[standName], v[standFolder], v[standRole]
	switch {
	case e.looks != nil && e.looks.wanted():
		return nil // a second press, which would add it twice
	case !form.changed() && was != nil:
		p.said, p.kept = "It's saved as it is.", true
		return nil
	case p.broken != nil:
		m.editorSave(placeChange{})
		return nil
	case name == "":
		p.said, form.on = "It needs a name.", standName
		return nil
	case strings.ContainsFunc(name, unicode.IsControl):
		p.said, form.on = "Its name has to be one line of text.", standName
		return nil
	}
	for i, other := range e.of {
		if (was == nil || form.fields[standName].value() != form.fields[standName].opened) && i != at && unseen.Alike(other.Name, name) {
			p.said, form.on = cleanWhole(other.Name)+" is in the list already.", standName
			return nil
		}
	}
	raw := was
	for i, key := range []string{"name", "cwd", "role", "prompt"} {
		if was != nil && form.fields[i].value() == form.fields[i].opened {
			continue // as it's written, one this can't show included
		}
		var value any
		if v[i] != "" {
			value = v[i]
		}
		var err error
		if raw, err = settings.WithEntry(raw, key, value); err != nil {
			p.said = sentence(err.Error())
			return nil
		}
	}
	whole, err := settings.WithItem(m.asWritten("standingProjects"), at, was, raw)
	if err != nil {
		p.said = sentence(err.Error())
		return nil
	}
	write := m.writeWhole(tableChange("standingProjects", whole))
	var why error
	field := 0
	ending := &endingSave{write: func() error {
		if why != nil {
			return why
		}
		return write() // Save was pressed, so it's saved though the window went
	}}
	ending.wanted = func() bool {
		return e.looks == ending && m.settingsPage == p && e.form == form && slices.Equal(form.values(), v)
	}
	e.looks = ending
	m.later(fileWork{apart: true, ending: ending, do: func() error {
		if field, why = standFolder, folderWrong(folder); why == nil {
			field, why = standRole, roleWrong(role)
		}
		return nil
	}, then: func(m *Model, _ error) tea.Cmd {
		if e.looks != ending {
			return nil // it was saved again since
		}
		e.looks = nil
		switch {
		case m.settingsPage != p || e.form != form:
			return nil // it was left, which said it isn't saved
		case !slices.Equal(form.values(), v):
			p.said, p.kept = "You typed more while that was being checked, so it isn't saved yet. Save it again.", false
		case why != nil:
			p.said, p.kept, form.on = why.Error(), false, field
		default:
			e.put(m, at, was, raw)
		}
		return nil
	}})
	return nil
}

func (e *standingEditor) remove(m *Model) tea.Cmd {
	if e.lost(json.RawMessage("null")) && !e.sure {
		e.sure = true
		m.settingsPage.said, m.settingsPage.kept = "This can't be undone. Press Remove it again to take it out of the list.", false
		return nil
	}
	e.put(m, e.at(), e.was, nil)
	return nil
}

// put saves the project was, at place at of the list, as to: a nil was adds it
// and a nil to takes it out.
func (e *standingEditor) put(m *Model, at int, was, to json.RawMessage) {
	p := m.settingsPage
	raw, err := settings.WithItem(m.asWritten("standingProjects"), at, was, to)
	if err != nil {
		p.said, p.kept = sentence(err.Error()), false
		return
	}
	undo := ""
	if kept := to; kept == nil && e.lost(json.RawMessage("null")) || kept != nil && e.lost(kept) {
		undo = " This can't be undone."
	}
	form := e.form
	e.form = nil // so that it's made again from what's saved
	c := tableChange("standingProjects", raw)
	c.Refused = m.formBack("standingProjects", e.name, form, func() {
		if e.form = form; e.at() < 0 {
			e.toAdd(form)
		}
	})
	if to == nil {
		c.Refused = nil
	}
	if !m.editorSave(c) {
		e.form = form
		return
	}
	if to == nil {
		p.inside, p.said, p.kept = false, "Removed. Its project and session stay as they are."+cmp.Or(undo, " ^z brings it back here."), true
		return
	}
	// By its new name it may not be what was looked for.
	if at = slices.IndexFunc(e.list, func(one json.RawMessage) bool { return settings.SameValue(one, to) }); at >= 0 && m.rowNow().item != e.names[at] {
		m.placeGoToItem("standingProjects", e.names[at])
	}
	p.inside, p.said, p.kept = was != nil, savedStanding+undo, true
}

// folderWrong is why a session can't work in folder, or nil. "" is its own.
func folderWrong(folder string) error {
	if folder == "" {
		return nil
	}
	full := folder
	if rest, ok := strings.CutPrefix(folder, "~"); ok && (rest == "" || rest[0] == '/') {
		home, err := os.UserHomeDir()
		if err != nil {
			return errors.New("Your home folder can't be found.")
		}
		full = home + rest
	}
	switch fi, err := os.Stat(full); {
	case !strings.HasPrefix(full, "/"):
		return errors.New("Give the whole folder, starting with ~ or /.")
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("There's no folder " + cleanWhole(folder) + ".")
	case err != nil:
		return errors.New("InOut can't look in " + cleanWhole(folder) + ".")
	case !fi.IsDir():
		return errors.New(cleanWhole(folder) + " is a file, not a folder.")
	}
	return nil
}

// roleWrong is why a standing project's session can't start as role, or nil.
func roleWrong(role string) error {
	if role == "" {
		return nil
	}
	if role == roles.Harness {
		return errors.New("Only InOut starts the harness. Pick another role.")
	}
	_, err := roles.Load(paths.Roles(), role)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		var names []string
		all, _ := roles.List(paths.Roles())
		for _, r := range all {
			names = append(names, r.Name)
		}
		if near := settings.Nearest(role, names); near != "" {
			return errors.New("There's no role " + cleanWhole(role) + ". Did you mean " + near + "?")
		}
		return errors.New("There's no role " + cleanWhole(role) + ".")
	}
	return errors.New("The role " + cleanWhole(role) + " can't be used: " + cleanWhole(err.Error()))
}

func (e *standingEditor) room(m *Model, w, h int) *formRoom {
	out := &formRoom{w: w}
	if e.form != nil {
		e.form.draw(m, out, h)
	}
	return out
}

func (e *standingEditor) View(m *Model, w, h int) string { return e.room(m, w, h).view(h) }

func (e *standingEditor) Hints(m *Model) []Hint {
	if e.form == nil {
		return nil
	}
	return e.form.hints(m)
}

func (e *standingEditor) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if k.String() == "ctrl+z" {
		m.editorUndo(e.Unsaved())
		return true, nil
	}
	if e.form == nil {
		return k.Text != "", nil
	}
	return e.form.key(m, k)
}

func (e *standingEditor) Mouse(m *Model, b BlockMouse) tea.Cmd {
	return m.roomPress(b, func(w, h int) *formRoom { return e.room(m, w, h) })
}

func (e *standingEditor) Wheel(*Model, int) {}

func (e *standingEditor) Paste(_ *Model, text string) {
	if e.form != nil {
		e.form.paste(text)
	}
}

func (e *standingEditor) Cursor(m *Model) (int, int, bool) { return m.roomCursor(e.room) }

func (e *standingEditor) Unsaved() string {
	switch {
	case e.form == nil || !e.form.changed():
		return ""
	case e.was == nil:
		return "The project you're adding"
	}
	return "What you changed"
}

// standingMove says a change to standingProjects by the one project it was to.
func standingMove(_ *Model, from, to json.RawMessage) (label, was, is, item string) {
	before, okB := settings.Items(from)
	after, okA := settings.Items(to)
	if !okB || !okA {
		return "", "", "", ""
	}
	at := 0
	for at < len(before) && at < len(after) && settings.SameValue(before[at], after[at]) {
		at++
	}
	named := func(raw json.RawMessage) (p settings.StandingProject, label string) {
		_ = json.Unmarshal(raw, &p)
		return p, "Always there: " + cmp.Or(cleanWhole(p.Name), "one with no name")
	}
	same := func(a, b []json.RawMessage) bool { return slices.EqualFunc(a, b, settings.SameValue) }
	switch {
	case len(after) == len(before)+1 && same(before[at:], after[at+1:]):
		_, label = named(after[at])
		return label, "not listed", "listed", standingItems(after)[at]
	case len(before) == len(after)+1 && same(before[at+1:], after[at:]):
		_, label = named(before[at])
		return label, "listed", "not listed", addItem
	case len(before) != len(after) || at == len(before) || !same(before[at+1:], after[at+1:]):
		return "", "", "", ""
	}
	a, _ := named(before[at])
	b, label := named(after[at])
	var said [][2]string
	for _, one := range [][3]string{{a.Name, b.Name, "no name"}, {a.Cwd, b.Cwd, "no folder"}, {a.Role, b.Role, "the usual role"}, {a.Prompt, b.Prompt, "no first message"}} {
		if one[0] != one[1] {
			said = append(said, [2]string{cmp.Or(cleanWhole(one[0]), one[2]), cmp.Or(cleanWhole(one[1]), one[2])})
		}
	}
	if len(said) == 1 {
		return label, said[0][0], said[0][1], standingItems(after)[at]
	}
	return label, "as it was", "changed", standingItems(after)[at]
}

// Fills is so that its form has the room in a small window.
func (e *standingEditor) Fills() bool { return e.form != nil }
