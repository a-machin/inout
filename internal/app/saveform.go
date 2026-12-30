package app

// This file is the form a command is saved with, from the letters (prefix h, +)
// or the palette, and the one a saved command is changed or removed with.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/savedcommands"
	"github.com/AaronMachin/inout/internal/textbox"
)

const saveLabelW = 10

// saveForm is that form in the float slot.
type saveForm struct {
	project string
	was     *protocol.SavedCommand // the one being changed, nil for a new one
	boxes   []*textbox.Box         // its name and the command
	on      int
	asked   string // the ask the server hasn't answered, "" for none
	remove  bool   // that's to remove it
	why     string
	tops    []int // the first line of each box as last drawn, then the line after
	formButtons
}

func newSaveForm(project string, was *protocol.SavedCommand, text string) *saveForm {
	f := &saveForm{project: project, was: was}
	name := ""
	if was != nil {
		name = was.Name
	}
	for i, o := range []textbox.Opts{{SingleLine: true, Placeholder: "what it does, such as Release an episode"}, {MaxLines: 8, Placeholder: "the command"}} {
		b := textbox.New(o)
		b.SetValue([]string{name, text}[i])
		b.Blur()
		f.boxes = append(f.boxes, b)
	}
	f.boxes[0].Focus()
	return f
}

// saveCommandForm opens the form for a new command with text in it, "" for
// none. Nothing is saved until the user says so there.
func (m *Model) saveCommandForm(text string) tea.Cmd {
	project := m.viewed()
	if project == "" {
		m.notice = noCommandsHere
		return nil
	}
	return m.OpenFloat(newSaveForm(project, nil, text))
}

func (f *saveForm) to(i int) {
	f.boxes[f.on].Blur()
	f.on = (i + len(f.boxes)) % len(f.boxes)
	f.boxes[f.on].Focus()
}

func (f *saveForm) save(m *Model) {
	a := savedcommands.Ask{Name: f.boxes[0].Value(), Text: f.boxes[1].Value()}
	for i, empty := range []string{a.Name, a.Text} {
		if strings.TrimSpace(empty) == "" {
			f.why = []string{"It needs a name", "There's no command to save"}[i]
			f.to(i)
			return
		}
	}
	a, err := a.Tidy()
	if err != nil {
		f.why = upperFirst(err.Error())
		return
	}
	ask := protocol.Commands{Do: protocol.CommandsSave, Name: a.Name, Text: a.Text}
	if f.was != nil {
		ask.CommandID, ask.From = f.was.ID, f.was.Text
	}
	f.why, f.remove, f.asked = "", false, m.askCommands(f.project, ask)
}

// askRemove removes the command once the user has said yes.
func (f *saveForm) askRemove(m *Model) {
	if f.was == nil || f.asked != "" {
		return
	}
	m.ask("Remove "+cleanWhole(f.was.Name)+"?", "It goes from the project's saved commands, for its agents too.", "remove", "keep it", func() tea.Cmd {
		f.why, f.remove = "", true
		f.asked = m.askCommands(f.project, protocol.Commands{Do: protocol.CommandsRemove, CommandID: f.was.ID, From: f.was.Text})
		return nil
	})
}

// answered is the server having done what was asked, or why it hasn't.
func (f *saveForm) answered(m *Model, why string) {
	f.asked = ""
	if why != "" {
		f.why = upperFirst(why)
		return
	}
	m.CloseFloat()
	name := strings.Join(strings.Fields(f.boxes[0].Value()), " ")
	if f.remove {
		m.notice = "Removed " + cleanWhole(f.was.Name)
		return
	}
	m.notice = "Saved. Type its name in the palette to use it: " + name
}

func (f *saveForm) Name() string  { return "save-command" }
func (f *saveForm) Dims() bool    { return true }
func (f *saveForm) Closed(*Model) {}

func (f *saveForm) Rect(m *Model, _, term Rect) Rect {
	w := min(100, term.W)
	body, _, _ := f.lines(m, w-2)
	return formRect(term, w, len(body)+2)
}

func (f *saveForm) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	box := f.boxes[f.on]
	switch name := k.String(); {
	case name == "esc":
		return true, m.CloseFloat()
	case f.asked != "":
		return typesInto(name, k.Text) || name == "enter", nil
	case name == "enter":
		f.save(m)
		return true, nil
	case name == removeCommandKey:
		f.askRemove(m)
		return true, nil
	case name == "tab" || name == "down" && box.AtBottom():
		f.to(f.on + 1)
		return true, nil
	case name == "shift+tab" || name == "up" && box.AtTop():
		f.to(f.on - 1)
		return true, nil
	case typesInto(name, k.Text):
		f.why = ""
		_, cmd := box.Update(k)
		return true, cmd
	}
	return false, nil
}

func (f *saveForm) Paste(_ *Model, text string) bool {
	if f.asked == "" {
		f.why = ""
		f.boxes[f.on].Update(tea.PasteMsg{Content: text})
	}
	return true
}

func (f *saveForm) Hints(*Model) []Hint {
	out := []Hint{{Key: "⏎", Label: "save", Press: "enter"}, {Key: "⇥", Label: "next", Press: "tab"}}
	if f.was != nil {
		out = append(out, Hint{Key: "⌥x", Label: "remove", Press: removeCommandKey})
	}
	return append(out, Hint{Key: "esc", Label: "close", Press: "esc"})
}

func (f *saveForm) boxAt(y int) int {
	for i := range f.boxes {
		if i+1 < len(f.tops) && y >= f.tops[i] && y < f.tops[i+1] {
			return i
		}
	}
	return -1
}

func (f *saveForm) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	if m.onPageClose(f, e.X, e.Y) {
		return m.CloseFloat()
	}
	if f.asked != "" {
		return nil
	}
	switch f.at(e.X, e.Y) {
	case "enter":
		f.save(m)
		return nil
	case removeCommandKey:
		f.askRemove(m)
		return nil
	}
	if i := f.boxAt(e.Y); i >= 0 {
		f.to(i)
		f.boxes[i].ClickAt(max(e.X-2-saveLabelW, 0), e.Y-f.tops[i])
	}
	return nil
}

func (f *saveForm) HoverAt(m *Model, x, y int) hoverSpot {
	if y == 0 {
		return m.pageCloseHover(f, x, y)
	}
	if s, ok := f.hover(x, y); ok {
		return s
	}
	if i := f.boxAt(y); i >= 0 {
		return rowSpot(1, y, m.slotRect(f).W-2)
	}
	return hoverSpot{}
}

// lines are the form's in inner cells, which of them has the buttons, and where
// each box starts, as tops.
func (f *saveForm) lines(m *Model, inner int) (body []string, buttons int, tops []int) {
	plain := lipgloss.NewStyle()
	muted, text := plain.Foreground(m.theme.Muted), plain.Foreground(m.theme.Text)
	room := max(inner-2, 1)
	for i, b := range f.boxes {
		label := muted
		if i == f.on {
			label = plain.Foreground(m.theme.Focus).Bold(true)
		}
		tops = append(tops, 1+len(body))
		for j, l := range strings.Split(b.View(max(inner-saveLabelW-2, 4)), "\n") {
			name := ""
			if j == 0 {
				name = []string{"Name", "Command"}[i]
			}
			body = append(body, " "+label.Render(fit(name, saveLabelW))+text.Render(l))
		}
	}
	tops = append(tops, 1+len(body))
	says := "Where a part changes each time, put a blank in its place: a word in curly brackets, such as {number}."
	if b := savedcommands.Blanks(f.boxes[1].Value()); len(b) > 0 {
		says = "It asks for " + andList(b) + " each time."
	}
	body = append(body, "")
	for _, l := range wrapTo(says, room, 3) {
		body = append(body, " "+muted.Render(l))
	}
	body = append(body, "", "")
	buttons = len(body) - 1
	if f.why != "" {
		body = append(body, "")
		for _, l := range wrapTo(cleanWhole(f.why), room, 4) {
			body = append(body, " "+plain.Foreground(m.theme.Red).Render(l))
		}
	}
	return body, buttons, tops
}

func (f *saveForm) View(m *Model, w, h int) string {
	body, at, tops := f.lines(m, max(w-2, 1))
	f.tops = tops
	all := []buttonSays{{"Save", "⏎", "enter"}}
	if f.asked != "" {
		all[0].words = "Saving…"
	}
	title := "Save a command"
	if f.was != nil {
		title = "Change " + cleanWhole(f.was.Name)
		all = append(all, buttonSays{"Remove", "⌥x", removeCommandKey})
	}
	body[at] = f.draw(m, all)
	f.y = 1 + at
	// In a low window the box that's typed in stays in view.
	if over := len(body) - (h - 2); over > 0 {
		off := min(over, max(f.tops[f.on]-1, 0))
		body = body[off:]
		f.y -= off
		for i := range f.tops {
			f.tops[i] -= off
		}
	}
	return m.frameBox(title, pageCloseAt(w), w, h, strings.Join(body, "\n"), true)
}
