package app

// This file is what the settings place's editors are made of: the lines of the
// room they have, and a form of text fields and buttons to put there.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/textbox"
)

// roomHit is something to click on a line of an editor's room. do is given how
// far into it the click was.
type roomHit struct {
	x, w int
	do   func(m *Model, x int) tea.Cmd
}

type roomLine struct {
	text string
	hits []roomHit
}

// formRoom is what an editor draws: its lines, and the one that has to be in view.
type formRoom struct {
	w     int
	lines []roomLine
	keep  int
	// Where the cursor is, on which line, while cursor is true.
	x, y   int
	cursor bool
}

func (r *formRoom) add(text string, hits ...roomHit) {
	r.lines = append(r.lines, roomLine{text, hits})
}

func (r *formRoom) wrap(text string, style lipgloss.Style) {
	for _, one := range strings.Split(ansi.Wrap(text, max(r.w, 1), ""), "\n") {
		r.add(style.Render(one))
	}
}

// top is the first line in view, h of them at once.
func (r *formRoom) top(h int) int { return max(min(r.keep-h+1, len(r.lines)-h), 0) }

func (r *formRoom) view(h int) string {
	var out []string
	for i := r.top(h); i < len(r.lines) && len(out) < h; i++ {
		out = append(out, r.lines[i].text)
	}
	return strings.Join(out, "\n")
}

// hit is what's at x, y of the room, h high, or nil: do it with how far into it
// the click was.
func (r *formRoom) hit(x, y, h int) func(m *Model) tea.Cmd {
	if y += r.top(h); y < 0 || y >= len(r.lines) {
		return nil
	}
	for _, hit := range r.lines[y].hits {
		if x >= hit.x && x < hit.x+hit.w {
			return func(m *Model) tea.Cmd { return hit.do(m, x-hit.x) }
		}
	}
	return nil
}

// roomPress is a press in an editor's room, which r gives the lines of. It's
// looked up in what was on screen, before anything the press itself changes.
func (m *Model) roomPress(e BlockMouse, r func(w, h int) *formRoom) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	p := m.settingsPage
	p.inside = !p.entering
	at := m.placeLayout().editor(m)
	do := r(at.W, at.H).hit(e.X, e.Y, at.H)
	p.inside, p.entering = true, false
	p.said, p.kept, p.leaving, p.news = "", false, false, ""
	if do == nil {
		return nil
	}
	return do(m)
}

// roomCursor is where the cursor is in an editor's room.
func (m *Model) roomCursor(r func(m *Model, w, h int) *formRoom) (x, y int, ok bool) {
	at := m.placeLayout().editor(m)
	out := r(m, at.W, at.H)
	top := out.top(at.H)
	return out.x, out.y - top, out.cursor && out.y >= top
}

// formField is a line of text to type, or a few of them with box.
type formField struct {
	label, about string
	empty        string   // what's said while there's nothing in it
	offers       []string // words to click instead of typing one
	in           *Input
	box          *textbox.Box
	opened       string
}

func newField(m *Model, label, about, empty, value string) *formField {
	return &formField{label: label, about: about, empty: empty, in: NewInput(value, m.set.Vim), opened: value}
}

func newBoxField(label, about, empty, value string) *formField {
	f := &formField{label: label, about: about, empty: empty, box: aboutBox(value)}
	f.opened = f.box.Value()
	return f
}

func (f *formField) value() string {
	if f.box != nil {
		return f.box.Value()
	}
	return f.in.Value()
}

type formButton struct {
	label string
	do    func(m *Model) tea.Cmd
}

// placeForm is some fields with buttons under them. Enter in a field does what
// the first button does.
type placeForm struct {
	over    bool // j or k came to the field that's on, which is typed in after i
	fields  []*formField
	note    string // under the fields
	buttons []formButton
	on      int // the field that's typed in, then the buttons
}

const formLabelW = 14

// changed reports whether anything in it isn't as it was.
func (f *placeForm) changed() bool {
	for _, one := range f.fields {
		if one.value() != one.opened {
			return true
		}
	}
	return false
}

func (f *placeForm) values() []string {
	out := make([]string, len(f.fields))
	for i, one := range f.fields {
		out[i] = strings.TrimSpace(one.value())
	}
	return out
}

func (f *placeForm) field() *formField {
	if f.on < len(f.fields) {
		return f.fields[f.on]
	}
	return nil
}

func (f *placeForm) move(by int) {
	was := f.on
	f.on = max(min(f.on+by, len(f.fields)+len(f.buttons)-1), 0)
	if to := f.field(); f.on != was && to != nil && to.in != nil && to.in.Normal() {
		to.in.Feed("esc", "") // half a command
		to.in.Feed("A", "A")  // to type in, though j or k went over it before
	}
	f.over = false
}

// vimMove is move by j or k. The field it comes to is moved in, not typed in,
// so that the other of the two goes back.
func (f *placeForm) vimMove(by int) {
	if f.on+by < 0 {
		return
	}
	f.move(by)
	if to := f.field(); to != nil && to.in != nil {
		to.in.Feed("esc", "")
	}
	f.over = true
}

// key is a key while the form has them. False is one it has no use for.
func (f *placeForm) key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name, field := k.String(), f.field()
	vimMoves := field != nil && field.in != nil && field.in.Normal() && !field.in.Pending()
	if field != nil && field.box != nil && f.over { // it has no vim keys of its own
		switch {
		case name == "i" || name == "a":
			f.over = false
			return true, nil
		case name == "j" || name == "k":
			vimMoves = true
		case k.Text != "":
			return true, nil
		case typesInto(name, ""):
			f.over = false
		}
	}
	switch {
	case name == "tab":
		f.move(1)
		return true, nil
	case name == "shift+tab":
		f.move(-1)
		return true, nil
	case name == "enter":
		at := max(f.on-len(f.fields), 0)
		if at < len(f.buttons) {
			return true, f.buttons[at].do(m)
		}
		return true, nil
	case field == nil:
		switch name {
		case "k":
			if m.set.Vim {
				f.vimMove(-1)
			} else {
				f.move(-1)
			}
		case "up":
			f.move(-1)
		case "down", "j":
			f.move(1)
		case "left", "h":
			f.on = max(f.on-1, len(f.fields))
		case "right", "l":
			f.move(1)
		default:
			return k.Text != "", nil
		}
		return true, nil
	case vimMoves && name == "k":
		f.vimMove(-1)
		return true, nil
	case vimMoves && name == "j":
		f.vimMove(1)
		return true, nil
	case name == "up" && (field.box == nil || field.box.AtTop()):
		f.move(-1)
		return true, nil
	case name == "down" && (field.box == nil || field.box.AtBottom()):
		f.move(1)
		return true, nil
	case name == "esc":
		if field.in == nil || !m.set.Vim || field.in.Normal() && !field.in.Pending() {
			return false, nil
		}
		field.in.Feed(name, k.Text)
		return true, nil
	case !typesInto(name, k.Text):
		return false, nil
	case field.box != nil:
		_, cmd := field.box.Update(k)
		return true, cmd
	}
	field.in.Feed(name, k.Text)
	return true, nil
}

// typesInto reports whether a key types, moves in or takes from a text field,
// rather than being one of the window's.
func typesInto(name, text string) bool {
	switch name {
	case "left", "right", "up", "down", "home", "end", "backspace", "delete", "ctrl+a", "ctrl+e", "ctrl+u", "ctrl+w", "shift+enter", "alt+enter",
		"alt+left", "alt+right", "alt+b", "alt+f", "alt+backspace", "super+backspace", "meta+backspace",
		"super+left", "super+right", "meta+left", "meta+right":
		return true
	}
	return text != ""
}

func (f *placeForm) paste(text string) {
	switch field := f.field(); {
	case field == nil:
	case field.box != nil:
		field.box.Update(tea.PasteMsg{Content: text})
	default:
		field.in.Insert(text)
	}
}

func (f *placeForm) hints(m *Model) []Hint {
	do := "save"
	if at := f.on - len(f.fields); at >= 0 && at < len(f.buttons) {
		do = strings.ToLower(f.buttons[at].label)
	}
	esc := Hint{Key: "esc", Label: "back", Press: "esc"}
	if f.changed() {
		esc.Label = "cancel"
	}
	return []Hint{{Key: "⏎", Label: do, Press: "enter"}, {Key: "⇥", Label: "next", Press: "tab"}, m.escTyping(f.typingIn(), esc)}
}

// typingIn is the line being typed in, nil on a button or a box of a few lines.
func (f *placeForm) typingIn() *Input {
	if f.on < len(f.fields) {
		return f.fields[f.on].in
	}
	return nil
}

// draw adds the form to r, which is h high: with what each field is for, or
// when there's no room only for the one that's typed in.
func (f *placeForm) draw(m *Model, r *formRoom, h int) {
	from := len(r.lines)
	if f.drawn(m, r, false); len(r.lines) > h {
		r.lines, r.cursor, r.keep = r.lines[:from], false, 0
		f.drawn(m, r, true)
	}
}

func (f *placeForm) drawn(m *Model, r *formRoom, brief bool) {
	t, inside := m.theme, m.settingsPage.inside
	plain := lipgloss.NewStyle()
	text, muted, focus := plain.Foreground(t.Text), plain.Foreground(t.Muted), plain.Foreground(t.Focus)
	pad := strings.Repeat(" ", formLabelW)
	w := max(r.w-formLabelW, 1)
	for i, one := range f.fields {
		on := inside && f.on == i
		label := muted
		if on {
			label = focus.Bold(true)
		}
		var rows []string
		start := len(r.lines)
		switch {
		case one.box != nil && (on || one.value() != ""):
			one.box.SetMaxLines(4)
			if on {
				one.box.Focus()
			} else {
				one.box.Blur()
			}
			for _, row := range strings.Split(one.box.View(w), "\n") {
				rows = append(rows, text.Render(strings.TrimRight(ansi.Strip(row), " ")))
			}
		case on && one.in != nil:
			shown, at := settingsInputView(one.in, w)
			r.x, r.y, r.cursor = formLabelW+at, start, true
			rows = []string{text.Render(shown)}
			if one.value() == "" {
				rows = []string{muted.Render(ansi.Truncate(one.empty, w, "…"))}
			}
		case one.value() == "":
			rows = []string{muted.Render(ansi.Truncate(one.empty, w, "…"))}
		default:
			rows = []string{text.Render(ansi.Truncate(cleanWhole(one.value()), w, "…"))}
		}
		for y, row := range rows {
			head := pad
			if y == 0 {
				head = label.Render(fit(one.label, formLabelW))
			}
			r.add(head+row, roomHit{0, r.w, func(m *Model, x int) tea.Cmd {
				f.on, f.over = i, false
				if one.box != nil {
					one.box.Focus()
					one.box.ClickAt(max(x-formLabelW, 0), y)
				}
				return nil
			}})
		}
		if on || !brief && one.about != "" {
			for _, row := range strings.Split(ansi.Wrap(one.about, w, ""), "\n") {
				if one.about != "" {
					r.add(pad + muted.Render(row))
				}
			}
		}
		if on {
			f.drawOffers(m, r, one, w)
			r.keep = len(r.lines) - 1
		}
		if !brief {
			r.add("")
		}
	}
	if f.note != "" {
		r.wrap(f.note, muted)
		if !brief {
			r.add("")
		}
	}
	row, hits, at := "", []roomHit(nil), 0
	flush := func() {
		if row != "" {
			r.add(row, hits...)
			row, hits, at = "", nil, 0
		}
	}
	for i, b := range f.buttons {
		label := " " + b.label + " "
		wide := ansi.StringWidth(label)
		if at > 0 && at+wide > r.w {
			flush()
		}
		style := plain.Background(t.Button).Foreground(t.Text)
		if inside && f.on == len(f.fields)+i {
			style = plain.Background(t.Selected).Foreground(t.Focus).Bold(true)
		}
		row += style.Render(label) + "  "
		hits = append(hits, roomHit{at, wide, func(m *Model, _ int) tea.Cmd { f.on = len(f.fields) + i; return b.do(m) }})
		at += wide + 2
		if inside && f.on == len(f.fields)+i {
			r.keep = len(r.lines)
		}
	}
	flush()
}

// drawOffers is the words to click for field one, on as many lines as it takes.
func (f *placeForm) drawOffers(m *Model, r *formRoom, one *formField, w int) {
	style := lipgloss.NewStyle().Foreground(m.theme.Focus)
	row, hits, at := strings.Repeat(" ", formLabelW), []roomHit(nil), 0
	for _, word := range one.offers {
		wide := ansi.StringWidth(word)
		if at > 0 && at+wide > w {
			r.add(row, hits...)
			row, hits, at = strings.Repeat(" ", formLabelW), nil, 0
		}
		row += style.Render(word) + "  "
		hits = append(hits, roomHit{formLabelW + at, wide, func(m *Model, _ int) tea.Cmd {
			one.in = NewInput(word, m.set.Vim)
			return nil
		}})
		at += wide + 2
	}
	if at > 0 {
		r.add(row, hits...)
	}
}

// editorUndo is ctrl+z in an editor: what was changed last, unless something
// is typed that isn't saved.
func (m *Model) editorUndo(unsaved string) {
	if unsaved != "" {
		m.settingsPage.said = "Save what you typed first, or leave it with esc. Then ^z undoes the last change."
		return
	}
	m.placeUndo("")
}

// editorSave makes a change for an editor, and says why when it can't be.
func (m *Model) editorSave(c placeChange) bool {
	p := m.settingsPage
	p.kept = false
	if p.broken != nil {
		p.said = "Nothing here can be changed until settings.json is put right."
		return false
	}
	if err := m.changeInPlace(c); err != nil {
		p.said = sentence(err.Error())
		return false
	}
	return true
}

// formBack puts form, which has what was typed for item of the setting name,
// back in the room when its change wasn't saved. put gives it to the editor.
func (m *Model) formBack(name, item string, form *placeForm, put func()) func(m *Model) {
	presses, which, save := m.settingsPage.presses, [2]string{name, item}, 0
	if item != addItem { // one that still waits is older than this
		if m.settingsPage.formSaves == nil {
			m.settingsPage.formSaves = map[[2]string]int{}
		}
		m.settingsPage.formSaves[which]++
		save = m.settingsPage.formSaves[which]
		m.settingsPage.formsBack = slices.DeleteFunc(m.settingsPage.formsBack, func(r refusedForm) bool { return r.name == name && r.item == item })
	}
	back := func(m *Model) {
		p := m.settingsPage
		if form == nil || !form.changed() || m.unsaved() != "" {
			return // there's nothing to lose, or something else is being typed
		}
		m.placeGoToItem(name, item)
		if m.rowNow().item != item {
			m.placeGoToItem(name, addItem) // it has gone from the file
		}
		put()
		p.inside = true
		p.said, p.kept = "Not saved: the file was changed just before. Look at it, and save again.", false
	}
	return func(m *Model) {
		if m.settingsPage.formSaves[which] != save {
			return // it has been saved again since, with what was typed later
		}
		m.settingsPage.formsBack = append(m.settingsPage.formsBack, refusedForm{name, item, presses, back})
		m.placeFormsBack()
	}
}

// fill types values in f's fields, and leaves the keys on the last.
func (f *placeForm) fill(m *Model, values ...string) {
	for i, v := range values {
		f.fields[i].in = NewInput(v, m.set.Vim)
	}
	f.on = len(values) - 1
}

// again is for a form made anew in place of was: the keys stay on the field
// they were on.
func (f *placeForm) again(was *placeForm) {
	if f != nil && was != nil && len(f.fields) == len(was.fields) {
		f.on, f.over = min(was.on, len(f.fields)+len(f.buttons)-1), was.over
		if on, had := f.field(), was.field(); on != nil && had != nil && on.in != nil && had.in != nil && had.in.Normal() {
			on.in.Feed("esc", "")
		}
	}
}

// leaveForm is Cancel: out of the setting, without what was typed.
func leaveForm(m *Model) tea.Cmd {
	m.settingsPage.inside = false
	m.placeGone()
	return nil
}
