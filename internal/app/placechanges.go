package app

// This file is what has been changed in the settings, and undoing it. The
// list is a file every window, the server and agents add to (package
// settingslog). The window goes by its copy, read with the settings each time
// one is saved, so nothing is read on a key or while drawing.

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/configfile"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/timetext"
)

const (
	// The rows of Changed that aren't settings: the way to the older changes,
	// and putting everything back.
	olderKey = "(older)"
	resetKey = "(everything)"
	// changeKey is before a change's id in its row's key.
	changeKey = "(change)"
	// placeLatest is how many changes Changed has until the older are asked for.
	placeLatest = 4
)

// placeMove is a change in words.
type placeMove struct {
	settingslog.Change
	label, from, to string
	item            string // its row, when its editor has several
	gone            string // the theme that isn't put back with the rest, as it was deleted
	again           bool   // it undid an undo, so what that took back counts again
}

// tableMoves say a change to a table by the row it was made in: what it's
// called, its value before and after, and its item. An empty label is for a
// change to more than one.
var tableMoves = map[string]func(m *Model, from, to json.RawMessage) (label, was, is, item string){"keys": (*Model).keyMove}

// makeChange saves c in the settings file, with it added to the list in log.
func makeChange(file, log string, c settingslog.Change) error {
	_, err := settingslog.Make(file, log, c)
	return err
}

// makeSetting is makeChange of the one setting name, to value.
func makeSetting(file, log, name string, value any, declared settings.PluginSettings) error {
	to, err := settings.Raw(value)
	if err != nil {
		return err
	}
	return makeChange(file, log, settingslog.Change{Move: settings.Move{Name: name, To: to}, Declared: declared})
}

// asMain is what a project's setting is when it has none of its own.
const asMain = "as the main settings"

// sameChanges reports whether a and b are the same. One that a next step was
// joined to keeps its ID and has a new time.
func sameChanges(a, b []settingslog.Change) bool {
	return slices.EqualFunc(a, b, func(x, y settingslog.Change) bool { return x.ID == y.ID && x.At.Equal(y.At) && x.Undone == y.Undone })
}

// placeMoves is every change in words, newest first.
func (m *Model) placeMoves() []placeMove {
	rows := map[string]settingRow{}
	back := map[string]bool{} // of those that took a change back
	for _, c := range slices.Backward(m.files.changes) {
		back[c.ID] = c.Undoes != "" && !back[c.Undoes]
	}
	var out []placeMove
	for _, c := range m.files.changes {
		id := c.Project + "/" + c.Name
		r, ok := rows[id]
		if !ok {
			r = m.changeRow(c)
			rows[id] = r
		}
		move := placeMove{Change: c, label: r.label, from: m.rawWords(r, c.From), to: m.rawWords(r, c.To), again: c.Undoes != "" && !back[c.ID]}
		if say := tableMoves[c.Name]; say != nil && c.Project == "" && len(c.With) == 0 {
			if label, from, to, item := say(m, c.From, c.To); label != "" {
				move.label, move.from, move.to, move.item = label, from, to, item
			}
		}
		switch {
		case c.Hidden:
			move.from, move.to = "", ""
		case c.Project == "" && len(c.With) > 0:
			move.label, move.from, move.to = strconv.Itoa(1+len(c.With))+" settings", "yours", "how InOut comes"
			if back[c.ID] {
				move.from, move.to = move.to, move.from
			}
		}
		out = append(out, move)
	}
	return out
}

// changeRow is the row of the setting c changed, to say its values with.
func (m *Model) changeRow(c settingslog.Change) settingRow {
	p := m.settingsPage
	if c.Project != "" {
		of := " (" + cleanWhole(m.projectName(c.Project)) + ")"
		r := settingRow{key: c.Name, label: c.Name, usual: "nothing"}
		switch c.Name {
		case "name":
			r.label = "Name"
		case "repo":
			r.label, r.usual = "Git repo", repoWorked
		}
		for _, set := range settings.ProjectList() {
			if set.Name == c.Name {
				r = inoutRow(set)
				if r.usual = r.empty; set.Name != "about" && set.Name != "colour" {
					r.usual = asMain
				}
				if set.Name == "colour" {
					r.kind, r.usual = rowColour, noColour
				}
			}
		}
		r.label += of
		return r
	}
	for _, ps := range m.plugins.Settings {
		if r := pluginRow(ps); r.key == c.Name {
			r.usual = m.settingWords(r, r.def)
			return r
		}
	}
	set, ok := settings.Named(c.Name)
	if !ok {
		return settingRow{key: c.Name, label: c.Name, usual: "nothing"}
	}
	r := inoutRow(set)
	if set.Name == "theme" {
		r.choices = p.themes
	}
	if r.usual = r.empty; set.Kind != settings.Table {
		r.usual = m.settingWords(r, p.usually[set.Name])
	}
	return r
}

// rawWords is raw, a value of r as the file has it, in words.
func (m *Model) rawWords(r settingRow, raw json.RawMessage) string {
	if raw == nil {
		return r.usual
	}
	if strings.HasPrefix(r.key, "plugins.") && !(settings.PluginSettings{r.key: r.declared}).Shows(r.key, raw) {
		return hiddenText
	}
	if r.key == "theme" {
		var c settings.ThemeChoice
		if json.Unmarshal(raw, &c) == nil {
			if c.Pair() {
				return theme.CleanName(themeNamed(m.files.themes, c.Light)) + " when it's light, " + theme.CleanName(themeNamed(m.files.themes, c.Dark)) + " when it's dark"
			}
			return theme.CleanName(themeNamed(m.files.themes, c.For(false)))
		}
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return cleanWhole(string(raw))
	}
	switch v := v.(type) {
	case map[string]any:
		if r.count != nil {
			return r.count(len(v))
		}
	case []any:
		if r.kind == rowShown {
			return r.count(len(v))
		}
		var words []string
		for _, w := range v {
			if s, ok := w.(string); ok {
				words = append(words, s)
			}
		}
		return cleanWhole(strings.Join(words, " "))
	case string:
		if r.kind == rowColour && v != "" {
			return colourWord(v)
		}
		if i := choiceAt(r, v); i < 0 && v != "" {
			return cleanWhole(v)
		}
	}
	if s := m.settingWords(r, v); s != "" {
		return s
	}
	return cleanWhole(string(raw))
}

// changeRows are Changed's own rows: what changed, and putting it all back.
func (m *Model) changeRows() []settingRow {
	p := m.settingsPage
	var rows []settingRow
	for i, c := range p.moves {
		if i == placeLatest && !p.older && len(p.moves) > placeLatest+1 {
			left := strconv.Itoa(len(p.moves)-i) + " older ones"
			rows = append(rows, settingRow{key: olderKey, label: left, kind: rowOpens, group: groupChanged, value: "", empty: "›", about: "The changes before these."})
			break
		}
		shows := m.changeWhen(c.At, false)
		if c.Undone {
			shows = "undone"
		}
		label := c.label
		if c.again {
			label = "Redid " + label
		} else if c.Undoes != "" {
			label = "Undid " + label
		}
		rows = append(rows, settingRow{key: changeKey + c.ID, label: label, kind: rowChange, group: groupChanged, shows: shows})
	}
	return rows
}

// changeWhen is when at was, in words: whole for a sentence of its own.
func (m *Model) changeWhen(at time.Time, whole bool) string {
	now := m.now()
	at = at.In(now.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	day := ""
	switch ago := now.Sub(at); {
	case ago < time.Minute:
		return "just now"
	case ago < 2*time.Minute:
		return "a minute ago"
	case ago < time.Hour:
		return strconv.Itoa(int(ago/time.Minute)) + " minutes ago"
	case !at.Before(today):
		day = "today"
	case !at.Before(today.AddDate(0, 0, -1)):
		day = "yesterday"
	default:
		day = timetext.Day(at)
	}
	if whole {
		day += " at " + timetext.Time(at)
	}
	return day
}

// moveOf is the change r, a row of Changed, is of.
func (p *settingsPage) moveOf(r settingRow) (placeMove, bool) {
	i := slices.IndexFunc(p.moves, func(c placeMove) bool { return changeKey+c.ID == r.key })
	if i < 0 {
		return placeMove{}, false
	}
	return p.moves[i], true
}

// toUndo is the change that undo takes back next.
func (p *settingsPage) toUndo() (placeMove, bool) {
	all := make([]settingslog.Change, len(p.moves))
	for i, c := range p.moves {
		all[i] = c.Change
	}
	c, ok := settingslog.ToUndo(all, p.refused...)
	if !ok {
		return placeMove{}, false
	}
	return p.moveOf(settingRow{key: changeKey + c.ID})
}

// canUndo reports whether c can be taken back now: not one of the main settings
// while settings.json won't read.
func (p *settingsPage) canUndo(c placeMove) bool { return p.broken == nil || c.Project != "" }

// placeBefores is what each setting was before it was last changed, in words,
// by its project and name.
func (m *Model) placeBefores() map[string]string {
	out := map[string]string{}
	for _, c := range m.files.changes {
		if c.Undone || c.Undoes != "" {
			continue
		}
		for _, move := range append([]settings.Move{c.Move}, c.With...) {
			id := c.Project + "/" + move.Name
			if _, later := out[id]; later {
				continue
			}
			one := c
			one.Move = move
			out[id] = ""
			if !c.Hidden {
				out[id] = m.rawWords(m.changeRow(one), move.From)
			}
		}
	}
	return out
}

// placeBefore is what r was before it was last changed, in words, or "".
func (m *Model) placeBefore(r settingRow) string {
	return m.settingsPage.before[r.project+"/"+r.key]
}

// saving reports whether a change made here is still to be in the copy of the
// list, so that what undo takes back isn't known yet.
func (m *Model) saving() bool {
	return m.savesDue > 0 || m.settingsPage != nil && len(m.settingsPage.asks) > 0
}

// savedOne is a save having come to its end, with the copy as it now is.
func (m *Model) savedOne() {
	m.savesDue--
	m.placeGiveBack() // the rows were made again before it was known to be refused
}

// placeGiveBack tells whoever asked for a change that it was refused, once no
// other is being saved.
func (m *Model) placeGiveBack() {
	p := m.settingsPage
	if p == nil || len(p.giveBack) == 0 || m.saving() {
		return
	}
	backs := p.giveBack
	p.giveBack = nil
	for _, back := range backs {
		back(m)
	}
}

// refusedForm is a form whose change wasn't saved.
type refusedForm struct {
	name, item string // the setting, and which of its entries
	presses    int    // what p.presses was as it was saved
	back       func(m *Model)
}

// placeFormsBack puts the first form that was refused back in the room. When
// something has been pressed since it was saved, that waits until nothing is
// gone into, looked for or typed, so that the keys aren't taken halfway, and
// it never opens under a question, a pop-up or half a shortcut. It's
// asked after everything that comes to the window.
func (m *Model) placeFormsBack() {
	p := m.settingsPage
	if p == nil || len(p.formsBack) == 0 || m.mode != modeTab || m.saving() || !m.placeShowing() || p.typing() || m.unsaved() != "" {
		return
	}
	first := p.formsBack[0]
	if first.presses != p.presses && (p.busy() || p.justType) {
		return
	}
	p.formsBack = p.formsBack[1:]
	first.back(m)
}

// pressed notes a key, click or paste, before it's handled.
func (p *settingsPage) pressed(msg tea.Msg) {
	if p == nil {
		return
	}
	p.presses++
	k, key := msg.(tea.KeyPressMsg)
	_, paste := msg.(tea.PasteMsg)
	moves := key && (k.String() == "up" || k.String() == "down" || p.moving && !p.inside && (k.String() == "j" || k.String() == "k"))
	p.justType = paste || key && !moves && typesInto(k.String(), k.Text)
}

// placeUndo takes back the change id, or the latest for "". While one is being
// saved, which takes a moment, the latest isn't known, so it says so instead.
func (m *Model) placeUndo(id string) {
	p := m.settingsPage
	if m.saving() {
		m.placeNews("Still saving your last change, so nothing was undone. Try again in a moment.")
		return
	}
	c, ok := p.toUndo()
	if id != "" {
		c, ok = p.moveOf(settingRow{key: changeKey + id})
	}
	if !ok {
		m.placeNews("There's nothing to undo.")
		return
	}
	if c.Project != "" {
		// The server has a project's settings, so it puts them back.
		m.askSeq++
		a := settingAsk{id: "project-undo-" + strconv.Itoa(m.askSeq), undoes: &c}
		p.asks = append(p.asks, a)
		m.send(protocol.Message{Type: protocol.TypeProjectSet, ID: a.id, Project: c.Project, Undoes: c.ID, Text: c.At.Format(time.RFC3339Nano)})
		return
	}
	var leave []string // what stays as it is while the rest goes back
	moves := append([]settings.Move{c.Move}, c.With...)
	if gone := m.themeGone(c); gone != "" {
		if len(c.With) == 0 {
			for _, was := range p.moves { // the themes before it can't come back either while this one stays
				if was.ID == c.ID || was.Name == "theme" && was.Project == "" && len(was.With) == 0 && !was.At.After(c.At) {
					p.refused = append(p.refused, was.ID)
				}
			}
			m.placeNews("Couldn't undo " + c.label + ": the theme \"" + gone + "\" has been deleted, so " + theme.CleanName(themeNamed(m.files.themes, m.look.id)) + " stays.")
			return
		}
		leave, c.gone = []string{"theme"}, gone
		moves = slices.DeleteFunc(moves, func(m settings.Move) bool { return slices.Contains(leave, m.Name) })
	}
	next := m.files.settings
	var err error
	for _, move := range moves {
		if err != nil {
			break
		}
		if move.From == nil {
			next, err = next.Without(move.Name)
		} else {
			next, err = next.With(move.Name, move.From)
		}
	}
	file, log := m.settingsFile, m.settingsLog
	c.Declared = m.declared()
	err = m.settingChange(next, err, func() error {
		_, err := settingslog.UndoSeen(file, log, c.Change, leave...)
		return err
	}, func(m *Model, err error) { m.undone(c, err) })
	if err != nil {
		m.undone(c, err)
	}
}

// themeGone is the theme that taking c back would bring back when it has been
// deleted, "" for none.
func (m *Model) themeGone(c placeMove) string {
	var was settings.ThemeChoice
	moves := append([]settings.Move{c.Move}, c.With...)
	i := slices.IndexFunc(moves, func(m settings.Move) bool { return m.Name == "theme" })
	if c.Project != "" || i < 0 || moves[i].From == nil || json.Unmarshal(moves[i].From, &was) != nil {
		return ""
	}
	for _, light := range []bool{true, false} {
		if id := was.For(light); !slices.ContainsFunc(m.files.themes.List(), func(e configfile.Entry) bool { return e.ID == id }) {
			return cleanWhole(id)
		}
	}
	return ""
}

// undone says how taking c back went. One that was refused isn't offered
// again.
func (m *Model) undone(c placeMove, err error) {
	p := m.settingsPage
	switch {
	case p == nil:
	case err == nil:
		// Those of the same setting may do now, as it was in their way.
		p.refused = slices.DeleteFunc(p.refused, func(id string) bool {
			was, ok := p.moveOf(settingRow{key: changeKey + id})
			return ok && was.shares(c)
		})
		// The list of themes goes to the one that's back, not to one being tried.
		if t := m.themes; m.themesUp() && !t.unsaved() && c.shares(placeMove{Change: settingslog.Change{Move: settings.Move{Name: "theme"}}}) {
			m.themesRead(m.themeOf(t.key))
		}
	case !passing(c, err):
		p.refused = append(p.refused, c.ID)
	}
	switch {
	case err == nil || errors.Is(err, settingslog.ErrNotNoted):
		say := "Undid " + c.label
		if c.Undoes != "" && !c.again {
			say = "Redid " + c.label
		}
		if c.gone != "" { // short, as the bottom bar at 80 columns has 50 for it
			say = strings.Fields(say)[0] + " all but Theme: \"" + c.gone + "\" has been deleted"
		} else if c.from != "" {
			say += ": " + c.from + " again"
		}
		if m.placeNews(say); c.Project == "" {
			m.send(protocol.Message{Type: protocol.TypeSettingsChanged})
		}
	default:
		m.placeNews("Couldn't undo " + c.label + ": " + undoWhy(c, err.Error()))
	}
}

// shares reports whether c and d changed a setting they have in common.
func (c placeMove) shares(d placeMove) bool {
	if c.Project != d.Project {
		return false
	}
	theirs := append([]settings.Move{d.Move}, d.With...)
	return slices.ContainsFunc(append([]settings.Move{c.Move}, c.With...), func(m settings.Move) bool {
		return slices.ContainsFunc(theirs, func(n settings.Move) bool { return n.Name == m.Name })
	})
}

// passing reports whether taking c back may do another time: err isn't about
// the change. The server gives only words for a project's.
func passing(c placeMove, err error) bool {
	if c.Project != "" {
		return !slices.ContainsFunc([]string{"has been changed since", "its project has gone", "isn't in the list any more",
			"isn't in a git repo", "another project is called",
			settingslog.ErrNotNoted.Error(), settingslog.ErrUndone.Error(), settingslog.ErrHidden.Error(), settingslog.ErrRecorded.Error()},
			func(settled string) bool { return strings.Contains(err.Error(), settled) })
	}
	var since *settingslog.Since
	var moved *settings.MovedOn
	for _, settled := range []error{settingslog.ErrNotNoted, settingslog.ErrUndone, settingslog.ErrHidden, settingslog.ErrRecorded} {
		if errors.Is(err, settled) {
			return false
		}
	}
	return !errors.As(err, &since) && !errors.As(err, &moved)
}

// undoWhy is why, as said of change c, without the name the file has for it.
func undoWhy(c placeMove, why string) string {
	return strings.Replace(why, c.Name+" has been", "it has been", 1)
}

// placeNews says what just happened: on the last line, or in the bottom bar
// where there's no such line. It goes with the next key.
func (m *Model) placeNews(say string) {
	if !m.placeShowing() || m.placeLayout().stacked || m.settingsPage.aside {
		m.notice = say
		return
	}
	m.settingsPage.news = say
}

// undoTail ends the bar's words on a change. A click on it undoes (hintAt).
const undoTail = " · ^z undo"

// placeSaid is placeNews of a change just made to r, where the last line isn't
// there to say it. undoable is whether undo is offered: one whose values aren't
// kept is passed over, so it would take back the change before.
func (m *Model) placeSaid(r settingRow, from, to string, undoable bool) {
	if from != to && (m.placeLayout().stacked || m.settingsPage.aside) {
		m.notice = r.label + ": " + to
		if undoable {
			m.notice += undoTail
		}
	}
}

// placeReset puts back every main setting that isn't as InOut comes and that
// undo can bring back, as one change.
func (m *Model) placeReset() {
	p := m.settingsPage
	names, _, _ := m.mainChanged(p.rows)
	if len(names) == 0 {
		p.said, p.kept = "There's nothing to put back.", true
		return
	}
	next := m.files.settings
	var err error
	var moves []settings.Move
	for _, name := range names {
		if err == nil {
			next, err = next.Without(name)
		}
		moves = append(moves, settings.Move{Name: name})
	}
	file, log := m.settingsFile, m.settingsLog
	c := settingslog.Change{Move: moves[0], With: moves[1:], Declared: m.declared(), Backable: true}
	var on string // where the selection is left
	if err := m.settingChange(next, err, func() error { return makeChange(file, log, c) }, func(m *Model, err error) {
		m.settingSaved(err)
		q := m.settingsPage
		if err != nil || q != p || q.group != groupChanged || q.finding() || q.inside || q.typing() || m.rowNow().id() != on {
			return // gone on to something else
		}
		if i := slices.IndexFunc(q.moves, func(was placeMove) bool { return was.Undoes == "" && len(was.With) == len(names)-1 }); i >= 0 {
			m.placeSelect(settingRow{key: changeKey + q.moves[i].ID}.id()) // with its own undo
			m.placeScroll()
		}
	}); err != nil {
		p.said = sentence(err.Error())
		return
	}
	p.inside, on = false, m.rowNow().id()
}

// placeGoTo goes to the setting c changed.
func (m *Model) placeGoTo(c placeMove) {
	p := m.settingsPage
	if c.item != "" {
		m.placeGoToItem(c.Name, c.item)
		return
	}
	for _, r := range p.rows {
		if r.kind != rowChange && r.fileKey() == c.Name && r.project == c.Project {
			if m.placeGroup(groupOf(r)) {
				m.placeSelect(r.id())
				m.placeScroll()
			}
			return
		}
	}
}

// reaches reports whether c changed one setting, which has a row to go to.
func (p *settingsPage) reaches(c placeMove) bool {
	return len(c.With) == 0 && slices.ContainsFunc(p.rows, func(r settingRow) bool {
		return r.kind != rowChange && r.fileKey() == c.Name && r.project == c.Project
	})
}

// changeDetail is the lines about a change, w wide, with its buttons' hits.
func (m *Model) changeDetail(c placeMove, w int, add func(string, ...placeHit), wrapped func(string, lipgloss.Style), gap func(),
	button func(int, string, func(*Model) tea.Cmd) (string, placeHit)) {
	t := m.theme
	text, muted := lipgloss.NewStyle().Foreground(t.Text), lipgloss.NewStyle().Foreground(t.Muted)
	if c.Hidden {
		wrapped("Its values could be a password or key, so they weren't kept.", text)
	} else {
		wrapped(c.from+" → "+c.to, text)
	}
	gap()
	who := "You"
	if c.By != "" {
		who = cleanWhole(c.By)
	}
	add(muted.Render(ansi.Truncate(who+", "+m.changeWhen(c.At, true), w, "…")))
	gap()
	at, line, hits := 0, "", []placeHit(nil)
	put := func(label string, do func(*Model) tea.Cmd) {
		b, hit := button(at, label, do)
		line, hits, at = line+b+"  ", append(hits, hit), at+hit.w+2
	}
	switch {
	case c.Undone:
		wrapped("This has been undone.", muted)
	case c.Hidden || !m.settingsPage.canUndo(c):
	default:
		put("Undo this one", func(m *Model) tea.Cmd { m.placeUndo(c.ID); return nil })
	}
	if m.settingsPage.reaches(c) {
		put("Go to the setting", func(m *Model) tea.Cmd { m.placeGoTo(c); return nil })
	}
	if line != "" {
		add(line, hits...)
	}
	gap()
	if !c.Undone && !c.Hidden {
		wrapped("Undoing this leaves the later changes alone. If the setting has changed again since, you're told by whom instead.", muted)
	}
}

// hiddenLast is the setting changed last when what it was isn't kept, as it
// could be a password or key, or "".
func (p *settingsPage) hiddenLast() string {
	i := slices.IndexFunc(p.moves, func(c placeMove) bool { return !c.Undone && c.Undoes == "" })
	if i < 0 || !p.moves[i].Hidden {
		return ""
	}
	return p.moves[i].label
}

// placeLastLine is the last line of the place: what changed last, with undo,
// and the way to them all.
func (m *Model) placeLastLine(w int) (string, []placeHit) {
	p, t := m.settingsPage, m.theme
	plain := lipgloss.NewStyle()
	text, muted, chip := plain.Foreground(t.Text), plain.Foreground(t.Muted), plain.Background(t.Button).Foreground(t.Text)
	c, ok := p.toUndo()
	undo := ""
	if ok {
		undo = " Undo "
	}
	all := ""
	if len(p.moves) > 0 {
		all = " See all changes "
	}
	say, style := p.news, text
	switch {
	case say != "" && ok:
		undo = " Also undo " + ansi.Truncate(c.label, max(w-ansi.StringWidth(say+all+" Also undo ")-7, 24), "…") + " "
	case say != "":
	case p.hiddenLast() != "":
		say = "Last changed: " + p.hiddenLast() + ", which can't be undone"
		if ok {
			undo = " Undo " + ansi.Truncate(c.label, max(w-ansi.StringWidth(say+all+" Undo ")-7, 24), "…") + " "
		}
	case ok:
		say = "Last changed: " + c.label + ", " + c.from + " → " + c.to + ", " + m.changeWhen(c.At, true)
	default:
		say, style = "What you change shows here, to undo.", muted
	}
	if ok && !p.canUndo(c) {
		undo = ""
	}
	say = ansi.Truncate(say, max(w-ansi.StringWidth(undo)-ansi.StringWidth(all)-6, 1), "…")
	line, at := " "+style.Render(say)+"  ", ansi.StringWidth(say)+3
	var hits []placeHit
	if undo != "" {
		hits = append(hits, placeHit{at, ansi.StringWidth(undo), func(m *Model) tea.Cmd { m.placeUndo(""); return nil }})
		line, at = line+chip.Render(undo), at+ansi.StringWidth(undo)
	}
	if all != "" {
		from := w - ansi.StringWidth(all)
		hits = append(hits, placeHit{from, ansi.StringWidth(all), func(m *Model) tea.Cmd { m.placeGroup(groupChanged); return nil }})
		line += strings.Repeat(" ", max(from-at, 0)) + muted.Render(all)
	}
	return fitStyled(line, w, plain), hits
}
