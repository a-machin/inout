package app

// These tests are about a space or panel its plugin opens while A is typing
// anywhere in InOut: it waits (floatwait.go).

import (
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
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
	"palette":                    func(h *harness) { h.press("ctrl+alt+p") },
	"help":                       func(h *harness) { h.press("ctrl+shift+?"); h.press("/") },
	"search":                     func(h *harness) { h.m.Focus(BlockProjects); h.press("/") },
	"a session's new name":       func(h *harness) { h.m.Focus(BlockList); h.press("r", "ctrl+u") },
	"a project's new name":       func(h *harness) { h.m.Focus(BlockProjects); h.press("r", "ctrl+u") },
	"a new project's name":       func(h *harness) { h.m.Focus(BlockProjects); h.press("n") },
	"the move picker":            func(h *harness) { h.m.Focus(BlockList); h.press("m") },
	"the move picker's new name": func(h *harness) { h.m.Focus(BlockList); h.press("m", "z", "z", "z", "enter", "ctrl+u") },
	"a tab's new name":           func(h *harness) { h.m.do(keys.RenameTab); h.press("ctrl+u") },
	"copy mode's search":         func(h *harness) { h.server(screenOf("a1", 48, map[int]string{0: "here"})); h.press("ctrl+x", "/") },
	"a text box on settings":     openSettingsBox,
	"the notes as they open":     func(h *harness) { h.press("ctrl+shift+e") },
	"the notes": func(h *harness) {
		h.press("ctrl+shift+e")
		bring(h, overlayOf("ov", "a1"), tallyPanelTab, notesTabOf("nt", "am"))
	},
}

// openSettingsBox opens the settings page with its first text box up, empty.
func openSettingsBox(h *harness) {
	h.m.do(keys.Settings)
	for i, r := range h.m.settingsRows() {
		if r.kind != rowText {
			continue
		}
		h.m.settingsPage.sel = i
		h.press("enter", "ctrl+u")
		return
	}
	h.t.Fatal("no text box on the settings page")
}

// typedIn is what has been typed in the open place, in InOut's own box or,
// for notes whose tab hasn't come, held for them. What the notes' tab got is
// in what the window sent.
func typedIn(m *Model) string {
	if f := m.openSpaceFloat(); f != nil && f.kind == spaceNotes {
		return typedTo(m.floatHeld, "")
	}
	p, _ := m.shell.float.(*movePicker)
	switch b := m.searching(); {
	case m.mode == modeRename:
		return m.input.Value()
	case m.mode == modeCopy && m.copy.search != nil:
		return m.copy.search.Value()
	case m.mode == modeSettings && m.settingsPage.input != nil:
		return m.settingsPage.input.Value()
	case p != nil:
		return p.filter.Value()
	case m.shell.float == nil && m.shell.projects.edit != nil:
		return m.shell.projects.edit.box.Value()
	case m.shell.float == nil && m.shell.list.edit != nil:
		return m.shell.list.edit.Value()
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

// closeTyping leaves what A types in with esc, as far as the terminal or the
// block under it.
func closeTyping(t *testing.T, h *harness) {
	t.Helper()
	for i := 0; h.m.typing() || h.m.mode != modeTab; i++ {
		if i > 4 {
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
				before := h.srv.take()
				h.server(p.open)
				typeText(h, "pha")
				sent := h.srv.take()
				if got := typedIn(h.m) + typedTo(append(before, sent...), "nt"); got != "alpha" {
					t.Fatalf("typed %q, want alpha", got)
				}
				if to := slices.DeleteFunc(keysTo(sent), func(tab string) bool { return tab == "nt" }); len(to) != 0 {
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
		func(m *Model) bool { return len(m.newAsks) > 0 },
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
// the tab they're leaving. The panel opens once they're there and have stopped
// typing for it, and the space waits for its tab.
func TestPluginFloatWaitsWhileAIsOnTheWay(t *testing.T) {
	for way, w := range onTheWay {
		for kind, p := range pluginOpens {
			t.Run(way+"/"+kind, func(t *testing.T) {
				h := waitWindow(t)
				h.opens = p.open
				w.leave(h)
				if h.m.typing() || !w.waiting(h.m) {
					t.Fatalf("still typing %v, on the way %v", h.m.typing(), w.waiting(h.m))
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
				if h.m.midSentence() { // the x was for the tab that's come
					if f := h.m.OpenFloatNow(); f != nil {
						t.Fatalf("%s opened while A types for the tab", f.Name())
					}
					h.stoppedTyping()
					h.update(typingOverMsg{})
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

// Plugins' pop-ups and inputs, and files Claude offers, wait for a name
// being typed too, and show once it's done.
func TestPopupsWaitForANameBeingTyped(t *testing.T) {
	for _, place := range []string{"a session's new name", "a project's new name", "a new project's name", "the move picker", "the notes as they open", "the notes"} {
		for name, c := range map[string]struct {
			msg protocol.Message
			in  mode
		}{
			"pop-up": {protocol.Message{Type: protocol.TypePopup, Tab: "a1", ID: "p1", Name: "Deploy?", Open: true, Choices: []protocol.Choice{{Key: "p", Label: "Yes"}}}, modePluginPopup},
			"input":  {protocol.Message{Type: protocol.TypeInput, Tab: "a1", ID: "i1", Title: "Note"}, modePluginInput},
			"offer":  {protocol.Message{Type: protocol.TypeOffer, Tab: "a1", ID: "o1", Path: "/tmp/plan.md"}, modeOffer},
		} {
			t.Run(place+"/"+name, func(t *testing.T) {
				h := waitWindow(t)
				typingPlaces[place](h)
				h.srv.take()
				typeText(h, "al")
				h.server(c.msg)
				typeText(h, "pha")
				if got := typedIn(h.m) + typedTo(h.srv.take(), "nt"); got != "alpha" || h.m.mode != modeTab {
					t.Fatalf("typed %q in mode %v, want alpha", got, h.m.mode)
				}
				h.press("esc")
				if h.m.mode != c.in {
					t.Fatalf("mode %v once the name is done, want %v", h.m.mode, c.in)
				}
			})
		}
	}
}

// A name left half typed under a float isn't being typed: what a plugin
// opens takes the float's place, as it does with no name there.
func TestPluginFloatOverANameUnderAFloat(t *testing.T) {
	h := waitWindow(t)
	typingPlaces["a project's new name"](h)
	h.m.OpenHarness("")
	h.server(pluginOpens["panel"].open)
	wantFloat(t, h, "over the harness", pluginOpens["panel"].float)
}

// The question whether to archive a project has the keys, so a plugin's
// float doesn't take its answer.
func TestPluginFloatWaitsForTheArchiveQuestion(t *testing.T) {
	h := waitWindow(t)
	h.m.Focus(BlockProjects)
	h.press("a")
	if e := h.m.shell.projects.edit; e == nil || e.kind != editArchive {
		t.Fatalf("a asked %+v, want the archive question", e)
	}
	h.server(pluginOpens["panel"].open)
	h.srv.take()
	h.press("y")
	if a := h.srv.last(t, protocol.TypeArchiveProject); a.Project != "pa" {
		t.Fatalf("archived %q, want pa", a.Project)
	}
	wantFloat(t, h, "once it's answered", pluginOpens["panel"].float)
}

// Enter on a new project's name takes the window to it once it's made, and
// what a plugin opened meanwhile doesn't open over the tab A is leaving.
func TestPluginFloatWaitsForTheProjectBeingMade(t *testing.T) {
	h := waitWindow(t)
	typingPlaces["a new project's name"](h)
	typeText(h, "delta")
	h.server(pluginOpens["panel"].open)
	h.press("enter")
	h.update(nil)
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s opened before the project came", f.Name())
	}
	h.m.now = func() time.Time { return time.Now().Add(time.Minute) }
	h.update(nil)
	wantFloat(t, h, "given up on", pluginOpens["panel"].float)
}

// floatsTypedIn are the floats with a program A may be typing in, and the
// tab each has.
var floatsTypedIn = map[string]struct {
	open func(h *harness)
	tab  string
}{
	"the harness": {func(h *harness) {
		h.press("ctrl+space")
		answerHarness(h, h.srv.last(h.t, protocol.TypeHarness), "h")
	}, "h"},
	"the floating space": {func(h *harness) {
		bring(h, overlayOf("ov", "a1"), tallyPanelTab, protocol.TabInfo{ID: "fs", Name: "zsh", Kind: "shell", FloatOf: "h"})
		h.press(`ctrl+\`)
	}, "fs"},
}

// clock has the window take the time from a clock that only step moves.
func (h *harness) clock() (step func(time.Duration)) {
	at := time.Now()
	h.m.now = func() time.Time { return at }
	return func(d time.Duration) { at = at.Add(d) }
}

// A plugin's float doesn't take the place of one A is typing in until
// they've stopped for typingFor, and then something wakes the window.
func TestPluginFloatWaitsWhileATypesInAFloat(t *testing.T) {
	for in, f := range floatsTypedIn {
		for kind, p := range pluginOpens {
			t.Run(in+"/"+kind, func(t *testing.T) {
				h := waitWindow(t)
				step := h.clock()
				f.open(h)
				up := h.m.OpenFloatNow().Name()
				h.srv.take()
				typeText(h, "al")
				step(typingFor - time.Second)
				h.server(p.open)
				typeText(h, "pha")
				if to := typedFor(h.srv.take()); len(to) != 1 || to[f.tab] != "alpha" {
					t.Fatalf("what was typed went to %v, want alpha to %s", to, f.tab)
				}
				if !h.m.typingTicking {
					t.Fatal("nothing will wake the window")
				}
				step(typingFor - time.Second)
				h.update(typingOverMsg{})
				wantFloat(t, h, "a moment after the last key", up)
				if !h.m.typingTicking {
					t.Fatal("nothing will wake the window again")
				}
				step(2 * time.Second)
				h.update(typingOverMsg{})
				wantFloat(t, h, "once A has stopped", p.float)
			})
		}
	}
}

// With A not typing in the float that's up, or having run a command from it,
// a plugin's takes its place at once.
func TestPluginFloatTakesAFloatsPlace(t *testing.T) {
	for name, then := range map[string]func(h *harness, step func(time.Duration)){
		"not typing":    func(h *harness, step func(time.Duration)) { typeText(h, "al"); step(typingFor) },
		"run a command": func(h *harness, step func(time.Duration)) { typeText(h, "al"); h.m.runPlugin("decisions.go") },
	} {
		for kind, p := range pluginOpens {
			h := waitWindow(t)
			info := panelsInfo()
			info.Commands = append(info.Commands, protocol.PluginCommand{ID: "decisions.go", Title: "Go", Plugin: "decisions"})
			h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
			step := h.clock()
			floatsTypedIn["the harness"].open(h)
			then(h, step)
			h.server(p.open)
			wantFloat(t, h, name+", "+kind, p.float)
		}
	}
}

// A key in a plugin's own float may be what has it open another.
func TestAPluginsFloatOpensAnotherOfItsOwn(t *testing.T) {
	h := waitWindow(t)
	info := panelsInfo()
	info.Panels = append(info.Panels, protocol.PluginPanel{ID: "other", Title: "Other", Plugin: "tally"})
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	h.server(pluginOpens["panel"].open)
	h.press("p")
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "other", Open: true, Focus: true, Tab: "po"})
	wantFloat(t, h, "after p in the plugin's own", "space:tally/other")
	h.srv.take()
	typeText(h, "j")
	if to := typedFor(h.srv.take()); len(to) != 1 || h.m.notice != "" {
		t.Fatalf("j went to %v, and it says %q: want it in the one that opened", to, h.m.notice)
	}
}

// One that comes while a closed tab A asked for is still opening waits for
// it, as for a new tab.
func TestPluginFloatWaitsForTheTabAskedFor(t *testing.T) {
	for _, ask := range []string{"ctrl+t", "ctrl+shift+t"} {
		for kind, p := range pluginOpens {
			h := waitWindow(t)
			h.srv.silent = true
			h.press(ask)
			h.server(p.open)
			if f := h.m.OpenFloatNow(); f != nil {
				t.Errorf("%s, %s: %s opened before the tab came", ask, kind, f.Name())
			}
		}
	}
}

// inSession are the three ways a plugin's float opens by itself over a1, and
// the float each opens.
var inSession = map[string]struct {
	open  protocol.Message
	float string
}{
	"space":      {pluginOpens["space"].open, pluginOpens["space"].float},
	"panel":      {pluginOpens["panel"].open, pluginOpens["panel"].float},
	"space-open": {protocol.Message{Type: protocol.TypeOpenSpace, Tab: "a1", Space: "decisions.overlay"}, pluginOpens["space"].float},
}

// A types in the session with no float up: a plugin's waits until they've
// stopped for typingFor. Enter and then more is typing again.
func TestPluginFloatWaitsWhileATypesInASession(t *testing.T) {
	for kind, p := range inSession {
		for _, first := range []string{"al", "yes\ral"} {
			t.Run(kind, func(t *testing.T) {
				h := waitWindow(t)
				step := h.clock()
				for _, r := range first {
					if r == '\r' {
						h.press("enter")
						continue
					}
					typeText(h, string(r))
				}
				h.srv.take()
				step(typingFor - time.Second)
				h.server(p.open)
				typeText(h, "pha")
				if to := typedFor(h.srv.take()); len(to) != 1 || to["a1"] != "pha" {
					t.Fatalf("what was typed went to %v, want pha to a1", to)
				}
				if !h.m.typingTicking {
					t.Fatal("nothing will wake the window")
				}
				step(typingFor - time.Second)
				h.update(typingOverMsg{})
				if f := h.m.OpenFloatNow(); f != nil {
					t.Fatalf("%s opened a moment after the last key", f.Name())
				}
				step(2 * time.Second)
				h.update(typingOverMsg{})
				wantFloat(t, h, "once A has stopped", p.float)
			})
		}
	}
}

// What A asked for opens at once, however lately they typed in the session:
// by a program they started there with enter, a plugin's key, its command in
// the palette, or a click.
func TestPluginFloatAAskedForOpensOverASession(t *testing.T) {
	for how, ask := range map[string]func(h *harness){
		"enter":     func(h *harness) { h.press("enter") },
		"a command": func(h *harness) { h.m.runPlugin("decisions.go") },
		"the palette": func(h *harness) {
			h.press("ctrl+alt+p")
			typeText(h, "zebra")
			h.press("enter")
		},
		"a click": func(h *harness) { x, y := h.m.tabOrigin(); h.clicked(x+2, y+2) },
	} {
		for kind, p := range inSession {
			h := waitWindow(t)
			info := panelsInfo()
			info.Commands = append(info.Commands, protocol.PluginCommand{ID: "decisions.go", Title: "Zebra crossing", Plugin: "decisions"})
			h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
			typeText(h, "al")
			ask(h)
			h.server(p.open)
			wantFloat(t, h, how+", "+kind, p.float)
		}
	}
	// And its own key, which opens it here.
	h := waitWindow(t)
	typeText(h, "al")
	h.press("ctrl+shift+u")
	wantFloat(t, h, "its key", pluginOpens["panel"].float)
}

// One waits and A leaves the session, or it ends: a panel opens, as it
// belongs to none, and a space opens only over its own.
func TestPluginFloatWaitsAndTheSessionIsLeft(t *testing.T) {
	for how, leave := range map[string]func(h *harness){
		"left": func(h *harness) { h.m.focusAsInput("a2"); h.update(nil) },
		"ended": func(h *harness) {
			tabs := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "a1" })
			h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pa", Tabs: append(tabs, tallyPanelTab)})
		},
	} {
		for kind, p := range inSession {
			h := waitWindow(t)
			typeText(h, "al")
			h.server(p.open)
			leave(h)
			f := h.m.OpenFloatNow()
			if kind == "panel" {
				wantFloat(t, h, how, p.float)
			} else if f != nil {
				t.Errorf("%s, %s: %s opened over %s", how, kind, f.Name(), h.m.focused)
			}
			h.srv.take()
			typeText(h, "pha")
			if to := typedFor(h.srv.take()); how == "ended" && len(to) != 0 {
				t.Errorf("%s, %s: the rest went to %v", how, kind, to)
			}
		}
	}
}
