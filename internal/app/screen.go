package app

import "github.com/AaronMachin/inout/internal/protocol"

// screen is the app's copy of one tab's screen: styled rows as the server
// sent them, and the cursor.
type screen struct {
	lines       []string
	cursor      protocol.Cursor
	wantsWheel  bool // the program takes wheel notches (it tracks the mouse or is full screen)
	wantsMouse  bool // the program takes presses (it tracks the mouse)
	wantsMotion bool // and the pointer's moves with no button held
	hist        int  // lines of history held above the screen
	dropped     int  // lines that have left the top of the history
}

// top is the line number of the screen's first row (see scroll.go).
func (s *screen) top() int { return s.dropped + s.hist }

// apply takes a screen message: a full one replaces every row, any other
// changes only the rows it gives.
func (s *screen) apply(m protocol.Message) {
	rows := max(m.Rows, 0)
	if m.Full {
		s.lines = make([]string, rows)
	} else if len(s.lines) != rows {
		lines := make([]string, rows)
		copy(lines, s.lines)
		s.lines = lines
	}
	for y, l := range m.Lines {
		if y >= 0 && y < rows {
			s.lines[y] = l
		}
	}
	if m.Cursor != nil {
		s.cursor = *m.Cursor
	}
	s.wantsWheel, s.wantsMouse, s.hist, s.dropped = m.WantsWheel, m.WantsMouse, m.History, m.Dropped
	s.wantsMotion = m.WantsMotion
}
