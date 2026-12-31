package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// sentIn is the tab of every key, paste, press and wheel notch sent, in order.
func sentIn(sent []protocol.Message) []string {
	var out []string
	for _, m := range sent {
		switch m.Type {
		case protocol.TypeKey, protocol.TypePaste, protocol.TypeMouse, protocol.TypeWheel:
			out = append(out, m.Type+":"+m.Tab)
		}
	}
	return out
}

func (h *harness) wantSent(when string, want ...string) {
	h.t.Helper()
	if got := sentIn(h.srv.take()); !slices.Equal(got, want) {
		h.t.Fatalf("%s: sent %q, want %q", when, got, want)
	}
}

// takesMouse has tab's program track the mouse and the wheel.
func (h *harness) takesMouse(tabs ...string) {
	for _, tab := range tabs {
		m := paneScreen(tab)
		m.WantsMouse, m.WantsWheel = true, true
		h.server(m)
	}
	h.srv.take()
}

func TestKeysAndPasteReachOnlyThePaneWithTheKeys(t *testing.T) {
	h := splitWindow(t)
	for _, on := range []string{"a", "b", "a"} {
		h.m.SelectTab(on)
		h.srv.take()
		h.press("l", "s", "enter", "ctrl+c", "ctrl+b", "ctrl+b")
		h.update(tea.PasteMsg{Content: "some text"})
		h.wantSent("typing on "+on, "key:"+on, "key:"+on, "key:"+on, "key:"+on, "key:"+on, "paste:"+on)
		c, in := h.m.View().Cursor, h.m.paneRect(on)
		if c == nil || c.X != in.X+1+2 || c.Y != in.Y+1+3 {
			t.Fatalf("on %s the cursor is at %+v, want it in %v", on, c, in)
		}
	}
}

func TestMovingBetweenPanesAndOnToTheBlocks(t *testing.T) {
	for name, move := range map[string]map[string][]string{
		"direct": {"left": {"ctrl+shift+h"}, "down": {"ctrl+shift+j"}, "up": {"ctrl+shift+k"}, "right": {"ctrl+shift+l"}},
		"prefix": {"left": {"ctrl+b", "left"}, "down": {"ctrl+b", "down"}, "up": {"ctrl+b", "up"}, "right": {"ctrl+b", "right"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := splitWindow(t)
			h.m.SplitBeside("c", "b", layout.SideDown)
			for _, s := range []struct {
				way, tab string
				block    BlockID
			}{
				{"right", "b", BlockTerminal}, {"right", "b", BlockTerminal}, {"up", "b", BlockTerminal},
				{"down", "c", BlockTerminal}, {"down", "c", BlockTerminal}, {"up", "b", BlockTerminal},
				{"left", "a", BlockTerminal}, {"left", "a", BlockList}, {"right", "a", BlockTerminal},
			} {
				h.press(move[s.way]...)
				if h.m.focused != s.tab || h.m.shell.focus != s.block {
					t.Fatalf("%s went to %s in block %v, want %s in %v", s.way, h.m.focused, h.m.shell.focus, s.tab, s.block)
				}
			}
			h.srv.take()
			h.press("x")
			h.wantSent("a key after it all", "key:a")
		})
	}
}

// The keys go back to the pane that had them, not the leftmost.
func TestBackFromAColumnToThePaneThatHadTheKeys(t *testing.T) {
	h := splitWindow(t)
	h.m.SelectTab("b")
	h.m.Focus(BlockList)
	h.press("ctrl+shift+l")
	if h.m.focused != "b" || h.m.shell.focus != BlockTerminal {
		t.Fatalf("on %s in %v, want b", h.m.focused, h.m.shell.focus)
	}
}

func TestMovingBetweenPanesResizesNothing(t *testing.T) {
	h := splitWindow(t)
	h.m.SplitBeside("c", "b", layout.SideDown)
	sizes := func() map[string]protocol.ShownTab {
		out := map[string]protocol.ShownTab{}
		for _, s := range h.srv.last(t, protocol.TypeShow).Shown {
			s.Pane = false
			out[s.Tab] = s
		}
		return out
	}
	was := sizes()
	for _, k := range []string{"ctrl+shift+l", "ctrl+shift+j", "ctrl+shift+h"} {
		h.press(k)
		for tab, now := range sizes() {
			if now != was[tab] {
				t.Errorf("%s resized %s from %+v to %+v", k, tab, was[tab], now)
			}
		}
	}
}

func TestAClickGivesAPaneTheKeysAndReachesItsProgram(t *testing.T) {
	h := splitWindow(t)
	h.takesMouse("a", "b")
	h.update(click(rightPane.X+1+5, 1+7))
	sent := h.srv.take()
	if h.m.focused != "b" || !slices.Equal(sentIn(sent), []string{"mouse:b"}) {
		t.Fatalf("on %s, sent %q", h.m.focused, sentIn(sent))
	}
	for _, m := range sent {
		if m.Type == protocol.TypeMouse && (m.Mouse.X != 5 || m.Mouse.Y != 7 || m.Mouse.Kind != protocol.MousePress) {
			t.Fatalf("b was told %+v, want a press at 5,7", *m.Mouse)
		}
		if m.Type == protocol.TypeShow && !m.Input {
			t.Fatalf("the move isn't the user's own: %+v", m)
		}
	}
	h.update(release(rightPane.X+6, 8))
	h.srv.take()
	h.press("x")
	h.wantSent("typing after it", "key:b")
}

func TestAClickInAPaneAllowsForLineNumbers(t *testing.T) {
	s := testSettings(t)
	s.LineNumbers = "copy"
	h := start(t, s, 200, 50, threeTabs)
	h.takesMouse("a", "b")
	h.m.SplitBeside("b", "a", layout.SideRight)
	h.m.screens["a"].hist = 50
	h.m.scrollBy(3) // a has a gutter as it's scrolled back, and b hasn't
	h.update(nil)
	if h.m.gutter == 0 {
		t.Fatal("a has no gutter")
	}
	h.srv.take()
	h.update(click(rightPane.X+1+5, 1+7))
	if m := h.srv.last(t, protocol.TypeMouse); m.Tab != "b" || m.Mouse.X != 5 {
		t.Fatalf("%s was told %+v, want b at 5", m.Tab, *m.Mouse)
	}
}

// With a program that doesn't track the mouse, the drag selects in that pane.
func TestADragSelectsInThePaneItStartedIn(t *testing.T) {
	h := splitWindow(t)
	h.m.set.LineNumbers = "off"
	h.update(click(rightPane.X+1, 1))
	h.update(drag(rightPane.X+4, 1))
	h.update(release(rightPane.X+4, 1))
	h.wantCopied("bbbb")
	h.wantSent("a selection")
	if h.m.focused != "b" {
		t.Fatalf("on %s, want b", h.m.focused)
	}
}

func TestADragStaysWithItsPane(t *testing.T) {
	h := splitWindow(t)
	h.takesMouse("a", "b")
	h.update(click(rightPane.X+5, 8))
	h.update(drag(leftPane.X+20, 8))
	h.update(release(leftPane.X+20, 8))
	h.wantSent("a drag out of b", "mouse:b", "mouse:b", "mouse:b")
	if h.m.focused != "b" {
		t.Fatalf("a drag moved the keys to %s", h.m.focused)
	}
}

func TestAClickOnAPanesBorderReachesNoProgram(t *testing.T) {
	h := splitWindow(t)
	h.takesMouse("a", "b")
	h.clicked(rightPane.X, 10)
	h.wantSent("a press on b's border")
	if h.m.focused != "b" {
		t.Fatalf("on %s, want b", h.m.focused)
	}
}

func TestAClickInAnotherPaneKeepsARename(t *testing.T) {
	h := splitWindow(t)
	h.takesMouse("a", "b")
	h.m.renameTab(h.m.focusedIndex())
	if h.m.mode != modeRename {
		t.Fatal("no rename")
	}
	h.srv.take()
	h.clicked(rightPane.X+5, 8)
	if h.m.focused != "a" || h.m.mode != modeRename || h.m.renaming != "a" {
		t.Fatalf("on %s in mode %v renaming %s", h.m.focused, h.m.mode, h.m.renaming)
	}
	h.wantSent("a press while renaming")
}

func TestAWheelOverAnotherPaneLeavesTheKeys(t *testing.T) {
	h := splitWindow(t)
	h.takesMouse("a", "b")
	h.update(tea.MouseWheelMsg{X: rightPane.X + 5, Y: 8, Button: tea.MouseWheelUp})
	h.wantSent("a notch over b", "wheel:b")
	h.update(tea.MouseWheelMsg{X: leftPane.X + 5, Y: 8, Button: tea.MouseWheelUp})
	h.wantSent("a notch over a", "wheel:a")
	if h.m.focused != "a" {
		t.Fatalf("the wheel moved the keys to %s", h.m.focused)
	}
}

// What the user was typing in goes, and the rest of the line isn't the next pane's.
func TestTheNextKeysAreHeldWhenAPaneCloses(t *testing.T) {
	h := splitWindow(t)
	h.press("r", "m")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: slices.DeleteFunc(slices.Clone(threeTabs), func(t protocol.TabInfo) bool { return t.ID == "a" })})
	h.press("x", "enter")
	h.wantSent("typing as a goes")
	if h.m.focused != "b" || !strings.Contains(h.bar(), typeAgain) {
		t.Fatalf("on %s, and the bar says %q", h.m.focused, h.bar())
	}
}

// Another pane going says nothing and holds nothing.
func TestTypingGoesOnWhenAnotherPaneCloses(t *testing.T) {
	h := splitWindow(t)
	h.press("r", "m")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: slices.DeleteFunc(slices.Clone(threeTabs), func(t protocol.TabInfo) bool { return t.ID == "b" })})
	h.press("x")
	h.wantSent("typing as b goes", "key:a")
}

// An agent's goto to the other pane while the user types: the rest isn't sent there.
func TestTheNextKeysAreHeldWhenAGotoMovesThem(t *testing.T) {
	h := splitWindow(t)
	h.press("r", "m")
	h.srv.take()
	land(h, "b")
	h.press("x")
	h.wantSent("typing as the keys move")
}

// The strip is under every pane: ctrl+shift+j goes to a pane below first, and
// to the strip from the bottom one. In the strip it's the program's, as with no
// split, while left and right go to a pane that way.
func TestTheStripIsBelowEveryPane(t *testing.T) {
	split := func(t *testing.T, side layout.Side) (*harness, string) {
		h := dockWindow(t)
		h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
		other := h.otherTab("a1")
		if why := h.m.SplitBeside(other, "a1", side); why != "" {
			t.Fatal(why)
		}
		return h, other
	}
	h, other := split(t, layout.SideDown)
	h.press("ctrl+shift+j")
	if h.m.focused != other || h.m.dock.in {
		t.Fatalf("down from the top pane: on %s, in the strip %v, want %s", h.m.focused, h.m.dock.in, other)
	}
	h.press("ctrl+shift+k")
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focused: "a1"})
	h.m.dockEnter() // as its own key does
	h.srv.take()
	h.press("ctrl+shift+j")
	h.wantSent("down in the strip", "key:dt")

	for key, side := range map[string]layout.Side{"ctrl+shift+l": layout.SideRight, "ctrl+shift+h": layout.SideLeft} {
		h, other := split(t, side)
		h.press("ctrl+shift+j")
		if !h.m.dock.in {
			t.Fatal("ctrl+shift+j didn't step into the strip")
		}
		h.srv.take()
		h.press(key)
		if h.m.focused != other || h.m.dock.in {
			t.Errorf("%s from the strip: on %s, in the strip %v, want %s", key, h.m.focused, h.m.dock.in, other)
		}
		h.wantSent(key)
	}
}
