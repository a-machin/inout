package app

// This file is the editor of what plugins have in settings.json that they
// don't declare, so that has no row of its own kind. A plugin without anything
// to set is said here too, and one that isn't installed any more.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

func init() {
	placeEditors["plugins"] = func(*Model, string) placeEditor { return &pluginsEditor{} }
}

// pluginItem is a row of the editor: key of plugin id. With whole it's the
// plugin's entry, which can't be read, and with neither it's only words.
type pluginItem struct {
	name, id, key string
	whole         bool
	raw           json.RawMessage
}

type pluginsEditor struct {
	of    []pluginItem
	items []placeItem
	name  string
	form  *placeForm
}

const (
	addPluginAbout = "For a setting that a plugin's instructions name and InOut doesn't list. What it changes is for the plugin to say."
	pluginAbout    = "%s has this in your settings, but doesn't tell InOut what it is. Its instructions should say what you can type. It could be a password, so it isn't shown."
	pluginGone     = "This is kept for %s, which isn't installed here. It does nothing unless that comes back. It could be a password, so it isn't shown."
	pluginNotKept  = "InOut doesn't keep the old one, so this can't be undone."
)

// pluginName is what plugin id is called, and whether it's installed. Without
// the list of them, from an older server, it's its id and taken as installed.
func (m *Model) pluginName(id string) (string, bool) {
	for _, p := range m.plugins.Installed {
		if p.ID == id {
			return cmp.Or(p.Name, id), true
		}
	}
	return cleanWhole(id), len(m.plugins.Installed) == 0
}

// declares reports whether plugin id says it has a setting called key, and
// what it calls it.
func (m *Model) declares(id, key string) (title string, ok bool) {
	for _, ps := range m.plugins.Settings {
		if ps.Plugin == id && ps.Key == key {
			return ps.Title, true
		}
	}
	return "", false
}

func (e *pluginsEditor) Took(m *Model) {
	p := m.settingsPage
	raw := m.asWritten("plugins")
	if p.broken != nil {
		raw, _ = settings.Raw(p.set.Plugins)
	}
	set, _ := settings.Named("plugins")
	find := strings.Join([]string{set.Name, set.Label, set.Find}, " ")
	e.of, e.items = nil, nil
	add := func(of pluginItem, it placeItem) {
		it.Name, it.Find = of.name, strings.TrimSpace(it.Find+" "+of.id+" "+find)
		e.of, e.items = append(e.of, of), append(e.items, it)
	}
	wrong := m.placeWrong("plugins")
	entries, ok := settings.Entries(raw)
	said := map[string]bool{}
	for _, one := range entries {
		name, installed := m.pluginName(one.Name)
		heading, about := name, strings.Replace(pluginAbout, "%s", name, 1)
		if !installed {
			heading, about = name+", not installed", strings.Replace(pluginGone, "%s", name, 1)
		}
		inside, fine := settings.Entries(one.Value)
		if !fine {
			it := placeItem{Heading: heading, Value: "a mistake", Changed: true, Wrong: "InOut can't use this.",
				Entry: settings.Entry{Label: "Everything it has set", About: "What a plugin has set is a group of settings, and this isn't one, so " + name + " gets none of it."}}
			if i := slices.IndexFunc(wrong, func(w settings.Problem) bool { return w.Key == "plugins."+one.Name }); i >= 0 {
				it.Wrong = wrong[i].Error()
			}
			add(pluginItem{name: one.Name, id: one.Name, whole: true, raw: one.Value}, it)
			said[one.Name] = true
			continue
		}
		for _, in := range inside {
			if _, has := m.declares(one.Name, in.Name); has {
				continue
			}
			said[one.Name] = true
			add(pluginItem{name: one.Name + "." + in.Name, id: one.Name, key: in.Name, raw: in.Value},
				placeItem{Heading: heading, Value: hiddenText, Changed: true, Entry: settings.Entry{Label: cleanWhole(in.Name), About: about}})
		}
	}
	for _, one := range m.plugins.Installed {
		has := slices.ContainsFunc(m.plugins.Settings, func(ps protocol.PluginSetting) bool { return ps.Plugin == one.ID })
		if name := cmp.Or(one.Name, one.ID); !has && !said[one.ID] {
			does := ""
			if one.About != "" {
				does = strings.TrimSuffix(cleanWhole(one.About), ".") + ". "
			}
			add(pluginItem{name: one.ID}, placeItem{Heading: name, Value: "nothing to set", Entry: settings.Entry{Label: name, About: does + "It has nothing to set."}})
		}
	}
	last := placeItem{Heading: "Something else", Value: "›", Entry: settings.Entry{Label: "+ Set something not listed", About: addPluginAbout, Find: "add new"}}
	if len(m.plugins.Installed) == 0 && len(m.plugins.Settings) == 0 {
		add(pluginItem{name: "none"}, placeItem{Heading: "Your plugins", Value: "no plugins yet", Entry: settings.Entry{Label: "Plugins",
			About: "A plugin is an add-on to InOut. When you have one, what you can set in it is here. Ask Claude in any tab to find or install one."}})
	}
	if !ok && len(wrong) > 0 {
		last.Wrong = wrong[0].Error()
	}
	add(pluginItem{name: addItem}, last)
	if form := e.form; form == nil || !form.changed() {
		e.Goto(m, e.name)
		e.form.again(form)
	}
}

func (e *pluginsEditor) Items() []placeItem { return e.items }

func (e *pluginsEditor) item() (pluginItem, bool) {
	i := slices.IndexFunc(e.of, func(o pluginItem) bool { return o.name == e.name })
	if i < 0 {
		return pluginItem{}, false
	}
	return e.of[i], true
}

func (e *pluginsEditor) Goto(m *Model, name string) {
	e.name, e.form = name, nil
	of, ok := e.item()
	switch {
	case !ok:
	case name == addItem:
		which := newField(m, "Plugin", "The plugin it's for.", "its id, such as tally", "")
		for _, p := range m.plugins.Installed {
			which.offers = append(which.offers, p.ID)
		}
		e.form = &placeForm{
			fields: []*formField{which,
				newField(m, "Setting", "Its name, as the plugin's instructions write it.", "such as exportFolder", ""),
				newField(m, "Value", "A number, true or false, or text. Put a number in \"quotes\" to have it as text.", "type it", "")},
			buttons: []formButton{{"Save", e.add}, {"Cancel", leaveForm}},
		}
	case of.whole:
		e.form = &placeForm{buttons: []formButton{{"Take it out", e.remove}}, note: pluginNotKept}
	case of.key != "":
		kind := jsonKind(of.raw)
		e.form = &placeForm{
			fields:  []*formField{newField(m, "New value", kind.help, "type a new one", "")},
			buttons: []formButton{{"Save", e.save}, {"Cancel", leaveForm}, {"Take it out", e.remove}},
			note:    pluginNotKept,
		}
	}
}

// valueKind is a kind of JSON value, and how one is typed.
type valueKind struct {
	help, wrong string
	first       string // what its JSON can start with
}

var valueKinds = []valueKind{
	{"It's text now. Type a new one, or esc to keep the one you have.", "", `"`},
	{"It's on or off now: type true or false.", "It has to be true or false.", "tf"},
	{"It's a number now, so type a number.", "It has to be a number.", "-0123456789"},
	{"It's a list now, so type one as the plugin's instructions show it, such as [\"a\", \"b\"].", "It has to be a list, such as [\"a\", \"b\"].", "["},
	{"It's a group of settings now, so type one as the plugin's instructions show it, such as {\"a\": 1}.", "It has to be a group, such as {\"a\": 1}.", "{"},
}

// jsonKind is raw's kind. null counts as text.
func jsonKind(raw json.RawMessage) valueKind {
	raw = bytes.TrimSpace(raw)
	for _, k := range valueKinds {
		if len(raw) > 0 && strings.IndexByte(k.first, raw[0]) >= 0 {
			return k
		}
	}
	return valueKinds[0]
}

// typed is text as a value of kind k.
func (k valueKind) typed(text string) (json.RawMessage, error) {
	if text == "" {
		return nil, errors.New("Type a new one, or esc to keep the one you have.")
	}
	if k.first == `"` {
		return settings.Raw(text)
	}
	raw := json.RawMessage(text)
	if !json.Valid(raw) || jsonKind(raw).first != k.first || string(raw) == "null" {
		return nil, errors.New(k.wrong)
	}
	return raw, nil
}

func (e *pluginsEditor) Add(m *Model) func(m *Model) {
	of, _ := e.item()
	form := e.form
	if _, installed := m.pluginName(of.id); !installed {
		return nil // its form takes no plugin that isn't here
	}
	return func(m *Model) {
		text := form.values()[0]
		if raw, err := settings.Raw(text); err == nil && jsonKind(of.raw).first == `"` && json.Valid([]byte(text)) {
			text = string(raw) // in quotes, so that it's saved as text
		}
		e.form.fill(m, of.id, of.key, text)
	}
}

func (e *pluginsEditor) save(m *Model) tea.Cmd {
	of, ok := e.item()
	if !ok {
		return nil
	}
	raw, err := jsonKind(of.raw).typed(e.form.values()[0])
	if err != nil {
		m.settingsPage.said, e.form.on = err.Error(), 0
		return nil
	}
	if e.put(m, of.id, of.key, raw) {
		e.saved(m, "Saved.")
	}
	return nil
}

func (e *pluginsEditor) remove(m *Model) tea.Cmd {
	of, ok := e.item()
	if !ok {
		return nil
	}
	if e.put(m, of.id, of.key, nil) {
		m.settingsPage.inside = false
		e.saved(m, "Taken out.")
	}
	return nil
}

func (e *pluginsEditor) add(m *Model) tea.Cmd {
	p, typed := m.settingsPage, e.form.values()
	id, key, text := typed[0], typed[1], typed[2]
	for _, one := range m.plugins.Installed { // by its name does too
		if strings.EqualFold(one.Name, id) {
			id = one.ID
		}
	}
	_, installed := m.pluginName(id)
	title, has := m.declares(id, key)
	entries, _ := settings.Entries(m.asWritten("plugins"))
	if i := slices.IndexFunc(entries, func(t settings.TableEntry) bool { return t.Name == id }); i >= 0 {
		entries, _ = settings.Entries(entries[i].Value)
	} else {
		entries = nil
	}
	there := slices.ContainsFunc(entries, func(t settings.TableEntry) bool { return t.Name == key })
	switch {
	case id == "":
		p.said, e.form.on = "Say which plugin it's for.", 0
	case !installed:
		p.said, e.form.on = "There's no plugin called "+cleanWhole(id)+" here.", 0
	case key == "":
		p.said, e.form.on = "Type the setting's name.", 1
	case has:
		p.said, e.form.on = "That's in the list already, as \""+cleanWhole(title)+"\".", 1
	case there:
		p.said, e.form.on = cleanWhole(key)+" is in the list already.", 1
	case text == "":
		p.said, e.form.on = "Type what to set it to.", 2
	default:
		raw := json.RawMessage(text)
		if !json.Valid(raw) || text == "null" {
			raw, _ = settings.Raw(text)
		}
		if e.put(m, id, key, raw) {
			m.placeGoToItem("plugins", id+"."+key)
			e.saved(m, "Saved.")
		}
	}
	return nil
}

// put gives plugin id's key a value, or takes it out for nil. With no key it's
// all the plugin has. The rest of what it has stays.
func (e *pluginsEditor) put(m *Model, id, key string, raw json.RawMessage) bool {
	var to any
	if raw != nil {
		to = raw
	}
	all := m.asWritten("plugins")
	entries, ok := settings.Entries(all)
	var c placeChange
	var err error
	switch dotted := strings.Contains(id, "."); {
	case ok && !dotted && key != "" && !strings.Contains(key, "."):
		c = placeChange{Name: "plugins." + id + "." + key, To: to}
	default: // a name with a dot in it would be taken for two
		var has, next json.RawMessage
		if i := slices.IndexFunc(entries, func(t settings.TableEntry) bool { return t.Name == id }); i >= 0 {
			has = entries[i].Value
		}
		if key != "" {
			next, err = settings.WithEntry(has, key, to)
		}
		if err == nil && ok && !dotted {
			c = tableChange("plugins."+id, next)
			break
		}
		var one any
		if next != nil {
			one = next
		}
		if err == nil {
			next, err = settings.WithEntry(all, id, one)
		}
		c = tableChange("plugins", next)
	}
	if err != nil {
		m.settingsPage.said = sentence(err.Error())
		return false
	}
	form := e.form
	e.form = nil // so that it's made again from what's saved
	c.Refused = m.formBack("plugins", e.name, form, func() {
		if e.name == addItem && len(form.fields) == 1 { // the setting has gone from the file
			text := form.values()[0]
			if raw[0] == '"' && json.Valid([]byte(text)) {
				text = string(raw) // in quotes, so that it's saved as text again
			}
			e.form.fill(m, id, key, text)
			return
		}
		e.form = form
	})
	if raw == nil {
		c.Refused = nil // nobody asked for a value
	}
	if !m.editorSave(c) {
		e.form = form
		return false
	}
	return true
}

// saved says so, as the value itself isn't shown.
func (e *pluginsEditor) saved(m *Model, what string) {
	m.settingsPage.said, m.settingsPage.kept = what, true
}

func (e *pluginsEditor) room(m *Model, w, h int) *formRoom {
	out := &formRoom{w: w}
	if e.form != nil {
		e.form.draw(m, out, h)
	}
	return out
}

func (e *pluginsEditor) View(m *Model, w, h int) string { return e.room(m, w, h).view(h) }

func (e *pluginsEditor) Hints(m *Model) []Hint {
	if e.form == nil {
		return nil
	}
	return e.form.hints(m)
}

func (e *pluginsEditor) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if k.String() == "ctrl+z" {
		m.editorUndo(e.Unsaved())
		return true, nil
	}
	if e.form == nil {
		return k.Text != "", nil
	}
	return e.form.key(m, k)
}

func (e *pluginsEditor) Mouse(m *Model, b BlockMouse) tea.Cmd {
	return m.roomPress(b, func(w, h int) *formRoom { return e.room(m, w, h) })
}

func (e *pluginsEditor) Wheel(*Model, int) {}

func (e *pluginsEditor) Paste(_ *Model, text string) {
	if e.form != nil {
		e.form.paste(text)
	}
}

func (e *pluginsEditor) Cursor(m *Model) (int, int, bool) { return m.roomCursor(e.room) }

func (e *pluginsEditor) Unsaved() string {
	if e.form != nil && e.form.changed() {
		return "What you typed"
	}
	return ""
}

// Fills is so that its form has the room in a small window.
func (e *pluginsEditor) Fills() bool { return e.form != nil }
