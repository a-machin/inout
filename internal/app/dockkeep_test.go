package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// keepWindow is dockWindow with a strip that always has a line to show, on
// a1's Claude.
func keepWindow(t *testing.T) *harness {
	t.Helper()
	h := dockWindow(t)
	stripKey(h)
	h.m.allTabs = slices.Clone(h.m.allTabs)
	for i := range h.m.allTabs {
		h.m.allTabs[i].Kind = "claude"
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Keep: true, Focused: "a1"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "dt", Rows: 1, Full: true, Lines: map[int]string{0: ownLine}})
	h.srv.take()
	return h
}

// ownLine is the strip's line for a1.
const ownLine = "\x1b]8;;inout://strip/a1\x1b\\N\x1b]8;;\x1b\\one pending"

// A strip that is always there keeps its row as the window goes to another
// session, so its chat isn't sized twice. It's blank, and has no keys, until
// the plugin answers for that session.
func TestAKeptDockStaysOnTheNextSession(t *testing.T) {
	h := keepWindow(t)
	h.press("ctrl+shift+j")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "dt", Rows: 6, Full: true,
		Lines: map[int]string{0: "\x1b]8;;inout://strip/a1\x1b\\P\x1b]8;;\x1b\\ush to main"}})
	h.m.dockLeave()
	_, chat := h.m.sessionArea()
	land(h, "a2")
	if got := h.m.dockRows(); got != 1 {
		t.Fatalf("%d rows on a2 before the plugin answers, want 1", got)
	}
	if _, now := h.m.sessionArea(); now != chat {
		t.Errorf("the chat went from %d rows to %d", chat, now)
	}
	if strings.Contains(h.plain(), "ush to main") {
		t.Error("a1's line is drawn on a2")
	}
	h.press("ctrl+shift+j")
	if h.m.dockKeys() {
		t.Error("it took the keys with nothing of a2's to give them")
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 4, Keep: true, Focused: "a2"})
	if h.m.dockRows() != 1 || h.m.dockCapacity() != 4 {
		t.Errorf("%d rows of %d on a2, want 1 of 4", h.m.dockRows(), h.m.dockCapacity())
	}
}

// Only a session with Claude in it is held a place: the plugin has no line for
// a shell.
func TestAKeptDockIsNotHeldForAShell(t *testing.T) {
	h := keepWindow(t)
	a2 := &h.m.allTabs[tabIndex(h.m.allTabs, "a2")]
	a2.Kind, a2.State = "shell", ""
	land(h, "a2")
	if got := h.m.dockRows(); got != 0 {
		t.Fatalf("%d rows on a shell", got)
	}
	a2.State = "working" // claude run in it
	if got := h.m.dockRows(); got != 1 {
		t.Errorf("%d rows on a shell with Claude in it, want 1", got)
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Keep: true, Focused: "a2"})
	if got := h.m.dockRows(); got != 0 {
		t.Errorf("%d rows once the plugin said none", got)
	}
}

// Its box stays while its program is started again, and when that is given up
// it says so, and stepping in tries once more.
func TestAKeptDockStaysWhileItsProgramRestarts(t *testing.T) {
	h := keepWindow(t)
	_, chat := h.m.sessionArea()
	gone := protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true}
	for i := range dockRestarts {
		h.server(gone)
		if _, now := h.m.sessionArea(); now != chat || h.m.dockRows() != 1 {
			t.Fatalf("exit %d: %d rows, chat %d, want 1 and %d", i+1, h.m.dockRows(), now, chat)
		}
		if strings.Contains(h.plain(), "stopped") {
			t.Fatalf("exit %d: it says it stopped", i+1)
		}
		tabs, _ := h.m.shown()
		for _, s := range tabs {
			if s.Tab == "" {
				t.Fatal("the server is told a tab with no name shows")
			}
		}
		h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
	}
	h.server(gone)
	if v := h.plain(); !strings.Contains(v, "Decisions stopped. ^⇧d starts it again.") {
		t.Fatalf("given up:\n%s", v)
	}
	h.srv.take()
	h.press("ctrl+shift+d")
	if open := h.srv.last(t, protocol.TypePanel); open.Name != "strip" || !open.Open {
		t.Errorf("sent %+v, want the strip open", open)
	}
	if strings.Contains(h.plain(), "stopped") {
		t.Error("it still says it stopped")
	}
}

// A strip whose plugin last said not to keep its box has none to say that it
// stopped, but its key starts it again all the same.
func TestTheKeyStartsAGivenUpDockWithNoBox(t *testing.T) {
	h := keepWindow(t)
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Focused: "a1"})
	gone := protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true}
	for range dockRestarts {
		h.server(gone)
		h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
	}
	h.srv.take()
	h.server(gone)
	for _, s := range h.srv.take() {
		if s.Type == protocol.TypePanel && s.Open {
			t.Fatal("it wasn't given up on")
		}
	}
	if got := h.m.dockRows(); got != 0 {
		t.Errorf("%d rows for a strip that keeps none", got)
	}
	h.press("ctrl+shift+d")
	if open := h.srv.last(t, protocol.TypePanel); open.Name != "strip" || !open.Open {
		t.Fatalf("sent %+v, want the strip open", open)
	}
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt2"})
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focus: true, Focused: "a1"})
	if !h.m.dockKeys() {
		t.Error("it came back without the keys")
	}
}

// A size sent before the plugin hid its strip can land after it. It brings no
// box back, and is what the strip has once it is shown again.
func TestALateSizeLeavesAHiddenDockHidden(t *testing.T) {
	h := keepWindow(t)
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip"})
	_, chat := h.m.sessionArea()
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 4, Keep: true, Focused: "a1"})
	if _, now := h.m.sessionArea(); h.m.dockRows() != 0 || now != chat {
		t.Fatalf("hidden, it has %d rows and the chat went from %d to %d", h.m.dockRows(), chat, now)
	}
	land(h, "a2")
	if got := h.m.dockRows(); got != 0 {
		t.Errorf("hidden, it has %d rows on the next session", got)
	}
	land(h, "a1")
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true})
	if h.m.dockRows() != 1 || h.m.dockCapacity() != 4 {
		t.Errorf("shown again, %d rows of %d, want 1 of 4", h.m.dockRows(), h.m.dockCapacity())
	}
}

// A strip its plugin hid stays hidden though its program ends by itself, or a
// start asked for earlier is answered, at the same moment. Only the plugin
// showing it, or the person, brings it back.
func TestAHiddenDockStaysHidden(t *testing.T) {
	size := protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 4, Keep: true, Focused: "a1"}
	for name, late := range map[string]protocol.Message{
		"its program ends":     {Type: protocol.TypePanel, Name: "strip", Exited: true},
		"a start is answered":  {Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt2", Started: true},
		"it couldn't be begun": {Type: protocol.TypePanel, Name: "strip"},
	} {
		h := keepWindow(t)
		h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip"})
		h.server(size)
		h.srv.take()
		h.server(late)
		h.server(size)
		if got := h.m.dockRows(); got != 0 {
			t.Errorf("%s: %d rows once hidden", name, got)
		}
		for _, s := range h.srv.take() {
			if s.Type == protocol.TypePanel && s.Open {
				t.Errorf("%s: the window asked for it again", name)
			}
		}
		// The plugin's own word may name the tab that is on its way out.
		h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
		if open := h.srv.last(t, protocol.TypePanel); !open.Open || h.m.dockRows() != 1 {
			t.Errorf("%s: shown again it sent %+v and has %d rows", name, open, h.m.dockRows())
		}
	}
}

// Every key that steps into a strip starts one that was given up on, though
// it has no box to say that it stopped, and whether or not its plugin has a
// command for it.
func TestEveryKeyInStartsAGivenUpDock(t *testing.T) {
	for name, press := range map[string]func(*harness){
		"ctrl+shift+j":               func(h *harness) { h.press("ctrl+shift+j") },
		"prefix i":                   func(h *harness) { h.press("ctrl+b", "i") },
		"prefix i from a column":     func(h *harness) { h.m.Focus(BlockList); h.press("ctrl+b", "i") },
		"prefix i without a command": func(h *harness) { h.m.plugins.Commands = nil; h.press("ctrl+b", "i") },
	} {
		h := keepWindow(t)
		h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Focused: "a1"})
		for range dockRestarts + 1 {
			h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true})
		}
		h.srv.take()
		press(h)
		var opened bool
		for _, s := range h.srv.take() {
			opened = opened || s.Type == protocol.TypePanel && s.Name == "strip" && s.Open
		}
		if !opened {
			t.Errorf("%s: it wasn't started", name)
		}
		if strings.Contains(h.plain(), "No decisions for this session") {
			t.Errorf("%s: says there are none", name)
		}
	}
}

// With no tab open there is no session to step into the strip of, so the key
// doesn't go to the plugin's global tab instead.
func TestAGivenUpDockHasNoWayInWithNoTabs(t *testing.T) {
	h := keepWindow(t)
	for range dockRestarts + 1 {
		h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true})
	}
	h.m.plugins.Spaces = []protocol.PluginSpace{{ID: "decisions/all", Plugin: "decisions", Scope: "global"}}
	h.m.focused = ""
	if h.m.dockOpens() {
		t.Error("it can be stepped into with no session")
	}
}

func TestAKeptDockStaysWhileTheServerRestarts(t *testing.T) {
	h := keepWindow(t)
	h.update(serverGoneMsg{h.m.gen})
	srv := newFake()
	h.update(reconnectedMsg{srv})
	h.srv = srv
	if got := h.m.dockRows(); got != 1 {
		t.Fatalf("%d rows while the server is new, want 1", got)
	}
	stripPanels := &protocol.PluginsInfo{Panels: []protocol.PluginPanel{{ID: "strip", Title: "Decisions strip", Plugin: "decisions", PluginName: "Decisions", Dock: "below"}}}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: stripPanels})
	if open := srv.last(t, protocol.TypePanel); open.Name != "strip" || !open.Open || h.m.dockRows() != 1 {
		t.Errorf("sent %+v with %d rows, want the strip open and 1", open, h.m.dockRows())
	}
	// Turned off or taken out, it goes.
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{}})
	if got := h.m.dockRows(); got != 0 {
		t.Errorf("%d rows with no plugin", got)
	}
}

// Its one line names the key itself, so the border doesn't.
func TestAKeptDocksBorderLeavesTheKeyToItsLine(t *testing.T) {
	h := keepWindow(t)
	top := func() string {
		box := dockBox(h)
		return ansi.Cut(strings.Split(h.plain(), "\n")[box.Y], box.X, box.X+box.W)
	}
	if got := top(); strings.Contains(got, "to answer") {
		t.Errorf("the border says %q", got)
	}
	h.press("ctrl+shift+j")
	if got := top(); !strings.Contains(got, "^⇧d or esc back to Claude") {
		t.Errorf("in it the border says %q", got)
	}
}

func TestAKeptDockGivesWayInAShortWindow(t *testing.T) {
	h := keepWindow(t)
	h.resize(120, 9)
	if got := h.m.dockRows(); got != 0 {
		t.Errorf("%d rows in a window 9 tall", got)
	}
}

// A program is told it has the keys only once it has asked to be, which it does
// as it first draws, so stepping in waits for that.
func TestAKeptDockTakesTheKeysOnceItHasDrawn(t *testing.T) {
	h := keepWindow(t)
	blank := protocol.Message{Type: protocol.TypeScreen, Tab: "dt", Rows: 1, Full: true, Lines: map[int]string{0: ""}}
	h.server(blank)
	h.press("ctrl+shift+d")
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focus: true, Keep: true, Focused: "a1"})
	h.server(blank)
	if h.m.dockKeys() {
		t.Fatal("it has the keys before it drew anything")
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "dt", Rows: 1, Full: true, Lines: map[int]string{0: ownLine}})
	if !h.m.dockKeys() {
		t.Error("it never got them")
	}
}

// A click on the line, and the prefix key, do what the strip's own key does
// while its program can't take the keys yet: they start it, and it gets them.
func TestAKeptDockRemembersAClick(t *testing.T) {
	frame := func(line string) protocol.Message {
		return protocol.Message{Type: protocol.TypeScreen, Tab: "dt", Rows: 1, Full: true, Lines: map[int]string{0: line}}
	}
	for name, step := range map[string]func(*harness){
		"click": func(h *harness) {
			box := dockBox(h)
			h.update(tea.MouseClickMsg{X: box.X + 5, Y: box.Y + 1, Button: tea.MouseLeft})
		},
		"prefix i": func(h *harness) { h.press("ctrl+b"); h.press("i") },
	} {
		h := keepWindow(t)
		h.server(frame("Waiting for Decisions…"))
		step(h)
		if h.m.dockKeys() {
			t.Fatalf("%s: it has the keys while it waits for its plugin", name)
		}
		if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.session" {
			t.Fatalf("%s sent %+v", name, c)
		}
		if strings.Contains(h.plain(), "No decisions for this session") {
			t.Errorf("%s: says there are none", name)
		}
		h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focus: true, Keep: true, Focused: "a1"})
		h.server(frame(ownLine))
		if !h.m.dockKeys() {
			t.Errorf("%s: it never got the keys", name)
		}
	}
}
