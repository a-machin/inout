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
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, append(threeTabs[:3:3], tallyTab))
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: tallyInfo})
	cases := []struct {
		name  string
		setup func()
		ctx   string
		want  bool
	}{
		{"claude tab", func() { h.m.setFocus("b"); h.m.tabs[1].State = "working" }, "tab.claude", true},
		{"claude on shell", func() { h.m.setFocus("a") }, "tab.claude", false},
		{"shell tab", func() { h.m.setFocus("a") }, "tab.shell", true},
		{"shell with Claude state", func() {
			h.m.setFocus("a")
			h.m.tabs[0].State = "working"
		}, "tab.shell", false},
		{"needs you by state", func() {
			h.m.tabs[0].State = "needs_you"
		}, "tab.needs-you", true},
		{"needs you by look", func() {
			h.m.tabs[0].State, h.m.tabs[0].Look = "working", "see this"
		}, "tab.needs-you", true},
		{"not needing you", func() {
			h.m.tabs[0].State, h.m.tabs[0].Look = "working", ""
		}, "tab.needs-you", false},
		{"no float", func() { h.m.floatShown = false }, "float", false},
		{"panel closed", func() {}, "panel.tally.open", false},
		{"unknown context", func() {}, "nonsense", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.setup()
			if got := h.m.holds([]string{c.ctx}); got != c.want {
				t.Fatalf("holds(%s) = %v", c.ctx, got)
			}
		})
	}
	h.m.setFocus("a")
	h.m.tabs[0].State = ""
	h.m.floatShown = true
	if !h.m.holds([]string{"float"}) {
		t.Fatal("float shows but doesn't hold")
	}
	h.m.floatShown = false
	h.m.dock, h.m.panelFocused = "tally", false
	if !h.m.holds([]string{"panel.tally.open"}) || h.m.holds([]string{"panel.tally.focused"}) {
		t.Fatal("docked unfocused panel")
	}
	h.m.panelFocused = true
	if !h.m.holds([]string{"panel.tally.open", "panel.tally.focused"}) {
		t.Fatal("focused panel")
	}
	if h.m.holds([]string{"tab.shell", "tab.claude"}) {
		t.Fatal("every context must hold")
	}
}
