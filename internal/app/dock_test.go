package app

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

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

// A panel docked below is opened by the window itself, not as a float: when
// the plugins arrive it says it is open here, and when the server gives it
// its tab that becomes the strip. The plugin then asks for its rows.
func TestDockPanelOpensItselfAndTakesRows(t *testing.T) {
	h := listWindow(t, "a1")
	info := &protocol.PluginsInfo{Panels: []protocol.PluginPanel{
		{ID: "strip", Title: "Decisions", Plugin: "decisions", PluginName: "Decisions", Dock: "below"},
	}}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	open := h.srv.last(t, protocol.TypePanel)
	if open.Name != "strip" || !open.Open || open.Focus {
		t.Fatalf("the window sent %+v, want strip open without the keys", open)
	}
	if h.m.OpenFloatNow() != nil {
		t.Fatal("a below panel opened a float")
	}
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
	if h.m.dock.tab != "dt" || h.m.OpenFloatNow() != nil {
		t.Fatalf("dock tab %q, float %v; want the strip on dt and no float", h.m.dock.tab, h.m.OpenFloatNow())
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6})
	if got := h.m.dockRows(); got != 6 {
		t.Errorf("the strip has %d rows, want the 6 it asked for", got)
	}
}
