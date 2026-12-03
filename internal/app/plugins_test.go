package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

var tallyCommands = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "tally.reset", Title: "Tally: reset this tab", When: []string{"tab.claude"}, Plugin: "tally", PluginName: "Tally"},
		{ID: "tally.float", Title: "Tally: float only", When: []string{"float"}, Plugin: "tally", PluginName: "Tally"},
	},
	Keys: []protocol.PluginKey{
		{Key: "prefix T", Command: "tally.reset", When: []string{"tab.claude"}},
		{Key: "ctrl+shift+y", Command: "tally.float", When: []string{"float"}},
	},
}

func startTally(t *testing.T, info *protocol.PluginsInfo) *harness {
	t.Helper()
	tabs := slices.Clone(threeTabs)
	tabs[1].State = "working" // tab b has a Claude state
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, tabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	h.srv.take()
	return h
}

func (h *harness) focusTab(id string) {
	h.t.Helper()
	h.m.setFocus(id)
	h.srv.take()
}

func commands(h *harness) []protocol.Message {
	var out []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeCommand {
			out = append(out, m)
		}
	}
	return out
}

func TestPaletteListsPluginCommands(t *testing.T) {
	h := startTally(t, tallyCommands)

	h.focusTab("a")
	h.press("ctrl+b", "/")
	h.press("T", "a", "l", "l", "y")
	if strings.Contains(h.plain(), "Tally: reset this tab") {
		t.Fatalf("shown on a shell tab:\n%s", h.plain())
	}
	h.m.closePalette()

	h.focusTab("b")
	h.press("ctrl+b", "/")
	h.press("T", "a", "l", "l", "y")
	if row := h.plain(); !strings.Contains(row, "Tally: reset this tab") || !strings.Contains(row, "ctrl+b T") {
		t.Fatalf("not shown on a Claude tab:\n%s", row)
	}
	h.press("enter")
	got := commands(h)
	if len(got) != 1 || got[0].Name != "tally.reset" || got[0].Tab != "b" {
		t.Fatalf("picking sent %+v", got)
	}

	// A stopped plugin's entry says so, and still sends.
	stopped := *tallyCommands
	stopped.Commands = []protocol.PluginCommand{{ID: "tally.reset", Title: "Tally: reset this tab",
		When: []string{"tab.claude"}, Plugin: "tally", PluginName: "Tally", Stopped: true}}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &stopped})
	h.srv.take()
	h.press("ctrl+b", "/")
	h.press("T", "a", "l", "l", "y")
	if !strings.Contains(h.plain(), "stopped") {
		t.Fatalf("no stopped:\n%s", h.plain())
	}
	h.press("enter")
	if got := commands(h); len(got) != 1 || got[0].Name != "tally.reset" {
		t.Fatalf("stopped one sent %+v", got)
	}
}

func TestPluginKeyWhen(t *testing.T) {
	h := startTally(t, tallyCommands)

	h.focusTab("b")
	h.press("ctrl+b", "T")
	if got := commands(h); len(got) != 1 || got[0].Name != "tally.reset" || got[0].Tab != "b" {
		t.Fatalf("on a Claude tab sent %+v", got)
	}

	h.focusTab("a")
	h.press("ctrl+b", "T")
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeCommand || m.Type == protocol.TypeKey {
			t.Fatalf("on a shell tab sent %+v", m)
		}
	}

	h.press("ctrl+shift+y")
	sent = h.srv.take()
	if len(sent) != 1 || sent[0].Type != protocol.TypeKey || sent[0].Tab != "a" {
		t.Fatalf("a key whose when fails should reach the tab: %+v", sent)
	}
}

func TestContexts(t *testing.T) {
	cases := []struct {
		name  string
		setup func(m *Model)
		ctx   []string
		want  bool
	}{
		{"claude tab", func(m *Model) { m.setFocus("b"); m.tabs[1].State = "working" }, []string{"tab.claude"}, true},
		{"claude on shell", func(m *Model) { m.setFocus("a") }, []string{"tab.claude"}, false},
		{"shell tab", func(m *Model) { m.setFocus("a") }, []string{"tab.shell"}, true},
		{"shell with Claude state", func(m *Model) { m.setFocus("a"); m.tabs[0].State = "working" }, []string{"tab.shell"}, false},
		{"needs you by state", func(m *Model) { m.setFocus("a"); m.tabs[0].State = "needs_you" }, []string{"tab.needs-you"}, true},
		{"needs you by look", func(m *Model) { m.setFocus("a"); m.tabs[0].State, m.tabs[0].Look = "working", "see this" }, []string{"tab.needs-you"}, true},
		{"not needing you", func(m *Model) { m.setFocus("a"); m.tabs[0].State = "working" }, []string{"tab.needs-you"}, false},
		{"no float", func(m *Model) {}, []string{"float"}, false},
		{"float shows", func(m *Model) { m.floatShown = true }, []string{"float"}, true},
		{"panel closed", func(m *Model) {}, []string{"panel.tally.open"}, false},
		{"panel open unfocused", func(m *Model) { m.dock = "tally" }, []string{"panel.tally.open"}, true},
		{"panel open not focused", func(m *Model) { m.dock = "tally" }, []string{"panel.tally.focused"}, false},
		{"panel focused", func(m *Model) { m.dock, m.panelFocused = "tally", true }, []string{"panel.tally.open", "panel.tally.focused"}, true},
		{"another panel", func(m *Model) { m.dock = "tally" }, []string{"panel.other.open"}, false},
		{"unknown context", func(m *Model) {}, []string{"nonsense"}, false},
		{"every context must hold", func(m *Model) { m.setFocus("a") }, []string{"tab.shell", "tab.claude"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, append(threeTabs[:3:3], tallyTab))
			h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: tallyInfo})
			c.setup(h.m)
			if got := h.m.holds(c.ctx); got != c.want {
				t.Fatalf("holds(%v) = %v", c.ctx, got)
			}
		})
	}
}

var twoKeys = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "tally.reset", Title: "Tally: reset this tab", Plugin: "tally", PluginName: "Tally"},
	},
	Keys: []protocol.PluginKey{
		{Key: "prefix T", Command: "tally.reset", When: []string{"tab.claude"}},
		{Key: "ctrl+shift+y", Command: "tally.reset", When: []string{"float"}},
	},
}

func TestPluginKeyWhenIsThePressedKeys(t *testing.T) {
	h := startTally(t, twoKeys)
	h.focusTab("b") // a Claude tab, no float
	h.press("ctrl+b", "T")
	if got := commands(h); len(got) != 1 || got[0].Name != "tally.reset" {
		t.Fatalf("prefix T was held back by the other key's when: %+v", got)
	}
	// Other key's entry doesn't count, only its own: the float key's fails here.
	if h.m.pluginKeyHolds("tally.reset", "ctrl+shift+y", false) {
		t.Fatal("float key held without a float")
	}
	if !h.m.pluginKeyHolds("tally.reset", "T", true) {
		t.Fatal("prefix T should hold on a Claude tab")
	}
	h.m.floatShown = true
	if !h.m.pluginKeyHolds("tally.reset", "ctrl+shift+y", false) {
		t.Fatal("float key should hold with a float")
	}
}

func TestPaletteKeyColumnFollowsKeyWhen(t *testing.T) {
	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: "tally.reset", Title: "Tally: reset this tab", Plugin: "tally", PluginName: "Tally"}},
		Keys:     []protocol.PluginKey{{Key: "prefix T", Command: "tally.reset", When: []string{"tab.claude"}}},
	}
	h := startTally(t, info)
	h.focusTab("a") // shell: the command shows, its key doesn't hold
	items := h.m.pluginPaletteItems("")
	if len(items) != 1 || items[0].right != "" {
		t.Fatalf("shell tab: %+v", items)
	}
	h.focusTab("b")
	items = h.m.pluginPaletteItems("")
	if len(items) != 1 || items[0].right != "ctrl+b T" {
		t.Fatalf("Claude tab: %+v", items)
	}
}

func TestPanelCommandTogglesPanel(t *testing.T) {
	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: "tally.panel", Title: "Tally: show panel", Panel: "tally", Plugin: "tally", PluginName: "Tally"}},
		Panels:   tallyInfo.Panels,
	}
	h := startTally(t, info)
	h.press("ctrl+b", "/")
	h.press("T", "a", "l", "l", "y")
	h.press("enter")
	var panel bool
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeCommand:
			t.Fatalf("a panel command sent %+v", m)
		case protocol.TypePanel:
			panel = m.Name == "tally" && m.Open
		}
	}
	if !panel || h.m.dock != "tally" {
		t.Fatalf("panel not docked (dock %q)", h.m.dock)
	}
}

func TestKeymapRebuildKeepsPluginKeys(t *testing.T) {
	h := startTally(t, tallyCommands)
	if !h.m.keymap.IsPlugin("tally.reset") {
		t.Fatal("plugin key missing after the plugins message")
	}
	h.m.rebuildKeymap()
	if a, ok := h.m.keymap.AfterPrefix("T"); !ok || a != "tally.reset" || !h.m.keymap.IsPlugin(a) {
		t.Fatalf("rebuild lost the plugin key: %q %v", a, ok)
	}
}

var directAndPrefix = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "tally.reset", Title: "Tally: reset this tab", Plugin: "tally", PluginName: "Tally"},
	},
	Keys: []protocol.PluginKey{
		{Key: "ctrl+shift+y", Command: "tally.reset", When: []string{"float"}},
		{Key: "prefix T", Command: "tally.reset", When: []string{"tab.claude"}},
	},
}

func TestEveryKeyOfACommandIsBoundAndGatedByItsOwnWhen(t *testing.T) {
	h := startTally(t, directAndPrefix)
	h.focusTab("b") // Claude tab, no float
	h.press("ctrl+b", "T")
	if got := commands(h); len(got) != 1 {
		t.Fatalf("prefix T sent %+v", got)
	}
	h.press("ctrl+shift+y") // its when (float) fails: the tab gets it
	sent := h.srv.take()
	if len(sent) != 1 || sent[0].Type != protocol.TypeKey {
		t.Fatalf("direct key without a float sent %+v", sent)
	}
	h.focusTab("a") // shell tab: prefix T's when fails, nothing reaches the tab
	h.press("ctrl+b", "T")
	for _, m := range h.srv.take() {
		t.Fatalf("prefix T on a shell tab sent %+v", m)
	}
}

func TestSettingReplacesDirectKeyButPrefixKeyStays(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"tally.reset": "ctrl+alt+k"}
	tabs := slices.Clone(threeTabs)
	tabs[1].State = "working"
	h := startWith(t, Options{Settings: s}, 120, 30, tabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: directAndPrefix})
	h.srv.take()
	h.focusTab("b")
	h.press("ctrl+b", "T")
	if got := commands(h); len(got) != 1 {
		t.Fatalf("prefix T sent %+v", got)
	}
	if _, ok := h.m.keymap.Direct("ctrl+shift+y"); ok {
		t.Fatal("the manifest's direct key still acts")
	}
	if a, ok := h.m.keymap.Direct("ctrl+alt+k"); !ok || a != "tally.reset" {
		t.Fatalf("the setting's key = %q", a)
	}
	// The setting's key has no entry of its own, so the command's when alone gates it.
	h.press("ctrl+alt+k")
	if got := commands(h); len(got) != 1 {
		t.Fatalf("the setting's key sent %+v", got)
	}
}

func TestPaletteShowsTheSecondKeyWhenTheFirstsWhenFails(t *testing.T) {
	h := startTally(t, directAndPrefix)
	h.focusTab("b") // the first key (float) fails, the second (tab.claude) holds
	items := h.m.pluginPaletteItems("")
	if len(items) != 1 || items[0].right != "ctrl+b T" {
		t.Fatalf("second key: %+v", items)
	}
	h.m.floatShown = true
	items = h.m.pluginPaletteItems("")
	if items[0].right != "ctrl+shift+y" {
		t.Fatalf("first key: %+v", items)
	}
	h.m.floatShown = false
	h.focusTab("a")
	if items = h.m.pluginPaletteItems(""); items[0].right != "" {
		t.Fatalf("no key holds: %+v", items)
	}
}
