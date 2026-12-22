package app

import (
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// waitingScreens puts msgs in the connection as if they'd all arrived while
// the window was drawing.
func waitingScreens(m *Model, msgs ...protocol.Message) *fakeServer {
	f := &fakeServer{msgs: make(chan protocol.Message, len(msgs))}
	for _, msg := range msgs {
		f.msgs <- msg
	}
	m.srv = f
	return f
}

func rowOf(tab string, y int, text string) protocol.Message {
	return protocol.Message{Type: protocol.TypeScreen, Tab: tab, Rows: 3, Lines: map[int]string{y: text}, Cursor: &protocol.Cursor{X: len(text), Y: y}}
}

// Bubble Tea draws the window once after every message, and a drawing takes
// milliseconds. Several busy tabs send more screens than there's time to draw
// one by one, and what is typed would wait behind them all.
func TestABurstOfScreensIsOneDrawing(t *testing.T) {
	m := busyWindow(t, 0)
	var burst []protocol.Message
	for i := range 40 {
		for _, tab := range []string{"t1", "t2", "t3", "t4"} {
			burst = append(burst, rowOf(tab, i%3, tab+" "+strconv.Itoa(i)))
		}
	}
	f := waitingScreens(m, burst...)
	drawings := 0
	for len(f.msgs) > 0 {
		m.Update(m.listen()())
		drawings++
	}
	if drawings != 1 {
		t.Errorf("%d screens that were all waiting made %d drawings, want 1", len(burst), drawings)
	}
	for _, tab := range []string{"t1", "t2", "t3", "t4"} {
		s := m.screens[tab]
		if s == nil {
			t.Fatalf("%s has no screen", tab)
		}
		for y, want := range []string{tab + " 39", tab + " 37", tab + " 38"} {
			if s.lines[y] != want {
				t.Errorf("%s row %d is %q, want %q", tab, y, s.lines[y], want)
			}
		}
		if s.cursor.Y != 0 {
			t.Errorf("%s has its cursor on row %d, want the last screen's, 0", tab, s.cursor.Y)
		}
	}
}

// Only screens that change nothing but a tab's rows are taken together. Any
// other message is handled in its turn with a drawing of its own, after the
// screens that came before it and before those that came after.
func TestOtherMessagesKeepTheirPlaceAmongScreens(t *testing.T) {
	m := busyWindow(t, 0)
	moved := rowOf("t2", 0, "moved")
	moved.Focused = "t2"
	waitingScreens(m,
		rowOf("t1", 0, "a"), rowOf("t1", 0, "b"), protocol.Message{Type: protocol.TypeInfo, Text: "one"},
		protocol.Message{Type: protocol.TypeInfo, Text: "two"},
		rowOf("t1", 0, "c"), moved,
		rowOf("t1", 0, "d"),
	)
	for i, want := range []struct{ row, notice, focused string }{
		{"b", "one", "t3"}, {"b", "two", "t3"}, {"c", "two", "t2"}, {"d", "two", "t2"},
	} {
		m.Update(m.listen()())
		if got := m.screens["t1"].lines[0]; got != want.row || m.notice != want.notice || m.focused != want.focused {
			t.Errorf("after update %d: row %q, notice %q, on %s; want %q, %q, %s", i+1, got, m.notice, m.focused, want.row, want.notice, want.focused)
		}
	}
}

// The last screens before the connection ends still show.
func TestScreensBeforeTheServerGoesStillShow(t *testing.T) {
	m := busyWindow(t, 0)
	f := waitingScreens(m, rowOf("t1", 0, "a"), rowOf("t1", 0, "last"))
	close(f.msgs)
	m.Update(m.listen()())
	if got := m.screens["t1"].lines[0]; got != "last" {
		t.Errorf("the row is %q, want the last one sent", got)
	}
	if msg := m.listen()(); msg != (tea.Msg)(serverGoneMsg{m.gen}) {
		t.Errorf("then %#v, want the server gone", msg)
	}
}
