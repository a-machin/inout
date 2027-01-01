package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

var pageKinds = []struct{ kind, row, name string }{
	{"notes", "Notes", "Notes · Winter reading"},
	{"forum", "# Forum", "Forum · Winter reading"},
	{"board", "Board", "Board · Winter reading"},
}

var pageProjects = []protocol.ProjectInfo{{ID: "p", Name: "Winter reading", Repo: "/work/books"}, {ID: "q", Name: "Garden"}}

// pageTabs is two sessions of project p, one of q, and p's pages of these kinds.
func pageTabs(kinds ...string) []protocol.TabInfo {
	tabs := []protocol.TabInfo{
		{ID: "a", Key: "1A1", Name: "1A1 Reading list", Kind: "claude", ProjectID: "p"},
		{ID: "b", Key: "1B1", Name: "1B1 Library cards", Kind: "claude", ProjectID: "p"},
		{ID: "c", Key: "1A1", Name: "1A1 Seeds", Kind: "claude", ProjectID: "q"},
	}
	for _, k := range kinds {
		tabs = append(tabs, protocol.TabInfo{ID: "p-" + k, Name: k, Kind: k, ProjectID: "p"})
	}
	return tabs
}

// pageWindow is a window on a, with p's pages of these kinds open.
func pageWindow(t *testing.T, kinds ...string) *harness {
	t.Helper()
	h := start(t, testSettings(t), 200, 50, nil)
	h.m.openOn = "a"
	h.listPages(kinds...)
	h.press("ctrl+shift+l")
	h.m.Focus(BlockTerminal)
	h.update(nil)
	h.srv.take()
	if h.m.focused != "a" || h.m.viewed() != "p" {
		t.Fatalf("on %q in %q", h.m.focused, h.m.viewed())
	}
	return h
}

func (h *harness) listPages(kinds ...string) {
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pageTabs(kinds...), Projects: pageProjects, Project: "p"})
}

// pageOpens is the server opening the page last asked for.
func (h *harness) pageOpens(kind string) {
	h.t.Helper()
	ask := h.srv.last(h.t, kind)
	if !ask.Stay || ask.Project != "p" || ask.ID == "" {
		h.t.Fatalf("asked for %+v", ask)
	}
	h.listPages(kind)
	h.server(protocol.Message{Type: kind, ID: ask.ID, Tab: "p-" + kind, Project: "p"})
}

// dragNamed presses column 2's row that starts with row and moves to x, y, the
// button still down.
func (h *harness) dragNamed(row string, x, y int) {
	h.t.Helper()
	r, _ := h.m.blockRect(BlockList)
	h.update(click(r.X+6, r.Y+rowY(h.t, h, row)))
	h.update(drag(x, y))
}

// wantBeside checks that tab is on the right of a, which still has the keys.
func (h *harness) wantBeside(when, tab string) {
	h.t.Helper()
	if len(h.m.splits) != 1 || !slices.Equal(h.m.splits[0].Tabs(), []string{"a", tab}) || h.m.splits[0].Stacked {
		h.t.Errorf("%s: splits %+v, notice %q", when, h.m.splits, h.m.notice)
	}
	if h.m.focused != "a" || h.m.shell.focus != BlockTerminal {
		h.t.Errorf("%s: the keys are with %q, block %v", when, h.m.focused, h.m.shell.focus)
	}
	h.srv.none(h.t, protocol.TypeInput)
}

func TestAPageDraggedIntoAPane(t *testing.T) {
	for _, c := range pageKinds {
		for _, open := range []bool{true, false} {
			h := pageWindow(t)
			if open {
				h.listPages(c.kind)
			}
			term := h.m.mainSplit().Term
			x, y := term.X+term.W-5, term.Y+term.H/2
			h.dragNamed(c.row, x, y)
			if bar := strings.Join(h.view(), "\n"); !strings.Contains(h.m.dropWords(), "Put "+c.name+" to the right of ") || !strings.Contains(bar, c.name) {
				t.Errorf("%s, open %v: says %q", c.kind, open, h.m.dropWords())
			}
			h.update(release(x, y))
			if !open {
				if len(h.m.splits) != 0 || h.m.focused != "a" || h.m.notice != "Opening "+c.name {
					t.Errorf("%s on its way: splits %v, on %s, notice %q", c.kind, h.m.splits, h.m.focused, h.m.notice)
				}
				h.pageOpens(c.kind)
			}
			h.wantBeside(c.kind, "p-"+c.kind)
			if h.m.notice != "" {
				t.Errorf("%s: notice %q", c.kind, h.m.notice)
			}
		}
	}
}

func TestAPagePickedForASplit(t *testing.T) {
	for _, c := range pageKinds {
		for _, open := range []bool{true, false} {
			h := pageWindow(t)
			if open {
				h.listPages(c.kind)
			}
			h.press("ctrl+b", "s")
			rows := map[string]int{}
			for _, it := range h.m.paletteResults() {
				rows[it.label]++
			}
			for _, each := range pageKinds {
				if rows[each.name] != 1 {
					t.Errorf("%s, open %v: %s is listed %d times", c.kind, open, each.name, rows[each.name])
				}
			}
			h.typed(c.kind)
			h.press("enter")
			if h.m.mode != modeSplitSide || !strings.Contains(h.plain(), "Put "+c.name) {
				t.Fatalf("%s, open %v: no question of which side: mode %v, notice %q", c.kind, open, h.m.mode, h.m.notice)
			}
			h.press("l")
			if !open {
				if h.m.mode != modeTab || h.m.notice != "Opening "+c.name {
					t.Errorf("%s on its way: mode %v, notice %q", c.kind, h.m.mode, h.m.notice)
				}
				h.pageOpens(c.kind)
			}
			h.wantBeside(c.kind, "p-"+c.kind)
		}
	}
}

// The top level has notes, and no forum or board.
func TestTheTopLevelsPagesInTheList(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs[:1])
	h.press("ctrl+b", "s")
	var names []string
	for _, it := range h.m.paletteResults() {
		names = append(names, it.label)
	}
	if !slices.Equal(names, []string{"Notes · Top level"}) {
		t.Fatalf("listed %q, notice %q", names, h.m.notice)
	}
}

func TestSplitWithThePageTheUserWasLastIn(t *testing.T) {
	for _, c := range pageKinds {
		h := pageWindow(t, c.kind)
		h.m.recent = []string{"b"} // the last session
		h.m.goToTab("p-" + c.kind)
		h.update(nil)
		h.m.goToTab("a")
		h.update(nil)
		h.press("ctrl+b", "-")
		h.wantBeside(c.kind, "p-"+c.kind)
		h.press("ctrl+b", "-")
		if len(h.m.splits) != 1 || !h.m.splits[0].Has("b") {
			t.Errorf("%s: again: %v, %q", c.kind, h.m.splits, h.m.notice)
		}
		h.press("ctrl+b", "tab")
		if h.m.focused != "b" {
			t.Errorf("%s: prefix tab went to %q, not the last session", c.kind, h.m.focused)
		}
	}
}

// A split of another's that the page was in loses it, and the bar says so.
func TestAPageFromAnotherSplit(t *testing.T) {
	h := pageWindow(t, "forum")
	h.m.AddPane("p-forum", "b", layout.SideRight)
	term := h.m.mainSplit().Term
	x, y := term.X+term.W-5, term.Y+term.H/2
	h.dragNamed("# Forum", x, y)
	h.update(release(x, y))
	h.wantBeside("dragged", "p-forum")
	if !strings.HasSuffix(h.m.notice, " moved here from another split") {
		t.Errorf("notice %q", h.m.notice)
	}
	h.dragNamed("# Forum", term.X+4, y) // to its left, in the same split
	h.update(release(term.X+4, y))
	if strings.Contains(h.m.notice, "another split") {
		t.Errorf("moved in its own split: %q", h.m.notice)
	}
}

// dropsForum lets the forum, which isn't open, go on the right half.
func (h *harness) dropsForum() {
	h.t.Helper()
	term := h.m.mainSplit().Term
	x, y := term.X+term.W-5, term.Y+term.H/2
	h.dragNamed("# Forum", x, y)
	h.update(release(x, y))
}

func TestAPageWhosePaneHasGone(t *testing.T) {
	h := pageWindow(t)
	h.dropsForum()
	ask := h.srv.last(t, protocol.TypeForum)
	tabs := pageTabs("forum")[1:]
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: pageProjects, Project: "p"})
	on := h.m.focused
	h.server(protocol.Message{Type: protocol.TypeForum, ID: ask.ID, Tab: "p-forum", Project: "p"})
	if len(h.m.splits) != 0 || h.m.focused != on || h.m.notice != paneHadGone {
		t.Errorf("splits %v, on %q, notice %q", h.m.splits, h.m.focused, h.m.notice)
	}

	h = pageWindow(t)
	h.dropsForum()
	h.update(windowSize(80, 14))
	h.pageOpens("forum")
	if len(h.m.splits) != 0 || h.m.focused != "a" || h.m.notice != paneRoomGone {
		t.Errorf("no room: splits %v, on %q, notice %q", h.m.splits, h.m.focused, h.m.notice)
	}
}

func TestAPageWithNoRoomIsntOpened(t *testing.T) {
	h := pageWindow(t)
	h.m.zoomed = true
	h.update(windowSize(80, 14))
	if h.m.putInPane(paneTab{kind: "forum", project: "p"}, "a", layout.SideRight) || h.m.notice != noPaneRoom {
		t.Errorf("notice %q", h.m.notice)
	}
	h.srv.none(t, protocol.TypeForum)
}

func TestAPageThatTakesTooLong(t *testing.T) {
	h := pageWindow(t)
	now := h.m.now()
	h.m.now = func() time.Time { return now }
	h.dropsForum()
	if !h.m.lateTicking {
		t.Error("nothing wakes the window when it's late")
	}
	ask := h.srv.last(t, protocol.TypeForum)
	now = now.Add(awaitFor)
	h.update(tabLateMsg{})
	if h.m.notice != "The forum didn't open" {
		t.Errorf("notice %q", h.m.notice)
	}
	h.listPages("forum")
	h.server(protocol.Message{Type: protocol.TypeForum, ID: ask.ID, Tab: "p-forum", Project: "p"})
	if len(h.m.splits) != 0 || h.m.focused != "a" {
		t.Errorf("late: splits %v, on %q", h.m.splits, h.m.focused)
	}
}

// The server's own reason stays, and another try is a new one.
func TestAPageTheServerRefuses(t *testing.T) {
	h := pageWindow(t)
	now := h.m.now()
	h.m.now = func() time.Time { return now }
	h.dropsForum()
	ask := h.srv.last(t, protocol.TypeForum)
	h.server(protocol.Message{Type: protocol.TypeError, ID: "forum-tab-99", Text: "Something else"})
	if len(h.m.shell.places.pages) != 1 {
		t.Fatal("another's error ended the wait")
	}
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "The forum couldn't be opened"})
	now = now.Add(2 * awaitFor)
	h.update(tabLateMsg{})
	if h.m.notice != "The forum couldn't be opened" {
		t.Errorf("notice %q", h.m.notice)
	}
	h.srv.take()
	h.dropsForum()
	if pages := h.m.shell.places.pages; len(pages) != 1 || pages[0].id == ask.ID {
		t.Errorf("the second try waits for %+v", pages)
	}
	h.pageOpens("forum")
	h.wantBeside("the second try", "p-forum")
}

// Dropped again before it's open, it goes to the last place.
func TestAPageDroppedTwice(t *testing.T) {
	h := pageWindow(t)
	h.dropsForum()
	ask := h.srv.last(t, protocol.TypeForum)
	h.srv.take()
	term := h.m.mainSplit().Term
	h.dragNamed("# Forum", term.X+4, term.Y+term.H/2)
	h.update(release(term.X+4, term.Y+term.H/2))
	h.srv.none(t, protocol.TypeForum)
	h.listPages("forum")
	h.server(protocol.Message{Type: protocol.TypeForum, ID: ask.ID, Tab: "p-forum", Project: "p"})
	if len(h.m.splits) != 1 || !slices.Equal(h.m.splits[0].Tabs(), []string{"p-forum", "a"}) {
		t.Errorf("splits %+v", h.m.splits)
	}
}

// With no split asked for, a click still goes to the page.
func TestAClickOnAPagesRowStillOpensIt(t *testing.T) {
	for _, c := range pageKinds {
		h := pageWindow(t)
		r, _ := h.m.blockRect(BlockList)
		h.clicked(r.X+6, r.Y+rowY(t, h, c.row))
		ask := h.srv.last(t, c.kind)
		h.listPages(c.kind)
		h.server(protocol.Message{Type: c.kind, ID: ask.ID, Tab: "p-" + c.kind, Project: "p"})
		if h.m.focused != "p-"+c.kind || len(h.m.splits) != 0 {
			t.Errorf("%s: on %q, splits %v", c.kind, h.m.focused, h.m.splits)
		}
	}
}

func TestARowThatCantBeAPaneSaysWhy(t *testing.T) {
	dragged := func(name string, h *harness, block BlockID, y int, want string) {
		t.Helper()
		r, _ := h.m.blockRect(block)
		term := h.m.mainSplit().Term
		x, to := term.X+term.W/2, term.Y+term.H/2
		h.srv.take()
		h.update(click(r.X+6, r.Y+y))
		h.update(drag(x, to))
		if got := h.m.dropWords(); got != want {
			t.Errorf("%s: says %q, want %q", name, got, want)
		}
		h.update(release(x, to))
		if h.m.notice != want || len(h.m.splits) != 0 || h.m.shell.float != nil {
			t.Errorf("%s: let go: notice %q, splits %v, float %v", name, h.m.notice, h.m.splits, h.m.shell.float)
		}
		for _, m := range h.srv.take() {
			if m.Type != protocol.TypeActive {
				t.Errorf("%s: the server was sent %+v", name, m)
			}
		}
	}
	h := pageWindow(t)
	dragged("a stopped harness", h, BlockList, rowY(t, h, projectHarnessName), harnessStopped)
	dragged("a stopped main harness", h, BlockProjects, 1, harnessStopped)
	h.m.shell.scope = ScopeEverything
	dragged("Overview", h, BlockList, rowY(t, h, "Overview"), "Overview is a page, so it can't be a pane")
	dragged("Catch me up", h, BlockList, rowY(t, h, "Catch me up"), "Catch me up is a page, so it can't be a pane")
}

func TestTheMainHarnessDraggedFromProjects(t *testing.T) {
	h := pageWindow(t)
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: pageProjects, Project: "p",
		Tabs: append(pageTabs(), protocol.TabInfo{ID: "h", Name: "harness", Kind: "claude", Role: "harness"})})
	r, _ := h.m.blockRect(BlockProjects)
	term := h.m.mainSplit().Term
	x, y := term.X+term.W-5, term.Y+term.H/2
	h.update(click(r.X+6, r.Y+1))
	h.update(drag(x, y))
	h.update(release(x, y))
	h.wantBeside("the main harness", "h")
}

// The page is opened from somewhere else, or the project in view changes, while
// the list is up.
func TestAPageInTheListAsItChanges(t *testing.T) {
	h := pageWindow(t)
	h.press("ctrl+b", "s")
	i := slices.IndexFunc(h.m.paletteResults(), func(it palItem) bool { return it.label == "Forum · Winter reading" })
	for h.m.palette.sel != i {
		h.press("down")
	}
	h.listPages("forum")
	if it := h.picked(); it.label != "Forum · Winter reading" || it.tabID != "p-forum" {
		t.Fatalf("on %+v", it)
	}
	h.press("enter", "l")
	h.srv.none(t, protocol.TypeForum)
	h.wantBeside("opened meanwhile", "p-forum")

	h = pageWindow(t)
	h.press("ctrl+b", "s")
	i = slices.IndexFunc(h.m.paletteResults(), func(it palItem) bool { return it.label == "Forum · Winter reading" })
	for h.m.palette.sel != i {
		h.press("down")
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pageTabs(), Projects: pageProjects, Project: "q"})
	if it := h.picked(); it.label != "Forum · Winter reading" {
		t.Fatalf("the project in view changed, and it's on %+v", it)
	}
}

// A click lands as the button comes up, whatever has happened to the row since.
func TestAClickOnAPagesRowThatChangesUnderIt(t *testing.T) {
	h := pageWindow(t)
	r, _ := h.m.blockRect(BlockList)
	x, y := r.X+6, r.Y+rowY(t, h, "# Forum")
	posted := slices.Clone(pageProjects)
	posted[0].ForumLatest = &protocol.ForumPost{From: "1B1 Library cards", Text: "cards are done"}
	h.update(click(x, y))
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pageTabs(), Projects: posted, Project: "p"})
	h.update(release(x, y))
	h.srv.last(t, protocol.TypeForum)

	h = pageWindow(t)
	h.update(click(x, y))
	h.listPages("forum")
	h.update(release(x, y))
	if h.m.focused != "p-forum" {
		t.Errorf("it opened under the press, and the window is on %q", h.m.focused)
	}
}

func TestAPageAskedForAsTheServerRestarts(t *testing.T) {
	h := pageWindow(t)
	h.dropsForum()
	h.srv = newFake()
	h.update(reconnectedMsg{srv: h.srv})
	if h.m.notice != "The forum didn't open" {
		t.Errorf("notice %q", h.m.notice)
	}
	h.listPages()
	h.srv.take()
	h.dropsForum()
	h.pageOpens("forum")
	h.wantBeside("after the restart", "p-forum")
}

func TestAPageThatComesWithTheKeysInASideView(t *testing.T) {
	h := splitWithView(t)
	h.m.changeSplits(nil)
	h.m.putInPane(paneTab{kind: "notes"}, "a", layout.SideRight)
	ask := h.srv.last(t, protocol.TypeNotes)
	h.m.Focus(BlockSide)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: "n", Name: "notes", Kind: "notes"})})
	h.server(protocol.Message{Type: protocol.TypeNotes, ID: ask.ID, Tab: "n"})
	if h.m.splitWith("n") < 0 || h.m.shell.focus != BlockSide {
		t.Errorf("splits %v, the keys in block %v, notice %q", h.m.splits, h.m.shell.focus, h.m.notice)
	}
}

// Two projects of a repo have one board between them.
func TestARepoSharesItsBoard(t *testing.T) {
	h := pageWindow(t)
	projects := []protocol.ProjectInfo{pageProjects[0], {ID: "q", Name: "Garden", Repo: "/work/books"}}
	tabs := append(pageTabs(), protocol.TabInfo{ID: "q-board", Name: "board", Kind: "board", ProjectID: "q"})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
	h.press("ctrl+b", "s")
	var boards []string
	for _, it := range h.m.paletteResults() {
		if it.opens == "board" {
			boards = append(boards, it.label+" "+it.tabID)
		}
	}
	if !slices.Equal(boards, []string{"Board · Winter reading q-board"}) {
		t.Fatalf("listed %q", boards)
	}
	h.press("esc") // to normal mode, with the list still up
	if !h.m.paletteUp() || !h.m.palette.input.Normal() {
		t.Error("the first esc did more than leave insert mode")
	}
	h.press("esc")
	if h.m.OpenFloatNow() != nil {
		t.Fatal("the list is still up")
	}
	term := h.m.mainSplit().Term
	x, y := term.X+term.W-5, term.Y+term.H/2
	h.dragNamed("Board", x, y)
	h.update(release(x, y))
	if ask := h.srv.last(t, protocol.TypeBoard); ask.Project != "p" || ask.Tab != "q-board" || !ask.Stay {
		t.Errorf("asked for %+v", ask)
	}
	h.wantBeside("the shared board", "q-board")
	h.dragNamed("Board", x, y) // onto itself
	h.update(release(x, y))
	if h.m.notice != samePane {
		t.Errorf("onto itself: %q", h.m.notice)
	}
}

func TestAnUnopenedPageOfAProjectWithAMainAgent(t *testing.T) {
	h := pageWindow(t)
	h.m.projects = slices.Clone(h.m.projects) // other tests' too
	for _, main := range []string{"", "b"} {
		h.m.projects[0].Main = main
		if got := h.m.paneTabName(paneTab{kind: "forum", project: "p"}); got != "Forum · Winter reading" {
			t.Errorf("main %q: called %q", main, got)
		}
	}
}

// Search opens in place of Projects while the button is down on its row.
func TestAPressOnProjectsThatSearchOpensOver(t *testing.T) {
	h := pageWindow(t)
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: pageProjects, Project: "p",
		Tabs: append(pageTabs(), protocol.TabInfo{ID: "h", Name: "harness", Kind: "claude", Role: "harness"})})
	r, _ := h.m.blockRect(BlockProjects)
	h.update(click(r.X+6, r.Y+1))
	h.m.openSearch()
	if h.m.searching() == nil || h.m.shell.list.held == nil {
		t.Fatal("no search, or no press waiting")
	}
	h.update(release(r.X+6, r.Y+1))
	if h.m.focused != "a" || h.m.searching() == nil {
		t.Errorf("on %q, search %v", h.m.focused, h.m.searching())
	}
}

// A forum in a pane is on show, so its posts aren't new, wherever the keys are.
func TestAForumInAPaneIsSeen(t *testing.T) {
	news := func(h *harness, latest string, n int) {
		projects := slices.Clone(pageProjects)
		projects[0].ForumNew, projects[0].ForumLatest = n, &protocol.ForumPost{ID: latest}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pageTabs("forum"), Projects: projects, Project: "p"})
	}
	seen := func(h *harness, when string) {
		t.Helper()
		if msg := h.srv.last(t, protocol.TypeForumSeen); msg.Project != "p" || h.m.focused == "p-forum" {
			t.Errorf("%s: %+v, on %q", when, msg, h.m.focused)
		}
	}
	h := pageWindow(t)
	h.dropsForum()
	ask := h.srv.last(t, protocol.TypeForum)
	news(h, "p1", 3)
	h.srv.none(t, protocol.TypeForumSeen) // it isn't on show yet
	h.server(protocol.Message{Type: protocol.TypeForum, ID: ask.ID, Tab: "p-forum", Project: "p"})
	seen(h, "put in a pane")
	news(h, "p1", 0)
	news(h, "p2", 1)
	seen(h, "a post arrives")

	h.m.goToTab("b") // away from the split
	h.update(nil)
	news(h, "p2", 0)
	h.srv.take()
	news(h, "p3", 1)
	h.srv.none(t, protocol.TypeForumSeen)
	h.m.goToTab("a")
	h.update(nil)
	seen(h, "back in the split")
}
