package app

import (
	"cmp"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
)

// menuLine is one line of a column of the prefix menu: a group's title, a
// key with its label, or nothing, between two groups.
type menuLine struct{ Title, Key, Label string }

// menuColumn is a column of the prefix menu, as wide as its widest line.
// keyW is the width of its keys.
type menuColumn struct {
	lines   []menuLine
	keyW, w int
}

// The spaces between a key and its label, and between two columns.
const (
	menuKeyGap    = 2
	menuColumnGap = 3
)

// menuColumns lays groups out in columns that fit in w by h, as short as the
// width allows. When no height up to h is wide enough for all of them, columns
// come off the end and all is false. The first column always stays, however
// narrow w is.
func menuColumns(groups []keys.MenuGroup, w, h int) (cols []menuColumn, all bool) {
	if h < 1 {
		return nil, false
	}
	tallest := 1
	for _, g := range groups {
		tallest = max(tallest, 1+len(g.Items))
	}
	for at := min(tallest, h); at <= h; at++ {
		if cols = fillColumns(groups, at, false); columnsWidth(cols) <= w {
			return cols, true
		}
	}
	// On short terminals, trade the blank line between groups for
	// keeping every command visible. Repeat a split group's heading.
	if tight := fillColumns(groups, h, true); columnsWidth(tight) <= w {
		return tight, true
	}
	// Shorter still, a group goes on from wherever the one before it ends.
	if flowed := flowColumns(groups, h); columnsWidth(flowed) <= w {
		return flowed, true
	}
	for len(cols) > 1 && columnsWidth(cols) > w {
		cols = cols[:len(cols)-1]
	}
	return cols, false
}

// fillColumns fills columns of at most h lines with groups in order. A group
// is kept whole, unless it is taller than h by itself: then it goes on into
// the next column.
func fillColumns(groups []keys.MenuGroup, h int, compact bool) []menuColumn {
	var cols []menuColumn
	for _, g := range groups {
		lines := []menuLine{{Title: strings.ToUpper(string(g.Title))}}
		for _, it := range g.Items {
			lines = append(lines, menuLine{Key: it.Shown, Label: it.Label})
		}
		if n := len(cols); n > 0 && len(cols[n-1].lines)+1+len(lines) <= h {
			cols[n-1].lines = append(append(cols[n-1].lines, menuLine{}), lines...)
			continue
		}
		if n := len(cols); compact && n > 0 && len(cols[n-1].lines)+len(lines) == h {
			cols[n-1].lines = append(cols[n-1].lines, lines...)
			continue
		}
		if compact && h > 1 && len(lines) > h {
			for part := range slices.Chunk(lines[1:], h-1) {
				cols = append(cols, menuColumn{lines: append([]menuLine{lines[0]}, part...)})
			}
			continue
		}
		for part := range slices.Chunk(lines, h) {
			cols = append(cols, menuColumn{lines: part})
		}
	}
	return sized(cols)
}

// flowColumns fills columns of at most h lines with groups one after another,
// with no blank lines. A group that reaches the end of a column goes on in the
// next under its title again, and a title is never the last line of one.
func flowColumns(groups []keys.MenuGroup, h int) []menuColumn {
	h = max(h, 2) // a title and a key
	cols := []menuColumn{{}}
	for _, g := range groups {
		title := menuLine{Title: strings.ToUpper(string(g.Title))}
		for i, it := range g.Items {
			c := &cols[len(cols)-1]
			if n := len(c.lines); n == h || i == 0 && n+2 > h {
				cols = append(cols, menuColumn{})
				c = &cols[len(cols)-1]
			}
			if i == 0 || len(c.lines) == 0 {
				c.lines = append(c.lines, title)
			}
			c.lines = append(c.lines, menuLine{Key: it.Shown, Label: it.Label})
		}
	}
	return sized(cols)
}

// sized is cols with their widths worked out.
func sized(cols []menuColumn) []menuColumn {
	for i := range cols {
		c := &cols[i]
		for _, l := range c.lines {
			c.keyW = max(c.keyW, ansi.StringWidth(l.Key))
		}
		for _, l := range c.lines {
			c.w = max(c.w, ansi.StringWidth(l.Title), c.keyW+menuKeyGap+ansi.StringWidth(l.Label))
		}
	}
	return cols
}

// popup draws the prefix menu on the raised background: every key after the
// prefix by group (keys.Keymap.Menu), in columns, then a dim line on what the
// prefix passes on to the program. In a window too small for all of it that
// line says where the rest is.
func (m *Model) popup() string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	dim, keyStyle, label := base.Foreground(t.Muted), base.Foreground(t.Focus).Bold(true), base.Foreground(t.Text)

	// Less the borders, a space inside each side, and the last line with the
	// empty one over it.
	w, h := m.popupRoom()
	w, h = max(w-4, 1), h-4
	cols, all := menuColumns(m.keymap.Menu(), w, h)
	gap := true // between the columns and the last line
	if !all {
		// Without the empty line it may all fit: at 80x24 it does.
		if tight, fits := menuColumns(m.keymap.Menu(), w, h+1); fits {
			cols, all, gap = tight, true, false
		}
	}
	prefix := m.keymap.Prefix()
	last := prefix + " again, or a direct key, goes to the program"
	switch {
	case !all:
		last = "help, in the palette, has every key"
		if k := cmp.Or(strings.TrimPrefix(m.keymap.PrefixKeyFor(keys.Help), prefix+" "), m.keymap.KeyFor(keys.Help)); k != "" {
			last = k + " has every key"
		}
	case ansi.StringWidth(last) > w:
		last = prefix + " again goes to the program"
	}

	var body []string
	for i, c := range cols {
		for y := range max(len(body), len(c.lines)) {
			if y == len(body) { // taller than the columns before it
				body = append(body, base.Render(strings.Repeat(" ", columnsWidth(cols[:i]))))
			}
			if i > 0 {
				body[y] += base.Render(strings.Repeat(" ", menuColumnGap))
			}
			s := ""
			if y < len(c.lines) {
				if l := c.lines[y]; l.Title != "" {
					s = dim.Render(l.Title)
				} else if l.Key != "" {
					s = fitStyled(keyStyle.Render(l.Key), c.keyW+menuKeyGap, base) + label.Render(l.Label)
				}
			}
			body[y] += fitStyled(s, c.w, base)
		}
	}
	if len(body) > 0 && gap {
		body = append(body, "")
	}
	body = append(body, dim.Render(last))
	inner := min(max(columnsWidth(cols), ansi.StringWidth(last)), w)
	for i, l := range body {
		body[i] = base.Render(" ") + fitStyled(l, inner, base) + base.Render(" ")
	}
	return lipgloss.NewStyle().Border(t.Edge).BorderForeground(m.theme.Focus).BorderBackground(t.Raised).Render(strings.Join(body, "\n"))
}

// columnsWidth is how wide cols are drawn, side by side.
func columnsWidth(cols []menuColumn) int {
	w := 0
	for i, c := range cols {
		if i > 0 {
			w += menuColumnGap
		}
		w += c.w
	}
	return w
}

// popupRoom is the most the popup can take where it goes (popupRect):
// bottom-left sits over the columns too, above the bottom bar, and the other
// corners are one cell in from the edges of the tab area.
func (m *Model) popupRoom() (w, h int) {
	if m.set.KeyPopup.Corner == "bottom-left" {
		return m.w, m.shellLayout().Bar.Y
	}
	w, h = m.tabArea()
	return w - 2, h - 2
}

// popupRect is where the popup goes. Bottom-left (the default) puts it at
// the screen's left edge, its bottom border on the row above the bottom
// bar, so it rises out of the bar that says the prefix is waiting. The other corners are one cell in from the
// edges of the tab area.
func (m *Model) popupRect() (x, y, w, h int) {
	p := m.popup()
	w, h = lipgloss.Width(p), lipgloss.Height(p)
	if m.set.KeyPopup.Corner == "bottom-left" {
		return 0, max(m.shellLayout().Bar.Y-h, 0), w, h
	}
	tabX, tabY := m.tabOrigin()
	tabW, tabH := m.tabArea()
	x, y = tabX+1, tabY+1
	corner := m.set.KeyPopup.Corner
	if strings.HasSuffix(corner, "right") {
		x = tabX + tabW - 1 - w
	}
	if strings.HasPrefix(corner, "bottom") {
		y = tabY + tabH - 1 - h
	}
	return max(x, tabX), max(y, tabY), w, h
}
