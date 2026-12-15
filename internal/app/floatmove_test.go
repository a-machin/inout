package app

import (
	tea "charm.land/bubbletea/v2"

	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A float closed after the server moved the window goes back to where the
// window is now, not the tab the float was opened over.
func TestFloatEscAfterServerGoto(t *testing.T) {
	for _, open := range []string{"ctrl+alt+p", "ctrl+shift+?"} {
		h := start(t, noVim(t), 200, 50, threeTabs)
		h.press(open)
		if h.m.OpenFloatNow() == nil {
			t.Fatalf("%s opened no float", open)
		}
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "c", Focused: "c"})
		h.press("esc")
		if h.m.OpenFloatNow() != nil || h.m.focused != "c" {
			t.Fatalf("%s: esc after the server's goto: float %v, on %q, want none on c", open, h.m.OpenFloatNow(), h.m.focused)
		}
	}
}

// A float up while a new tab arrives (ctrl+t, then a float before the tab
// comes) closes onto the new tab.
func TestFloatEscAfterNewTabArrives(t *testing.T) {
	h := start(t, noVim(t), 200, 50, threeTabs)
	h.press("ctrl+t", "ctrl+alt+p")
	if !h.m.paletteUp() || h.m.pendingNew != 1 {
		t.Fatalf("palette up %v, pending %d", h.m.paletteUp(), h.m.pendingNew)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(append([]protocol.TabInfo(nil), threeTabs...),
		protocol.TabInfo{ID: "n", Name: "new", Kind: "shell", Order: 3})})
	if h.m.focused != "n" {
		t.Fatalf("the new tab didn't take focus: %q", h.m.focused)
	}
	h.press("esc")
	if h.m.OpenFloatNow() != nil || h.m.focused != "n" {
		t.Fatalf("esc after the new tab: float %v, on %q, want none on n", h.m.OpenFloatNow(), h.m.focused)
	}
}

// A palette action runs on the tab the window is on now.
func TestPaletteActionAfterServerGoto(t *testing.T) {
	h := start(t, noVim(t), 200, 50, threeTabs)
	h.press("ctrl+alt+p")
	typeText(h, "close tab")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "c", Focused: "c"})
	h.press("enter", "y")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "c" {
		t.Fatalf("close sent for %q, want c", c.Tab)
	}
}

// A float closed with no move goes back to the tab it was opened over.
func TestFloatEscWithNoMoveGoesBack(t *testing.T) {
	h := start(t, noVim(t), 200, 50, threeTabs)
	h.press("ctrl+alt+p", "esc")
	if h.m.OpenFloatNow() != nil || h.m.focused != "a" {
		t.Fatalf("float %v, on %q, want none on a", h.m.OpenFloatNow(), h.m.focused)
	}
}

// Help's bar hints fit with esc's whole, with vim on or off, at the widths
// the window is used at.
func TestHelpBarHintsShowEsc(t *testing.T) {
	for _, vim := range []bool{true, false} {
		for _, w := range []int{160, 200, 240} {
			s := testSettings(t)
			s.Vim = vim
			h := start(t, s, w, 50, lookTabs)
			h.press("ctrl+shift+?")
			rows := strings.Split(h.plain(), "\n")
			if bar := rows[len(rows)-1]; !strings.Contains(bar, "esc close") {
				t.Errorf("vim %v, %d columns: the bar doesn't end esc's hint whole: %q", vim, w, bar[:min(len(bar), 90)])
			}
		}
	}
}

// closeFloatsWithEsc presses esc until no float is up.
func closeFloatsWithEsc(t *testing.T, h *harness) {
	t.Helper()
	for i := 0; h.m.OpenFloatNow() != nil; i++ {
		if i > 3 {
			t.Fatal("esc doesn't close the float")
		}
		h.press("esc")
	}
}

// A plugin's pop-up waits while the palette or help is up, as it would
// take the keys being typed, and comes up once it closes.
func TestPluginPopupWaitsForAFloat(t *testing.T) {
	for _, open := range []string{"ctrl+alt+p", "ctrl+shift+?"} {
		h, _ := popupHarness(t)
		h.press(open)
		h.server(popupMessage("d", "p1", true))
		if h.m.mode != modeTab {
			t.Fatalf("%s: the pop-up came up over the float: mode %v", open, h.m.mode)
		}
		closeFloatsWithEsc(t, h)
		if h.m.mode != modePluginPopup {
			t.Fatalf("%s: the pop-up didn't come up once the float closed: mode %v", open, h.m.mode)
		}
	}
}

// A plugin's input waits the same way.
func TestPluginInputWaitsForAFloat(t *testing.T) {
	for _, open := range []string{"ctrl+alt+p", "ctrl+shift+?"} {
		h := inputHarness(t, false)
		h.press(open)
		h.server(inputMessage("a", "i1", "x"))
		if h.m.mode != modeTab {
			t.Fatalf("%s: the input came up over the float: mode %v", open, h.m.mode)
		}
		closeFloatsWithEsc(t, h)
		if h.m.mode != modePluginInput {
			t.Fatalf("%s: the input didn't come up once the float closed: mode %v", open, h.m.mode)
		}
	}
}

// Keys in help leave a scrolled back tab where it is.
func TestHelpLeavesAScrolledBackTabAlone(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+shift+?")
	h.m.scroll.on = true
	h.press("down")
	if !h.m.scroll.on {
		t.Fatal("a key in help sent the tab under it back to live")
	}
}

// Over a scrolled back tab the bottom bar has help's hints, not the
// scrolled back tab's.
func TestHelpHintsOverAScrolledBackTab(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+?")
	h.m.scroll.on = true
	if bar := strings.Split(h.plain(), "\n")[49]; !strings.HasPrefix(bar, "j/k scroll") {
		t.Fatalf("bar %q", bar)
	}
}

// Only a left press picks a row in the palette.
func TestPaletteIgnoresARightClick(t *testing.T) {
	h := palWindow(t, "dr", "dr5k")
	h.press("ctrl+alt+p")
	x, y := inPalette(t, h, "Expired sign-in prompt 1B")
	h.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
	h.follow(palTabs)
	if !h.m.paletteUp() || h.m.Selection().Tab == "sd1b" {
		t.Fatalf("a right click on a row acted: float %v, selection %+v", h.m.OpenFloatNow(), h.m.Selection())
	}
}

// The palette's prompt is always a blue colon, and "normal" shows in its
// title row only while the query is in vim's normal mode.
func TestPalettePromptAndNormalTag(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+alt+p")
	x, y, _, _ := h.m.paletteRect()
	wantCell(t, screenOfView(h), "the prompt", x+2, y+1, focusBorder, nil)
	if got := strings.Split(h.plain(), "\n")[y+1]; !strings.Contains(got, ":") || strings.Contains(got, "normal") {
		t.Fatalf("insert mode's title row: %q", got)
	}
	h.press("esc")
	if got := strings.Split(h.plain(), "\n")[y+1]; !strings.Contains(got, "normal · ⏎ go · esc") {
		t.Fatalf("normal mode's title row has no tag: %q", got)
	}
}
