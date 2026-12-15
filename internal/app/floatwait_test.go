package app

// These tests are about a space or panel its plugin opens while A is typing
// in the palette, help or search: it waits (floatwait.go).

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// pluginOpens are the two surfaces a plugin opens itself over a1: what the
// server sends for each, the float's name, and what takes it away again.
var pluginOpens = map[string]struct {
	open, gone protocol.Message
	float      string
}{
	"space": {protocol.Message{Type: protocol.TypeSpace, Tab: "ov"}, protocol.Message{Type: protocol.TypeSpaceHide, Tab: "ov"}, "space:decisions.overlay"},
	"panel": {protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Focus: true, Tab: "pt"}, protocol.Message{Type: protocol.TypePanel, Name: "tally"}, "space:tally/tally"},
}

// typingPlaces open each place A types in, and typedIn is what's typed there.
var typingPlaces = map[string]func(h *harness){
	"palette": func(h *harness) { h.press("ctrl+alt+p") },
	"help":    func(h *harness) { h.press("ctrl+shift+?"); h.press("/") },
	"search":  func(h *harness) { h.m.Focus(BlockProjects); h.press("/") },
}

func typedIn(m *Model) string {
	switch b := m.searching(); {
	case b != nil:
		return b.q.Value()
	case m.paletteUp():
		return m.palette.input.Value()
	case m.helpUp() && m.help.search != nil:
		return m.help.search.Value()
	}
	return ""
}

// waitWindow is a window on a1 with the overlay ov and the tally panel's tab
// there, neither showing.
func waitWindow(t *testing.T) *harness {
	t.Helper()
	h := panelWindow(t)
	bring(h, overlayOf("ov", "a1"), tallyPanelTab)
	return h
}

// closeTyping closes the palette, help or search with esc.
func closeTyping(t *testing.T, h *harness) {
	t.Helper()
	for i := 0; h.m.holdsPopups(); i++ {
		if i > 3 {
			t.Fatal("esc doesn't close it")
		}
		h.press("esc")
	}
}

func TestPluginFloatWaitsWhileATypes(t *testing.T) {
	for place, open := range typingPlaces {
		for kind, p := range pluginOpens {
			t.Run(place+"/"+kind, func(t *testing.T) {
				h := waitWindow(t)
				open(h)
				typeText(h, "al")
				h.srv.take()
				h.server(p.open)
				typeText(h, "pha")
				if got := typedIn(h.m); got != "alpha" {
					t.Fatalf("typed %q, want alpha", got)
				}
				sent := h.srv.take()
				if to := keysTo(sent); len(to) != 0 {
					t.Fatalf("keys went to %v", to)
				}
				if said := panelSent(sent, "tally"); len(said) != 0 {
					t.Fatalf("the server was told of the panel while it waits: %+v", said)
				}
				closeTyping(t, h)
				wantFloat(t, h, "once it closed", p.float)
				h.m.CloseFloat()
				h.press("x")
				if f := h.m.OpenFloatNow(); f != nil {
					t.Fatalf("%s opened a second time", f.Name())
				}
			})
		}
	}
}

// One its plugin takes away while it waits never opens.
func TestPluginFloatTakenAwayWhileItWaits(t *testing.T) {
	giveBack := protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Tab: "pt"}
	noPanels := *panelsInfo()
	noPanels.Panels = nil
	for place, open := range typingPlaces {
		for name, c := range map[string]struct {
			kind string
			gone func(h *harness)
		}{
			"space hidden":          {"space", func(h *harness) { h.server(pluginOpens["space"].gone) }},
			"space's tab closed":    {"space", func(h *harness) { bring(h, tallyPanelTab) }},
			"panel closed":          {"panel", func(h *harness) { h.server(pluginOpens["panel"].gone) }},
			"panel gives keys up":   {"panel", func(h *harness) { h.server(giveBack) }},
			"panel's plugin is out": {"panel", func(h *harness) { h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &noPanels}) }},
		} {
			h := waitWindow(t)
			open(h)
			h.server(pluginOpens[c.kind].open)
			c.gone(h)
			bring(h, overlayOf("ov", "a1"), tallyPanelTab)
			h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
			closeTyping(t, h)
			if f := h.m.OpenFloatNow(); f != nil {
				t.Errorf("%s, %s: %s opened", place, name, f.Name())
			}
		}
	}
}

// Of two that wait the last to ask opens, as when nothing is up, and the
// first does when that one was taken away.
func TestTwoPluginFloatsWait(t *testing.T) {
	for _, taken := range []bool{false, true} {
		h := waitWindow(t)
		h.press("ctrl+alt+p")
		h.server(pluginOpens["space"].open)
		h.server(pluginOpens["panel"].open)
		want := pluginOpens["panel"].float
		if taken {
			h.server(pluginOpens["panel"].gone)
			want = pluginOpens["space"].float
		}
		closeTyping(t, h)
		wantFloat(t, h, "once it closed", want)
		h.m.CloseFloat()
		h.press("x")
		if f := h.m.OpenFloatNow(); f != nil {
			t.Fatalf("%s opened after it", f.Name())
		}
	}
}

// A picks the plugin's command in the palette: the palette has closed, so
// what the plugin opens for it opens at once.
func TestPluginFloatFromAPaletteCommandOpensAtOnce(t *testing.T) {
	for kind, p := range pluginOpens {
		h := waitWindow(t)
		info := panelsInfo()
		info.Commands = append(info.Commands, protocol.PluginCommand{ID: "decisions.go", Title: "Zebra crossing", Plugin: "decisions"})
		h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
		h.press("ctrl+alt+p")
		typeText(h, "zebra")
		h.press("enter")
		if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.go" {
			t.Fatalf("%s: ran %q", kind, c.Name)
		}
		h.server(p.open)
		wantFloat(t, h, kind+" from the palette", p.float)
	}
}

// With one waiting, A opens the same one from the palette: that's it opened,
// so closing it doesn't bring it back.
func TestWaitingPluginFloatOpenedByA(t *testing.T) {
	for kind, command := range map[string]string{"space": "decisions.overlay", "panel": "tally.panel"} {
		h := waitWindow(t)
		h.press("ctrl+alt+p")
		h.server(pluginOpens[kind].open)
		h.m.CloseFloat()
		h.m.runPlugin(command)
		h.update(nil)
		wantFloat(t, h, kind, pluginOpens[kind].float)
		h.m.CloseFloat()
		h.update(nil)
		if f := h.m.OpenFloatNow(); f != nil {
			t.Fatalf("%s came back", f.Name())
		}
	}
}

// What A opens from the palette stays up: the plugin's waits for that too.
func TestPluginFloatWaitsForTheHarnessAPicked(t *testing.T) {
	h := waitWindow(t)
	h.press("ctrl+alt+p")
	h.server(pluginOpens["space"].open)
	h.m.CloseFloat() // as picking its row does
	h.m.OpenHarness("")
	h.update(nil)
	wantHarness(t, h, "opened", "harness:main")
	h.m.CloseFloat()
	h.update(nil)
	wantFloat(t, h, "once the harness closed", pluginOpens["space"].float)
}

// A space waits for the window to be on its tab, as a plugin's pop-up does.
func TestWaitingSpaceWaitsForItsTab(t *testing.T) {
	h := waitWindow(t)
	h.press("ctrl+alt+p")
	h.server(pluginOpens["space"].open)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a2", Focused: "a2"})
	closeTyping(t, h)
	if f := h.m.OpenFloatNow(); f != nil || h.m.focused != "a2" {
		t.Fatalf("%v opened on %s, want nothing on a2", f, h.m.focused)
	}
	h.m.focusAsInput("a1")
	h.update(nil)
	wantFloat(t, h, "back on a1", pluginOpens["space"].float)
	if shows := showsIn(h.srv.take()); !slices.Contains(shows, "a1+ov:ov") {
		t.Fatalf("shows %q, want one of ov over a1", shows)
	}
}
