package app

// This file is the line in the bottom border of the decisions strip, and of the
// Decisions tab and panel: how much the session there decides by itself, as the
// slider it is, whose setting that is and how the user hears it's stuck. For a
// project's main agent it's the project's. A click on a stop moves it, the
// right end opens the project's settings, and the rest of the line, and its key,
// open the two sliders (decides.go).

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
)

// settlesNothing is what the sliders say while token use is low: no model
// checks a decision then, so none is settled without the user.
const settlesNothing = "nothing while token use is low"

// footAt is the cell of a box's bottom border its line starts at.
const footAt = 3

// tokensLow is whether InOut's token use is low.
func (m *Model) tokensLow() bool { return m.set.TokenUse == string(spend.Low) }

// runsProject is whether t is a project's main agent, so what's asked there about
// how much is decided is about the project.
func runsProject(t protocol.TabInfo) bool { return t.ProjectID != "" && t.Key == "main" }

// ownSteps says how many of project's open sessions have a step of their own, ""
// for none.
func (m *Model) ownSteps(project string) string {
	n := 0
	for id := range m.decides.Tabs {
		if t, ok := m.toastTab(id); ok && t.ProjectID == project && t.OtherAgent == "" && hasClaude(t) {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return " · 1 has its own"
	}
	return " · " + strconv.Itoa(n) + " have their own"
}

// decidesLine is the line for what about is, at most w cells, nil when there's
// nothing to say or no room. named is that it says whose it is.
func (m *Model) decidesLine(about protocol.TabAbout, w int, named bool) styledLine {
	var step int
	var from, who, own, tells string
	project, name := about.Project, "Decides: "
	fromAct := actDecides
	t, open := m.toastTab(about.Tab)
	open = open && about.Tab != ""
	if open {
		project = t.ProjectID
	}
	if open && !runsProject(t) {
		n, f, ok := m.decidesFor(t)
		if !ok {
			return nil
		}
		step, from, who, tells = n, f, m.whoOf(t), m.tellsWith(&t)
		if _, has := m.decides.Tabs[t.ID]; !has && project != "" {
			fromAct = actProjectDecides
		}
	} else if _, ok := m.settingsOf(project); (ok || open) && m.decides != nil {
		step, from = m.projectDecides(project)
		who, own, tells, name = "Project "+m.projectName(project), m.ownSteps(project), m.projectTells(project), "Project decides: "
		if from == "the project's" {
			from = ""
		}
	} else {
		return nil
	}
	muted, text := lipgloss.NewStyle().Foreground(m.theme.Muted), lipgloss.NewStyle().Foreground(m.theme.Text)
	lead := styledLine{{text: name, style: text, act: actDecides}}
	short := lead
	if who = cleanWhole(who); named && who != "" {
		lead = styledLine{{text: ansi.Truncate(who, 38, "…") + " decides: ", style: text, act: actDecides}}
	}
	var key styledLine
	if k := m.rowKey(keys.Decides); k != "" {
		key = styledLine{{text: "  " + k, style: lipgloss.NewStyle().Foreground(m.theme.Focus), act: actDecides}, {text: " change", style: muted, act: actDecides}}
	}
	if from != "" {
		from = " · " + from
	}
	join := func(parts ...styledLine) styledLine {
		var out styledLine
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	words := func(s string, st lipgloss.Style) styledLine { return styledLine{{text: s, style: st, act: actDecides}} }
	now := decideStops[step-1]
	named4, lit := m.stopsLine(step-1, true), join(m.stopsLine(step-1, false), words(" "+now.name, text.Bold(true)))
	whose := styledLine{{text: from, style: muted, act: fromAct}}
	others := words(own, muted)
	told := words(" · Tells you: "+tellsWord(tells), muted)
	tries := []styledLine{
		join(lead, named4, whose, others, told, key),
		join(lead, named4, whose, others, key),
		join(lead, lit, whose, others, told, key),
		join(lead, lit, whose, others, key),
		join(lead, lit, others, key),
		join(short, lit, others),
		join(short, m.stopsLine(step-1, false), words(" "+now.name, text.Bold(true))),
		join(short, m.stopsLine(step-1, false), words(" "+now.short, text.Bold(true))),
		m.stopsLine(step-1, false),
	}
	if m.tokensLow() {
		tries = []styledLine{join(lead, words(settlesNothing, muted), told, key), join(lead, words(settlesNothing, muted), key), join(short, words(settlesNothing, muted))}
	}
	for _, l := range tries {
		if ansi.StringWidth(l.text()) <= w {
			return m.withSettings(l, project, w)
		}
	}
	return nil
}

// withSettings is l with the way into project's settings page at its right end,
// w cells in all, or only l when there's no room or no project.
func (m *Model) withSettings(l styledLine, project string, w int) styledLine {
	if project == "" {
		return l
	}
	var way styledLine
	if k := m.rowKey(keys.ProjectSettings); k != "" && m.pageProject() == project { // else it goes to another's
		way = styledLine{{text: k + " ", style: lipgloss.NewStyle().Foreground(m.theme.Focus), act: actProjectSettings}}
	}
	way = append(way, lineSeg{text: "project settings", style: lipgloss.NewStyle().Foreground(m.theme.Muted), act: actProjectSettings})
	gap := w - ansi.StringWidth(l.text()) - ansi.StringWidth(way.text()) - 2
	if gap < 1 {
		return l
	}
	// The border runs on between them: withFoot gives what has no act its colour.
	l = append(l, lineSeg{text: " " + strings.Repeat(m.theme.Edge.Bottom, gap) + " "})
	return append(l, way...)
}

// stopsLine is the slider's four stops with the one at now lit, each with its
// name when names is set.
func (m *Model) stopsLine(now int, names bool) styledLine {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	var out styledLine
	for i, s := range decideStops {
		act := actStops + lineAct(i)
		mark, st, word := "○", muted, muted
		if i == now {
			mark, st, word = "●", lipgloss.NewStyle().Foreground(m.theme.Accent), lipgloss.NewStyle().Foreground(m.theme.Text).Bold(true)
		}
		out = append(out, lineSeg{text: mark, style: st, act: act})
		if names {
			out = append(out, lineSeg{text: " " + s.name, style: word, act: act})
		}
		if i == len(decideStops)-1 {
			break
		}
		bar := "─"
		if names {
			bar = " ── "
		}
		out = append(out, lineSeg{text: bar, style: muted, act: act})
	}
	return out
}

// footRoom is how many cells the line may have in the border of a box w wide.
func footRoom(w int) int { return w - 2*footAt }

// withFoot is box, a frameBox w wide, with foot in its bottom border.
func (m *Model) withFoot(box string, foot styledLine, w int, focused bool) string {
	at := strings.LastIndex(box, "\n")
	if len(foot) == 0 || at < 0 {
		return box
	}
	e, line := m.theme.Edge, lipgloss.NewStyle().Foreground(m.theme.Border)
	if focused {
		line = line.Foreground(m.theme.Focus)
	}
	foot = slices.Clone(foot)
	for i := range foot {
		if foot[i].act == actNone {
			foot[i].style = line
		}
	}
	fill := max(w-footAt-ansi.StringWidth(foot.text())-2, 0)
	return box[:at+1] + line.Render(e.BottomLeft+e.Bottom) + " " + foot.render() + " " + line.Render(strings.Repeat(e.Bottom, fill)+e.BottomRight)
}

// pressDecides is a click on what a of the line for about: a stop moves the
// slider there, and anything else opens what it names.
func (m *Model) pressDecides(about protocol.TabAbout, a lineAct) tea.Cmd {
	f := &decidesFloat{project: about.Project, ofProject: true}
	if t, ok := m.toastTab(about.Tab); ok && about.Tab != "" {
		f.tab, f.project, f.ofProject = t.ID, t.ProjectID, runsProject(t)
	}
	switch {
	case a >= actStops:
		f.move(m, 0, int(a-actStops))
		return nil
	case a == actProjectSettings:
		return m.openProjectSettings(f.project)
	case a == actProjectDecides:
		f.ofProject = true
	case !f.ofProject:
		return m.openDecides(f.tab)
	}
	return m.OpenFloatOver(f)
}

// dockDecides is the line for the strip in box, and what it's about.
func (m *Model) dockDecides(box Rect) (styledLine, protocol.TabAbout) {
	about := protocol.TabAbout{Tab: m.focused}
	if p, ok := m.dockPanel(); !ok || p.Plugin != decisionsPlugin || m.focused == "" {
		return nil, about
	}
	return m.decidesLine(about, footRoom(box.W), false), about
}

// pressDockDecides is a press at c on the strip's line, when it's on it.
func (m *Model) pressDockDecides(c tea.MouseClickMsg, box Rect) (tea.Cmd, bool) {
	if c.Button != tea.MouseLeft || c.Y != box.Y+box.H-1 {
		return nil, false
	}
	l, about := m.dockDecides(box)
	a := l.actAt(c.X - box.X - footAt)
	if a == actNone {
		return nil, false
	}
	return m.pressDecides(about, a), true
}

// programAbout is the session or project tab id's program says it's showing.
func (m *Model) programAbout(id string) (protocol.TabAbout, bool) {
	if id == "" {
		return protocol.TabAbout{}, false
	}
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats, m.panelTabs} {
		if i := tabIndex(list, id); i >= 0 && list[i].About != nil {
			return *list[i].About, true
		}
	}
	return protocol.TabAbout{}, false
}

// programDecides is the line in the border of a float w wide over tab id, for
// what its program is showing.
func (m *Model) programDecides(id string, w int) (styledLine, protocol.TabAbout) {
	about, ok := m.programAbout(id)
	if !ok {
		return nil, about
	}
	return m.decidesLine(about, footRoom(w), true), about
}

// pressProgramDecides is press e on that line, in the float at r.
func (m *Model) pressProgramDecides(id string, r Rect, e BlockMouse) (tea.Cmd, bool) {
	if e.Kind != MousePress || e.Button != tea.MouseLeft || e.WinY != r.Y+r.H-1 {
		return nil, false
	}
	l, about := m.programDecides(id, r.W)
	a := l.actAt(e.WinX - r.X - footAt)
	if a == actNone {
		return nil, false
	}
	return m.pressDecides(about, a), true
}

// openDecidesHere is the sliders' key: for what the Decisions float is showing
// when that's open, else for the session the user is on, or its project
// when that's the main agent.
func (m *Model) openDecidesHere() tea.Cmd {
	id := ""
	switch f := m.shell.float.(type) {
	case *scopeFloat:
		if f.page(m) == nil {
			id = f.tab
		}
	case *spaceFloat:
		id = f.tab
	}
	about, ok := m.programAbout(id)
	if !ok {
		about = protocol.TabAbout{Tab: m.aboutTab()}
		if t, ok := m.toastTab(about.Tab); !ok || !runsProject(t) {
			return m.openDecides(about.Tab)
		}
	}
	return m.pressDecides(about, actDecides)
}
