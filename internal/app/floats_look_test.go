package app

// Goldens for the floats not drawn elsewhere (a plugin panel, a large
// popover, and the harness and a panel in the strip and the rail), and the
// rule that only one float is ever up.

import (
	"fmt"
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// bigPopInfo is the plugins these goldens need: tally's panel on ctrl+shift+u,
// the notes, and a popover of plugin x that asks for 200 by 60.
func bigPopInfo() *protocol.PluginsInfo {
	info := panelsInfo()
	info.Commands = append(info.Commands, builtinNotes.Commands...)
	info.Spaces = append(info.Spaces, builtinNotes.Spaces...)
	info.Commands = append(info.Commands, protocol.PluginCommand{ID: "x.big.open", Title: "Big peek", Space: "x.big", Plugin: "x", PluginName: "X"})
	info.Spaces = append(info.Spaces, protocol.PluginSpace{ID: "x.big", Title: "Big peek", Kind: "popover", Width: 200, Height: 60})
	return info
}

// panelScreen is what the test plugin's panel and popover show.
var panelScreen = []string{
	"Tally",
	"",
	"  shipped   12",
	"  waiting    3",
	"  blocked    1",
	"",
	"  r refresh   q close",
}

// lookWindow is S01's window on 1A1 at w by rows, with its screen and the plugins.
func lookWindow(t *testing.T, w, rows int) *harness {
	t.Helper()
	h := s01Window(t, "1a1")
	if w != 200 || rows != 50 {
		h.resize(w, rows)
	}
	_, r := h.m.tabArea()
	fillScreen(h, "1a1", r, sessionScreen)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: bigPopInfo()})
	h.srv.take()
	return h
}

// withTabs sends S01's tabs and extra.
func (h *harness) withTabs(extra ...protocol.TabInfo) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(s01Tabs()), extra...), Projects: s01Projects(), Project: h.m.project})
}

// openLookPanel opens tally's panel over the window and fills it.
func openLookPanel(t *testing.T, h *harness) *spaceFloat {
	t.Helper()
	h.press("ctrl+shift+u")
	h.withTabs(tallyPanelTab)
	f := h.m.openSpaceFloat()
	if f == nil || f.Tab() != "pt" {
		t.Fatalf("open float %v, want the tally panel on pt", h.m.OpenFloatNow())
	}
	fillScreen(h, "pt", f.Inner(h.m).H, panelScreen)
	return f
}

// openLookPopover opens the large popover over the focused tab and fills it.
func openLookPopover(t *testing.T, h *harness) *spaceFloat {
	t.Helper()
	h.srv.take()
	h.m.runPlugin("x.big.open")
	ask := h.srv.last(t, protocol.TypeNew)
	if ask.Space != "x.big" {
		t.Fatalf("asked for %+v, want the x.big popover", ask)
	}
	h.withTabs(popOf("pp", ask.FloatOf, "x.big", 80))
	f := h.m.openSpaceFloat()
	if f == nil || f.Tab() != "pp" {
		t.Fatalf("open float %v, want the popover on pp", h.m.OpenFloatNow())
	}
	// Every row has something, so the box is as tall as the large size allows.
	lines := slices.Clone(panelScreen)
	for i := len(lines); i < f.Inner(h.m).H; i++ {
		lines = append(lines, fmt.Sprintf("  row %d", i+1))
	}
	fillScreen(h, "pp", f.Inner(h.m).H, lines)
	return f
}

// wantInside fails unless float f's box is whole inside the window.
func wantInside(t *testing.T, h *harness, f Float) {
	t.Helper()
	window, term := h.m.floatAreas()
	got := f.Rect(h.m, window, term)
	if got.X < 0 || got.Y < 0 || got.W < 1 || got.H < 1 || got.X+got.W > h.m.w || got.Y+got.H > h.m.h {
		t.Errorf("the float's box %+v isn't inside the %dx%d window", got, h.m.w, h.m.h)
	}
	if clipped := h.m.slotRect(f); clipped != got {
		t.Errorf("the float's box %+v is cut to %+v by the window", got, clipped)
	}
}

func TestFloatGoldens(t *testing.T) {
	t.Run("float-panel", func(t *testing.T) {
		h := lookWindow(t, 200, 50)
		f := openLookPanel(t, h)
		window, term := h.m.floatAreas()
		if got := f.Rect(h.m, window, term); got != FloatMedium(term) {
			t.Errorf("rect %+v, want the medium size %+v", got, FloatMedium(term))
		}
		golden(t, h, "float-panel")
		wantCell(t, screenOfView(h), "the panel's corner", f.Rect(h.m, window, term).X, f.Rect(h.m, window, term).Y, focusBorder, nil)
	})
	t.Run("float-popover-large", func(t *testing.T) {
		h := lookWindow(t, 200, 50)
		f := openLookPopover(t, h)
		window, term := h.m.floatAreas()
		large := FloatLarge(term)
		got := f.Rect(h.m, window, term)
		if got.W != large.W || got.H != large.H {
			t.Errorf("popover is %dx%d, want the large size %dx%d", got.W, got.H, large.W, large.H)
		}
		golden(t, h, "float-popover-large")
	})
	t.Run("float-one-at-a-time", func(t *testing.T) {
		h := lookWindow(t, 200, 50)
		// What's behind, dimmed once: the popover alone over the session.
		alone := lookWindow(t, 200, 50)
		openLookPopover(t, alone)
		x, y := at(t, alone, "> send the ready answers")
		want := screenOfView(alone).CellAt(x, y).Style.Fg
		bare := lookWindow(t, 200, 50)
		if sameColour(want, screenOfView(bare).CellAt(x, y).Style.Fg) {
			t.Fatal("a popover alone doesn't dim the terminal behind it")
		}

		openHarness(t, h, "h", "ctrl+space")
		h.press("ctrl+shift+e")
		h.withTabs(notesTabOf("nt", "dm"))
		if n := h.m.openSpaceFloat(); n == nil || n.Tab() != "nt" {
			t.Fatalf("open float %v, want the notes", h.m.OpenFloatNow())
		}
		openLookPopover(t, h)

		if h.m.OpenFloatNow() == nil || len(h.m.shell.under) != 0 {
			t.Errorf("slot has %v with %d under it, want one float", h.m.OpenFloatNow(), len(h.m.shell.under))
		}
		if h.m.openHarnessFloat() != nil {
			t.Error("the harness is still up")
		}
		if f := h.m.openSpaceFloat(); f == nil || f.kind != spacePopover {
			t.Errorf("open float %v, want the popover", h.m.OpenFloatNow())
		}
		show := h.srv.last(t, protocol.TypeShow)
		for _, s := range show.Shown {
			if s.Tab == "h" || s.Tab == "nt" {
				t.Errorf("the server is still told to show %q: %+v", s.Tab, show.Shown)
			}
		}
		golden(t, h, "float-one-at-a-time")
		if got := screenOfView(h).CellAt(x, y).Style.Fg; !sameColour(want, got) {
			t.Errorf("what's behind is dimmed differently from one popover's (%v, want %v)", got, want)
		}
	})

	// The strip (130 wide) and the rail (100 wide): the float stays in the window.
	for _, c := range []struct {
		name string
		w    int
		open func(*testing.T, *harness) Float
	}{
		{"float-harness-strip", 130, func(t *testing.T, h *harness) Float {
			f := openHarness(t, h, "h", "ctrl+space")
			fillScreen(h, "h", f.Inner(h.m).H, mainScreen)
			return f
		}},
		{"float-harness-rail", 100, func(t *testing.T, h *harness) Float {
			f := openHarness(t, h, "h", "ctrl+space")
			fillScreen(h, "h", f.Inner(h.m).H, mainScreen)
			return f
		}},
		{"float-panel-strip", 130, func(t *testing.T, h *harness) Float { return openLookPanel(t, h) }},
		{"float-panel-rail", 100, func(t *testing.T, h *harness) Float { return openLookPanel(t, h) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := lookWindow(t, c.w, 40)
			f := c.open(t, h)
			wantInside(t, h, f)
			golden(t, h, c.name)
		})
	}
}
