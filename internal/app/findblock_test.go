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
