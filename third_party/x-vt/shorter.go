package vt

// InOut patch, see PATCHES.md: a shorter screen keeps its newest rows.

// makeRoom gets the screen ready to be cut to height rows. The rows that won't
// fit go into the scrollback from the top, and the cursor moves up with its
// row, so that what's cut off the bottom is blank. The cursor stays on the
// screen, so rows a whole screen below it are still cut.
func (s *Screen) makeRoom(height int) {
	last := s.cur.Y
	for y := s.buf.Height() - 1; y > last; y-- {
		if !s.isLineEmpty(s.buf.Line(y)) || s.cut != nil && s.cut[y] != nil {
			last = y
		}
	}
	n := min(last+1-height, s.cur.Y)
	if height <= 0 || n <= 0 {
		return
	}
	s.scroll = s.buf.Bounds() // as the resize will leave it
	s.deleteLines(0, n)
	s.cur.Y -= n
	s.saved.Y = max(s.saved.Y-n, 0)
}
