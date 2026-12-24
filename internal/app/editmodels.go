package app

// This file is the editor of contextWindows: how much each model holds, which
// is what a session's % full is worked out from.

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/settings"
)

// addItem is the item of an editor that adds one.
const addItem = "+"

const (
	leastModelSize = 1000
	mostModelSize  = 1_000_000_000
)

func init() {
	placeEditors["contextWindows"] = func(*Model, string) placeEditor { return &modelsEditor{} }
	tableMoves["contextWindows"] = modelMove
}

// modelRow is one model: its size in the file, 0 for none, and what InOut
// went by for it last, 0 when that isn't known.
type modelRow struct {
	id       string
	set, now int
	inFile   bool
	wrong    string
}

type modelsEditor struct {
	raw    json.RawMessage // what the file has
	models []modelRow
	items  []placeItem
	name   string     // the selected item
	on     int        // which of its sizes the keys are on
	form   *placeForm // another model, or another size for this one
}

func (e *modelsEditor) Took(m *Model) {
	p, was := m.settingsPage, e.raw
	e.raw = m.asWritten("contextWindows")
	if p.broken != nil {
		if e.raw = was; was == nil { // as they were read last, one with a mistake too
			e.raw, _ = settings.Raw(p.set.ContextWindows)
		}
	}
	entries, ok := settings.Entries(e.raw)
	e.models = nil
	for _, one := range entries {
		row := modelRow{id: one.Name, inFile: true}
		_ = json.Unmarshal(one.Value, &row.set) // what's wrong with it is said below
		e.models = append(e.models, row)
	}
	for _, seen := range p.facts.models {
		i := slices.IndexFunc(e.models, func(r modelRow) bool { return r.id == seen.id })
		if i < 0 {
			e.models = append(e.models, seen)
		}
	}
	slices.SortStableFunc(e.models, func(a, b modelRow) int { return strings.Compare(a.id, b.id) })
	other := ""
	for _, wrong := range m.placeWrong("contextWindows") {
		i := slices.IndexFunc(e.models, func(r modelRow) bool { return ok && r.set <= 0 && settings.ProblemOf(wrong, "contextWindows."+r.id) })
		if i < 0 {
			other = wrong.Error()
			continue
		}
		e.models[i].wrong = wrong.Error()
	}

	set, _ := settings.Named("contextWindows")
	find := strings.Join([]string{set.Name, set.Label, set.Find}, " ")
	e.items = nil
	for _, r := range e.models {
		value := "InOut works it out"
		if r.set > 0 {
			value = sizeWords(r.set)
		} else if r.now > 0 {
			value = sizeWords(r.now)
		} else if r.wrong != "" {
			value = "a mistake"
		}
		e.items = append(e.items, placeItem{Heading: set.Label, Value: value, Changed: r.inFile, Wrong: r.wrong,
			Entry: settings.Entry{Name: r.id, Label: cleanWhole(r.id), About: set.About, Find: find}})
	}
	about := "For a model that isn't in this list. The models your open sessions use are in it already."
	e.items = append(e.items, placeItem{Heading: set.Label, Value: "›", Wrong: other,
		Entry: settings.Entry{Name: addItem, Label: "+ Another model", About: about, Find: "add new " + find}})
	if e.form == nil || !settings.SameValue(was, e.raw) && !e.form.changed() {
		on := e.on
		if e.Goto(m, e.name); e.form == nil && p.inside && settings.SameValue(was, e.raw) {
			e.on = min(on, len(e.sizes()))
		}
	}
}

func (e *modelsEditor) Items() []placeItem { return e.items }

func (e *modelsEditor) model() (modelRow, bool) {
	i := slices.IndexFunc(e.models, func(r modelRow) bool { return r.id == e.name })
	if i < 0 {
		return modelRow{}, false
	}
	return e.models[i], true
}

func (e *modelsEditor) Goto(m *Model, name string) {
	e.name, e.form = name, nil
	if name == addItem {
		e.form = &placeForm{
			fields: []*formField{
				newField(m, "Model", "Its full name, as the agent gives it.", "such as claude-opus-5-5", ""),
				newField(m, "Holds", sizeHelp, "such as 200k", ""),
			},
			buttons: []formButton{{"Save", e.add}, {"Cancel", leaveForm}},
		}
		return
	}
	r, _ := e.model()
	e.on = max(slices.Index(e.sizes(), r.set), 0)
}

const sizeHelp = "In tokens: type 200k, 1M or 1,000,000."

// sizes are what the selected model can be set to with one key: 0 is leaving
// it to InOut.
func (e *modelsEditor) sizes() []int {
	r, _ := e.model()
	out := []int{0, 200_000, 1_000_000}
	if r.set > 0 && !slices.Contains(out, r.set) {
		out = append(out, r.set)
	}
	return out
}

func (e *modelsEditor) room(m *Model, w, h int) *formRoom {
	t, p := m.theme, m.settingsPage
	out := &formRoom{w: w}
	if e.form != nil {
		e.form.draw(m, out, h)
		return out
	}
	r, ok := e.model()
	if !ok {
		return out
	}
	plain := lipgloss.NewStyle()
	line := func(i int, dot, label string, style lipgloss.Style, do func(m *Model) tea.Cmd) {
		if p.inside && e.on == i {
			style, out.keep = style.Background(t.Selected), len(out.lines)
		}
		label = dot + ansi.Truncate(label, max(w-2, 1), "…")
		out.add(style.Render(label), roomHit{0, ansi.StringWidth(label), func(m *Model, _ int) tea.Cmd { e.on = i; return do(m) }})
	}
	for i, size := range e.sizes() {
		label := "let InOut work it out"
		if size > 0 {
			label = sizeWords(size)
		} else if r.set == 0 && r.now > 0 {
			label += " (" + sizeWords(r.now) + " now)"
		}
		if size == r.set && r.wrong == "" {
			line(i, "◉ ", label, plain.Foreground(t.Focus).Bold(true), func(m *Model) tea.Cmd { return e.pick(m, i) })
		} else {
			line(i, "○ ", label, plain.Foreground(t.Text), func(m *Model) tea.Cmd { return e.pick(m, i) })
		}
	}
	line(len(e.sizes()), "+ ", "another size: type 400k or 2M", plain.Foreground(t.Text), func(m *Model) tea.Cmd { return e.pick(m, len(e.sizes())) })
	return out
}

func (e *modelsEditor) View(m *Model, w, h int) string { return e.room(m, w, h).view(h) }

// pick is the size the keys are on, i, being chosen.
func (e *modelsEditor) pick(m *Model, i int) tea.Cmd {
	sizes := e.sizes()
	if i < len(sizes) {
		e.save(m, e.name, sizes[i])
		return nil
	}
	e.form = &placeForm{fields: []*formField{newField(m, "Holds", sizeHelp, "such as 400k", "")},
		buttons: []formButton{{"Save", func(m *Model) tea.Cmd {
			size, err := parseSize(e.form.values()[0])
			if err != nil {
				m.settingsPage.said = err.Error()
				return nil
			}
			e.save(m, e.name, size)
			return nil
		}}, {"Cancel", func(m *Model) tea.Cmd { e.Goto(m, e.name); return nil }}}}
	return nil
}

func (e *modelsEditor) Add(*Model) func(m *Model) {
	id, form := e.name, e.form
	return func(m *Model) { e.form.fill(m, id, form.values()[0]) }
}

// add is Save for another model.
func (e *modelsEditor) add(m *Model) tea.Cmd {
	p, typed := m.settingsPage, e.form.values()
	id := typed[0]
	size, err := parseSize(typed[1])
	switch {
	case id == "":
		p.said, e.form.on = "Type the model's name.", 0
	case strings.ContainsFunc(id, func(r rune) bool { return r <= ' ' }):
		p.said, e.form.on = "A model's name has no spaces in it.", 0
	case slices.ContainsFunc(e.models, func(r modelRow) bool { return r.id == id && r.inFile }):
		p.said, e.form.on = id+" has a size already. It's in the list.", 0
	case err != nil:
		p.said, e.form.on = err.Error(), 1
	default:
		if e.save(m, id, size) {
			m.placeGoToItem("contextWindows", id)
		}
	}
	return nil
}

// save gives model id a size, 0 for none of its own.
func (e *modelsEditor) save(m *Model, id string, size int) bool {
	var value any
	if size > 0 {
		value = size
	}
	raw, err := settings.WithEntry(m.asWritten("contextWindows"), id, value)
	if err != nil {
		m.settingsPage.said = sentence(err.Error())
		return false
	}
	form := e.form
	e.form = nil // so that it's made again from what's saved
	c := tableChange("contextWindows", raw)
	c.Refused = m.formBack("contextWindows", e.name, form, func() {
		if e.name == addItem && len(form.fields) == 1 { // the model has gone from the file
			e.form.fill(m, id, form.values()[0])
			return
		}
		e.form = form
	})
	if !m.editorSave(c) {
		e.form = form
		return false
	}
	return true
}

// tableChange is the change that makes the table or list called name raw, nil
// for one with nothing left in it.
func tableChange(name string, raw json.RawMessage) placeChange {
	c := placeChange{Name: name, Whole: true}
	if raw != nil {
		c.To = raw
	}
	return c
}

func (e *modelsEditor) Hints(m *Model) []Hint {
	if e.form != nil {
		return e.form.hints(m)
	}
	return []Hint{{Key: "⏎", Label: "use it", Press: "enter"}, {Key: "↑/↓", Label: "move"}}
}

func (e *modelsEditor) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name := k.String()
	if name == "ctrl+z" {
		m.editorUndo(e.Unsaved())
		return true, nil
	}
	if e.form != nil {
		took, cmd := e.form.key(m, k)
		if !took && name == "esc" && e.name != addItem && e.form != nil && !e.form.changed() {
			e.Goto(m, e.name) // back to its sizes first
			e.on = len(e.sizes())
			return true, nil
		}
		return took, cmd
	}
	// No letter changes anything: whoever presses one may think they're typing.
	switch vim := m.set.Vim; {
	case name == "up", name == "k" && vim:
		e.on = max(e.on-1, 0)
	case name == "down", name == "j" && vim:
		e.on = min(e.on+1, len(e.sizes()))
	case name == "enter":
		return true, e.pick(m, e.on)
	case len(k.Text) == 1 && k.Text >= "0" && k.Text <= "9": // a size being typed
		e.on = len(e.sizes())
		e.pick(m, e.on)
		return e.form.key(m, k)
	default:
		return k.Text != "", nil
	}
	return true, nil
}

func (e *modelsEditor) Mouse(m *Model, b BlockMouse) tea.Cmd {
	return m.roomPress(b, func(w, h int) *formRoom { return e.room(m, w, h) })
}

func (e *modelsEditor) Wheel(*Model, int) {}

func (e *modelsEditor) Paste(_ *Model, text string) {
	if e.form != nil {
		e.form.paste(text)
	}
}

func (e *modelsEditor) Cursor(m *Model) (int, int, bool) {
	return m.roomCursor(e.room)
}

func (e *modelsEditor) Unsaved() string {
	if e.form != nil && e.form.changed() {
		return "The size you typed"
	}
	return ""
}

// parseSize is a model's size as it's typed: 200k, 1M, 1.5m or 1,000,000.
func parseSize(typed string) (int, error) {
	t := strings.ToLower(strings.TrimSpace(typed))
	t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(t, "tokens"), "token"))
	t = strings.NewReplacer(",", "", " ", "", "_", "").Replace(t)
	times := 1.0
	if rest, ok := strings.CutSuffix(t, "k"); ok {
		t, times = rest, 1e3
	} else if rest, ok := strings.CutSuffix(t, "m"); ok {
		t, times = rest, 1e6
	}
	n, err := strconv.ParseFloat(t, 64)
	switch size := n * times; {
	case t == "":
		return 0, errors.New("Type how many tokens it holds, such as 200k.")
	case err != nil || size != size || strings.ContainsAny(t, "xpn+"):
		return 0, errors.New("That isn't a size. Type a number such as 200k, 1M or 1,000,000.")
	case size < leastModelSize:
		if times == 1 && size >= 1 {
			return 0, errors.New("That's only " + t + " tokens. Did you mean " + t + "k?")
		}
		return 0, errors.New("It has to be at least 1,000 tokens.")
	case size > mostModelSize:
		return 0, errors.New("That's more than any model holds.")
	case size != float64(int(size)):
		return 0, errors.New("It has to be a whole number of tokens.")
	default:
		return int(size), nil
	}
}

// sizeWords is a model's size as it's shown.
func sizeWords(n int) string { return settings.Thousands(n) + " tokens" }

// modelMove says a change to contextWindows by the one model it was to.
func modelMove(_ *Model, from, to json.RawMessage) (label, was, is, item string) {
	name, before, after, ok := oneEntry(from, to)
	if !ok {
		return "", "", "", ""
	}
	words := func(raw json.RawMessage) string {
		var n int
		switch {
		case raw == nil:
			return "InOut works it out"
		case json.Unmarshal(raw, &n) != nil:
			return "a mistake"
		}
		return sizeWords(n)
	}
	return "Size of " + cleanWhole(name), words(before), words(after), name
}

// oneEntry is the one entry that differs between two tables, false when it
// isn't just one. A nil value is for none.
func oneEntry(from, to json.RawMessage) (name string, before, after json.RawMessage, ok bool) {
	was, okWas := settings.Entries(from)
	is, okIs := settings.Entries(to)
	if !okWas || !okIs {
		return "", nil, nil, false
	}
	of := func(in []settings.TableEntry, name string) json.RawMessage {
		if i := slices.IndexFunc(in, func(e settings.TableEntry) bool { return e.Name == name }); i >= 0 {
			return in[i].Value
		}
		return nil
	}
	seen := map[string]bool{}
	for _, one := range append(was, is...) {
		if a, b := of(was, one.Name), of(is, one.Name); !seen[one.Name] && !settings.SameValue(a, b) {
			if ok {
				return "", nil, nil, false
			}
			name, before, after, ok = one.Name, a, b, true
		}
		seen[one.Name] = true
	}
	return name, before, after, ok
}

// Fills is so that its form has the room in a small window.
func (e *modelsEditor) Fills() bool { return e.form != nil }
