package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

var tallyInfo = &protocol.PluginsInfo{Panels: []protocol.PluginPanel{
	{ID: "tally", Title: "Tally", Width: "40%", Plugin: "tally", PluginName: "Tally"},
}}

var tallyTab = protocol.TabInfo{ID: "p", Name: "tally", Kind: "shell", PanelOf: "tally/tally", Order: 9}

// startPlugins is start with the plugins message in, and the panel's tab
// among the server's tabs.
func startPlugins(t *testing.T, o Options, w, h int) *harness {
	t.Helper()
	o.Settings = testSettings(t)
	hr := startWith(t, o, w, h, append(threeTabs[:3:3], tallyTab))
	hr.server(protocol.Message{Type: protocol.TypePlugins, Plugins: tallyInfo})
	return hr
}

// serverDocks is the server naming the panel's tab once the window docked it.
func (h *harness) serverDocks(focus bool) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Focus: focus, Tab: "p"})
}

func TestDockPanel(t *testing.T) {
	offScreen(t, "the docked panel")
	// The panel's tab doesn't exist until the server makes it for the dock.
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: tallyInfo})
	h.srv.take()
	h.m.togglePanel("tally")
	sent := h.srv.take()
	var p, show protocol.Message
	for _, m := range sent {
		switch m.Type {
		case protocol.TypePanel:
			p = m
		case protocol.TypeShow:
			show = m
		}
	}
	if p.Name != "tally" || !p.Open || !p.Focus {
		t.Fatalf("docking sent %+v", p)
	}
	h.srv.take()
	h.serverDocks(true)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(threeTabs[:3:3], tallyTab)})
	show = protocol.Message{}
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeShow {
			show = m
		}
	}
	if len(show.Shown) != 2 {
		t.Fatalf("the show after the server named the tab should hold the tab and the panel: %+v", show)
	}
	got := map[string]protocol.ShownTab{}
	for _, st := range show.Shown {
		got[st.Tab] = st
	}
	if got["a"].Cols != 90-48 || got["p"] != (protocol.ShownTab{Tab: "p", Cols: 46, Rows: 27}) {
		t.Fatalf("show %+v: want the tab narrowed by 48 and the panel at its frame's inner size", show.Shown)
	}
	if show.Focused != "a" {
		t.Fatalf("the window's focused tab is %q", show.Focused)
	}
	if plain := h.plain(); !strings.Contains(plain, " Tally ") {
		t.Fatalf("no frame titled Tally:\n%s", plain)
	}
	for _, tab := range h.m.tabs {
		if tab.PanelOf != "" {
			t.Fatalf("a panel tab is in the tab list: %+v", tab)
		}
	}

	h.srv.take()
	h.press("j", "esc")
	sent = h.srv.take()
	if len(sent) != 2 || sent[0].Type != protocol.TypeKey || sent[0].Tab != "p" || sent[1].Type != protocol.TypeKey || sent[1].Tab != "p" || sent[1].Key.Code != tea.KeyEscape {
		t.Fatalf("j and esc should go to the panel's tab: %+v", sent)
	}

	h.press("ctrl+b", "tab")
	p = h.srv.last(t, protocol.TypePanel)
	if p.Name != "tally" || !p.Open || p.Focus {
		t.Fatalf("giving the keys back sent %+v", p)
	}
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" {
		t.Fatalf("j after the keys came back went to %q", k.Tab)
	}
	h.press("ctrl+b", "tab")
	if p = h.srv.last(t, protocol.TypePanel); !p.Focus {
		t.Fatalf("the prefix and tab should focus the panel again: %+v", p)
	}
	// The prefix still works while the panel has the keys.
	h.press("ctrl+b", "c")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "claude" {
		t.Fatalf("the prefix doesn't work in the panel: %+v", n)
	}
}

func TestDockUndocks(t *testing.T) {
	h := startPlugins(t, Options{}, 120, 30)
	h.m.togglePanel("tally")
	h.serverDocks(true)
	h.srv.take()
	h.m.togglePanel("tally")
	if p := h.srv.last(t, protocol.TypePanel); p.Name != "tally" || p.Open {
		t.Fatalf("undocking sent %+v", p)
	}
	if h.m.dock != "" || h.m.panelFocused {
		t.Fatalf("dock %q, focused %v", h.m.dock, h.m.panelFocused)
	}
}

func TestNoPanelDocked(t *testing.T) {
	offScreen(t, "the docked panel")
	h := startPlugins(t, Options{}, 120, 30)
	h.press("ctrl+b", "tab")
	if !strings.Contains(h.plain(), "No panel is docked") {
		t.Fatalf("the strip should say no panel is docked:\n%s", h.plain())
	}
	h.press("ctrl+b", ":", "f", "o", "c", "u", "s")
	if strings.Contains(h.plain(), "Focus the panel") {
		t.Fatalf("the palette lists Focus the panel with nothing docked")
	}
}

func TestFocusThePanelWithOneDocked(t *testing.T) {
	offScreen(t, "the docked panel")
	h := startPlugins(t, Options{}, 120, 30)
	h.m.togglePanel("tally")
	h.serverDocks(true)
	h.press("ctrl+b", "tab", "ctrl+b", ":", "f", "o", "c", "u", "s")
	if !strings.Contains(h.plain(), "Focus the panel") {
		t.Fatalf("the palette lacks Focus the panel with one docked")
	}
}

func TestDockReplaces(t *testing.T) {
	offScreen(t, "the docked panel")
	h := startPlugins(t, Options{}, 120, 30)
	h.press("ctrl+shift+?", "d")
	if h.m.dock != "help" {
		t.Fatalf("dock %q", h.m.dock)
	}
	h.srv.take()
	h.m.togglePanel("tally")
	if h.m.dock != "tally" || h.m.help != nil {
		t.Fatalf("docking a panel left dock %q, help %v", h.m.dock, h.m.help != nil)
	}
	if p := h.srv.last(t, protocol.TypePanel); !p.Open || p.Name != "tally" {
		t.Fatalf("sent %+v", p)
	}
	h.serverDocks(true)
	h.srv.take()
	h.press("ctrl+b", "?", "d") // the panel has the keys, so help opens after the prefix
	if h.m.dock != "help" || h.m.panelFocused {
		t.Fatalf("docking help left dock %q, panel focused %v", h.m.dock, h.m.panelFocused)
	}
	var closed bool
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypePanel && m.Name == "tally" && !m.Open {
			closed = true
		}
	}
	if !closed {
		t.Fatal("docking help didn't tell the server the panel is closed here")
	}
	show := h.m.tabAreaShownCols()
	if show != 50 {
		t.Fatalf("tab is %d wide beside docked help, want 50", show)
	}
}

func TestPanelGone(t *testing.T) {
	offScreen(t, "the docked panel")
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	h := startPlugins(t, Options{AppState: paths.AppState()}, 120, 30)
	h.m.togglePanel("tally")
	h.serverDocks(true)
	data, _ := os.ReadFile(paths.AppState())
	if !strings.Contains(string(data), `"panel":"tally"`) {
		t.Fatalf("app.json doesn't remember the panel: %q", data)
	}
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally"})
	if h.m.dock != "" || h.m.panelFocused {
		t.Fatalf("dock %q focused %v after the server closed it", h.m.dock, h.m.panelFocused)
	}
	if p := h.srv.last(t, protocol.TypePanel); p.Open {
		t.Fatalf("the window should answer with its state: %+v", p)
	}
	data, _ = os.ReadFile(paths.AppState())
	if strings.Contains(string(data), "tally") {
		t.Fatalf("app.json still remembers the panel: %q", data)
	}
	if got := h.m.tabAreaShownCols(); got != 90 {
		t.Fatalf("tab is %d wide with nothing docked", got)
	}
}

func TestServerDocksAndFocuses(t *testing.T) {
	offScreen(t, "the docked panel")
	h := startPlugins(t, Options{}, 120, 30)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Focus: false, Tab: "p"})
	if h.m.dock != "tally" || h.m.panelFocused {
		t.Fatalf("dock %q focused %v", h.m.dock, h.m.panelFocused)
	}
	if p := h.srv.last(t, protocol.TypePanel); !p.Open || p.Focus {
		t.Fatalf("answered %+v", p)
	}
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Focus: true, Tab: "p"})
	if !h.m.panelFocused {
		t.Fatal("the server's focus wasn't taken")
	}
	if p := h.srv.last(t, protocol.TypePanel); !p.Focus {
		t.Fatalf("answered %+v", p)
	}
}

func TestDockedPanelRemembered(t *testing.T) {
	offScreen(t, "the docked panel")
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{AppState: paths.AppState()}
	h := startPlugins(t, o, 120, 30)
	h.m.togglePanel("tally")
	h.serverDocks(true)

	again := startPlugins(t, o, 120, 30)
	if again.m.dock != "tally" || again.m.panelFocused {
		t.Fatalf("a new window: dock %q, focused %v; want the panel docked unfocused", again.m.dock, again.m.panelFocused)
	}
	var open *protocol.Message
	for _, m := range again.srv.take() {
		if m.Type == protocol.TypePanel {
			open = &m
		}
	}
	if open == nil || !open.Open || open.Focus || open.Name != "tally" {
		t.Fatalf("the new window sent %+v", open)
	}
	again.press("j")
	if k := again.srv.last(t, protocol.TypeKey); k.Tab != "a" {
		t.Fatalf("keys go to %q, want the tab", k.Tab)
	}

	// The server restarts: a new connection, the same panel tab and plugins.
	srv2 := newFake()
	again.update(reconnectedMsg{srv: srv2})
	again.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(threeTabs[:3:3], tallyTab)})
	again.server(protocol.Message{Type: protocol.TypePlugins, Plugins: tallyInfo})
	if again.m.dock != "tally" {
		t.Fatalf("after a reconnect dock is %q", again.m.dock)
	}
	var told bool
	for _, m := range srv2.take() {
		if m.Type == protocol.TypePanel && m.Name == "tally" && m.Open {
			told = true
			if m.Focus {
				t.Fatalf("the panel was unfocused: %+v", m)
			}
		}
	}
	if !told {
		t.Fatal("the new server wasn't told the panel is docked")
	}

	// A panel the plugins no longer name is forgotten.
	gone := startWith(t, Options{Settings: testSettings(t), AppState: paths.AppState()}, 120, 30, threeTabs)
	gone.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{}})
	if gone.m.dock != "" {
		t.Fatalf("dock %q for a panel no plugin has", gone.m.dock)
	}
	data, _ := os.ReadFile(paths.AppState())
	if strings.Contains(string(data), "tally") {
		t.Fatalf("app.json still holds the panel: %q", data)
	}
	if entries, _ := os.ReadDir(filepath.Dir(paths.AppState())); len(entries) != 1 {
		t.Errorf("the state dir holds %d files, want only app.json", len(entries))
	}
}

func TestClickFocusesPanel(t *testing.T) {
	offScreen(t, "the docked panel")
	h := startPlugins(t, Options{}, 120, 30)
	h.m.togglePanel("tally")
	h.serverDocks(false)
	if h.m.panelFocused {
		t.Fatal("the server said unfocused")
	}
	h.srv.take()
	h.update(tea.MouseClickMsg{X: 100, Y: 5, Button: tea.MouseLeft})
	if !h.m.panelFocused {
		t.Fatal("clicking the panel didn't focus it")
	}
	if p := h.srv.last(t, protocol.TypePanel); !p.Focus || !p.Open {
		t.Fatalf("sent %+v", p)
	}
	h.update(tea.MouseClickMsg{X: 50, Y: 5, Button: tea.MouseLeft})
	if h.m.panelFocused {
		t.Fatal("clicking the tab didn't take the keys back")
	}
	if p := h.srv.last(t, protocol.TypePanel); p.Focus || !p.Open {
		t.Fatalf("sent %+v", p)
	}
}

func TestPanelTabsStayOutOfTheTabList(t *testing.T) {
	h := startPlugins(t, Options{}, 120, 30)
	if len(h.m.tabs) != 3 {
		t.Fatalf("%d tabs, want 3", len(h.m.tabs))
	}
	if strings.Contains(h.plain(), "tally") {
		t.Fatalf("the panel's tab is in the bar:\n%s", h.plain())
	}
}

// tabAreaShownCols is how wide the focused tab is.
func (m *Model) tabAreaShownCols() int {
	w, _ := m.tabArea()
	return w
}

func TestPluginShowsPanelAfterUndock(t *testing.T) {
	offScreen(t, "the docked panel")
	h := startPlugins(t, Options{}, 120, 30)
	h.m.togglePanel("tally")
	h.serverDocks(true)
	h.m.togglePanel("tally")
	h.srv.take()
	// A plugin's panel/show: the server asks for it with the tab it already has.
	h.serverDocks(true)
	if h.m.dock != "tally" || !h.m.panelFocused {
		t.Fatalf("dock %q focused %v: the plugin's request was refused", h.m.dock, h.m.panelFocused)
	}
	if p := h.srv.last(t, protocol.TypePanel); !p.Open || !p.Focus {
		t.Fatalf("the window reported %+v", p)
	}
}

func TestPluginShowsPanelAfterUndockWithNoReply(t *testing.T) {
	offScreen(t, "the docked panel")
	// Undocked before the server's reply, which never comes (the server
	// sends nothing for a panel the window closed before its tab was ready).
	h := startPlugins(t, Options{}, 120, 30)
	h.m.togglePanel("tally")
	h.m.togglePanel("tally")
	h.srv.take()
	h.serverDocks(true) // a plugin's panel/show
	if h.m.dock != "tally" || !h.m.panelFocused {
		t.Fatalf("dock %q focused %v: the plugin's request was refused", h.m.dock, h.m.panelFocused)
	}
	if p := h.srv.last(t, protocol.TypePanel); !p.Open || !p.Focus {
		t.Fatalf("the window reported %+v", p)
	}
}

func TestServerDockInNarrowWindowIsUnfocused(t *testing.T) {
	h := startPlugins(t, Options{}, 70, 30)
	h.srv.take()
	h.serverDocks(true)
	if p := h.srv.last(t, protocol.TypePanel); !p.Open || p.Focus {
		t.Fatalf("reported %+v: the keys stay with the tab", p)
	}
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" {
		t.Fatalf("j went to %q", k.Tab)
	}
}

func TestSwitchingTabsHandsTheKeysBack(t *testing.T) {
	offScreen(t, "the docked panel")
	h := startPlugins(t, Options{}, 120, 30)
	h.m.togglePanel("tally")
	h.serverDocks(true)
	h.srv.take()
	h.press("ctrl+b", "n")
	if h.m.panelFocused {
		t.Fatal("the keys stayed with the panel after switching tab")
	}
	if p := h.srv.last(t, protocol.TypePanel); !p.Open || p.Focus {
		t.Fatalf("reported %+v", p)
	}
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "b" {
		t.Fatalf("j went to %q, want the new tab", k.Tab)
	}
}
