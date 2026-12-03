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

// newProject reports whether the tab at i starts a different project from the one before.
func (m *Model) newProject(i int) bool {
	return i > 0 && m.tabs[i].Project != m.tabs[i-1].Project
}

// railSpan is the rows tabs from..to take in the rail, rules included.
func (m *Model) railSpan(from, to int) int {
	rows := to - from + 1
	for i := from + 1; i <= to; i++ {
		if m.newProject(i) {
			rows++
		}
	}
	return rows
}

// rail draws the tab bar as a rail, bodyH rows with its border: a symbol per tab, the selected one marked with its
// project's colour, and a rule in the next project's colour between projects.
func (m *Model) rail(bodyH int) string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Surface)
	rows := m.barRowsIn(bodyH)
	sel := m.barSelection()
	var out []string
	for _, r := range m.barLayout(rows, true) {
		switch r.kind {
		case rowRule:
			out = append(out, base.Foreground(m.projectColour(m.tabs[r.tab])).Render(strings.Repeat("─", railInner)))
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
			mark = bg.Foreground(m.projectColour(tab)).Render(staleMark)
		case i == sel:
			mark = bg.Foreground(m.projectColour(tab)).Render("▎")
		case tab.Stale:
			mark = bg.Foreground(t.Muted).Render(staleMark)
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

// scrollRail moves the first tab the rail shows so the selection is in view
// and no room is left empty below the last tab while earlier ones are hidden.
func (m *Model) scrollRail(rows int) {
	sel := m.barSelection()
	if sel < 0 {
		m.barTop = 0
		return
	}
	m.barTop = max(min(m.barTop, len(m.tabs)-1), 0)
	if sel < m.barTop {
		m.barTop = sel
	}
	for m.barTop < sel && m.railSpan(m.barTop, sel) > rows {
		m.barTop++
	}
	for m.barTop > 0 && m.railSpan(m.barTop-1, len(m.tabs)-1) <= rows {
		m.barTop--
	}
}
