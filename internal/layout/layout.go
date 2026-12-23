// Package layout works out where things go in an app window.
package layout

import "cmp"

// RailCols is the rail's width with its border.
const RailCols = 4

// FrameCols is what the border round the terminal takes, one on each side.
const FrameCols = 2

// The shell is two columns and a terminal, with a one-row bottom bar under
// all of them. The columns have a widest and a narrowest, and the program
// in the terminal never gets less than 80 columns while anything shows
// beside it: TermMin is that and its frame.
const (
	Col1Max   = 32
	Col2Max   = 37
	Col2Min   = 28
	StripCols = 10
	TermMin   = 80 + FrameCols
)

// Widest is the widest each column gets: Col1Max and Col2Max until the
// settings say otherwise. A zero one is those too.
type Widest struct{ Col1, Col2 int }

// The least and most the settings can give for a column's widest. The least
// is what the narrowest window with both whole gives it anyway.
const (
	Col1Least = 27
	Col1Most  = 60
	Col2Most  = 80
)

func (w Widest) orUsual() Widest {
	return Widest{cmp.Or(w.Col1, Col1Max), cmp.Or(w.Col2, Col2Max)}
}

// The narrowest window that shows both columns whole, the one that shows
// column 1 as a strip with column 2 beside it, and the one that shows the
// rail.
const (
	FullFrom  = 140
	StripFrom = StripCols + Col2Min + TermMin
	RailFrom  = RailCols + TermMin
)

// TopFrom is the shortest window that shows the top bar.
const TopFrom = 28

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
	Mode ShellMode
	// Top is the top bar, zero when it doesn't show.
	Top              Rect
	Col1, Col2, Foot Rect
	Rail             Rect
	// Over is the column drawn over the rest (SlideOut), 1 or 2, 0 for none.
	Over      int
	Bar, Term Rect
	// widest is what the columns may be, for SlideOut.
	widest Widest
}

// Columns reports whether both columns have a place of their own beside the
// terminal, column 1 whole or as a strip.
func (s Shell) Columns() bool { return s.Mode == ShellFull || s.Mode == ShellStrip }

// SlideOut is s with column col (1 or 2) at its widest over whatever is at
// the window's left. Nothing else moves, so the terminal keeps its size.
func (s Shell) SlideOut(col int) Shell {
	most := s.widest.orUsual()
	r := Rect{0, s.Term.Y, most.Col1, s.Bar.Y - s.Term.Y}
	if col == 2 {
		r.W = most.Col2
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
// getting 224 parts in 480 and whatever column 2 has no use for. From StripFrom column 1 is the strip and
// column 2 takes what the terminal's minimum leaves, up to its widest. From
// RailFrom the rail stands in for both, and under that, or when zoom is
// set, the terminal has the window. Whole, column 1 stops a row short of
// column 2 to leave its foot. The bottom bar runs the window's full width, under the
// columns and the terminal, so column 2 reaches down to it. compact keeps
// column 1 to the strip from StripFrom up. top puts the top bar over all of
// it in a window from TopFrom rows that isn't zoomed; it has the app's name
// and help, so column 1 takes the foot's row.
// widest is the most each column gets, however wide the window.
func ShellFor(cols, rows int, zoom, compact, top bool, widest Widest) Shell {
	s := shellAt(cols, rows, zoom, compact, top, widest.orUsual())
	s.widest = widest
	return s
}

func shellAt(cols, rows int, zoom, compact, top bool, widest Widest) Shell {
	if !top || zoom || rows < TopFrom {
		return shellFor(cols, rows, zoom, compact, widest)
	}
	s := shellFor(cols, rows-1, zoom, compact, widest)
	s.Col1.H += s.Foot.H
	s.Foot = Rect{}
	for _, r := range []*Rect{&s.Col1, &s.Col2, &s.Rail, &s.Term, &s.Bar} {
		if r.W > 0 {
			r.Y++
		}
	}
	s.Top = Rect{0, 0, cols, 1}
	return s
}

func shellFor(cols, rows int, zoom, compact bool, widest Widest) Shell {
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
	c1, c2 := widest.Col1, widest.Col2
	avail := cols - TermMin
	if cols < FullFrom || compact {
		s.Mode = ShellStrip
		c1, c2 = StripCols, min(avail-StripCols, widest.Col2)
		s.Col1 = Rect{0, 0, c1, rows - 1}
	} else {
		if avail < widest.Col1+widest.Col2 {
			c1 = min(avail*224/480, widest.Col1)
			c2 = min(avail-c1, widest.Col2)
			c1 = min(avail-c2, widest.Col1)
		}
		s.Col1 = Rect{0, 0, c1, rows - 2}
		s.Foot = Rect{0, rows - 2, c1, 1}
	}
	s.Col2 = Rect{c1, 0, c2, rows - 1}
	s.Bar = Rect{0, rows - 1, cols, 1}
	s.Term = Rect{c1 + c2, 0, cols - c1 - c2, rows - 1}
	return s
}
