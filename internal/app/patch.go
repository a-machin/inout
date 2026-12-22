package app

// This file turns an edit's two excerpts into the lines of a patch, which
// the Changes page and the timeline draw.

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// patchContext is how many unchanged lines show round a change.
const patchContext = 3

// patch is one edit: the unchanged lines before it, what went, what came and
// the unchanged lines after.
type patch struct {
	lead, removed, added, tail []string
}

func patchOf(before, after string) patch {
	b, a := patchSource(before), patchSource(after)
	p := 0
	for p < len(b) && p < len(a) && b[p] == a[p] {
		p++
	}
	s := 0
	for s < len(b)-p && s < len(a)-p && b[len(b)-1-s] == a[len(a)-1-s] {
		s++
	}
	return patch{
		lead: b[p-min(p, patchContext) : p], removed: b[p : len(b)-s], added: a[p : len(a)-s],
		tail: b[len(b)-s : len(b)-s+min(s, patchContext)],
	}
}

// patchSource is text as lines made safe to draw, their indents kept.
func patchSource(text string) []string {
	if text == "" {
		return nil
	}
	var out []string
	for _, l := range strings.Split(strings.TrimSuffix(strings.ReplaceAll(text, "\t", "    "), "\n"), "\n") {
		out = append(out, strings.TrimPrefix(cleanWhole("|"+l), "|"))
	}
	return out
}

// lines is the patch drawn w cells wide, in one column or, split, with what
// went beside what came.
func (p patch) lines(m *Model, w int, split bool) []string {
	context := lipgloss.NewStyle().Foreground(m.theme.Muted)
	gone := lipgloss.NewStyle().Foreground(m.theme.Red).Background(m.theme.Gone)
	came := lipgloss.NewStyle().Foreground(m.theme.Done).Background(m.theme.Came)
	var out []string
	wrap := func(s string, n int) []string { return strings.Split(ansi.Hardwrap(s, max(n, 2), true), "\n") }
	if !split {
		add := func(sign string, lines []string, style lipgloss.Style) {
			for _, l := range lines {
				sign := sign // on the first row of a line that wraps
				for _, part := range wrap(l, w-4) {
					out = append(out, "  "+filled(sign+part, w-2, style))
					sign = "  "
				}
			}
		}
		add("  ", p.lead, context)
		add("− ", p.removed, gone)
		add("+ ", p.added, came)
		add("  ", p.tail, context)
		return out
	}
	half := max((w-5)/2, 8)
	rule := lipgloss.NewStyle().Foreground(m.theme.Border).Render("│")
	// A line's sign is on its first row alone, and the rest line up under it.
	signed := func(l string) []string {
		if l == "" {
			return nil
		}
		sign, text := string([]rune(l)[:2]), string([]rune(l)[2:])
		out := wrap(text, half-2)
		for i := range out {
			out[i], sign = sign+out[i], "  "
		}
		return out
	}
	row := func(l, r string, ls, rs lipgloss.Style) {
		left, right := signed(l), signed(r)
		for i := range max(len(left), len(right)) {
			var a, b string
			if i < len(left) {
				a = left[i]
			}
			if i < len(right) {
				b = right[i]
			}
			out = append(out, "  "+filled(a, half, ls)+" "+rule+" "+filled(b, half, rs))
		}
	}
	for _, l := range p.lead {
		row("  "+l, "  "+l, context, context)
	}
	for i := range max(len(p.removed), len(p.added)) {
		var l, r string
		if i < len(p.removed) {
			l = "− " + p.removed[i]
		}
		if i < len(p.added) {
			r = "+ " + p.added[i]
		}
		row(l, r, gone, came)
	}
	for _, l := range p.tail {
		row("  "+l, "  "+l, context, context)
	}
	return out
}

// filled is a line of a patch in style, its background all of w cells when it
// has one and the line has anything on it.
func filled(line string, w int, style lipgloss.Style) string {
	if line == "" {
		return strings.Repeat(" ", w)
	}
	return style.Render(fit(line, w))
}
