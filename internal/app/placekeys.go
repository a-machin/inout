package app

// This file is the settings place's keys and mouse. In the list a letter types
// into the finding line, so nothing has to be pressed to find a setting. Going
// into one that's typed, with enter or a click, opens its box. Into any other,
// letters are keys. None of them opens settings.json.

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/theme"
)

// Grabs reports whether the place takes every key, the window's own included:
// a key is being chosen, or an editor has the keys.
func (settingsPlace) Grabs(m *Model) bool {
	p := m.settingsPage
	return p.inside && m.editorNow() != nil
}

// editorNow is the editor of the selected setting, nil for one with none.
func (m *Model) editorNow() placeEditor {
	if r, ok := m.settingsPage.row(); ok {
		return m.editor(r.project, r.key)
	}
	return nil
}

func (settingsPlace) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	p, name := m.settingsPage, k.String()
	leaving, asked := p.leaving, p.said
	p.said, p.kept, p.leaving, p.news = "", false, false, ""
	r, ok := p.row()
	switch {
	case name == "ctrl+z" && !p.typing() && !(p.inside && m.editorNow() != nil):
		m.placeUndo("")
		return true, nil
	case p.aside && !(p.inside && m.stripEditor() != nil):
		m.placeStripKey(name)
		return true, nil
	case name == "tab" && m.tabPutsBack(r):
		p.input, p.box = nil, nil
		m.settingsBack()
		return true, nil
	case p.box != nil:
		if leaving && (name == "esc" || name == "tab" || name == "shift+tab") {
			p.leaving, p.said = true, asked
		}
		return true, m.placeBoxKey(r, k)
	case p.input != nil:
		if leaving && name == "esc" {
			p.leaving, p.said = true, asked
		}
		m.placeInputKey(r, name, k.Text)
		return true, nil
	case p.inside && m.editorNow() != nil:
		p.leaving = leaving // it goes once something else is pressed
		took, cmd := m.editorNow().Key(m, k)
		if took {
			p.leaving = false
			return true, cmd
		}
		if leaving && p.said == "" {
			p.said = asked // as it counts for only as long as it can be read
		}
		if name == "esc" {
			if m.mayLeave("esc") {
				p.inside, p.leaving, p.said = false, false, ""
				m.placeGone() // without what wasn't saved
			}
			return true, cmd
		}
		return false, cmd
	case p.inside && ok && r.typed() && k.Text != "":
		// Its box was closed, by a save say: typing starts it again.
		m.placeAct(r)
		return settingsPlace{}.Key(m, k)
	case p.inside && ok:
		return true, m.placeInsideKey(r, name)
	}
	if p.moving && p.nav.Pending() || p.moving && !strings.Contains(name, "+") && k.Text != "" {
		m.placeMoveKey(name)
		return true, nil
	}
	return m.placeListKey(name, k.Text)
}

// placeMoveKey is a letter in the list once esc has stopped the typing there,
// as in the palette: with vim keys on, letters then move.
func (m *Model) placeMoveKey(k string) {
	p := m.settingsPage
	defer m.placeScroll()
	if !p.nav.Pending() {
		switch k {
		case "i", "a", "/":
			p.moving = false
			return
		}
	}
	move, count, ok := p.nav.Feed(k)
	if !ok {
		return
	}
	count = max(count, 1)
	switch move {
	case keys.Up:
		m.placeMove(-count)
	case keys.Down:
		m.placeMove(count)
	case keys.Top:
		m.placeMove(-len(p.rows))
	case keys.Bottom:
		m.placeMove(len(p.rows))
	case keys.Left, keys.Right:
		if k != "left" && k != "right" {
			return // no letter goes in or changes one: somebody may think they're typing
		}
		if m.editorNow() != nil {
			if k == "right" {
				m.placeIntoBy(k)
			}
			return
		}
		if r, ok := p.row(); ok && !r.typed() { // the arrows do step a number
			m.placeSide(r, move == keys.Right, count)
		}
	}
}

// placeListKey is a key with the keys in the list.
func (m *Model) placeListKey(k, text string) (bool, tea.Cmd) {
	p := m.settingsPage
	page := max(m.placeLayout().list.H/2, 1)
	if p.moving {
		switch k {
		case "ctrl+d":
			k = "pgdown"
		case "ctrl+u":
			k = "pgup"
		}
	}
	switch k {
	case "esc":
		if m.set.Vim && !p.moving {
			p.moving, p.nav = true, keys.NewNav(true) // the first stops the typing
			return true, nil
		}
		if p.find.Value() == "" {
			m.settingsShut = m.now()
			return false, nil // which closes the float
		}
		r, ok := p.row()
		if m.placeGroup(p.group); ok && groupOf(r) == p.group {
			m.placeSelect(r.id())
		}
	case "enter":
		return true, m.placeEnter()
	case "up", "ctrl+p", "ctrl+k":
		m.placeMove(-1)
	case "down", "ctrl+n", "ctrl+j":
		m.placeMove(1)
	case "pgup":
		m.placeMove(-page)
	case "pgdown":
		m.placeMove(page)
	case "home":
		m.placeMove(-len(p.rows))
	case "end":
		m.placeMove(len(p.rows))
	case "tab":
		m.placeStep(1)
	case "shift+tab":
		m.placeStep(-1)
	case "left", "right":
		if m.editorNow() != nil && k == "right" {
			m.placeIntoBy(k)
		} else if r, ok := p.row(); ok {
			m.placeSide(r, k == "right", 1)
		}
	default:
		if p.moving {
			return true, nil
		}
		if text == "" && k != "backspace" && k != "ctrl+u" && k != "ctrl+w" && k != "alt+backspace" && k != "super+backspace" {
			return true, nil
		}
		m.placeFind(func() { p.find.Feed(k, text) })
	}
	m.placeScroll()
	return true, nil
}

// placeFind has edit change the finding line, and shows what it finds.
func (m *Model) placeFind(edit func()) {
	p := m.settingsPage
	was := p.find.Value()
	if edit(); p.find.Value() == was {
		return
	}
	p.relist(true)
	m.placeGone()
	m.placeScroll()
}

// placeGone follows the selection to where finding has put it.
func (m *Model) placeGone() {
	if r, ok := m.settingsPage.row(); ok && r.item != "" {
		m.editor(r.project, r.key).Goto(m, r.item)
	}
}

// placeEnter goes into the selected setting.
func (m *Model) placeEnter() tea.Cmd {
	p := m.settingsPage
	r, ok := p.row()
	if !ok {
		return nil
	}
	p.justType = true // so that no refused form comes back over it
	switch {
	case r.key == brokenKey:
		m.settingsEditFile()
	case r.key == projectKey:
		m.placeGroup(groupProject)
	case r.key == decidesRowKey:
		return m.openProjectDecides(r.project)
	case r.key == olderKey:
		p.older = true
		m.placeTook()
		m.placeSelect(settingRow{key: changeKey + p.moves[placeLatest].ID}.id())
		m.placeScroll()
	default:
		if m.placeIntoBy("enter"); r.typed() && m.editorNow() == nil {
			m.placeAct(r)
		}
	}
	return nil
}

// placeInsideKey is a key with the keys in setting r.
func (m *Model) placeInsideKey(r settingRow, k string) tea.Cmd {
	p := m.settingsPage
	if !p.nav.Pending() {
		switch k {
		case "g":
			if c, ok := p.moveOf(r); ok {
				m.placeGoTo(c)
				return nil
			}
		case "u":
			if m.uPutsBack(r) {
				m.settingsBack()
			}
			return nil
		case "space", " ":
			p.aside = m.placeCanSee(r) && !p.mixed
			return nil
		case "tab", "shift+tab":
			by := 1
			if k == "shift+tab" {
				by = -1
			}
			m.placeStep(by)
			m.placeScroll()
			return nil
		}
	}
	move, count, ok := p.nav.Feed(k)
	if !ok {
		return nil
	}
	count = max(count, 1)
	switch move {
	case keys.Cancel:
		p.inside = false
	case keys.Accept:
		m.placeAct(r)
	case keys.Left, keys.Right:
		if r.kind == rowNumber {
			m.placeSide(r, move == keys.Right, count)
		} else if r.picks() {
			m.placeOn(r, map[bool]int{true: count, false: -count}[move == keys.Right])
		}
	case keys.Up, keys.Down:
		if move == keys.Up {
			count = -count
		}
		if r.picks() {
			m.placeOn(r, count*m.placeColumns(r))
			return nil
		}
		// Nothing to choose between, so it's on to the next setting.
		if m.placeMove(count); p.sel != r.id() {
			next, ok := p.row()
			switch {
			case ok && next.typed():
				// Its box would take the keys that go on past it, so the list
				// has them. With vim keys j goes on there.
				p.moving = p.moving || len(k) == 1
			case ok && !next.listsThemes() && next.kind != rowOpens:
				m.placeEnter()
			}
		}
		m.placeScroll()
	}
	return nil
}

// placeOn moves the keys by n of r's choices, when there's one there.
func (m *Model) placeOn(r settingRow, n int) {
	if to := m.settingsPage.on + n; to >= 0 && to < m.placeChoices(r) {
		m.settingsPage.on, m.settingsPage.mixed = to, false
	}
}

// placeChoices is how many choices r shows: a colour has another, typed.
func (m *Model) placeChoices(r settingRow) int {
	if r.kind == rowColour {
		return len(r.choices) + 1
	}
	return len(r.choices)
}

// placeAct is enter on setting r: it picks the choice the keys are on, or
// opens what its value is typed in.
func (m *Model) placeAct(r settingRow) {
	p := m.settingsPage
	v := p.now(r)
	defer func() {
		p.opened, p.leaving = p.typed(), false
		if a, ok := p.refusedText[r.id()]; ok && p.typing() { // so what was typed counts as not saved
			delete(p.refusedText, r.id())
			if a.box != nil {
				p.box = aboutBox(a.box.Value())
			} else {
				p.input = NewInput(a.input.Value(), m.set.Vim)
			}
		}
	}()
	switch r.kind {
	case rowChange:
		if c, ok := p.moveOf(r); ok && !c.Undone {
			p.inside = false
			m.placeUndo(c.ID)
		}
	case rowReset:
		m.placeReset()
	case rowColour:
		if p.on >= len(r.choices) {
			m.mixOpen(v.(string))
			p.mixed = true
			return
		}
		m.placePick(r, p.on)
	case rowChoice, rowBool:
		m.placePick(r, p.on)
	case rowNumber:
		p.input = NewInput(numberTyped(v), m.set.Vim)
	case rowText:
		text := v.(string)
		if hides(r, v) {
			text = ""
		}
		p.input = NewInput(text, m.set.Vim)
	case rowWords:
		p.input = NewInput(strings.Join(v.([]string), " "), m.set.Vim)
	case rowLong:
		p.box = aboutBox(v.(string))
	case rowShown:
		m.settingsEditFile()
	}
}

// What's said when one that spends the user's plan isn't turned on, as what it
// costs isn't all in view.
const (
	costUnread = "Not turned on: make the window bigger to read what it costs first"
	costFirst  = "Not turned on: press ⏎ to read what it costs first"
)

// placePick gives r its choice i. One that spends the user's plan is only turned
// on with what it costs in view.
func (m *Model) placePick(r settingRow, i int) {
	if r.costs && i < len(r.choices) && r.choices[i].value == true && !m.costShown() {
		m.notice = costUnread
		if !m.settingsPage.inside {
			m.notice = costFirst
		}
		return
	}
	if i < len(r.choices) && (r.misfit || m.settingsPage.inside && r.keeps() || r.choices[i].value != m.settingsPage.now(r)) {
		m.settingsSave(r, r.choices[i].value)
		soundChosen(r, r.choices[i].value)
	}
}

// soundChosen plays v when it's the sound chosen for notifications, so that
// the user hears it.
func soundChosen(r settingRow, v any) {
	if name, _ := v.(string); r.key == "notifications.sound" && name != "" && name != "off" {
		playSound(name)
	}
}

// placeSide is left or right on r, count times: the next choice that way,
// stopping at the ends, or a step, kept in bounds.
func (m *Model) placeSide(r settingRow, right bool, count int) {
	if r.id() == m.settingsPage.sel && !m.shutBox(fmt.Sprint("another choice ", right)) {
		return
	}
	v := m.settingsPage.now(r)
	if !right {
		count = -count
	}
	switch {
	case r.listsThemes():
	case r.picks():
		at := min(max(choiceAt(r, v)+count, 0), len(r.choices)-1)
		if at != choiceAt(r, v) || r.misfit {
			m.placePick(r, at)
		}
		if m.settingsPage.inside {
			m.settingsPage.on = at
		}
	case r.kind == rowNumber:
		if n := min(max(v.(int)+count*r.step, r.min), r.max); n != v.(int) || r.misfit {
			m.settingsSave(r, n)
		}
	}
}

// placeInputKey is a key in the text box of r.
func (m *Model) placeInputKey(r settingRow, k, text string) {
	p := m.settingsPage
	if r.kind == rowColour && m.mixKey(k) {
		return
	}
	switch p.input.Feed(k, text) {
	case Accepted:
		m.settingsTyped(r)
	case Cancelled:
		if m.mayLeave("esc") {
			p.input, p.leaving, p.said = nil, false, ""
			p.inside = !r.typed() // a colour's goes back to its choices
		}
	default:
		m.mixTyped(r)
	}
}

// placeBoxKey is a key in the text box of a few lines.
func (m *Model) placeBoxKey(r settingRow, k tea.KeyPressMsg) tea.Cmd {
	p := m.settingsPage
	switch k.String() {
	case "enter", "ctrl+m":
		m.projectTyped(r, strings.TrimSpace(p.box.Value()))
		return nil
	case "esc":
		if m.mayLeave("esc") {
			p.box, p.inside, p.leaving, p.said = nil, false, false, ""
		}
		return nil
	}
	_, cmd := p.box.Update(k)
	return cmd
}

// Paste goes in the open text box, or the finding line.
func (settingsPlace) Paste(m *Model, text string) tea.Cmd {
	p := m.settingsPage
	p.said, p.leaving, p.news = "", false, "" // it's as good as typing
	switch e := m.editorNow(); {
	case p.box != nil:
		p.box.Update(tea.PasteMsg{Content: text})
	case p.input != nil:
		p.input.Insert(text)
		if r, ok := p.row(); ok {
			m.mixTyped(r)
		}
	case p.inside && e != nil:
		e.Paste(m, text)
	case p.inside:
		if r, ok := p.row(); ok && r.typed() {
			m.placeAct(r)
			return settingsPlace{}.Paste(m, text)
		}
	default:
		one := strings.Join(strings.FieldsFunc(text, unicode.IsControl), " ")
		m.placeFind(func() { p.find.Insert(one) })
	}
	return nil
}

// mixing reports whether a colour is being chosen for r: typed in its box, or
// turned to on the dials under it. Each follows the other.
func (p *settingsPage) mixing(r settingRow) bool { return p.input != nil && r.kind == rowColour }

// Wheel scrolls the middle, and the selection comes along so that it stays in
// view. Over an editor's room it's the editor's.
func (settingsPlace) Wheel(m *Model, delta int) {
	p := m.settingsPage
	if p.aside {
		return
	}
	l, in := m.placeLayout(), m.openScope().Inner(m)
	if e := m.editorNow(); e != nil && within(l.detail, m.hover.x-in.X, m.hover.y-in.Y) {
		e.Wheel(m, delta)
		return
	}
	m.placeScrollBy(l, delta)
}

// placeScrollBy scrolls the list by delta lines, and selects one that shows.
func (m *Model) placeScrollBy(l placeLayout, delta int) {
	p := m.settingsPage
	if p.typing() || m.unsaved() != "" || l.list.H == 0 {
		return // a turn of the wheel is no answer about what's typed
	}
	top := max(min(p.top+delta, len(p.list)-l.list.H), 0)
	at := p.at(p.sel)
	step, from := 1, max(at, top)
	if from > top+l.list.H-1 {
		step, from = -1, top+l.list.H-1
	}
	for ; from >= top && from < min(top+l.list.H, len(p.list)); from += step {
		head := from // with its heading, which is always shown too
		for head > 0 && p.list[head-1].row < 0 {
			head--
		}
		if row := p.list[from].row; row >= 0 && head >= top {
			m.placeSelect(p.rows[row].id())
			break
		}
	}
	p.top = top
	m.placeScroll()
}

// Mouse is a press: on the finding line, a group, a setting or something in
// the selected one's room.
func (settingsPlace) Mouse(m *Model, e BlockMouse) tea.Cmd {
	p := m.settingsPage
	l := m.placeLayout()
	if p.aside {
		if hit, ok := m.placeStripHit(l.w, e.X, e.Y); ok && e.Kind == MousePress && e.Button == tea.MouseLeft {
			p.said = ""
			return hit.do(m)
		}
		return nil
	}
	if ed := m.editorNow(); ed != nil && within(l.editor(m), e.X, e.Y) {
		room := l.editor(m)
		p.entering = e.Kind == MousePress && !p.inside
		if p.entering {
			m.placeIntoBy("")
		}
		e.X, e.Y = e.X-room.X, e.Y-room.Y
		cmd := ed.Mouse(m, e)
		p.entering = false
		p.justType = p.justType || e.Kind == MousePress // so that no refused form comes back over it
		return cmd
	}
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	defer m.placeScroll()
	if hit, ok := m.placeHitAt(l, e.X, e.Y); ok {
		if p.kept, p.news = false, ""; !p.leaving {
			p.said = ""
		}
		cmd := hit.do(m)
		p.justType = true // so that no refused form comes back over what was clicked
		return cmd
	}
	return nil
}

// placeHit is something to click: cells of a line, and what a click does.
type placeHit struct {
	x, w int
	do   func(m *Model) tea.Cmd
}

// placeHitAt is what's to click at x, y of the place, its x from the place's
// left.
func (m *Model) placeHitAt(l placeLayout, x, y int) (placeHit, bool) {
	p := m.settingsPage
	switch {
	case y == 0 && p.finding() && x >= l.w-placeClearW:
		return placeHit{l.w - placeClearW, placeClearW, func(m *Model) tea.Cmd { m.placeGroup(m.settingsPage.group); return nil }}, true
	case !l.stacked && y == l.h-1:
		_, hits := m.placeLastLine(l.w)
		for _, h := range hits {
			if x >= h.x && x < h.x+h.w {
				return h, true
			}
		}
		return placeHit{}, false
	case y == l.list.Y+l.list.H && x >= l.list.X && x < l.list.X+l.list.W && !(l.stacked && p.inside) && m.placeMore(l) != "":
		return placeHit{l.list.X, l.list.W, func(m *Model) tea.Cmd {
			if m.mayLeave("more") {
				m.settingsPage.drop()
				m.placeGone()
				m.placeScrollBy(l, l.list.H)
			}
			return nil
		}}, true
	case y == 0:
		return placeHit{0, l.w, func(m *Model) tea.Cmd {
			if p := m.settingsPage; m.mayLeave("find") {
				p.drop()
				m.placeGone() // without what wasn't saved
			}
			return nil
		}}, true
	case within(l.groups, x, y):
		if g := m.placeGroupLines(l)[y-l.groups.Y]; g.group != "" {
			return placeHit{l.groups.X, l.groups.W, func(m *Model) tea.Cmd {
				m.placeGroup(g.group)
				return nil
			}}, true
		}
	case within(l.list, x, y):
		i := m.placeTop(l.list.H) + y - l.list.Y
		if i >= len(p.list) || p.list[i].row < 0 {
			return placeHit{}, false
		}
		r := p.rows[p.list[i].row]
		value := m.placeListValue(r)
		_, value = placeCells(r, value, l.list.W)
		wide := ansi.StringWidth(value)
		at := l.list.X + l.list.W - 1 - wide
		if wide > 0 && r.kind != rowFixed && x >= at && x < at+wide {
			if left := strings.HasPrefix(value, "‹") && x < at+2; left || strings.HasSuffix(value, "›") && x >= at+wide-2 {
				if !left {
					at += wide - 2
				}
				return placeHit{at, 2, func(m *Model) tea.Cmd { m.placeSide(r, !left, 1); return nil }}, true
			}
			return placeHit{at, wide, func(m *Model) tea.Cmd { return m.placeValueClick(r.id()) }}, true
		}
		return placeHit{l.list.X, max(l.list.W-1-wide, 1), func(m *Model) tea.Cmd {
			if r.key == olderKey || r.item == addItem {
				return m.placeValueClick(r.id()) // it isn't a setting to read about
			}
			if p := m.settingsPage; r.id() != p.sel {
				m.placeSelect(r.id())
			} else if !p.typing() && m.mayLeave("esc") {
				p.drop() // the keys come back to the list
				m.placeGone()
			}
			return nil
		}}, true
	case within(l.detail, x, y):
		d := m.placeDetail(l)
		if i := y - l.detail.Y; i < len(d.lines) {
			for _, h := range d.lines[i].hits {
				if h.x += l.detail.X; x >= h.x && x < h.x+h.w {
					return h, true
				}
			}
		}
	}
	return placeHit{}, false
}

// placeValueClick is a click on a setting's value in the list. One of two turns
// over. Any other is gone into, where every choice shows, so that nobody
// clicks through them to find one. So is one that spends the user's plan, until
// what it costs shows.
func (m *Model) placeValueClick(id string) tea.Cmd {
	p := m.settingsPage
	read := id == p.sel && m.costShown()
	if id == p.sel && p.typing() || !m.placeSelect(id) {
		return nil
	}
	r := m.rowNow()
	if r.costs && !read {
		return m.placeEnter()
	}
	if r.kind == rowBool || r.kind == rowChoice && len(r.choices) == 2 && !r.listsThemes() {
		m.placePick(r, 1-max(choiceAt(r, p.now(r)), 0))
		return nil
	}
	if r.item != "" { // which of its values it was on isn't known, so it's only gone into
		m.placeIntoBy("")
		return nil
	}
	return m.placeEnter()
}

// HoverAt is what a click at x, y would act on.
func (settingsPlace) HoverAt(m *Model, x, y int) hoverSpot {
	l := m.placeLayout()
	if m.settingsPage.aside {
		if h, ok := m.placeStripHit(l.w, x, y); ok {
			return rowSpot(h.x, y, h.w)
		}
		return hoverSpot{}
	}
	if e := m.editorNow(); e != nil && within(l.editor(m), x, y) {
		if e, ok := e.(placeHover); ok {
			room := l.editor(m)
			spot := e.Hover(m, x-room.X, y-room.Y)
			return spot.moved(room.X, room.Y)
		}
		return hoverSpot{}
	}
	if h, ok := m.placeHitAt(l, x, y); ok {
		return rowSpot(h.x, y, h.w)
	}
	return hoverSpot{}
}

// Hints are the bottom bar's buttons: what the keys do now.
func (settingsPlace) Hints(m *Model) []Hint {
	p := m.settingsPage
	r, ok := p.row()
	narrow := m.placeLayout().stacked
	undo := []Hint{}
	if c, ok := p.toUndo(); ok && p.canUndo(c) {
		undo = []Hint{{Key: "^z", Label: "undo", Press: "ctrl+z"}}
	}
	esc := Hint{Key: "esc", Label: "back", Press: "esc"}
	switch {
	case p.aside && !(p.inside && m.stripEditor() != nil):
		return append([]Hint{{Key: "←/→", Label: "change"}, {Key: "↑/↓", Label: "another setting"}, {Key: "space", Label: "bring settings back", Press: "space"}}, undo...)
	case p.mixing(r):
		return append([]Hint{{Key: "←/→", Label: strings.ToLower(dialNames[p.mix.on])}, {Key: "⇥", Label: "next dial", Press: "tab"}}, m.fieldTyping(p.input, "save")...)
	case p.box != nil:
		return slices.Insert(fieldHints("save"), 1, Hint{Key: "⇧⏎", Label: "new line", Press: "shift+enter"})
	case p.typing():
		return m.fieldTyping(p.input, "save")
	case p.inside && m.editorNow() != nil:
		out := m.editorNow().Hints(m)
		if !slices.ContainsFunc(out, func(h Hint) bool { return h.Key == "esc" || h.Key == escTwice }) {
			out = append(out, esc)
		}
		return out
	case p.inside && r.kind == rowChange:
		var out []Hint
		if c, ok := p.moveOf(r); ok && !c.Undone && !c.Hidden && p.canUndo(c) {
			out = []Hint{{Key: "⏎", Label: "undo this one", Press: "enter"}}
		}
		return append(out, Hint{Key: "g", Label: "go to the setting", Press: "g"}, esc)
	case p.inside && r.idle:
		return []Hint{esc}
	case p.inside && r.kind == rowReset:
		return []Hint{{Key: "⏎", Label: "put them all back", Press: "enter"}, esc}
	case p.inside && ok:
		var out []Hint
		switch {
		case p.stuck(r):
		case r.picks():
			out = []Hint{{Key: "⏎", Label: "use it", Press: "enter"}, {Key: "↑/↓", Label: "move"}}
		case r.kind == rowNumber:
			out = []Hint{{Key: "⏎", Label: "type it", Press: "enter"}, {Key: "←/→", Label: "change"}}
		case r.kind == rowShown:
			out = []Hint{{Key: "⏎", Label: "open settings.json", Press: "enter"}}
		case r.kind != rowFixed:
			out = []Hint{{Key: "⏎", Label: "type it", Press: "enter"}}
		}
		if m.uPutsBack(r) {
			out = append(out, Hint{Key: "u", Label: m.placeBack(r), Press: "u"})
		}
		if m.placeCanSee(r) && !p.mixed {
			out = append(out, Hint{Key: "space", Label: "see the window", Press: "space"})
		}
		return append(out, esc)
	}
	// A narrow bar leaves out what moves, for what can't be guessed.
	out := []Hint{{Key: "type", Label: "to find"}}
	if p.moving {
		out = []Hint{{Key: "i", Label: "type to find", Press: "i"}}
	}
	if !narrow {
		out = append(out, Hint{Key: map[bool]string{true: "j/k", false: "↑/↓"}[p.moving], Label: "move"})
	}
	if ok && r.item == "" && !r.listsThemes() && !p.stuck(r) && (r.picks() || r.kind == rowNumber) {
		out = append(out, Hint{Key: "←/→", Label: "change"})
	}
	var into []Hint
	if e, has := m.editorNow().(placeEntered); has {
		into = e.EnterHints(m)
	}
	if ok && into == nil {
		into = []Hint{{Key: "⏎", Label: "go into it", Press: "enter"}}
		if r.typed() {
			into[0].Label = "type it"
		}
	}
	out = append(out, into...)
	out = append(out, undo...)
	if !narrow {
		out = append(out, Hint{Key: "⇥", Label: "next group", Press: "tab"})
	}
	esc.Label = "close"
	if p.find.Value() != "" {
		esc.Label = "clear"
	}
	if m.set.Vim && !p.moving { // the first stops the typing
		esc.Key, esc.Press = escTwice, escTwice
	}
	return append(out, esc)
}

// escTwice is how a way out that takes two escs is said, and what a click on
// it presses.
const escTwice = "esc esc"

// escStops reports whether esc only stops the typing in in, as it does the
// first time with vim keys.
func (m *Model) escStops(in *Input) bool { return in != nil && m.set.Vim && !in.Normal() }

// escTyping is esc, the way out of in, as many presses as it takes now.
func (m *Model) escTyping(in *Input, esc Hint) Hint {
	if m.escStops(in) {
		esc.Key, esc.Press = escTwice, escTwice
	}
	return esc
}

// fieldTyping is fieldHints for in.
func (m *Model) fieldTyping(in *Input, do string) []Hint {
	hs := fieldHints(do)
	hs[len(hs)-1] = m.escTyping(in, hs[len(hs)-1])
	return hs
}

// placeBack is what putting r back is called.
func (m *Model) placeBack(r settingRow) string {
	switch {
	case r.project == "":
		return "use default"
	case r.usual == r.empty && r.usual != "":
		return "take it off"
	case r.key == "repo": // the main settings have none
		return "use that"
	}
	return "use main settings"
}

// stuck reports whether r can't be changed now, as settings.json, where it is,
// won't read. A project's own are in another file.
func (p *settingsPage) stuck(r settingRow) bool {
	return p.broken != nil && r.project == ""
}

// canPutBack reports whether putting r back would do anything.
func (m *Model) canPutBack(r settingRow) bool {
	return r.item == "" && !m.settingsPage.stuck(r) && (r.back || r.project == "" && (r.changed || r.wrong != ""))
}

// uPutsBack reports whether u puts r back: only where there's a list of choices,
// and not on a colour that's typed, or just was. Anywhere else somebody may think they're
// typing, and there's its button, or emptying its box.
func (m *Model) uPutsBack(r settingRow) bool {
	p := m.settingsPage
	return r.picks() && m.canPutBack(r) && !(p.inside && (p.mixed || r.kind == rowColour && p.on >= len(r.choices)))
}

// emptyPutsBack reports whether enter on nothing puts r back, which is so for
// one that can't be empty.
func (m *Model) emptyPutsBack(r settingRow) bool {
	if !m.canPutBack(r) || r.misfit || hides(r, m.settingsPage.now(r)) {
		return false
	}
	if r.project != "" {
		return r.key != "name" && r.key != "model" && r.kind != rowLong
	}
	return r.kind == rowNumber || r.kind == rowWords || r.empty == ""
}

// tabPutsBack reports whether tab puts r back. It does in the empty box of a
// project's setting that can be empty, where enter means that it's to have none.
func (m *Model) tabPutsBack(r settingRow) bool {
	p := m.settingsPage
	return p.typing() && r.project != "" && (r.key == "model" || r.kind == rowLong) && strings.TrimSpace(p.typed()) == "" && m.canPutBack(r)
}

// colourNames are what the short set of colours are called.
var colourNames = map[string]string{}

func init() {
	for i, name := range []string{"blue", "pink", "sand", "orange", "teal", "red", "mint", "lilac"} {
		colourNames[theme.RepoColours[i]] = name
	}
}
