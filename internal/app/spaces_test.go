package app

import (
	"slices"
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

// popHidden checks sent closes nothing (the popover's program keeps
// running) and that its last show focuses tab with no float over it.
func popHidden(t *testing.T, sent []protocol.Message, tab string) {
	t.Helper()
	var show *protocol.Message
	for i, m := range sent {
		switch m.Type {
		case protocol.TypeClose:
			t.Fatalf("closed %q, want the popover only hidden; sent %+v", m.Tab, sent)
		case protocol.TypeShow:
			show = &sent[i]
		}
	}
	if show == nil || show.Focused != tab || len(show.Shown) != 1 {
		t.Fatalf("show %+v, want %s with nothing over it", show, tab)
	}
}

// popReshown runs space's command on tab a and checks the popover id that
// is already there shows again: no new one is asked for, nothing closes.
func popReshown(t *testing.T, h *harness, space, id string) {
	t.Helper()
	h.srv.take()
	h.m.runPlugin(space + ".open")
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeNew || m.Type == protocol.TypeClose {
			t.Fatalf("sent %+v, want %s shown again", m, id)
		}
	}
	if show := lastOf(t, sent, protocol.TypeShow); show.Focused != id || h.m.shownFloat() != id {
		t.Fatalf("show %+v, showing %q; want %s", show, h.m.shownFloat(), id)
	}
}

// newIn is the last new message in sent.
func newIn(t *testing.T, sent []protocol.Message) protocol.Message {
	t.Helper()
	for i := len(sent) - 1; i >= 0; i-- {
		if sent[i].Type == protocol.TypeNew {
			return sent[i]
		}
	}
	t.Fatalf("no new message sent; sent %+v", sent)
	return protocol.Message{}
}

// keyTo is the tab the last key sent went to.
func keyTo(t *testing.T, h *harness) string {
	t.Helper()
	h.srv.take()
	h.press("x")
	return h.srv.last(t, protocol.TypeKey).Tab
}

func TestPopoverCommandOpensAndHides(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	h.m.runPlugin("x.pop.open")
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "a" || n.Space != "x.pop" {
		t.Fatalf("new %+v, want one for a's x.pop", n)
	}
	// Typed before it comes: held, then sent to it.
	h.press("l", "s")
	h.srv.none(t, protocol.TypeKey)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p1", "a", "x.pop", 3))})
	var got []string
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeKey:
			if m.Tab != "p1" {
				t.Fatalf("held key went to %q", m.Tab)
			}
			got = append(got, m.Key.Text)
		case protocol.TypeNew:
			// Nothing else is asked for: no shell float under the popover.
			t.Fatalf("the popover arriving sent %+v", m)
		}
	}
	if strings.Join(got, "") != "ls" {
		t.Fatalf("held keys %q, want l s", got)
	}
	if h.m.shownFloat() != "p1" {
		t.Fatalf("showing %q, want p1", h.m.shownFloat())
	}
	// The command again hides it: its program keeps running.
	h.m.runPlugin("x.pop.open")
	popHidden(t, h.srv.take(), "a")
	if h.m.floatShown {
		t.Fatal("still shown")
	}
	// Once more shows the same program again.
	popReshown(t, h, "x.pop", "p1")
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
	popHidden(t, h.srv.take(), "a")
	if to := keyTo(t, h); to != "a" {
		t.Fatalf("after hiding, a key went to %q, want a", to)
	}
}

func TestPopoverHidesOnTabSwitch(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 3))
	h.srv.take()
	h.press("ctrl+shift+n")
	popHidden(t, h.srv.take(), "b")
	if h.m.floatShown || h.m.focused != "b" {
		t.Fatalf("shown %v, focused %q; want b with nothing over it", h.m.floatShown, h.m.focused)
	}
	// Back on a, the command shows the same program.
	h.focusTab("a")
	if h.m.floatShown {
		t.Fatal("the popover showed again by itself")
	}
	popReshown(t, h, "x.pop", "p1")
}

// Prefix next, previous and new tab with a popover showing hide it and then
// do what they would without it, in one press.
func TestPopoverPrefixTabKeysHideIt(t *testing.T) {
	for _, c := range []struct {
		key     string
		focused string
	}{{"n", "b"}, {"p", "c"}} {
		h := startTally(t, popInfo)
		h.focusTab("a")
		openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 3))
		h.srv.take()
		h.press("ctrl+b", c.key)
		popHidden(t, h.srv.take(), c.focused)
		if h.m.floatShown {
			t.Fatalf("ctrl+b %s left a float showing", c.key)
		}
	}

	h := startTally(t, popInfo)
	h.focusTab("a")
	openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 3))
	h.srv.take()
	h.press("ctrl+b", "t")
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeClose {
			t.Fatalf("ctrl+b t closed %q", m.Tab)
		}
	}
	if n := newIn(t, sent); n.FloatOf != "" {
		t.Fatalf("new %+v, want a new tab", n)
	}
	if h.m.floatShown {
		t.Fatal("a float still shows")
	}
}

// Prefix close tab with a popover showing asks first, as for a space float,
// then ends the popover's program; the tab under it stays.
func TestPopoverPrefixCloseTabAsksThenEndsIt(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 3))
	h.srv.take()
	h.press("ctrl+b", "x")
	h.srv.none(t, protocol.TypeClose)
	if !strings.Contains(h.plain(), "Close Peek?") || !strings.Contains(boxText(h), "Its program stops.") {
		t.Fatalf("no question:\n%s", h.plain())
	}
	h.arm()
	h.press("n")
	h.srv.none(t, protocol.TypeClose)
	if h.m.shownFloat() != "p1" {
		t.Fatalf("n: showing %q, want p1", h.m.shownFloat())
	}

	h.press("ctrl+b", "x")
	h.arm()
	h.press("y")
	sent := h.srv.take()
	var closed []string
	for _, m := range sent {
		if m.Type == protocol.TypeClose {
			closed = append(closed, m.Tab)
		}
	}
	if len(closed) != 1 || closed[0] != "p1" {
		t.Fatalf("closed %q, want only p1", closed)
	}
	if show := lastOf(t, sent, protocol.TypeShow); show.Focused != "a" || len(show.Shown) != 1 {
		t.Fatalf("show %+v, want a with nothing over it", show)
	}
	if h.m.floatShown || h.m.focused != "a" {
		t.Fatalf("shown %v, focused %q", h.m.floatShown, h.m.focused)
	}
}

// The question names the popover by its title in the plugin's manifest,
// even when its tab's name has changed since.
func TestPopoverCloseAsksByManifestTitle(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	renamed := popOf("p1", "a", "x.pop", 3)
	renamed.Name = "something else"
	openPop(t, h, "x.pop", renamed)
	h.srv.take()
	h.press("ctrl+b", "x")
	if p := h.plain(); !strings.Contains(p, "Close Peek?") || strings.Contains(p, "something else") {
		t.Fatalf("question doesn't use the manifest's title:\n%s", p)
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

func TestPopoverHiddenByPluginGivesKeysBack(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
	openPop(t, h, "x.pop", floatOf("fa", "a", 3), popOf("p1", "a", "x.pop", 4))
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "p1"})
	if h.m.popoverUp() || h.m.floatShown {
		t.Fatal("the popover still shows")
	}
	popHidden(t, h.srv.take(), "a")
	if !slices.ContainsFunc(h.m.floats, func(t protocol.TabInfo) bool { return t.ID == "p1" }) {
		t.Fatal("the popover's tab is gone from the floats")
	}
	if to := keyTo(t, h); to != "a" {
		t.Fatalf("a key went to %q, want a", to)
	}
}

func TestPopoverHideForAnotherLeavesItShowing(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 4))
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "p2"})
	if !h.m.popoverUp() {
		t.Fatal("a hide for another popover hid this one")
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
	popHidden(t, h.srv.take(), "a")
	if h.m.floatShown {
		t.Fatal("a float still shows")
	}
	// The space is as it was: it opens again on fa2, not the popover.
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
	for _, m := range sent {
		if m.Type == protocol.TypeClose {
			t.Fatalf("closed %q, want p1 only hidden", m.Tab)
		}
	}
	if n := newIn(t, sent); n.Space != "x.pop2" || n.FloatOf != "a" {
		t.Fatalf("new %+v, want a new x.pop2", n)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p1", "a", "x.pop", 3), popOf("p2", "a", "x.pop2", 4))})
	if f := h.m.shownFloat(); f != "p2" {
		t.Fatalf("showing %q, want p2", f)
	}
	// The first is still there, hidden: its command shows it again.
	popReshown(t, h, "x.pop", "p1")
}

func TestPopoverHidesWhenTooSmall(t *testing.T) {
	h := startTally(t, popInfo)
	h.focusTab("a")
	openPop(t, h, "x.pop", popOf("p1", "a", "x.pop", 3))
	h.srv.take()
	h.update(tea.WindowSizeMsg{Width: 22, Height: 10})
	popHidden(t, h.srv.take(), "a")
	if h.m.floatShown || h.m.notice != floatTooSmall {
		t.Fatalf("shown %v, notice %q", h.m.floatShown, h.m.notice)
	}
}

// A popover this window let go of before it came stays hidden when it
// comes, running, and its command shows it.
func TestPopoverLetGoOfStaysHiddenWhenItComes(t *testing.T) {
	// It comes after A moved to another tab.
	h := startTally(t, popInfo)
	h.focusTab("a")
	h.m.runPlugin("x.pop.open")
	h.focusTab("b")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p1", "a", "x.pop", 3))})
	h.srv.none(t, protocol.TypeClose)
	if h.m.floatShown || h.m.focused != "b" {
		t.Fatalf("shown %v, focused %q", h.m.floatShown, h.m.focused)
	}
	h.focusTab("a")
	popReshown(t, h, "x.pop", "p1")

	// The command pressed twice before it comes.
	h = startTally(t, popInfo)
	h.focusTab("a")
	h.m.runPlugin("x.pop.open")
	h.m.runPlugin("x.pop.open")
	if h.m.floatShown {
		t.Fatal("the second press didn't hide it")
	}
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p1", "a", "x.pop", 3))})
	h.srv.none(t, protocol.TypeClose)
	if h.m.floatShown {
		t.Fatal("a float shows")
	}
	popReshown(t, h, "x.pop", "p1")

	// Three times before it comes: the third ask gets the one tab the
	// server has, and it shows.
	h = startTally(t, popInfo)
	h.focusTab("a")
	for range 3 {
		h.m.runPlugin("x.pop.open")
	}
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(popOf("p1", "a", "x.pop", 3))})
	h.srv.none(t, protocol.TypeClose)
	if f := h.m.shownFloat(); f != "p1" {
		t.Fatalf("showing %q, want p1", f)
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
