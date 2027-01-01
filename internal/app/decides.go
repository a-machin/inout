package app

// This file is how much a session decides without the user, and how they hear
// that it's stuck: the row in the Session block that says both, and the small
// screen with a slider for each. The first is the Decisions plugin's, which
// says what it is (protocol.Decides) and is asked for a change; the second is
// the whenStuck setting. Each is a project's, and a session can have its own.

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// decidesKey opens the sliders from the Session block.
const decidesKey = "d"

// stop is one place a slider can be at: its name, the name with less room, and
// what it means, with an example.
type stop struct{ name, short, means string }

// decideStops are the plugin's steps, the first 1.
var decideStops = []stop{
	{"Nothing", "nothing", "It asks you everything, even which folder a new file goes in."},
	{"The easy ones", "easy", "It settles what's easy to undo, such as a file's name. It asks about what changes the outcome, such as what a page shows."},
	{"All but what's hard to undo", "most", "It also settles what changes the outcome, such as what a page shows. It asks about what's hard to undo, such as deleting old data."},
	{"Everything it can", "all", "It settles anything that stays on this computer. It still asks before anything leaves it: a push, a pull request, a deploy or a message to somebody."},
}

var tellStops = []stop{
	{"Notification", "notice", "Its row turns purple and a message shows for a few seconds, as for anything that needs you."},
	{"Card that stays", "card", "A card stays at the top left until you answer or dismiss it. It never takes the keyboard."},
	{"Popup box", "box", "A box asks you to go to it. It waits until you've stopped typing, and shows as a card until then."},
}

var tellValues = []string{settings.StuckNotification, settings.StuckCard, settings.StuckBox}

func tellsStop(how string) int {
	for i, v := range tellValues {
		if v == how {
			return i
		}
	}
	return 1 // the default
}

// decidesFor is the step tab t's session is on, and where that comes from. ok is
// false while nobody says.
func (m *Model) decidesFor(t protocol.TabInfo) (step int, from string, ok bool) {
	d := m.decides
	if d == nil || t.OtherAgent != "" || !hasClaude(t) {
		return 0, "", false
	}
	if n, own := d.Tabs[t.ID]; own {
		switch d.Kept[t.ID] {
		case "moved":
			return n, "kept from before it was moved", true
		case "started":
			return n, "held by the tab that started it", true
		case "unknown":
			return n, "InOut can't tell who put it here", true
		}
		return n, "its own", true
	}
	n, from := m.projectDecides(t.ProjectID)
	return n, from, true
}

// projectDecides is the step project's sessions are on, with none of their own.
func (m *Model) projectDecides(project string) (step int, from string) {
	if n, own := m.decides.Projects[project]; own && project != "" {
		return n, "the project's"
	}
	return m.decides.Default, "the default"
}

// decidesWords is what the Session block says of t: each in full and in fewer
// words, "" for one there's nothing to say about.
func (m *Model) decidesWords(t protocol.TabInfo) (decides, tells [2]string) {
	if !hasClaude(t) && t.OtherAgent == "" {
		return decides, tells
	}
	if n, _, ok := m.decidesFor(t); ok {
		s := decideStops[n-1]
		decides = [2]string{strings.ToLower(s.name), s.short}
	}
	how := m.tellsWith(&t)
	return decides, [2]string{tellsWord(how), tellStops[tellsStop(how)].short}
}

// tellsWord is how the user hears, in a row's words.
func tellsWord(how string) string {
	return map[string]string{"card": "card", "box": "popup box", "notice": "notification"}[tellStops[tellsStop(how)].short]
}

// decidesRow is the row that says both, in the fewest words that fit w, nil for
// a tab with neither.
func decidesRow(f sessionFacts, w int, muted lipgloss.Style) styledLine {
	if f.Tells[0] == "" {
		return nil
	}
	says := func(i int) string {
		if f.Decides[0] == "" {
			return "When stuck: " + f.Tells[i]
		}
		return "Decides: " + f.Decides[i] + " · Tells you: " + f.Tells[i]
	}
	return styledLine{{text: firstWhole(w, says(0), says(1)), style: muted, act: actDecides}}
}

// decidesFloat is the two sliders, for one session or for project.
type decidesFloat struct {
	tab       string // "" when it was opened for the project
	project   string
	ofProject bool // it's the project's that it shows and changes
	row       int  // the slider with the keys
	// moving is what each slider was last moved to, until what was sent comes
	// back, so that quick presses each move it on.
	moving [2]slid
}

// slid is a change on its way: to stop to, or with -1 back to what it follows.
type slid struct {
	to int
	at time.Time // zero for none
}

// openDecides opens the sliders for tab's session.
func (m *Model) openDecides(tab string) tea.Cmd {
	t, ok := m.toastTab(tab)
	if !ok || !hasClaude(t) && t.OtherAgent == "" {
		m.notice = "Only a session with an agent has this"
		return nil
	}
	return m.OpenFloatOver(&decidesFloat{tab: tab, project: t.ProjectID})
}

// openProjectDecides opens them for project's sessions.
func (m *Model) openProjectDecides(project string) tea.Cmd {
	return m.OpenFloatOver(&decidesFloat{project: project, ofProject: true})
}

// answersIn is how long a change is taken to be on its way. After that it was
// refused.
const answersIn = 2 * time.Second

func (*decidesFloat) Name() string  { return "decides" }
func (*decidesFloat) Dims() bool    { return true }
func (*decidesFloat) Closed(*Model) {}

func (f *decidesFloat) Rect(m *Model, window, _ Rect) Rect {
	w := min(76, window.W-4)
	h := min(len(f.lines(m, max(w-4, 1)))+2, window.H-2)
	return Rect{X: window.X + (window.W-w)/2, Y: window.Y + (window.H-h)/2, W: w, H: h}
}

func (f *decidesFloat) Hints(m *Model) []Hint {
	out := []Hint{{Key: "← →", Label: "change it"}, {Key: "↑ ↓", Label: "the other one"}}
	if f.tab != "" && f.project != "" {
		out = append(out, Hint{Key: "tab", Label: f.other(), Press: "tab"})
	}
	if back := f.back(m); back != "" {
		out = append(out, Hint{Key: "u", Label: back, Press: "u"})
	}
	return append(out, Hint{Key: "esc", Label: "close", Press: "esc"})
}

// other is what tab goes to.
func (f *decidesFloat) other() string {
	if f.ofProject {
		return "just this session"
	}
	return "the whole project"
}

// back is what u does to the slider with the keys, "" for nothing.
func (f *decidesFloat) back(m *Model) string {
	switch _, _, own := f.at(m, f.row); {
	case !own:
		return ""
	case f.ofProject:
		return "use the default"
	case f.project == "":
		return "use the default"
	}
	return "use the project's"
}

// at is where slider row is, -1 while nobody says, where that comes from, and
// whether it's the session's or the project's own.
func (f *decidesFloat) at(m *Model, row int) (stop int, from string, own bool) {
	t, _ := m.toastTab(f.tab)
	if row == 0 {
		switch {
		case m.decides == nil:
			return -1, "", false
		case f.ofProject:
			n, from := m.projectDecides(f.project)
			_, own := m.decides.Projects[f.project]
			return n - 1, from, own
		}
		n, from, ok := m.decidesFor(t)
		_, own := m.decides.Tabs[f.tab]
		if !ok {
			return -1, "", false
		}
		return n - 1, from, own
	}
	if !f.ofProject && t.WhenStuck != "" {
		return tellsStop(t.WhenStuck), "its own", true
	}
	stop = tellsStop(m.projectTells(f.project))
	if p, ok := m.settingsOf(f.project); ok {
		if _, set := (settings.Project{Values: p.Settings}).OwnText(whenStuck); set {
			return stop, "the project's", f.ofProject
		}
	}
	return stop, "from Settings", false
}

func stopsOf(row int) []stop {
	if row == 0 {
		return decideStops
	}
	return tellStops
}

// move puts slider row at to, a stop, or with -1 back to what it follows.
func (f *decidesFloat) move(m *Model, row, to int) {
	now, _, _ := f.at(m, row)
	if now < 0 {
		return // nobody would take it
	}
	f.moving[row] = slid{to, m.now()}
	switch {
	case row == 0 && f.ofProject:
		m.send(protocol.Message{Type: protocol.TypeDecides, Project: f.project, Index: to + 1})
	case row == 0:
		m.send(protocol.Message{Type: protocol.TypeDecides, Tab: f.tab, Index: to + 1})
	case f.ofProject && to < 0:
		m.send(protocol.Message{Type: protocol.TypeProjectSet, Project: f.project, Name: whenStuck, Clear: true})
	case f.ofProject:
		m.send(protocol.Message{Type: protocol.TypeProjectSet, Project: f.project, Name: whenStuck, Text: tellValues[to]})
	case to < 0:
		m.send(protocol.Message{Type: protocol.TypeWhenStuck, Tab: f.tab})
	default:
		m.send(protocol.Message{Type: protocol.TypeWhenStuck, Tab: f.tab, Text: tellValues[to]})
	}
}

// step moves the slider with the keys by places.
func (f *decidesFloat) step(m *Model, by int) {
	now, _, own := f.at(m, f.row)
	if on := f.moving[f.row]; !on.at.IsZero() && m.now().Sub(on.at) < answersIn {
		switch {
		case on.to >= 0:
			now = on.to
		case own:
			return // back to a value it hasn't yet
		}
	}
	if to := now + by; now >= 0 && to >= 0 && to < len(stopsOf(f.row)) {
		f.move(m, f.row, to)
	}
}

// swap goes between the session and its project.
func (f *decidesFloat) swap() {
	if f.tab != "" && f.project != "" {
		f.ofProject, f.moving = !f.ofProject, [2]slid{}
	}
}

// follow keeps to the project its session is in now. gone is that the session has
// closed.
func (f *decidesFloat) follow(m *Model) (gone bool) {
	if f.tab == "" {
		return false
	}
	t, ok := m.toastTab(f.tab)
	if ok && t.ProjectID != f.project {
		f.project, f.ofProject, f.moving = t.ProjectID, false, [2]slid{}
	}
	return !ok
}

func (f *decidesFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if f.follow(m) && key != "esc" && key != "q" && key != "enter" {
		return true, nil
	}
	if m.set.Vim {
		key = map[string]string{"h": "left", "l": "right", "j": "down", "k": "up"}[key]
		if key == "" {
			key = k.String()
		}
	}
	switch key {
	case "esc", "q", "enter":
		return true, m.CloseFloat()
	case "left":
		f.step(m, -1)
	case "right":
		f.step(m, 1)
	case "down", "up":
		f.row = 1 - f.row
	case "tab", "shift+tab":
		f.swap()
	case "u":
		// Or its first change is still on its way, so it has none of its own yet.
		if on := f.moving[f.row]; f.back(m) != "" || on.to >= 0 && !on.at.IsZero() && m.now().Sub(on.at) < answersIn {
			f.move(m, f.row, -1)
		}
	default:
		return false, nil
	}
	return true, nil
}

// lines is what the screen says, w wide.
func (f *decidesFloat) lines(m *Model, w int) []styledLine {
	th := m.theme
	muted, text := lipgloss.NewStyle().Foreground(th.Muted), lipgloss.NewStyle().Foreground(th.Text)
	if f.follow(m) {
		return []styledLine{{{text: "  This session has closed.", style: muted}}}
	}
	var out []styledLine
	para := func(s string, st lipgloss.Style) {
		for _, l := range wrapTo(s, w-2, 4) {
			out = append(out, styledLine{{text: "  " + l, style: st}})
		}
	}
	for row, title := range []string{"What it decides without you", "When it's stuck on you"} {
		if row > 0 {
			out = append(out, nil)
		}
		on := row == f.row
		style, lead := text, "  "
		if on {
			style, lead = text.Bold(true), "› "
		}
		now, from, _ := f.at(m, row)
		if row == 0 && now >= 0 && m.tokensLow() {
			from = settlesNothing
		}
		head := styledLine{{text: lead, style: lipgloss.NewStyle().Foreground(th.Focus)}, {text: title, style: style}}
		if from != "" {
			head = append(head, lineSeg{text: " · " + from, style: muted})
		}
		out = append(out, head)
		if now < 0 {
			if m.decides == nil {
				para("This needs the Decisions plugin, which is off, not installed or too old.", muted)
			} else {
				para("Only Claude's sessions have this one.", muted)
			}
			continue
		}
		stops := stopsOf(row)
		out = append(out, track(m, row, now, w)...)
		// As tall as the longest, so nothing moves under the mouse.
		tall := 0
		for _, s := range stops {
			tall = max(tall, len(wrapTo(s.means, w-2, 4)))
		}
		at := len(out)
		para(stops[now].means, muted)
		for len(out)-at < tall {
			out = append(out, nil)
		}
	}
	// Always a row, so the screen keeps its size, and one of its own, as where a
	// kept step comes from fills the one it's about.
	var row styledLine
	if back := f.back(m); back != "" {
		row = styledLine{{text: "  "}, {text: "u " + back + " for " + []string{"what it decides", "when it's stuck"}[f.row], style: muted, act: actStopBack}}
	}
	out = append(out, row)
	for i := range out {
		out[i] = out[i].fit(w)
	}
	return out
}

// track is slider row with its stop now lit, and every stop's name under it.
// With no room for the names it has the lit one's after it.
func track(m *Model, row, now, w int) []styledLine {
	muted, lit := lipgloss.NewStyle().Foreground(m.theme.Muted), lipgloss.NewStyle().Foreground(m.theme.Text).Bold(true)
	stops := stopsOf(row)
	all := 2 * (len(stops) - 1)
	for _, s := range stops {
		all += ansi.StringWidth(s.name)
	}
	names := all+2 <= w
	line, under := styledLine{{text: "  "}}, styledLine{{text: "  "}}
	for i, s := range stops {
		act := actStops + lineAct(row*len(decideStops)+i)
		mark, st, word := "○", muted, muted
		if i == now {
			mark, st, word = "●", lipgloss.NewStyle().Foreground(m.theme.Accent), lit
		}
		wide, gap := 6, 0
		if names {
			wide = ansi.StringWidth(s.name)
			gap = 2
		}
		if i == len(stops)-1 {
			gap = 0
		}
		line = append(line, lineSeg{text: mark, style: st, act: act})
		if i < len(stops)-1 {
			line = append(line, lineSeg{text: " " + strings.Repeat("─", wide+gap-3) + " ", style: muted, act: act})
		}
		under = append(under, lineSeg{text: s.name, style: word, act: act}, lineSeg{text: strings.Repeat(" ", gap)})
	}
	if !names {
		return []styledLine{append(line, lineSeg{text: "  " + stops[now].name, style: lit})}
	}
	return []styledLine{line, under}
}

func (f *decidesFloat) title(m *Model) string {
	if f.ofProject {
		if name := cleanWhole(m.projectName(f.project)); name != "" {
			return "Every session in " + name
		}
		return "Every session"
	}
	t, _ := m.toastTab(f.tab)
	return "Just " + cleanWhole(m.whoOf(t))
}

func (f *decidesFloat) View(m *Model, w, h int) string {
	var out []string
	for _, l := range f.lines(m, max(w-4, 1)) {
		out = append(out, " "+l.render())
	}
	right := "" // the bottom bar hasn't room for it at 80 columns
	if _, open := m.toastTab(f.tab); !open && f.tab != "" {
		return m.frameBox("", right, w, h, strings.Join(out, "\n"), true)
	} else if f.tab != "" && f.project != "" {
		right = "tab " + f.other()
	}
	return m.frameBox(f.title(m), right, w, h, strings.Join(out, "\n"), true)
}

// Mouse: a press on a stop moves the slider there.
func (f *decidesFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	r := m.slotRect(f)
	lines := f.lines(m, max(r.W-4, 1))
	if e.Y == 0 && f.tab != "" && f.project != "" && e.X >= r.W-2-ansi.StringWidth("tab "+f.other()) {
		f.swap()
		return nil
	}
	if e.Y < 1 || e.Y > len(lines) {
		return nil
	}
	switch a := lines[e.Y-1].actAt(e.X - 2); {
	case a == actStopBack:
		f.move(m, f.row, -1)
	case a >= actStops:
		at := int(a - actStops)
		f.row = at / len(decideStops)
		if to := at % len(decideStops); f.row < 2 && to < len(stopsOf(f.row)) {
			f.move(m, f.row, to)
		}
	}
	return nil
}
