package app

// This file is the list of themes in the settings place, in the room of the
// theme's row. The window changes to each theme as you move, and enter keeps
// it. Leaving any other way puts back the one there was. themeedit.go changes a
// theme's colours in the same room, themename.go names one, and
// themesplace.go is how it's part of the place.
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
	"github.com/AaronMachin/inout/internal/unseen"
)

// themeRow is a theme in the list.
type themeRow struct {
	theme.Resolved
	err    error         // why it can't be read
	strip  []color.Color // its key colours
	called string        // its name as the file has it, for changing
	origin string        // for one of the person's, the shipped one it's from
	notes  []string      // what to know about it, in words
}

// mode is which of the computer's modes r is like.
func (r themeRow) mode() string {
	if theme.IsLight(r.Theme) {
		return "light"
	}
	return "dark"
}

// themeLine is a line of the list: a heading, or a row.
type themeLine struct {
	heading string
	row     int
}

// themesPop is the list while its row has been gone into.
type themesPop struct {
	dropList             // top counts lines, headings too
	all      []themeRow  // in the order they're listed
	lines    []themeLine // and drawn
	base     theme.Theme // what the window has when nothing is previewed
	key      string      // the row it's for: theme, or a side of a pair
	away     bool        // the settings were closed over something unsaved, so nothing is previewed
	said     string      // what the last key did, or why it couldn't
	deleting bool        // y deletes the selected one
	moves    int         // previews so far
	tried    bool        // it has been moved in, so a click on the selected one keeps it
	edit     *themeEdit
	name     *themeName
	// wore is whether a preview has shown, so there may be things drawn in it.
	wore bool
	// fits is whether there's room to show what the keys do.
	fits bool
	// waiting is while a file is written, whose answer says what shows next.
	// The keys pressed meanwhile are held for it.
	waiting bool
	held    []heldKey
}

// heldKey is a key, or with no k a paste.
type heldKey struct{ k, text string }

const (
	// themesLeast and themesLeastH are the least room the colours and their
	// dials fit in.
	themesLeast  = 36
	themesLeastH = 13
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

// themesDo has do write a theme's file, and then calls done, once the window
// has the files again and with the list read. The keys pressed meanwhile come
// after it. When it fails the list is as it was, and says why after failed.
func (m *Model) themesDo(failed string, do func() error, done func()) {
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
		done()
		var cmds []tea.Cmd
		for _, key := range keys {
			if key.k == "" {
				m.themesPaste(key.text)
				continue
			}
			cmd, back := m.themesKey(key.k, key.text)
			if cmds = append(cmds, cmd); back {
				m.settingsPage.inside = false
				break
			}
		}
		return tea.Batch(cmds...)
	}})
}

// themesList is every theme there is, worked out, and the lines they're listed
// in. It's kept until their files change.
type themesList struct {
	of    configfile.Folder
	read  bool
	all   []themeRow
	lines []themeLine
}

func (m *Model) themesListed() *themesList {
	l := &m.themesKept
	if l.read && l.of.Same(m.files.themes) {
		return l
	}
	*l = themesList{of: m.files.themes, read: true}
	var groups [3][]themeRow
	names := [3]string{"YOURS", "DARK", "LIGHT"}
	for _, e := range m.files.themes.List() {
		r, err := theme.LoadFrom(m.files.themes, e.ID)
		row := themeRow{Resolved: r, err: err}
		if row.ID, row.Name, row.Own = e.ID, theme.CleanName(e.Name), e.Own; row.Name == "" {
			row.Name = e.ID
		}
		row.called = theme.KeptName(e.Name)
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
		l.lines = append(l.lines, themeLine{heading: names[i], row: -1})
		for _, r := range g {
			l.lines = append(l.lines, themeLine{row: len(l.all)})
			l.all = append(l.all, r)
		}
	}
	return l
}

// themesRead has the list as the files are now, and selects the theme with id.
func (m *Model) themesRead(id string) {
	p, l := m.themes, m.themesListed()
	p.all, p.lines = l.all, l.lines
	if i := themeAt(l.all, id); i >= 0 {
		p.sel = i
	}
	m.themesClamp()
}

func themeAt(all []themeRow, id string) int {
	return slices.IndexFunc(all, func(r themeRow) bool { return r.ID == id })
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

func (m *Model) themeSettled(msg themeSettledMsg) {
	if p := m.themes; p != nil && p.moves == msg.moves {
		m.dropDrawn()
	}
}

// themeShown is the theme the list has the window in.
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

// themesTook follows the settings being taken while the list is up, here or
// in another window: they may name another theme, or one that has changed.
func (m *Model) themesTook() {
	p := m.themes
	p.base, p.deleting = m.theme, false
	id := ""
	if p.sel < len(p.all) {
		id = p.all[p.sel].ID
	}
	m.themesRead(id)
}

// themesKey is a key while the list is up. back is that it was esc with
// nothing here to take it.
func (m *Model) themesKey(k, text string) (cmd tea.Cmd, back bool) {
	p := m.themes
	if p.waiting {
		p.held = append(p.held, heldKey{k, text})
		return nil, false
	}
	p.said = ""
	if !p.fits { // nothing shows what a key would do
		return nil, k == "esc"
	}
	switch {
	case p.name != nil:
		return m.themeNameKey(k, text), false
	case p.edit != nil:
		return m.themeEditKey(k, text), false
	case p.deleting:
		if p.deleting = false; k == "y" {
			m.themeDelete()
		}
		return nil, false
	}
	if !p.nav.Pending() {
		switch k {
		case "c":
			m.themeChange()
			return nil, false
		case "y":
			m.themeCopy()
			return nil, false
		case "p", "ctrl+v", "super+v":
			return m.themeReadClipboard(), false
		case "a":
			m.themeForSide()
			return nil, false
		case "r":
			m.themeRename()
			return nil, false
		case "x":
			m.themeAskDelete()
			return nil, false
		case "space", " ":
			m.settingsPage.aside = !m.settingsPage.aside
			return nil, false
		case "esc":
			if m.settingsPage.aside {
				m.settingsPage.aside = false
				return nil, false
			}
		}
	}
	p.shown = func() int { return m.themesShown }
	m.dropKey(&p.dropList, k, len(p.all), keys.Themes, func(int) { m.themeKeep() }, func() { back = true })
	m.themesClamp()
	return nil, back
}

// unsaved reports whether closing would lose something the person made.
func (p *themesPop) unsaved() bool {
	return p.name != nil || p.edit != nil && p.edit.draft.Changed("")
}

// themesClamp keeps the selection on a theme, and its line in view with the
// heading over it when that's the first.
func (m *Model) themesClamp() {
	p := m.themes
	p.sel = max(min(p.sel, len(p.all)-1), 0)
	p.top = themesTop(p, max(m.themesShown, 1))
}

// themeKeep is enter: the selected theme is the window's, and settings.json
// says so. For one side of a pair it's that side's.
func (m *Model) themeKeep() {
	p := m.themes
	r := p.all[p.sel]
	if r.err != nil {
		p.said = r.Name + " can't be used until its file is put right."
		return
	}
	if m.settingsSave(m.rowNow(), settings.NamedTheme(r.ID)); m.settingsPage.said == "" && m.themeInUse(r.ID) {
		p.said = r.Name + " is what InOut uses now."
		if p.key != "theme" {
			p.said = r.Name + " is for when your computer is " + p.when() + "."
		}
	}
}

// when is the computer's mode the list is for, "" for both.
func (p *themesPop) when() string {
	return map[string]string{lightKey: "light", darkKey: "dark"}[p.key]
}

// themeInUse reports whether the row the list is for has the theme with id.
func (m *Model) themeInUse(id string) bool {
	return m.themeOf(m.themes.key) == id
}

// useTheme takes c, and has it written to settings.json. When it can't, that's
// said and it reports false.
func (m *Model) useTheme(c settings.ThemeChoice) bool {
	p, r := m.settingsPage, m.rowNow()
	from, had := m.placeValue(r), m.files.settings.Taken("theme")
	if err := m.changeInPlace(placeChange{Name: "theme", To: c, Whole: m.oneOfPair(c)}); err != nil {
		p.said = sentence(err.Error())
		return false
	}
	if p.broken == nil {
		m.placeSaid(r, from, m.settingWords(r, c), m.undoable("theme", had, m.files.settings.Raw("theme")))
	}
	return m.set.Theme == c && m.look.id == c.For(m.light)
}

// themeForSide uses the selected theme for when the computer is light, if
// it's a light one, or else dark. From one theme that makes a pair, with the last
// theme of the other kind that showed.
func (m *Model) themeForSide() {
	p := m.themes
	r := p.all[p.sel]
	if r.err != nil {
		return
	}
	c, err := m.themePair(r.ID, theme.IsLight(r.Theme))
	if err != nil {
		p.said = err.Error()
		return
	}
	when, other := "dark", "light"
	if theme.IsLight(r.Theme) {
		when, other = "light", "dark"
	}
	if m.useTheme(c) {
		p.said = r.Name + " is for when your computer is " + when + ", and " + theme.CleanName(themeNamed(m.files.themes, c.For(when == "dark"))) + " for when it's " + other + "."
	}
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
			p.deleting = false // a question it takes the place of
			return
		case p.said != "" || p.deleting || p.name != nil || p.edit != nil:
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

func (m *Model) themeClipboard(msg themePastedMsg) {
	// What was read is for the place it was asked for in.
	p := m.themes
	if p == nil || p != msg.pop || p.edit != msg.edit || p.name != nil ||
		p.waiting && p.edit != nil || // being saved without it
		p.edit != nil && (p.edit.input != nil || p.edit.sel != msg.colour) {
		return
	}
	if msg.err != nil {
		m.themes.said = "Couldn't read the clipboard. Paste with your terminal's own key instead."
		if !errors.Is(msg.err, clipboard.ErrNoTool) {
			m.themes.said = "Couldn't read the clipboard: " + sentence(msg.err.Error())
		}
		return
	}
	m.themesPaste(msg.text)
}

// themesPaste is text pasted while the list is up: into its text box, as
// the colour being changed, or a theme someone sent, which shows with its
// name to accept.
func (m *Model) themesPaste(text string) {
	p := m.themes
	if !m.themesFit() {
		return
	}
	if p.waiting {
		p.held = append(p.held, heldKey{text: text})
		return
	}
	p.said, p.deleting = "", false
	switch {
	case p.name != nil:
		if len(text) > 200 { // bytes: more than a name can have, so it's refused as too long
			text = strings.ToValidUTF8(text[:200], "")
		}
		text = unseen.OnOneLine(text)
	case p.edit != nil:
		text = pastedLine(text)
	}
	switch {
	case p.name != nil:
		p.name.input.Insert(text)
		return
	case p.edit != nil && p.edit.input != nil:
		p.edit.input.Insert(text)
		return
	case p.edit != nil:
		m.themeTyped(text)
		return
	}
	got, err := theme.ReadShared(m.files.themes, text)
	if err != nil {
		p.said = "Can't use what you pasted. " + sentence(err.Error())
		return
	}
	note := ""
	if got.Asked != "" && got.Asked != got.Name {
		note = "There's already a theme called " + got.Asked + ". "
	}
	m.nameTheme(&themeName{
		title: "A theme someone sent", note: note + alikeNote(got.Theme), shows: &got.Theme,
		save: got.Save, use: true,
	}, got.Name)
}

// pastedLine is a pasted colour for a box of one line: a name's length at most, with
// nothing in it that a terminal acts on.
func pastedLine(text string) string {
	const most = 200 // bytes, well over any colour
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
	m.settingsPage.aside = false
}

// themeDelete deletes the selected theme's file. When it's in use, what it
// was made from takes its place.
func (m *Model) themeDelete() {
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
	}, func() {
		if used {
			m.settingSaved(notSet)
		}
		p.said = "Deleted " + r.Name + "."
		m.themesRead(then)
	})
}

// themesHints are the bottom bar's buttons while the list is up.
func (m *Model) themesHints() []Hint {
	p := m.themes
	if !m.themesFit() {
		return []Hint{{Key: "esc", Label: "back: the window is too small for the themes", Press: "esc"}}
	}
	switch {
	case p.name != nil:
		return m.fieldTyping(p.name.input, "save")
	case p.edit != nil:
		return m.themeEditHints()
	case p.deleting:
		return []Hint{{Key: "y", Label: "delete it", Press: "y"}, {Key: "esc", Label: "keep it", Press: "esc"}}
	}
	r := p.all[p.sel]
	out := []Hint{{Key: m.dropMoves(), Label: "try"}}
	see := Hint{Key: "space", Label: "see the window", Press: "space"}
	if m.settingsPage.aside {
		see.Label = "bring settings back"
		return []Hint{{Key: "⏎", Label: "use", Press: "enter"}, out[0], see}
	}
	if r.err == nil {
		change, copies, paste := "change colours", "copy as text", "paste one"
		if m.w < 100 {
			change, copies, paste, see.Label = "colours", "copy", "paste", "window"
		}
		out = append([]Hint{{Key: "⏎", Label: "use", Press: "enter"}}, append(out, see, Hint{Key: "c", Label: change, Press: "c"},
			Hint{Key: "y", Label: copies, Press: "y"}, Hint{Key: "p", Label: paste, Press: "p"}, Hint{Key: "a", Label: "use in " + r.mode() + " mode", Press: "a"})...)
	}
	if r.Own {
		if r.err == nil {
			out = append(out, Hint{Key: "r", Label: "rename", Press: "r"})
		}
		out = append(out, Hint{Key: "x", Label: "delete", Press: "x"})
	}
	esc := "back"
	if r.ID != m.look.id { // it's only being looked at
		if i := themeAt(p.all, m.look.id); i >= 0 && ansi.StringWidth(p.all[i].Name) <= 16 {
			esc = "keep " + p.all[i].Name
		}
	}
	return append(out, Hint{Key: "esc", Label: esc, Press: "esc"})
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
