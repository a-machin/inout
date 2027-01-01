package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// walkTabs is the spec's worked example in the server's tree order: the
// harness, two loose tabs, InOut (forum, main, 1A1 under main) and AB-642
// (forum, main).
var walkTabs = []protocol.TabInfo{
	{ID: "h", Name: "harness", Kind: "claude", Cwd: "/home/me", Role: "harness", Order: 0},
	{ID: "scratch", Name: "scratch", Kind: "shell", Cwd: "/home/me", Order: 1},
	{ID: "notes", Name: "notes", Kind: "shell", Cwd: "/home/me", Order: 2},
	{ID: "inf", Name: "Forum", Kind: "forum", Cwd: "/home/me", ProjectID: "in", Order: 3},
	{ID: "inm", Name: "main", Kind: "claude", Cwd: "/home/me", ProjectID: "in", Key: "main", Order: 4},
	{ID: "1a1", Name: "1A1", Kind: "claude", Cwd: "/home/me", ProjectID: "in", Key: "1A1", Parent: "inm", Depth: 1, Order: 5},
	{ID: "sdf", Name: "Forum", Kind: "forum", Cwd: "/home/me", ProjectID: "sd", Order: 6},
	{ID: "sdm", Name: "main", Kind: "claude", Cwd: "/home/me", ProjectID: "sd", Key: "main", Order: 7},
}

var walkProjects = []protocol.ProjectInfo{{ID: "in", Name: "InOut", Main: "inm"}, {ID: "sd", Name: "AB-642", Main: "sdm"}}

// walkWindow is a window on tab on, in that tab's project.
func walkWindow(t *testing.T, on string) *harness {
	t.Helper()
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, nil)
	h.m.openOn = on
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: projectOfTab(on)})
	harnessAsTab(h, on)
	if h.m.focused != on {
		t.Fatalf("on %q, want %q", h.m.focused, on)
	}
	h.srv.take()
	return h
}

func projectOfTab(id string) string {
	if i := slices.IndexFunc(walkTabs, func(t protocol.TabInfo) bool { return t.ID == id }); i >= 0 {
		return walkTabs[i].ProjectID
	}
	return ""
}

// follow answers as the server does once the window has moved: the tabs
// again, in the project the window is now in. A switch to the top level
// lands on the harness.
func follow(h *harness) {
	h.t.Helper()
	sent := h.srv.take()
	project := projectOfTab(h.m.focused)
	for _, m := range sent {
		if m.Type == protocol.TypeProject && m.Project == "" {
			project = ""
			if projectOfTab(h.m.focused) != "" {
				h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: "", Focused: "h"})
				return
			}
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: walkTabs, Projects: walkProjects, Project: project})
}

// walkSeq presses key n times, the server answering each, and gives the
// tab the window is on after each press.
func walkSeq(h *harness, key string, n int) []string {
	h.t.Helper()
	var got []string
	for range n {
		h.press(key)
		follow(h)
		got = append(got, h.m.focused)
	}
	return got
}

// Inside a project next goes round column 2's rows and nothing else. InOut
// has its harness, a forum, a board and notes that aren't open and the one
// session, 1A1.
func TestWalkInProjectGoesRound(t *testing.T) {
	h := walkWindow(t, "inm")
	// The notes and board are only asked for, so the tab before stays on screen.
	if got, want := walkSeq(h, "ctrl+shift+n", 5), []string{"inm", "inf", "inf", "1a1", "inm"}; !slices.Equal(got, want) {
		t.Fatalf("next\n got %q\nwant %q", got, want)
	}
	if got, want := walkSeq(h, "ctrl+shift+p", 5), []string{"1a1", "1a1", "inf", "inf", "inm"}; !slices.Equal(got, want) {
		t.Fatalf("previous\n got %q\nwant %q", got, want)
	}
	if h.m.project != "in" {
		t.Fatalf("window in %q, want InOut", h.m.project)
	}
}

// Off a project's last session, next never goes out to the top level.
func TestWalkNeverLeavesTheProject(t *testing.T) {
	h := walkWindow(t, "1a1")
	h.press("ctrl+shift+n")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeProject {
			t.Fatalf("next from the last tab switched project: %+v", m)
		}
	}
	if h.m.focused != "inm" {
		t.Fatalf("on %q, want InOut's harness", h.m.focused)
	}
}

// At the top level next goes round its notes, which aren't open here and so
// leave the tab before them on screen, and the loose tabs: the harness and the
// projects are column 1's, so next never goes into a project.
func TestWalkTopLevel(t *testing.T) {
	h := walkWindow(t, "h")
	if got, want := walkSeq(h, "ctrl+shift+n", 3), []string{"h", "scratch", "notes"}; !slices.Equal(got, want) {
		t.Fatalf("next\n got %q\nwant %q", got, want)
	}
	h = walkWindow(t, "h")
	if got, want := walkSeq(h, "ctrl+shift+p", 4), []string{"notes", "scratch", "scratch", "notes"}; !slices.Equal(got, want) {
		t.Fatalf("previous\n got %q\nwant %q", got, want)
	}
	h = walkWindow(t, "notes")
	if got := walkSeq(h, "ctrl+shift+n", 2); got[1] != "scratch" {
		t.Fatalf("next twice from the last loose tab: %q, want the first, scratch", got)
	}
}

// A project with no tabs still has a forum, a board and notes to go to.
func TestWalkEmptyProject(t *testing.T) {
	for key, want := range map[string]string{"ctrl+shift+n": protocol.TypeNotes, "ctrl+shift+p": protocol.TypeBoard} {
		h := stepWindow(t, "a1")
		h.m.SelectProject("pc")
		h.answerAll()
		h.press(key)
		if ask := h.srv.last(t, want); ask.Project != "pc" {
			t.Errorf("%s asked for the %s of %q, want Gamma's", key, want, ask.Project)
		}
	}
}

func TestWalkSendsNoServerSteps(t *testing.T) {
	h := walkWindow(t, "inm")
	h.press("ctrl+shift+n", "ctrl+shift+p", "ctrl+shift+p")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNext || m.Type == protocol.TypePrevious {
			t.Fatalf("the server was asked to step: %+v", m)
		}
	}
	if h.m.focused != "1a1" {
		t.Fatalf("on %q, want 1a1, the row before InOut's harness", h.m.focused)
	}
}

// Presses quicker than the server's answers still go on from the tab the
// window went to, in that tab's project.
func TestWalkAheadOfTheServer(t *testing.T) {
	h := walkWindow(t, "h")
	h.press("ctrl+shift+n", "ctrl+shift+n", "ctrl+shift+n")
	if h.m.focused != "notes" {
		t.Fatalf("on %q, want notes (the top level's notes, then scratch and notes, the loose tabs)", h.m.focused)
	}
}

// A focused tab moved into another project (move_tab) doesn't take next
// with it: the window is still at the top level, so next goes round
// the top level's rows.
func TestWalkStaysInTheWindowsListWhenTheTabMoves(t *testing.T) {
	h := walkWindow(t, "scratch")
	tabs := slices.Clone(walkTabs)
	tabs[1].ProjectID = "in" // scratch, moved into InOut
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: walkProjects, Project: ""})
	h.srv.take()
	h.press("ctrl+shift+n", "ctrl+shift+n") // the top level's notes, then
	if h.m.focused != "notes" {
		t.Fatalf("on %q, want notes, the only loose tab left", h.m.focused)
	}
}

// treeTabs is every tab, in the tree order the server sends: the
// top level's (the harness first), then AB-642's (its main agent, 1B1
// under it with a shell under that, and 1C1), then a tab in AB-700.
var treeTabs = []protocol.TabInfo{
	{ID: "h", Name: "harness", Kind: "claude", Cwd: "/home/me", Role: "harness", RoleLabel: "Harness", Order: 0},
	{ID: "loose", Name: "zsh", Kind: "shell", Cwd: "/home/me", Order: 1},
	{ID: "main", Name: "main AB-642", Kind: "claude", Cwd: "/home/me/inout", Repo: "/home/me/inout", Colour: "#ff7eb6",
		ProjectID: "ab-642", Role: "planner", RoleLabel: "Planner", Key: "main", State: "done", Order: 2},
	{ID: "1b1", Name: "1B1 Expired sign-in", Kind: "claude", Cwd: "/home/me/inout-1b", Repo: "/home/me/inout", Colour: "#ff7eb6",
		ProjectID: "ab-642", Role: "builder", RoleLabel: "Builder", RoleLine: "Builder: Opus, all tools", Key: "1B1", Title: "Expired sign-in",
		Parent: "main", Depth: 1, State: "working", Order: 3},
	{ID: "sh", Name: "zsh", Kind: "shell", Cwd: "/home/me/inout-1b", Repo: "/home/me/inout", Colour: "#ff7eb6",
		ProjectID: "ab-642", Parent: "1b1", Depth: 2, Order: 4},
	{ID: "1c1", Name: "1C1 Picnic weekend", Kind: "claude", Cwd: "/home/me/inout-1c", Repo: "/home/me/inout", Colour: "#ff7eb6",
		ProjectID: "ab-642", Role: "builder", RoleLabel: "Builder", Key: "1C1", Title: "Picnic weekend",
		Parent: "main", Depth: 1, State: "needs_you", Order: 5},
	{ID: "other", Name: "AB-700 main", Kind: "claude", Cwd: "/home/me", ProjectID: "ab-700", Role: "planner", RoleLabel: "Planner", Key: "main", Order: 6},
}

var treeProjects = []protocol.ProjectInfo{
	{ID: "ab-642", Name: "AB-642", Main: "main", Waiting: 1},
	{ID: "ab-700", Name: "AB-700", Main: "other"},
}

// treeWindow is a 120×30 window in project ("" the top level) with
// treeTabs, on tab on.
func treeWindow(t *testing.T, o Options, project, on string, tabs []protocol.TabInfo) *harness {
	t.Helper()
	if o.Settings.Shell == "" {
		o.Settings = testSettings(t)
	}
	h := startWith(t, o, 120, 30, nil)
	h.m.openOn = on // as the window opening on a tab that needs A does
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: treeProjects, Project: project})
	harnessAsTab(h, on)
	if h.m.focused != on {
		t.Fatalf("on %q, want %q", h.m.focused, on)
	}
	return h
}

// plannedTabs is a planned project, InOut, in the server's tree order: its
// forum, a loose ask, the main agent "planner" with the sessions it started
// (1B1 with a shell under it, and 2A1), and a zsh.
func plannedTabs(extra int) []protocol.TabInfo {
	tabs := []protocol.TabInfo{
		{ID: "forum", Name: "Forum", Kind: "forum", ProjectID: "p1", Order: 0},
		{ID: "ask", Name: "ask", Kind: "claude", Cwd: "/home/me", ProjectID: "p1", Order: 1},
		{ID: "main", Name: "planner", Kind: "claude", Cwd: "/home/me", ProjectID: "p1", Role: "planner", RoleLabel: "Planner", Key: "main", Order: 2},
		{ID: "1b1", Name: "1B1 Expired sign-in", Kind: "claude", Cwd: "/home/me", ProjectID: "p1", Key: "1B1", Parent: "main", Depth: 1, Order: 3},
		{ID: "1b1x", Name: "claude", Kind: "claude", Cwd: "/home/me", ProjectID: "p1", Parent: "1b1", Depth: 2, Order: 4},
		{ID: "2a1", Name: "2A1 Bar sections", Kind: "claude", Cwd: "/home/me", ProjectID: "p1", Key: "2A1", Parent: "main", Depth: 1, Order: 5},
		{ID: "zsh", Name: "zsh", Kind: "shell", Cwd: "/home/me", ProjectID: "p1", Order: 6},
	}
	for i := range extra {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprintf("x%d", i), Name: fmt.Sprintf("extra %d", i), Kind: "shell", Cwd: "/home/me", ProjectID: "p1", Order: 7 + i})
	}
	return tabs
}

// plannedWindow is treeWindow on plannedTabs, in project InOut.
func plannedWindow(t *testing.T, on string, extra int, tabs ...protocol.TabInfo) *harness {
	t.Helper()
	if tabs == nil {
		tabs = plannedTabs(extra)
	}
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, nil)
	h.m.openOn = on
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Project: "p1",
		Projects: []protocol.ProjectInfo{{ID: "p1", Name: "InOut", Main: "main"}}})
	if h.m.focused != on {
		t.Fatalf("on %q, want %q", h.m.focused, on)
	}
	return h
}

// wantWindowSide wants the window to have gone to id itself, as a click
// does, and not asked the server to step or number.
func wantWindowSide(t *testing.T, h *harness, id string) {
	t.Helper()
	sent := h.srv.take()
	for _, m := range sent {
		switch m.Type {
		case protocol.TypeNext, protocol.TypePrevious, protocol.TypeGoToNumber:
			t.Fatalf("the server was asked to move: %+v", m)
		}
	}
	if h.m.focused != id {
		t.Fatalf("focused %q, want %q", h.m.focused, id)
	}
	if i := slices.IndexFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeShow && m.Focused == id }); i < 0 || sent[i].Focused != id || !sent[i].Input {
		t.Fatalf("no show of %q as input in %+v", id, sent)
	}
}

func TestNextTabFollowsSections(t *testing.T) {
	h := plannedWindow(t, "main", 0)
	h.srv.take()
	h.press("ctrl+shift+n", "ctrl+shift+n") // the notes, which aren't open, then the forum
	wantWindowSide(t, h, "forum")
}

// Previous from a project's first row goes round to its last, staying in
// the project, and next comes back.
func TestPrevTabWrapsInTheProject(t *testing.T) {
	h := plannedWindow(t, "main", 0)
	last := h.m.tabs[len(h.m.tabs)-1].ID
	h.srv.take()
	h.press("ctrl+shift+p")
	wantWindowSide(t, h, last)
	h.press("ctrl+shift+n")
	wantWindowSide(t, h, "main")
}

func TestNumberKeysFollowSections(t *testing.T) {
	h := plannedWindow(t, "main", 0)
	h.srv.take()
	h.press("ctrl+b", "2")
	wantWindowSide(t, h, "1b1") // the forum and main aren't numbered: ask is 1
	h.press("ctrl+b", "9")      // past the last: stays
	if h.m.focused != "1b1" {
		t.Fatalf("on %q after 9, want 1b1", h.m.focused)
	}
}

func TestNumberKeyLooseTabAfterProjects(t *testing.T) {
	h := treeWindow(t, Options{}, "", "h", treeTabs)
	h.srv.take()
	h.press("ctrl+b", "1")
	wantWindowSide(t, h, "loose")
}

// stepProjects are two projects in one repo, one in another and an archived
// one. Alpha and Beta have harnesses.
var stepProjects = []protocol.ProjectInfo{
	{ID: "pa", Name: "Alpha", Repo: "/src/a", Main: "am"}, {ID: "pb", Name: "Beta", Repo: "/src/a", Main: "bm"},
	{ID: "pc", Name: "Gamma", Repo: "/src/c"}, {ID: "old", Name: "Old", Archived: true},
}

// stepWindow is a 200x50 window on tab on, with stepProjects and placeTabs
// less the tabs without names. Alpha's sessions are drawn a2 then a1.
func stepWindow(t *testing.T, on string, without ...string) *harness {
	t.Helper()
	tabs := slices.DeleteFunc(placeTabs(), func(tab protocol.TabInfo) bool { return slices.Contains(without, tab.ID) })
	return col1Window(t, stepProjects, tabs, on)
}

// baseOf is the tab show puts the window on: the one under a float, whose own
// tab moves nothing.
func baseOf(show protocol.Message) string {
	if len(show.Shown) == 0 {
		return ""
	}
	return show.Shown[0].Tab
}

// answerAll answers everything the window sends, as the server does, until it
// sends nothing more. The main harness is h.
func (h *harness) answerAll() {
	h.t.Helper()
	for range 10 {
		sent := h.srv.take()
		if len(sent) == 0 {
			return
		}
		for _, m := range sent {
			switch m.Type {
			case protocol.TypeShow:
				if base := baseOf(m); base != "" {
					h.tabs(h.m.projects, h.m.allTabs, base)
				}
			case protocol.TypeProject:
				h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: h.m.allTabs, Projects: h.m.projects, Project: m.Project})
			case protocol.TypeHarness:
				answerHarness(h, m, "h")
			case protocol.TypeForum, protocol.TypeBoard, protocol.TypeNotes:
				h.answerFixed(m)
			}
		}
	}
	h.t.Fatal("the window never stops sending")
}

// answerFixed opens the forum, board or notes ask is for, as the server does,
// and answers with the tab. A server from before Stay, or asked without it,
// moves the window there instead (movedFixed).
func (h *harness) answerFixed(ask protocol.Message) {
	h.t.Helper()
	if !ask.Stay {
		h.movedFixed(ask)
		return
	}
	id := h.m.fixedTab(ask.Project, ask.Type)
	if id == "" {
		id = "new-" + ask.Type
		h.server(protocol.Message{Type: protocol.TypeTabs, Projects: h.m.projects, Project: h.m.project,
			Tabs: append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: id, Name: ask.Type, Kind: ask.Type, ProjectID: ask.Project})})
	}
	h.server(protocol.Message{Type: ask.Type, ID: ask.ID, Project: ask.Project, Tab: id})
}

// movedFixed is an older server's answer: it only moves the window.
func (h *harness) movedFixed(ask protocol.Message) {
	h.t.Helper()
	id := h.m.fixedTab(ask.Project, ask.Type)
	tabs := h.m.allTabs
	if id == "" {
		id = "new-" + ask.Type
		tabs = append(slices.Clone(tabs), protocol.TabInfo{ID: id, Name: ask.Type, Kind: ask.Type, ProjectID: ask.Project})
	}
	h.tabs(h.m.projects, tabs, id)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: id, Focused: id})
}

// steps presses keys (separated by spaces) n times, each press answered, and
// gives where the window is after each, as at has it.
func steps(h *harness, keys string, n int, at func(h *harness) string) []string {
	h.t.Helper()
	var got []string
	for range n {
		h.press(strings.Fields(keys)...)
		h.answerAll()
		got = append(got, at(h))
	}
	return got
}

// openTab is the open session.
func openTab(h *harness) string { return h.m.Selection().Tab }

// col1Place is the row column 1 marks as open.
func col1Place(h *harness) string {
	if h.m.shell.scope == ScopeEverything {
		return "Everything"
	}
	for _, r := range h.m.col1AllRows() {
		if r.Open {
			return r.Label
		}
	}
	return ""
}

func wantSteps(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s\n got %q\nwant %q", what, got, want)
	}
}

func TestNextStepsThroughTheWholeProject(t *testing.T) {
	for _, keys := range [][2]string{{"ctrl+shift+n", "ctrl+shift+p"}, {"ctrl+b n", "ctrl+b p"}} {
		for _, from := range []BlockID{BlockTerminal, BlockList, BlockProjects} {
			h := stepWindow(t, "a1")
			h.m.Focus(from)
			wantSteps(t, keys[0], steps(h, keys[0], 7, openTab), "am", "na", "fa", "ba", "a2", "a1", "am")
			wantFocus(t, h, from, keys[0])
			wantSteps(t, keys[1], steps(h, keys[1], 7, openTab), "a1", "a2", "ba", "fa", "na", "am", "a1")
			wantFocus(t, h, from, keys[1])
			steps(h, keys[0], 2, openTab)
			if r := onRow(t, h); r.Tab != "na" {
				t.Errorf("column 2 highlights %q, want the notes shown", r.Left)
			}
		}
	}
}

// The Session block keeps the keys too, until a row it has nothing to say
// about: then the list over it has them, as when it goes any other way.
func TestNextFromTheSessionBlock(t *testing.T) {
	h := stepWindow(t, "a2")
	h.m.Focus(BlockSession)
	for _, c := range []struct {
		tab   string
		focus BlockID
	}{{"a1", BlockSession}, {"am", BlockSession}, {"na", BlockList}} {
		steps(h, "ctrl+shift+n", 1, openTab)
		wantPlace(t, h, "next", ScopeProject, "pa", c.tab, c.focus)
	}
}

// The notes aren't waited for: next again goes on from their row to the forum.
// The server opens the two at once and may answer either first, and the window
// ends on the forum, with what was typed, whichever it is.
func TestNextTwiceWhileTheNotesOpen(t *testing.T) {
	for _, forumFirst := range []bool{false, true} {
		h := stepWindow(t, "am", "na", "fa")
		h.press("ctrl+shift+n")
		if r := onRow(t, h); r.Kind != lrNotes {
			t.Fatalf("column 2 highlights %q while the notes open", r.Left)
		}
		h.press("ctrl+shift+n")
		asks := fixedAsks(h.srv.take())
		if len(asks) != 2 || asks[0].Type != protocol.TypeNotes || asks[1].Type != protocol.TypeForum {
			t.Fatalf("asked for %+v, want the notes then the forum", asks)
		}
		h.press("x")
		if r := onRow(t, h); r.Kind != lrForum {
			t.Fatalf("column 2 highlights %q as they open, want the forum", r.Left)
		}
		if forumFirst {
			slices.Reverse(asks)
		}
		var keys []string
		for _, ask := range asks {
			h.answerFixed(ask)
			keys = append(keys, keysTo(h.srv.take())...)
		}
		if !slices.Equal(keys, []string{"new-forum"}) {
			t.Errorf("x went to %q, want the forum", keys)
		}
		h.answerAll()
		wantPlace(t, h, "both answers", ScopeProject, "pa", "new-forum", BlockTerminal)

		// From the harness four go on past both, and the repo's board, to the
		// first session, and stay there.
		h = stepWindow(t, "am", "fa", "na")
		h.press("ctrl+shift+n", "ctrl+shift+n", "ctrl+shift+n", "ctrl+shift+n")
		asks = fixedAsks(h.srv.take())
		if forumFirst {
			slices.Reverse(asks)
		}
		for _, ask := range asks {
			h.answerFixed(ask)
		}
		h.answerAll()
		wantPlace(t, h, "n n n n", ScopeProject, "pa", "a2", BlockTerminal)
	}
}

// fixedAsks is the messages of sent that ask for a forum, board or notes.
func fixedAsks(sent []protocol.Message) []protocol.Message {
	return slices.DeleteFunc(sent, func(m protocol.Message) bool {
		return m.Type != protocol.TypeForum && m.Type != protocol.TypeBoard && m.Type != protocol.TypeNotes
	})
}

func TestNextSkipsFoldedSessions(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.shell.list.fold(h.m, "sessions")
	wantSteps(t, "next", steps(h, "ctrl+shift+n", 5, openTab), "am", "na", "fa", "ba", "am")
	h = stepWindow(t, "a1")
	h.m.shell.list.fold(h.m, "sessions")
	wantSteps(t, "previous", steps(h, "ctrl+shift+p", 3, openTab), "ba", "fa", "na")
}

func TestNextSkipsAHarnessWithNoTab(t *testing.T) {
	h := stepWindow(t, "a1", "am")
	wantSteps(t, "next", steps(h, "ctrl+shift+n", 5, openTab), "na", "fa", "ba", "a2", "a1")
	if h.m.notice != "" {
		t.Errorf("notice %q", h.m.notice)
	}
}

func TestNextAtTopLevel(t *testing.T) {
	h := stepWindow(t, "l1")
	h.tabs(stepProjects, append(placeTabs(), protocol.TabInfo{ID: "s1", Name: "zsh", Kind: "shell", FloatShell: true}), "l1")
	h.srv.take()
	if r := rowWith(t, colRows(h), globalFloatRow); !r.Selectable {
		t.Fatalf("no floating space row to step over: %+v", r)
	}
	wantSteps(t, "next", steps(h, "ctrl+shift+n", 4, openTab), "l2", "nl", "l1", "l2")
	wantSteps(t, "previous", steps(h, "ctrl+shift+p", 3, openTab), "l1", "nl", "l2")
	if f := h.m.OpenFloatNow(); f != nil {
		t.Errorf("%s opened", f.Name())
	}
}

func TestNextInEverything(t *testing.T) {
	h := stepWindow(t, "a1")
	tabs := placeTabs()
	tabs[0].State = "needs_you"
	h.tabs(stepProjects, tabs, "a1")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	h.srv.take()
	var want []string
	for _, r := range colRows(h) {
		if r.Tab != "" {
			want = append(want, r.Tab)
		}
	}
	if len(want) < 4 || !slices.Contains(want, "h") {
		t.Fatalf("Everything lists only %q", want)
	}
	wantSteps(t, "next", steps(h, "ctrl+shift+n", len(want)+1, openTab), append(want, want[0])...)
	if h.m.shell.scope != ScopeEverything {
		t.Error("column 2 left Everything's lists")
	}
	wantFocus(t, h, BlockList, "next")
}

func TestNumbersStillMeanSessions(t *testing.T) {
	h := stepWindow(t, "a1")
	wantSteps(t, "prefix 1", steps(h, "ctrl+b 1", 1, openTab), "a2")
	h = stepWindow(t, "l2")
	wantSteps(t, "prefix 1 at the top level", steps(h, "ctrl+b 1", 1, openTab), "l1")
}

// Until the list of the project A is going to is here, column 2's rows are
// the last one's, and next doesn't take them back there.
func TestNextOnTheWayToAnotherProject(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.SelectProject("pb")
	on := h.m.focused
	h.press("ctrl+shift+n")
	if h.m.focused != on {
		t.Fatalf("next before Beta is listed went to %q", h.m.focused)
	}
	h.answerAll()
	h.press("ctrl+shift+n")
	if h.m.focused == on || h.m.projectOf(h.m.focused) != "pb" {
		t.Errorf("next in Beta is on %q", h.m.focused)
	}
}

const nextPlaceKey, prevPlaceKey = "ctrl+shift+super+n", "ctrl+shift+super+p"

func TestPlacesStepThroughColumnOne(t *testing.T) {
	for _, from := range []BlockID{BlockTerminal, BlockList, BlockProjects} {
		h := stepWindow(t, "l2")
		h.m.SelectEverything()
		h.m.Focus(from)
		wantSteps(t, "next", steps(h, nextPlaceKey, 7, col1Place), "Main harness", "Top level", "Alpha", "Beta", "Gamma", "Everything", "Main harness")
		wantFocus(t, h, from, "next")
		wantSteps(t, "previous", steps(h, prevPlaceKey, 7, col1Place), "Everything", "Gamma", "Beta", "Alpha", "Top level", "Main harness", "Everything")
		wantFocus(t, h, from, "previous")
	}

	// A project opens on the session it last had open.
	h := stepWindow(t, "a1")
	steps(h, nextPlaceKey, 1, col1Place)
	steps(h, prevPlaceKey, 1, col1Place)
	wantPlace(t, h, "there and back", ScopeProject, "pa", "a1", BlockTerminal)

	h.m.Focus(BlockProjects)
	h.m.col1Fold(repoRow("/src/a"))
	h.m.archivedOpen = true
	h.m.SelectEverything()
	wantSteps(t, "next with a repo folded", steps(h, nextPlaceKey, 4, col1Place), "Main harness", "Top level", "Gamma", "Everything")
	steps(h, prevPlaceKey, 1, col1Place)
	if l := cursorLabel(h); l != "Gamma" {
		t.Errorf("column 1's cursor is on %q, want Gamma", l)
	}
}

func TestPlacesFromAProjectInAFoldedRepo(t *testing.T) {
	for key, want := range map[string]string{nextPlaceKey: "Gamma", prevPlaceKey: "Top level"} {
		h := stepWindow(t, "a1")
		h.m.col1Fold(repoRow("/src/a"))
		wantSteps(t, key, steps(h, key, 1, col1Place), want)
	}
}

// Presses quicker than the server's answers go on from where A is going.
func TestPlacesAheadOfTheServer(t *testing.T) {
	h := stepWindow(t, "a1")
	h.press(nextPlaceKey, nextPlaceKey)
	h.answerAll()
	wantSteps(t, "next twice", []string{col1Place(h)}, "Gamma")
	h.press(nextPlaceKey, nextPlaceKey, nextPlaceKey) // the main harness answers too late
	h.answerAll()
	wantSteps(t, "three more", []string{col1Place(h)}, "Top level")
}

// With no loose tabs Top level shows its notes, opening them when they aren't,
// so it's a place of its own beside the main harness.
func TestPlacesWithNothingAtTopLevel(t *testing.T) {
	for _, without := range [][]string{{"l1", "l2"}, {"l1", "l2", "nl"}} {
		h := stepWindow(t, "a1", without...)
		h.m.SelectEverything()
		wantSteps(t, "next", steps(h, nextPlaceKey, 2, col1Place), "Main harness", "Top level")
		if tab, _ := h.m.tabInfo(openTab(h)); tab.Kind != "notes" || tab.ProjectID != "" {
			t.Errorf("Top level shows %+v, want its notes", tab)
		}
		wantSteps(t, "and on", steps(h, nextPlaceKey, 1, col1Place), "Alpha")
		wantSteps(t, "previous", steps(h, prevPlaceKey, 3, col1Place), "Top level", "Main harness", "Everything")
	}

	// Pressed again before the notes are open it goes on from Top level.
	h := stepWindow(t, "h", "l1", "l2", "nl")
	h.press(nextPlaceKey, nextPlaceKey)
	h.answerAll()
	wantSteps(t, "next twice", []string{col1Place(h)}, "Alpha")
}

func TestPrefixJKStepPlaces(t *testing.T) {
	h := stepWindow(t, "a1")
	wantSteps(t, "prefix J", steps(h, "ctrl+b J", 1, col1Place), "Beta")
	wantSteps(t, "prefix K", steps(h, "ctrl+b K", 1, col1Place), "Alpha")

	for _, up := range []string{"ctrl+space", `ctrl+\`} {
		for _, key := range []string{"ctrl+b J", nextPlaceKey} {
			h.m.Focus(BlockList)
			h.press(up)
			h.answerAll()
			if h.m.OpenFloatNow() == nil {
				t.Fatalf("%s opened nothing", up)
			}
			wantSteps(t, key+" over a float", steps(h, key, 1, col1Place), "Beta")
			if f := h.m.OpenFloatNow(); f != nil {
				t.Errorf("%s: %s is still up", key, f.Name())
			}
			wantFocus(t, h, BlockList, key+" over a float")
			steps(h, "ctrl+b K", 1, col1Place)
		}
	}
}

// Search ends as the window moves, to Everything too.
func TestPlacesFromSearch(t *testing.T) {
	h := stepWindow(t, "l1")
	h.m.Focus(BlockProjects)
	h.press("/")
	wantSteps(t, "previous", steps(h, prevPlaceKey, 2, col1Place), "Main harness", "Everything")
	if h.m.searching() != nil {
		t.Error("search is still up")
	}
}

// The strip draws a folded repo's projects too, so there they're stops.
func TestPlacesInTheStrip(t *testing.T) {
	h := stepWindow(t, "l1")
	h.m.col1Fold(repoRow("/src/a"))
	h.resize(130, 50)
	h.srv.take()
	if !h.m.col1Strip() {
		t.Fatal("column 1 isn't the strip")
	}
	wantSteps(t, "next", steps(h, nextPlaceKey, 4, col1Place), "Alpha", "Beta", "Gamma", "Everything")
}

// Going to a flagged session clears its flag, and its row with it. Next is
// then the row that took its place, and previous the one above.
func TestNextWhenTheRowGoesOnArrival(t *testing.T) {
	flagged := func(ids ...string) []protocol.TabInfo {
		tabs := placeTabs()
		for i := range tabs {
			tabs[i].State, tabs[i].Look = "", ""
			if slices.Contains(ids, tabs[i].ID) {
				tabs[i].Look = "look"
			}
		}
		return tabs
	}
	for _, focus := range []BlockID{BlockTerminal, BlockList} {
		for _, c := range []struct {
			name, key string
			goes      string // the row gone to, which goes
			want      string
		}{
			{"next", "ctrl+shift+n", "l2", "a1"}, {"previous", "ctrl+shift+p", "l2", "l1"},
			{"next from the last", "ctrl+shift+n", "b1", "l1"}, {"previous from the last", "ctrl+shift+p", "b1", "a1"},
			{"next from the first", "ctrl+shift+n", "l1", "l2"}, {"previous from the first", "ctrl+shift+p", "l1", "b1"},
		} {
			h := stepWindow(t, "a2")
			all := []string{"l1", "l2", "a1", "b1"}
			h.tabs(stepProjects, flagged(all...), "a2")
			h.m.SelectEverything()
			h.m.Focus(focus)
			h.plain()
			for range len(all) {
				if steps(h, "ctrl+shift+n", 1, openTab); openTab(h) == c.goes {
					break
				}
			}
			left := slices.DeleteFunc(slices.Clone(all), func(id string) bool { return id == c.goes })
			h.tabs(stepProjects, flagged(left...), c.goes)
			h.plain() // twice, as a window is drawn again and again
			h.plain()
			h.srv.take()
			wantSteps(t, c.name, steps(h, c.key, 1, openTab), c.want)
		}
	}
}

// Next pressed while the main harness starts doesn't go back into the project
// A left for it, whose rows column 2 still has.
func TestNextWhileTheMainHarnessStarts(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.GoToFixed("", "harness")
	ask := h.srv.last(t, protocol.TypeHarness)
	h.press("ctrl+shift+n", "ctrl+shift+p")
	if sent := h.srv.take(); len(sent) != 0 {
		t.Fatalf("next and previous sent %+v", sent)
	}
	answerHarness(h, ask, "h")
	h.answerAll()
	wantPlace(t, h, "the answer", ScopeProject, "", "h", BlockTerminal)
}

// What's typed on the way to a project with nothing open goes nowhere, not to
// the session A left. A float over it has its keys.
func TestTypingOnTheWayToAnEmptyProject(t *testing.T) {
	for how, from := range map[string]func(h *harness){
		"stepping": func(h *harness) { h.press(nextPlaceKey) },
		"the project picker": func(h *harness) {
			h.m.openProjectPicker()
			h.m.pickProject(slices.IndexFunc(h.m.picker.rows, func(r pickRow) bool { return r.project == "pc" }))
		},
	} {
		h := stepWindow(t, "b1")
		from(h)
		if ask := h.srv.last(t, protocol.TypeProject); ask.Project != "pc" {
			t.Fatalf("%s asked for %q", how, ask.Project)
		}
		h.press("x")
		h.update(tea.PasteMsg{Content: "pasted"})
		if sent := h.srv.take(); slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeKey || m.Type == protocol.TypePaste }) {
			t.Errorf("%s, then typing sent %+v", how, sent)
		}
		// b1 ending now isn't what they were typing in going.
		tabs := slices.DeleteFunc(placeTabs(), func(tab protocol.TabInfo) bool { return tab.ID == "b1" })
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stepProjects, Project: "pb"})
		if !h.m.stoppedAt.IsZero() {
			t.Errorf("%s: b1 ending stopped the typing: %q", how, h.m.notice)
		}

		h = stepWindow(t, "b1")
		openHarness(t, h, "h", "ctrl+space")
		h.m.askProject("pc")
		h.srv.take()
		h.press("x")
		if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"h"}) {
			t.Errorf("x in a float went to %q, want h", got)
		}
	}
}

// A asks for Gamma's notes, which has nothing open, then picks Gamma. The list
// with the new notes may come before the server has answered the pick: what A
// types then still doesn't go to the session they left, and a project's key is
// for Gamma.
func TestTypingAsAnEmptyProjectGetsATab(t *testing.T) {
	begin := func() (*harness, []protocol.TabInfo) {
		h := stepWindow(t, "b1")
		h.m.GoToFixed("pc", "notes")
		h.m.SelectProject("pc")
		h.m.Focus(BlockTerminal)
		h.srv.take()
		tabs := append(placeTabs(), notesTabOf("nc", "pc"))
		h.tabsIn(tabs, "pb")
		return h, tabs
	}
	h, tabs := begin()
	typed := func(when string) {
		t.Helper()
		h.press("x")
		h.update(tea.PasteMsg{Content: "pasted"})
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
				t.Errorf("%s, what's typed went to %q", when, h.m.termID())
			}
			if m.Type == protocol.TypeShow {
				t.Errorf("%s the window sent %+v, which undoes the pick", when, m)
			}
		}
	}
	typed("before the pick is answered")
	h.tabsIn(tabs, "pc")
	typed("with Gamma listed and its tab not named yet")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "nc", Focused: "nc"})
	h.srv.take()
	h.press("y")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"nc"}) {
		t.Errorf("on the notes, y went to %q", got)
	}

	h, _ = begin()
	h.press("ctrl+b", "f")
	if ask := h.srv.last(t, protocol.TypeForum); ask.Project != "pc" {
		t.Errorf("f asked for the forum of %q, want Gamma's", ask.Project)
	}

	// A project with tabs: what's typed on the way goes to the one gone to.
	h = stepWindow(t, "b1")
	h.m.SelectProject("pa")
	h.m.Focus(BlockTerminal)
	on := h.m.focused
	h.srv.take()
	h.press("x")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{on}) || h.m.projectOf(on) != "pa" {
		t.Errorf("on the way to Alpha x went to %q, want its %s", got, on)
	}
}

// A tab opening in Gamma just as the server leaves the window there with
// nothing open is listed and never named. Once that has taken too long the
// window asks for Gamma again, once, and what A types before the tab is named
// doesn't go to the session they left. With no answer to that either the wait
// ends, and so it does at the first limit with no tab to ask for.
func TestPickedProjectWhoseTabIsNeverNamed(t *testing.T) {
	var now *time.Time
	begin := func() *harness {
		h := stepWindow(t, "b1")
		now = clocked(h)
		h.m.SelectProject("pc")
		h.m.Focus(BlockTerminal)
		h.srv.last(t, protocol.TypeProject)
		return h
	}
	tabs := append(placeTabs(), notesTabOf("nc", "pc"))
	// sent is what the window sends after d: the projects it asks for, where
	// its last show puts it, and where an x then typed goes.
	sent := func(h *harness, d time.Duration) (asks []string, on string, keys []string) {
		*now = now.Add(d)
		h.update(tabLateMsg{})
		h.press("x")
		msgs := h.srv.take()
		for _, m := range msgs {
			switch m.Type {
			case protocol.TypeProject:
				asks = append(asks, m.Project)
			case protocol.TypeShow:
				on = baseOf(m)
			}
		}
		return asks, on, keysTo(msgs)
	}
	nothing := func(when string, h *harness, d time.Duration) {
		t.Helper()
		if asks, on, keys := sent(h, d); len(asks)+len(keys) != 0 || on != "" {
			t.Errorf("%s: asked for %q, showed %q, x went to %q", when, asks, on, keys)
		}
	}
	const early = awaitFor - time.Second

	// Asked again, the server names the tab.
	h := begin()
	h.tabsIn(tabs, "pc")
	if !h.m.lateTicking {
		t.Error("nothing wakes the window at the limit")
	}
	nothing("before the limit", h, early)
	if asks, on, keys := sent(h, time.Second); !slices.Equal(asks, []string{"pc"}) || on != "" || len(keys) != 0 {
		t.Fatalf("at the limit: asked for %q, showed %q, x went to %q", asks, on, keys)
	}
	nothing("asked again", h, early)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "nc", Focused: "nc"})
	h.srv.take()
	for range 2 {
		if asks, _, keys := sent(h, awaitFor); len(asks) != 0 || !slices.Equal(keys, []string{"nc"}) {
			t.Errorf("on Gamma's notes: asked for %q, x went to %q", asks, keys)
		}
	}

	// No answer to that either.
	gaveUp := func(when string, h *harness) {
		t.Helper()
		*now = now.Add(awaitFor)
		h.update(tabLateMsg{})
		if h.m.notice != "Gamma didn't open" {
			t.Errorf("%s: the bar says %q", when, h.m.notice)
		}
		if asks, on, keys := sent(h, 0); len(asks) != 0 || on != "b1" || !slices.Equal(keys, []string{"b1"}) {
			t.Errorf("%s: asked for %q, showed %q, x went to %q, want b1", when, asks, on, keys)
		}
		h.tabsIn(h.m.allTabs, "pb")
		if asks, on, _ := sent(h, awaitFor); len(asks) != 0 || on != "" || h.m.notice != "" {
			t.Errorf("%s, later: asked for %q, showed %q, the bar says %q", when, asks, on, h.m.notice)
		}
	}
	h = begin()
	h.tabsIn(tabs, "pc")
	sent(h, awaitFor)
	gaveUp("asked twice", h)
	h = begin()
	nothing("with no answer at all", h, 0)
	gaveUp("with no answer at all", h)

	// Picked again, it may be asked for again.
	h.m.SelectProject("pc")
	h.srv.take()
	h.tabsIn(tabs, "pc")
	if asks, _, _ := sent(h, awaitFor); !slices.Equal(asks, []string{"pc"}) {
		t.Errorf("picked afresh, asked for %q", asks)
	}

	// Answered in time, with nothing open there or with a tab.
	h = begin()
	h.tabsIn(placeTabs(), "pc")
	nothing("in Gamma with nothing open", h, 2*awaitFor)
	h = begin()
	h.tabsIn(tabs, "pc")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "nc", Focused: "nc"})
	if asks, _, keys := sent(h, 2*awaitFor); len(asks) != 0 || !slices.Equal(keys, []string{"nc"}) {
		t.Errorf("named in time: asked for %q, x went to %q", asks, keys)
	}
}

// tabsIn is a list with the window in project.
func (h *harness) tabsIn(tabs []protocol.TabInfo, project string) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: h.m.projects, Project: project})
}

// The main harness has no row at the top level, so next from it is the
// first row, the notes, whichever A was on before.
func TestNextFromTheMainHarness(t *testing.T) {
	for key, want := range map[string]string{"ctrl+shift+n": "nl", "ctrl+shift+p": "l2"} {
		h := stepWindow(t, "l2")
		h.plain()
		h.m.GoToFixed("", "harness")
		h.answerAll()
		h.plain()
		wantSteps(t, key, steps(h, key, 1, openTab), want)
	}
}

// Seeing a flagged session that has finished moves its row down to FINISHED.
// Next and previous go on from where it was, so nothing waiting is missed.
func TestNextWhenTheRowMovesOnArrival(t *testing.T) {
	// seen are the sessions whose flag has cleared.
	main, a2, l1 := "", "", "needs_you" // the main harness's state, a2's and l1's
	list := func(h *harness, on string, seen ...string) {
		tabs := placeTabs()
		for i := range tabs {
			tab := &tabs[i]
			tab.State, tab.Look = "", ""
			switch tab.ID {
			case "h":
				tab.State = main
			case "a2":
				tab.State, tab.Since = a2, col1Now.Unix()
			case "l1":
				tab.State, tab.Since = l1, col1Now.Unix()
			case "l2":
				tab.State, tab.Since = "done", col1Now.Unix()
			}
			if (tab.ID == "l2" || tab.ID == "a1") && !slices.Contains(seen, tab.ID) {
				tab.Look = "look"
			}
		}
		h.tabs(stepProjects, tabs, on)
		h.plain()
		h.srv.take()
	}
	begin := func() *harness {
		h := stepWindow(t, "a2")
		list(h, "a2")
		h.m.SelectEverything()
		h.plain()
		wantSteps(t, "next", steps(h, "ctrl+shift+n", 2, openTab), "l1", "l2")
		list(h, "l2", "l2")
		if r := onRow(t, h); r.Tab != "l2" || r.Group != "finished" {
			t.Fatalf("the highlight is on %+v, want l2 under FINISHED", r)
		}
		return h
	}
	h := begin()
	wantSteps(t, "next from l2", steps(h, "ctrl+shift+n", 1, openTab), "a1")
	list(h, "a1", "l2", "a1")
	wantSteps(t, "previous from a1", steps(h, "ctrl+shift+p", 1, openTab), "l1")

	h = begin()
	wantSteps(t, "previous from l2", steps(h, "ctrl+shift+p", 1, openTab), "l1")

	// Come to any other way, l2 is where its row is: the last.
	h = begin()
	h.m.SelectTab("l1")
	h.answerAll()
	h.m.SelectTab("l2")
	h.answerAll()
	wantSteps(t, "next from l2, gone to by itself", steps(h, "ctrl+shift+n", 1, openTab), "l1")

	// On the way to the main harness, it's the harness's row, wherever the last
	// step's has gone: here a2, which has finished working since.
	h = begin()
	main, a2 = "needs_you", "working"
	list(h, "l2", "l2", "a1")
	h.m.SelectTab("l1")
	h.answerAll()
	wantSteps(t, "next from l1", steps(h, "ctrl+shift+n", 1, openTab), "a2")
	a2 = "done"
	list(h, "a2", "l2", "a1")
	h.m.showFixed("", "harness")
	wantSteps(t, "next on the way to the harness", steps(h, "ctrl+shift+n", 1, openTab), "l1")

	// The first row has moved to the bottom: nothing was above it, and the
	// last row is the one A is on, so previous is the one over that.
	main, a2 = "", ""
	h = stepWindow(t, "a2")
	list(h, "a2")
	h.m.SelectEverything()
	h.plain()
	wantSteps(t, "next onto the first row", steps(h, "ctrl+shift+n", 1, openTab), "l1")
	l1 = "done"
	list(h, "l1")
	wantSteps(t, "previous from l1, now the last", steps(h, "ctrl+shift+p", 1, openTab), "a1")

	// And the last to the top, where next is the one under it.
	a2, l1 = "done", "working"
	h = stepWindow(t, "l1")
	list(h, "l1", "l2", "a1")
	h.m.SelectEverything()
	h.plain()
	wantSteps(t, "previous onto the last row", steps(h, "ctrl+shift+p", 1, openTab), "a2")
	a2 = "needs_you"
	list(h, "a2", "l2", "a1")
	wantSteps(t, "next from a2, now the first", steps(h, "ctrl+shift+n", 1, openTab), "l1")
}
