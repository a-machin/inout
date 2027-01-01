package app

// This file is the line in the bottom border of the decisions strip, and of the
// Decisions tab and panel: how much the project there decides by itself, how the
// user hears a session's stuck, and the way into the project's settings. Each
// part that does something is a button. For a session in no project it's the
// session's. The same is in the sessions list, at its top.

import (
	"image/color"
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
		return "1 has its own"
	}
	return strconv.Itoa(n) + " have their own"
}

// ownNote says what of tab t's is its own and not the project's, in full and in
// fewer words, "" for nothing.
func (m *Model) ownNote(t protocol.TabInfo) (note, short string) {
	var full, few []string
	if n, own := m.decides.Tabs[t.ID]; own && !m.tokensLow() {
		full, few = append(full, strings.ToLower(decideStops[n-1].name)), append(few, decideStops[n-1].short)
	}
	if t.WhenStuck != "" {
		how := "tells you: " + tellsWord(t.WhenStuck)
		full, few = append(full, how), append(few, how)
	}
	if len(full) == 0 {
		return "", ""
	}
	return "this session: " + strings.Join(full, ", "), "this session: " + strings.Join(few, ", ")
}

// lineButton is a button in a line, as the top bar's are, which does act.
func (m *Model) lineButton(act lineAct, words, key string, fg color.Color) styledLine {
	out := styledLine{{text: " " + words + " ", style: lipgloss.NewStyle().Foreground(fg).Background(m.theme.Button), act: act}}
	if key != "" {
		out = append(out, lineSeg{text: " " + key + " ", style: lipgloss.NewStyle().Foreground(m.theme.Focus).Background(m.theme.KeyCap), act: act})
	}
	return out
}

// spaced is parts in one line, a cell between each, those with nothing left out.
func spaced(parts ...styledLine) styledLine {
	var out styledLine
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, lineSeg{text: " "})
		}
		out = append(out, p...)
	}
	return out
}

// decidesLine is the line for what about is, at most w cells, nil when there's
// nothing to say or no room. named is that it says whose it is.
func (m *Model) decidesLine(about protocol.TabAbout, w int, named bool) styledLine {
	if m.decides == nil {
		return nil
	}
	muted, text := lipgloss.NewStyle().Foreground(m.theme.Muted), lipgloss.NewStyle().Foreground(m.theme.Text)
	says := func(s string, st lipgloss.Style) styledLine {
		if s == "" {
			return nil
		}
		return styledLine{{text: s, style: st}}
	}
	t, open := m.toastTab(about.Tab)
	open = open && about.Tab != ""
	project := about.Project
	if open {
		project = t.ProjectID
	}
	var step int
	var who, tells string
	var note, short, way, wayShort styledLine
	lead := "Decides:"
	if project != "" {
		if _, ok := m.settingsOf(project); !ok && !open {
			return nil
		}
		step, _ = m.projectDecides(project)
		tells, who, lead = m.projectTells(project), "Project "+m.projectName(project), "Project decides:"
		if open {
			if full, few := m.ownNote(t); full != "" {
				note, short = m.lineButton(actSessionDecides, full, "", m.theme.Muted), m.lineButton(actSessionDecides, few, "", m.theme.Muted)
			}
			if own := m.ownSteps(project); runsProject(t) && own != "" && !m.tokensLow() {
				note, short = spaced(note, says(own, muted)), spaced(short, says(own, muted))
			}
		}
		key := ""
		if m.pageProject() == project { // else the key goes to another's
			key = m.rowKey(keys.ProjectSettings)
		}
		way = m.lineButton(actProjectSettings, "Project settings", key, m.theme.Text)
		wayShort = m.lineButton(actProjectSettings, "Project settings", "", m.theme.Text)
	} else {
		n, from, ok := m.decidesFor(t)
		if !open || !ok {
			return nil
		}
		step, tells, who = n, m.tellsWith(&t), m.whoOf(t)
		if from != "its own" {
			note = says(from, muted)
		}
	}
	name := says(lead, text)
	long := name
	if who = cleanWhole(who); named && who != "" {
		long = says(ansi.Truncate(who, 38, "…")+" decides:", text)
	}
	now := decideStops[step-1]
	told := m.lineButton(actTells, "Tells you: "+tellsWord(tells), "", m.theme.Text)
	change := m.lineButton(actDecides, "Change", m.rowKey(keys.Decides), m.theme.Text)
	all, lit, few, dots := m.stopButtons(step-1), m.stopsButton(step-1, now.name), m.stopsButton(step-1, now.short), m.stopsButton(step-1, "")
	if m.tokensLow() {
		all = m.lineButton(actDecides, settlesNothing, "", m.theme.Muted)
		lit, few, dots = all, all, all
	}
	for _, try := range []struct{ left, right styledLine }{
		{spaced(long, all, note, told, change), way},
		{spaced(long, lit, note, told, change), way},
		{spaced(long, lit, note, told), way},
		{spaced(name, lit, note, told), way},
		{spaced(name, lit, short, told), way},
		{spaced(name, lit, short, told), wayShort},
		{spaced(name, few, short, told), way},
		{spaced(name, few, short, told), wayShort},
		{spaced(name, lit, short), way},
		{spaced(name, lit, short), wayShort},
		{spaced(name, few, short), way},
		{spaced(name, few, short), wayShort},
		{spaced(name, few, short), nil},
		{spaced(name, dots), wayShort},
		{spaced(name, few), nil},
		{spaced(name, dots), nil},
		{dots, nil},
	} {
		if gap := w - ansi.StringWidth(try.left.text()) - ansi.StringWidth(try.right.text()); len(try.right) == 0 && gap >= 0 {
			return try.left
		} else if gap >= 3 {
			// The border runs on between them, in its own colour (withFoot).
			return append(append(try.left, lineSeg{text: " " + strings.Repeat(m.theme.Edge.Bottom, gap-2) + " ", act: actBorder}), try.right...)
		}
	}
	return nil
}

// stopButtons is the slider's four stops with the one at now lit, each a button
// with its name.
func (m *Model) stopButtons(now int) styledLine {
	var parts []styledLine
	for i, s := range decideStops {
		b := m.lineButton(actStops+lineAct(i), "○ "+s.name, "", m.theme.Muted)
		if i == now {
			b = styledLine{{text: " ● " + s.name + " ", style: lipgloss.NewStyle().Foreground(m.theme.Focus).Background(m.theme.Open).Bold(true), act: actStops + lineAct(i)}}
		}
		parts = append(parts, b)
	}
	return spaced(parts...)
}

// stopsButton is the slider in little, on a button with what's after it, which
// opens the sliders. Its stops move it.
func (m *Model) stopsButton(now int, after string) styledLine {
	on := lipgloss.NewStyle().Background(m.theme.Button)
	muted := on.Foreground(m.theme.Muted)
	out := styledLine{{text: " ", style: on, act: actDecides}}
	for i := range decideStops {
		act := actStops + lineAct(i)
		mark, st := "○", muted
		if i == now {
			mark, st = "●", on.Foreground(m.theme.Accent)
		}
		out = append(out, lineSeg{text: mark, style: st, act: act})
		if i < len(decideStops)-1 {
			out = append(out, lineSeg{text: "─", style: muted, act: act})
		}
	}
	if after != "" {
		after = " " + after
	}
	return append(out, lineSeg{text: after + " ", style: on.Foreground(m.theme.Text).Bold(true), act: actDecides})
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
		if foot[i].act == actBorder {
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
	t, open := m.toastTab(about.Tab)
	if open && about.Tab != "" {
		f.project, f.ofProject = t.ProjectID, t.ProjectID != ""
		if t.OtherAgent != "" || hasClaude(t) {
			f.tab = t.ID // so tab goes to just this session
		}
	}
	switch {
	case a >= actStops:
		f.move(m, 0, int(a-actStops))
		return nil
	case a == actProjectSettings:
		return m.openProjectSettings(f.project)
	case a == actSessionDecides, !f.ofProject:
		f.ofProject = false
		if f.tab == "" {
			return m.openDecides(about.Tab) // which says why there are none
		}
	}
	if a == actTells {
		f.row = 1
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
	if a == actNone || a == actBorder {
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
	if a == actNone || a == actBorder {
		return nil, false
	}
	return m.pressDecides(about, a), true
}

// dockHover is the button of the strip's line at window cell x, y.
func (m *Model) dockHover(x, y int) hoverSpot {
	_, box := m.dockSplit(m.dockOver())
	if box.H == 0 || y != box.Y+box.H-1 || m.sideCovers() {
		return hoverSpot{}
	}
	l, _ := m.dockDecides(box)
	return l.hoverAt(x, y, box.X+footAt)
}

// programHover is the button of the line in the bottom border of the float over
// tab id, at cell x, y of a float w by h.
func (m *Model) programHover(id string, x, y, w, h int) hoverSpot {
	if y != h-1 {
		return hoverSpot{}
	}
	l, _ := m.programDecides(id, w)
	return l.hoverAt(x, y, footAt)
}

// decidesRows are the project's own in the sessions list: how much its sessions
// decide and how the user hears, and the way into its settings. Both are
// buttons, which the keys pass over, as each has a key of its own.
func (m *Model) decidesRows(project string, w int) []listRow {
	if _, ok := m.settingsOf(project); !ok {
		return nil
	}
	how := m.projectTells(project)
	tells := [2]string{tellsWord(how), tellStops[tellsStop(how)].short}
	words := []string{"When stuck, tells you: " + tells[0], "When stuck: " + tells[1]}
	if m.decides != nil {
		n, _ := m.projectDecides(project)
		s := decideStops[n-1]
		full, few := strings.ToLower(s.name), s.short
		if m.tokensLow() {
			full, few = settlesNothing, "nothing"
		}
		words = []string{"Decides: " + full + " · Tells you: " + tells[0], "Decides: " + few + " · Tells you: " + tells[0], "Decides: " + few + " · Tells you: " + tells[1]}
	}
	return []listRow{{Kind: lrDecides, Left: firstWhole(w-3, words...)}, {Kind: lrSettings, Left: "Project settings", Right: m.rowKey(keys.ProjectSettings)}}
}

// button reports whether r is one of decidesRows.
func (r listRow) button() bool { return r.Kind == lrDecides || r.Kind == lrSettings }

// buttonLine is such a row, from the cell after the open row's mark.
func (m *Model) buttonLine(r listRow) styledLine {
	act := actDecides
	if r.Kind == lrSettings {
		act = actProjectSettings
	}
	return m.lineButton(act, r.Left, r.Right, m.theme.Text)
}

// openDecidesHere is the sliders' key: for what the Decisions float is showing
// when that's open, else for the project of the session the user is on, or that
// session when it's in none.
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
	}
	return m.pressDecides(about, actDecides)
}
