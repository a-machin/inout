// Package layout works out where things go in an app window.
package layout

import (
	"strconv"
	"strings"
)

// FullBarCols and RailCols are the tab bar's widths with its border. The
// full bar shows from fullBarWindow columns, a rail from minBarWindow, and
// below that there is no bar.
const (
	FullBarCols, RailCols       = 28, 4
	minBarWindow, fullBarWindow = 60, 100
)

// FrameCols and FrameRows are what the frame round the tab's terminal takes:
// its border on each side. The frame shows when the room beside the bar and
// above the strip is at least minFrameCols×minFrameRows.
const (
	FrameCols, FrameRows       = 2, 2
	minFrameCols, minFrameRows = 16, 4
)

// BarCols is the tab bar's width in a window of cols columns: none when
// zoomed or too narrow, a rail when the user chose one or the window is
// under 100 columns, otherwise the full bar.
func BarCols(cols int, rail, zoom bool) int {
	switch {
	case zoom || cols < minBarWindow:
		return 0
	case rail || cols < fullBarWindow:
		return RailCols
	}
	return FullBarCols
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
// window gets on its own and no panel, never below 1×1.
func TabArea(cols, rows int) (w, h int) {
	return TabAreaFor(cols, rows, BarCols(cols, false, false), 0)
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
