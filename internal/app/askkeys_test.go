package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// asksForAnAsk is the ways to pick an Ask or ask a question.
var asksForAnAsk = map[string]func(*harness){
	"the Asks list": func(h *harness) { h.press("ctrl+b", "A", "j", "enter") },
	"the Overview":  func(h *harness) { h.press("ctrl+b", "w", "tab", "down", "enter") },
	"the question box": func(h *harness) {
		h.server(protocol.Message{Type: protocol.TypeInput, ID: "in1", Tab: "b1", Title: "Ask a quick question", Name: askCommand, Plugin: "notes"})
		typeText(h, "why is it red?")
		h.press("enter")
	},
	"the palette": func(h *harness) {
		h.press("ctrl+alt+p")
		typeText(h, "why is it red?")
		h.press(typedKey)
	},
}

// asksOn gives h the Asks list, with someAsks, and panels.
func asksOn(h *harness, panels ...protocol.PluginPanel) {
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: askCommand, Title: "Ask a quick question", Typed: "✳ Ask Claude", Plugin: "notes", PluginName: "Notes", Builtin: true}, {ID: asksList, Title: "Your quick questions", List: asksList, Plugin: "notes", PluginName: "Notes", Builtin: true}},
		Keys:     []protocol.PluginKey{{Key: "prefix A", Command: asksList}},
		Panels:   panels,
		Lists:    []protocol.PluginList{{ID: asksList, Title: "Quick questions"}}}})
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
				var ask string
				for _, m := range h.srv.take() {
					switch m.Type {
					case protocol.TypeListChosen:
						if ask = m.ID; m.Row != "earlier/k9" || m.ListKey != "enter" {
							t.Fatalf("chose %+v", m)
						}
					case protocol.TypeInputAnswer:
						if ask = m.Ask; m.ID != "in1" || m.Text != "why is it red?" {
							t.Fatalf("answered %+v", m)
						}
					case protocol.TypeCommand:
						if ask = m.ID; m.Name != askCommand || m.Text != "why is it red?" {
							t.Fatalf("ran %+v", m)
						}
					}
				}
				if ask == "" {
					t.Fatal("nothing was asked")
				}
				typeText(h, "and")
				// A word from InOut about something else doesn't end the wait.
				h.server(protocol.Message{Type: protocol.TypeToast, Name: "InOut", Text: "an update is ready"})
				newTabCame(h)
				typeText(h, " then?")
				if to := typedFor(h.srv.take()); len(to) != 0 {
					t.Fatalf("before the Ask came, %v was sent", to)
				}
				h.server(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: "new"})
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
	for name, pick := range asksForAnAsk {
		h := asksWindow(t, BlockTerminal)
		h.srv.old = true
		pick(h)
		for _, m := range h.srv.take() {
			if strings.HasPrefix(m.ID, askPrefix) || m.Ask != "" {
				t.Errorf("%s: sent %+v", name, m)
			}
		}
		typeText(h, "x")
		if to := typedFor(h.srv.take()); to["b1"] != "x" {
			t.Errorf("%s: typed for %v", name, to)
		}
	}
}

// Nothing coming of it is said in the window's own words.
func TestAnAskThatCantOpen(t *testing.T) {
	h := asksWindow(t, BlockTerminal)
	asksForAnAsk["the palette"](h)
	h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(t, protocol.TypeCommand).ID})
	if !strings.HasPrefix(h.m.notice, askLate) {
		t.Errorf("it says %q", h.m.notice)
	}
}

// From the decisions strip, which had the keys.
func TestAskedForFromTheStrip(t *testing.T) {
	for name, ask := range map[string][]string{"an Ask": {"ctrl+b", "A", "j", "enter"}, "a closed tab": {"ctrl+shift+t"}, "a shell": {"ctrl+t"}, "the palette": {"ctrl+alt+p", "h", "o", "w", typedKey}} {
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

// Another box, or a question cancelled, opens no tab, so nothing waits.
func TestABoxThatOpensNothing(t *testing.T) {
	for name, c := range map[string]struct {
		command string
		keys    []string
	}{"a note": {"notes.line", []string{"x", "enter"}}, "blank": {askCommand, []string{"enter"}}, "cancelled": {askCommand, []string{"x", "esc", "esc"}}} {
		h := asksWindow(t, BlockTerminal)
		h.server(protocol.Message{Type: protocol.TypeInput, ID: "in1", Tab: "b1", Title: "A line", Name: c.command, Plugin: "notes"})
		h.press(c.keys...)
		if m := h.srv.last(t, protocol.TypeInputAnswer); m.Ask != "" {
			t.Errorf("%s: %+v", name, m)
		}
		h.srv.take()
		typeText(h, "ls")
		if to := typedFor(h.srv.take()); to["b1"] != "ls" {
			t.Errorf("%s: typed for %v", name, to)
		}
	}
}
