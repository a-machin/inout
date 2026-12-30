package vt

import (
	uv "github.com/charmbracelet/ultraviolet"
)

// InOut patch, see PATCHES.md: only the screen on show has its cells. The two
// share one lot of them, which go to the other when the emulator switches.
//
// A screen that is hidden has no buf.Lines, so nothing may read or draw on it
// until it's shown again. Its cursor, margins and scrollback are as they were.

// hiddenRows is what a hidden main screen had on it. The alternate screen is
// always cleared before it's shown, so nothing of that one is kept.
type hiddenRows struct {
	width int
	// rows is each row, packed as the scrollback's are, without the empty
	// cells at its end.
	rows []packedLine
}

// newHiddenScreen is NewScreen for the alternate screen, which isn't shown
// yet. bounds is the main screen's.
func newHiddenScreen(bounds uv.Rectangle) *Screen {
	return &Screen{
		buf:        &uv.RenderBuffer{Buffer: new(uv.Buffer), Touched: make([]*uv.LineData, bounds.Dy())},
		scrollback: NewScrollback(DefaultScrollbackSize),
		scroll:     bounds,
		used:       make([]int, bounds.Dy()),
	}
}

// hide packs what's on the screen away and gives its cells, for the other
// screen to use.
func (s *Screen) hide() []uv.Line {
	lines := s.buf.Lines
	s.hidden = hiddenRows{width: s.buf.Width(), rows: make([]packedLine, len(lines))}
	var p packer
	for y, line := range lines {
		// Past the bound the line is empty already.
		n := min(s.used[y], len(line))
		for n > 0 && isPlainEmpty(&line[n-1]) {
			n--
		}
		s.hidden.rows[y] = p.pack(line[:n])
	}
	s.buf.Lines = nil
	return lines
}

// show puts back what hide packed away, in lines, whose cells it writes over.
// They must be as many, and as wide, as the ones hide gave.
func (s *Screen) show(lines []uv.Line) {
	for y, row := range s.hidden.rows {
		row.appendTo(lines[y][:0])
		fillLine(lines[y][row.cells:], uv.EmptyCell)
	}
	s.buf.Lines, s.hidden = lines, hiddenRows{}
}

// showNew is show in cells of its own.
func (s *Screen) showNew() {
	s.show(uv.NewBuffer(s.hidden.width, len(s.hidden.rows)).Lines)
}

// resizeHidden is Resize for the alternate screen while it's hidden. bounds
// is the main screen's.
func (s *Screen) resizeHidden(bounds uv.Rectangle) {
	s.buf.Touched = nil
	s.used = make([]int, bounds.Dy())
	s.cut = nil
	s.scroll = bounds
}
