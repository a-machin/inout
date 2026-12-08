package view

// This file is how the record is laid out: lines built from coloured
// pieces, the things Enter acts on, wrapping, and the progress bar.

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// red is InOut's red (its tab symbols' and repo colours'), for a blocked
// plan: the colours a space tab is given have no red of their own.
const red = "#f7768e"

// palette is InOut's colours by name (text, muted, accent, needs_you and
// the rest, and red). One missing is drawn in the terminal's own colour.
type palette map[string]color.Color

func paletteOf(c Colours) palette {
	p := palette{"red": lipgloss.Color(red)}
	for name, hex := range c {
		p[name] = lipgloss.Color(hex)
	}
	return p
}

func (p palette) colour(name string) color.Color {
	if c, ok := p[name]; ok {
		return c
	}
	return lipgloss.NoColor{}
}

// fg is text in colour name.
func (p palette) fg(name string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(p.colour(name))
}

// badge is text on colour name, as InOut draws a badge: the window's
// background colour on it, bold.
func (p palette) badge(name string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(p.colour("background")).Background(p.colour(name)).Bold(true)
}

// targetKind is what Enter does on a target.
type targetKind int

const (
	targetLink     targetKind = iota + 1 // opens url in the browser
	targetTab                            // goes to tab
	targetFold                           // opens or folds fold
	targetFollowUp                       // asks text in the Ask
)

// target is something on the record Enter acts on, and where it's drawn.
type target struct {
	kind             targetKind
	line, col, width int
	url, tab, title  string
	text, fold       string
}

// canvas is the record being drawn, w cells wide, with the target at sel
// drawn picked.
type canvas struct {
	w       int
	p       palette
	sel     int
	lines   []string
	targets []target
}

// seg is a piece of a line in its style.
type seg struct {
	text string
	st   lipgloss.Style
}

// row is a line being built.
type row struct {
	c   *canvas
	b   strings.Builder
	col int
}

func (c *canvas) row() *row { return &row{c: c} }

func (c *canvas) blank() { c.lines = append(c.lines, "") }

// put adds s in st.
func (r *row) put(s string, st lipgloss.Style) *row {
	if s != "" {
		r.b.WriteString(st.Render(s))
		r.col += ansi.StringWidth(s)
	}
	return r
}

// pad adds spaces up to column to.
func (r *row) pad(to int) *row {
	if to > r.col {
		r.b.WriteString(strings.Repeat(" ", to-r.col))
		r.col = to
	}
	return r
}

// target adds segs as a target t, highlighted when it's the one picked.
func (r *row) target(t target, segs ...seg) *row {
	t.line, t.col = len(r.c.lines), r.col
	picked := len(r.c.targets) == r.c.sel
	for _, s := range segs {
		st := s.st
		if picked {
			st = st.Background(r.c.p.colour("highlight"))
		}
		r.put(s.text, st)
		t.width += ansi.StringWidth(s.text)
	}
	r.c.targets = append(r.c.targets, t)
	return r
}

func (r *row) end() { r.c.lines = append(r.c.lines, r.b.String()) }

// heading is a section's title in the accent colour with a rule to the
// edge, after a blank line unless it's the first line.
func (c *canvas) heading(title string) {
	if len(c.lines) > 0 {
		c.blank()
	}
	r := c.row().put(" ", lipgloss.Style{}).put(title, c.p.fg("accent").Bold(true))
	if n := c.w - 2 - ansi.StringWidth(title); n > 0 {
		r.put(" "+strings.Repeat("─", n), c.p.fg("border"))
	}
	r.end()
}

// rule is a line across the width.
func (c *canvas) rule() {
	c.row().put(strings.Repeat("─", max(c.w, 1)), c.p.fg("border")).end()
}

// wrap breaks s at spaces into lines of first cells, then rest cells. A
// word longer than a line is broken where it has to be.
func wrap(s string, first, rest int) []string {
	var out []string
	room := max(first, 1)
	line := ""
	flush := func() {
		out = append(out, line)
		line, room = "", max(rest, 1)
	}
	for _, word := range strings.Fields(s) {
		for word != "" {
			w := ansi.StringWidth(word)
			switch {
			case line == "" && w <= room:
				line, word = word, ""
			case line == "":
				piece := ansi.Truncate(word, room, "")
				if piece == "" {
					piece = string([]rune(word)[:1])
				}
				line, word = piece, word[len(piece):]
				flush()
			case ansi.StringWidth(line)+1+w <= room:
				line, word = line+" "+word, ""
			default:
				flush()
			}
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// fit is s cut to w cells with … when it's longer.
func fit(s string, w int) string { return ansi.Truncate(s, max(w, 0), "…") }

// eighths are the partial cells of a bar.
var eighths = []string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉"}

// bar adds a bar cells wide, percent full in colour name: whole cells, the
// partial one in eighths sitting on the track, then the track (spaces on
// a background, so it copies as blank).
func (r *row) bar(percent, cells int, name string) *row {
	p := r.c.p
	n := cells * 8 * percent / 100
	full, part := n/8, eighths[n%8]
	track := lipgloss.NewStyle().Background(p.colour("border"))
	r.put(strings.Repeat("█", full), p.fg(name))
	if part != "" {
		r.put(part, p.fg(name).Background(p.colour("border")))
		full++
	}
	return r.put(strings.Repeat(" ", max(cells-full, 0)), track)
}

// barColour is the colour of a plan's bar: red with a task blocked, the
// needs-you colour while the tab waits on A, the accent while a task is
// under way, else the done colour.
func barColour(tasks []record.Task, state string) string {
	colour := "done"
	for _, t := range tasks {
		switch t.State {
		case "blocked":
			return "red"
		case "in_progress":
			colour = "accent"
		}
	}
	if state == "needs_you" {
		return "needs_you"
	}
	return colour
}

// percentOf is a plan's percentage, as the record's own: a task done
// counts 1 and one in progress a half, rounded down.
func percentOf(tasks []record.Task) int {
	p, _, _ := record.Dossier{Tasks: tasks}.Progress()
	return p
}
