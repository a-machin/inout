package vt

import (
	"slices"

	uv "github.com/charmbracelet/ultraviolet"
)

// InOut patch, see PATCHES.md: the ends of rows that a narrower screen cuts
// come back when it's wide again.

// resizeKeeping is Resize for the main screen: what a narrower one cuts off
// the end of each row is kept in cut, and a wider one shows it again. A row's
// is forgotten once the row is written on or cleared (see forget), as it's no
// longer the end of what's there. The alternate screen keeps none, since a
// full-screen program draws all of it again.
func (s *Screen) resizeKeeping(width, height int) {
	was := s.buf.Width()
	if width < was {
		if s.cut == nil {
			s.cut = make([]uv.Line, s.buf.Height())
		}
		for y, line := range s.buf.Lines {
			end := append(slices.Clone(line[width:]), s.cut[y]...)
			n := len(end)
			for n > 0 && isBlank(&end[n-1]) {
				n--
			}
			if s.cut[y] = nil; n > 0 {
				s.cut[y] = end[:n:n]
			}
		}
	}
	cut := s.cut
	s.Resize(width, height)
	if cut == nil {
		return
	}
	s.cut = make([]uv.Line, s.buf.Height())
	some := false
	for y := range min(len(cut), len(s.cut)) {
		end := cut[y]
		if width > was {
			end = end[copy(s.buf.Lines[y][was:], end):]
		}
		if len(end) > 0 {
			s.cut[y], some = end, true
		}
	}
	if !some {
		s.cut = nil
	}
}

// forget drops what was cut from the rows in [top, bottom).
func (s *Screen) forget(top, bottom int) {
	if s.cut != nil {
		top = max(top, 0)
		clear(s.cut[top:max(min(bottom, len(s.cut)), top)])
	}
}

// pushHistory puts row y, with what was cut from it, in the scrollback.
func (s *Screen) pushHistory(y int) {
	if s.cut != nil && s.cut[y] != nil {
		s.scrollback.Push(append(slices.Clone(s.buf.Lines[y]), s.cut[y]...))
		return
	}
	s.scrollback.pushRow(s.buf.Lines[y], s.used[y])
}
