package app

// This file is the frame floats draw themselves in, and what's inside it
// when they show a tab: the same rows the terminal would draw.

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// frameBox is a float's frame w×h cells round body: its border, blue when
// focused, with title at the left of the top edge and right at its right,
// as the blocks draw theirs. Rows of body are cut or padded to fit inside.
func (m *Model) frameBox(title, right string, w, h int, body string, focused bool) string {
	if w < 2 || h < 2 {
		return ""
	}
	e := m.theme.Edge
	line := lipgloss.NewStyle().Foreground(m.theme.Border)
	if focused {
		line = line.Foreground(m.theme.Focus)
	}
	inner := w - 2
	rows := []string{line.Render(e.TopLeft) + m.edgeTitle(title, right, inner, line) + line.Render(e.TopRight)}
	left, side := line.Render(e.Left), line.Render(e.Right)
	for _, row := range strings.Split(boxed(body, inner, h-2), "\n")[:h-2] {
		rows = append(rows, left+row+side)
	}
	rows = append(rows, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, inner)+e.BottomRight))
	return strings.Join(rows, "\n")
}

// startingBody is text alone at the top of w×h cells: what's inside a float
// until the server has made its tab.
func (m *Model) startingBody(text string, w, h int) []string {
	return strings.Split(boxed(" "+lipgloss.NewStyle().Foreground(m.theme.Muted).Render(text), w, h), "\n")
}

// termBody is the focused terminal drawn w×h cells, its gutter included:
// live, scrolled back or in copy mode. It's what goes inside a float.
func (m *Model) termBody(w, h int) []string {
	rows := m.tabRows(h)
	var gutter []string
	if m.gutter > 0 {
		gutter = strings.Split(m.gutterRows(h), "\n")
	}
	out := make([]string, h)
	for y := range out {
		row := ""
		if y < len(rows) {
			row = rows[y]
		}
		if y < len(gutter) {
			row = gutter[y] + row
		}
		out[y] = cut(row, w)
	}
	return out
}
