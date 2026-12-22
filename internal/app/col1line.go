package app

// This file draws one row of column 1, for both its blocks: a mark for the
// row the screen is on, the text, and counts or a key at the right. The
// name is what gives way when a row doesn't fit, never its counts.

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/theme"
)

// seg is a piece of a row in one style.
type seg struct {
	text string
	fg   color.Color
	bold bool
}

func segsWidth(segs []seg) int {
	w := 0
	for _, s := range segs {
		w += ansi.StringWidth(s.text)
	}
	return w
}

// col1Line is a row of column 1 as parts: lead then name then tail at the
// left, right at the right. open marks the row the screen is on with a bar
// in colour at its first cell; selected gives it the selected background.
type col1Line struct {
	open     bool
	selected bool
	waits    bool // it needs A
	drop     bool // what is being dragged would go here
	lead     []seg
	name     seg
	tail     []seg
	right    []seg
}

// draw is the row exactly w cells wide.
func (l col1Line) draw(m *Model, w int) string {
	mark := seg{text: " "}
	if l.open {
		mark = seg{text: "▎", fg: m.theme.Focus}
	}
	fixed := 1 + segsWidth(l.lead) + segsWidth(l.tail)
	right := segsWidth(l.right)
	gap := 0
	if right > 0 {
		gap = 1
	}
	name := l.name
	name.bold = name.bold || l.open
	name.text = ansi.Truncate(name.text, max(w-fixed-right-gap, 0), "…")
	pad := max(w-fixed-right-ansi.StringWidth(name.text), 0)
	segs := append([]seg{mark}, l.lead...)
	segs = append(append(segs, name), l.tail...)
	segs = append(append(segs, seg{text: strings.Repeat(" ", pad)}), l.right...)
	var b strings.Builder
	for _, s := range segs {
		if s.text == "" {
			continue
		}
		st := lipgloss.NewStyle().Bold(s.bold)
		if s.fg != nil {
			st = st.Foreground(s.fg)
		}
		switch {
		case l.drop:
			st = st.Background(m.theme.Hover)
			if s.fg != nil {
				st = st.Foreground(theme.Readable(s.fg, m.theme.Hover))
			}
		case l.selected:
			st = st.Background(m.theme.Selected)
		case l.open:
			st = st.Background(m.theme.Open)
		case l.waits:
			st = st.Background(m.theme.Waits)
		}
		b.WriteString(st.Render(s.text))
	}
	return fit(b.String(), w)
}

// countSegs is counts as a row shows them at its right: ◌ working, ● needs
// A, ✦ flagged, each left out at 0, and ✓ when there's nothing but done.
func (m *Model) countSegs(c col1Counts) []seg {
	var out []seg
	for _, p := range []struct {
		sign string
		n    int
		fg   color.Color
	}{{"◌", c.Working, m.theme.Working}, {"●", c.NeedsYou, m.theme.NeedsYou}, {"✦", c.Flagged, m.theme.NeedsYou}} {
		if p.n > 0 {
			out = addSeg(out, seg{text: p.sign + strconv.Itoa(p.n), fg: p.fg})
		}
	}
	if len(out) == 0 && c.Done > 0 {
		out = []seg{{text: "✓", fg: m.theme.Done}}
	}
	return out
}

// addSeg adds s to segs with a space between.
func addSeg(segs []seg, s seg) []seg {
	if len(segs) > 0 {
		segs = append(segs, seg{text: " "})
	}
	return append(segs, s)
}
