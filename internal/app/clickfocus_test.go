package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// clickCol1 clicks the row of column 1 that says text.
func clickCol1(t *testing.T, h *harness, text string) {
	t.Helper()
	rows := h.col1()
	y := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, text) })
	if y < 0 {
		t.Fatalf("no %q in column 1:\n%s", text, strings.Join(rows, "\n"))
	}
	h.clicked(5, y)
}

// A click that opens a float or a plugin's window leaves the keys where they
// were before it, so closing that puts them back there.
func TestClickOpeningAWindowKeepsTheFocus(t *testing.T) {
	for _, from := range []BlockID{BlockTerminal, BlockList} {
		h := s01Window(t, "5j1")
		withDecisions(h, "◆3")
		h.m.notesAll = []protocol.Notification{{At: h.m.now().UnixMilli() + 1}}

		h.m.Focus(from)
		clickCol1(t, h, "3 decisions")
		if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.overlay" {
			t.Fatalf("the ◆ row ran %q", c.Name)
		}
		wantFocus(t, h, from, "a click on the ◆ row")

		clickCol1(t, h, "new notification")
		if !h.m.notesShowing() {
			t.Fatal("the 🔔 row didn't open the list")
		}
		h.press("esc")
		if h.m.shell.float != nil {
			t.Fatal("esc didn't close it")
		}
		wantFocus(t, h, from, "closing what the 🔔 row opened")
	}
}

// Opened from the keyboard, closing still goes back to column 1.
func TestKeyOpeningAWindowFromColumn1GoesBackThere(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.notesAll = []protocol.Notification{{At: h.m.now().UnixMilli() + 1}}
	h.m.Focus(BlockEverything)
	h.press("G", "enter", "esc")
	wantFocus(t, h, BlockEverything, "closing what enter on 🔔 opened")
}

// The Session block's decision line does the same.
func TestClickOnTheDecisionLineKeepsTheFocus(t *testing.T) {
	tabs := sessionTabs()
	k := &tabs[slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == "k" })]
	k.State, k.Since = "working", ago(2*time.Minute)
	k.Decorations = []protocol.Decoration{{Plugin: decisionsPlugin, Slot: "tab.badge", Text: "◆ 1"}}
	h := sessionWindow(t, "k", tabs)
	withDecisions(h, "◆1")
	h.m.Focus(BlockTerminal)
	h.srv.take()
	clickSession(h, "◆ 1 decision")
	if c := h.srv.last(t, protocol.TypeCommand); c.Name != decisionsCommand {
		t.Fatalf("the decision line ran %q", c.Name)
	}
	wantFocus(t, h, BlockTerminal, "a click on the decision line")
}

// So do the rows of Everything that open a float: a float shell's, in either
// column.
func TestClickOnAFloatShellRowKeepsTheFocus(t *testing.T) {
	for _, where := range []string{"column 1", "column 2"} {
		h := floatAsks(t)
		h.m.Focus(BlockTerminal)
		if where == "column 1" {
			clickCol1(t, h, "sh ")
		} else {
			r, _ := h.m.blockRect(BlockList)
			h.clicked(r.X+4, r.Y+rowY(t, h, "sh"))
		}
		if !shellUp(h) {
			t.Fatalf("%s: the click didn't open the float", where)
		}
		h.m.CloseFloat()
		wantFocus(t, h, BlockTerminal, where+": closing the float")
	}
}
