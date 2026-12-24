package app

// This file is the pop-up of themes: a narrow list at the right of the tab
// area, with the window changing to each theme as you move, so the columns
// and bars show what it looks like. Enter keeps the theme and esc puts back
// the one there was. themeedit.go changes a theme's colours in the same box,
// and themename.go names one.
//
// Every theme is worked out as the list is read, not as it's moved through or
// drawn. A preview is this window's alone: settings.json and the other
// windows change only when a theme is kept.

import (
	"errors"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/clipboard"
	"github.com/AaronMachin/inout/internal/configfile"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// themeRow is a theme in the list.
type themeRow struct {
	theme.Resolved
	err    error         // why it can't be read
	strip  []color.Color // its key colours
	origin string        // for one of the person's, the shipped one it's from
	notes  []string      // what to know about it, in words
}

// themeLine is a line of the list: a heading, or a row.
type themeLine struct {
	heading string
	row     int
}

// themesPop is the pop-up while it's up.
type themesPop struct {
	dropList             // top counts lines, headings too
	all      []themeRow  // in the order they're listed
	lines    []themeLine // and drawn
	base     theme.Theme // what the window has when nothing is previewed
	from     mode        // what to go back to
	said     string      // what the last key did, or why it couldn't
	deleting bool        // y deletes the selected one
	asked    string      // askedDrop when esc needs pressing again
	moves    int         // previews so far
	edit     *themeEdit
	name     *themeName
	side     string // lightKey or darkKey when it's one side of a pair that's chosen
	// waiting is while a file is written, whose answer says what shows next.
	// The keys pressed meanwhile are held for it.
	waiting bool
	held    []heldKey
}

// heldKey is a key, or with no k a paste.
type heldKey struct{ k, text string }

const (
	// themesInner is the width the rows are drawn to. themesLeast and
	// themesLeastH are the least room the colours and their dials fit in.
	themesInner  = 42
	themesLeast  = 40
	themesLeastH = 16
	// themesNotes is the lines under the list: the sample and what there is
	// to know.
	themesNotes = 5
	// themesSettle is how long a preview stays before what's slow to draw
	// again, a side view's text, is.
	themesSettle = 120 * time.Millisecond
)

// keyLabels says what each key colour is for, and what it's used on.
var keyLabels = map[string][2]string{
	"background": {"Background", "Behind everything. Panels, rows and buttons are worked out from it."},
	"text":       {"Words", "Ordinary words. Quieter ones are worked out from it."},
	"accent":     {"What's active", "The frame your keys go to, what's open, and the keys to press."},
	"needsYou":   {"Needs you", "A session waiting for you. Nothing else uses this."},
	"working":    {"Working", "A session that's working."},
	"done":       {"Done", "A session that has finished."},
	"error":      {"Gone wrong", "Something that failed or is stuck."},
}

// themeMsgs: a preview has stayed a while, and the clipboard was read.
type (
	themeSettledMsg struct{ moves int }
	themePastedMsg  struct {
		text   string
		err    error
		pop    *themesPop // where it was asked for
		edit   *themeEdit
		colour int // the one selected in edit
	}
)

// openThemes shows the pop-up on the theme in use. Opened from the settings
// page, it goes back there.
func (m *Model) openThemes() {
	p := &themesPop{dropList: newDropList(m.set.Vim), base: m.theme, from: modeTab}
	if _, _, ok := m.themesSize(); !ok {
		m.notice = "The window is too small to show the themes"
		return
	}
	m.themes = p
	m.themesRead(m.look.id)
	m.mode, m.popupShown = modeThemes, false
	m.later(fileWork{}) // a file may have changed since they were read
}

// themesDo has do write a theme's file, and then calls done, once the window
// has the files again and with the list read. The keys pressed meanwhile come
// after it. When it fails the pop-up is as it was, and says why after failed.
func (m *Model) themesDo(failed string, do func() error, done func() tea.Cmd) {
	p := m.themes
	p.waiting = true
	m.savesDue++ // it may set the theme
	m.later(fileWork{do: do, then: func(m *Model, err error) tea.Cmd {
		defer m.savedOne()
		keys := p.held
		p.waiting, p.held = false, nil
		switch {
		case err != nil && m.themes != p:
			m.notice = failed + sentence(err.Error())
			return nil
		case err != nil:
			p.said = failed + sentence(err.Error()) // and no key pressed as if it had worked
			return nil
		case m.themes != p:
			return nil
		}
		cmds := []tea.Cmd{done()}
		for _, key := range keys {
			if m.themes != p {
				break
			}
			if key.k == "" {
				cmds = append(cmds, m.themesPaste(key.text))
				continue
			}
			cmds = append(cmds, m.themesKey(key.k, key.text))
		}
		return tea.Batch(cmds...)
	}})
}

// themesRead works every theme out from the copy of its file, and selects the one with id.
func (m *Model) themesRead(id string) {
	p := m.themes
	p.all, p.lines = nil, nil
	var groups [3][]themeRow
	names := [3]string{"YOURS", "DARK", "LIGHT"}
	for _, e := range m.files.themes.List() {
		r, err := theme.LoadFrom(m.files.themes, e.ID)
		row := themeRow{Resolved: r, err: err}
		if row.ID, row.Name, row.Own = e.ID, theme.CleanName(e.Name), e.Own; row.Name == "" {
			row.Name = e.ID
		}
		if err == nil {
			row.strip = keyStrip(r.Theme)
		}
		if e.Own {
			row.origin = theme.Origin(m.files.themes, e.ID)
		}
		row.notes = m.themeNotes(row)
		at := 1
		if e.Own {
			at = 0
		} else if theme.IsLight(r.Theme) {
			at = 2
		}
		groups[at] = append(groups[at], row)
	}
	for i, g := range groups {
		if len(g) == 0 {
			continue
		}
		slices.SortStableFunc(g, func(a, b themeRow) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		p.lines = append(p.lines, themeLine{heading: names[i], row: -1})
		for _, r := range g {
			p.lines = append(p.lines, themeLine{row: len(p.all)})
			p.all = append(p.all, r)
		}
	}
	if i := slices.IndexFunc(p.all, func(r themeRow) bool { return r.ID == id }); i >= 0 {
		p.sel = i
	}
	m.themesClamp()
}

// keyStrip is t's key colours, in order.
func keyStrip(t theme.Theme) []color.Color {
	drawn := theme.Keys(t)
	var out []color.Color
	for _, k := range theme.KeyNames() {
		out = append(out, lipgloss.Color(drawn[k]))
	}
	return out
}

// themeNotes is what to know about a theme, most needed first.
func (m *Model) themeNotes(r themeRow) []string {
	if r.err != nil {
		return []string{sentence(r.err.Error())}
	}
	var out []string
	if s := alikeNote(r.Theme); s != "" {
		out = append(out, s+" c to change one.")
	}
	for _, w := range r.Warnings {
		// Two alike are said above, and a colour moved so it can be read is
		// said beside it when it's changed.
		if !strings.HasPrefix(w.Key, "colours.") {
			out = append(out, sentence(w.Error()))
		}
	}
	switch {
	case r.Own:
		if from := theme.CleanName(themeNamed(m.files.themes, r.origin)); r.origin != r.ID {
			out = append(out, "Yours, made from "+from+".")
		} else {
			out = append(out, "Yours, in place of InOut's own.")
		}
	case r.ID == "dark":
		out = append(out, "Comes with InOut. It keeps your terminal's own background.")
	default:
		out = append(out, "Comes with InOut.")
	}
	return out
}

func themeNamed(files configfile.Folder, id string) string {
	r, err := theme.LoadFrom(files, id)
	if err != nil {
		return id
	}
	return r.Name
}

// alikeNote names the first two key colours of t that are hard to tell apart.
func alikeNote(t theme.Theme) string {
	alike := theme.Alike(t)
	for _, k := range theme.KeyNames() {
		if with := alike[k]; len(with) > 0 {
			return keyLabels[k][0] + " and " + keyLabels[with[0]][0] + " look alike."
		}
	}
	return ""
}

// sentence is what an error says, as one. A file's name keeps its small letter.
func sentence(s string) string {
	s = strings.TrimSuffix(cleanWhole(s), ".")
	if first, _, _ := strings.Cut(s, " "); s == "" || strings.Contains(first, ".") {
		return s + "."
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// wear makes t the window's colours.
func (m *Model) wear(t theme.Theme) {
	if t != m.theme {
		m.theme = t
		m.dropDrawn()
	}
}

// previewTheme shows t in this window until something else is. What's kept
// drawn in the old colours goes once t has stayed a moment, as drawing a side
// view's text again for every theme passed would hold up the keys.
func (m *Model) previewTheme(t theme.Theme) tea.Cmd {
	if t == m.theme {
		return nil
	}
	m.theme = t
	m.themes.moves++
	moves := m.themes.moves
	return tea.Tick(themesSettle, func(time.Time) tea.Msg { return themeSettledMsg{moves} })
}

func (m *Model) themeSettled(msg themeSettledMsg) {
	if p := m.themes; p != nil && p.moves == msg.moves {
		m.dropDrawn()
	}
}

// themeShown is the theme the pop-up has the window in.
func (p *themesPop) themeShown() theme.Theme {
	switch {
	case p.name != nil && p.name.shows != nil:
		return *p.name.shows
	case p.edit != nil:
		return p.edit.now.Theme
	case p.sel < len(p.all) && p.all[p.sel].err == nil:
		return p.all[p.sel].Theme
	}
	return p.base
}

// themeShown is the theme the window is in: the one in use when it's too small
// for the pop-up, as a preview with nothing to say so would look kept.
func (m *Model) themeShown() theme.Theme {
	if _, _, ok := m.themesSize(); !ok {
		return m.themes.base
	}
	return m.themes.themeShown()
}

// themesResized follows the window's size.
func (m *Model) themesResized() {
	m.themesClamp()
	m.wear(m.themeShown())
}

// themesTook follows the settings being taken while the pop-up is up, here or
// in another window: they may name another theme, or one that has changed.
func (m *Model) themesTook() {
	p := m.themes
	if p.asked != "" {
		p.said = "" // the question
	}
	p.base, p.deleting, p.asked = m.theme, false, ""
	id := ""
	if p.sel < len(p.all) {
		id = p.all[p.sel].ID
	}
	m.themesRead(id)
	m.wear(m.themeShown())
}

// closeThemes takes the pop-up down and puts back the theme in use.
func (m *Model) closeThemes() {
	p := m.themes
	if p == nil {
		return
	}
	m.themes = nil
	m.theme = p.base
	if p.moves > 0 {
		m.dropDrawn()
	}
	if m.mode == modeThemes {
		if m.mode = p.from; m.placeShowing() {
			m.settingsRead()
		}
	}
}

// themesKey is a key while the pop-up is up.
func (m *Model) themesKey(k, text string) tea.Cmd {
	p := m.themes
	if p.waiting {
		p.held = append(p.held, heldKey{k, text})
		return nil
	}
	p.said = ""
	asked := p.asked
	p.asked = ""
	if _, _, ok := m.themesSize(); !ok { // nothing shows what a key would do
		if k == "esc" {
			if p.unsaved() && asked != askedDrop {
				p.asked = askedDrop
				return nil
			}
			m.closeThemes()
		}
		return nil
	}
	switch {
	case p.name != nil:
		return m.themeNameKey(k, text)
	case p.edit != nil:
		return m.themeEditKey(k, text)
	case p.deleting:
		if p.deleting = false; k == "y" {
			return m.themeDelete()
		}
		return nil
	}
	if !p.prefixed && !p.nav.Pending() {
		switch k {
		case "c":
			return m.themeChange()
		case "y":
			m.themeCopy()
			return nil
		case "p", "ctrl+v", "super+v":
			return m.themeReadClipboard()
		case "a":
			return m.themeForSide()
		case "r":
			m.themeRename()
			return nil
		case "x":
			m.themeAskDelete()
			return nil
		}
	}
	var cmd tea.Cmd
	p.shown = func() int { _, shown, _ := m.themesSize(); return shown }
	m.dropKey(&p.dropList, k, len(p.all), keys.Themes, func(int) { cmd = m.themeKeep() }, m.closeThemes)
	if m.themes != p {
		return cmd
	}
	m.themesClamp()
	return tea.Batch(cmd, m.previewTheme(m.themeShown()))
}

// askedDrop is asked when what's unsaved goes with another esc, in a window
// too small to show it. No theme has an id like it.
const askedDrop = "drop changes"

// unsaved reports whether closing would lose something the person made.
func (p *themesPop) unsaved() bool {
	return p.name != nil || p.edit != nil && p.edit.draft.Changed("")
}

// themesClamp keeps the selection on a theme, and its line in view with the
// heading over it when that's the first.
func (m *Model) themesClamp() {
	p := m.themes
	p.sel = max(min(p.sel, len(p.all)-1), 0)
	_, shown, _ := m.themesSize()
	at := slices.IndexFunc(p.lines, func(l themeLine) bool { return l.row == p.sel })
	first := at
	if at > 0 && p.lines[at-1].row < 0 && shown > 1 {
		first--
	}
	p.top = max(min(p.top, first), at-shown+1)
	p.top = max(min(p.top, len(p.lines)-shown), 0)
}

// themeKeep is enter: the selected theme is the window's, whatever the
// computer's light and dark, and settings.json says so. Opened for one side of
// a pair, it's that side's.
func (m *Model) themeKeep() tea.Cmd {
	p := m.themes
	r := p.all[p.sel]
	if r.err != nil {
		p.said = r.Name + " can't be used until its file is put right."
		return nil
	}
	c := settings.NamedTheme(r.ID)
	if now := m.set.Theme; now.Pair() && p.side != "" {
		if c = now; p.side == lightKey {
			c.Light = r.ID
		} else {
			c.Dark = r.ID
		}
	}
	if m.useTheme(c) {
		m.closeThemes()
	}
	return nil
}

// useTheme takes c, and has it written to settings.json. When it can't, the bottom
// bar says why and it reports false.
func (m *Model) useTheme(c settings.ThemeChoice) bool {
	s := m.set
	s.Theme = c
	m.toggle("theme", c, s)
	return m.set.Theme == c && m.look.id == c.For(m.light)
}

// themeForSide uses the selected theme for when the computer is light, if
// it's a light one, or else dark. From one theme that makes a pair, with the last
// theme of the other kind that showed.
func (m *Model) themeForSide() tea.Cmd {
	p := m.themes
	r := p.all[p.sel]
	if r.err != nil {
		return nil
	}
	c, err := m.themePair(r.ID, theme.IsLight(r.Theme))
	if err != nil {
		p.said = err.Error()
		return nil
	}
	when, other := "dark", "light"
	if theme.IsLight(r.Theme) {
		when, other = "light", "dark"
	}
	if m.useTheme(c) {
		p.said = r.Name + " is for when your computer is " + when + ", and " + themeNamed(m.files.themes, c.For(when == "dark")) + " for when it's " + other + "."
	}
	return nil
}

// themeCopy puts the selected theme on the clipboard as text.
func (m *Model) themeCopy() {
	p := m.themes
	r := p.all[p.sel]
	say := func(err error) {
		switch {
		case err != nil && m.themes != p: // closed since, so in the strip
			m.notice = "Couldn't copy the theme: " + err.Error()
			return
		case err != nil:
			p.said = "Couldn't copy it: " + sentence(err.Error())
			p.deleting, p.asked = false, "" // a question it takes the place of
			return
		case p.said != "" || p.asked != "" || p.deleting || p.name != nil || p.edit != nil:
			return // it has something else to say by now
		}
		p.said = "Copied " + r.Name + " as text. Send it to someone, and they paste it here."
	}
	p.said = ""
	text, err := theme.Share(m.files.themes, r.ID)
	if err != nil {
		say(err)
		return
	}
	m.copyText(string(text), say)
}

// themeReadClipboard is p: the theme on the clipboard.
func (m *Model) themeReadClipboard() tea.Cmd {
	read, p := m.readClipboard, m.themes
	edit, colour := p.edit, 0
	if edit != nil {
		colour = edit.sel
	}
	return m.afterCopies(func() tea.Msg {
		text, err := read()
		return themePastedMsg{text, err, p, edit, colour}
	})
}

func (m *Model) themeClipboard(msg themePastedMsg) tea.Cmd {
	// What was read is for the place it was asked for in.
	p := m.themes
	if p == nil || m.mode != modeThemes || p != msg.pop || p.edit != msg.edit || p.name != nil ||
		p.waiting && p.edit != nil || // being saved without it
		p.edit != nil && (p.edit.input != nil || p.edit.sel != msg.colour) {
		return nil
	}
	if msg.err != nil {
		m.themes.said = "Couldn't read the clipboard. Paste with your terminal's own key instead."
		if !errors.Is(msg.err, clipboard.ErrNoTool) {
			m.themes.said = "Couldn't read the clipboard: " + sentence(msg.err.Error())
		}
		return nil
	}
	return m.themesPaste(msg.text)
}

// themesPaste is text pasted while the pop-up is up: into its text box, as
// the colour being changed, or a theme someone sent, which shows with its
// name to accept.
func (m *Model) themesPaste(text string) tea.Cmd {
	p := m.themes
	if _, _, ok := m.themesSize(); !ok {
		return nil
	}
	if p.waiting {
		p.held = append(p.held, heldKey{text: text})
		return nil
	}
	p.said, p.deleting, p.asked = "", false, ""
	if p.name != nil || p.edit != nil {
		text = pastedLine(text)
	}
	switch {
	case p.name != nil:
		p.name.input.Insert(text)
		return nil
	case p.edit != nil && p.edit.input != nil:
		p.edit.input.Insert(text)
		return nil
	case p.edit != nil:
		return m.themeTyped(text)
	}
	got, err := theme.ReadShared(m.files.themes, text)
	if err != nil {
		p.said = "Can't use what you pasted. " + sentence(err.Error())
		return nil
	}
	note := ""
	if got.Asked != "" && got.Asked != got.Name {
		note = "There's already a theme called " + got.Asked + ". "
	}
	return m.nameTheme(&themeName{
		title: "A theme someone sent", note: note + alikeNote(got.Theme), shows: &got.Theme,
		save: got.Save, use: true,
	}, got.Name)
}

// pastedLine is pasted text for a box of one line: a name's length at most, with
// nothing in it that a terminal acts on.
func pastedLine(text string) string {
	const most = 200 // bytes, well over any name or colour
	if len(text) > most {
		text = strings.ToValidUTF8(text[:most], "")
	}
	line := theme.CleanName(text)
	if strings.HasPrefix(text, " ") { // it goes in beside what's typed
		line = " " + line
	}
	if strings.HasSuffix(text, " ") {
		line += " "
	}
	return line
}

// themeAskDelete is x: whether the selected theme goes is y's to say.
func (m *Model) themeAskDelete() {
	p := m.themes
	r := p.all[p.sel]
	if !r.Own {
		p.said = r.Name + " comes with InOut, so it can't be deleted."
		return
	}
	if by := theme.Users(m.files.themes, r.ID); len(by) > 0 {
		p.said = by[0] + " is made from " + r.Name + ", so it needs it. Delete " + by[0] + " first."
		return
	}
	p.deleting = true
}

// themeDelete deletes the selected theme's file. When it's in use, what it
// was made from takes its place.
func (m *Model) themeDelete() tea.Cmd {
	p := m.themes
	r := p.all[p.sel]
	then := r.origin
	if then == "dark" && r.err == nil && theme.IsLight(r.Theme) {
		then = "light"
	}
	c, used := m.set.Theme, false
	for _, side := range []*string{&c.Name, &c.Light, &c.Dark} {
		if *side == r.ID {
			*side, used = then, true
		}
	}
	disk, file, log := m.files.themes.Now(), m.settingsFile, m.settingsLog
	var notSet error
	m.themesDo("Couldn't delete it: ", func() error {
		if by := theme.Users(disk, r.ID); len(by) > 0 { // since it was asked
			return errors.New(by[0] + " is made from it")
		}
		if err := disk.Remove(r.ID); err != nil {
			return err
		}
		if used {
			notSet = makeSetting(file, log, "theme", c, nil)
		}
		return nil
	}, func() tea.Cmd {
		if used {
			m.settingSaved(notSet)
		}
		p.said = "Deleted " + r.Name + "."
		m.themesRead(then)
		return m.previewTheme(m.themeShown())
	})
	return nil
}

// themesHints are the bottom bar's buttons while the pop-up is up.
func (m *Model) themesHints() []Hint {
	p := m.themes
	if _, _, ok := m.themesSize(); !ok {
		label := "close Themes: the window is too small for it"
		if p.asked == askedDrop {
			label = "again drops what you haven't saved. Make the window bigger to keep it"
		}
		return []Hint{{Key: "esc", Label: label, Press: "esc"}}
	}
	switch {
	case p.name != nil:
		return fieldHints("save")
	case p.edit != nil:
		return m.themeEditHints()
	case p.deleting:
		return []Hint{{Key: "y", Label: "delete it", Press: "y"}, {Key: "esc", Label: "keep it", Press: "esc"}}
	}
	r := p.all[p.sel]
	out := []Hint{{Key: m.dropMoves(), Label: "move"}}
	if r.err == nil {
		when := "use in dark mode"
		if theme.IsLight(r.Theme) {
			when = "use in light mode"
		}
		change, copies, paste := "change colours", "copy as text", "paste one"
		if m.w < 100 {
			change, copies, paste = "colours", "copy", "paste"
		}
		out = append([]Hint{{Key: "⏎", Label: "use", Press: "enter"}}, append(out, Hint{Key: "c", Label: change, Press: "c"},
			Hint{Key: "y", Label: copies, Press: "y"}, Hint{Key: "p", Label: paste, Press: "p"}, Hint{Key: "a", Label: when, Press: "a"})...)
	}
	if r.Own {
		if r.err == nil {
			out = append(out, Hint{Key: "r", Label: "rename", Press: "r"})
		}
		out = append(out, Hint{Key: "x", Label: "delete", Press: "x"})
	}
	esc := "close"
	if r.ID != m.look.id { // it's only being looked at
		esc = "go back"
		for _, u := range p.all {
			if u.ID == m.look.id && ansi.StringWidth(u.Name) <= 16 {
				esc = "keep " + u.Name
			}
		}
	}
	return append(out, Hint{Key: "esc", Label: esc, Press: "esc"})
}

// themesSize is the width the rows are drawn to, how many lines of the list
// show, and false when the tab area has no room.
func (m *Model) themesSize() (inner, shown int, ok bool) {
	tabW, tabH := m.tabArea()
	inner = min(themesInner, tabW-4)
	if inner < themesLeast || tabH < themesLeastH {
		return 0, 1, false
	}
	n := tabH
	if p := m.themes; p != nil {
		n = len(p.lines)
	}
	return inner, max(min(n, tabH-3-themesNotes), 1), true
}

// themesBox draws the pop-up, and says where its top left goes: the top
// right of the tab area, so what a theme changes stays in view beside it.
func (m *Model) themesBox() (box string, x, y int) {
	p := m.themes
	inner, shown, ok := m.themesSize()
	if p == nil || !ok {
		return "", 0, 0
	}
	title, rows, notes := " Themes ", []string(nil), ""
	more := "" // the themes out of view
	switch {
	case p.name != nil:
		title, rows, notes = m.themeNameRows(inner)
	case p.edit != nil:
		title, rows, notes = m.themeEditRows(inner)
	default:
		rows, notes = m.themesRows(inner, shown), m.themesNote()
		more = moreThemes("↑", p.lines[:p.top]) + moreThemes("↓", p.lines[min(p.top+shown, len(p.lines)):])
	}
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	rules := []int{len(rows)}
	rows = append(rows, "", m.themeSample(base))
	_, tabH := m.tabArea()
	for _, l := range noteLines(notes, inner, max(min(themesNotes-1, tabH-2-len(rows)), 1)) {
		rows = append(rows, base.Foreground(t.Text).Render(l))
	}
	if p.edit != nil && p.name == nil {
		rules = append(rules, len(theme.KeyNames()))
	}
	box = m.raisedBox(ansi.Truncate(title, inner, "…"), "", rows)
	lines := strings.Split(box, "\n")
	w := lipgloss.Width(box)
	for i, at := range rules {
		say := ""
		if i == 0 {
			say = more
		}
		edge := base.Foreground(t.Focus)
		lines[1+at] = edge.Render(t.Edge.Left+strings.Repeat(t.Edge.Top, w-3-ansi.StringWidth(say))) +
			base.Foreground(t.Muted).Render(say) + edge.Render(t.Edge.Top+t.Edge.Right)
	}
	tabW, _ := m.tabArea()
	ox, oy := m.tabOrigin()
	return strings.Join(lines, "\n"), ox + max(tabW-w, 0), oy
}

// moreThemes says how many themes the lines out of view hold, or nothing.
func moreThemes(way string, lines []themeLine) string {
	n := 0
	for _, l := range lines {
		if l.row >= 0 {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return " " + way + " " + strconv.Itoa(n) + " more "
}

// noteLines is text on n lines of w cells, the last cut when there's more.
func noteLines(text string, w, n int) []string {
	lines := strings.Split(ansi.Wordwrap(text, w, ""), "\n")
	if len(lines) > n {
		lines = append(lines[:n-1], strings.Join(lines[n-1:], " "))
	}
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], w, "…")
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	return lines
}

// themeSample is the states as sessions show them. A narrow window has no
// column to see them in.
func (m *Model) themeSample(bg lipgloss.Style) string {
	t := m.theme
	return bg.Foreground(t.NeedsYou).Render("● needs you") + bg.Foreground(t.Working).Render("  ◌ working") +
		bg.Foreground(t.Done).Render("  ✓ done") + bg.Foreground(t.Red).Render("  ✗ wrong")
}

// themesNote is what's said under the list.
func (m *Model) themesNote() string {
	p := m.themes
	r := p.all[p.sel]
	if p.deleting {
		return "Delete " + r.Name + "? Its file goes for good. y to delete it, esc to keep it."
	}
	if p.said != "" {
		return p.said
	}
	notes := slices.Clone(r.notes)
	if c := m.set.Theme; c.Pair() && r.err == nil {
		switch r.ID {
		case c.Dark:
			notes = append(notes, "For when your computer is dark.")
		case c.Light:
			notes = append(notes, "For when your computer is light.")
		}
	}
	return strings.Join(notes, " ")
}

// themesRows are the lines of the list that show.
func (m *Model) themesRows(inner, shown int) []string {
	p, t := m.themes, m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	nameW := inner - 2*len(theme.KeyNames()) - 1
	var out []string
	for _, l := range p.lines[p.top:min(p.top+shown, len(p.lines))] {
		if l.row < 0 {
			out = append(out, base.Foreground(t.Muted).Render(l.heading))
			continue
		}
		r, bg := p.all[l.row], base
		if l.row == p.sel {
			bg = lipgloss.NewStyle().Background(t.Selected)
		}
		mark := "  "
		if c := m.set.Theme; r.ID == m.look.id || c.Pair() && r.ID == c.Light {
			mark = "✓ "
		}
		words := bg.Foreground(t.Text)
		if r.err != nil {
			words = bg.Foreground(t.Muted)
		}
		name := ansi.Truncate(mark+r.Name, nameW, "…")
		row := words.Render(name + strings.Repeat(" ", nameW+1-ansi.StringWidth(name)))
		if r.err != nil {
			row += bg.Foreground(t.Red).Render("can't be read")
		}
		for _, c := range r.strip {
			row += bg.Foreground(c).Render("██")
		}
		out = append(out, fitStyled(row, inner, bg))
	}
	return out
}

// themesAt is where in the pop-up x, y is: the column and row inside its
// frame, or in false when it's outside the box, frame and all.
func (m *Model) themesAt(x, y int) (col, row int, in bool) {
	box, bx, by := m.themesBox()
	if box == "" || !within(Rect{X: bx, Y: by, W: lipgloss.Width(box), H: lipgloss.Height(box)}, x, y) {
		return 0, 0, false
	}
	return x - bx - 2, y - by - 1, true
}

// themesClick is a click while the pop-up is up: a theme shows, and clicked
// again is kept. Outside the box is esc.
func (m *Model) themesClick(x, y int) tea.Cmd {
	p := m.themes
	if _, _, ok := m.themesSize(); !ok {
		return nil // there's no box for it to be in or out of
	}
	if p.waiting {
		return nil
	}
	p.said, p.asked = "", ""
	col, row, in := m.themesAt(x, y)
	switch {
	case p.name != nil:
		if !in {
			m.themeUnname()
			return m.previewTheme(m.themeShown())
		}
		return nil
	case p.edit != nil:
		if !in {
			return m.themeUnedit()
		}
		return m.themeEditClick(col, row)
	case !in:
		m.closeThemes()
		return nil
	case p.deleting:
		p.deleting = false
		return nil
	}
	i := m.themeRowAt(row)
	if i < 0 {
		return nil
	}
	if i == p.sel {
		return m.themeKeep()
	}
	p.sel = i
	m.themesClamp()
	return m.previewTheme(m.themeShown())
}

// themeRowAt is which theme is on a row of the box, or -1.
func (m *Model) themeRowAt(row int) int {
	p := m.themes
	_, shown, _ := m.themesSize()
	if row < 0 || row >= shown || p.top+row >= len(p.lines) {
		return -1
	}
	return p.lines[p.top+row].row
}

// themesWheel moves through the list.
func (m *Model) themesWheel(up bool) tea.Cmd {
	p := m.themes
	if _, _, ok := m.themesSize(); !ok || p.name != nil || p.edit != nil || p.deleting || p.waiting {
		return nil
	}
	if p.sel++; up {
		p.sel -= 2
	}
	p.said, p.asked = "", ""
	m.themesClamp()
	return m.previewTheme(m.themeShown())
}

// themesHover is what a click at x, y would act on. The colours beside a name
// aren't lit, as that would change them.
func (m *Model) themesHover(x, y int) hoverSpot {
	p := m.themes
	col, row, in := m.themesAt(x, y)
	if !in || p.name != nil {
		return hoverSpot{}
	}
	inner, _, _ := m.themesSize()
	if col < 0 || col >= inner {
		return hoverSpot{}
	}
	if p.edit != nil {
		if w := m.themeEditSpot(row); w > 0 {
			return rowSpot(x-col, y, w)
		}
		return hoverSpot{}
	}
	if m.themeRowAt(row) < 0 {
		return hoverSpot{}
	}
	return rowSpot(x-col, y, inner-2*len(theme.KeyNames())-1)
}

// themesField is the text box that has the keys, or nil.
func (m *Model) themesField() *Input {
	switch p := m.themes; {
	case p == nil:
	case p.name != nil:
		return p.name.input
	case p.edit != nil:
		return p.edit.input
	}
	return nil
}

// themesCursor is where the terminal's cursor goes: in the text box, if one
// is up.
func (m *Model) themesCursor() *tea.Cursor {
	in := m.themesField()
	box, bx, by := m.themesBox()
	if in == nil || box == "" {
		return nil
	}
	inner, _, _ := m.themesSize()
	if p := m.themes; p.name != nil {
		_, cur := settingsInputView(in, inner)
		return tea.NewCursor(bx+2+cur, by+2)
	}
	_, cur := settingsInputView(in, hexW)
	return tea.NewCursor(bx+2+keyLabelW+3+cur, by+1+m.themes.edit.sel)
}
