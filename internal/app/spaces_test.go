package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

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

// popInfo is notesInfo with two popovers of plugin x, x.pop and x.pop2, 40
// by 8, and a command opening each.
var popInfo = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		notesInfo.Commands[0],
		{ID: "x.pop.open", Title: "Peek", Space: "x.pop", Plugin: "x", PluginName: "X"},
		{ID: "x.pop2.open", Title: "Peek again", Space: "x.pop2", Plugin: "x", PluginName: "X"},
	},
	Spaces: []protocol.PluginSpace{
		notesInfo.Spaces[0],
		{ID: "x.pop", Title: "Peek", Kind: "popover", Width: 40, Height: 8},
		{ID: "x.pop2", Title: "Peek again", Kind: "popover", Width: 40, Height: 8},
	},
}

// popOf is owner's popover tab of x's space.
func popOf(id, owner, space string, order int) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "Peek", Kind: "command", Cwd: "/plugins/x", FloatOf: owner, Order: order,
		Running: true, Space: "x/" + space}
}

// openPop runs space's command on tab a, checks it asks the server for a
// new popover of a, and has the server bring the floats given.
func openPop(t *testing.T, h *harness, space string, floats ...protocol.TabInfo) {
	t.Helper()
	h.m.runPlugin(space + ".open")
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "a" || n.Space != space {
		t.Fatalf("new %+v, want one for a's %s", n, space)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floats...)})
}

// popClosed checks sent closes the popover id and nothing else, and that
// its last show focuses tab with no float over it.
func popClosed(t *testing.T, sent []protocol.Message, id, tab string) {
	t.Helper()
	var closed []string
	var show *protocol.Message
	for i, m := range sent {
		switch m.Type {
		case protocol.TypeClose:
			closed = append(closed, m.Tab)
		case protocol.TypeShow:
			show = &sent[i]
		}
	}
	if len(closed) != 1 || closed[0] != id {
		t.Fatalf("closed %q, want only %s; sent %+v", closed, id, sent)
	}
	if show == nil || show.Focused != tab || len(show.Shown) != 1 {
		t.Fatalf("show %+v, want %s with nothing over it", show, tab)
	}
}

// keyTo is the tab the last key sent went to.
func keyTo(t *testing.T, h *harness) string {
	t.Helper()
	h.srv.take()
	h.press("x")
	return h.srv.last(t, protocol.TypeKey).Tab
}

func TestPopoverCommandOpensAndCloses(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	h.m.runPlugin("x.pop.open")
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "a" || n.Space != "x.pop" {
		t.Fatalf("new %+v, want one for a's x.pop", n)
	}
	// Typed before it comes: held, then sent to it.
	h.press("l", "s")
	h.srv.none(t, protocol.TypeKey)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p1", "a", "x.pop", 3))})
	var got []string
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey {
			if m.Tab != "p1" {
				t.Fatalf("held key went to %q", m.Tab)
			}
			got = append(got, m.Key.Text)
		}
	}
	if strings.Join(got, "") != "ls" {
		t.Fatalf("held keys %q, want l s", got)
	}
	if h.m.shownFloat() != "p1" {
		t.Fatalf("showing %q, want p1", h.m.shownFloat())
	}
	// The command again closes it: its program stops.
	h.m.runPlugin("x.pop.open")
	popClosed(t, h.srv.take(), "p1", "a")
	if h.m.floatShown {
		t.Fatal("still shown")
	}
}

func TestPopoverKeysGoToIt(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 3))
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "p1" {
		t.Fatalf("show %+v, want p1", show)
	}
	if to := keyTo(t, h); to != "p1" {
		t.Fatalf("a key went to %q, want p1", to)
	}
	h.srv.take()
	h.m.runPlugin("x.pop.open")
	popClosed(t, h.srv.take(), "p1", "a")
	if to := keyTo(t, h); to != "a" {
		t.Fatalf("after closing, a key went to %q, want a", to)
	}
}

func TestPopoverClosesOnTabSwitch(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 3))
	h.srv.take()
	h.press("ctrl+shift+n")
	popClosed(t, h.srv.take(), "p1", "b")
	if h.m.floatShown || h.m.focused != "b" {
		t.Fatalf("shown %v, focused %q; want b with nothing over it", h.m.floatShown, h.m.focused)
	}
}

func TestPopoverPrefixCloseTabClosesOnlyIt(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 3))
	h.srv.take()
	h.press("ctrl+b", "x")
	popClosed(t, h.srv.take(), "p1", "a")
	if strings.Contains(h.plain(), "Its program stops") || h.m.floatShown || h.m.focused != "a" {
		t.Fatalf("shown %v, focused %q:\n%s", h.m.floatShown, h.m.focused, h.plain())
	}
}

func TestPopoverProgramExitGivesKeysBack(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
	openPop(t, h, "x.pop", floatOf("fa", "a", 3), popOf("p1", "a", "x.pop", 4))
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "a" || len(show.Shown) != 1 {
		t.Fatalf("show %+v, want a with nothing over it", show)
	}
	if h.m.floatShown {
		t.Fatal("a float still shows")
	}
	if to := keyTo(t, h); to != "a" {
		t.Fatalf("a key went to %q, want a", to)
	}
}

func TestPopoverCoversSpaceFloat(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), floatOf("fa2", "a", 4))})
	h.m.toggleFloat()
	h.m.pickSpaceTab("fa2")
	h.srv.take()
	h.m.runPlugin("x.pop.open")
	// Until it comes nothing shows over the tab, and keys wait for it.
	if f := h.m.shownFloat(); f != "" {
		t.Fatalf("showing %q while the popover is made", f)
	}
	h.press("q")
	h.srv.none(t, protocol.TypeKey)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), floatOf("fa2", "a", 4), popOf("p1", "a", "x.pop", 5))})
	sent := h.srv.take()
	if show := lastOf(t, sent, protocol.TypeShow); show.Focused != "p1" {
		t.Fatalf("show %+v, want p1", show)
	}
	if k := lastOf(t, sent, protocol.TypeKey); k.Tab != "p1" {
		t.Fatalf("held key went to %q", k.Tab)
	}
	h.m.runPlugin("x.pop.open")
	popClosed(t, h.srv.take(), "p1", "a")
	if h.m.floatShown {
		t.Fatal("a float still shows")
	}
	// The space is as it was: it opens again on fa2.
	h.press(`ctrl+\`)
	if show := lastOf(t, h.srv.take(), protocol.TypeShow); show.Focused != "fa2" {
		t.Fatalf("the space opened on %+v, want fa2", show)
	}
}

func TestPopoverReplacesPopover(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 3))
	h.srv.take()
	h.m.runPlugin("x.pop2.open")
	sent := h.srv.take()
	closeAt, newAt := -1, -1
	for i, m := range sent {
		switch {
		case m.Type == protocol.TypeClose && m.Tab == "p1":
			closeAt = i
		case m.Type == protocol.TypeNew && m.Space == "x.pop2" && m.FloatOf == "a":
			newAt = i
		}
	}
	if closeAt < 0 || newAt < closeAt {
		t.Fatalf("sent %+v, want p1 closed then a new x.pop2", sent)
	}
	// p1 still listed for a moment, hung up: the one asked for shows.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p1", "a", "x.pop", 3), popOf("p2", "a", "x.pop2", 4))})
	if f := h.m.shownFloat(); f != "p2" {
		t.Fatalf("showing %q, want p2", f)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p2", "a", "x.pop2", 4))})
	if f := h.m.shownFloat(); f != "p2" {
		t.Fatalf("once p1 went, showing %q, want p2", f)
	}
}

func TestPopoverClosesWhenTooSmall(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 3))
	h.srv.take()
	h.update(tea.WindowSizeMsg{Width: 22, Height: 10})
	popClosed(t, h.srv.take(), "p1", "a")
	if h.m.floatShown || h.m.notice != floatTooSmall {
		t.Fatalf("shown %v, notice %q", h.m.floatShown, h.m.notice)
	}
}

// A popover this window let go of before it came is closed when it comes.
func TestPopoverLetGoOfClosedWhenItComes(t *testing.T) {
	// It comes after A moved to another tab.
	h := startTally(t, popInfo)
	h.focusTab("a")
	h.m.runPlugin("x.pop.open")
	h.focusTab("b")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p1", "a", "x.pop", 3))})
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "p1" {
		t.Fatalf("closed %q, want p1", c.Tab)
	}
	if h.m.floatShown || h.m.focused != "b" {
		t.Fatalf("shown %v, focused %q", h.m.floatShown, h.m.focused)
	}

	// The command pressed twice before it comes.
	h = startTally(t, popInfo)
	h.focusTab("a")
	h.m.runPlugin("x.pop.open")
	h.m.runPlugin("x.pop.open")
	if h.m.floatShown {
		t.Fatal("the second press didn't close it")
	}
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p1", "a", "x.pop", 3))})
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "p1" {
		t.Fatalf("closed %q, want p1", c.Tab)
	}
	if h.m.floatShown {
		t.Fatal("a float shows")
	}
}

// A popover this window didn't ask for (a plugin's space/open, another
// window's) is left alone: shown when the server says so, never closed.
func TestUnaskedPopoverLeftAlone(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p9", "a", "x.pop", 3))})
	h.srv.none(t, protocol.TypeClose)
	if h.m.floatShown {
		t.Fatal("a popover nobody here asked for showed")
	}

	// space/open: the server then says to show it.
	h.server(protocol.Message{Type: protocol.TypeSpace, Tab: "p9"})
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeClose {
			t.Fatalf("closed %q", m.Tab)
		}
	}
	if show := lastOf(t, sent, protocol.TypeShow); show.Focused != "p9" || h.m.shownFloat() != "p9" {
		t.Fatalf("show %+v, want p9", show)
	}
}
