package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// findProjectsNow and findTabsNow are W3 panel 4's: 2F1 Dashboard in
// Decisions revamp, with what must not be found beside it (a forum tab, a
// main agent and an archived project's session that all say dash).
func findProjectsNow() []protocol.ProjectInfo {
	return []protocol.ProjectInfo{
		{ID: "dec", Name: "Decisions revamp", Repo: "/src/inout", Main: "decm", Working: 1, NeedsYou: 1, Done: 1},
		{ID: "sd", Name: "Picnic weekend", Ticket: "AB-642", Repo: "/src/kitchen-timer", Working: 1},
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
		{ID: "ab1", Name: "1C Prompt", Key: "1C", Title: "Prompt", Kind: "claude", ProjectID: "sd", State: "working"},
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
	b.posts = findPosts(posts)
	b.search(h.m)
}

// searchFor types text in the open search and lets the pause after it run
// out, so the screen follows.
func searchFor(h *harness, text string) {
	typeText(h, text)
	h.paused()
}

// paused is the tick after the last edit to the query coming.
func (h *harness) paused() {
	b := h.m.searching()
	h.update(searchFollowMsg{b, b.edits})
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
		"ab": "AB-642 Picnic weekend", "ab642": "AB-642 Picnic weekend", "picnic": "AB-642 Picnic weekend",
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
		"builder": "5K1 Text box · Decisions revamp", "prompt": "1C Prompt · AB-642", "scratch": "scratch shell · Top level",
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
		"1c":        "Cookies last a day · AB-642",                    // who wrote it, by key
		"ckies":     "",                                               // scattered letters aren't a match in a post
	} {
		if got := found(h.m.findHits(q, findPosts(findPostsNow())), findForum); got != want {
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
		for g, hits := range h.m.findHits(q, findPosts(findPostsNow())) {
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
		if got := shellBarText(h); !strings.HasPrefix(got, "⏎ go to it · tab next group · ↑/↓ move · esc cancel") {
			t.Errorf("from %d the bar is %q", from, got)
		}
		r, _ := h.m.blockRect(BlockProjects)
		wantCell(t, screenOfView(h), "search's corner", r.X, r.Y, focusBorder, nil)
	}
}

func TestSearchTypeAndMove(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, findPostsNow())
	searchFor(h, "dash")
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
	searchFor(h, "das")
	h.press("down", "down")
	searchFor(h, "h")
	if got := onHit(h); got != "2F1 Dashboard" {
		t.Errorf("typing left the highlight on %q", got)
	}
}

func TestSearchTabGroups(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, findPostsNow())
	searchFor(h, "dash") // no projects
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
	searchFor(h, "zzzz")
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
	searchFor(h, "text box")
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
	searchFor(h, "dash")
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
	searchFor(h, "dash")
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
	searchFor(h, "dash")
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
	searchFor(h, "prompt") // a session in another project
	h.answer()
	wantScreen(t, h, "typing prompt", Selection{Project: "sd", Tab: "ab1"})
	wantFocus(t, h, BlockProjects, "following")
	h.press("super+backspace")
	searchFor(h, "dash")
	h.answer()
	wantScreen(t, h, "typing dash", inDec("2f1"))
	h.press("super+backspace")
	searchFor(h, "cookies") // a post
	h.answer()
	wantScreen(t, h, "landing on a post", Selection{Project: "sd", Tab: "ab1"})
	h.press("super+backspace")
	searchFor(h, "revamp")
	h.answer()
	if got := h.m.Selection().Project; got != "dec" {
		t.Fatalf("landing on a project went to %q", got)
	}
	h.press("super+backspace")
	searchFor(h, "e") // Esc back, then others; posts in both projects
	h.press("tab")
	first, _ := h.m.searching().hit()
	h.answer()
	if got := h.m.Selection().Tab; first.Group != findSessions || got != first.Tab {
		t.Fatalf("tab onto %+v left the screen on %q", first, got)
	}
	h.press("down")
	second, _ := h.m.searching().hit()
	h.answer()
	if got := h.m.Selection().Tab; second.Tab == first.Tab || got != second.Tab {
		t.Fatalf("down onto %+v left the screen on %q", second, got)
	}
	wantFocus(t, h, BlockProjects, "following")
	if h.m.searching() == nil {
		t.Fatal("following closed search")
	}
}

func TestSearchOpenHitSendsNothing(t *testing.T) {
	h := searchFrom(t, "2f1", BlockProjects)
	withPosts(h, findPostsNow())
	searchFor(h, "dash")            // 2F1, already open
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
	searchFor(h, "text") // the empty project, then 5K1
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
	searchFor(h, "dash")
	wantScreen(t, h, "typing", inDec("2f1"))
	if sent := h.srv.take(); len(sent) > 0 {
		t.Errorf("the open session sent %+v", sent)
	}
}

func TestSearchEnterSession(t *testing.T) {
	for _, downs := range []int{0, 1} { // the session, then a line of its record
		h := searchFrom(t, "5k1", BlockList)
		searchFor(h, "dash")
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
	searchFor(h, "ab642")
	h.press("enter")
	h.answer()
	wantFocus(t, h, BlockTerminal, "enter on a project")
	wantScreen(t, h, "enter", Selection{Project: "sd", Tab: "ab1"})
	if h.m.searching() != nil {
		t.Error("search is still up")
	}
}

func TestSearchEnterForum(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, findPostsNow())
	searchFor(h, "cookies")
	h.srv.take()
	h.press("enter")
	sent := h.srv.take()
	for _, typ := range []string{protocol.TypeForumAt, protocol.TypeForum} {
		i := slices.IndexFunc(sent, func(m protocol.Message) bool { return m.Type == typ })
		if i < 0 || sent[i].Project != "sd" || typ == protocol.TypeForumAt && sent[i].Text != "p9" {
			t.Fatalf("enter on a post didn't send %s for it: %+v", typ, sent)
		}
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
		searchFor(h, "prompt")
		h.answer()
		wantScreen(t, h, "typing", Selection{Project: "sd", Tab: "ab1"})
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
			if r, _ := h.m.shell.list.row(h.m.shell.list.rows(h.m)); r.Tab != "5k1" {
				t.Errorf("column 2's cursor came back on %+v", r)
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
	searchFor(h, "prompt")
	h.answer()
	h.press("esc")
	h.answer()
	if got := cursorLabel(h); got != "Archived (1)" {
		t.Errorf("the cursor came back on %q", got)
	}
}

func TestSearchEscAfterNothingMoved(t *testing.T) {
	h := searchFrom(t, "5k1", BlockList)
	searchFor(h, "zzzz")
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
		searchFor(h, "prompt")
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
	searchFor(h, "prompt")
	h.answer()
	h.press("esc")
	h.answer()
	wantScreen(t, h, "esc", Selection{Project: "empty"})

	h = searchFrom(t, "5k1", BlockProjects)
	searchFor(h, "prompt")
	h.answer()
	tabs := slices.DeleteFunc(findTabsNow(), func(t protocol.TabInfo) bool { return t.ID == "5k1" })
	h.tabs(findProjectsNow(), tabs, "ab1")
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
		{"ctrl+shift+l", func(h *harness) { h.press("ctrl+shift+l") }, BlockList, "ab1"},
		{"ctrl+shift+b", func(h *harness) { h.press("ctrl+shift+b") }, BlockList, "ab1"},
		{"a click in the Session block", list, BlockSession, "ab1"},
		{"a click in the terminal", term, BlockTerminal, "ab1"},
		{"ctrl+shift+g", func(h *harness) { h.press("ctrl+shift+g") }, BlockTerminal, "5j1"},
		{"zoom", func(h *harness) { h.press("ctrl+b", "z") }, BlockTerminal, "ab1"},
		{"a narrow window", func(h *harness) { h.update(tea.WindowSizeMsg{Width: 100, Height: 40}) }, BlockTerminal, "ab1"},
	} {
		h := searchFrom(t, "5k1", BlockProjects)
		searchFor(h, "prompt")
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

// The focus keys can't reach Everything while search is up. A click on it
// closes search and does what it always does.
func TestSearchClickEverything(t *testing.T) {
	open := func() *harness {
		h := searchFrom(t, "5k1", BlockProjects)
		searchFor(h, "prompt")
		h.answer()
		return h
	}
	h := open()
	h.press("ctrl+shift+k")
	wantFocus(t, h, BlockProjects, "ctrl+shift+k")
	if h.m.searching() == nil {
		t.Fatal("ctrl+shift+k closed search")
	}
	x, y := at(t, h, "● 5J1 Esc back")
	h.clicked(x, y)
	h.answer()
	if h.m.searching() != nil {
		t.Error("a click on a waiting session left search up")
	}
	wantFocus(t, h, BlockTerminal, "a click on a waiting session")
	wantScreen(t, h, "the click", inDec("5j1"))

	h = open()
	x, y = at(t, h, "All projects")
	h.clicked(x, y)
	if h.m.searching() != nil {
		t.Error("a click on All projects left search up")
	}
	wantFocus(t, h, BlockList, "a click on All projects")
	wantScreen(t, h, "the click", Selection{Scope: ScopeEverything, Project: "sd", Tab: "ab1"})

	h = open()
	x, y = at(t, h, "EVERYTHING")
	h.clicked(x, y) // its border only takes focus
	if h.m.searching() != nil {
		t.Error("a click on Everything's title left search up")
	}
	wantFocus(t, h, BlockEverything, "a click on its title")
	wantScreen(t, h, "the click", Selection{Project: "sd", Tab: "ab1"})
}

// A float over search isn't leaving it.
func TestSearchStaysUnderAFloat(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	searchFor(h, "dash")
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
	searchFor(h, "x")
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
	typeText(h, "open ab-642's forum")
	h.press("enter")
	h.srv.last(t, protocol.TypeForum)
	if h.m.searching() != nil {
		t.Error("search is still up over the forum")
	}
}

func TestSearchTabsMessageKeepsSelection(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	searchFor(h, "dash")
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
	// The session goes: the first hit, the screen left to the server.
	tabs = append(slices.Delete(findTabsNow(), 6, 7), protocol.TabInfo{ID: "new", Name: "dash two", Kind: "claude", ProjectID: "sd"})
	h.tabs(findProjectsNow(), tabs, "5k1")
	if got := onHit(h); got != "dash two" || h.m.focused == "new" {
		t.Fatalf("with its session gone the highlight is on %q and the screen on %q", got, h.m.focused)
	}
	h.press("enter")
	if h.m.focused != "new" {
		t.Errorf("enter went to %q", h.m.focused)
	}
}

func TestSearchClickRow(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	searchFor(h, "dash")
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
	searchFor(h, "dash")
	shown := strings.Count(strings.Join(searchRows(h), "\n"), " dash n")
	x, y := at(t, h, " more")
	h.clicked(x, y)
	if got := onHit(h); got != manyPosts(60)[shown].Post.Text {
		t.Errorf("a click on more went to %q", got)
	}
}

func TestSearchClickQuery(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	searchFor(h, "dash")
	x, y := at(t, h, "/ dash")
	h.clicked(x+3, y) // the a
	searchFor(h, "X")
	if got := h.m.searching().q.Value(); got != "dXash" {
		t.Errorf("typing after a click gave %q", got)
	}
}

func TestSearchWheel(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, manyPosts(60))
	searchFor(h, "dash")
	h.press("tab")
	before := searchRows(h)
	was := onHit(h)
	r, _ := h.m.blockRect(BlockProjects)
	h.update(tea.MouseWheelMsg{X: r.X + 3, Y: r.Y + 5, Button: tea.MouseWheelDown})
	after := searchRows(h)
	if after[1] != before[1+wheelstep.Lines()] || after[0] != before[0] || onHit(h) != was {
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
	searchFor(h, "da")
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
	searchFor(h, "dash")
	h.press("down")
	h.server(protocol.Message{Type: protocol.TypeForumAll, ForumAll: findPostsNow()})
	if got := strings.Join(searchRows(h), "\n"); !strings.Contains(got, "FORUM\n The DASHBOARD rea") {
		t.Fatalf("the post isn't in the results:\n%s", got)
	}
	if got := onHit(h); got != "Dashboard of decisions" {
		t.Errorf("the reply moved the highlight to %q", got)
	}

	h = searchFrom(t, "5k1", BlockProjects)
	searchFor(h, "cookies")
	h.server(protocol.Message{Type: protocol.TypeForumAll, ForumAll: findPostsNow()})
	if got := onHit(h); got != "Cookies last a day" {
		t.Fatalf("the highlight is on %q", got)
	}
	if h.m.focused != "ab1" {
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

// A tabs message never moves the screen, whatever it does to the results.
func TestSearchTabsMessageNeverMovesTheScreen(t *testing.T) {
	still := func(h *harness, what, hit, tab string) {
		t.Helper()
		if got := onHit(h); got != hit {
			t.Errorf("%s: the highlight is on %q, want %q", what, got, hit)
		}
		if sent := h.srv.take(); len(sent) > 0 || h.m.focused != tab {
			t.Errorf("%s: the screen is on %q, and sent %+v", what, h.m.focused, sent)
		}
	}
	// The line it's on changes, with another session's hit above.
	h := searchFrom(t, "5k1", BlockProjects)
	other := protocol.TabInfo{ID: "new", Name: "dash dash", Kind: "claude", ProjectID: "dec", State: "working"}
	tabs := append(findTabsNow(), other)
	tabs[6].Record = &protocol.SessionRecord{Now: "dash work"}
	h.tabs(findProjectsNow(), tabs, "5k1")
	searchFor(h, "dash")
	h.press("tab")
	h.answer()
	if onHit(h) != "dash work" {
		t.Fatalf("on %q", onHit(h))
	}
	tabs = slices.Clone(tabs)
	tabs[6].Record = &protocol.SessionRecord{Now: "other"}
	h.tabs(findProjectsNow(), tabs, "2f1")
	still(h, "the line went", "2F1 Dashboard", "2f1")

	// Nothing of it matches any more.
	h = searchFrom(t, "5k1", BlockProjects)
	tabs = findTabsNow()
	tabs[7].Record = &protocol.SessionRecord{Now: "writing the prompt"}
	h.tabs(findProjectsNow(), tabs, "5k1")
	searchFor(h, "writing")
	h.answer()
	tabs = slices.Clone(tabs)
	tabs[6].Record = &protocol.SessionRecord{Now: "Testing"}
	h.tabs(findProjectsNow(), tabs, "2f1")
	still(h, "it stopped matching", "writing the prompt", "2f1")

	// No hits, then one.
	h = searchFrom(t, "5k1", BlockProjects)
	searchFor(h, "lint")
	tabs = findTabsNow()
	tabs[7].Record = &protocol.SessionRecord{Now: "run lint"}
	h.tabs(findProjectsNow(), tabs, "5k1")
	still(h, "a hit appeared", "run lint", "5k1")
}

// The posts coming again after a reconnect aren't a reason to move.
func TestSearchLaterPostsDontMoveTheScreen(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	h.server(protocol.Message{Type: protocol.TypeForumAll})
	searchFor(h, "cookies")
	h.server(protocol.Message{Type: protocol.TypeForumAll, ForumAll: findPostsNow()})
	if onHit(h) != "Cookies last a day" || h.m.focused != "5k1" {
		t.Errorf("on %q with the screen on %q", onHit(h), h.m.focused)
	}
}

// What a session is waiting to ask never takes the query's keys: it comes
// up once search closes.
func TestSearchHoldsBackPopups(t *testing.T) {
	for name, c := range map[string]struct {
		msg protocol.Message
		up  mode
	}{
		"offer":  {protocol.Message{Type: protocol.TypeOffer, Tab: "2f1", ID: "o1", Path: "/tmp/x"}, modeOffer},
		"pop-up": {popupMessage("2f1", "p1", true), modePluginPopup},
		"input":  {inputMessage("2f1", "i1", "x"), modePluginInput},
	} {
		h := searchFrom(t, "5k1", BlockProjects)
		now := col1Now
		h.m.now = func() time.Time { return now }
		searchFor(h, "das") // onto 2F1
		h.answer()
		h.server(c.msg)
		now = now.Add(time.Minute)
		typeText(h, "hy")
		h.press("backspace")
		typeText(h, "n")
		if got := h.m.searching().q.Value(); got != "dashn" || h.m.mode != modeTab {
			t.Errorf("%s: the query is %q, mode %v", name, got, h.m.mode)
		}
		if sent := h.srv.take(); len(sent) > 0 {
			t.Errorf("%s: typing sent %+v", name, sent)
		}
		h.press("ctrl+shift+l")
		if h.m.mode != c.up {
			t.Errorf("%s: it didn't come up once search closed: mode %v", name, h.m.mode)
		}
	}
}

// Top level picked with search up leaves it up, with loose tabs or with only
// the notes to go to, open or not. Esc then goes back to the top level.
func TestSearchStaysPickingTopLevel(t *testing.T) {
	for _, without := range [][]string{nil, {"l1", "l2"}, {"l1", "l2", "nl"}} {
		h := stepWindow(t, "a1", without...)
		h.m.Focus(BlockProjects)
		h.press("/")
		typeText(h, "da")
		h.m.openProjectPicker()
		h.m.pickProject(slices.IndexFunc(h.m.picker.rows, func(r pickRow) bool { return r.project == "" }))
		typeText(h, "s")
		h.answerAll()
		typeText(h, "h")
		if b := h.m.searching(); b == nil || b.q.Value() != "dash" {
			t.Fatalf("without %v: search is up %v", without, b != nil)
		}
		if got := keysTo(h.srv.take()); len(got) != 0 {
			t.Errorf("without %v: what's typed went to %q", without, got)
		}
		on := openTab(h)
		if h.m.projectOf(on) != "" || on == "h" || on == "" {
			t.Errorf("without %v: the window is on %q", without, on)
		}
		h.press("esc")
		h.answerAll()
		if h.m.searching() != nil || openTab(h) != on {
			t.Errorf("without %v: esc is on %q, want %q", without, openTab(h), on)
		}
	}

	// Next to notes that aren't open is A going somewhere, as to ones that are.
	for _, without := range [][]string{nil, {"na"}} {
		h := stepWindow(t, "am", without...)
		h.m.Focus(BlockProjects)
		h.press("/")
		h.press("ctrl+shift+n")
		h.answerAll()
		if tab, _ := h.m.tabInfo(openTab(h)); h.m.searching() != nil || tab.Kind != "notes" {
			t.Errorf("without %v: next from search is on %q, search up %v", without, tab.ID, h.m.searching() != nil)
		}
		wantFocus(t, h, BlockTerminal, "next from search")
	}
}

// Keys that go somewhere else leave search alone when there's nowhere to go.
func TestSearchStaysWithNowhereToGo(t *testing.T) {
	for _, c := range []struct{ on, key string }{
		{"5j1", "ctrl+shift+g"}, // the only one waiting
	} {
		h := searchFrom(t, c.on, BlockProjects)
		typeText(h, "da")
		h.press(c.key)
		if h.m.searching() == nil || h.m.focused != c.on {
			t.Errorf("%s from %s closed search, on %q", c.key, c.on, h.m.focused)
			continue
		}
		wantFocus(t, h, BlockProjects, c.key)
	}
	h := searchFrom(t, "5k1", BlockProjects)
	h.press("ctrl+shift+n")
	if h.m.searching() != nil || h.m.focused == "5k1" {
		t.Errorf("ctrl+shift+n with somewhere to go: on %q", h.m.focused)
	}
	wantFocus(t, h, BlockTerminal, "ctrl+shift+n")
}

// Typed letters move the screen only once they stop, so the sessions they
// pass on the way aren't opened.
func TestSearchLettersFollowAfterAPause(t *testing.T) {
	if followPause != 200*time.Millisecond {
		t.Errorf("the pause is %v", followPause)
	}
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "promp")
	b := h.m.searching()
	old := searchFollowMsg{b, b.edits}
	typeText(h, "t")
	h.update(old) // the pause after promp, typed over
	if sent := h.srv.take(); len(sent) > 0 || h.m.focused != "5k1" {
		t.Fatalf("typing moved the screen to %q: %+v", h.m.focused, sent)
	}
	typeText(h, " ") // an edit too, though it finds the same
	h.update(searchFollowMsg{b, old.seq + 1})
	if h.m.focused != "5k1" {
		t.Fatal("a pause cut short by a space moved the screen")
	}
	h.paused()
	if h.m.focused != "ab1" {
		t.Fatalf("after the pause the screen is on %q", h.m.focused)
	}
	h.srv.take()
	h.paused()
	if sent := h.srv.take(); len(sent) > 0 {
		t.Errorf("the same tick again sent %+v", sent)
	}
}

// One tick is asked for after each edit, typed or pasted, and none for a
// key that edits nothing.
func TestSearchPauseAsksForOneTick(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	b := h.m.searching()
	for _, edit := range []func(){
		func() { h.m.update(key("p")) },
		func() { h.m.update(tea.PasteMsg{Content: "rompt"}) },
	} {
		edit()
		if h.m.searchPause() == nil {
			t.Error("an edit asked for no tick")
		}
		if h.m.searchPause() != nil {
			t.Error("a second tick for one edit")
		}
	}
	h.m.update(key("left"))
	if h.m.searchPause() != nil {
		t.Error("moving the cursor asked for a tick")
	}
	if b.q.Value() != "prompt" {
		t.Errorf("the query is %q", b.q.Value())
	}
}

func TestSearchArrowsFollowAtOnce(t *testing.T) {
	for _, k := range []string{"down", "ctrl+j", "ctrl+n", "up", "ctrl+k", "ctrl+p", "tab", "shift+tab"} {
		h := searchFrom(t, "5k1", BlockProjects)
		typeText(h, "dash")
		h.press(k)
		if h.m.focused != "2f1" {
			t.Errorf("%s left the screen on %q", k, h.m.focused)
		}
		h.srv.take()
		h.paused()
		if sent := h.srv.take(); len(sent) > 0 {
			t.Errorf("the tick after %s sent %+v", k, sent)
		}
	}
}

func TestSearchEnterAndEscBeforeThePause(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "prompt")
	h.press("enter")
	if h.m.focused != "ab1" || h.m.searching() != nil {
		t.Errorf("enter before the pause: on %q", h.m.focused)
	}

	h = searchFrom(t, "5k1", BlockProjects)
	typeText(h, "prompt")
	b := h.m.searching()
	tick := searchFollowMsg{b, b.edits}
	h.press("esc")
	h.update(tick)
	if sent := h.srv.take(); len(sent) > 0 || h.m.focused != "5k1" {
		t.Errorf("esc before the pause: on %q, sent %+v", h.m.focused, sent)
	}
	h.press("/") // another search, as many edits in
	typeText(h, "prompt")
	h.update(tick)
	if h.m.focused != "5k1" {
		t.Error("the last search's tick moved this one's screen")
	}
}

// With something over the screen the pause running out moves nothing: the
// next key in search does.
func TestSearchPauseUnderAFloat(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "prompt")
	h.press("ctrl+alt+p")
	h.paused()
	if !h.m.paletteUp() || h.m.focused != "5k1" {
		t.Fatalf("the pause ran out under the palette: up %v, on %q", h.m.paletteUp(), h.m.focused)
	}
	closeFloatsWithEsc(t, h)
	if h.m.focused != "5k1" {
		t.Fatalf("closing the palette went to %q", h.m.focused)
	}
	h.press("left")
	if h.m.focused != "ab1" {
		t.Errorf("the next key left the screen on %q", h.m.focused)
	}

	h = searchFrom(t, "5k1", BlockProjects)
	typeText(h, "prompt")
	h.press("ctrl+b") // the prefix waits for its key
	h.paused()
	if h.m.mode != modePrefix || h.m.focused != "5k1" {
		t.Errorf("the pause ran out under the prefix: mode %v, on %q", h.m.mode, h.m.focused)
	}
}

// A rename changes a session's name and leaves its title.
func TestRenamedSessionRows(t *testing.T) {
	for _, c := range []struct {
		tab             protocol.TabInfo
		palette, search string
	}{
		{protocol.TabInfo{Key: "7B", Title: "Expired", Name: "7B Expired"}, "Expired 7B", "7B Expired"},
		{protocol.TabInfo{Key: "7B", Title: "Expired", Name: "Cookies"}, "Cookies 7B", "7B Cookies"},
		{protocol.TabInfo{Key: "7B", Title: "Expired", Name: "7B Cookies"}, "Cookies 7B", "7B Cookies"},
		{protocol.TabInfo{Title: "Expired", Name: "Builder", RoleLabel: "Builder"}, "Expired", "Expired"},
		{protocol.TabInfo{Title: "Expired", Name: "Cookies", RoleLabel: "Builder"}, "Cookies", "Cookies"},
		{protocol.TabInfo{Name: "Cookies"}, "Cookies", "Cookies"},
	} {
		c.tab.ID, c.tab.Kind, c.tab.ProjectID = "new", "claude", "sd"
		h := col1Window(t, findProjectsNow(), append(findTabsNow(), c.tab), "5k1")
		q := "cookies"
		if strings.Contains(c.search, "Expired") {
			q = "expired"
		}
		if got, want := found(h.m.findHits(q, nil), findSessions), c.search+" · AB-642"; got != want {
			t.Errorf("%+v: search has %q, want %q", c.tab, got, want)
		}
		var rows []string
		for _, it := range h.m.paletteSessions(q) {
			rows = append(rows, it.label)
		}
		if got, want := strings.Join(rows, "|"), c.palette+" · AB-642"; got != want {
			t.Errorf("%+v: the palette has %q, want %q", c.tab, got, want)
		}
		if q == "cookies" && (found(h.m.findHits("expired", nil), findSessions) != "" || len(h.m.paletteSessions("expired")) > 0) {
			t.Errorf("%+v: still found by the title it no longer shows", c.tab)
		}
	}
}

// Posts and records are shown, and searched, without their colour codes,
// a post from its first line with anything on it.
func TestFindPlainText(t *testing.T) {
	h := findWindow(t, "5k1")
	tabs := findTabsNow()
	tabs[7].Record = &protocol.SessionRecord{Now: "pl\x1b[1main\x1b[0m record"}
	h.tabs(findProjectsNow(), tabs, "5k1")
	posts := findPosts([]protocol.ProjectPost{
		{Project: "dec", Post: protocol.ForumPost{ID: "p1", From: "A", Text: "\n \n\x1b[31m\n  pl\x1b[31mAin\x1b[0m post\nmore"}}})
	hits := h.m.findHits("plain", posts)
	if got := found(hits, findForum); got != "plAin post · Decisions revamp" {
		t.Errorf("the post reads %q", got)
	}
	if got := found(hits, findRecords); got != "plain record · 1C" {
		t.Errorf("the record reads %q", got)
	}
	if hits := h.m.findHits("31m", posts); len(hits[findForum]) > 0 {
		t.Error("a colour code was found")
	}
}

func TestFindBestFirst(t *testing.T) {
	projects := append([]protocol.ProjectInfo{{ID: "wide", Name: "A wide table day"}}, findProjectsNow()...)
	projects[0].Repo = "/src/kitchen-timer"
	tabs := append([]protocol.TabInfo{{ID: "hint", Name: "draft a short hint", Kind: "claude", ProjectID: "dec", State: "working"}}, findTabsNow()...)
	h := col1Window(t, projects, tabs, "5k1")
	if got, want := found(h.m.findHits("ab", nil), findProjects), "AB-642 Picnic weekend|A wide table day"; got != want {
		t.Errorf("projects %q, want %q", got, want)
	}
	if got, want := found(h.m.findHits("dash", nil), findSessions), "2F1 Dashboard · Decisions revamp|draft a short hint · Decisions revamp"; got != want {
		t.Errorf("sessions %q, want %q", got, want)
	}
}

func TestSearchDrawsMarksAndTheHighlight(t *testing.T) {
	th := theme.Default()
	h := searchFrom(t, "5k1", BlockProjects)
	searchFor(h, "e")
	rows := strings.Join(searchRows(h), "\n")
	for _, want := range []string{"Decisions revamp           ●1\n", "AB-642 Picnic weekend      ◌1\n", "5J1 Esc back · Decisions r… ●\n"} {
		if !strings.Contains(rows, want) {
			t.Errorf("no %q in\n%s", want, rows)
		}
	}
	r, _ := h.m.blockRect(BlockProjects)
	row := func(text string) int {
		for i, l := range searchRows(h) {
			if strings.Contains(l, text) {
				return r.Y + 1 + i
			}
		}
		t.Fatalf("%q isn't in the results", text)
		return 0
	}
	on, off := row(onHit(h)), row("AB-642 Picnic weekend")
	buf := screenOfView(h)
	wantCell(t, buf, "the highlighted row", r.X+2, on, th.Text, th.Selected)
	wantCell(t, buf, "its mark", r.X+r.W-3, on, th.NeedsYou, th.Selected)
	if on == off || sameColour(buf.CellAt(r.X+2, off).Style.Bg, th.Selected) {
		t.Errorf("another row is drawn highlighted (rows %d and %d)", on, off)
	}
}

func TestSearchOnlyLeftClicks(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "dash")
	x, y := at(t, h, "Draw the dashboard")
	for _, b := range []tea.MouseButton{tea.MouseRight, tea.MouseMiddle} {
		h.update(tea.MouseClickMsg{X: x, Y: y, Button: b})
		h.update(tea.MouseReleaseMsg{X: x, Y: y, Button: b})
	}
	if h.m.searching() == nil || onHit(h) != "2F1 Dashboard" || h.m.focused != "5k1" {
		t.Errorf("another button acted: on %q, screen %q", onHit(h), h.m.focused)
	}
}

// Moving up to a group's first hit brings its heading in with it.
func TestSearchHeadingComesWithItsFirstHit(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, findPostsNow())
	searchFor(h, "dash")
	b := h.m.searching()
	view := func() string { return ansi.Strip(b.View(h.m, 30, 4, true)) }
	h.press("down", "down", "down")
	if got := view(); strings.Contains(got, "FORUM") {
		t.Fatalf("the heading was there already:\n%s", got)
	}
	h.press("up", "up")
	if got := view(); !strings.Contains(got, "FORUM") || !strings.Contains(got, "The DASHBOARD") {
		t.Errorf("the first post came without its heading:\n%s", got)
	}
}

// A tabs message leaves the wheel's position alone; the next move brings
// the highlight back in sight.
func TestSearchTabsMessageKeepsTheWheel(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, manyPosts(60))
	searchFor(h, "dash")
	h.press("tab")
	h.answer()
	h.plain()
	b := h.m.searching()
	b.Wheel(h.m, 30)
	h.plain()
	top := b.top
	h.tabs(findProjectsNow(), append(findTabsNow(), protocol.TabInfo{ID: "new", Name: "dash new", Kind: "claude", ProjectID: "dec"}), h.m.focused)
	h.plain()
	if b.top != top || top == 0 {
		t.Errorf("a tabs message scrolled the results from %d to %d", top, b.top)
	}
	h.press("down")
	if rows := strings.Join(searchRows(h), "\n"); !strings.Contains(rows, " dash ni ") && !strings.Contains(rows, " dash ni\n") {
		t.Errorf("down left its row out of sight:\n%s", rows)
	}
	// At the last hit down goes nowhere, but still shows it.
	b.move(h.m, len(b.hits)-1)
	h.plain()
	b.Wheel(h.m, -100)
	h.press("down")
	if rows := strings.Join(searchRows(h), "\n"); !strings.Contains(rows, " Draw the dashboard") {
		t.Errorf("down at the end left the last hit out of sight:\n%s", rows)
	}
}

// Esc back to Everything with its session closed since: still Everything,
// on the session closing it would have left the window on.
func TestSearchEscToEverythingWithoutItsSession(t *testing.T) {
	for _, from := range []BlockID{BlockEverything, BlockList} {
		open := func() *harness {
			h := findWindow(t, "5k1")
			h.m.SelectEverything()
			h.m.Focus(from)
			h.press("/")
			searchFor(h, "prompt")
			h.answer()
			return h
		}
		h := open()
		h.tabs(findProjectsNow(), slices.Delete(findTabsNow(), 5, 6), "ab1")
		h.press("esc")
		h.answer()
		wantFocus(t, h, from, "esc")
		wantScreen(t, h, "esc with the session closed", Selection{Scope: ScopeEverything, Project: "dec", Tab: "2f1"})

		h = open()
		projects := findProjectsNow()
		projects[0].Archived = true
		h.tabs(projects, slices.DeleteFunc(findTabsNow(), func(t protocol.TabInfo) bool { return t.ProjectID == "dec" }), "ab1")
		h.press("esc")
		h.answer()
		wantFocus(t, h, from, "esc")
		wantScreen(t, h, "esc with the project gone", Selection{Scope: ScopeEverything, Project: "sd", Tab: "ab1"})
	}
}

// The session on screen while a search runs is its project's only one, and
// ends: esc still goes back to where / was pressed.
func TestSearchEscAfterTheOnlySessionOnScreenEnds(t *testing.T) {
	for _, everything := range []bool{false, true} {
		for _, answered := range []bool{true, false} {
			h := findWindow(t, "5k1")
			want := inDec("5k1")
			if everything {
				h.m.SelectEverything()
				want.Scope = ScopeEverything
			}
			h.m.Focus(BlockList)
			h.press("/")
			searchFor(h, "prompt") // ab1, which is all there is in sd
			h.answer()
			wantScreen(t, h, "searching", Selection{Project: "sd", Tab: "ab1"})
			left := slices.DeleteFunc(findTabsNow(), func(t protocol.TabInfo) bool { return t.ID == "ab1" })
			// The project with it has nothing left to show, so the server
			// moves the window to another's session.
			h.tabs(findProjectsNow(), left, "")
			if answered {
				h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "2f1", Focused: "2f1"})
			}
			h.press("esc")
			h.answer()
			wantFocus(t, h, BlockList, "esc")
			wantScreen(t, h, "esc", want)
		}
	}
}

// A goto while search is up is somewhere A is now, so esc goes back there,
// also after a session on screen ended.
func TestSearchEscAfterAGotoPastAnEndedSession(t *testing.T) {
	h := searchFrom(t, "5k1", BlockList)
	searchFor(h, "prompt")
	h.answer()
	h.tabs(findProjectsNow(), slices.DeleteFunc(findTabsNow(), func(t protocol.TabInfo) bool { return t.ID == "ab1" }), "")
	for _, id := range []string{"2f1", "5j1"} { // the server's own move, then the goto
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: id, Focused: id})
	}
	h.press("esc")
	h.answer()
	if got := h.m.Selection().Tab; got != "5j1" {
		t.Errorf("esc went to %q, want the goto's session", got)
	}
}

// A project with nothing open picked while Everything was on screen: esc
// goes back to Everything, on the session that was open.
func TestSearchEscFromAnEmptyProjectToEverything(t *testing.T) {
	projects := append(findProjectsNow(), protocol.ProjectInfo{ID: "empty", Name: "Empty one"})
	h := col1Window(t, projects, findTabsNow(), "5k1")
	h.m.SelectEverything()
	h.m.Focus(BlockEverything)
	h.press("/")
	searchFor(h, "empty one")
	h.answer()
	if got := h.m.Selection().Project; got != "empty" {
		t.Fatalf("searching is on %q", got)
	}
	h.press("esc")
	h.answer()
	wantFocus(t, h, BlockEverything, "esc")
	wantScreen(t, h, "esc", Selection{Scope: ScopeEverything, Project: "dec", Tab: "5k1"})
}

func TestSearchEscWithTheProjectGone(t *testing.T) {
	h := searchFrom(t, "5k1", BlockList)
	searchFor(h, "prompt")
	h.answer()
	projects := findProjectsNow()
	projects[0].Archived = true
	h.tabs(projects, slices.DeleteFunc(findTabsNow(), func(t protocol.TabInfo) bool { return t.ProjectID == "dec" }), "ab1")
	h.press("esc")
	if sent := h.srv.take(); len(sent) > 0 || h.m.searching() != nil {
		t.Errorf("esc sent %+v", sent)
	}
	wantFocus(t, h, BlockList, "esc")
	wantScreen(t, h, "esc", Selection{Project: "sd", Tab: "ab1"})
}

// What search last asked for stands only until the window is there, or is
// moved somewhere else: then the hit is asked for again.
func TestSearchAsksAgainOnceMovedElsewhere(t *testing.T) {
	// Moved to another session before the answer came.
	h := searchFrom(t, "5k1", BlockProjects)
	searchFor(h, "prompt")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "2f1", Focused: "2f1", Rows: 48})
	h.srv.take()
	h.press("down")
	if msg := h.srv.last(t, protocol.TypeShow); msg.Focused != "ab1" {
		t.Errorf("asked for %q", msg.Focused)
	}
	// There, and then into a project with nothing open.
	projects := append(findProjectsNow(), protocol.ProjectInfo{ID: "empty", Name: "Empty one"})
	h = col1Window(t, projects, findTabsNow(), "5k1")
	h.m.Focus(BlockProjects)
	h.press("/")
	searchFor(h, "prompt")
	h.answer()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: findTabsNow(), Projects: projects, Project: "empty"})
	h.srv.take()
	h.press("down")
	if msg := h.srv.last(t, protocol.TypeShow); msg.Focused != "ab1" {
		t.Errorf("from the empty project asked for %q", msg.Focused)
	}
}

// A move A asks for while search is up (a new tab, a reopened one, another
// project) stays: esc goes back there, not to where / was pressed.
func TestSearchEscKeepsAMoveAskedFor(t *testing.T) {
	projects := append(findProjectsNow(), protocol.ProjectInfo{ID: "empty", Name: "Empty one"})
	with := func(id string) []protocol.TabInfo {
		return append(findTabsNow(), protocol.TabInfo{ID: id, Name: "fresh", Kind: "shell", ProjectID: "sd"})
	}
	// The server going to tab id: the tabs, then its screen saying so.
	goTo := func(h *harness, tabs []protocol.TabInfo, id string) {
		h.tabs(projects, tabs, id)
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: id, Focused: id, Rows: 48})
	}
	for _, c := range []struct {
		name string
		move func(h *harness)
		want Selection
		row  string // column 1's cursor after esc
	}{
		{"ctrl+t", func(h *harness) {
			h.press("ctrl+t")
			h.tabs(projects, with("new"), "new")
		}, Selection{Project: "sd", Tab: "new"}, "Picnic weekend"},
		{"prefix c", func(h *harness) {
			h.press("ctrl+b", "c")
			h.tabs(projects, with("new"), "new")
		}, Selection{Project: "sd", Tab: "new"}, "Picnic weekend"},
		{"ctrl+shift+t", func(h *harness) {
			h.press("ctrl+shift+t")
			h.srv.last(t, protocol.TypeReopen)
			goTo(h, with("back"), "back")
		}, Selection{Project: "sd", Tab: "back"}, "Picnic weekend"},
		{"prefix o", func(h *harness) {
			pick(h, "dec")
			goTo(h, findTabsNow(), "5j1")
		}, inDec("5j1"), "Decisions revamp"},
		{"prefix o to a project with nothing open", func(h *harness) {
			pick(h, "empty")
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: h.m.allTabs, Projects: projects, Project: "empty"})
		}, Selection{Project: "empty"}, "Empty one"},
	} {
		for _, more := range []bool{false, true} { // esc at once, or after searching on
			h := col1Window(t, projects, findTabsNow(), "5k1")
			h.m.Focus(BlockProjects)
			h.press("/")
			searchFor(h, "prompt")
			if more { // else the move comes before the server's answer
				h.answer()
			}
			c.move(h)
			wantScreen(t, h, c.name, c.want)
			if h.m.searching() == nil {
				t.Fatalf("%s closed search", c.name)
			}
			if more {
				h.press("super+backspace")
				searchFor(h, "dash")
				h.answer()
				wantScreen(t, h, c.name+" and searching on", inDec("2f1"))
			}
			h.srv.take()
			h.press("esc")
			if !more {
				h.srv.none(t, protocol.TypeShow) // it's there already
				h.srv.none(t, protocol.TypeProject)
			}
			h.answer()
			wantScreen(t, h, c.name+" then esc", c.want)
			wantFocus(t, h, BlockProjects, c.name+" then esc")
			if got := cursorLabel(h); !strings.HasPrefix(got, c.row) {
				t.Errorf("%s then esc left column 1's cursor on %q, want %q", c.name, got, c.row)
			}
		}
	}
}

// Picking the project that's on screen already moves nothing, so the server
// names no tab: esc goes back to the session that was on screen then.
func TestSearchEscAfterPickingTheProjectOnScreen(t *testing.T) {
	for _, everything := range []bool{true, false} {
		for _, answered := range []bool{true, false} { // the pick may beat the server's answer
			h := findWindow(t, "5k1")
			scope := ScopeProject
			if everything {
				h.m.SelectEverything()
				scope = ScopeEverything
			}
			h.m.Focus(BlockEverything)
			h.press("/")
			searchFor(h, "prompt")
			if answered {
				h.answer()
			}
			pick(h, "sd")
			h.srv.take()
			h.tabs(h.m.projects, h.m.allTabs, "ab1")
			h.press("super+backspace")
			searchFor(h, "dash")
			h.answer()
			wantScreen(t, h, "searching on", inDec("2f1"))
			h.press("esc")
			h.answer()
			wantScreen(t, h, "esc", Selection{Scope: scope, Project: "sd", Tab: "ab1"})
		}
	}
}

// A click on a notification, or on the toast, goes to its session, which
// leaves search.
func TestSearchClosesForANotification(t *testing.T) {
	for _, from := range []string{"list", "toast"} {
		h := searchFrom(t, "5k1", BlockProjects)
		searchFor(h, "prompt")
		h.answer()
		if from == "list" {
			h.press("ctrl+b", "N")
			h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: []protocol.Notification{
				{At: col1Now.UnixMilli(), Tab: "5j1", Name: "5J1 Esc back", Kind: protocol.NotifyNeedsYou, Text: "which one?"},
			}})
			r := noteListAt(h)
			h.clicked(r.X+3, r.Y+1)
		} else {
			h.m.startToast(&toast{tab: "5j1", kind: toastDone, until: h.m.now().Add(time.Hour)})
			r := toastAt(h)
			h.clicked(r.X+3, r.Y+1)
		}
		h.answer()
		if h.m.searching() != nil {
			t.Errorf("%s: search is still up", from)
		}
		wantFocus(t, h, BlockTerminal, from)
		wantScreen(t, h, from, inDec("5j1"))
	}
}

// Once the screen has followed, the tick still to come for the last edit
// doesn't take it back from where it has been moved since.
func TestSearchLateTickAfterFollowing(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "prompt")
	h.press("down") // follows at once
	h.answer()
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "5j1", Focused: "5j1", Rows: 48})
	h.srv.take()
	h.paused()
	if sent := h.srv.take(); len(sent) > 0 || h.m.focused != "5j1" {
		t.Errorf("the tick moved the screen to %q: %+v", h.m.focused, sent)
	}
}

// The first posts to come don't move the screen while the pause after the
// last edit is running, nor from under something over it.
func TestSearchFirstPostsWait(t *testing.T) {
	posts := protocol.Message{Type: protocol.TypeForumAll, ForumAll: findPostsNow()}
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "cookies")
	h.server(posts)
	if onHit(h) != "Cookies last a day" || h.m.focused != "5k1" {
		t.Errorf("before the pause ran out: on %q, the screen on %q", onHit(h), h.m.focused)
	}
	h.paused()
	if h.m.focused != "ab1" {
		t.Errorf("after the pause the screen is on %q", h.m.focused)
	}

	h = searchFrom(t, "5k1", BlockProjects)
	searchFor(h, "cookies")
	h.press("ctrl+alt+p")
	h.server(posts)
	if !h.m.paletteUp() || h.m.focused != "5k1" {
		t.Errorf("under the palette: up %v, the screen on %q", h.m.paletteUp(), h.m.focused)
	}
}

// A move that goes nowhere, down at the last hit, still brings it back in
// sight when the wheel has scrolled it away.
func TestSearchMoveShowsTheHitAgain(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	withPosts(h, manyPosts(60))
	searchFor(h, "dash n") // only the posts
	b := h.m.searching()
	b.move(h.m, len(b.hits)-1)
	h.plain()
	end := b.top
	b.Wheel(h.m, -100)
	h.plain()
	if b.top != 0 || end == 0 {
		t.Fatalf("the wheel left the results at %d, from %d", b.top, end)
	}
	h.press("down")
	h.plain()
	if b.top != end {
		t.Errorf("down at the last hit left the results at %d, want %d", b.top, end)
	}
}

// Between esc and the server's answer column 2 still lists the project
// search had gone to: x, r and m leave its sessions alone until it lists
// the open one's.
func TestSearchEscThenKeyBeforeTheAnswer(t *testing.T) {
	for _, key := range []string{"x", "r", "m"} {
		h := searchFrom(t, "5k1", BlockList)
		searchFor(h, "prompt")
		h.answer()
		h.press("esc")
		h.srv.take()
		h.press(key)
		if got := h.srv.take(); len(got) != 0 {
			t.Errorf("%s sent %+v", key, got)
		}
		if h.m.OpenFloatNow() != nil || h.m.shell.list.editing != "" || h.m.mode != modeTab || h.m.shell.session.asking {
			t.Errorf("%s acted on a session of the project left", key)
		}
	}
}
