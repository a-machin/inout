package app

// This file draws the settings place: where its parts go in the room it has,
// and what each line says. The mouse goes by the same lines (placekeys.go).

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/theme"
)

const (
	// placeWide is the least width with the three parts side by side. Under it
	// the selected setting is under the list.
	placeWide = 92
	// The groups' width, and with less room.
	placeGroupsW, placeGroupsNarrow = 20, 18
	// placeClear is the end of the finding line once something is typed.
	placeClear  = " × clear "
	placeClearW = 9
	// changedMark is before a setting that isn't at its default.
	changedMark = "*"
	// placeLeast is the narrowest room the settings are drawn in.
	placeLeast = 30
	// placeFillsLeast is the narrowest room beside the list for an editor that
	// fills it: the themes' colours fit in it, with what's wrong with one. Under
	// placeShort lines high it goes without the sentence over it.
	placeFillsLeast = 44
	placeShort      = 26
	// yoursMark is at the left of what's selected.
	yoursMark = "▎"
)

// placeLayout is where the parts go, from the place's top left.
type placeLayout struct {
	w, h                 int
	groups, list, detail Rect
	stacked              bool
}

// placeLayout is where they go now.
func (m *Model) placeLayout() placeLayout {
	in := m.openScope().Inner(m)
	in.W = max(in.W, placeLeast) // less than that says so instead
	l := placeLayout{w: in.W, h: in.H}
	body := Rect{Y: 2, H: max(in.H-2, 1)}
	l.groups = Rect{Y: body.Y, W: placeGroupsW, H: body.H}
	if in.W >= placeWide {
		body.H = max(body.H-2, 1) // the last line, and the rule over it
		l.groups.H = body.H
		list := min(53, (in.W-placeGroupsW-2)/2)
		if e, ok := m.editorNow().(placeFills); ok && e.Fills() && m.settingsPage.inside {
			list = min(list, in.W-placeGroupsW-2-placeFillsLeast)
		}
		l.list = Rect{X: placeGroupsW + 1, Y: body.Y, W: list, H: body.H}
		x := l.list.X + list + 1
		l.detail = Rect{X: x, Y: body.Y, W: in.W - x, H: body.H}
		return l
	}
	l.stacked = true
	l.groups.W = placeGroupsNarrow
	x := l.groups.W + 1
	if m.settingsPage.inside { // which has all the room there is
		l.list = Rect{X: x, Y: body.Y, W: in.W - x}
		l.detail = Rect{X: x, Y: body.Y, W: in.W - x, H: body.H}
		return l
	}
	under := max((body.H-1)/2, 0)
	l.list = Rect{X: x, Y: body.Y, W: in.W - x, H: body.H - under - 1}
	l.detail = Rect{X: x, Y: l.list.Y + l.list.H + 1, W: in.W - x, H: under}
	return l
}

// editor is the room of the selected setting's editor.
func (l placeLayout) editor(m *Model) Rect {
	at := min(m.placeDetail(l).room, l.detail.H)
	return Rect{X: l.detail.X + 1, Y: l.detail.Y + at, W: max(l.detail.W-2, 0), H: l.detail.H - at}
}

// placeTop is the first line in the middle that's drawn, h of them at once:
// the nearest to where it was that has the selected row in view, and what's
// over it.
func (m *Model) placeTop(h int) int {
	p := m.settingsPage
	if h <= 0 {
		return p.top
	}
	at := p.at(p.sel)
	head := at
	for head > 0 && p.list[head-1].row < 0 {
		head--
	}
	top := p.top
	if at >= 0 {
		top = max(min(top, head), at-h+1)
	}
	return max(min(top, len(p.list)-h), 0)
}

// placeScroll keeps where that is.
func (m *Model) placeScroll() {
	if m.placeShowing() {
		m.settingsPage.top = m.placeTop(m.placeLayout().list.H)
	}
}

// placeGroupLine is a line of the groups: one of them, a heading, or a gap.
type placeGroupLine struct{ group, heading string }

// placeGroupLines is the groups' lines, as many as there's room for. Short of
// room the gaps and the heading go, then what's far from the one showing.
func (m *Model) placeGroupLines(l placeLayout) []placeGroupLine {
	groups := m.settingsPage.groups()
	var out []placeGroupLine
	if len(groups)+3 <= l.groups.H && !l.stacked {
		for _, g := range groups {
			if g == groupProject {
				out = append(out, placeGroupLine{}, placeGroupLine{heading: "THIS PROJECT"})
			}
			if out = append(out, placeGroupLine{group: g}); g == groupChanged {
				out = append(out, placeGroupLine{})
			}
		}
	} else {
		top := max(min(slices.Index(groups, m.settingsPage.group)-l.groups.H+1, len(groups)-l.groups.H), 0)
		for _, g := range groups[top:min(top+l.groups.H, len(groups))] {
			out = append(out, placeGroupLine{group: g})
		}
	}
	for len(out) < l.groups.H {
		out = append(out, placeGroupLine{})
	}
	return out
}

func (settingsPlace) View(m *Model, w, h int) string {
	if m.settingsPage.aside {
		return m.placeStripView(w, h)
	}
	if w < placeLeast {
		return boxed(ansi.Wrap("Make the window bigger to see the settings.", max(w, 1), ""), w, h)
	}
	l, p, t := m.placeLayout(), m.settingsPage, m.theme
	line := lipgloss.NewStyle().Foreground(t.Border)
	rows := []string{m.placeFindLine(l.w), line.Render(strings.Repeat(t.Edge.Top, l.w))}
	bar := line.Render(t.Edge.Left)
	groups, top, detail := m.placeGroupLines(l), m.placeTop(l.list.H), m.placeDetail(l)
	var editor []string
	if e := m.editorNow(); e != nil {
		r := l.editor(m)
		editor = strings.Split(boxed(e.View(m, r.W, r.H), r.W, r.H), "\n")
		if row, ok := p.row(); ok && !l.stacked {
			m.rightTip(row, editor, r.W)
		}
	}
	list := func(y int) string {
		if i := top + y; i < len(p.list) {
			return m.placeListLine(p.list[i], l.list.W)
		}
		if len(p.list) == 0 && y == 0 {
			why := "Everything is as InOut comes."
			if p.finding() {
				why = cmp.Or(p.noKey, "No setting is like that.")
			}
			return fitStyled(lipgloss.NewStyle().Foreground(t.Muted).Render("  "+why), l.list.W, lipgloss.NewStyle())
		}
		return strings.Repeat(" ", l.list.W)
	}
	right := func(y int) string {
		if i := y - detail.room; editor != nil && i >= 0 && i < len(editor) {
			return " " + editor[i] + " "
		}
		if y < len(detail.lines) {
			return cut(detail.lines[y].text, l.detail.W)
		}
		return strings.Repeat(" ", l.detail.W)
	}
	for y := range l.groups.H {
		row := m.placeGroupRow(groups[y], l.groups.W) + bar
		switch {
		case !l.stacked:
			row += list(y) + bar + right(y)
		case p.inside:
			row += right(y)
		case y < l.list.H:
			row += list(y)
		case y == l.list.H:
			row += m.placeUnderList(l)
		default:
			row += right(y - l.list.H - 1)
		}
		rows = append(rows, row)
	}
	if !l.stacked {
		last, _ := m.placeLastLine(l.w)
		rows = append(rows, line.Render(strings.Repeat(t.Edge.Top, l.list.X))+m.placeUnderList(l)+line.Render(strings.Repeat(t.Edge.Top, max(l.w-l.list.X-l.list.W, 0))), last)
	}
	return strings.Join(rows, "\n")
}

// placeMore says how many lines are under those of the list that show, "" for
// none.
func (m *Model) placeMore(l placeLayout) string {
	if n := len(m.settingsPage.list) - m.placeTop(l.list.H) - l.list.H; n > 0 && l.list.H > 0 {
		return " " + strconv.Itoa(n) + " more "
	}
	return ""
}

// placeUnderList is the rule under the list, with placeMore in it.
func (m *Model) placeUnderList(l placeLayout) string {
	t, more := m.theme, m.placeMore(l)
	line := lipgloss.NewStyle().Foreground(t.Border)
	return line.Render(strings.Repeat(t.Edge.Top, max(l.list.W-ansi.StringWidth(more)-1, 0))) + line.Foreground(t.Muted).Render(more) + line.Render(t.Edge.Top)
}

// placeFindLine is what's typed to find a setting, or what to do there.
func (m *Model) placeFindLine(w int) string {
	p, t := m.settingsPage, m.theme
	muted := lipgloss.NewStyle().Foreground(t.Muted)
	if p.find.Value() == "" {
		say := "Find a setting: type sound, dark, ping, a key…"
		return fitStyled(muted.Render(" ⌕ "+say), w, lipgloss.NewStyle())
	}
	shown, _ := settingsInputView(p.find, max(w-3-placeClearW, 1))
	left := lipgloss.NewStyle().Foreground(t.Focus).Render(" ⌕ ") + lipgloss.NewStyle().Foreground(t.Text).Render(shown)
	return fitStyled(left, w-placeClearW, lipgloss.NewStyle()) + muted.Render(placeClear)
}

// placeGroupRow is a line of the groups, w cells wide.
func (m *Model) placeGroupRow(g placeGroupLine, w int) string {
	p, t := m.settingsPage, m.theme
	base := lipgloss.NewStyle()
	switch {
	case g.heading != "":
		return fitStyled(base.Foreground(t.Muted).Bold(true).Render(" "+g.heading), w, base)
	case g.group == "":
		return strings.Repeat(" ", w)
	}
	name, mark := g.group, " "
	text := base.Foreground(t.Text)
	if g.group == p.group && !p.finding() {
		base = base.Background(t.Open)
		text, mark = base.Foreground(t.Focus).Bold(true), yoursMark
	}
	if p.finding() && !slices.ContainsFunc(p.list, func(l placeLine) bool { return l.row >= 0 && groupOf(p.rows[l.row]) == g.group }) {
		text = base.Foreground(t.Muted)
	}
	left := base.Foreground(t.Focus).Render(mark)
	if g.group == groupProject {
		name = cleanWhole(m.projectName(p.here))
		if c := m.projectColour(p.here); c != nil {
			left += base.Foreground(c).Render(projectMark) + base.Render(" ")
		}
	}
	count := ""
	if n := p.changedIn(g.group); n > 0 {
		count = changedMark + strconv.Itoa(n) + " "
	}
	room := w - ansi.StringWidth(left) - ansi.StringWidth(count) - 1
	left += text.Render(ansi.Truncate(name, max(room, 1), "…"))
	return fitStyled(left, w-ansi.StringWidth(count), base) + base.Foreground(t.Muted).Render(count)
}

// placeListLine is a line of the middle, w cells wide: a setting has its mark,
// its name and its value.
func (m *Model) placeListLine(line placeLine, w int) string {
	p, t := m.settingsPage, m.theme
	base := lipgloss.NewStyle()
	if line.note != "" {
		say := " " + line.note
		if first, _, more := strings.Cut(say, ". "); more && ansi.StringWidth(say) > w {
			say = first
		}
		return fitStyled(base.Foreground(t.Muted).Render(ansi.Truncate(say, w, "…")), w, base)
	}
	if line.row < 0 {
		heading := line.heading
		if heading == groupProject {
			heading = cleanWhole(m.projectName(p.here))
		}
		heading, columns, _ := strings.Cut(heading, "\t")
		bold := base.Foreground(t.Muted).Bold(true)
		if room := w - ansi.StringWidth(columns) - 1; columns != "" && room > ansi.StringWidth(heading)+2 {
			return bold.Render(fit(" "+strings.ToUpper(heading), room)+columns) + base.Render(" ")
		}
		return fitStyled(bold.Render(" "+strings.ToUpper(heading)), w, base)
	}
	r := p.rows[line.row]
	on := r.id() == p.sel
	if p.finding() || p.group == groupChanged {
		r.label += r.whose()
	}
	left := " "
	if on {
		base = base.Background(t.Selected)
		if left = yoursMark; p.inside {
			left = " " // the keys are at the right
		}
	}
	mark := base.Render(" ")
	if r.wrong != "" {
		mark = base.Foreground(t.Red).Render("!")
	} else if r.changed {
		mark = base.Foreground(t.Focus).Render(changedMark)
	}
	text, value := base.Foreground(t.Text), base.Foreground(t.Muted)
	if r.changed {
		value = text.Bold(true)
	}
	name, say := placeCells(r, m.placeListValue(r), w)
	gap := max(w-4-ansi.StringWidth(name)-ansi.StringWidth(say), 0)
	out := base.Foreground(t.Focus).Render(left) + mark + base.Render(" ") + text.Render(name) + base.Render(strings.Repeat(" ", gap))
	if ink := m.placeInk(r); ink != nil {
		value = base.Foreground(ink)
	}
	return fitStyled(out+value.Render(say), w, base)
}

// whose says what an editor's row is of, where its heading isn't above it: a
// project's or a model's name alone doesn't.
func (r settingRow) whose() string {
	switch {
	case r.item == "" || r.item == addItem:
	case r.key == "contextWindows":
		return " · size"
	case r.key == "standingProjects":
		return " · always there"
	case r.key == "plugins" && r.heading != r.label:
		return " · " + r.heading
	}
	return ""
}

// placeCells is r's name and its value, say, as they fit in a line w wide. The
// value ends a cell before the line does.
func placeCells(r settingRow, say string, w int) (name, value string) {
	most := max(w-14, w*3/5)
	if r.item != "" { // what's at the right of an editor's rows is in columns
		if ansi.StringWidth(r.label) > w-6-ansi.StringWidth(say) { // a long name needs their gap
			say = strings.Join(strings.Fields(say), "  ")
		}
		most = max(w-6-ansi.StringWidth(say), w/3)
	}
	name = ansi.Truncate(r.label, most, "…")
	room := w - 6 - ansi.StringWidth(name)
	if room < 1 {
		return name, ""
	}
	if in, ok := strings.CutSuffix(say, " ›"); ok && ansi.StringWidth(say) > room && room > 4 {
		return name, r.fit(in, room-2) + " ›" // the arrow is there to click
	}
	return name, r.fit(say, room)
}

// placeListValue is the value of r as its line has it: the selected one's is
// between ‹ and › when left and right change it.
func (m *Model) placeListValue(r settingRow) string {
	p, say := m.settingsPage, m.placeValue(r)
	if r.listsThemes() {
		return say + " ›"
	}
	if r.id() == p.sel && !p.inside && r.item == "" && !p.stuck(r) && (r.picks() || r.kind == rowNumber) {
		return "‹ " + say + " ›"
	}
	return say
}

// placeInk is the colour of a colour's words, nil for any other setting.
func (m *Model) placeInk(r settingRow) (c interface{ RGBA() (r, g, b, a uint32) }) {
	if hex, _ := r.value.(string); r.kind == rowColour && hex != "" {
		return m.inks.of(m.theme, hex).fg
	}
	return nil
}

// placeValue is what r is now, in words.
func (m *Model) placeValue(r settingRow) string {
	if r.item != "" || r.kind == rowChange {
		return r.shows
	}
	if r.kind == rowReset {
		return ""
	}
	if r.misfit {
		return hiddenText
	}
	v := m.settingsPage.now(r)
	if r.kind == rowShown {
		n, _ := v.(int)
		return numberWords(r, n)
	}
	if text, ok := v.(string); ok && r.kind == rowLong && text != "" && !hides(r, text) {
		return cleanWhole(text)
	}
	if text, ok := v.(string); ok && r.kind == rowKey {
		return shortKey(text) // as the shortcuts under it are drawn
	}
	return m.settingWords(r, v)
}

// detailLine is a line about the selected setting, and what's to click on it.
type detailLine struct {
	text string
	hits []placeHit
}

// placeDetail is what's said of the selected setting.
type placeDetail struct {
	lines []detailLine
	room  int // the line its editor starts at
	said  int // the line after what the setting is about, 0 when that's cut
	// Where the cursor is while something is typed.
	x, y   int
	cursor bool
}

// choiceCells is how r's choices go in w cells: how many side by side, and how
// wide each is.
func choiceCells(r settingRow, w int) (columns, cell int) {
	for _, c := range r.choices {
		cell = max(cell, ansi.StringWidth(c.label)+4)
	}
	if r.kind == rowColour {
		cell = max(cell, len(anotherColour)+4)
	}
	if len(r.choices) <= 4 && r.kind != rowColour {
		return 1, min(cell, w)
	}
	return max(w/max(cell, 1), 1), min(cell, w)
}

// placeColumns is how many of r's choices are side by side.
func (m *Model) placeColumns(r settingRow) int {
	columns, _ := choiceCells(r, m.placeLayout().detail.W-2)
	return columns
}

// anotherColour is a colour's last choice.
const anotherColour = "another colour"

// placeSays is something said over an editor: in full first, and then shorter.
type placeSays struct {
	ways  []string
	style lipgloss.Style
}

// placeOver is lines, the first head of them over what's in says, in most
// lines. What's said gives way before the editor does, but each keeps a line:
// with too few for that the setting's name goes, and then what was said first.
// It's lines as they were when nothing would do.
func placeOver(lines []detailLine, head int, says []placeSays, w, most int) []detailLine {
	if len(says) == 0 {
		return lines
	}
	if most <= head {
		head-- // the name, which is the last of them
	}
	left := most - head
	if left < 1 {
		return lines
	}
	out := slices.Clone(lines[:head])
	says = says[max(len(says)-left, 0):]
	for i, s := range says {
		room := left - (len(says) - 1 - i)
		var in []string
		for _, way := range s.ways {
			if in = strings.Split(ansi.Wrap(way, w, ""), "\n"); len(in) <= room {
				break
			}
		}
		if len(in) > room {
			in = append(in[:room-1], ansi.Truncate(strings.Join(in[room-1:], " "), w, "…"))
		}
		for _, one := range in {
			out = append(out, detailLine{text: " " + s.style.Render(one)})
		}
		left -= len(in)
	}
	return out
}

// placeDetail works out the lines about the selected setting.
func (m *Model) placeDetail(l placeLayout) (d placeDetail) {
	p, t := m.settingsPage, m.theme
	r, ok := p.row()
	w := l.detail.W - 2
	if !ok || w < 8 {
		return d
	}
	plain := lipgloss.NewStyle()
	text, muted, red := plain.Foreground(t.Text), plain.Foreground(t.Muted), plain.Foreground(t.Red)
	add := func(s string, hits ...placeHit) { d.lines = append(d.lines, detailLine{" " + s, hits}) }
	wrapped := func(s string, style lipgloss.Style) {
		for _, one := range strings.Split(ansi.Wrap(s, w, ""), "\n") {
			add(style.Render(one))
		}
	}
	gap := func() {
		if n := len(d.lines); !l.stacked && n > 0 && ansi.StringWidth(strings.TrimSpace(ansi.Strip(d.lines[n-1].text))) > 0 {
			add("")
		}
	}
	button := func(at int, label string, do func(m *Model) tea.Cmd) (string, placeHit) {
		label = " " + label + " "
		return plain.Background(t.Button).Foreground(t.Text).Render(label), placeHit{at + 1, ansi.StringWidth(label), do}
	}

	if l.stacked && p.inside {
		back := "‹ " + groupProject
		if g := p.group; p.finding() {
			back = "‹ What you found"
		} else if g != groupProject {
			back = "‹ " + g
		}
		add(plain.Foreground(t.Focus).Render(back), placeHit{1, ansi.StringWidth(back), func(m *Model) tea.Cmd {
			if m.mayLeave("esc") {
				m.settingsPage.drop()
				m.placeGone() // without what wasn't saved
			}
			return nil
		}})
	}

	// Its name.
	base := plain
	if p.inside {
		base = base.Background(t.Selected)
	}
	tag := ""
	if r.changed {
		if tag = changedMark + " changed "; r.project != "" {
			tag = changedMark + " its own "
		}
	}
	mark := " "
	if p.inside {
		mark = yoursMark
	}
	name := base.Foreground(t.Focus).Render(mark) + base.Foreground(t.Text).Bold(true).Render(ansi.Truncate(r.label, max(w-len(tag)-1, 1), "…"))
	d.lines = append(d.lines, detailLine{text: fitStyled(name, l.detail.W-len(tag), base) + base.Foreground(t.Focus).Render(tag)})

	head := len(d.lines)
	const openIt = " Choose \"Open settings.json\" at the top of any group to fix it."
	if p.broken != nil {
		wrapped(settingsUnreadable(p.broken)+openIt, red)
	}
	say := func() {
		if p.said == "" {
			return
		}
		gap()
		if p.kept {
			wrapped(p.said, text)
		} else {
			wrapped(p.said, red)
		}
	}
	switch r.kind {
	case rowChange:
		if c, ok := p.moveOf(r); ok {
			m.changeDetail(c, w, add, wrapped, gap, button)
		}
		say()
		return d
	case rowReset:
		wrapped(r.about, muted)
		gap()
		if !r.idle {
			b, hit := button(0, "Put them all back", func(m *Model) tea.Cmd { m.placeReset(); return nil })
			add(b, hit)
		}
		say()
		return d
	}
	if e := m.editorNow(); e != nil {
		if r.wrong != "" { // first, as a small window can cut what's under it
			wrapped(r.wrong, red)
		}
		if f, ok := e.(placeFills); !ok || !f.Fills() || !p.inside || !l.stacked && l.detail.H >= placeShort {
			wrapped(r.about, muted)
		}
		say()
		gap()
		if n, ok := e.(placeNeeds); ok && p.inside && l.detail.H-len(d.lines) < n.Needs() {
			var says []placeSays
			if p.broken != nil {
				why := settingsUnreadable(p.broken)
				says = append(says, placeSays{[]string{why + openIt, why, "settings.json: " + strings.TrimPrefix(why, unreadableSettings)}, red})
			}
			if r.wrong != "" {
				says = append(says, placeSays{[]string{r.wrong}, red})
			}
			if p.said != "" && p.kept {
				says = append(says, placeSays{[]string{p.said}, text})
			} else if p.said != "" {
				says = append(says, placeSays{[]string{p.said}, red})
			}
			d.lines = placeOver(d.lines, head, says, w, l.detail.H-n.Needs())
		}
		d.room = len(d.lines)
		return d
	}
	says := r.about
	if more := m.saysMore(r); more != "" {
		says += " " + more
	}
	about := strings.Split(ansi.Wrap(says, w, ""), "\n")
	if why := m.idleWhy(r); why != "" && p.at(p.sel) >= 0 {
		wrapped(why, text.Bold(true))
	}
	trimmed := false
	brief := l.stacked && !p.inside // the value and the default have to be seen under it
	if most := max(l.detail.H-len(d.lines)-3, 1); brief && len(about) > most {
		trimmed = true
		about = append(about[:most-1], ansi.Truncate(strings.Join(about[most-1:], " "), w, "…"))
	}
	for _, one := range about {
		add(muted.Render(one))
	}
	if !trimmed {
		d.said = len(d.lines)
	}
	gap()

	// What it is, and how it's changed.
	switch v := p.now(r); {
	case p.box != nil:
		p.box.SetMaxLines(max(min(l.detail.H-len(d.lines)-2, 6), 1))
		d.y = len(d.lines)
		for _, one := range strings.Split(ansi.Strip(p.box.View(w)), "\n") {
			add(text.Render(one))
		}
		gap()
		b, hit := button(0, "Save", func(m *Model) tea.Cmd {
			m.projectTyped(r, strings.TrimSpace(p.box.Value()))
			m.typedAway() // the box went as they asked
			return nil
		})
		add(b, hit)
		if m.tabPutsBack(r) {
			wrapped("With nothing typed, enter leaves it empty, and tab takes it off, so that an agent can write one.", muted)
		}
	case p.input != nil:
		shown, at := settingsInputView(p.input, w-2)
		d.x, d.y, d.cursor = at+3, len(d.lines), true
		row := plain.Foreground(t.Focus).Render("› ") + text.Render(shown)
		if tag := "normal"; m.set.Vim && p.input.Normal() && ansi.StringWidth(shown)+len(tag)+4 <= w {
			row = fitStyled(row, w-len(tag), plain) + muted.Render(tag)
		}
		add(row)
		if hides(r, v) {
			wrapped("Type a new one, or esc to keep the one you have.", muted)
		}
		if r.usual != "" && p.input.Value() == "" && m.emptyPutsBack(r) {
			wrapped("With nothing typed, enter puts it back to "+r.usual+".", muted)
		} else if m.tabPutsBack(r) {
			wrapped("With nothing typed, enter leaves it to the agent, and tab goes back to "+r.usual+".", muted)
		}
		if p.mixing(r) {
			for i, dial := range p.mix.rows(t, w) {
				add(dial, placeHit{1, w, func(m *Model) tea.Cmd { return nil }})
				d.lines[len(d.lines)-1].hits = dialHits(i)
			}
			if p.mixLike != "" {
				wrapped("Looks like the theme's colour for \""+p.mixLike+"\".", muted)
			}
		}
	case r.picks():
		columns, cell := choiceCells(r, w)
		cur := choiceAt(r, v)
		if r.misfit {
			cur = -1
		}
		if n := m.placeChoices(r); brief && len(d.lines)+(n+columns-1)/columns+1 > l.detail.H {
			now := "◉ " + m.placeValue(r)
			more := " · " + strconv.Itoa(len(r.choices)-1) + " others, ⏎ to see them"
			add(plain.Foreground(t.Focus).Bold(true).Render(now)+muted.Render(more), placeHit{1, ansi.StringWidth(now + more), (*Model).placeEnter})
			break
		}
		for at := 0; at < m.placeChoices(r); at += columns {
			row, hits := "", []placeHit(nil)
			for i := at; i < min(at+columns, m.placeChoices(r)); i++ {
				style, dot := plain.Foreground(t.Text), "○ "
				if i == cur {
					style, dot = plain.Foreground(t.Focus).Bold(true), "◉ "
				}
				label := anotherColour
				if i < len(r.choices) {
					label = r.choices[i].label
				} else {
					dot = "+ "
				}
				words := style
				if hex := choiceHex(r, i); hex != "" {
					words = words.Foreground(m.inks.of(t, hex).fg)
				}
				if p.inside && i == p.on {
					style, words = style.Background(t.Selected), words.Background(t.Selected)
				}
				one := style.Render(dot) + words.Render(ansi.Truncate(label, cell-2, "…"))
				hits = append(hits, placeHit{ansi.StringWidth(row) + 1, ansi.StringWidth(one), func(m *Model) tea.Cmd { return m.placeChoose(i) }})
				row += fitStyled(one, cell, plain)
			}
			add(row, hits...)
		}
	case p.stuck(r) && (r.kind == rowNumber || r.kind != rowOpens && r.kind != rowShown):
		wrapped(m.placeValue(r), text)
	case r.kind == rowNumber:
		at := ansi.StringWidth(m.placeValue(r))
		less, more := func(m *Model) tea.Cmd { m.placeSide(r, false, 1); return nil }, func(m *Model) tea.Cmd { m.placeSide(r, true, 1); return nil }
		b, hit := button(at+6, "Type it", (*Model).placeType)
		add(plain.Foreground(t.Focus).Render("‹ ")+text.Bold(true).Render(m.placeValue(r))+plain.Foreground(t.Focus).Render(" ›")+"  "+b,
			placeHit{1, 2, less}, placeHit{at + 3, 2, more}, hit)
	case r.kind == rowOpens:
		b, hit := button(0, "Open", (*Model).placeEnter)
		add(b, hit)
	case r.kind == rowFixed:
		wrapped(m.placeValue(r), text)
	default:
		label := map[rowKind]string{rowShown: "Open settings.json"}[r.kind]
		if label == "" {
			label = "Change it"
		}
		value := m.placeValue(r)
		if r.kind == rowLong {
			if own, _ := v.(string); own != "" && !brief {
				for _, line := range strings.Split(own, "\n") { // as it was typed
					wrapped(cleanWhole(line), text)
				}
			} else {
				wrapped(value, text)
			}
			b, hit := button(0, label, (*Model).placeType)
			add(b, hit)
			break
		}
		value = r.fit(value, max(w-ansi.StringWidth(label)-4, 1))
		b, hit := button(ansi.StringWidth(value)+2, label, (*Model).placeType)
		add(text.Render(value)+"  "+b, hit)
	}
	if r.plugin != "" && r.kind == rowText && (!r.declared.Shown || hides(r, p.now(r))) {
		wrapped("InOut doesn't keep the old one, so a change to this can't be undone.", muted)
	}
	// Under the buttons there when there's room, so that the second click of
	// one that asks first is where the first was.
	below := p.leaving && l.detail.H >= 16
	if !below {
		say()
	}
	gap()
	if r.wrong != "" {
		wrapped(r.wrong, red)
	}

	// What it was, is usually, and when a change counts.
	fact := func(name, value string, more string, hits ...placeHit) {
		add(muted.Render(ansi.Truncate(name+strings.Repeat(" ", max(placeFactW-len(name), 1)), placeFactW, ""))+text.Render(ansi.Truncate(value, max(w-placeFactW-ansi.StringWidth(more), 1), "…"))+more, hits...)
	}
	usually, back := "Default", upperFirst(m.placeBack(r))
	if r.project != "" {
		usually = "Without it"
	}
	if was := m.placeBefore(r); was != "" && !l.stacked && was != r.usual && !(was == asMain && m.canPutBack(r)) {
		fact("Before", was, "")
	}
	switch {
	case m.canPutBack(r):
		if !l.stacked && placeFactW+ansi.StringWidth(r.usual)+len(back)+4 > w { // the button goes under it
			fact(usually, r.usual, "")
			b, hit := button(placeFactW, back, func(m *Model) tea.Cmd { m.settingsBack(); return nil })
			add(strings.Repeat(" ", placeFactW)+b, hit)
			break
		}
		value := ansi.Truncate(r.usual, max(w-placeFactW-len(back)-4, 1), "…")
		b, hit := button(placeFactW+ansi.StringWidth(value)+2, back, func(m *Model) tea.Cmd { m.settingsBack(); return nil })
		fact(usually, value, "  "+b, hit)
	case r.usual != "":
		fact(usually, r.usual, "")
	}
	if r.when != "" {
		fact("Takes effect", r.when, "")
	}
	if r.source != "" {
		wrapped(r.source, muted)
		if r.key == "colour" && r.changed && !l.stacked {
			wrapped("The main settings have no colour.", muted)
		}
	}
	if below {
		say()
	}
	if draw := placePreviews[r.key]; draw != nil && r.project == "" && !p.typing() {
		v := p.now(r)
		if p.inside && p.on < len(r.choices) {
			v = r.choices[p.on].value // the one the keys are on, before it's chosen
		}
		if lines := draw(m, v, w); len(d.lines)+len(lines)+3 <= l.detail.H {
			gap()
			add(muted.Bold(true).Render("WHAT YOU'LL SEE"))
			for _, one := range lines {
				add(cut(one, w))
			}
		}
	}
	// What it's called in the file, on the last line.
	if at := l.detail.H - 1; at > len(d.lines) && !l.stacked && r.kind != rowOpens && r.key != "name" && r.key != "repo" {
		spare := at - len(d.lines)
		for len(d.lines) < at {
			add("")
		}
		if say := rightWay(r); say != "" && spare >= 2 && ansi.StringWidth(say) <= w {
			d.lines = d.lines[:at-1]
			add(muted.Render(say))
		}
		in := "In settings.json: "
		if r.project != "" {
			in = "In this project's settings.json: "
		}
		in = ansi.Truncate(in+r.fileKey(), w, "…")
		add(muted.Render(in), placeHit{1, ansi.StringWidth(in), func(m *Model) tea.Cmd { m.settingsEditFile(); return nil }})
	}
	return d
}

// placeFactW is the width of the names of what's said under a setting.
const placeFactW = 14

// choiceHex is the colour of r's choice i, "" when it has none.
func choiceHex(r settingRow, i int) string {
	if r.kind != rowColour || i >= len(r.choices) {
		return ""
	}
	hex, _ := r.choices[i].value.(string)
	return hex
}

// dialHits is a colour's dial i, which a click turns to where it was.
func dialHits(i int) []placeHit {
	var out []placeHit
	for c := range dialCells {
		out = append(out, placeHit{dialLabelW + 1 + c, 1, func(m *Model) tea.Cmd {
			m.settingsPage.mix.put(i, c)
			m.mixTurned()
			return nil
		}})
	}
	return out
}

// placeChoose is a click on the selected setting's choice i.
func (m *Model) placeChoose(i int) tea.Cmd {
	p := m.settingsPage
	if r, ok := p.row(); ok {
		unread := r.costs && !m.costShown()
		m.placeEnter()
		p.on = i
		if unread && m.costShown() {
			return nil // it shows now: the next one chooses
		}
		m.placeAct(r)
	}
	return nil
}

// costShown reports whether all that the selected setting says of itself, what
// it costs among it, is in view.
func (m *Model) costShown() bool {
	l := m.placeLayout()
	d := m.placeDetail(l)
	return d.said > 0 && d.said <= l.detail.H
}

// placeType is a click on the button that opens what a setting is typed in.
func (m *Model) placeType() tea.Cmd {
	if r, ok := m.settingsPage.row(); ok {
		if m.placeEnter(); !m.settingsPage.typing() {
			m.placeAct(r)
		}
	}
	return nil
}

// placeStripHit is what's to click at x, y of the strip.
func (m *Model) placeStripHit(w, x, y int) (placeHit, bool) {
	if e := m.stripEditor(); e != nil && m.settingsPage.inside {
		return e.StripHit(m, w, x, y)
	}
	if r, ok := m.settingsPage.row(); ok && y == 1 {
		for _, c := range m.placeStripChoices(r, w) {
			if x >= c.x && x < c.x+c.w {
				return c.placeHit, true
			}
		}
	}
	return placeHit{}, false
}

// numberTyped is a number as it's typed.
func numberTyped(v any) string {
	n, _ := v.(int)
	return strconv.Itoa(n)
}

// Cursor is in the text box, or in the finding line while letters go there.
func (settingsPlace) Cursor(m *Model) (x, y int, ok bool) {
	p, l := m.settingsPage, m.placeLayout()
	switch e := m.editorNow(); {
	case p.inside && e != nil:
		r := l.editor(m)
		x, y, ok = e.Cursor(m)
		return r.X + x, r.Y + y, ok && x < r.W && y < r.H
	case p.input != nil:
		d := m.placeDetail(l)
		return l.detail.X + d.x, l.detail.Y + d.y, d.cursor && d.y < l.detail.H
	case p.inside || p.box != nil || p.moving || p.aside:
		return 0, 0, false
	}
	_, at := settingsInputView(p.find, max(l.w-3-placeClearW, 1))
	return 3 + at, 0, true
}

// colourWord is what a colour of the short set is called with its square, or
// its own #rrggbb.
func colourWord(hex string) string {
	for _, c := range theme.RepoColours {
		if strings.EqualFold(c, hex) {
			return "■ " + colourNames[c]
		}
	}
	return "■ " + hex
}
