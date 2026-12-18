package app

import "testing"

// A plugin's strip under the terminal asks for rows. It gets them up to 70%
// of the session's box, always leaving 4 rows of chat, and a row more for the
// line between them; the program in the terminal is told the rest.
func TestDockTakesItsRowsFromTheTerminal(t *testing.T) {
	for _, c := range []struct {
		w, h, ask, rows, chat int
	}{
		{140, 40, 0, 0, 37},   // no strip: the whole box
		{140, 40, 10, 10, 26}, // 37 inside, less 10 and the line
		{140, 40, 99, 25, 11}, // 70% of 37 is 25
		{100, 30, 99, 18, 8},  // 70% of 27 is 18
		{100, 14, 99, 6, 4},   // 11 inside: 70% is 7, but 4 chat rows come first
		{100, 8, 99, 0, 5},    // 5 inside: no room for a strip at all
	} {
		h := start(t, testSettings(t), c.w, c.h, lookTabs)
		h.m.setDock("strip1", c.ask)
		if got := h.m.dockRows(); got != c.rows {
			t.Errorf("%dx%d asking %d: strip is %d rows, want %d", c.w, c.h, c.ask, got, c.rows)
		}
		if _, ch := h.m.tabArea(); ch != c.chat {
			t.Errorf("%dx%d asking %d: chat is %d rows, want %d", c.w, c.h, c.ask, ch, c.chat)
		}
	}
}
