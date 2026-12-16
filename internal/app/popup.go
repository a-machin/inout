package app

import (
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

// menuColumns lays groups out in columns at most h lines tall, filling each
// with whole groups in order, so in as few columns as hold them all. When w
// hasn't room for that, columns come off the end, and so do the last lines of
// a group taller than h; all is then false. The first column always stays,
// however narrow w is.
func menuColumns(groups []keys.MenuGroup, w, h int) (cols []menuColumn, all bool) {
	all = true
	var lines [][]menuLine
	for _, g := range groups {
		group := []menuLine{{Title: strings.ToUpper(string(g.Title))}}
		for _, it := range g.Items {
			group = append(group, menuLine{Key: it.Shown, Label: it.Label})
		}
		if last := len(lines) - 1; last >= 0 && len(lines[last])+1+len(group) <= h {
			lines[last] = append(append(lines[last], menuLine{}), group...)
			continue
		}
		if len(group) > h {
			group, all = group[:max(h, 0)], false
		}
		if len(group) > 0 {
			lines = append(lines, group)
		}
	}
	used := 0
	for i, ls := range lines {
		c := menuColumn{lines: ls}
		for _, l := range ls {
			c.keyW = max(c.keyW, ansi.StringWidth(l.Key))
		}
		for _, l := range ls {
			c.w = max(c.w, ansi.StringWidth(l.Title), c.keyW+menuKeyGap+ansi.StringWidth(l.Label))
		}
		if i > 0 {
			used += menuColumnGap
		}
		if used += c.w; used > w {
			all = false
			if i > 0 {
				break
			}
		}
		cols = append(cols, c)
	}
	return cols, all
}

// popup draws the prefix menu on the raised background: every key after the
// prefix by group (keys.Keymap.Menu), in columns, then a dim line on what the
// prefix passes on to the program. In a window too small for all of it that
// line says where the rest is.
func (m *Model) popup() string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	dim, keyStyle, label := base.Foreground(t.Muted), base.Foreground(t.Accent).Bold(true), base.Foreground(t.Text)

	// Less the borders, a space inside each side, and the last line with the
	// empty one over it.
	w, h := m.popupRoom()
	w, h = max(w-4, 1), h-4
	cols, all := menuColumns(m.keymap.Menu(), w, h)
	prefix := m.keymap.Prefix()
	last := prefix + " again, or a direct key, goes to the program"
	if !all || ansi.StringWidth(last) > w {
		last = strings.TrimPrefix(m.keymap.PrefixKeyFor(keys.Help), prefix+" ") + " has every key"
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
	if len(body) > 0 {
		body = append(body, "")
	}
	body = append(body, dim.Render(last))
	inner := min(max(columnsWidth(cols), ansi.StringWidth(last)), w)
	for i, l := range body {
		body[i] = base.Render(" ") + fitStyled(l, inner, base) + base.Render(" ")
	}
	return lipgloss.NewStyle().Border(t.Edge).BorderForeground(focusBorder).BorderBackground(t.Raised).Render(strings.Join(body, "\n"))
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
