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
	// placeSteps is how soon after another a change to the same setting is
	// a step of the same one, as when an arrow is pressed a few times.
	placeSteps = 5 * time.Second
)

// placeMove is a change in words.
type placeMove struct {
	settingslog.Change
	label, from, to string
	steps           []string // the changes it's made of, newest first
}

// makeChange saves c in the settings file, with it added to the list in log.
func makeChange(file, log string, c settingslog.Change) error {
	_, err := settingslog.Make(file, log, c)
	return err
}

// makeSetting is makeChange of the one setting name, to value.
func makeSetting(file, log, name string, value any) error {
	to, err := settings.Raw(value)
	if err != nil {
		return err
	}
	return makeChange(file, log, settingslog.Change{Move: settings.Move{Name: name, To: to}})
}

func sameChanges(a, b []settingslog.Change) bool {
	return slices.EqualFunc(a, b, func(x, y settingslog.Change) bool { return x.ID == y.ID && x.Undone == y.Undone })
}

// sameChange reports whether was, made just before c, is a step on the way to it, so
// that they show, and are undone, as one.
func sameChange(c, was settingslog.Change) bool {
	return c.Project == was.Project && c.Name == was.Name && c.By == was.By && c.Tab == was.Tab && len(c.With)+len(was.With) == 0 &&
		!c.Hidden && !was.Hidden && c.Undone == was.Undone && c.Recorded == was.Recorded && (c.Undoes == "") == (was.Undoes == "") &&
		c.At.Sub(was.At) < placeSteps && settings.SameValue(c.From, was.To)
}

// placeMoves is every change in words, newest first.
func (m *Model) placeMoves() []placeMove {
	rows := map[string]settingRow{}
	var out []placeMove
	for i := 0; i < len(m.files.changes); i++ {
		c := m.files.changes[i]
		of := []string{c.ID}
		for ; i+1 < len(m.files.changes) && sameChange(m.files.changes[i], m.files.changes[i+1]); i++ {
			of = append(of, m.files.changes[i+1].ID)
		}
		c.From = m.files.changes[i].From
		id := c.Project + "/" + c.Name
		r, ok := rows[id]
		if !ok {
			r = m.changeRow(c)
			rows[id] = r
		}
		move := placeMove{Change: c, label: r.label, from: m.rawWords(r, c.From), to: m.rawWords(r, c.To), steps: of}
		switch {
		case c.Hidden:
			move.from, move.to = "", ""
		case c.Project == "" && len(c.With) > 0:
			move.label, move.from, move.to = strconv.Itoa(1+len(c.With))+" settings", "yours", "how InOut comes"
			if c.Undoes != "" {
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
			r.label, r.usual = "Git repo", "the one its sessions are in"
		}
		for _, set := range settings.ProjectList() {
			if set.Name == c.Name {
				r = inoutRow(set)
				if r.usual = r.empty; set.Name != "about" && set.Name != "colour" {
					r.usual = "as the main settings"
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
	if r.key == "theme" {
		var c settings.ThemeChoice
		if json.Unmarshal(raw, &c) == nil {
			if c.Pair() {
				return theme.CleanName(themeNamed(m.files.themes, c.Light)) + " by light, " + theme.CleanName(themeNamed(m.files.themes, c.Dark)) + " by dark"
			}
			return m.settingWords(r, c)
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
		if c.Undoes != "" {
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
	p := m.settingsPage
	if p == nil || len(p.undoing) == 0 || m.saving() {
		return
	}
	id := p.undoing[0]
	p.undoing = p.undoing[1:]
	m.placeUndo(id)
}

// placeUndo takes back the change id, or the latest for "". It waits for what
// is still being saved, as that may be the latest.
func (m *Model) placeUndo(id string) {
	p := m.settingsPage
	if m.saving() {
		p.undoing = append(p.undoing, id)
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
		m.sendUndo(c, a.id)
		return
	}
	next := m.files.settings
	var err error
	for _, move := range append([]settings.Move{c.Move}, c.With...) {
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
	err = m.settingChange(next, err, func() error {
		return undoSteps(file, log, c)
	}, func(m *Model, err error) { m.undone(c, err) })
	if err != nil {
		m.undone(c, err)
	}
}

// undoSteps takes back every step of c in the settings file, the last first.
func undoSteps(file, log string, c placeMove) (err error) {
	for _, id := range c.steps {
		if _, err = settingslog.Undo(file, log, id, "", ""); err != nil && !errors.Is(err, settingslog.ErrNotNoted) {
			return err
		}
	}
	return err
}

// sendUndo asks the server to take back every step of c, a project's. The
// answer to the last, the first one made, is id's: it's refused when one
// before it was, as the setting then isn't what that step left.
func (m *Model) sendUndo(c placeMove, id string) {
	for i, step := range c.steps {
		one := protocol.Message{Type: protocol.TypeProjectSet, Project: c.Project, Undoes: step}
		if i == len(c.steps)-1 {
			one.ID = id
		}
		m.send(one)
	}
}

// undoLeft does the undos that were still waiting as the window was left, and
// is why one couldn't be.
func (m *Model) undoLeft() error {
	p := m.settingsPage
	if p == nil {
		return nil
	}
	for len(p.undoing) > 0 {
		m.files = readFiles(m.settingsFile, m.themeDir(), m.settingsLog)
		p.moves = m.placeMoves()
		c, ok := p.toUndo()
		if id := p.undoing[0]; id != "" {
			c, ok = p.moveOf(settingRow{key: changeKey + id})
		}
		p.undoing = p.undoing[1:]
		switch {
		case len(p.asks) > 0:
			return errors.New("a project's change was still being saved")
		case !ok:
			continue
		case c.Project != "":
			m.sendUndo(c, "")
			continue
		}
		if err := undoSteps(m.settingsFile, m.settingsLog, c); err != nil && !errors.Is(err, settingslog.ErrNotNoted) {
			return errors.New(undoWhy(c, err.Error()))
		}
	}
	return nil
}

// undone says how taking c back went. One that was refused isn't offered
// again.
func (m *Model) undone(c placeMove, err error) {
	p := m.settingsPage
	if err != nil && p != nil && !passing(c, err) {
		p.refused = append(p.refused, c.ID)
	}
	switch {
	case err == nil || errors.Is(err, settingslog.ErrNotNoted):
		say := "Undid " + c.label
		if c.from != "" {
			say += ": " + c.from + " again"
		}
		if m.placeNews(say); c.Project == "" {
			m.send(protocol.Message{Type: protocol.TypeSettingsChanged})
		}
	default:
		m.placeNews("Couldn't undo " + c.label + ": " + undoWhy(c, err.Error()))
	}
}

// passing reports whether taking c back may do another time: err isn't about
// the change. The server gives only words for a project's.
func passing(c placeMove, err error) bool {
	if c.Project != "" {
		return err.Error() == settings.ErrLocked.Error()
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

// placeSaid is placeNews of a change just made to r, where the last line isn't
// there to say it.
func (m *Model) placeSaid(r settingRow, from, to string) {
	if from != to && (m.placeLayout().stacked || m.settingsPage.aside) {
		m.notice = r.label + ": " + from + " → " + to + " · ^z undo"
	}
}

// placeReset puts every main setting that isn't as InOut comes back, as one
// change.
func (m *Model) placeReset() {
	p := m.settingsPage
	var names []string
	for _, r := range p.rows {
		if r.changed && r.project == "" && r.key != "plugins" && !slices.Contains(names, r.fileKey()) {
			names = append(names, r.fileKey())
		}
	}
	if len(names) == 0 {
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
	c := settingslog.Change{Move: moves[0], With: moves[1:]}
	if err := m.settingChange(next, err, func() error { return makeChange(file, log, c) }, func(m *Model, err error) {
		m.settingSaved(err)
		if p := m.settingsPage; err == nil && len(p.moves) > 0 && p.group == groupChanged && !p.finding() {
			m.placeSelect(settingRow{key: changeKey + p.moves[0].ID}.id()) // with its own undo
			m.placeScroll()
		}
	}); err != nil {
		p.said = sentence(err.Error())
		return
	}
	p.inside = false
}

// placeGoTo goes to the setting c changed.
func (m *Model) placeGoTo(c placeMove) {
	p := m.settingsPage
	for _, r := range p.rows {
		if r.kind != rowChange && r.fileKey() == c.Name && r.project == c.Project {
			m.placeGroup(groupOf(r))
			m.placeSelect(r.id())
			m.placeScroll()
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
		wrapped("Its values looked like a password or key, so they weren't kept.", text)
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
	case c.Hidden:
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
	if n := len(p.moves); n > 0 {
		all = " All " + strconv.Itoa(n) + " changes "
		if n == 1 {
			all = " The one change "
		}
	}
	say, style := p.news, text
	switch {
	case say != "" && ok:
		undo = " Also undo " + ansi.Truncate(c.label, 24, "…") + " "
	case say != "":
	case ok && c.Hidden:
		say = "Last changed: " + c.label
	case ok:
		say = "Last changed: " + c.label + ", " + c.from + " → " + c.to + ", " + m.changeWhen(c.At, true)
	default:
		say, style = "What you change shows here, to undo.", muted
	}
	say = ansi.Truncate(say, max(w-ansi.StringWidth(undo)-ansi.StringWidth(all)-6, 1), "…")
	line, at := " "+style.Render(say)+"  ", ansi.StringWidth(say)+3
	var hits []placeHit
	if ok {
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
