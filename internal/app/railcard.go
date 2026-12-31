package app

// This file is the card beside the rail: the rail has one symbol for each
// project, and with the pointer on one its name and what waits in it show next
// to it. It's worked out from where the pointer is as the window is drawn, so
// there's nothing to put away.

import (
	"image/color"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

const (
	railCardWidth = 44 // the most of a row
	railCardWaits = 3  // the most sessions named
)

// railRowAt is the rail's row at window row y. more is how many rows an arrow
// there stands for, with their counts in r: above for one at the top.
func (m *Model) railRowAt(y int) (r col1Row, more int, above, ok bool) {
	rail := m.shellLayout().Rail
	rows, h := m.railRows(), rail.H-2
	y -= rail.Y + 1
	top := m.railTop(rows, h)
	if y < 0 || y >= h || top+y >= len(rows) {
		return col1Row{}, 0, false, false
	}
	over, under, up, down := hidden(rows, top, h)
	switch {
	case h > 2 && y == 0 && over > 0:
		return col1Row{Counts: up}, over, true, true
	case h > 2 && y == h-1 && under > 0:
		return col1Row{Counts: down}, under, false, true
	}
	return rows[top+y], 0, false, true
}

// railCard is the card for the row of the rail under the pointer, "" with the
// pointer anywhere else.
func (m *Model) railCard() string {
	sh := m.shellLayout()
	if !m.hover.on || sh.Rail.W == 0 || sh.Over != 0 || m.hoverAt(m.hover.x, m.hover.y) != rowSpot(sh.Rail.X+1, m.hover.y, sh.Rail.W-2) {
		return ""
	}
	r, more, above, ok := m.railRowAt(m.hover.y)
	if !ok {
		return ""
	}
	title := cleanWhole(r.Label)
	switch {
	case more > 0 && above:
		title = strconv.Itoa(more) + " more above"
	case more > 0:
		title = strconv.Itoa(more) + " more below"
	}
	base := lipgloss.NewStyle().Background(m.theme.Raised)
	words := base.Foreground(m.theme.Muted)
	var rows []string
	if r.Kind == col1Repo && !r.isProject() {
		rows = []string{words.Render(m.projectsIn(r.Repo))}
	} else {
		tabs := m.railTabs(r, more)
		rows = []string{m.railCounts(r.Counts, decisionCount(m, tabs))}
		if more == 0 {
			rows = append(rows, m.railWaits(r)...)
		}
	}
	return m.raisedBox(" "+ansi.Truncate(title, railCardWidth-2, "…")+" ", "", rows)
}

// inRailRow reports whether t is one of row r's sessions, or a shell or pin in
// the float of one.
func (m *Model) inRailRow(r col1Row, t protocol.TabInfo) bool {
	project := m.aboutProject(&t)
	harness := project == "" && t.Role == "harness"
	return project == r.Project && harness == (r.Kind == col1Harness)
}

// railTabs is row r's sessions, none for an arrow's.
func (m *Model) railTabs(r col1Row, more int) []protocol.TabInfo {
	var out []protocol.TabInfo
	for _, t := range m.focusTabs(m.allTabs) {
		if more == 0 && m.inRailRow(r, t) {
			out = append(out, t)
		}
	}
	return out
}

// projectsIn is how many projects are in repo, in words, those focus mode
// hides among them.
func (m *Model) projectsIn(repo string) string {
	n := 0
	for _, p := range m.projects {
		if !p.Archived && !isHome(p) && repoOf(p) == repo {
			n++
		}
	}
	if n == 1 {
		return "1 project"
	}
	return strconv.Itoa(n) + " projects"
}

// railCounts is c and the decisions that wait, in words.
func (m *Model) railCounts(c col1Counts, decisions int) string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	words := base.Foreground(t.Muted)
	needs, decide := " needs you", " decision"
	if c.NeedsYou > 1 {
		needs = " need you"
	}
	if decisions > 1 {
		decide += "s"
	}
	var parts []string
	for _, p := range []struct {
		sign, says string
		n          int
		fg         color.Color
	}{{"●", needs, c.NeedsYou, t.NeedsYou}, {"✦", " flagged", c.Flagged, t.NeedsYou}, {"◆", decide, decisions, t.NeedsYou}, {"◌", " working", c.Working, t.Working}} {
		if p.n > 0 {
			parts = append(parts, base.Foreground(p.fg).Render(p.sign)+words.Render(" "+strconv.Itoa(p.n)+p.says))
		}
	}
	switch {
	case len(parts) > 0:
		return strings.Join(parts, words.Render(" · "))
	case c.Done > 0:
		return base.Foreground(t.Done).Render("✓") + words.Render(" "+strconv.Itoa(c.Done)+" done")
	}
	return words.Render("Nothing waiting")
}

// railWaits is a line for each session of row r that waits for the user, the
// longest first, as many as the card has room for.
func (m *Model) railWaits(r col1Row) []string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	var out []string
	n := 0
	for _, w := range m.waitingSessions() {
		if !m.inRailRow(r, w.tab) {
			continue
		}
		if n++; n > railCardWaits {
			continue
		}
		since := ""
		if w.since > 0 {
			since = "  " + workingFor(m.now().Sub(time.Unix(w.since, 0)))
		}
		name := ansi.Truncate(sessionName(m.projects, w.tab), railCardWidth-2-ansi.StringWidth(since), "…")
		out = append(out, base.Foreground(t.NeedsYou).Render(w.glyph)+base.Foreground(t.Text).Render(" "+name)+base.Foreground(t.Muted).Render(since))
	}
	if n > railCardWaits {
		out = append(out, base.Foreground(t.Muted).Render("and "+strconv.Itoa(n-railCardWaits)+" more"))
	}
	return out
}

// railCardLayers is layers with the card over them, its title beside the row
// it's for unless that would put it off the bottom.
func (m *Model) railCardLayers(layers []*lipgloss.Layer) []*lipgloss.Layer {
	card, r := m.railCardAt()
	if card == "" {
		return layers
	}
	return append(layers, lipgloss.NewLayer(card).X(r.X).Y(r.Y).Z(3))
}

// railCardAt is the card and where it goes.
func (m *Model) railCardAt() (card string, r Rect) {
	if card = m.railCard(); card == "" {
		return "", Rect{}
	}
	rail, h := m.shellLayout().Rail, lipgloss.Height(card)
	return card, Rect{X: rail.X + rail.W, Y: max(min(m.hover.y, rail.Y+rail.H-h), rail.Y), W: lipgloss.Width(card), H: h}
}
