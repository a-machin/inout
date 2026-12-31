package app

// This file is what the window shows of a session's loose ends, which is what
// it says it left undone in work it finished: the count on its row, the lines in
// the Session block, and the pop-up that sends it back to finish them.

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// mostlyDoneWords is said of a finished session with loose ends.
const mostlyDoneWords = "mostly done"

// noLooseEnds is what the bar says when there are none to open.
const noLooseEnds = "This session has recorded no loose ends"

// mostlyDone is how many loose ends t shows: none until it has finished, nor
// while it needs the user.
func mostlyDone(t protocol.TabInfo) int {
	if symbol, _ := stateBase(t, time.Time{}); symbol != "✓" || pluginMarks(t) != "" {
		return 0
	}
	return t.LooseEnds.Count()
}

// doneMark is the tick at the right of a finished session's row, with how many
// loose ends it has.
func doneMark(loose int) string {
	if loose == 0 {
		return "✓"
	}
	return "✓" + strconv.Itoa(loose)
}

// looseList is each of l whole, what it didn't test last.
func looseList(l *protocol.LooseEnds) []string {
	if l == nil {
		return nil
	}
	var out []string
	for _, e := range l.Ends {
		if e = cleanWhole(e); e != "" {
			out = append(out, e)
		}
	}
	if s := cleanWhole(l.NotTested); s != "" {
		out = append(out, "Not tested: "+s)
	}
	return out
}

// looseLines is the block's rows for t's loose ends, w cells wide. What it
// didn't test isn't among them, as its closing answers have it.
func looseLines(t protocol.TabInfo, w int, text lipgloss.Style) []styledLine {
	if mostlyDone(t) == 0 {
		return nil
	}
	var out []styledLine
	for _, e := range t.LooseEnds.Ends {
		if e = cleanWhole(e); e != "" {
			out = append(out, styledLine{{text: "- " + e, style: text, act: actLoose}}.fit(w))
		}
	}
	return out
}

// looseFloat is a session's loose ends whole, and what to do about them.
type looseFloat struct {
	tab    string
	shown  time.Time
	scroll int
}

// toggleLoose opens tab's loose ends, or closes them.
func (m *Model) toggleLoose(tab string) tea.Cmd {
	if _, up := m.shell.float.(*looseFloat); up {
		return m.CloseFloat()
	}
	if t, ok := m.tabInfo(tab); !ok || mostlyDone(t) == 0 {
		m.notice = noLooseEnds
		return nil
	}
	return m.OpenFloat(&looseFloat{tab: tab, shown: m.now()})
}

func (*looseFloat) Name() string  { return "loose-ends" }
func (*looseFloat) Dims() bool    { return true }
func (*looseFloat) Closed(*Model) {}

// looseWidth is the most cells the pop-up is wide.
const looseWidth = 76

func (f *looseFloat) Rect(m *Model, _, term Rect) Rect {
	w := min(looseWidth, term.W)
	h := min(len(f.rows(m, w-4))+4, term.H) // its edges, a blank row and the buttons
	return Rect{X: term.X + (term.W-w)/2, Y: term.Y + (term.H-h)/2, W: w, H: h}
}

func (f *looseFloat) Hints(*Model) []Hint {
	return []Hint{{Key: "f", Label: "finish these", Press: "f"}, {Key: "⏎", Label: "fine as it is", Press: "enter"}, {Key: "esc", Label: "leave them", Press: "esc"}}
}

// rows is what the pop-up says over its buttons, w cells wide.
func (f *looseFloat) rows(m *Model, w int) []string {
	muted, text := lipgloss.NewStyle().Foreground(m.theme.Muted), lipgloss.NewStyle().Foreground(m.theme.Text)
	t, _ := m.tabInfo(f.tab)
	if mostlyDone(t) == 0 {
		return []string{muted.Render("Nothing is left here now.")}
	}
	var out []string
	for _, e := range looseList(t.LooseEnds) {
		for i, l := range wrapTo(e, max(w-2, 1), unbounded) {
			lead := "  "
			if i == 0 {
				lead = "- "
			}
			out = append(out, text.Render(lead+l))
		}
	}
	// Claude keeps a conversation in its cache for an hour.
	if quiet := m.now().Sub(time.Unix(t.Since, 0)); t.Since != 0 && quiet >= time.Hour {
		out = append(out, "")
		for _, l := range wrapTo("It finished "+quietFor(quiet)+" ago, so finishing these reads its whole conversation again, at full price.", w, 3) {
			out = append(out, muted.Render(l))
		}
	}
	return out
}

func (f *looseFloat) View(m *Model, w, h int) string {
	rows, room := f.rows(m, max(w-4, 1)), max(h-4, 0)
	f.scroll = max(min(f.scroll, len(rows)-room), 0)
	var body []string
	for _, r := range rows[f.scroll:min(f.scroll+room, len(rows))] {
		body = append(body, " "+r)
	}
	for len(body) < room {
		body = append(body, "")
	}
	name, buttons := "Loose ends", ""
	if t, ok := m.tabInfo(f.tab); ok {
		name = cleanWhole(sessionName(m.projects, t)) + " · mostly done"
		if mostlyDone(t) > 0 {
			buttons = " " + m.chip(looseButtons[0], true) + " " + m.chip(looseButtons[1], false)
		}
	}
	return m.frameBox(name, "", w, h, strings.Join(append(body, "", buttons), "\n"), true)
}

// looseButtons are the pop-up's answers, on its last row.
var looseButtons = [2]string{"f finish these", "⏎ fine as it is"}

// answer does what was picked, once the pop-up has been up long enough that the
// key was meant for it.
func (f *looseFloat) answer(m *Model, pick string) tea.Cmd {
	if m.now().Sub(f.shown) < offerArm {
		return nil
	}
	if t, ok := m.tabInfo(f.tab); ok && mostlyDone(t) > 0 {
		m.send(protocol.Message{Type: protocol.TypeLooseEnds, Tab: f.tab, Name: pick})
	}
	return m.CloseFloat()
}

func (f *looseFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "f":
		return true, f.answer(m, protocol.LooseEndsFinish)
	case "enter":
		return true, f.answer(m, protocol.LooseEndsFine)
	case "esc", "q":
		return true, m.CloseFloat()
	case "down", "j":
		f.Wheel(m, 1)
		return true, nil
	case "up", "k":
		f.Wheel(m, -1)
		return true, nil
	}
	return false, nil
}

// Wheel scrolls it, when there's more than fits.
func (f *looseFloat) Wheel(m *Model, delta int) {
	r := m.slotRect(f)
	f.scroll = max(min(f.scroll+delta, len(f.rows(m, max(r.W-4, 1)))-max(r.H-4, 0)), 0)
}

func (f *looseFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft || e.Y != m.slotRect(f).H-2 {
		return nil
	}
	x := e.X - 2 // the edge and a blank
	for i, pick := range []string{protocol.LooseEndsFinish, protocol.LooseEndsFine} {
		w := ansi.StringWidth(m.chip(looseButtons[i], i == 0))
		if x >= 0 && x < w {
			return f.answer(m, pick)
		}
		x -= w + 1
	}
	return nil
}
