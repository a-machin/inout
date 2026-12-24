package vt

// InOut patch, see PATCHES.md: text can wrap before the screen's edge.

// SetWrap makes text wrap at width columns instead of at the screen's edge, as
// it would on a screen that wide, while the screen keeps its size and what's on
// it. 0, or anything the screen's width or more, is the edge again.
func (e *Emulator) SetWrap(width int) {
	was := e.wrapWidth()
	e.wrap = width
	if e.atPhantom && e.wrapWidth() > was {
		// There's room after the last character now, as in Resize.
		x, y := e.scr.CursorPosition()
		if x < e.scr.Width()-1 {
			e.atPhantom = false
			e.scr.setCursor(x+1, y, false)
		}
	}
}

// wrapWidth is how many columns text has before it wraps.
func (e *Emulator) wrapWidth() int {
	if w := e.scr.Width(); e.wrap <= 0 || e.wrap > w {
		return w
	}
	return e.wrap
}
