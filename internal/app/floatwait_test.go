package app

// These tests are about a space or panel its plugin opens while A is typing
// in the palette, help or search: it waits (floatwait.go).

import (
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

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

// onTheWay is each way A leaves for somewhere only the server can take
// them, from what they type in: how, and the server's answer.
var onTheWay = map[string]struct {
	leave   func(h *harness)
	waiting func(m *Model) bool
	arrive  func(h *harness)
}{
	"an empty project from the palette": {
		func(h *harness) { h.press("ctrl+alt+p"); typeText(h, "gamma"); h.waitOpen(); h.press("enter") },
		func(m *Model) bool { return m.picked },
		func(h *harness) { h.inProject("pc") },
	},
	"an empty project from search": {
		func(h *harness) {
			h.m.Focus(BlockProjects)
			h.press("/")
			typeText(h, "gamma")
			h.waitOpen()
			h.press("enter")
		},
		func(m *Model) bool { return m.picked },
		func(h *harness) { h.inProject("pc") },
	},
	"a new tab from the palette": {
		func(h *harness) { h.press("ctrl+alt+p"); typeText(h, "new tab"); h.waitOpen(); h.press("enter") },
		func(m *Model) bool { return m.pendingNew > 0 },
		func(h *harness) {
			bring(h, overlayOf("ov", "a1"), tallyPanelTab, protocol.TabInfo{ID: "n1", Name: "zsh", Kind: "shell", ProjectID: "pa"})
		},
	},
	"a forum from the palette": {
		func(h *harness) {
			h.press("ctrl+alt+p")
			typeText(h, "open alpha forum")
			h.waitOpen()
			h.press("enter")
		},
		func(m *Model) bool { return m.forumAsked != "" },
		func(h *harness) { h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "fa", Focused: "fa"}) },
	},
	"the board from search": {
		func(h *harness) {
			h.m.Focus(BlockProjects)
			h.press("/")
			h.waitOpen()
			h.m.goToBoard()
		},
		func(m *Model) bool { return m.forumAsked != "" },
		func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(h.m.allTabs), append(slices.Clone(h.m.floats), append(slices.Clone(h.m.panelTabs), protocol.TabInfo{ID: "ba", Name: "Board", Kind: "board", ProjectID: "pa"})...)...), Projects: listProjects, Project: "pa"})
			h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "ba", Focused: "ba"})
		},
	},
}

// waitOpen has the plugin open its space or panel while A still types.
func (h *harness) waitOpen() { h.server(h.opens) }

// inProject is the server saying the window is in project, with the tabs as
// they are.
func (h *harness) inProject(project string) {
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(h.m.allTabs), append(slices.Clone(h.m.floats), h.m.panelTabs...)...),
		Projects: listProjects, Project: project})
}

// A leaves for somewhere while a space or panel waits: it doesn't open over
// the tab they're leaving. The panel opens once they're there, and the space
// waits for its tab.
func TestPluginFloatWaitsWhileAIsOnTheWay(t *testing.T) {
	for way, w := range onTheWay {
		for kind, p := range pluginOpens {
			t.Run(way+"/"+kind, func(t *testing.T) {
				h := waitWindow(t)
				h.opens = p.open
				w.leave(h)
				if h.m.holdsPopups() || !w.waiting(h.m) {
					t.Fatalf("still typing %v, on the way %v", h.m.holdsPopups(), w.waiting(h.m))
				}
				h.srv.take()
				h.press("x")
				if f := h.m.OpenFloatNow(); f != nil {
					t.Fatalf("%s opened before A got there", f.Name())
				}
				if to := keysTo(h.srv.take()); slices.Contains(to, "ov") || slices.Contains(to, "pt") {
					t.Fatalf("keys went to %v", to)
				}
				w.arrive(h)
				if w.waiting(h.m) {
					t.Fatal("A has got there and is still on the way")
				}
				if kind == "panel" {
					wantFloat(t, h, "there", p.float)
					return
				}
				if f := h.m.OpenFloatNow(); f != nil {
					t.Fatalf("%s opened off its tab", f.Name())
				}
				h.m.focusAsInput("a1")
				h.inProject("pa")
				wantFloat(t, h, "back on a1", p.float)
			})
		}
	}
}

// Being on the way ends when the server refuses, when the connection goes,
// when A goes elsewhere, when the server names the tab the window is on, and
// for a forum whose tab never answers, in time.
func TestOnTheWayEnds(t *testing.T) {
	forum, project := func(h *harness) { h.m.goToForumOf("pa") }, func(h *harness) { h.m.landProject("pc") }
	refused := func(typ string) func(h *harness) {
		return func(h *harness) {
			id := h.srv.last(h.t, typ).ID
			if id == "" {
				h.t.Fatalf("the %s message has no id to refuse", typ)
			}
			h.server(protocol.Message{Type: protocol.TypeError, ID: id, Text: "no"})
		}
	}
	named := func(h *harness) { h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a1", Focused: "a1"}) }
	elsewhere := func(h *harness) { h.m.focusAsInput("a2"); h.m.focusAsInput("a1") }
	for name, c := range map[string]struct{ leave, end func(h *harness) }{
		"forum refused":           {forum, refused(protocol.TypeForum)},
		"forum, then elsewhere":   {forum, elsewhere},
		"forum, then named here":  {forum, named},
		"forum never answers":     {forum, func(h *harness) { h.m.now = func() time.Time { return time.Now().Add(time.Minute) } }},
		"project refused":         {project, refused(protocol.TypeProject)},
		"project, then elsewhere": {project, elsewhere},
		"project, named here":     {project, named},
	} {
		t.Run(name, func(t *testing.T) {
			h := waitWindow(t)
			c.leave(h)
			h.server(pluginOpens["panel"].open)
			h.m.syncPluginFloat()
			h.press("ctrl+alt+p")
			h.server(pluginOpens["panel"].open)
			closeTyping(t, h)
			if len(h.m.pluginFloats) == 0 {
				t.Fatal("nothing waits while A is on the way")
			}
			c.end(h)
			h.update(nil)
			wantFloat(t, h, "after it", pluginOpens["panel"].float)
		})
	}
	// The forum's tab already open and A on it: the server still names it.
	h := waitWindow(t)
	h.m.focusAsInput("fa")
	h.m.goToForumOf("pa")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "fa", Focused: "fa"})
	if h.m.forumAsked != "" {
		t.Error("on the forum, and still on the way to it")
	}
}

// A new server starts its plugins afresh: what one asked for before that
// doesn't open, nor is A still on the way anywhere.
func TestNothingWaitsAfterConnectingAgain(t *testing.T) {
	for kind, p := range pluginOpens {
		h := waitWindow(t)
		h.m.goToForumOf("pa")
		h.press("ctrl+alt+p")
		h.server(p.open)
		h.update(reconnectedMsg{h.srv})
		h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
		bring(h, overlayOf("ov", "a1"), tallyPanelTab)
		closeTyping(t, h)
		h.update(nil)
		if f := h.m.OpenFloatNow(); f != nil {
			t.Errorf("%s: %s opened", kind, f.Name())
		}
		if h.m.forumAsked != "" {
			t.Errorf("%s: still on the way to the forum", kind)
		}
	}
}

// A on b1 picks an empty project and the server goes back to b1 before it
// says so: the window is on b1, and stays there when it's resized.
func TestServerNamesTheTabAPickedFrom(t *testing.T) {
	h := listWindow(t, "b1")
	h.m.landProject("pc")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b1", Focused: "b1"})
	if h.m.picked {
		t.Fatal("still waiting for the project")
	}
	h.srv.take()
	h.update(tea.WindowSizeMsg{Width: 180, Height: 45})
	if shows := showsIn(h.srv.take()); h.m.nothingOpen() || !slices.Contains(shows, "b1:b1") {
		t.Fatalf("nothing open %v, shows %q, want b1", h.m.nothingOpen(), shows)
	}
}
