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
	"the list of agents": {func(h *harness) {
		h.press("ctrl+b", "C")
		h.server(protocol.Message{Type: protocol.TypeAgents, ID: h.m.agents.ask, Agents: someAgents})
		h.press("j", "enter")
	}, protocol.TypeNew, newTabCame, "new"},
	"the list of agents, from the palette": {func(h *harness) {
		h.press("ctrl+alt+p")
		typeText(h, "agent")
		h.press("enter", "j", "enter")
		h.server(protocol.Message{Type: protocol.TypeAgents, ID: h.m.agents.ask, Agents: someAgents})
	}, protocol.TypeNew, newTabCame, "new"},
	"the settings page": {func(h *harness) {
		h.m.settingsFile = "/tmp/settings.json"
		h.m.openSettings()
		h.m.settingsEditFile()
	}, protocol.TypeNew, func(h *harness) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: h.m.project,
			Tabs: append(finished(), protocol.TabInfo{ID: "new", Name: "nvim", Kind: "command", ProjectID: h.m.project})})
	}, "new"},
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

// A float that's open closes as A asks, rather than have what they type
// until the tab comes.
func TestANewTabTakesTheKeysFromAFloat(t *testing.T) {
	for name, way := range asksForATab {
		for over, open := range map[string]func(h *harness){
			"a harness": func(h *harness) { h.m.OpenScope(GlobalFloat, "harness") },
			"a shell in a float": func(h *harness) {
				h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb",
					Tabs: append(finished(), protocol.TabInfo{ID: "fs", Name: "zsh", Kind: "shell", FloatShell: true})})
				h.shells()
			},
		} {
			if name == "ctrl+t" || name == "the palette" {
				continue // a shell in the float
			}
			t.Run(name+" over "+over, func(t *testing.T) {
				h := columnWindow(t, BlockTerminal)
				open(h)
				if h.m.OpenFloatNow() == nil {
					t.Fatal("the float didn't open")
				}
				h.srv.take()
				way.ask(h)
				if f := h.m.OpenFloatNow(); f != nil {
					t.Fatalf("%s is still up", f.Name())
				}
				h.srv.last(t, way.sends)
				h.press("x")
				if to := typedFor(h.srv.take()); len(to) != 0 {
					t.Fatalf("before the tab came, %v was sent", to)
				}
				way.answer(h)
				typeText(h, "ls")
				if to := typedFor(h.srv.take()); len(to) != 1 || to[way.in] != "xls" {
					t.Errorf("what was typed went to %v, want xls to %s", to, way.in)
				}
			})
		}
	}
}

// With the tab refused, or never coming, what was typed for it goes nowhere,
// nor does what A types straight after. The keys work again once they've
// paused.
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
			h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(h.t, protocol.TypeReopen).ID, Text: "No closed tabs"})
		}},
		"nothing to reopen, on an older server": {"ctrl+shift+t", func(h *harness) {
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
			h.stillTyping()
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

// agentsTab is a list with another tab, agent, that someone else has opened
// since the one before: one that could be A's by its record.
func agentsTab(h *harness, more ...protocol.TabInfo) protocol.Message {
	tabs := append(finished(), protocol.TabInfo{ID: "agent", Name: "zsh", Kind: "shell", ProjectID: "pb"})
	return protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb", Tabs: append(tabs, more...)}
}

// A tab someone else opens while A waits for theirs takes neither the window
// nor what was typed.
func TestANewTabIsTheOneAsked(t *testing.T) {
	for _, first := range []bool{true, false} {
		h := columnWindow(t, BlockTerminal)
		h.srv.silent = true
		h.press("ctrl+t")
		ask := h.srv.last(t, protocol.TypeNew).ID
		typeText(h, "ls")
		mine := protocol.TabInfo{ID: "mine", Name: "zsh", Kind: "shell", ProjectID: "pb"}
		if first {
			h.server(agentsTab(h))
			typeText(h, " -l")
			if h.m.focused != "b1" {
				t.Fatalf("the window went to %s", h.m.focused)
			}
		}
		h.server(agentsTab(h, mine))
		h.server(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: "mine"})
		want := "ls"
		if first {
			want = "ls -l"
		}
		if to := typedFor(h.srv.take()); len(to) != 1 || to["mine"] != want || h.m.focused != "mine" {
			t.Errorf("on %s, what was typed went to %v, want %s to mine", h.m.focused, to, want)
		}
	}
}

// What's typed after each of two asks goes to that one's tab.
func TestTwoNewTabsEachGetTheirOwn(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+t")
	typeText(h, "one")
	h.press("ctrl+t")
	typeText(h, "two")
	newTabCame(h)
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb",
		Tabs: append(finished(), protocol.TabInfo{ID: "new", Kind: "shell", ProjectID: "pb"}, protocol.TabInfo{ID: "new2", Kind: "shell", ProjectID: "pb"})})
	if to := typedFor(h.srv.take()); len(to) != 2 || to["new"] != "one" || to["new2"] != "two" {
		t.Errorf("what was typed went to %v", to)
	}
}

// With a server that never says, the window goes to a tab that could be A's
// and types nothing it isn't sure of.
func TestANewTabWithAnOlderServer(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.srv.old = true
	h.press("ctrl+t")
	typeText(h, "ls")
	for _, not := range []protocol.TabInfo{
		{ID: "new", Kind: "claude", ProjectID: "pb"},
		{ID: "new", Kind: "shell", ProjectID: "pa"},
		{ID: "new", Kind: "shell", ProjectID: "pb", Parent: "b2"},
		{ID: "new", Kind: "shell", ProjectID: "pb", OpenedBy: "tally"},
	} {
		h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb", Tabs: append(finished(), not)})
		if h.m.focused != "b1" {
			t.Fatalf("the window went to %+v", not)
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb", Tabs: finished()})
	}
	newTabCame(h)
	typeText(h, "pwd")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["new"] != "pwd" {
		t.Errorf("what was typed went to %v, want only pwd, to new", to)
	}
}

// A tab that ended before any list had it leaves the keys working once A has
// paused, and the
// next tab someone else opens alone.
func TestANewTabThatEndsAtOnce(t *testing.T) {
	for name, c := range map[string]struct {
		end  func(h *harness, ask string)
		says string
	}{
		"answered": {func(h *harness, ask string) {
			h.server(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: "gone"})
		}, newTabEnded},
		"never answered": {func(h *harness, _ string) {
			if h.m.lateTicking == false {
				h.t.Error("nothing will wake the window")
			}
			h.m.now = func() time.Time { return time.Now().Add(awaitFor + time.Second) }
			h.update(tabLateMsg{})
		}, newTabLate},
	} {
		t.Run(name, func(t *testing.T) {
			h := columnWindow(t, BlockTerminal)
			h.srv.silent = true
			h.press("ctrl+t")
			ask := h.srv.last(t, protocol.TypeNew).ID
			typeText(h, "lost")
			c.end(h, ask)
			if want := "4 characters not sent. " + c.says + ". " + typeAgain; h.m.notice != want {
				t.Errorf("it says %q, want %q", h.m.notice, want)
			}
			h.stillTyping()
			h.server(agentsTab(h))
			typeText(h, "kept")
			if to := typedFor(h.srv.take()); len(to) != 1 || to["b1"] != "kept" || h.m.focused != "b1" {
				t.Errorf("on %s, what was typed went to %v, want only kept, to b1", h.m.focused, to)
			}
			h.press("ctrl+b", "r")
			if h.m.mode != modeRename {
				t.Error("the session can't be renamed")
			}
		})
	}
}

// The answer never comes, but a tab that could be A's did: the window goes
// there, and types nothing.
func TestANewTabNeverAnsweredGoesToOneThatFits(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.srv.silent = true
	h.press("ctrl+t")
	typeText(h, "ls")
	newTabCame(h)
	h.m.now = func() time.Time { return time.Now().Add(awaitFor + time.Second) }
	h.update(tabLateMsg{})
	if to := typedFor(h.srv.take()); h.m.focused != "new" || len(to) != 0 {
		t.Errorf("on %s with %v typed, want new with nothing", h.m.focused, to)
	}
}

// A project someone else makes with the name A gave theirs isn't A's.
func TestANewProjectIsTheOneAsked(t *testing.T) {
	h := s01Window(t, "5j1")
	h.srv.silent = true
	h.m.Focus(BlockProjects)
	h.press("n")
	h.typed("Billing")
	h.press("enter")
	ask := h.srv.last(t, protocol.TypeNewProject)
	h.typed("xa")
	projects := append(s01Projects(), protocol.ProjectInfo{ID: "other", Name: ask.Name, Main: "om"})
	tabs := append(s01Tabs(), protocol.TabInfo{ID: "om", Key: "main", Kind: "claude", ProjectID: "other"})
	h.tabs(projects, tabs, "om")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "om", Focused: "om"})
	h.srv.none(t, protocol.TypeHarness)
	projects = append(projects, protocol.ProjectInfo{ID: "bx", Name: ask.Name, Main: "bm"})
	tabs = append(tabs, protocol.TabInfo{ID: "bm", Key: "main", Kind: "claude", ProjectID: "bx"})
	h.tabs(projects, tabs, "bm")
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "bm"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "bm", Focused: "bm"})
	if to := typedFor(h.srv.take()); len(to) != 1 || to["bm"] != "xa" {
		t.Errorf("what was typed went to %v, want xa to bm", to)
	}
}

// The global float shows the shell A asked for, not one another window did.
func TestAFloatingShellIsTheOneAsked(t *testing.T) {
	shell := func(id string) protocol.TabInfo {
		return protocol.TabInfo{ID: id, Name: "zsh", Kind: "shell", FloatShell: true, Running: true}
	}
	h := listWindow(t, "b1")
	h.srv.silent = true
	h.shells()
	ask := h.srv.last(t, protocol.TypeNew).ID
	typeText(h, "ls")
	bring(h, shell("other"))
	if to := typedFor(h.srv.take()); len(to) != 0 {
		t.Fatalf("with a shell of someone else's, %v was sent", to)
	}
	bring(h, shell("other"), shell("mine"))
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: "mine"})
	if to := typedFor(h.srv.take()); len(to) != 1 || to["mine"] != "ls" {
		t.Errorf("what was typed went to %v, want ls to mine", to)
	}
}

// Refused, or cut off as the server restarts, a new tab leaves the keys in
// the block A asked from, where what they type on does nothing until they've
// paused: an x would close the session highlighted.
func TestARefusedNewTabGivesTheKeysBack(t *testing.T) {
	for _, b := range []BlockID{BlockProjects, BlockList, BlockTerminal} {
		for name, ends := range map[string]func(h *harness){
			"refused": func(h *harness) {
				h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(h.t, protocol.TypeNew).ID, Text: "no"})
			},
			"cut off": func(h *harness) {
				h.update(serverGoneMsg{h.m.gen})
				h.update(reconnectedMsg{h.srv})
			},
		} {
			t.Run(name+" from "+blockNames[b], func(t *testing.T) {
				h := columnWindow(t, b)
				h.press("ctrl+t")
				ends(h)
				wantFocus(t, h, b, "once it's "+name)
				h.stillTyping()
				h.press("x")
				sent := h.srv.take()
				if closed := slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeClose }); b == BlockList && !closed {
					t.Error("after a pause, x in column 2 does nothing")
				}
			})
		}
	}
}

// Highlighting Forum or Board in column 2 asks for its tab. What A types once
// they've gone right, with the tab still to come, is for that.
func TestAForumAskedForFromColumn2GetsWhatsTyped(t *testing.T) {
	for row, tab := range map[string]protocol.TabInfo{
		"# Forum": {ID: "fb", Name: "Forum", Kind: "forum", ProjectID: "pb"},
		"Board":   {ID: "bb", Name: "Board", Kind: "board", ProjectID: "pb"},
	} {
		asked := func(t *testing.T) *harness {
			h := columnWindow(t, BlockList)
			next, key := "Board", "k" // from the row beside it
			if row == "Board" {
				next, key = "# Forum", "j"
			}
			cursorTo(t, h, next)
			h.press(key)
			h.srv.last(t, tab.Kind)
			h.press("right")
			wantFocus(t, h, BlockTerminal, "right")
			typeText(h, "jj")
			if to := typedFor(h.srv.take()); len(to) != 0 {
				t.Fatalf("before it came, %v was sent", to)
			}
			return h
		}
		t.Run(row, func(t *testing.T) {
			h := asked(t)
			listOf(h, "", tab)
			h.server(protocol.Message{Type: protocol.TypeScreen, Tab: tab.ID, Focused: tab.ID})
			typeText(h, "k")
			if to := typedFor(h.srv.take()); len(to) != 1 || to[tab.ID] != "jjk" {
				t.Errorf("what was typed went to %v, want jjk to %s", to, tab.ID)
			}
		})
		t.Run(row+" never comes", func(t *testing.T) {
			h := asked(t)
			if !h.m.lateTicking {
				t.Fatal("nothing will wake the window")
			}
			h.m.now = func() time.Time { return time.Now().Add(awaitFor + time.Second) }
			h.update(tabLateMsg{})
			wantFocus(t, h, BlockList, "once it's late")
			if !strings.HasPrefix(h.m.notice, "2 characters not sent. ") {
				t.Errorf("it says %q", h.m.notice)
			}
			h.stillTyping()
		})
	}
}

// A who has gone to another column since asking isn't typing for the tab: its
// refusal leaves their keys alone.
func TestARefusedNewTabLeavesAColumnGoneToAlone(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+t")
	typeText(h, "ls")
	h.m.Focus(BlockList)
	h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(t, protocol.TypeNew).ID, Text: "no"})
	h.press("x")
	h.srv.last(t, protocol.TypeClose)
	wantFocus(t, h, BlockList, "after the refusal")
}

// A paste while a new project is being made is kept for its harness, as
// what's typed is.
func TestAPasteWhileAProjectIsMadeIsKept(t *testing.T) {
	h := s01Window(t, "5j1")
	h.m.Focus(BlockProjects)
	h.press("n")
	h.typed("Billing")
	h.press("enter")
	ask := h.srv.last(t, protocol.TypeNewProject)
	h.typed("for it")
	h.update(tea.PasteMsg{Content: " and this"})
	h.srv.take()
	projects := append(s01Projects(), protocol.ProjectInfo{ID: "bx", Name: ask.Name, Main: "bm"})
	tabs := append(s01Tabs(), protocol.TabInfo{ID: "bm", Name: "main", Key: "main", Kind: "claude", ProjectID: "bx"})
	h.tabs(projects, tabs, "5j1")
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "bm"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "bm", Focused: "bm"})
	h.tabs(projects, tabs, "bm")
	var pasted []string
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypePaste {
			pasted = append(pasted, m.Tab+":"+m.Text)
		}
	}
	if len(pasted) != 1 || pasted[0] != "bm: and this" {
		t.Fatalf("pasted %q", pasted)
	}
}

// A plugin's own tab asking for something after a key in it doesn't wait for
// A to stop typing: what they type next is for the box.
func TestAPluginTabsOwnPopUpDoesntWait(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.clock()
	h.m.floats = append(h.m.floats, protocol.TabInfo{ID: h.m.focused, Space: "tally/panel"})
	typeText(h, "d")
	h.server(protocol.Message{Type: protocol.TypeInput, Tab: h.m.focused, ID: "i1", Title: "Name", Plugin: "tally"})
	if h.m.mode != modePluginInput {
		t.Fatalf("mode %v", h.m.mode)
	}
}
