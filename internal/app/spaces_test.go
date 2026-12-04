package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// notesInfo is a plugin x with the space x.notes and a command that opens it.
var notesInfo = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{{ID: "x.notes.open", Title: "Notes for this tab", Space: "x.notes", Plugin: "x", PluginName: "X"}},
	Spaces:   []protocol.PluginSpace{{ID: "x.notes", Title: "Notes", Icon: "✎"}},
}

// notesOf is owner's space tab of x.notes.
func notesOf(id, owner string, order int) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "Notes", Kind: "command", Cwd: "/plugins/x", FloatOf: owner, Order: order,
		Running: true, Space: "x/x.notes"}
}

func TestSpaceCommandOpensAndHides(t *testing.T) {
	h := startTally(t, notesInfo)
	h.focusTab("a")
	h.m.runPlugin("x.notes.open")
	sent := h.srv.take()
	var asked protocol.Message
	for _, m := range sent {
		switch m.Type {
		case protocol.TypeCommand:
			t.Fatalf("a space command went to the plugin: %+v", m)
		case protocol.TypeNew:
			asked = m
		}
	}
	if asked.FloatOf != "a" || asked.Space != "x.notes" || !strings.HasPrefix(asked.ID, "float-") || asked.Kind != "" || asked.Another {
		t.Fatalf("new %+v, want one for a's x.notes", asked)
	}
	if !h.m.floatShown {
		t.Fatal("the space didn't show")
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(notesOf("fx", "a", 3))})
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "fx" {
		t.Fatalf("show %+v, want fx", show)
	}

	// Showing: the command hides the space.
	h.srv.take()
	h.m.runPlugin("x.notes.open")
	if h.m.floatShown {
		t.Fatal("the command didn't hide the space")
	}
	h.srv.none(t, protocol.TypeNew)

	// With a terminal showing in the space, the command moves to its space
	// tab, already open, rather than hiding or asking again.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 2), notesOf("fx", "a", 3))})
	h.m.toggleFloat()
	h.m.pickSpaceTab("fa")
	h.srv.take()
	h.m.runPlugin("x.notes.open")
	if !h.m.floatShown || h.m.shownFloat() != "fx" {
		t.Fatalf("showing %v %q, want fx", h.m.floatShown, h.m.shownFloat())
	}
	if show := lastOf(t, h.srv.take(), protocol.TypeShow); show.Focused != "fx" {
		t.Fatalf("show %+v", show)
	}
}

// A space tab asked for that the server refuses leaves the space hidden.
func TestSpaceCommandRefused(t *testing.T) {
	h := startTally(t, notesInfo)
	h.focusTab("a")
	h.m.runPlugin("x.notes.open")
	asked := h.srv.last(t, protocol.TypeNew)
	h.server(protocol.Message{Type: protocol.TypeError, ID: asked.ID, Text: "no plugin has the space x.notes"})
	if h.m.floatShown {
		t.Fatal("the empty space still shows")
	}
}

func TestSpaceRowShowsIcon(t *testing.T) {
	h := startTally(t, notesInfo)
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 2), notesOf("fx", "a", 3))})
	h.m.toggleFloat()
	_, by, _, _ := h.m.floatRect()
	row := ansi.Strip(h.view()[by+1])
	if !strings.Contains(row, " ⌗ 1 sh │ ✎ 2 Notes ") || strings.Contains(row, "⌗ 2") {
		t.Fatalf("space row %q", row)
	}
	// Its plugin gone, it is drawn as a terminal.
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{}})
	if row := ansi.Strip(h.view()[by+1]); !strings.Contains(row, "⌗ 2 Notes") {
		t.Fatalf("space row with its plugin gone %q", row)
	}
}

// The server shows a space tab a plugin opened in the window on its tab.
func TestSpaceShownByTheServer(t *testing.T) {
	h := startTally(t, notesInfo)
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 2), notesOf("fx", "a", 3), notesOf("fb", "b", 4))})
	h.server(protocol.Message{Type: protocol.TypeSpace, Tab: "fb"})
	if h.m.floatShown {
		t.Fatal("another tab's space tab showed")
	}
	h.server(protocol.Message{Type: protocol.TypeSpace, Tab: "fx"})
	if !h.m.floatShown || h.m.shownFloat() != "fx" || h.m.focused != "a" {
		t.Fatalf("showing %v %q over %q, want fx over a", h.m.floatShown, h.m.shownFloat(), h.m.focused)
	}
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "fx" {
		t.Fatalf("show %+v", show)
	}
}
