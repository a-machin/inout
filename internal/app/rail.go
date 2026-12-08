package app

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// railInner is the rail's width inside its border: a space and a symbol.
const railInner = 2

// railSymbol is the one symbol a tab gets in the rail, and its colour (nil
// for the rail's usual one): ✦ for a tab Claude flagged, then its Claude's
// state (●, ◌, ✓), otherwise its kind. The tab info doesn't say what program
// has the pty, so an editor in a shell tab shows as a shell until it does.
func (m *Model) railSymbol(tab protocol.TabInfo) (string, color.Color) {
	t := m.theme
	switch {
	case tab.Look != "":
		return "✦", t.Look
	case tab.State == "needs_you":
		return "●", t.NeedsYou
	case tab.State == "working":
		return "◌", t.Working
	case tab.State == "done":
		return "✓", t.Done
	case tab.State == "":
		// A plugin's badge stands in for the kind's symbol: its first character.
		if texts, colours := m.badges(tab); len(texts) > 0 {
			if first := ansi.Truncate(texts[0], 1, ""); first != "" {
				return first, colours[0]
			}
		}
	}
	switch {
	case tab.Kind == "claude":
		return "✳", nil
	}
	return "›", nil
}

// railProject and railTopLevel are the rail's heading: ◆ in a project, ⌂ at
// the top level. railBack is the Back row above a project's.
const (
	railProject  = "◆"
	railTopLevel = "⌂"
	railBack     = "‹"
)

// railSpan is the rows the entries from..to take in the rail, rules
// included: one between two tabs of different repos, none beside a
// project's row.
func (m *Model) railSpan(entries []barEntry, from, to int) int {
	rows := to - from + 1
	for k := from + 1; k <= to; k++ {
		a, b := entries[k-1], entries[k]
		if a.project == "" && b.project == "" && m.tabs[a.tab].Repo != m.tabs[b.tab].Repo {
			rows++
		}
	}
	return rows
}

// rail draws the tab bar as a rail, bodyH rows with its border: inside a
// project the Back row's ‹, the heading's symbol, then a symbol per tab
// the full bar draws (▸ for a project's row), in the same tree order, the selected one marked with
// its repo's colour, a folded one with ▸, and a rule in the next repo's
// colour between repos.
func (m *Model) rail(bodyH int) string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Surface)
	rows := m.barRowsIn(bodyH)
	sel := m.barSelection()
	var out []string
	for _, r := range m.barLayout(rows, true) {
		switch r.kind {
		case rowBack:
			bg := base
			if m.backPicked() {
				bg = base.Background(t.Selected)
			}
			out = append(out, bg.Render(" ")+bg.Foreground(t.Text).Render(fit(railBack, railInner-1)))
			continue
		case rowHeading:
			sym := railProject
			if m.barProject() == "" {
				sym = railTopLevel
			}
			out = append(out, base.Render(" ")+base.Foreground(t.Accent).Bold(true).Render(fit(sym, railInner-1)))
			continue
		case rowProject:
			waiting, _, look := projectWaiting(m.allTabs, r.project)
			bg := base
			switch {
			case m.projectPicked(r.project):
				bg = base.Background(t.Selected)
			case look:
				bg = base.Background(t.LookBackground)
			}
			fg := t.Text
			if waiting > 0 {
				fg = t.NeedsYou
			}
			out = append(out, bg.Render(" ")+bg.Foreground(fg).Render(fit(foldShut, railInner-1)))
			continue
		case rowRule:
			out = append(out, base.Foreground(m.repoColour(m.tabs[r.tab])).Render(strings.Repeat("─", railInner)))
			continue
		case rowDrop:
			out = append(out, base.Foreground(t.Accent).Render(strings.Repeat(dropGlyph, railInner)))
			continue
		}
		i := r.tab
		tab := m.tabs[i]
		usual := t.Surface
		if i == sel {
			usual = t.Selected
		}
		bg := base.Background(m.flashed(tab, usual))
		mark := bg.Render(" ")
		switch {
		case i == sel && tab.Stale:
			// The rail has no number for ↻ to sit before: it takes the
			// edge, in the edge's colour when selected.
			mark = bg.Foreground(m.repoColour(tab)).Render(staleMark)
		case i == sel:
			mark = bg.Foreground(m.repoColour(tab)).Render("▎")
		case tab.Stale:
			mark = bg.Foreground(t.Muted).Render(staleMark)
		case m.foldArrow(i) == foldShut:
			mark = bg.Foreground(t.Muted).Render(foldShut)
		}
		sym, colour := m.railSymbol(tab)
		if tab.State == "done" && tab.Look == "" {
			colour = m.flashedText(tab, colour)
		}
		style := bg.Foreground(t.Text)
		if tab.ID == m.focused {
			style = style.Foreground(t.Accent).Bold(true)
		}
		if colour != nil {
			// A Claude's state keeps its colour when focused, which is bold.
			style = style.Foreground(colour)
		}
		row := mark + style.Render(fit(sym, railInner-1))
		if m.dragging(i) {
			row = draggedRow(row, base, t.Muted)
		}
		out = append(out, row)
	}
	for len(out) < rows {
		out = append(out, base.Render(strings.Repeat(" ", railInner)))
	}
	return m.barFrame(out)
}

// scrollRail moves the first entry the rail shows so the selection is in
// view and no room is left empty below the last entry while earlier ones
// are hidden.
func (m *Model) scrollRail(rows int) {
	rows -= m.headingRows()
	entries := m.barEntries()
	sel := m.entryAt(entries)
	if sel < 0 {
		m.barTop = 0
		return
	}
	top := min(max(m.barTop, 0), len(entries)-1)
	if sel < top {
		top = sel
	}
	for top < sel && m.railSpan(entries, top, sel) > rows {
		top++
	}
	for top > 0 && m.railSpan(entries, top-1, len(entries)-1) <= rows {
		top--
	}
	m.barTop = top
}
