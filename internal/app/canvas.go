package app

// This file is what the window is drawn on. Most drawings change a row or
// two, so a row made of what it was made of last time keeps its cells and its
// text. That goes by the layers' text alone, so nothing has to say what
// changed.

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// canvas is lipgloss's Canvas, kept from one drawing to the next.
type canvas struct {
	grid
	layers    []splitLayer // the last drawing's, lowest first
	rows, was [][]piece    // what each row is made of, now and the drawing before
	text      []string     // each row as styled text
	old       []bool       // text isn't the row's cells any more
	changed   []bool       // SetCell changed the row's cells since they were drawn
}

// grid is a Buffer that measures text as lipgloss does.
type grid struct{ *uv.Buffer }

func (grid) WidthMethod() uv.WidthMethod { return ansi.GraphemeWidth }

// piece is one layer's part of a row: w cells from x.
type piece struct {
	x, w int
	text string
}

// splitLayer is a layer's text as rows.
type splitLayer struct {
	content string
	lines   []string // content's own
	rows    []string // lines, each starting with the style the one before left open
	widths  []int
	w       int // the widest
}

func newCanvas(w, h int) *canvas {
	return &canvas{
		grid: grid{uv.NewBuffer(w, h)},
		rows: make([][]piece, h), was: make([][]piece, h),
		text: make([]string, h), old: slices.Repeat([]bool{true}, h), changed: make([]bool, h),
	}
}

// SetCell changes a drawn cell, until the next drawing.
func (c *canvas) SetCell(x, y int, cell *uv.Cell) {
	if y < 0 || y >= len(c.text) {
		return
	}
	c.grid.SetCell(x, y, cell)
	c.old[y], c.changed[y] = true, true
}

// draw is layers over one another on an empty canvas, lowest Z first and
// those of the same Z in the order given. Layers have no layers of their own.
func (c *canvas) draw(layers []*lipgloss.Layer) {
	c.rows, c.was = c.was, c.rows
	for y := range c.rows {
		c.rows[y] = c.rows[y][:0]
	}
	layers = slices.Clone(layers)
	slices.SortStableFunc(layers, func(a, b *lipgloss.Layer) int { return a.GetZ() - b.GetZ() })
	split := make([]splitLayer, len(layers))
	for i, l := range layers {
		var last splitLayer
		if i < len(c.layers) {
			last = c.layers[i]
		}
		s := splitAs(l.GetContent(), last)
		split[i] = s
		if s.w == 0 {
			continue
		}
		for j, row := range s.rows {
			if y := l.GetY() + j; y >= 0 && y < len(c.rows) {
				c.rows[y] = append(c.rows[y], piece{x: l.GetX(), w: s.w, text: row})
			}
		}
	}
	c.layers = split
	for y, pieces := range c.rows {
		if !c.changed[y] && slices.Equal(pieces, c.was[y]) {
			continue
		}
		line := c.Line(y)
		for x := range line {
			line[x] = uv.EmptyCell
		}
		for _, p := range pieces {
			uv.NewStyledString(p.text).Draw(c.grid, uv.Rect(p.x, y, p.w, 1))
		}
		c.old[y], c.changed[y] = true, false
	}
}

// Render is the canvas as styled text, with no spaces at the ends of rows.
func (c *canvas) Render() string {
	for y, old := range c.old {
		if old {
			c.text[y], c.old[y] = strings.TrimRight(c.Line(y).Render(), " "), false
		}
	}
	return strings.Join(c.text, "\n")
}

// splitAs is content as rows, using what last, the layer in its place in the
// drawing before, has worked out for the rows they share.
func splitAs(content string, last splitLayer) splitLayer {
	if content == last.content && last.lines != nil {
		return last
	}
	s := splitLayer{content: content, lines: strings.Split(content, "\n")}
	s.rows, s.widths = s.lines, make([]int, len(s.lines))
	open := ""
	for i, line := range s.lines {
		if i < len(last.lines) && line == last.lines[i] {
			s.widths[i] = last.widths[i]
		} else {
			s.widths[i] = ansi.StringWidth(line)
		}
		s.w = max(s.w, s.widths[i])
		if open == "" && closesStyle(line) {
			continue
		}
		if open != "" {
			if &s.rows[0] == &s.lines[0] {
				s.rows = slices.Clone(s.lines)
			}
			s.rows[i] = open + line
		}
		open = leftOpen(s.rows[i])
	}
	return s
}

// closesStyle reports whether a row that starts plain plainly ends plain: it
// has no escape codes, or colours only and a reset after the last of them.
func closesStyle(row string) bool {
	if strings.Contains(row, "\u009b") || strings.Contains(row, "\u009d") {
		return false // codes as one character
	}
	at := strings.LastIndexByte(row, ansi.ESC)
	if at < 0 {
		return true
	}
	end := row[at:]
	return (strings.HasPrefix(end, "\x1b[m") || strings.HasPrefix(end, "\x1b[0m")) && !strings.Contains(row, "\x1b]")
}

// leftOpen is the codes that put the style and link a row ends with in place
// again, "" when it ends plain.
func leftOpen(row string) string {
	var style uv.Style
	var link uv.Link
	p := ansi.GetParser()
	defer ansi.PutParser(p)
	var state byte
	for row != "" {
		seq, _, n, next := ansi.DecodeSequence(row, state, p)
		switch {
		case ansi.HasCsiPrefix(seq) && p.Command() == 'm':
			uv.ReadStyle(p.Params(), &style)
		case ansi.HasOscPrefix(seq) && p.Command() == 8:
			uv.ReadLink(p.Data(), &link)
		}
		row, state = row[n:], next
	}
	open := ""
	if !style.IsZero() {
		open = style.String()
	}
	if !link.IsZero() {
		open += ansi.SetHyperlink(link.URL, link.Params)
	}
	return open
}
