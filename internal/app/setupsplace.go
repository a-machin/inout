package app

// This file is moving a setup to another computer, as three rows of the
// settings place: saving this one to a file, loading one, and undoing the last
// load. Loading and undoing show everything they'd do first, and do it only for
// a y once the end of that has been in view. internal/setups has the words and
// the file, which inout config uses too. Everything that reads or writes a file
// is done behind the keys, after the settings being saved (filework.go).

import (
	"errors"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/setups"
)

// The rows, which aren't settings.
const (
	saveSetupKey = "(save setup)"
	loadSetupKey = "(load setup)"
	undoSetupKey = "(undo setup)"
)

func init() {
	for _, key := range []string{saveSetupKey, loadSetupKey, undoSetupKey} {
		placeEditors[key] = func(m *Model, project string) placeEditor { return newSetupsEditor(m, key) }
	}
}

// setupRows are the three rows.
func setupRows() []settingRow {
	row := func(key, label, about, find string) settingRow {
		return settingRow{key: key, label: label, about: about, kind: rowOpens, value: "", empty: "›", group: "Setup", heading: "Another computer",
			entry: settings.Entry{Name: key, Label: label, About: about, Find: find + " setup move another other new computer mac machine transfer migrate copy sync file"}}
	}
	return []settingRow{
		row(saveSetupKey, "Save this setup to a file", "Your settings, your own themes and agents, and the roles you wrote or changed, as one file for another computer. Projects, sessions, notes and which plugins you have aren't in it.", "export backup"),
		row(loadSetupKey, "Load a setup from a file", "Shows what a setup saved on another computer would change on this one. Nothing changes until you say so.", "import restore"),
		row(undoSetupKey, "Undo the last setup loaded", "Puts back the settings, themes, agents and roles there were before the last setup was loaded.", "revert back restore"),
	}
}

// setupsEditor is one of the three.
type setupsEditor struct {
	m    *Model
	key  string
	box  *Input // the file's path, nil for undoing
	nav  *keys.Nav
	busy bool // a file is being read or written
	said string
	bad  bool // said is why it couldn't

	replace bool // y writes over the setup that's there
	file    string
	plan    *setupfile.Plan
	back    *setupfile.Back
	full    bool               // texts too
	texts   []setupfile.Change // the files there are to read in full
	done    bool               // what's shown has been done
	asked   bool               // undo has been worked out since it was gone into

	parts []setups.Part // what's shown, under intro
	intro string
	top   int
	read  int  // how many lines have been in view, from the first on with none missed
	readW int  // how wide they were
	seen  bool // all of them have
	small bool // there's no room to read them in
}

func newSetupsEditor(m *Model, key string) *setupsEditor {
	e := &setupsEditor{m: m, key: key, nav: keys.NewNav(m.set.Vim)}
	switch key {
	case saveSetupKey:
		e.box = NewInput("~/"+setups.Name, m.set.Vim)
	case loadSetupKey:
		e.box = NewInput("", m.set.Vim)
	}
	return e
}

func (e *setupsEditor) Took(m *Model)          { e.nav = keys.NewNav(m.set.Vim) }
func (e *setupsEditor) Items() []placeItem     { return nil }
func (e *setupsEditor) Goto(*Model, string)    {}
func (e *setupsEditor) Fills() bool            { return e.shows() }
func (e *setupsEditor) Unsaved() string        { return "" } // what's typed stays for next time
func (e *setupsEditor) shows() bool            { return e.intro != "" }
func (e *setupsEditor) asks() bool             { return e.shows() && !e.done && (e.plan != nil || e.back != nil) }
func (e *setupsEditor) typing() bool           { return e.box != nil && !e.shows() && !e.replace && !e.busy }
func (e *setupsEditor) say(s string, bad bool) { e.said, e.bad = s, bad }

// show has the room show what would be done, or what has been, from its top.
func (e *setupsEditor) show(intro string, parts []setups.Part) {
	e.intro, e.parts, e.texts, e.top, e.read, e.seen, e.full = intro, parts, nil, 0, 0, false, false
}

// clear goes back to the file's name.
func (e *setupsEditor) clear() {
	e.plan, e.back, e.done, e.replace = nil, nil, false, false
	e.show("", nil)
}

// work does a job with the setups behind the keys, and then what then says.
func (e *setupsEditor) work(m *Model, apart bool, do func() error, then func(m *Model, err error)) {
	if m.computer.ConfigDir == "" {
		e.say("This window has no folder of settings to work with.", true)
		return
	}
	e.busy = true
	if !apart {
		m.savesDue++ // as it changes the settings
	}
	m.later(fileWork{do: do, apart: apart, then: func(m *Model, err error) tea.Cmd {
		if !apart {
			m.savedOne()
		}
		e.busy = false
		e.say("", false)
		then(m, err)
		if e.bad && !m.placeShowing() {
			m.notice = e.said
		}
		return nil
	}})
}

// path is what's typed, in full. One that isn't from / or ~ is in the home
// folder, as a window has no folder of its own. It looks for the file.
func (e *setupsEditor) path(c setupfile.Computer, typed string) string {
	file := setups.Path(typed, c.Home)
	if file != "" && !filepath.IsAbs(file) {
		file = filepath.Join(c.Home, file)
	}
	return file
}

func (e *setupsEditor) accept(m *Model) {
	typed := strings.TrimSpace(e.box.Value())
	if typed == "" {
		e.say("Type where the file is, or drag it here.", true)
		return
	}
	if e.key == saveSetupKey {
		e.save(m, false)
		return
	}
	c := m.computer
	var file string
	var plan setupfile.Plan
	e.work(m, true, func() error {
		file = e.path(c, typed)
		f, err := setupfile.Read(file)
		if err == nil {
			plan, err = c.Plan(f)
		}
		return err
	}, func(m *Model, err error) {
		if err != nil {
			e.say(sentence(setups.Tilde(file, c.Home)+": "+err.Error())+" Nothing was changed.", true)
			return
		}
		e.file, e.plan = setups.Tilde(file, c.Home), &plan
		intro := setups.From(plan) + " This is what it would change. Nothing has yet. What's already the same here isn't listed."
		if plan.Nothing() {
			e.done = true
			intro = setups.From(plan) + " " + setups.NothingToChange
		}
		e.show(intro, setups.Parts(plan))
		for _, r := range plan.Runs {
			if r.Text != "" {
				e.texts = append(e.texts, setupfile.Change{What: r.What, Now: r.Text})
			}
		}
	})
}

func (e *setupsEditor) save(m *Model, replace bool) {
	c, typed := m.computer, e.box.Value()
	var saved setups.Saved
	e.work(m, true, func() (err error) {
		saved, err = setups.Save(c, e.path(c, typed), replace)
		return err
	}, func(m *Model, err error) {
		e.replace = false
		switch {
		case errors.Is(err, setups.ErrThere):
			e.replace = true
			return
		case err != nil:
			e.say(sentence(err.Error())+" Nothing was saved.", true)
			return
		}
		e.done = true
		var parts []setups.Part
		if saved.Hidden != "" {
			parts = append(parts, setups.Part{Heading: saved.Hidden})
		}
		if len(saved.Left) > 0 {
			parts = append(parts, setups.Part{Heading: "Left out:", Rows: saved.Left})
		}
		parts = append(parts, setups.Part{Heading: "On the other computer:", Rows: []setups.Row{
			{Name: "Copy the file there"}, {Name: "Open Settings, then Setup, and choose \"Load a setup from a file\""}}},
			setups.Part{Heading: setups.ReadItThrough})
		e.show(saved.Says, parts)
	})
}

// load does what the plan says.
func (e *setupsEditor) load(m *Model) {
	c, plan := m.computer, *e.plan
	e.work(m, false, func() error { return c.Load(plan) }, func(m *Model, err error) {
		if err != nil {
			e.clear()
			e.say(sentence(err.Error())+" Press enter to look again.", true)
			return
		}
		e.done = true
		var rows []setups.Row
		for _, l := range setups.Later(plan) {
			rows = append(rows, setups.Row{Name: l})
		}
		parts := []setups.Part{{Heading: "To have back what was here, choose \"Undo the last setup loaded\", under this one in the list."}}
		if len(rows) > 0 {
			parts = append([]setups.Part{{Heading: "Some of it comes later:", Rows: rows}}, parts...)
		}
		e.show("Loaded "+e.file+". Open tabs carry on.", parts)
		m.setupsAgain()
	})
}

// setupsAgain has undoing worked out again the next time it's gone into.
func (m *Model) setupsAgain() {
	if e, ok := m.editor("", undoSetupKey).(*setupsEditor); ok {
		e.asked = false
		e.clear()
	}
}

// look works out what undoing the last load would do.
func (e *setupsEditor) look(m *Model) {
	e.asked = true
	c := m.computer
	var back setupfile.Back
	e.clear()
	e.work(m, true, func() (err error) { back, err = c.Back(); return err }, func(m *Model, err error) {
		switch {
		case err != nil:
			e.say(sentence(err.Error()), !errors.Is(err, setupfile.ErrNothingKept))
			return
		case len(back.Files) == 0:
			e.say("Everything is already as it was before the last setup was loaded.", false)
			return
		}
		e.back = &back
		var texts []setupfile.Change
		for _, f := range back.Texts {
			if strings.HasPrefix(f.What, "agents/") || strings.HasPrefix(f.What, "roles/") {
				texts = append(texts, setupfile.Change{What: f.What, Now: setupfile.FileSaid(f.What, f.Now)})
			}
		}
		var parts []setups.Part
		if len(back.Edited) > 0 {
			parts = append(parts, setups.Part{Heading: "Changed since the setup was loaded: " + strings.Join(back.Edited, ", ") + ". Those changes go too."})
		}
		parts = append(parts, setups.Part{Heading: "It would do this:", Rows: setupFiles(back)})
		if len(back.Runs) > 0 {
			parts = append(parts, setups.Part{Heading: "These start programs, or tell an agent what to do:", Rows: setups.Runs(back.Runs)})
		}
		if len(back.Unread) > 0 {
			parts = append(parts, setups.Part{Heading: "In settings.json before or after, and this InOut can't read them: " + strings.Join(back.Unread, ", ") + "."})
		}
		if len(texts) > 0 {
			parts = append(parts, setups.Part{Heading: "An agent's file says which program to start, and a role's what an agent is told. Press r to read the ones coming back. One that mentions a password, key or token isn't shown, but InOut can miss one."})
		}
		e.show("What was here before the last setup was loaded comes back. Nothing has changed yet.", parts)
		e.texts = texts
	})
}

func setupFiles(b setupfile.Back) (rows []setups.Row) {
	rows = setups.Changes(b.Settings)
	for _, f := range b.Files {
		rows = append(rows, setups.Row{Name: f})
	}
	return rows
}

func (e *setupsEditor) undo(m *Model) {
	c, back := m.computer, *e.back
	e.work(m, false, func() error { return c.Undo(back) }, func(m *Model, err error) {
		if err != nil {
			e.clear()
			e.asked = false
			e.say(sentence(err.Error()), true)
			return
		}
		e.done = true
		e.show("Done.", []setups.Part{{Heading: "What was done:", Rows: setupFiles(back)},
			{Heading: "To have the loaded setup again, come back to this and undo once more."}})
	})
}

// setupsFollow keeps up with the row that has been gone into: undoing is
// worked out as it is, and the end of what's shown having been in view is
// remembered. It runs after every message.
func (m *Model) setupsFollow() {
	if m.settingsPage == nil {
		return
	}
	undo, _ := m.settingsPage.editors["/"+undoSetupKey].(*setupsEditor)
	e := m.setupUp()
	if undo != nil && undo != e && !undo.busy {
		undo.asked = false // it may have changed by the next time
	}
	if e == nil {
		return
	}
	if e.key == undoSetupKey && !e.asked {
		e.look(m)
	}
	if !e.shows() {
		return
	}
	r := m.placeLayout().editor(m)
	n := len(e.lines(m, r.W))
	h := e.listH(m, r.H)
	e.top = max(min(e.top, n-h), 0)
	if r.W != e.readW { // the lines aren't the same ones
		if e.readW > 0 && !e.seen {
			e.top = 0
		}
		e.read, e.readW = 0, r.W
	}
	if e.small = r.W < 20 || r.H < 4; !e.small && e.top <= e.read {
		e.read = max(e.read, e.top+h)
	}
	e.seen = e.seen || e.read >= n
}

// setupUp is the one of the three that has been gone into, or nil.
func (m *Model) setupUp() *setupsEditor {
	if !m.placeShowing() || !m.settingsPage.inside || m.settingsPage.aside {
		return nil
	}
	e, _ := m.editorNow().(*setupsEditor)
	return e
}

// listH is how many lines of what's shown are in view in a room h high: all
// but those of the question and what there is to click.
func (e *setupsEditor) listH(m *Model, h int) int { return max(h-3, 1) }

// lines is everything there is to read, w wide.
func (e *setupsEditor) lines(m *Model, w int) []string {
	t := m.theme
	plain := lipgloss.NewStyle()
	var out []string
	put := func(text, first, rest string, style lipgloss.Style) {
		const dash = "\ue000" // so that a program's options aren't cut in two
		text = ansi.Wrap(strings.ReplaceAll(cleanWhole(text), "-", dash), max(w-ansi.StringWidth(rest), 10), " ")
		for i, l := range strings.Split(strings.ReplaceAll(text, dash, "-"), "\n") {
			in := rest
			if i == 0 {
				in = first
			}
			out = append(out, style.Render(in+l))
		}
	}
	put(e.intro, "", "", plain.Foreground(t.Text))
	for _, p := range e.parts {
		out = append(out, "")
		put(p.Heading, "", "", plain.Foreground(t.Muted))
		for _, r := range p.Rows {
			put(r.String(), "· ", "    ", plain.Foreground(t.Text))
		}
	}
	if e.full {
		for _, r := range e.texts {
			out = append(out, "")
			put(setups.Heading(r.What)+", in full:", "", "", plain.Foreground(t.Muted))
			for _, l := range strings.Split(strings.TrimSpace(r.Now), "\n") {
				put(l, "", "", plain.Foreground(t.Text))
			}
		}
	}
	return out
}

// inFull is what r does with the roles a setup brings, or the agents and roles
// that undoing one puts back.
func (e *setupsEditor) inFull() string {
	what := "roles"
	if e.back != nil {
		what = "files"
	}
	return what + map[bool]string{false: " in full", true: " in short"}[e.full]
}

func (e *setupsEditor) room(m *Model, w, h int) (d themesRoom) {
	t := m.theme
	plain := lipgloss.NewStyle()
	text, muted := plain.Foreground(t.Text), plain.Foreground(t.Muted)
	add := func(s string, hits ...placeHit) { d.lines = append(d.lines, detailLine{s, hits}) }
	wrapped := func(s string, style lipgloss.Style) {
		for _, l := range strings.Split(ansi.Wrap(s, max(w, 1), ""), "\n") {
			add(style.Render(l))
		}
	}
	words := func(all ...themeWord) {
		row, hits := "", []placeHit(nil)
		for _, one := range all {
			label := " " + one.label + " "
			hits = append(hits, placeHit{ansi.StringWidth(row), ansi.StringWidth(label), func(m *Model) tea.Cmd {
				if !e.press(m, one.key, "") {
					m.settingsPage.inside = false
				}
				return nil
			}})
			row += plain.Background(t.Button).Foreground(t.Text).Render(label) + " "
		}
		add(row, hits...)
	}
	if e.shows() {
		lines, shown := e.lines(m, w), e.listH(m, h)
		top := max(min(e.top, len(lines)-shown), 0)
		for _, l := range lines[top:min(top+shown, len(lines))] {
			add(l)
		}
		for len(d.lines) < shown {
			add("")
		}
		more := ""
		if top > 0 {
			more += " ↑ more "
		}
		if top+shown < len(lines) {
			more += " ↓ more "
		}
		line := plain.Foreground(t.Border)
		add(line.Render(strings.Repeat(t.Edge.Top, max(w-ansi.StringWidth(more), 0))) + muted.Render(more))
		if e.busy {
			add(muted.Render("One moment…"))
			return d
		}
		switch {
		case !e.asks():
			words(themeWord{"Back", "esc"})
		case !e.seen:
			words(themeWord{"Read on", "pgdown"}, themeWord{e.no(), "esc"})
		default:
			all := []themeWord{{e.yes(), "y"}, {e.no(), "esc"}}
			if len(e.texts) > 0 {
				all = append(all, themeWord{upperFirst(e.inFull()), "r"})
			}
			words(all...)
		}
		if e.said != "" {
			add(text.Render(ansi.Truncate(e.said, w, "…")))
		}
		return d
	}
	if e.box != nil {
		shown, at := settingsInputView(e.box, max(w-2, 1))
		if e.typing() && m.setupUp() == e {
			d.x, d.y, d.cursor = at+2, 1, true
		}
		label, do := "Save it as", "Save"
		if e.key == loadSetupKey {
			label, do = "The file. Type where it is, paste it, or drag it here.", "Look at it"
		}
		wrapped(label, muted)
		d.y = len(d.lines)
		add(plain.Foreground(t.Focus).Render("› ") + text.Render(shown))
		add("")
		switch {
		case e.busy:
		case e.replace:
			wrapped("That's a setup saved before. Replace it?", text)
			words(themeWord{"Replace it", "y"}, themeWord{"Keep it", "esc"})
		default:
			words(themeWord{do, "enter"})
		}
	}
	if e.key == undoSetupKey && !e.busy && e.said == "" { // it looks by itself once it's gone into
		words(themeWord{"See what it would do", "enter"})
	}
	if e.busy {
		add(muted.Render("One moment…"))
	}
	if e.said != "" {
		style := text
		if e.bad {
			style = plain.Foreground(t.Red)
		}
		wrapped(e.said, style)
	}
	return d
}

func (e *setupsEditor) yes() string {
	if e.back != nil {
		return "Put it back"
	}
	return "Load it"
}

func (e *setupsEditor) no() string {
	if e.back != nil {
		return "Leave it as it is"
	}
	return "Load nothing"
}

func (e *setupsEditor) View(m *Model, w, h int) string {
	var out []string
	for _, l := range e.room(m, w, h).lines {
		out = append(out, l.text)
	}
	return strings.Join(out, "\n")
}

func (e *setupsEditor) Cursor(m *Model) (x, y int, ok bool) {
	r := m.placeLayout().editor(m)
	d := e.room(m, r.W, r.H)
	return d.x, d.y, d.cursor
}

func (e *setupsEditor) hitAt(m *Model, x, y int) (placeHit, bool) {
	r := m.placeLayout().editor(m)
	if lines := e.room(m, r.W, r.H).lines; y >= 0 && y < len(lines) {
		for _, h := range lines[y].hits {
			if x >= h.x && x < h.x+h.w {
				return h, true
			}
		}
	}
	return placeHit{}, false
}

func (e *setupsEditor) Hover(m *Model, x, y int) hoverSpot {
	if h, ok := e.hitAt(m, x, y); ok {
		return rowSpot(h.x, y, h.w)
	}
	return hoverSpot{}
}

func (e *setupsEditor) Mouse(m *Model, b BlockMouse) tea.Cmd {
	if b.Kind != MousePress || b.Button != tea.MouseLeft {
		return nil
	}
	if hit, ok := m.hitAsDrawn(e.hitAt, b.X, b.Y); ok {
		return hit.do(m)
	}
	return nil
}

func (e *setupsEditor) Wheel(m *Model, delta int) { e.top = max(e.top+delta, 0) } // setupsFollow has the end

func (e *setupsEditor) Paste(m *Model, text string) {
	if e.typing() {
		e.said = ""
		e.box.Insert(strings.TrimSpace(strings.Map(func(r rune) rune {
			if r < ' ' || r == 0x7f {
				return -1
			}
			return r
		}, text)))
	}
}

func (e *setupsEditor) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name := k.String()
	if name == m.keymap.Prefix() || m.windowKey(name) && !e.typing() {
		return false, nil
	}
	return e.press(m, name, k.Text), nil
}

// press is a key, or what stands for one. False is an esc with nothing here to
// take it.
func (e *setupsEditor) press(m *Model, k, text string) bool {
	switch {
	case e.busy:
		return k != "esc"
	case e.replace:
		if e.replace = false; k == "y" {
			e.save(m, true)
		}
		return true
	case e.shows():
		return e.readKey(m, k)
	case e.box == nil:
		return k != "esc"
	}
	e.said = ""
	switch e.box.Feed(k, text) {
	case Accepted:
		e.accept(m)
	case Cancelled:
		return false
	}
	return true
}

// readKey is a key with something to read.
func (e *setupsEditor) readKey(m *Model, k string) bool {
	e.said = ""
	page := max(e.listH(m, m.placeLayout().editor(m).H)-1, 1)
	switch k {
	case "y":
		switch {
		case !e.asks(), e.key == undoSetupKey && !e.asked: // it's worked out again first
		case !e.seen && e.small:
			e.say("Make the window bigger to read it.", false)
		case !e.seen:
			e.say("Read to the end of it first.", false)
		case e.back != nil:
			e.undo(m)
		default:
			e.load(m)
		}
		return true
	case "r":
		if e.asks() && len(e.texts) > 0 {
			at := len(e.lines(m, m.placeLayout().editor(m).W))
			if e.full = !e.full; e.full {
				e.top = at // where they start
			}
		}
		return true
	case "pgdown", "space", " ":
		if e.top += page; e.asks() && !e.seen && !e.small {
			e.top = min(e.top, e.read) // back to what was jumped over
		}
		return true
	case "pgup":
		e.top = max(e.top-page, 0)
		return true
	case "esc":
		if e.key == undoSetupKey {
			return false
		}
		e.clear()
		return e.key == loadSetupKey // from what was saved it's back to the list
	}
	move, count, ok := e.nav.Feed(k)
	if !ok {
		return true
	}
	count = max(count, 1)
	switch move {
	case keys.Up:
		e.top = max(e.top-count, 0)
	case keys.Down:
		e.top += count
	case keys.HalfPageUp:
		e.top = max(e.top-page/2, 0)
	case keys.HalfPageDown:
		e.top += page / 2
	case keys.Top:
		e.top = 0
	case keys.Bottom:
		e.top = len(e.lines(m, m.placeLayout().editor(m).W))
	}
	return true
}

func (e *setupsEditor) Hints(m *Model) []Hint {
	esc := func(label string) Hint { return Hint{Key: "esc", Label: label, Press: "esc"} }
	switch {
	case e.busy:
		return nil
	case e.replace:
		return []Hint{{Key: "y", Label: "replace it", Press: "y"}, esc("keep it")}
	case e.asks():
		var out []Hint
		if e.seen {
			out = []Hint{{Key: "y", Label: strings.ToLower(e.yes()), Press: "y"}}
		}
		if !e.seen { // why there's no y yet
			out = append(out, Hint{Key: "⇟", Label: "see the rest first", Press: "pgdown"})
		}
		out = append(out, Hint{Key: m.dropMoves(), Label: "scroll"})
		if len(e.texts) > 0 {
			out = append(out, Hint{Key: "r", Label: e.inFull(), Press: "r"})
		}
		return append(out, esc(strings.ToLower(e.no())))
	case e.shows():
		return []Hint{{Key: m.dropMoves(), Label: "scroll"}, esc("back")}
	case e.key == saveSetupKey:
		return []Hint{{Key: "⏎", Label: "save it", Press: "enter"}, m.escTyping(e.box, esc("back"))}
	case e.key == loadSetupKey:
		return []Hint{{Key: "⏎", Label: "look at it", Press: "enter"}, m.escTyping(e.box, esc("back"))}
	}
	return []Hint{esc("back")}
}
