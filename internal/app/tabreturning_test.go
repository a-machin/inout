package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// comingBack is tab as the server lists it before it has brought it back.
func comingBack(tab protocol.TabInfo) protocol.TabInfo {
	tab.Returning = true
	return tab
}

// relisted gives h listTabs with tabs in place of those with their ids, or
// after them.
func relisted(h *harness, tabs ...protocol.TabInfo) {
	list := slices.Clone(listTabs)
	for _, t := range tabs {
		if i := tabIndex(list, t.ID); i >= 0 {
			list[i] = t
		} else {
			list = append(list, t)
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: list, Projects: listProjects, Project: h.m.project})
}

// fromList is tab id of listTabs.
func fromList(id string) protocol.TabInfo { return listTabs[tabIndex(listTabs, id)] }

// A tab the server lists and hasn't brought back has no program to take a key.
// Its float says it's starting and holds what A types until it's there. Left
// before then that's dropped, but for the notes'.
func TestFloatHoldsForATabComingBack(t *testing.T) {
	for name, tab := range map[string]protocol.TabInfo{
		"notes": notesTabOf("nt", "pa"), "forum": fromList("fa"), "board": fixedTabOf("ba", "board", "pa"),
		"harness": fromList("am"), "s1": ownShell("s1", "pa", "zsh", 20),
	} {
		for how, away := range map[string][]string{"stays": nil, "closed": {`ctrl+\`}, "changed": {"ctrl+shift+n"}} {
			t.Run(name+" "+how, func(t *testing.T) {
				h := listWindow(t, "a1")
				step := h.clock()
				relisted(h, comingBack(tab))
				h.m.OpenScope(ProjectFloat, name)
				wantOnFixed(t, h, name, tab.ID)
				want := spaceStarting
				if name == "harness" {
					want = harnessStarting
				}
				if !strings.Contains(h.plain(), want) {
					t.Errorf("nothing says it's starting:\n%s", h.plain())
				}
				h.srv.take()
				typeText(h, "mil")
				step(awaitFor + time.Second)
				h.update(tabLateMsg{})
				h.update(tea.PasteMsg{Content: "k"})
				h.press(away...)
				relisted(h, comingBack(tab))
				if to := keysTo(h.srv.take()); len(to) != 0 {
					t.Fatalf("keys went to %q before it was back", to)
				}
				relisted(h, tab)
				relisted(h, tab)
				got, text := typedTo(h.srv.take(), tab.ID), ""
				if how == "stays" || name == "notes" {
					text = "mil<k>"
				}
				if got != text {
					t.Errorf("it got %q, want %q", got, text)
				}
				if how == "stays" {
					typeText(h, "!")
					if got := typedTo(h.srv.take(), tab.ID); got != "!" {
						t.Errorf("once back it got %q", got)
					}
				}
			})
		}
	}
}

// wantOnFixed checks that the project's float is on its tab called name, tab id.
func wantOnFixed(t *testing.T, h *harness, name, id string) {
	t.Helper()
	wantTab(t, h, name, name, id)
}

// A tab that's asked for and is still coming back when the server answers is
// waited for as well.
func TestAnsweredWithATabComingBack(t *testing.T) {
	h := listWindow(t, "a1")
	ask := askedFixed(t, h, "notes")
	typeText(h, "mi")
	relisted(h, comingBack(notesTabOf("nt", "pa")))
	answerFixed(h, ask, "nt")
	typeText(h, "lk")
	if to := keysTo(h.srv.take()); len(to) != 0 {
		t.Fatalf("keys went to %q before they were back", to)
	}
	relisted(h, notesTabOf("nt", "pa"))
	if got := typedTo(h.srv.take(), "nt"); got != "milk" {
		t.Errorf("the notes got %q", got)
	}
}

// Notes that don't come back after all are asked for, so A hears why, and
// what was typed is kept for when they do open. Any other tab's is dropped.
func TestNotesThatDontComeBackKeepWhatWasTyped(t *testing.T) {
	nt := notesTabOf("nt", "pa")
	for how, open := range map[string]func(h *harness){
		"in the float":     func(h *harness) { h.m.OpenScope(ProjectFloat, "notes"); typeText(h, "milk") },
		"closed since":     func(h *harness) { h.m.OpenScope(ProjectFloat, "notes"); typeText(h, "milk"); h.press("esc") },
		"in the main area": func(h *harness) { h.m.SelectTab("nt"); typeText(h, "milk") },
	} {
		t.Run(how, func(t *testing.T) {
			h := listWindow(t, "a1")
			relisted(h, comingBack(nt))
			open(h)
			h.srv.take()
			bring(h)
			asks := slices.DeleteFunc(h.srv.take(), func(m protocol.Message) bool { return m.Type != protocol.TypeNotes })
			if len(asks) != 1 || !asks[0].Stay || asks[0].Project != "pa" {
				t.Fatalf("asked for %+v, want Alpha's notes once", asks)
			}
			h.server(protocol.Message{Type: protocol.TypeError, ID: asks[0].ID, Text: "Their editor can't be reached"})
			wantNone(t, h, "refused")
			if want := "Their editor can't be reached. What you typed is kept for when they next open"; !strings.HasPrefix(h.m.notice, want) {
				t.Errorf("notice %q, want %q", h.m.notice, want)
			}
			bring(h)
			h.srv.none(t, protocol.TypeNotes)
			relisted(h, comingBack(nt))
			if to := keysTo(h.srv.take()); len(to) != 0 {
				t.Fatalf("keys went to %q before they were back", to)
			}
			relisted(h, nt)
			if got := typedTo(h.srv.take(), "nt"); got != "milk" {
				t.Errorf("the notes got %q", got)
			}
		})
	}

	// The harness's goes nowhere, to another harness either.
	h := listWindow(t, "a1")
	relisted(h, comingBack(fromList("am")))
	h.press(`ctrl+\`, "x")
	without(h, "am")
	other := fromList("am")
	other.ID = "am2"
	without(h, "am", other)
	if to := keysTo(h.srv.take()); len(to) != 0 {
		t.Errorf("what was typed for a harness that has gone went to %q", to)
	}
}

// Notes kept over the restart A was told to do may not come back this time
// either: they're asked for again, so the bottom bar says so.
func TestKeptNotesThatDontComeBackAgainSaySo(t *testing.T) {
	h := listWindow(t, "a1")
	ask := askedFixed(t, h, "notes")
	typeText(h, "milk")
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "Their editor can't be reached"})
	h.update(reconnectedMsg{h.srv})
	again := h.srv.last(t, protocol.TypeNotes)
	nt := comingBack(notesTabOf("nt", "pa"))
	relisted(h, nt)
	answerFixed(h, again, "nt")
	relisted(h, nt)
	h.m.notice = ""
	h.srv.take()
	bring(h)
	last := h.srv.last(t, protocol.TypeNotes)
	h.server(protocol.Message{Type: protocol.TypeError, ID: last.ID, Text: "Their editor can't be reached"})
	if want := "Their editor can't be reached. What you typed is kept"; !strings.HasPrefix(h.m.notice, want) {
		t.Errorf("notice %q, want %q", h.m.notice, want)
	}
}

// In the main area what's typed for a tab that's coming back is held for that
// one, wherever A goes meanwhile, and dropped, saying so, when it doesn't come.
func TestMainAreaHoldsForATabComingBack(t *testing.T) {
	for name, tab := range map[string]protocol.TabInfo{"a session": fromList("a2"), "the notes": notesTabOf("nt", "pa"), "the forum": fromList("fa")} {
		t.Run(name, func(t *testing.T) {
			h := listWindow(t, "a1")
			relisted(h, comingBack(tab))
			h.m.SelectTab(tab.ID)
			if !strings.Contains(h.plain(), spaceStarting) {
				t.Errorf("nothing says it's starting:\n%s", h.plain())
			}
			h.srv.take()
			typeText(h, "mil")
			h.update(tea.PasteMsg{Content: "k"})
			h.m.SelectTab("a1")
			typeText(h, "y")
			relisted(h, comingBack(tab))
			if to := keysTo(h.srv.take()); !slices.Equal(to, []string{"a1"}) {
				t.Fatalf("keys went to %q, want only a1's", to)
			}
			relisted(h, tab)
			if got := typedTo(h.srv.take(), tab.ID); got != "mil<k>" {
				t.Errorf("it got %q", got)
			}
		})
	}
	h := listWindow(t, "a1")
	relisted(h, comingBack(fromList("a2")))
	h.m.SelectTab("a2")
	typeText(h, "x")
	h.m.SelectTab("a1")
	without(h, "a2")
	bring(h)
	if to := keysTo(h.srv.take()); len(to) != 0 {
		t.Errorf("what was typed for a tab that has gone went to %q", to)
	}
	if !strings.Contains(h.m.notice, "didn't come back") {
		t.Errorf("notice %q", h.m.notice)
	}
}

// Until a new server has sent its list nobody knows what it has brought back.
func TestTypedBeforeTheNewServersList(t *testing.T) {
	nt := notesTabOf("nt", "pa")
	for how, open := range map[string]func(h *harness){
		"in the float":     func(h *harness) { h.m.OpenScope(ProjectFloat, "notes") },
		"in the main area": func(h *harness) { h.m.SelectTab("nt") },
	} {
		h := listWindow(t, "a1")
		relisted(h, nt)
		open(h)
		h.update(reconnectedMsg{h.srv})
		h.srv.take()
		typeText(h, "mi")
		relisted(h, comingBack(nt))
		typeText(h, "lk")
		if to := keysTo(h.srv.take()); len(to) != 0 {
			t.Fatalf("%s: keys went to %q before they were back", how, to)
		}
		relisted(h, nt)
		if got := typedTo(h.srv.take(), "nt"); got != "milk" {
			t.Errorf("%s: the notes got %q", how, got)
		}
	}
}

// What's typed for one tab in the main area and then in its float reaches it
// in that order.
func TestHeldInTheMainAreaThenTheFloatKeepsItsOrder(t *testing.T) {
	h := listWindow(t, "a1")
	relisted(h, comingBack(fromList("fa")))
	h.m.SelectTab("fa")
	typeText(h, "ab")
	h.m.OpenScope(ProjectFloat, "forum")
	typeText(h, "cd")
	h.srv.take()
	relisted(h, fromList("fa"))
	if got := typedTo(h.srv.take(), "fa"); got != "abcd" {
		t.Errorf("it got %q, want %q", got, "abcd")
	}
}
