package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// findProjectsNow and findTabsNow are W3 panel 4's: 2F1 Dashboard in
// Decisions revamp, with what must not be found beside it (a forum tab, a
// main agent and an archived project's session that all say dash).
func findProjectsNow() []protocol.ProjectInfo {
	return []protocol.ProjectInfo{
		{ID: "dec", Name: "Decisions revamp", Repo: "/src/inout", Main: "decm", Working: 1, NeedsYou: 1, Done: 1},
		{ID: "sd", Name: "Session policy", Ticket: "SD-616", Repo: "/src/control-plane", Working: 1},
		{ID: "old", Name: "Old dashboard", Archived: true},
	}
}

func findTabsNow() []protocol.TabInfo {
	return []protocol.TabInfo{
		{ID: "h", Name: "dash harness", Kind: "claude", Role: "harness"},
		{ID: "loose", Name: "scratch shell", Kind: "shell"},
		{ID: "decf", Name: "Dashboard forum", Kind: "forum", ProjectID: "dec"},
		{ID: "decm", Name: "dash main", Key: "main", Kind: "claude", ProjectID: "dec"},
		{ID: "5j1", Name: "5J1 Esc back", Key: "5J1", Title: "Esc back", Kind: "claude", ProjectID: "dec", State: "needs_you", Since: col1Now.Unix() - 120},
		{ID: "5k1", Name: "5K1 Text box", Key: "5K1", Title: "Text box", Kind: "claude", ProjectID: "dec", State: "working", RoleLabel: "Builder"},
		{ID: "2f1", Name: "2F1 Dashboard", Key: "2F1", Title: "Dashboard", Kind: "claude", ProjectID: "dec", State: "done", Record: &protocol.SessionRecord{
			Title: "Dashboard of decisions", Summary: "Every decision on one page", Now: "Writing up",
			Plan: []protocol.PlanStep{{Text: "Draw the dashboard", Status: "done"}, {Text: "Wire the keys"}}}},
		{ID: "sd1", Name: "1C Prompt", Key: "1C", Title: "Prompt", Kind: "claude", ProjectID: "sd", State: "working"},
		{ID: "old1", Name: "Old dashboard work", Kind: "claude", ProjectID: "old", Record: &protocol.SessionRecord{Title: "dashboard"}},
	}
}

func findPostsNow() []protocol.ProjectPost {
	return []protocol.ProjectPost{
		{Project: "sd", Post: protocol.ForumPost{ID: "p9", From: "1C Prompt", Text: "Cookies last a day"}},
		{Project: "dec", Post: protocol.ForumPost{ID: "p4", From: "2F1 Dashboard", Text: "The DASHBOARD reads the log\nand this line is never shown"}},
		{Project: "old", Post: protocol.ForumPost{ID: "p1", From: "A", Text: "old dashboard post"}},
	}
}

// findWindow is a 200×50 window on tab on, focus in the terminal.
func findWindow(t *testing.T, on string) *harness {
	t.Helper()
	return col1Window(t, findProjectsNow(), findTabsNow(), on)
}

// searchFrom is findWindow with / pressed in block from.
func searchFrom(t *testing.T, on string, from BlockID) *harness {
	t.Helper()
	h := findWindow(t, on)
	h.m.Focus(from)
	wantFocus(t, h, from, "focusing it")
	h.press("/")
	if h.m.searching() == nil {
		t.Fatalf("/ in block %d didn't open search:\n%s", from, h.plain())
	}
	h.srv.take()
	return h
}

// withPosts gives the open search the forum's posts.
func withPosts(h *harness, posts []protocol.ProjectPost) {
	b := h.m.searching()
	b.posts = posts
	b.search(h.m)
}

// found is the hits of group g, each as its row reads.
func found(hits [findGroups][]findHit, g findGroup) string {
	var out []string
	for _, h := range hits[g] {
		text := h.Text
		if h.Of != "" {
			text += " · " + h.Of
		}
		out = append(out, text)
	}
	return strings.Join(out, "|")
}

// onHit is the highlighted hit's text, "" for none.
func onHit(h *harness) string {
	b := h.m.searching()
	if b == nil || b.sel >= len(b.hits) {
		return ""
	}
	return b.hits[b.sel].Text
}

// searchRows is what the search block draws inside its border.
func searchRows(h *harness) []string {
	r, _ := h.m.blockRect(BlockProjects)
	var out []string
	for _, l := range strings.Split(h.plain(), "\n")[r.Y+1 : r.Y+r.H-1] {
		out = append(out, strings.TrimRight(ansi.Cut(l, r.X+1, r.X+r.W-1), " "))
	}
	return out
}

func TestFindProjects(t *testing.T) {
	h := findWindow(t, "5k1")
	for q, want := range map[string]string{
		"sd": "SD-616 Session policy", "sd616": "SD-616 Session policy", "policy": "SD-616 Session policy",
		"REVAMP": "Decisions revamp", "old": "",
	} {
		if got := found(h.m.findHits(q, nil), findProjects); got != want {
			t.Errorf("%q found projects %q, want %q", q, got, want)
		}
	}
}

// The palette's sessions: never a forum, main agent or harness, nor an
// archived project's.
func TestFindSessions(t *testing.T) {
	h := findWindow(t, "5k1")
	for q, want := range map[string]string{
		"dash": "2F1 Dashboard · Decisions revamp", "2f1": "2F1 Dashboard · Decisions revamp",
		"builder": "5K1 Text box · Decisions revamp", "prompt": "1C Prompt · SD-616", "scratch": "scratch shell · Top level",
	} {
		if got := found(h.m.findHits(q, nil), findSessions); got != want {
			t.Errorf("%q found sessions %q, want %q", q, got, want)
		}
	}
}

func TestFindForum(t *testing.T) {
	h := findWindow(t, "5k1")
	for q, want := range map[string]string{
		"dashboard": "The DASHBOARD reads the log · Decisions revamp",
		"never":     "The DASHBOARD reads the log · Decisions revamp", // further down the post
		"1c":        "Cookies last a day · SD-616",                    // who wrote it, by key
		"ckies":     "",                                               // scattered letters aren't a match in a post
	} {
		if got := found(h.m.findHits(q, findPostsNow()), findForum); got != want {
			t.Errorf("%q found posts %q, want %q", q, got, want)
		}
	}
}

func TestFindRecords(t *testing.T) {
	h := findWindow(t, "5k1")
	for q, want := range map[string]string{
		"dash": "Dashboard of decisions · 2F1|Draw the dashboard · 2F1", "one page": "Every decision on one page · 2F1",
		"writing": "Writing up · 2F1", "wire": "Wire the keys · 2F1", "wkeys": "",
	} {
		if got := found(h.m.findHits(q, nil), findRecords); got != want {
			t.Errorf("%q found records %q, want %q", q, got, want)
		}
	}
}

func TestFindEmptyQuery(t *testing.T) {
	h := findWindow(t, "5k1")
	for _, q := range []string{"", "  "} {
		for g, hits := range h.m.findHits(q, findPostsNow()) {
			if len(hits) > 0 {
				t.Errorf("%q found %v in group %d", q, hits, g)
			}
		}
	}
}

func TestSlashOpensSearch(t *testing.T) {
	for _, from := range []BlockID{BlockEverything, BlockProjects, BlockList, BlockSession} {
		h := searchFrom(t, "5k1", from)
		wantFocus(t, h, BlockProjects, "/")
		view := strings.Join(h.col1(), "\n")
		if !strings.Contains(view, "SEARCH") || strings.Contains(view, "PROJECTS") {
			t.Errorf("from %d column 1 isn't search:\n%s", from, view)
		}
		if !strings.Contains(view, "EVERYTHING") || !strings.Contains(view, "● 5J1 Esc back") {
			t.Errorf("from %d Everything isn't drawn above:\n%s", from, view)
		}
		if h.m.focusable(BlockEverything) {
			t.Errorf("from %d Everything can take focus while search is up", from)
		}
		if got := shellBarText(h); !strings.HasPrefix(got, "⏎ go · tab next group · esc clear") {
			t.Errorf("from %d the bar is %q", from, got)
		}
		r, _ := h.m.blockRect(BlockProjects)
		wantCell(t, screenOfView(h), "search's corner", r.X, r.Y, focusBorder, nil)
	}
}

func TestSearchTypeAndMove(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, findPostsNow())
	typeText(h, "dash")
	if got := onHit(h); got != "Dashboard" && got != "2F1 Dashboard" {
		t.Fatalf("typing put the highlight on %q", got)
	}
	want := []string{"The DASHBOARD reads the log", "Dashboard of decisions", "Draw the dashboard"}
	for i, k := range []string{"down", "ctrl+j", "ctrl+n"} {
		if h.press(k); onHit(h) != want[i] {
			t.Errorf("%s went to %q, want %q", k, onHit(h), want[i])
		}
	}
	if h.press("down"); onHit(h) != want[2] {
		t.Errorf("down past the end went to %q", onHit(h))
	}
	for i, k := range []string{"up", "ctrl+k", "ctrl+p"} {
		if h.press(k); onHit(h) != []string{want[1], want[0], "2F1 Dashboard"}[i] {
			t.Errorf("%s went to %q", k, onHit(h))
		}
	}
	// Every letter types, / and the lists' own keys among them.
	for _, k := range []string{"j", "q", "/", "1", "n", "g", "z", "a"} {
		h.press(k)
	}
	if got := h.m.searching().q.Value(); got != "dashjq/1ngza" {
		t.Errorf("the query is %q", got)
	}
	h.srv.none(t, protocol.TypeKey)
}

// A new query starts again at the first hit.
func TestSearchTypingGoesToTheFirstHit(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "das")
	h.press("down", "down")
	typeText(h, "h")
	if got := onHit(h); got != "2F1 Dashboard" {
		t.Errorf("typing left the highlight on %q", got)
	}
}

func TestSearchTabGroups(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, findPostsNow())
	typeText(h, "dash") // no projects
	for i, want := range []string{"The DASHBOARD reads the log", "Dashboard of decisions", "2F1 Dashboard"} {
		if h.press("tab"); onHit(h) != want {
			t.Errorf("tab %d went to %q, want %q", i+1, onHit(h), want)
		}
	}
	h.press("shift+tab", "down")
	if got := onHit(h); got != "Draw the dashboard" {
		t.Fatalf("shift+tab then down went to %q", got)
	}
	if h.press("shift+tab"); onHit(h) != "The DASHBOARD reads the log" {
		t.Errorf("shift+tab from inside a group went to %q", onHit(h))
	}
}

func TestSearchNoMatches(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "zzzz")
	want := []string{" / zzzz▏", " PROJECTS", " no matches", " SESSIONS", " no matches", " FORUM", " no matches", " RECORDS", " no matches", ""}
	if got := searchRows(h)[:len(want)]; !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	h.srv.take()
	h.press("enter", "down", "tab")
	wantFocus(t, h, BlockProjects, "enter on no matches")
	if h.m.searching() == nil || len(h.srv.take()) > 0 {
		t.Error("enter on no matches did something")
	}
}

// The word-delete and line keys edit the query as Claude's prompt does.
func TestSearchWordDelete(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "text box")
	h.press("alt+backspace")
	if got := h.m.searching().q.Value(); got != "text " {
		t.Fatalf("alt+backspace left %q", got)
	}
	if onHit(h) != "5K1 Text box" {
		t.Errorf("the results didn't follow: on %q", onHit(h))
	}
	h.press("super+backspace")
	if got := h.m.searching().q.Value(); got != "" || onHit(h) != "" {
		t.Errorf("cmd+backspace left %q, on %q", got, onHit(h))
	}
}

func TestSearchPaste(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	h.update(tea.PasteMsg{Content: "2f1\n"})
	if got := onHit(h); got != "2F1 Dashboard" {
		t.Errorf("a paste found %q", got)
	}
	h.srv.none(t, protocol.TypePaste)
}

// [ and ] jump between prompts in a scrolled-back tab; in the query they type.
func TestSearchBracketTypesWhileScrolledBack(t *testing.T) {
	h := findWindow(t, "5k1")
	tabs := findTabsNow()
	tabs[5].Prompts = []int{1, 5}
	h.tabs(findProjectsNow(), tabs, "5k1")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "5k1", Rows: 48, Full: true, History: 100, Lines: map[int]string{0: "x"}})
	h.m.Focus(BlockProjects)
	h.press("/")
	h.update(tea.MouseWheelMsg{X: 100, Y: 10, Button: tea.MouseWheelUp})
	if !h.m.scrolledBack() {
		t.Fatal("the tab isn't scrolled back")
	}
	h.press("[")
	if got := h.m.searching().q.Value(); got != "[" {
		t.Errorf("[ typed %q", got)
	}
}

// Rows narrower than their text end … and keep what's at their right.
func TestSearchLongRow(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, findPostsNow())
	typeText(h, "dash")
	rows := strings.Split(ansi.Strip(h.m.searching().View(h.m, 24, 20, true)), "\n")
	for _, r := range rows {
		if w := ansi.StringWidth(r); w != 24 {
			t.Errorf("row %q is %d wide", r, w)
		}
	}
	want := []string{" 2F1 Dashb… · Decisio… ✓", " The DASHBOA… · Decisio…", " Dashboard of dec… · 2F1"}
	for _, w := range want {
		if !slices.ContainsFunc(rows, func(r string) bool { return strings.TrimRight(r, " ") == w }) {
			t.Errorf("no row %q in\n%s", w, strings.Join(rows, "\n"))
		}
	}
}

// manyPosts is n posts in Decisions revamp that say dash.
func manyPosts(n int) []protocol.ProjectPost {
	var out []protocol.ProjectPost
	for i := range n {
		id := "n" + strings.Repeat("i", i)
		out = append(out, protocol.ProjectPost{Project: "dec", Post: protocol.ForumPost{ID: id, From: "A", Text: "dash " + id}})
	}
	return out
}

// With more hits than rows every group still shows, the long one cut to
// its share until the highlight is in it.
func TestSearchGroupsShareTheSpace(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, manyPosts(60))
	typeText(h, "dash")
	rows := strings.Join(searchRows(h), "\n")
	if !strings.Contains(rows, "RECORDS\n Dashboard of decisions · 2F1") || !strings.Contains(rows, " more\n") {
		t.Fatalf("RECORDS isn't in sight under a long FORUM:\n%s", rows)
	}
	h.press("tab") // into FORUM, which opens out
	for range 59 {
		h.press("down")
	}
	last := manyPosts(60)[59].Post.Text
	if onHit(h) != last {
		t.Fatalf("the highlight is on %q", onHit(h))
	}
	if rows := searchRows(h); !slices.ContainsFunc(rows, func(r string) bool { return strings.HasPrefix(r, " dash niiiiii") }) || strings.Contains(strings.Join(rows, "\n"), " more") {
		t.Errorf("the highlighted row isn't in sight:\n%s", strings.Join(rows, "\n"))
	}
	h.press("down")
	if onHit(h) != "Dashboard of decisions" {
		t.Errorf("down from the last post went to %q", onHit(h))
	}
}

func TestLookSearchResults(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, findPostsNow())
	typeText(h, "dash")
	h.answer()
	golden(t, h, "search-results")
}

func TestLookSearchEmpty(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	golden(t, h, "search-empty")
}

// wantScreen checks the project and session the screen is on.
func wantScreen(t *testing.T, h *harness, after string, want Selection) {
	t.Helper()
	if got := h.m.Selection(); got != want {
		t.Fatalf("after %s the screen is on %+v, want %+v", after, got, want)
	}
}

func inDec(tab string) Selection { return Selection{Project: "dec", Tab: tab} }

// The screen follows the highlight, and focus stays in search.
func TestSearchFollows(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, findPostsNow())
	typeText(h, "prompt") // a session in another project
	h.answer()
	wantScreen(t, h, "typing prompt", Selection{Project: "sd", Tab: "sd1"})
	wantFocus(t, h, BlockProjects, "following")
	h.press("super+backspace")
	typeText(h, "dash")
	h.answer()
	wantScreen(t, h, "typing dash", inDec("2f1"))
	h.press("super+backspace")
	typeText(h, "cookies") // a post
	h.answer()
	wantScreen(t, h, "landing on a post", Selection{Project: "sd", Tab: "sd1"})
	h.press("super+backspace")
	typeText(h, "revamp")
	h.answer()
	if got := h.m.Selection().Project; got != "dec" {
		t.Fatalf("landing on a project went to %q", got)
	}
	wantFocus(t, h, BlockProjects, "following")
	if h.m.searching() == nil {
		t.Fatal("following closed search")
	}
}

func TestSearchOpenHitSendsNothing(t *testing.T) {
	h := searchFrom(t, "2f1", BlockProjects)
	withPosts(h, findPostsNow())
	typeText(h, "dash")             // 2F1, already open
	h.press("down", "down", "down") // a post in its project, then two lines of its record
	if sent := h.srv.take(); len(sent) > 0 {
		t.Errorf("landing on what's open sent %+v", sent)
	}
	wantScreen(t, h, "moving", inDec("2f1"))
}

// Quicker than the server's answers: back on what was open, the window
// asks for it again, as what it last asked for is somewhere else.
func TestSearchFollowsFasterThanTheServer(t *testing.T) {
	projects := append(findProjectsNow(), protocol.ProjectInfo{ID: "empty", Name: "Text empty"})
	h := col1Window(t, projects, findTabsNow(), "5k1")
	h.m.Focus(BlockProjects)
	h.press("/")
	typeText(h, "text") // the empty project, then 5K1
	if msg := h.srv.last(t, protocol.TypeProject); msg.Project != "empty" {
		t.Fatalf("asked for project %q", msg.Project)
	}
	h.press("down") // 5K1, which the terminal still shows
	if msg := h.srv.last(t, protocol.TypeShow); msg.Focused != "5k1" {
		t.Fatalf("asked for %q", msg.Focused)
	}
	h.press("down", "up")
	h.srv.none(t, protocol.TypeShow)
}

// From Everything picked, following goes to the hit's own project, so
// column 2 shows what is round it.
func TestSearchFollowsFromEverything(t *testing.T) {
	h := findWindow(t, "2f1")
	h.m.SelectEverything()
	h.m.Focus(BlockEverything)
	h.press("/")
	h.srv.take()
	typeText(h, "dash")
	wantScreen(t, h, "typing", inDec("2f1"))
	if sent := h.srv.take(); len(sent) > 0 {
		t.Errorf("the open session sent %+v", sent)
	}
}

func TestSearchEnterSession(t *testing.T) {
	for _, downs := range []int{0, 1} { // the session, then a line of its record
		h := searchFrom(t, "5k1", BlockList)
		typeText(h, "dash")
		for range downs {
			h.press("down")
		}
		h.press("enter")
		h.answer()
		if h.m.searching() != nil || !strings.Contains(h.plain(), "PROJECTS") {
			t.Fatalf("enter left search up:\n%s", h.plain())
		}
		wantFocus(t, h, BlockTerminal, "enter on a session")
		wantScreen(t, h, "enter", inDec("2f1"))
	}
}

func TestSearchEnterProject(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "sd616")
	h.press("enter")
	h.answer()
	wantFocus(t, h, BlockList, "enter on a project")
	wantScreen(t, h, "enter", Selection{Project: "sd", Tab: "sd1"})
	if h.m.searching() != nil {
		t.Error("search is still up")
	}
}

func TestSearchEnterForum(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, findPostsNow())
	typeText(h, "cookies")
	h.srv.take()
	h.press("enter")
	if msg := h.srv.last(t, protocol.TypeForum); msg.Project != "sd" {
		t.Fatalf("enter on a post asked for %q's forum", msg.Project)
	}
	wantFocus(t, h, BlockTerminal, "enter on a post")
	if h.m.searching() != nil {
		t.Error("search is still up")
	}
}

// Esc puts back the session, the block and, in column 1, the row.
func TestSearchEscRestores(t *testing.T) {
	for _, from := range []BlockID{BlockEverything, BlockProjects, BlockList, BlockSession} {
		h := searchFrom(t, "5k1", from)
		typeText(h, "prompt")
		h.answer()
		wantScreen(t, h, "typing", Selection{Project: "sd", Tab: "sd1"})
		h.press("esc")
		wantFocus(t, h, from, "esc")
		h.plain() // drawn before the server has answered
		h.answer()
		wantScreen(t, h, "esc", inDec("5k1"))
		if h.m.searching() != nil || !strings.Contains(h.plain(), "PROJECTS") {
			t.Fatalf("esc left search up:\n%s", h.plain())
		}
		switch from {
		case BlockEverything:
			if got := h.m.shell.everything.list.key; got != allProjectsRow {
				t.Errorf("the cursor came back on %q", got)
			}
		case BlockProjects:
			if got := cursorLabel(h); got != "Decisions revamp" {
				t.Errorf("the cursor came back on %q", got)
			}
		case BlockList:
			if got := h.m.shell.list.list.key; got != tabRow("5k1") {
				t.Errorf("column 2's cursor came back on %q", got)
			}
		}
	}
}

// Esc goes back to the row of column 1 it was on, though not the open
// project's.
func TestSearchEscKeepsTheRow(t *testing.T) {
	h := findWindow(t, "5k1")
	h.m.Focus(BlockProjects)
	h.press("G") // Archived
	h.press("/")
	typeText(h, "prompt")
	h.answer()
	h.press("esc")
	h.answer()
	if got := cursorLabel(h); got != "Archived (1)" {
		t.Errorf("the cursor came back on %q", got)
	}
}

func TestSearchEscAfterNothingMoved(t *testing.T) {
	h := searchFrom(t, "5k1", BlockList)
	typeText(h, "zzzz")
	h.press("esc")
	if sent := h.srv.take(); len(sent) > 0 {
		t.Errorf("esc with nowhere to go back from sent %+v", sent)
	}
	wantFocus(t, h, BlockList, "esc")
}

func TestSearchEscBackToEverything(t *testing.T) {
	h := findWindow(t, "5k1")
	h.m.SelectEverything()
	for _, from := range []BlockID{BlockEverything, BlockList} {
		h.m.Focus(from)
		h.press("/")
		typeText(h, "prompt")
		h.answer()
		h.press("esc")
		h.answer()
		wantFocus(t, h, from, "esc")
		wantScreen(t, h, "esc", Selection{Scope: ScopeEverything, Project: "dec", Tab: "5k1"})
	}
}

// A project with no sessions has nothing open to go back to but itself,
// and a session that has closed since goes back to its project.
func TestSearchEscWithoutASession(t *testing.T) {
	projects := append(findProjectsNow(), protocol.ProjectInfo{ID: "empty", Name: "Empty one"})
	h := col1Window(t, projects, findTabsNow(), "5k1")
	h.m.SelectProject("empty")
	h.answer()
	h.m.Focus(BlockProjects)
	h.press("/")
	typeText(h, "prompt")
	h.answer()
	h.press("esc")
	h.answer()
	wantScreen(t, h, "esc", Selection{Project: "empty"})

	h = searchFrom(t, "5k1", BlockProjects)
	typeText(h, "prompt")
	h.answer()
	tabs := slices.DeleteFunc(findTabsNow(), func(t protocol.TabInfo) bool { return t.ID == "5k1" })
	h.tabs(findProjectsNow(), tabs, "sd1")
	h.press("esc")
	h.answer()
	if got := h.m.Selection().Project; got != "dec" {
		t.Errorf("esc with its session gone went to %q", got)
	}
}

// Leaving search any way but esc closes it where the screen is.
func TestSearchClosesWhenFocusLeaves(t *testing.T) {
	list := func(h *harness) { r, _ := h.m.blockRect(BlockSession); h.clicked(r.X+2, r.Y+2) }
	term := func(h *harness) { r := termRect(h); h.clicked(r.X+5, r.Y+5) }
	for _, c := range []struct {
		name  string
		leave func(h *harness)
		focus BlockID
		tab   string
	}{
		{"ctrl+shift+l", func(h *harness) { h.press("ctrl+shift+l") }, BlockList, "sd1"},
		{"ctrl+shift+b", func(h *harness) { h.press("ctrl+shift+b") }, BlockList, "sd1"},
		{"a click in the Session block", list, BlockSession, "sd1"},
		{"a click in the terminal", term, BlockTerminal, "sd1"},
		{"ctrl+shift+g", func(h *harness) { h.press("ctrl+shift+g") }, BlockTerminal, "5j1"},
		{"zoom", func(h *harness) { h.press("ctrl+b", "z") }, BlockTerminal, "sd1"},
		{"a narrow window", func(h *harness) { h.update(tea.WindowSizeMsg{Width: 100, Height: 40}) }, BlockTerminal, "sd1"},
	} {
		h := searchFrom(t, "5k1", BlockProjects)
		typeText(h, "prompt")
		h.answer()
		c.leave(h)
		h.answer()
		if h.m.searching() != nil {
			t.Errorf("%s left search up", c.name)
			continue
		}
		wantFocus(t, h, c.focus, c.name)
		if got := h.m.Selection().Tab; got != c.tab {
			t.Errorf("%s: the screen is on %q, want %q", c.name, got, c.tab)
		}
	}
}

// Everything can't take focus while search is up, by key or by click.
func TestSearchStaysUnderEverything(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	h.press("ctrl+shift+k")
	x, y := at(t, h, "● 5J1 Esc back")
	h.clicked(x, y)
	wantFocus(t, h, BlockProjects, "going for Everything")
	if h.m.searching() == nil {
		t.Error("search closed")
	}
}

// A float over search isn't leaving it.
func TestSearchStaysUnderAFloat(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "dash")
	h.press("ctrl+alt+p")
	if h.m.searching() == nil {
		t.Fatal("the palette closed search")
	}
	// Its hit goes while the palette is up: the palette stays.
	tabs := slices.DeleteFunc(findTabsNow(), func(t protocol.TabInfo) bool { return t.ID == "2f1" })
	tabs = append(tabs, protocol.TabInfo{ID: "new", Name: "dash two", Kind: "claude", ProjectID: "sd"})
	h.tabs(findProjectsNow(), tabs, "5k1")
	if !h.m.paletteUp() {
		t.Fatal("a tabs message closed the palette")
	}
	h.press("esc", "esc") // out of its query's typing, then closed
	if h.m.paletteUp() {
		t.Fatal("the palette is still up")
	}
	wantFocus(t, h, BlockProjects, "closing the palette")
	typeText(h, "x")
	if b := h.m.searching(); b == nil || b.q.Value() != "dashx" {
		t.Fatalf("search isn't as it was: %+v", b)
	}
	// Going somewhere from the palette is leaving.
	h.press("ctrl+alt+p")
	typeText(h, "text box")
	h.press("enter")
	if h.m.searching() != nil {
		t.Error("the palette went to a session and left search up")
	}
	wantFocus(t, h, BlockTerminal, "the palette's enter")
}

func TestSearchClosesForThePalettesForum(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	h.press("ctrl+alt+p")
	typeText(h, "open sd-616's forum")
	h.press("enter")
	h.srv.last(t, protocol.TypeForum)
	if h.m.searching() != nil {
		t.Error("search is still up over the forum")
	}
}

func TestSearchTabsMessageKeepsSelection(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "dash")
	h.press("down", "down") // the second line of 2F1's record
	h.answer()
	// Another session above it, saying dash too.
	tabs := append(findTabsNow(), protocol.TabInfo{ID: "new", Name: "dash", Kind: "claude", ProjectID: "dec", State: "working"})
	h.tabs(findProjectsNow(), tabs, "2f1")
	if got := onHit(h); got != "Draw the dashboard" {
		t.Fatalf("a tabs message moved the highlight to %q", got)
	}
	// Its line changes: another of the same session's.
	tabs = findTabsNow()
	tabs[6].Record.Plan = nil
	h.tabs(findProjectsNow(), tabs, "2f1")
	if got := onHit(h); got != "Dashboard of decisions" {
		t.Fatalf("with its line gone the highlight is on %q", got)
	}
	// The session goes: the first hit, and the screen follows.
	tabs = append(slices.Delete(findTabsNow(), 6, 7), protocol.TabInfo{ID: "new", Name: "dash two", Kind: "claude", ProjectID: "sd"})
	h.tabs(findProjectsNow(), tabs, "5k1")
	if got := onHit(h); got != "dash two" || h.m.focused != "new" {
		t.Fatalf("with its session gone the highlight is on %q and the screen on %q", got, h.m.focused)
	}
}

func TestSearchClickRow(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "dash")
	for _, text := range []string{"RECORDS", "no matches"} {
		x, y := at(t, h, text)
		h.clicked(x, y)
		if h.m.searching() == nil {
			t.Fatalf("a click on %s closed search", text)
		}
	}
	x, y := at(t, h, "Draw the dashboard")
	h.clicked(x, y)
	h.answer()
	if h.m.searching() != nil {
		t.Fatal("a click on a hit left search up")
	}
	wantFocus(t, h, BlockTerminal, "a click on a line of a record")
	wantScreen(t, h, "the click", inDec("2f1"))
}

// A click on "+ n more" opens its group out, on the first one hidden.
func TestSearchClickMore(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, manyPosts(60))
	typeText(h, "dash")
	shown := strings.Count(strings.Join(searchRows(h), "\n"), " dash n")
	x, y := at(t, h, " more")
	h.clicked(x, y)
	if got := onHit(h); got != manyPosts(60)[shown].Post.Text {
		t.Errorf("a click on more went to %q", got)
	}
}

func TestSearchClickQuery(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "dash")
	x, y := at(t, h, "/ dash")
	h.clicked(x+3, y) // the a
	typeText(h, "X")
	if got := h.m.searching().q.Value(); got != "dXash" {
		t.Errorf("typing after a click gave %q", got)
	}
}

func TestSearchWheel(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, manyPosts(60))
	typeText(h, "dash")
	h.press("tab")
	before := searchRows(h)
	was := onHit(h)
	r, _ := h.m.blockRect(BlockProjects)
	h.update(tea.MouseWheelMsg{X: r.X + 3, Y: r.Y + 5, Button: tea.MouseWheelDown})
	after := searchRows(h)
	if after[1] != before[1+wheelLines] || after[0] != before[0] || onHit(h) != was {
		t.Errorf("the wheel gave\n%s\nfrom\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
	}
	for range 100 {
		h.update(tea.MouseWheelMsg{X: r.X + 3, Y: r.Y + 5, Button: tea.MouseWheelDown})
	}
	if rows := searchRows(h); rows[len(rows)-1] != " Draw the dashboard · 2F1" {
		t.Errorf("the wheel's end is %q", rows[len(rows)-1])
	}
	for range 100 {
		h.update(tea.MouseWheelMsg{X: r.X + 3, Y: r.Y + 5, Button: tea.MouseWheelUp})
	}
	if rows := searchRows(h); rows[1] != " PROJECTS" {
		t.Errorf("the wheel's top is %q", rows[1])
	}
}

// A project made just before / opens when it comes, but not from under
// what's being typed.
func TestSearchKeepsKeysWhenAProjectComes(t *testing.T) {
	h := findWindow(t, "5k1")
	h.m.Focus(BlockProjects)
	h.press("n")
	typeText(h, "Fresh")
	h.press("enter")
	h.m.Focus(BlockList)
	h.press("/")
	tabs := append(findTabsNow(), protocol.TabInfo{ID: "fm", Name: "main", Key: "main", Kind: "claude", ProjectID: "fresh"})
	projects := append(findProjectsNow(), protocol.ProjectInfo{ID: "fresh", Name: "Fresh", Main: "fm"})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "fresh"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "fm", Focused: "fm", Rows: 48})
	wantFocus(t, h, BlockProjects, "the project coming")
	if h.m.searching() == nil {
		t.Error("the project coming closed search")
	}
}

// Opening search asks for every forum post, once.
func TestSearchAsksForumAll(t *testing.T) {
	h := findWindow(t, "5k1")
	h.m.Focus(BlockList)
	h.srv.take()
	h.press("/")
	typeText(h, "da")
	n := 0
	for _, msg := range h.srv.take() {
		if msg.Type == protocol.TypeForumAll {
			n++
		}
	}
	if n != 1 {
		t.Errorf("asked for the posts %d times, want once", n)
	}
}

// The posts come after typing has started: they join the results, the
// highlight staying where it is, or going to the first when there was none.
func TestSearchForumAllRefreshes(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "dash")
	h.press("down")
	h.server(protocol.Message{Type: protocol.TypeForumAll, ForumAll: findPostsNow()})
	if got := strings.Join(searchRows(h), "\n"); !strings.Contains(got, "FORUM\n The DASHBOARD rea") {
		t.Fatalf("the post isn't in the results:\n%s", got)
	}
	if got := onHit(h); got != "Dashboard of decisions" {
		t.Errorf("the reply moved the highlight to %q", got)
	}

	h = searchFrom(t, "5k1", BlockProjects)
	typeText(h, "cookies")
	h.server(protocol.Message{Type: protocol.TypeForumAll, ForumAll: findPostsNow()})
	if got := onHit(h); got != "Cookies last a day" {
		t.Fatalf("the highlight is on %q", got)
	}
	if h.m.focused != "sd1" {
		t.Errorf("the screen is on %q, not the post's project", h.m.focused)
	}
	h.press("esc")
	h.server(protocol.Message{Type: protocol.TypeForumAll, ForumAll: findPostsNow()}) // late: nothing to do
	wantFocus(t, h, BlockProjects, "a reply after search closed")
}

// A reply lost with the connection is asked for again.
func TestSearchAsksAgainAfterReconnecting(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	h.update(serverGoneMsg{h.m.gen})
	srv := newFake()
	h.update(reconnectedMsg{srv})
	srv.last(t, protocol.TypeForumAll)
}
