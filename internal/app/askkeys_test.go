package app

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// asksForAnAsk is the ways to pick an Ask: each picks the earlier one.
var asksForAnAsk = map[string]func(*harness){
	"the Asks list": func(h *harness) { h.press("ctrl+b", "A", "j", "enter") },
	"the Overview":  func(h *harness) { h.press("ctrl+b", "w", "tab", "down", "enter") },
}

// asksOn gives h the Asks list, with someAsks, and panels.
func asksOn(h *harness, panels ...protocol.PluginPanel) {
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: asksList, Title: "Asks", List: asksList, Plugin: "notes", PluginName: "Notes", Builtin: true}},
		Keys:     []protocol.PluginKey{{Key: "prefix A", Command: asksList}},
		Panels:   panels,
		Lists:    []protocol.PluginList{{ID: asksList, Title: "Asks"}}}})
	h.server(protocol.Message{Type: protocol.TypeListRows, List: asksList, ListRows: someAsks})
}

// asksWindow is columnWindow with someAsks.
func asksWindow(t *testing.T, b BlockID) *harness {
	t.Helper()
	h := columnWindow(t, b)
	asksOn(h)
	h.srv.take()
	return h
}

func TestAnAskGetsWhatsTypedForIt(t *testing.T) {
	for name, pick := range asksForAnAsk {
		for _, b := range []BlockID{BlockList, BlockTerminal} {
			t.Run(name+" from "+blockNames[b], func(t *testing.T) {
				h := asksWindow(t, b)
				pick(h)
				ask := h.srv.last(t, protocol.TypeListChosen)
				if ask.Row != "earlier/k9" || ask.ListKey != "enter" || ask.ID == "" {
					t.Fatalf("chose %+v", ask)
				}
				typeText(h, "and")
				// A word from InOut about something else doesn't end the wait.
				h.server(protocol.Message{Type: protocol.TypeToast, Name: "InOut", Text: "an update is ready"})
				newTabCame(h)
				typeText(h, " then?")
				if to := typedFor(h.srv.take()); len(to) != 0 {
					t.Fatalf("before the Ask came, %v was sent", to)
				}
				h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "new"})
				named(h, "new")
				if to := typedFor(h.srv.take()); len(to) != 1 || to["new"] != "and then?" {
					t.Errorf("what was typed went to %v, want it all to new", to)
				}
			})
		}
	}
}

// An Ask that has gone from the list, or never opens, leaves the keys working.
func TestAnAskThatDoesntCome(t *testing.T) {
	h := asksWindow(t, BlockTerminal)
	h.press("ctrl+b", "A", "j", "enter")
	typeText(h, "lost")
	h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(t, protocol.TypeListChosen).ID, Text: "That's not in the list any more"})
	h.stillTyping()
	typeText(h, "kept")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["b1"] != "kept" {
		t.Errorf("what was typed went to %v, want only kept, to b1", to)
	}
}

// A server of another build doesn't say which tab it is, so nothing waits.
func TestAnAskOfAnOlderServer(t *testing.T) {
	h := asksWindow(t, BlockTerminal)
	h.srv.old = true
	h.press("ctrl+b", "A", "j", "enter")
	if ask := h.srv.last(t, protocol.TypeListChosen); ask.ID != "" {
		t.Errorf("chose %+v", ask)
	}
	typeText(h, "x")
	if to := typedFor(h.srv.take()); to["b1"] != "x" {
		t.Errorf("typed for %v", to)
	}
}

// From the decisions strip, which had the keys.
func TestAskedForFromTheStrip(t *testing.T) {
	for name, ask := range map[string][]string{"an Ask": {"ctrl+b", "A", "j", "enter"}, "a closed tab": {"ctrl+shift+t"}, "a shell": {"ctrl+t"}} {
		h := dockWindow(t)
		asksOn(h, protocol.PluginPanel{ID: "strip", Title: "Decisions", Plugin: "decisions", PluginName: "Decisions", Dock: "below"})
		h.press("ctrl+shift+j")
		if !h.m.dockKeys() {
			t.Fatal("not in the strip")
		}
		h.press(ask...)
		h.srv.take()
		typeText(h, "hello")
		if to := typedFor(h.srv.take()); len(to) != 0 {
			t.Errorf("%s: %v was sent", name, to)
		}
	}
}

// With nothing open in the project, the plugin still gets a tab to open from.
func TestAnAskFromAnEmptyProject(t *testing.T) {
	h := asksWindow(t, BlockTerminal)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: finished(), Project: "empty",
		Projects: append(slices.Clone(listProjects), protocol.ProjectInfo{ID: "empty", Name: "Empty"})})
	if h.m.listTab() != "" {
		t.Fatalf("on %q", h.m.listTab())
	}
	h.press("ctrl+b", "A", "j", "enter")
	if m := h.srv.last(t, protocol.TypeListChosen); m.Tab == "" {
		t.Errorf("chose %+v", m)
	}
}
