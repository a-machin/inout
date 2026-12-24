package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// stripKeys is a window on session a1 with the plugin's strip, its global tab
// and the two keys for them.
func stripKeys(t *testing.T) *harness {
	t.Helper()
	info := decisionsTab()
	info.Panels = []protocol.PluginPanel{{ID: "strip", Title: "Decisions", Plugin: "decisions", PluginName: "Decisions", Dock: "below"}}
	info.Commands = append(info.Commands, protocol.PluginCommand{ID: "decisions.session", Title: "Decisions: this session", Panel: "strip", Plugin: "decisions", PluginName: "Decisions"})
	info.Keys = []protocol.PluginKey{{Key: "ctrl+shift+d", Command: "decisions.session", Group: "Global"},
		{Key: "prefix D", Command: "decisions.overlay", Group: "Global"}}
	h := listWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
	h.srv.take()
	return h
}

func wantSession(t *testing.T, h *harness) {
	t.Helper()
	if got := h.srv.last(t, protocol.TypeCommand); got.Name != "decisions.session" || got.Tab != "a1" {
		t.Errorf("sent %+v, want the strip's command for a1", got)
	}
}

// ctrl+shift+d is the session's strip while a session has the keys, and the
// global tab while the lists do.
func TestDecisionsKeyOpensTheSessionsStrip(t *testing.T) {
	h := stripKeys(t)
	h.press("ctrl+shift+d")
	wantSession(t, h)
	if h.m.openScope() != nil {
		t.Fatal("the global tab opened too")
	}
	// The strip's answer to it may take the keys.
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 1, Focus: true, Focused: "a1"})
	if !h.m.dock.in {
		t.Error("not in the strip")
	}

	h = stripKeys(t)
	h.m.Focus(BlockList)
	h.press("ctrl+shift+d")
	wantScope(t, h, "from the lists", GlobalFloat, decisionsTabName)
}

// From the global tab it closes that and goes to the session's strip.
func TestDecisionsKeyFromTheGlobalTab(t *testing.T) {
	h := stripKeys(t)
	h.press("ctrl+b", "D")
	wantScope(t, h, "prefix D", GlobalFloat, decisionsTabName)
	h.srv.take()
	h.press("ctrl+shift+d")
	if h.m.openScope() != nil {
		t.Fatal("the global tab stayed")
	}
	wantSession(t, h)
}

// The bar's ◆ counts what the key opens, this session's strip: the other
// sessions' decisions are on their own tabs and column 1.
func TestDecisionsBarCounts(t *testing.T) {
	h := stripKeys(t)
	bar := func() string { return ansi.Strip(h.m.stripRow()) }
	if got := bar(); !strings.Contains(got, "^⇧d decisions") {
		t.Fatalf("with nothing waiting: %q", got)
	}
	h.m.topbar = decisionsTopbar
	if got := bar(); !strings.Contains(got, "^⇧d decisions") || strings.Contains(got, "◆") {
		t.Fatalf("with three waiting elsewhere: %q", got)
	}
	badge := func(id, text string) {
		tabs := slices.Clone(h.m.allTabs)
		tabs[tabIndex(tabs, id)].Decorations = []protocol.Decoration{{Plugin: decisionsPlugin, Slot: "tab.badge", Text: text}}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: h.m.project})
	}
	badge("a1", "◆ 2")
	if got := bar(); !strings.Contains(got, "◆ 2 ^⇧d") || strings.Contains(got, "^⇧d decisions") {
		t.Fatalf("with two waiting here: %q", got)
	}
	h.clickHint("◆ 2")
	wantSession(t, h)

	h = stripKeys(t)
	h.clickHint("needs you")
	if h.m.focused != "b3" {
		t.Errorf("the waiting count went to %q, want b3", h.m.focused)
	}
}

// inStrip is stripKeys stepped into the strip.
func inStrip(t *testing.T) *harness {
	t.Helper()
	h := stripKeys(t)
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focused: "a1"})
	h.press("ctrl+shift+j")
	if !h.m.dockKeys() {
		t.Fatal("not in the strip")
	}
	h.srv.take()
	return h
}

// The prefix and the palette work from the strip, and what they open closes
// back to it.
func TestStripLeavesTheWindowItsPrefixAndPalette(t *testing.T) {
	h := inStrip(t)
	h.press("ctrl+b", "D")
	wantScope(t, h, "prefix D", GlobalFloat, decisionsTabName)
	if got := h.m.keysTab(); got == "dt" {
		t.Error("the bar still lists the strip's keys")
	}
	h.m.CloseFloat()
	if !h.m.dockKeys() {
		t.Error("closing it didn't come back to the strip")
	}

	h = inStrip(t)
	h.press("ctrl+alt+p")
	if !h.m.paletteUp() {
		t.Error("no palette")
	}
	h.press("esc")
	if h.m.paletteUp() {
		h.press("esc") // vim's normal mode took the first
	}
	if h.m.paletteUp() || !h.m.dockKeys() {
		t.Error("esc from the palette didn't come back to the strip")
	}
}

// A program that used the esc keeps its float up.
func TestEscUsedKeepsTheFloat(t *testing.T) {
	h := stripKeys(t)
	h.press("ctrl+shift+d")
	f := &spaceFloat{tab: "p1", kind: spacePanel}
	h.m.shell.float = f
	f.escAt = h.m.now()
	at := f.escAt
	h.server(protocol.Message{Type: protocol.TypeEscUsed, Tab: "p1"})
	h.m.spaceEsc(spaceEscMsg{f: f, at: at})
	if h.m.openSpaceFloat() != f {
		t.Error("the float closed")
	}
}
