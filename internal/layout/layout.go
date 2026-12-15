// Package layout works out where things go in an app window.
package layout

import (
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/settings"
)

// RailCols is the rail's width with its border. The full bar, whose width is
// the tabBarWidth setting, shows when the window leaves at least
// minTabCols beside it, a rail from minBarWindow columns, and below that
// there is no bar.
const (
	RailCols     = 4
	minBarWindow = 60
	minTabCols   = 72
)

// FrameCols and FrameRows are what the frame round the tab's terminal takes:
// its border on each side. The frame shows when the room beside the bar and
// above the strip is at least minFrameCols×minFrameRows.
const (
	FrameCols, FrameRows       = 2, 2
	minFrameCols, minFrameRows = 16, 4
)

// BarCols is the tab bar's width in a window of cols columns when the full
// bar is width wide: none when zoomed or too narrow, a rail when the user
// chose one or the window is under width+72 columns, otherwise the full bar.
func BarCols(cols, width int, rail, zoom bool) int {
	switch {
	case zoom || cols < minBarWindow:
		return 0
	case rail || cols < width+minTabCols:
		return RailCols
	}
	return width
}

// BodyRows is the rows above the strip, where the bar and the framed tab go.
func BodyRows(rows int) int { return max(rows-1, 1) }

// Framed reports whether the tab beside a bar barCols wide gets its frame.
func Framed(cols, rows, barCols int) bool {
	return cols-barCols >= minFrameCols && BodyRows(rows) >= minFrameRows
}

// PanelMaxCols is the widest a panel docked down the right of the window
// gets (help), and minPanelWindow the narrowest window that has one.
const (
	PanelMaxCols   = 40
	minPanelWindow = 80
)

// PanelCols is the width of a panel docked down the right of a window cols
// wide: 40, or a third of the window when that is less, and none below 80
// columns.
func PanelCols(cols int) int {
	if cols < minPanelWindow {
		return 0
	}
	return min(PanelMaxCols, cols/3)
}

// Plugin panels' width: never under minPluginPanelCols, never over
// maxPluginPanelPct of the window, and 40% when the width is missing or
// isn't one.
const (
	minPluginPanelCols = 30
	maxPluginPanelPct  = 60
	defaultPanelPct    = 40
)

// PluginPanelCols is the width of a plugin's panel docked down the right of
// a window cols wide. width is columns ("48") or a share of the window
// ("40%"); the result is never under 30 columns or over 60% of the window,
// and none below 80 columns, as for PanelCols.
func PluginPanelCols(cols int, width string) int {
	if cols < minPanelWindow {
		return 0
	}
	want := cols * defaultPanelPct / 100
	if pct, ok := strings.CutSuffix(strings.TrimSpace(width), "%"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(pct)); err == nil && n > 0 {
			want = cols * n / 100
		}
	} else if n, err := strconv.Atoi(strings.TrimSpace(width)); err == nil && n > 0 {
		want = n
	}
	return max(min(want, cols*maxPluginPanelPct/100), minPluginPanelCols)
}

// TabArea is the size of the tab in a window of cols×rows with the bar the
// window gets on its own (the default width) and no panel, never below 1×1.
func TabArea(cols, rows int) (w, h int) {
	return TabAreaFor(cols, rows, BarCols(cols, settings.DefaultTabBarWidth, false, false), 0)
}

// TabAreaFor is the size of the tab's terminal beside a bar barCols wide
// and a panel panelCols wide docked on the right: less the strip and, when
// it shows, the frame. It is the size the program is given, so everything
// drawn in the tab works from it.
func TabAreaFor(cols, rows, barCols, panelCols int) (w, h int) {
	cols -= panelCols
	w, h = cols-barCols, BodyRows(rows)
	if Framed(cols, rows, barCols) {
		w, h = w-FrameCols, h-FrameRows
	}
	return max(w, 1), max(h, 1)
}

// The shell is two columns and a terminal, with a one-row bottom bar under
// the columns. The columns have a widest and a narrowest, and the program
// in the terminal never gets less than 80 columns while anything shows
// beside it: TermMin is that and its frame.
const (
	Col1Max   = 32
	Col2Max   = 37
	Col2Min   = 28
	StripCols = 10
	TermMin   = 80 + FrameCols
)

// The narrowest window that shows both columns whole, the one that shows
// column 1 as a strip with column 2 beside it, and the one that shows the
// rail.
const (
	FullFrom  = 140
	StripFrom = StripCols + Col2Min + TermMin
	RailFrom  = RailCols + TermMin
)

// Rect is a rectangle of the window in cells, from its top-left corner.
type Rect struct{ X, Y, W, H int }

// ShellMode is how much of the shell's columns shows.
type ShellMode int

const (
	// ShellFull shows both columns, the terminal and the bottom bar.
	ShellFull ShellMode = iota
	// ShellTermOnly shows the terminal and the bottom bar only, for a window
	// too narrow for anything beside the terminal's minimum, or when zoomed.
	ShellTermOnly
	// ShellStrip is ShellFull with column 1 a narrow strip.
	ShellStrip
	// ShellRail shows the rail, a symbol a project, in place of both columns.
	ShellRail
)

// Shell is where each part of the window goes. What a mode doesn't show is
// the zero Rect.
type Shell struct {
	Mode             ShellMode
	Col1, Col2, Foot Rect
	Rail             Rect
	// Over is the column drawn over the rest (SlideOut), 1 or 2, 0 for none.
	Over      int
	Bar, Term Rect
}

// Columns reports whether both columns have a place of their own beside the
// terminal, column 1 whole or as a strip.
func (s Shell) Columns() bool { return s.Mode == ShellFull || s.Mode == ShellStrip }

// SlideOut is s with column col (1 or 2) at its widest over whatever is at
// the window's left. Nothing else moves, so the terminal keeps its size.
func (s Shell) SlideOut(col int) Shell {
	r := Rect{0, 0, Col1Max, s.Bar.Y}
	if col == 2 {
		r.W = Col2Max
	}
	r.W = min(r.W, s.Term.X+s.Term.W)
	if s.Over = col; col == 2 {
		s.Col2 = r
	} else {
		s.Col1 = r
	}
	return s
}

// ShellFor lays out a window of cols×rows. From FullFrom columns both
// columns show, at their widest when there's room for them and the
// terminal's minimum and otherwise sharing what that leaves, column 1
// getting 224 parts in 480. From StripFrom column 1 is the strip and
// column 2 takes what the terminal's minimum leaves, up to its widest. From
// RailFrom the rail stands in for both, and under that, or when zoom is
// set, the terminal has the window. Whole, column 1 stops a row short of
// column 2 to leave its foot. The bottom bar sits under both columns, so
// column 2 reaches down to it, or under everything when they don't show.
func ShellFor(cols, rows int, zoom bool) Shell {
	switch {
	case zoom || cols < RailFrom:
		return Shell{
			Mode: ShellTermOnly,
			Term: Rect{0, 0, cols, rows - 1},
			Bar:  Rect{0, rows - 1, cols, 1},
		}
	case cols < StripFrom:
		return Shell{
			Mode: ShellRail,
			Rail: Rect{0, 0, RailCols, rows - 1},
			Term: Rect{RailCols, 0, cols - RailCols, rows - 1},
			Bar:  Rect{0, rows - 1, cols, 1},
		}
	}
	s := Shell{Mode: ShellFull}
	c1, c2 := Col1Max, Col2Max
	avail := cols - TermMin
	if cols < FullFrom {
		s.Mode = ShellStrip
		c1, c2 = StripCols, min(avail-StripCols, Col2Max)
		s.Col1 = Rect{0, 0, c1, rows - 1}
	} else {
		if avail < Col1Max+Col2Max {
			c1 = min(avail*224/480, Col1Max)
			c2 = min(avail-c1, Col2Max)
		}
		s.Col1 = Rect{0, 0, c1, rows - 2}
		s.Foot = Rect{0, rows - 2, c1, 1}
	}
	s.Col2 = Rect{c1, 0, c2, rows - 1}
	s.Bar = Rect{0, rows - 1, c1 + c2, 1}
	s.Term = Rect{c1 + c2, 0, cols - c1 - c2, rows}
	return s
}
