package app

// This file is a project's saved commands in the window: the list as the server
// last gave it, their rows in the palette, and the form one's blanks are filled
// in. saveform.go is the form one is saved or changed with.

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/savedcommands"
	"github.com/AaronMachin/inout/internal/shelltext"
	"github.com/AaronMachin/inout/internal/textbox"
)

// The keys of the palette's rows and the forms, beside enter and tab.
const (
	copyCommandKey   = "alt+c"
	changeCommandKey = "alt+e"
	putBackKey       = "alt+z"
	removeCommandKey = "alt+x"
)

// commandsAsk is how the id of an ask about saved commands starts.
const commandsAsk = "commands-"

// noCommandsHere is why nothing can be saved at the top level.
const noCommandsHere = "Commands are saved in a project, so go to one first"

// askCommands asks the server for a, about project's list, and gives the ask's
// id. With no a it's for the list as it is.
func (m *Model) askCommands(project string, a protocol.Commands) string {
	m.commandsSeq++
	id := commandsAsk + strconv.Itoa(m.commandsSeq)
	a.Project, a.Do = project, cmp.Or(a.Do, protocol.CommandsList)
	m.send(protocol.Message{Type: protocol.TypeCommands, ID: id, Commands: &a})
	return id
}

// commandsCame takes the server's answer: the list, and whether what was asked
// was done.
func (m *Model) commandsCame(id string, c *protocol.Commands) {
	if c == nil {
		return
	}
	if c.Why == "" || len(c.List) > 0 {
		if m.saved == nil {
			m.saved = map[string][]protocol.SavedCommand{}
		}
		m.saved[c.Project] = c.List
	}
	if f, ok := m.shell.float.(*saveForm); ok && f.asked == id {
		f.answered(m, c.Why)
		return
	}
	if c.Why != "" && c.Do != protocol.CommandsUsed {
		m.notice = upperFirst(c.Why)
	}
}

// commandsRefused is an error for the ask with id: a server from before there
// were any. It reports whether it was one.
func (m *Model) commandsRefused(id, why string) bool {
	if !strings.HasPrefix(id, commandsAsk) {
		return false
	}
	if f, ok := m.shell.float.(*saveForm); ok && f.asked == id {
		f.answered(m, why)
	}
	return true
}

// ---- the palette ----

// paletteCommands are the rows for q of the commands saved in the project the
// window is on, the last used first.
func (m *Model) paletteCommands(q string) []palItem {
	project := m.viewed()
	var out []palItem
	for _, c := range m.saved[project] {
		score := matchScore(q, c.Name)
		if q != "" && strings.Contains(strings.ToLower(c.Text), strings.ToLower(q)) {
			score = max(score, historyScore)
		}
		if score >= 0 {
			out = append(out, palItem{kind: palCommand, project: project, saved: c.ID, label: cleanWhole(c.Name), said: cleanWhole(c.Text),
				right: m.commandState(c), dim: c.Failed, score: score})
		}
	}
	used := func(id string) int64 {
		c, _ := m.savedCommand(project, id)
		return c.Used
	}
	slices.SortStableFunc(out, func(a, b palItem) int { return cmp.Compare(used(b.saved), used(a.saved)) })
	sortByScore(out)
	return out
}

// commandsHeading is the heading over them.
func (m *Model) commandsHeading(project string) string {
	for _, p := range m.projects {
		if p.ID == project {
			return "COMMANDS IN " + strings.ToUpper(projectLabel(m.projects, p))
		}
	}
	return "COMMANDS"
}

func (m *Model) savedCommand(project, id string) (protocol.SavedCommand, bool) {
	list := m.saved[project]
	if i := slices.IndexFunc(list, func(c protocol.SavedCommand) bool { return c.ID == id }); i >= 0 {
		return list[i], true
	}
	return protocol.SavedCommand{}, false
}

// commandState is whose c is while the user hasn't used it, else how it last
// went, "" when that isn't known.
func (m *Model) commandState(c protocol.SavedCommand) string {
	switch {
	case c.New:
		if by := cleanWhole(c.By); by != "" {
			return "not used yet · from " + by
		}
		return "not used yet"
	case c.Ran == 0:
		return ""
	case c.Failed:
		return "failed " + daysAgo(time.Unix(c.Ran, 0), m.now())
	}
	return "worked " + daysAgo(time.Unix(c.Ran, 0), m.now())
}

// daysAgo is how long before now t was, in days.
func daysAgo(t, now time.Time) string {
	midnight := func(t time.Time) time.Time {
		t = t.In(now.Location())
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
	switch n := int(midnight(now).Sub(midnight(t)).Hours() / 24); {
	case n <= 0:
		return "today"
	case n == 1:
		return "yesterday"
	default:
		return strconv.Itoa(n) + " days ago"
	}
}

// commandSays is the palette's line about a row.
func (m *Model) commandSays(it palItem) string {
	c, _ := m.savedCommand(it.project, it.saved)
	if c.New {
		return "⏎ shows all of it first"
	}
	does := "⏎ types it in a new shell once you've read it"
	if b := savedcommands.Blanks(c.Text); len(b) > 0 {
		does = "⏎ asks for " + andList(b)
	}
	return does + " · ⌥c copies it as it is"
}

// andList is words as a sentence has them.
func andList(words []string) string {
	if n := len(words); n > 1 {
		return strings.Join(words[:n-1], ", ") + " and " + words[n-1]
	}
	return strings.Join(words, "")
}

// copyFromPalette copies the highlighted saved command as it's written. One of
// an agent's that hasn't been used opens first, and so does one its row hasn't
// room for, so all of it has been seen.
func (m *Model) copyFromPalette(it palItem) tea.Cmd {
	c, ok := m.savedCommand(it.project, it.saved)
	if !ok {
		return nil
	}
	if c.New || cleanWhole(c.Text) != c.Text || ansi.StringWidth(c.Text) > paletteSaidRoom(m.slotRect(m.shell.float).W) {
		cmd := m.CloseFloat()
		return tea.Batch(cmd, m.openCommand(it.project, c))
	}
	m.copyCommand(it.project, c, c.Text, nil)
	return m.CloseFloat()
}

// copyCommand copies text, which is c with its blanks filled but for left. It
// counts as used once it's on the clipboard.
func (m *Model) copyCommand(project string, c protocol.SavedCommand, text string, left []string) {
	says := "Copied " + ansi.Truncate(text, 60, "…")
	if n := len(left); n > 0 && text != c.Text {
		is := " is still a blank"
		if n > 1 {
			is = " are still blanks"
		}
		says = "Copied, but " + andList(left) + is
	}
	m.copySaying(text, "", says)
	said := m.copier.last.then
	m.copier.last.then = func(err error) {
		said(err)
		if err == nil {
			m.askCommands(project, protocol.Commands{Do: protocol.CommandsUsed, CommandID: c.ID, From: c.Text})
		}
	}
}

// ---- the form ----

// commandForm is a saved command with a box for each of its blanks, in the
// float slot. The command is at the top, whole, as it would be typed.
type commandForm struct {
	project string
	c       protocol.SavedCommand // as it was when this opened
	blanks  []string
	boxes   []*textbox.Box
	on      int
	why     string
	failed  bool      // it wasn't typed
	shown   time.Time // when it was first on screen, zero before
	top     int       // the line the first box was last drawn at
	formButtons
}

// openCommand opens c, saved in project.
func (m *Model) openCommand(project string, c protocol.SavedCommand) tea.Cmd {
	f := &commandForm{project: project, c: c, blanks: savedcommands.Blanks(c.Text)}
	for range f.blanks {
		b := textbox.New(textbox.Opts{SingleLine: true})
		b.Blur()
		f.boxes = append(f.boxes, b)
	}
	if len(f.boxes) > 0 {
		f.boxes[0].Focus()
	}
	if was := m.savedForm; was != nil && was.failed && was.project == project && was.c.ID == c.ID && was.c.Text == c.Text {
		f.fillFrom(was)
		m.savedForm = nil
	}
	return m.OpenFloat(f)
}

func (f *commandForm) values() map[string]string {
	out := map[string]string{}
	for i, b := range f.boxes {
		out[f.blanks[i]] = b.Value()
	}
	return out
}

// text is the command with what's been typed in its blanks.
func (f *commandForm) text() string { return savedcommands.Fill(f.c.Text, f.values()) }

func (f *commandForm) to(i int) {
	if len(f.boxes) == 0 {
		return
	}
	f.boxes[f.on].Blur()
	f.on = (i + len(f.boxes)) % len(f.boxes)
	f.boxes[f.on].Focus()
}

// commandFolder is the folder a shell opens in for a command of project's: that
// of the session the window is on, or the project's repo.
func (m *Model) commandFolder(project string) string {
	id, _ := m.viewingTab()
	if t, ok := m.tabInfo(cmp.Or(id, m.focused)); ok && t.ProjectID == project && t.Cwd != "" {
		return t.Cwd
	}
	for _, p := range m.projects {
		if p.ID == project {
			return p.Repo
		}
	}
	return ""
}

// enter has the command typed in a new shell, for the user to enter or not. With
// a blank still empty it goes there instead.
func (f *commandForm) enter(m *Model) tea.Cmd {
	for i := range f.boxes {
		at := (f.on + i) % len(f.boxes)
		if strings.TrimSpace(f.boxes[at].Value()) != "" {
			continue
		}
		if at == f.on {
			f.why = f.blanks[at] + " is still empty. Fill it in, or press ⌥c to copy the command as it is"
		}
		f.to(at)
		return nil
	}
	if f.cantType(m) != "" || !f.read(m, "typed") {
		return nil
	}
	m.CloseFloat()
	m.askNewTab(protocol.Message{Kind: "shell", Cwd: m.commandFolder(f.project), Name: f.c.Name, Text: f.text(),
		Commands: &protocol.Commands{Project: f.project, CommandID: f.c.ID, From: f.c.Text}})
	m.savedAsk, m.savedForm = "new-"+strconv.Itoa(m.newSeq), f
	return nil
}

// cantType is why the command can't be typed with what's in its blanks so far,
// "" when it can. It shows before enter is pressed.
func (f *commandForm) cantType(m *Model) string {
	const copies = ". ⌥c copies it"
	if why := shelltext.WhyNot(f.text(), savedcommands.MostTyped); strings.HasPrefix(why, "of ") {
		return "This can't be typed for you, because " + why + copies
	} else if why != "" {
		return "This can't be typed for you, as " + why + copies
	}
	if m.commandFolder(f.project) == "" {
		return "There's no folder to open a shell in, as this project has no repo" + copies
	}
	return ""
}

// read reports whether the user can have read all of the command, and says so
// when it hasn't room, so it isn't done. A session's that hasn't been used has
// to have been up for a moment too, as enter may have been pressed twice.
func (f *commandForm) read(m *Model, done string) bool {
	if f.shown.IsZero() || f.c.New && m.now().Sub(f.shown) < offerArm {
		return false
	}
	if f.c.New && m.heldEnter {
		m.notice = enterMayBeHeld
		return false
	}
	if !f.fits(m) {
		m.notice = "It isn't " + done + ", as all of it doesn't show here. A taller window has room"
		return false
	}
	return true
}

// commandNotTyped keeps what was filled in for the shell asked for in message
// ask, which hasn't got it, for when the command is next opened. The form doesn't
// come back by itself, as the user may be typing in that shell.
func (m *Model) commandNotTyped(ask string) {
	if f := m.savedForm; ask != "" && ask == m.savedAsk && f != nil { // nil once another has been opened
		f.failed = true
		if open, ok := m.shell.float.(*commandForm); ok && open.project == f.project && open.c.ID == f.c.ID && open.c.Text == f.c.Text && open.empty() {
			open.fillFrom(f) // opened again before this came
			m.savedForm = nil
		}
	}
}

func (f *commandForm) fillFrom(was *commandForm) {
	for i, b := range was.boxes {
		f.boxes[i].SetValue(b.Value())
	}
}

func (f *commandForm) empty() bool {
	return !slices.ContainsFunc(f.boxes, func(b *textbox.Box) bool { return b.Value() != "" })
}

// copy copies what shows, blanks and all.
func (f *commandForm) copy(m *Model) tea.Cmd {
	if !f.read(m, "copied") {
		return nil
	}
	var left []string
	for i, b := range f.boxes {
		if strings.TrimSpace(b.Value()) == "" {
			left = append(left, f.blanks[i])
		}
	}
	m.copyCommand(f.project, f.c, f.text(), left)
	return m.CloseFloat()
}

func (f *commandForm) putBack(m *Model) tea.Cmd {
	if f.c.Was == "" {
		return nil
	}
	m.askCommands(f.project, protocol.Commands{Do: protocol.CommandsPutBack, CommandID: f.c.ID, From: f.c.Text})
	m.notice = "Put back as it was: " + ansi.Truncate(cleanWhole(f.c.Was), 60, "…")
	return m.CloseFloat()
}

func (f *commandForm) Name() string  { return "saved-command" }
func (f *commandForm) Dims() bool    { return true }
func (f *commandForm) Closed(*Model) {}

func (f *commandForm) Rect(m *Model, _, term Rect) Rect {
	w := min(100, term.W)
	head, rest, _ := f.lines(m, w-2)
	return formRect(term, w, len(head)+len(rest)+2)
}

// formRect is where a form of w by h goes in term: in the middle, and as tall as
// there's room for.
func formRect(term Rect, w, h int) Rect {
	h = min(h, term.H)
	return Rect{X: term.X + (term.W-w)/2, Y: term.Y + (term.H-h)/3, W: w, H: h}
}

// fits reports whether all of the command shows, and what it was.
func (f *commandForm) fits(m *Model) bool {
	r := m.slotRect(f)
	head, _, _ := f.lines(m, r.W-2)
	return r.W > 8 && len(head) <= r.H-2
}

func (f *commandForm) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch name := k.String(); {
	case name == "esc":
		return true, m.CloseFloat()
	case name == "enter":
		return true, f.enter(m)
	case name == copyCommandKey:
		return true, f.copy(m)
	case name == changeCommandKey:
		m.CloseFloat()
		return true, m.OpenFloat(newSaveForm(f.project, &f.c, f.c.Text))
	case name == putBackKey:
		return true, f.putBack(m)
	case name == "tab" || name == "down":
		f.to(f.on + 1)
		return true, nil
	case name == "shift+tab" || name == "up":
		f.to(f.on - 1)
		return true, nil
	case typesInto(name, k.Text):
		if len(f.boxes) == 0 {
			return true, nil
		}
		f.why = ""
		_, cmd := f.boxes[f.on].Update(k)
		return true, cmd
	}
	return false, nil
}

func (f *commandForm) Paste(_ *Model, text string) bool {
	if len(f.boxes) > 0 {
		f.why = ""
		f.boxes[f.on].Update(tea.PasteMsg{Content: text})
	}
	return true
}

func (f *commandForm) Hints(m *Model) []Hint {
	out := []Hint{{Key: "⌥c", Label: "copy", Press: copyCommandKey}}
	if f.cantType(m) == "" {
		out = slices.Insert(out, 0, Hint{Key: "⏎", Label: "type it in a shell", Press: "enter"})
	}
	if len(f.boxes) > 1 {
		out = append(out, Hint{Key: "⇥", Label: "next blank", Press: "tab"})
	}
	out = append(out, Hint{Key: "⌥e", Label: "change or remove", Press: changeCommandKey})
	if f.c.Was != "" {
		out = append(out, Hint{Key: "⌥z", Label: "put back", Press: putBackKey})
	}
	return append(out, Hint{Key: "esc", Label: "close", Press: "esc"})
}

func (f *commandForm) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	if m.onPageClose(f, e.X, e.Y) {
		return m.CloseFloat()
	}
	switch f.at(e.X, e.Y) {
	case "enter":
		return f.enter(m)
	case copyCommandKey:
		return f.copy(m)
	}
	if i := e.Y - f.top; f.top > 0 && i >= 0 && i < len(f.boxes) {
		f.to(i)
		f.boxes[i].Click(max(e.X-2-f.labelW(), 0))
	}
	return nil
}

func (f *commandForm) HoverAt(m *Model, x, y int) hoverSpot {
	if y == 0 {
		return m.pageCloseHover(f, x, y)
	}
	if s, ok := f.hover(x, y); ok {
		return s
	}
	if i := y - f.top; f.top > 0 && i >= 0 && i < len(f.boxes) {
		return rowSpot(1, y, m.slotRect(f).W-2)
	}
	return hoverSpot{}
}

func (f *commandForm) labelW() int {
	w := 0
	for _, b := range f.blanks {
		w = max(w, ansi.StringWidth(b))
	}
	return min(w, 20) + 2
}

// drawCommand is text in lines of w cells, all of it, with what's in its blanks
// lit, and an empty one in its brackets.
func drawCommand(m *Model, text string, values map[string]string, w int) []string {
	plain := lipgloss.NewStyle().Foreground(m.theme.Text)
	lit := lipgloss.NewStyle().Foreground(m.theme.Focus)
	var out []string
	line, used := "", 0
	for _, p := range savedcommands.Parts(text) {
		words, style := p.Text, plain
		if p.Blank {
			style = lit
			if words = strings.TrimSpace(values[p.Text]); words == "" {
				words = "{" + p.Text + "}"
			} else {
				style = lit.Bold(true)
			}
		}
		for words != "" {
			cut := ansi.Truncate(words, w-used, "")
			if cut == "" {
				if used == 0 {
					return append(out, line) // no room for one character
				}
				out, line, used = append(out, line), "", 0
				continue
			}
			line += style.Render(cut)
			used += ansi.StringWidth(cut)
			words = words[len(cut):]
		}
	}
	return append(out, line)
}

// lines are the form's in inner cells: head, the command and what it was, stays
// in view, and rest gives way in a low window. Line buttons of rest is theirs.
func (f *commandForm) lines(m *Model, inner int) (head, rest []string, buttons int) {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	room := max(inner-2, 1)
	add := func(to *[]string, style lipgloss.Style, words string, most int) {
		for _, l := range wrapTo(words, room, most) {
			*to = append(*to, " "+style.Render(l))
		}
	}
	for _, l := range drawCommand(m, f.c.Text, f.values(), room) {
		head = append(head, " "+l)
	}
	by := func(before string) string {
		if f.c.By == "" {
			return ""
		}
		return before + cleanWhole(f.c.By)
	}
	switch {
	case f.c.New && f.c.Was != "":
		add(&head, muted, "You haven't used this since it was changed"+by(", by "), 2)
		add(&head, muted, "It was:", 1)
		for _, l := range drawCommand(m, f.c.Was, nil, room) {
			head = append(head, " "+l)
		}
	case f.c.Was != "":
		add(&head, muted, "⌥z puts back what it was before it was changed"+by(", by "), 2)
	case f.c.New:
		add(&head, muted, "You haven't used this yet."+by(" It was saved by "), 2)
	}
	rest = append(rest, "")
	labelW := f.labelW()
	for i, b := range f.boxes {
		label := muted
		if i == f.on {
			label = lipgloss.NewStyle().Foreground(m.theme.Focus).Bold(true)
		}
		rest = append(rest, " "+label.Render(fit(f.blanks[i], labelW))+strings.Split(b.View(max(inner-labelW-2, 4)), "\n")[0])
	}
	if len(f.boxes) > 0 {
		rest = append(rest, "")
	}
	if why := f.cantType(m); why != "" {
		add(&rest, lipgloss.NewStyle().Foreground(m.theme.Red), cleanWhole(why), 3)
	} else {
		says := "It's typed in a new shell in " + folder(m.commandFolder(f.project), m.home, max(room/2, 10)) + ", and runs when you press ⏎ there."
		if len(f.boxes) > 0 {
			says += " What you fill in isn't saved."
		}
		add(&rest, muted, says, 3)
	}
	rest = append(rest, "", "")
	buttons = len(rest) - 1
	if f.why != "" {
		rest = append(rest, "")
		add(&rest, lipgloss.NewStyle().Foreground(m.theme.Red), cleanWhole(f.why), 3)
	}
	return head, rest, buttons
}

func (f *commandForm) View(m *Model, w, h int) string {
	if f.shown.IsZero() {
		f.shown = m.now()
	}
	head, rest, buttonsAt := f.lines(m, max(w-2, 1))
	buttons := []buttonSays{{"Copy", "⌥c", copyCommandKey}}
	if f.cantType(m) == "" {
		buttons = slices.Insert(buttons, 0, buttonSays{"Type it in a shell", "⏎", "enter"})
	}
	rest[buttonsAt] = f.draw(m, buttons)
	off := 0
	if over := len(head) + len(rest) - (h - 2); over > 0 { // the box that's typed in stays in view
		off = min(over, f.on+1, len(rest))
		if len(f.boxes) == 0 {
			off = min(over, len(rest))
		}
	}
	f.top, f.y = 1+len(head)+1-off, 1+len(head)+buttonsAt-off
	if len(f.boxes) == 0 {
		f.top = 0
	}
	return m.frameBox(cleanWhole(f.c.Name), pageCloseAt(w), w, h, strings.Join(append(head, rest[off:]...), "\n"), true)
}

// ---- buttons ----

type buttonSays struct{ words, key, press string }

// formButtons is a form's row of buttons as last drawn, at line y.
type formButtons struct {
	y     int
	spots []formSpot
}

type formSpot struct {
	x, w  int
	press string
}

func (b *formButtons) draw(m *Model, all []buttonSays) string {
	b.spots = b.spots[:0]
	row, x := " ", 2 // with the frame
	for i, one := range all {
		fg, bg := m.theme.Text, m.theme.Button
		drawn := m.button(one.words, one.key, fg, bg, i == 0)
		b.spots = append(b.spots, formSpot{x, lipgloss.Width(drawn), one.press})
		row += drawn + "  "
		x += lipgloss.Width(drawn) + 2
	}
	return row
}

// at is what the button at x, y presses, "" for none.
func (b *formButtons) at(x, y int) string {
	for _, s := range b.spots {
		if y == b.y && x >= s.x && x < s.x+s.w {
			return s.press
		}
	}
	return ""
}

func (b *formButtons) hover(x, y int) (hoverSpot, bool) {
	for _, s := range b.spots {
		if y == b.y && x >= s.x && x < s.x+s.w {
			return hoverSpot{Rect: Rect{X: s.x, Y: y, W: s.w, H: 1}}, true
		}
	}
	return hoverSpot{}, false
}
