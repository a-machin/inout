package app

// These tests are about a tab A asks for: what they type once they've asked
// goes to it, or nowhere if it never comes, and never to the row or session
// they asked from.

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// typedFor is what A typed or pasted, in order, by the tab it went to.
func typedFor(msgs []protocol.Message) map[string]string {
	to := map[string]string{}
	for _, m := range msgs {
		switch {
		case m.Type == protocol.TypeKey:
			to[m.Tab] += m.Key.Text
		case m.Type == protocol.TypePaste:
			to[m.Tab] += m.Text
		}
	}
	return to
}

// finished is listTabs with every session in pb finished, so closing one
// asks nothing.
func finished() []protocol.TabInfo {
	tabs := slices.Clone(listTabs)
	for i := range tabs {
		tabs[i].Running = false
	}
	return tabs
}

var blockNames = map[BlockID]string{BlockProjects: "column 1", BlockList: "column 2", BlockTerminal: "the terminal"}

// asksForATab are the ways A asks for a tab, the message each sends, and the
// server's answer, which opens "new".
var asksForATab = map[string]struct {
	ask    func(h *harness)
	sends  string
	answer func(h *harness)
	in     string // the tab what's typed is for
}{
	"ctrl+t": {func(h *harness) { h.press("ctrl+t") }, protocol.TypeNew, newTabCame, "new"},
	"the palette": {func(h *harness) {
		h.press("ctrl+alt+p")
		typeText(h, "new tab")
		h.press("enter")
	}, protocol.TypeNew, newTabCame, "new"},
	"ctrl+shift+t": {func(h *harness) { h.press("ctrl+shift+t") }, protocol.TypeReopen, reopenedCame, "new"},
	"the tab history": {func(h *harness) {
		h.m.openTabHistory()
		h.server(protocol.Message{Type: protocol.TypeClosedTabs, Closed: []protocol.ClosedTab{{ID: "new", Name: "zsh"}}})
		h.press("enter")
	}, protocol.TypeReopen, reopenedCame, "new"},
}

func newTabCame(h *harness) {
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: h.m.project,
		Tabs: append(finished(), protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: h.m.project})})
}

func reopenedCame(h *harness) {
	newTabCame(h)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "new", Focused: "new"})
}

// columnWindow is a window on b1 with the keys in block b, the highlight in
// column 2 on b2, which has finished.
func columnWindow(t *testing.T, b BlockID) *harness {
	t.Helper()
	h := listWindow(t, "b1")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: finished(), Projects: listProjects, Project: "pb"})
	h.m.Focus(b)
	h.srv.take()
	return h
}

func TestANewTabTakesTheKeys(t *testing.T) {
	for name, way := range asksForATab {
		for _, b := range []BlockID{BlockProjects, BlockList, BlockTerminal} {
			t.Run(name+" from "+blockNames[b], func(t *testing.T) {
				h := columnWindow(t, b)
				way.ask(h)
				h.srv.last(t, way.sends)
				h.press("x")
				h.update(tea.PasteMsg{Content: "PASTE"})
				h.srv.none(t, protocol.TypeClose)
				if to := typedFor(h.srv.take()); len(to) != 0 {
					t.Fatalf("before the tab came, %v was sent", to)
				}
				way.answer(h)
				typeText(h, "exit")
				sent := h.srv.take()
				if to := typedFor(sent); len(to) != 1 || to[way.in] != "xPASTEexit" {
					t.Errorf("what was typed went to %v, want xPASTEexit to %s", to, way.in)
				}
				if slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeClose }) {
					t.Error("a session was closed")
				}
				wantFocus(t, h, BlockTerminal, "once it's there")
			})
		}
	}
}

// With the tab refused, or never coming, what was typed for it goes nowhere,
// and the keys work again.
func TestANewTabThatNeverComes(t *testing.T) {
	for name, c := range map[string]struct {
		way  string
		ends func(h *harness)
	}{
		"refused": {"ctrl+t", func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(h.t, protocol.TypeNew).ID, Text: "no"})
		}},
		"can't be reopened": {"ctrl+shift+t", func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(h.t, protocol.TypeReopen).ID, Text: "no"})
		}},
		"nothing to reopen": {"ctrl+shift+t", func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeToast, Name: "InOut", Text: "No closed tabs"})
		}},
		"no answer": {"ctrl+shift+t", func(h *harness) {
			h.m.now = func() time.Time { return time.Now().Add(awaitFor + time.Second) }
			h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
		}},
		"the server goes": {"ctrl+t", func(h *harness) {
			h.update(serverGoneMsg{h.m.gen})
			h.update(reconnectedMsg{h.srv})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			h := columnWindow(t, BlockTerminal)
			asksForATab[c.way].ask(h)
			typeText(h, "lost")
			c.ends(h)
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: finished(), Projects: listProjects, Project: "pb"})
			typeText(h, "kept")
			if to := typedFor(h.srv.take()); len(to) != 1 || to["b1"] != "kept" {
				t.Errorf("what was typed went to %v, want only kept, to b1", to)
			}
		})
	}
}

// Of two asked for, what's typed is for the last.
func TestTwoNewTabs(t *testing.T) {
	h := columnWindow(t, BlockList)
	h.press("ctrl+t", "ctrl+t")
	typeText(h, "ls")
	newTabCame(h)
	typeText(h, " -l")
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb",
		Tabs: append(finished(), protocol.TabInfo{ID: "new", Kind: "shell", ProjectID: "pb"}, protocol.TabInfo{ID: "new2", Kind: "shell", ProjectID: "pb"})})
	if to := typedFor(h.srv.take()); len(to) != 1 || to["new2"] != "ls -l" {
		t.Errorf("what was typed went to %v, want ls -l to new2", to)
	}
}

// In a project with nothing open the new tab has the keys too.
func TestANewTabInAnEmptyProjectTakesTheKeys(t *testing.T) {
	h := columnWindow(t, BlockList)
	h.m.SelectProject("pc")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: finished(), Projects: listProjects, Project: "pc"})
	h.press("ctrl+t")
	typeText(h, "ls")
	h.press("enter")
	if h.m.shell.float != nil {
		t.Fatal("enter opened a float")
	}
	h.srv.take()
	newTabCame(h)
	if to := typedFor(h.srv.take()); to["new"] != "ls" {
		t.Errorf("what was typed went to %v, want new", to)
	}
}

// A who goes to a column while a tab is coming has the keys there.
func TestAColumnGoneToWhileATabIsComingHasTheKeys(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+t")
	h.m.Focus(BlockProjects)
	h.press("/")
	typeText(h, "gam")
	if f := h.m.searching(); f == nil || f.q.Value() != "gam" {
		t.Fatal("search didn't get what was typed in it")
	}
}

// What acts on the session open does nothing once A has asked for another.
func TestNoTabKeyWhileATabIsComing(t *testing.T) {
	for _, k := range []string{"x", "r", "L", "m"} {
		h := columnWindow(t, BlockTerminal)
		h.press("ctrl+t", "ctrl+b", k)
		h.srv.none(t, protocol.TypeClose)
		if h.m.mode != modeTab || h.m.shell.float != nil {
			t.Errorf("prefix %s asked about the session left", k)
		}
	}
}

// What's typed once a new project is asked for goes to its harness, not to
// column 1.
func TestANewProjectsHarnessGetsWhatsTypedForIt(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockProjects)
	h.press("n")
	h.typed("Billing")
	h.press("enter")
	ask := h.srv.last(t, protocol.TypeNewProject)
	h.typed("xa")
	if h.m.shell.projects.edit != nil || h.m.mode != modeTab {
		t.Fatal("what was typed reached column 1")
	}
	projects := append(s01Projects(), protocol.ProjectInfo{ID: "bx", Name: ask.Name, Main: "bm"})
	tabs := append(s01Tabs(), protocol.TabInfo{ID: "bm", Name: "main", Key: "main", Kind: "claude", ProjectID: "bx"})
	h.tabs(projects, tabs, "5j1")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "bm", Focused: "bm"})
	h.tabs(projects, tabs, "bm")
	h.typed("hi")
	harness := h.srv.last(t, protocol.TypeHarness)
	if to := typedFor(h.srv.take()); len(to) != 0 {
		t.Fatalf("before its harness was up, %v was sent", to)
	}
	answerHarness(h, harness, "bm")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["bm"] != "xahi" {
		t.Errorf("what was typed went to %v, want xahi to its harness", to)
	}

	// One that can't be made leaves the keys in column 1.
	h = s01Window(t, "5j1")
	h.m.Focus(BlockProjects)
	h.press("n")
	h.typed("Billing")
	h.press("enter")
	h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(t, protocol.TypeNewProject).ID, Text: "no"})
	h.press("n")
	if h.m.shell.projects.edit == nil {
		t.Error("n in column 1 did nothing after the project was refused")
	}
}

// The forum A goes to from the terminal gets what's typed for it.
func TestAForumGetsWhatsTypedForIt(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+b", "f")
	typeText(h, "jj")
	if to := typedFor(h.srv.take()); len(to) != 0 {
		t.Fatalf("before the forum came, %v was sent", to)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb",
		Tabs: append(finished(), protocol.TabInfo{ID: "fb", Kind: "forum", ProjectID: "pb"})})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "fb", Focused: "fb"})
	if to := typedFor(h.srv.take()); to["fb"] != "jj" || strings.Contains(to["b1"], "j") {
		t.Errorf("what was typed went to %v, want jj to fb", to)
	}
}

// A who goes to another session while a tab is coming has the keys there.
func TestASessionGoneToWhileATabIsComingHasTheKeys(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+t", "ctrl+shift+n")
	typeText(h, "ls")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["b2"] != "ls" {
		t.Errorf("what was typed went to %v, want b2", to)
	}
}
