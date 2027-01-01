package app

// This file is the form a set of goes is started from: a name, the job, and two
// to four ways to go about it. Enter has the server say what starting them
// would do and cost, which is asked with y or n.

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/goes"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/textbox"
)

// goesForm is the form in the float slot. The window keeps it while it's
// closed, so nothing typed is lost.
type goesForm struct {
	boxes  []*textbox.Box // the name, the job and the ways
	on     int            // the one typed in
	asked  string         // the ask the server hasn't answered, "" for none
	seq    int
	sent   protocol.Message // that ask
	start  bool             // that's to start them, rather than what it would do
	why    string
	tops   []int // the first line of each box, as last drawn, then the button's
	button Rect
}

const goesLabelW = 11

func newGoesForm() *goesForm {
	f := &goesForm{}
	add := func(o textbox.Opts, value string) {
		b := textbox.New(o)
		b.SetValue(value)
		b.Blur()
		f.boxes = append(f.boxes, b)
	}
	add(textbox.Opts{SingleLine: true, Placeholder: "a word or two, for the sessions and branches"}, "")
	add(textbox.Opts{MaxLines: 6, Placeholder: "what they should all do"}, "")
	for i := range goes.Most {
		way := ""
		if i < len(goes.Stock) {
			way = goes.Stock[i]
		}
		add(textbox.Opts{SingleLine: true}, way) // View says what leaving it empty does
	}
	f.boxes[0].Focus()
	return f
}

func (m *Model) goesFormUp() *goesForm {
	f, _ := m.shell.float.(*goesForm)
	return f
}

// startGoes is the action.
func (m *Model) startGoes() tea.Cmd {
	if m.goesDraft == nil {
		m.goesDraft = newGoesForm()
	}
	return m.OpenFloat(m.goesDraft)
}

func (f *goesForm) label(i int) string {
	switch i {
	case 0:
		return "Name"
	case 1:
		return "Job"
	}
	return "Way " + strconv.Itoa(i-1)
}

func (f *goesForm) to(i int) {
	f.boxes[f.on].Blur()
	f.on = max(min(i, len(f.boxes)-1), 0)
	f.boxes[f.on].Focus()
}

// check asks the server what starting what's typed would do.
func (f *goesForm) check(m *Model) {
	a := goes.Ask{Name: f.boxes[0].Value(), Job: f.boxes[1].Value()}
	for _, b := range f.boxes[2:] {
		a.Ways = append(a.Ways, b.Value())
	}
	a, err := a.Tidy()
	if err != nil {
		f.why = upperFirst(err.Error())
		return
	}
	f.send(m, protocol.Message{Tab: m.focused, Project: m.viewed(),
		Goes: &protocol.Goes{Do: protocol.GoesCheck, Name: a.Name, Job: a.Job, Ways: a.Ways}})
}

func (f *goesForm) send(m *Model, ask protocol.Message) {
	f.seq++
	f.asked, f.why, f.start = "goes-"+strconv.Itoa(f.seq), "", ask.Goes.Do == protocol.GoesStart
	ask.Type, ask.ID = protocol.TypeGoes, f.asked
	f.sent = ask
	m.send(ask)
}

// answered is what the server said to that.
func (f *goesForm) answered(m *Model, g *protocol.Goes) {
	f.asked = ""
	up := m.goesFormUp() == f
	if g.Do == protocol.GoesStart && g.Set != "" {
		m.goesDraft = nil
		switch {
		case g.Why != "":
			m.notice = upperFirst(g.Why)
		case !up:
			m.notice = "The sessions have started. \"Compare the ways a job was tried\" in the palette shows them"
		}
		if up {
			m.openGoes(g.Set)
		}
		return
	}
	if f.why = upperFirst(g.Why); f.why != "" {
		if !up {
			m.notice = f.why
		}
		return
	}
	if g.Do == protocol.GoesCheck && up {
		// The yes is to what was checked, wherever the window is by then.
		ask, start := f.sent, *f.sent.Goes
		start.Do, start.Plan = protocol.GoesStart, g.Plan
		ask.Goes = &start
		m.ask(cleanWhole(g.Title), cleanLines(g.Body), g.Yes, "not now", func() tea.Cmd {
			f.send(m, ask)
			return nil
		})
	}
}

func (f *goesForm) Name() string                  { return "start-goes" }
func (f *goesForm) Dims() bool                    { return false }
func (f *goesForm) Rect(m *Model, w, h Rect) Rect { return (&changesFloat{}).Rect(m, w, h) }
func (f *goesForm) Closed(*Model)                 {}

func (f *goesForm) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	box := f.boxes[f.on]
	switch name := k.String(); {
	case name == "esc":
		return true, m.CloseFloat()
	case f.asked != "": // it's being looked at or started as it was
		return typesInto(name, k.Text) || name == "enter", nil
	case name == "enter":
		f.check(m)
		return true, nil
	case name == "tab":
		f.to((f.on + 1) % len(f.boxes))
		return true, nil
	case name == "shift+tab":
		f.to((f.on - 1 + len(f.boxes)) % len(f.boxes))
		return true, nil
	case name == "up" && box.AtTop():
		f.to(f.on - 1)
		return true, nil
	case name == "down" && box.AtBottom():
		f.to(f.on + 1)
		return true, nil
	case typesInto(name, k.Text):
		f.why = ""
		_, cmd := box.Update(k)
		return true, cmd
	}
	return false, nil
}

func (f *goesForm) Paste(_ *Model, text string) bool {
	if f.asked == "" {
		f.boxes[f.on].Update(tea.PasteMsg{Content: text})
	}
	return true
}

func (f *goesForm) Hints(m *Model) []Hint {
	return []Hint{{Key: "⏎", Label: "see what it costs", Press: "enter"}, {Key: "⇥", Label: "next", Press: "tab"},
		{Key: "⇧⏎", Label: "new line"}, {Key: "esc", Label: "close, keeping it", Press: "esc"}}
}

// boxAt is the box drawn at line y, -1 for none.
func (f *goesForm) boxAt(y int) int {
	for i := range f.boxes {
		if i+1 < len(f.tops) && y >= f.tops[i] && y < f.tops[i+1] {
			return i
		}
	}
	return -1
}

func (f *goesForm) onButton(x, y int) bool {
	b := f.button
	return x >= b.X && x < b.X+b.W && y == b.Y
}

func (f *goesForm) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	if m.onPageClose(f, e.X, e.Y) {
		return m.CloseFloat()
	}
	if f.asked != "" {
		return nil
	}
	if f.onButton(e.X, e.Y) {
		f.check(m)
		return nil
	}
	if i := f.boxAt(e.Y); i >= 0 {
		f.to(i)
		f.boxes[i].ClickAt(max(e.X-2-goesLabelW, 0), e.Y-f.tops[i])
	}
	return nil
}

func (f *goesForm) HoverAt(m *Model, x, y int) hoverSpot {
	if y == 0 {
		return m.pageCloseHover(f, x, y)
	}
	if f.onButton(x, y) {
		return hoverSpot{Rect: f.button}
	}
	if i := f.boxAt(y); i >= 0 {
		return rowSpot(1, y, m.slotRect(f).W-2)
	}
	return hoverSpot{}
}

func (f *goesForm) View(m *Model, w, h int) string {
	inner, plain := max(w-2, 1), lipgloss.NewStyle()
	muted, text := plain.Foreground(m.theme.Muted), plain.Foreground(m.theme.Text)
	boxW := max(inner-goesLabelW-2, 4)
	n := 0
	for _, b := range f.boxes[2:] {
		if strings.TrimSpace(b.Value()) != "" {
			n++
		}
	}
	empty := "leave empty for " + strconv.Itoa(n)
	if n < goes.Least {
		empty = "it needs at least " + strconv.Itoa(goes.Least) + " ways"
	}
	for _, b := range f.boxes[2:] {
		b.SetPlaceholder(empty)
	}
	var body []string
	for _, l := range wrapTo("Starts a session for each way, all on the same job, and shows what they come to side by side. For when you'd know the right one by seeing it.", inner-2, 3) {
		body = append(body, " "+muted.Render(l))
	}
	body = append(body, "")
	f.tops = f.tops[:0]
	for i, b := range f.boxes {
		label := muted
		if i == f.on {
			label = plain.Foreground(m.theme.Focus).Bold(true)
		}
		f.tops = append(f.tops, 1+len(body))
		for j, l := range strings.Split(b.View(boxW), "\n") {
			name := ""
			if j == 0 {
				name = f.label(i)
			}
			body = append(body, " "+label.Render(fit(name, goesLabelW))+text.Render(l))
		}
		if i < 2 {
			body = append(body, "")
		}
	}
	f.tops = append(f.tops, 1+len(body))
	body = append(body, "")
	words := "Start " + strconv.Itoa(n) + "…"
	if f.asked != "" {
		words = map[bool]string{true: "Starting them…", false: "Looking…"}[f.start]
	}
	b := m.button(words, "⏎", m.theme.Text, m.theme.Button, true)
	f.button = Rect{X: 2, Y: 1 + len(body), W: lipgloss.Width(b), H: 1}
	cost := "  you're asked first"
	if n >= goes.Least && n <= goes.Most {
		cost = "  " + goes.Times(n) + " · you're asked first"
	}
	body = append(body, fitStyled(" "+b+muted.Render(cost), inner, plain))
	if f.why != "" {
		body = append(body, "")
		for _, l := range wrapTo(cleanWhole(f.why), inner-2, 3) {
			body = append(body, " "+plain.Foreground(m.theme.Red).Render(l))
		}
	}
	// In a low window the box that's typed in stays in view.
	if over := len(body) - (h - 2); over > 0 {
		off := min(over, max(f.tops[f.on]-3, 0))
		body = body[off:]
		for i := range f.tops {
			f.tops[i] -= off
		}
		f.button.Y -= off
	}
	return m.frameBox("Session › Try a job several ways", pageCloseAt(w), w, h, strings.Join(body, "\n"), true)
}
