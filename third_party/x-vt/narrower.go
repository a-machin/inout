package vt

import (
	"slices"

	uv "github.com/charmbracelet/ultraviolet"
)

// InOut patch, see PATCHES.md: the ends of rows that a narrower screen cuts
// come back when it's wide again.

// cutRow is what a narrower screen has cut off the end of a row.
type cutRow struct {
	end uv.Line // nil for nothing
	// full is whether the row filled the screen it was first cut on.
	full bool
}

// resizeKeeping is Resize for the main screen: what a narrower one cuts off
// the end of each row is kept in cut, and a wider one shows it again. A row's
// is forgotten once the row is written on or cleared (see forget), as it's no
// longer the end of what's there. The alternate screen keeps none, since a
// full-screen program draws all of it again.
func (s *Screen) resizeKeeping(width, height int) {
	was := s.buf.Width()
	if width < was {
		if s.cut == nil {
			s.cut = make([]cutRow, s.buf.Height())
		}
		for y, line := range s.buf.Lines {
			c := &s.cut[y]
			full := c.full
			if c.end == nil {
				full = fills(line, was)
			}
			whole := append(slices.Clone(line), c.end...)
			n := len(whole)
			// The second half of a wide character looks blank, and isn't.
			for n > width && isBlank(&whole[n-1]) && (n < 2 || whole[n-2].Width <= 1) {
				n--
			}
			if *c = (cutRow{}); n > width {
				*c = cutRow{slices.Clone(whole[width:n]), full}
			}
		}
	}
	cut := s.cut
	s.Resize(width, height)
	if cut == nil {
		return
	}
	s.cut = make([]cutRow, s.buf.Height())
	some := false
	for y := range min(len(cut), len(s.cut)) {
		c := cut[y]
		if width > was {
			c.end = c.end[copy(s.buf.Lines[y][was:], c.end):]
		}
		if len(c.end) > 0 {
			s.cut[y], some = c, true
		}
	}
	if !some {
		s.cut = nil
	}
}

// forget drops what was cut from the rows in [top, bottom), which may be off
// the screen: a cursor put back where a taller one had it is below this one.
func (s *Screen) forget(top, bottom int) {
	for y := max(top, 0); y < min(bottom, len(s.cut)); y++ {
		if s.cut[y].end == nil {
			continue
		}
		s.cut[y] = cutRow{}
		// Half of a wide character at the edge has nothing to go with now.
		x := s.buf.Width() - 1
		if half := s.buf.CellAt(x, y); half != nil && half.Width > 1 {
			blank := *half
			blank.Empty()
			s.buf.SetCell(x, y, &blank)
		}
	}
}

// cutText reports whether something other than blanks was cut from row y.
func (s *Screen) cutText(y int) bool {
	return s.cut != nil && !s.isLineEmpty(s.cut[y].end)
}

// pushHistory puts row y, with what was cut from it, in the scrollback.
func (s *Screen) pushHistory(y int) {
	if s.cut != nil && s.cut[y].end != nil {
		whole := append(slices.Clone(s.buf.Lines[y]), s.cut[y].end...)
		s.scrollback.pushRow(whole, len(whole), s.cut[y].full)
		return
	}
	line := s.buf.Lines[y]
	s.scrollback.pushRow(line, s.used[y], fills(line, len(line)))
}

// fills reports whether the last column of a screen width wide holds something
// in line: a character that isn't blank, or the second half of a wide one.
func fills(line uv.Line, width int) bool {
	for i := min(len(line), width) - 1; i >= max(width-2, 0); i-- {
		c := &line[i]
		if c.IsZero() {
			continue // it may be a wide character's second half
		}
		return c.Content != "" && c.Content != " " && i+max(c.Width, 1) >= width
	}
	return false
}
