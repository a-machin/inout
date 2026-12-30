package app

// This file is the column of tabs down the left of the two floats: how wide
// it is, its rows drawn and scrolled, and which row a click is on.

import (
	"slices"
	"strconv"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// floatRow is one row of a float's tab column: a tab, a heading, + New shell,
// or nothing.
type floatRow struct {
	Key string // a permanent tab's name or a server tab's id; "" for a heading or + New shell
	N   int    // its number, 0 for none; one over 9 isn't drawn, as the prefix only reaches 9
	// Mark is the tab's mark, ● or ✦ on one waiting on A; Title its name, or
	// the heading's; Hint a permanent tab's key as it's drawn ("^⇧s").
	Mark, Title, Hint string
	Waiting           bool // draws Mark in purple
	Count             int  // how many wait in it, after its name, which is cut to fit it
	New               bool // the + New shell row: the last one, with nothing else set
}

// floatColW is the column's width, and floatColNarrow its width when
// floatColW and the line after it would leave the tab under floatTabMin.
const floatColW, floatColNarrow, floatTabMin = 28, 5, 70

// floatColumn is the column's width for a frame inner cells wide.
func floatColumn(inner int) int {
	if inner-floatColW-1 < floatTabMin {
		return floatColNarrow
	}
	return floatColW
}

// floatScroll is how many of rows scroll in a column h high, and how many of
// those show at once. All of them do when they fit. When they don't, + New
// shell isn't one of them: it stays on the last row.
func floatScroll(rows []floatRow, h int) (n, room int) {
	n, h = len(rows), max(h, 0)
	if n > h && rows[n-1].New {
		return n - 1, max(h-1, 0)
	}
	return n, min(n, h)
}

// floatTop is the first row to draw in a column h high that was drawn from
// top: the nearest to it that has the row keyed on in view.
func floatTop(rows []floatRow, on string, top, h int) int {
	n, room := floatScroll(rows, h)
	if i := slices.IndexFunc(rows, func(r floatRow) bool { return r.Key == on }); on != "" && i >= 0 {
		top = max(min(top, i), i-room+1)
	}
	return max(min(top, n-room), 0)
}

// floatRowsShown is the rows a column h high has when it's scrolled to top,
// from its first line down.
func floatRowsShown(rows []floatRow, top, h int) []floatRow {
	n, room := floatScroll(rows, h)
	top = max(min(top, n-room), 0)
	shown := slices.Clone(rows[top : top+room])
	if h > room {
		shown = append(shown, rows[n:]...)
	}
	return shown
}

// drawFloatRows is the column, h rows of w cells, scrolled to top: the row
// keyed on is the tab showing. At floatColNarrow a tab is its number and mark.
func (m *Model) drawFloatRows(rows []floatRow, on string, top, w, h int) []string {
	out := make([]string, max(h, 0))
	shown := floatRowsShown(rows, top, h)
	for y := range out {
		var r floatRow
		if y < len(shown) {
			r = shown[y]
		}
		out[y] = m.drawFloatRow(r, r.Key != "" && r.Key == on, w)
	}
	return out
}

// drawFloatRow is row r, w cells wide, bold on the selected background when
// it's the tab showing.
func (m *Model) drawFloatRow(r floatRow, showing bool, w int) string {
	base := lipgloss.NewStyle()
	if showing {
		base = base.Bold(true).Background(m.theme.Selected)
	}
	text, muted := base.Foreground(m.theme.Text), base.Foreground(m.theme.Muted)
	narrow := w <= floatColNarrow
	switch {
	case r.New && narrow:
		return fitStyled(muted.Render(" +"), w, base)
	case r.New:
		return fitStyled(muted.Render(" + New shell"), w, base)
	case r.Key == "" && narrow:
		return fitStyled("", w, base)
	case r.Key == "":
		return fitStyled(muted.Render(" "+r.Title), w, base)
	}
	num, mark := " ", text
	if r.N > 0 && r.N <= 9 {
		num = strconv.Itoa(r.N)
	}
	if r.Waiting {
		mark = base.Foreground(m.theme.NeedsYou)
	}
	left := muted.Render(" "+num+" ") + mark.Render(r.Mark)
	if narrow {
		return fitStyled(left, w, base)
	}
	right := base.Render(" ")
	if r.Hint != "" {
		right = muted.Render(" " + r.Hint + " ")
	}
	title, count := cleanLine(r.Title), ""
	if r.Count > 0 {
		count = " " + strconv.Itoa(r.Count)
	}
	room := w - ansi.StringWidth(left+" "+count+right)
	if r.Hint != "" && ansi.StringWidth(title) == room+1 { // "Weekly suggestions": the cell after its key makes it whole
		right, room = muted.Render(" "+r.Hint), room+1
	}
	left = fitStyled(left+text.Render(" "+ansi.Truncate(title, room, "…")+count), w-ansi.StringWidth(right), base)
	return fitStyled(left+right, w, base)
}

// floatRowAt is the tab or + New shell drawn on line y of a column h high
// scrolled to top. ok is false on a heading and where there's nothing.
func floatRowAt(rows []floatRow, top, y, h int) (r floatRow, ok bool) {
	shown := floatRowsShown(rows, top, h)
	if y < 0 || y >= len(shown) {
		return floatRow{}, false
	}
	r = shown[y]
	return r, r.New || r.Key != ""
}
