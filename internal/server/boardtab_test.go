package server

import (
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// boardTabs is the ids of the board tabs of project.
func boardTabs(ts *Tabs, project string) []string {
	var out []string
	for _, tab := range ts.List() {
		if r := tab.Record; r.Kind == "board" && r.ProjectID == project {
			out = append(out, r.ID)
		}
	}
	return out
}

// A project has one board tab, opened by nobody, that only asking for it
// opens; the forum and the board never answer with each other's tab.
func TestOneBoardTabPerProject(t *testing.T) {
	srv, ts, _ := forumServer(t)
	if got := boardTabs(ts, forumProject); len(got) != 0 {
		t.Fatalf("a board tab nobody asked for: %v", got)
	}
	forum, err := srv.ensureForumTab(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var err error
			if ids[i], err = srv.ensureBoardTab(forumProject); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	got := boardTabs(ts, forumProject)
	if len(got) != 1 || slices.ContainsFunc(ids, func(id string) bool { return id != got[0] }) {
		t.Fatalf("board tabs %v, answers %v", got, ids)
	}
	board := ts.Get(got[0]).Record
	if board.Cwd != paths.ProjectDir(forumProject) {
		t.Fatalf("board tab runs in %q, want the project folder %q", board.Cwd, paths.ProjectDir(forumProject))
	}
	if !board.InBar() || board.Parent != "" || board.OpenedBy != nil || board.Name != "Board" ||
		!slices.Equal(board.Argv, boardArgv(forumProject)) || !slices.Contains(board.Env, "INOUT_COLOUR_TEXT=#d7d9e6") {
		t.Fatalf("board tab %+v", board)
	}
	if id, err := srv.ensureForumTab(forumProject); err != nil || id != forum || board.ID == forum {
		t.Fatalf("the forum tab is %q, %v after the board opened; want %s", id, err, forum)
	}
	if got := forumTabs(ts, forumProject); !slices.Equal(got, []string{forum}) {
		t.Fatalf("forum tabs %v", got)
	}
	if _, err := srv.ensureBoardTab(""); err == nil || !strings.Contains(err.Error(), "top level has no board") {
		t.Fatalf("the top level's board: %v", err)
	}
}

// The board tab is never offered posts, can't be moved to another project
// and can't post to the forum.
func TestBoardTabIsRefusedWhatTheForumIs(t *testing.T) {
	srv, ts, _ := forumServer(t)
	id, err := srv.ensureBoardTab(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.moveTab(id, "", ""); err == nil || !strings.Contains(err.Error(), "a board tab stays with its project") {
		t.Fatalf("moving the board tab: %v", err)
	}
	if r := ts.Get(id).Record; r.ProjectID != forumProject {
		t.Fatalf("the board tab is now in %q", r.ProjectID)
	}
	if _, fail := opCall(t, srv, "forum-post", id, map[string]any{"kind": "note", "text": "Hello"}); !strings.Contains(fail, "the board doesn't post to the forum") {
		t.Fatalf("a post from the board tab: %q", fail)
	}
	if got := srv.unseenPosts(id); len(got) != 0 {
		t.Fatalf("posts waiting for the board tab: %+v", got)
	}
}

// Closing the board tab doesn't put it on the recently closed list: the
// window's board row opens it again.
func TestBoardTabNotOnTheClosedList(t *testing.T) {
	srv, ts, _ := forumServer(t)
	id, err := srv.ensureBoardTab(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	closeAndWait(t, ts, id)
	for _, c := range ts.ClosedTabs() {
		if c.Record.Kind == "board" {
			t.Fatalf("the board tab is in the tab history: %+v", c)
		}
	}
}

// A board tab whose program was lost comes back as the board, running this
// build's board program, even with reopenTabs off.
func TestBoardTabRestoredAsBoard(t *testing.T) {
	dir := setup(t)
	rec := store.TabRecord{ID: "goneboard", Kind: "board", Cwd: dir, Argv: []string{"/old/inout", "board", "ab-642"},
		ProjectID: "ab-642", Name: "Board", Renamed: true}
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: false})
	ts.claudeHome = t.TempDir()
	t.Cleanup(ts.CloseAll)
	Start(ts, []store.TabRecord{rec})
	back := ts.Get(rec.ID)
	if back == nil {
		t.Fatalf("the board tab wasn't brought back; tab history %+v", ts.ClosedTabs())
	}
	if r := back.Record; r.Kind != "board" || !slices.Equal(r.Argv, boardArgv("ab-642")) || !slices.Contains(r.Env, "INOUT_COLOUR_TEXT=#d7d9e6") {
		t.Fatalf("brought back as %+v", r)
	}
}

// Reloading a board tab starts this build's board program, not what the
// record held.
func TestReloadRunsTheBoardProgram(t *testing.T) {
	dir := setup(t)
	oldHolderBin(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	ts.update(id, func(r *store.TabRecord) bool { r.Kind, r.ProjectID = "board", "ab-642"; return true })
	if _, err := ts.Reload(id); err != nil {
		t.Fatal(err)
	}
	now := ts.Get(id)
	if now == nil || now.Record.Kind != "board" || !slices.Equal(now.Record.Argv, boardArgv("ab-642")) {
		t.Fatalf("after the reload %+v", now)
	}
}

// A tab A opens from the board tab sits at the project's root, as one from
// the forum tab does.
func TestNewFromWindowOnTheBoardTab(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, err := srv.ensureBoardTab(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	tab, err := ts.NewFromWindow(id, "command", dir, "x", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	if tab.Record.Parent != "" {
		t.Fatalf("a tab from the board tab is under %q", tab.Record.Parent)
	}
}

// A project's forum, then its board, come before everything else, at the
// root; first tabs follow, then the main agent.
func TestTreeOrderPinsBoardAfterForum(t *testing.T) {
	list := []store.TabRecord{
		{ID: "main", ProjectID: "p", Key: "main", Order: 0},
		{ID: "a", ProjectID: "p", Parent: "main", Order: 1},
		{ID: "board", ProjectID: "p", Kind: "board", Parent: "main", Order: 2},
		{ID: "forum", ProjectID: "p", Kind: "forum", Order: 3},
		{ID: "f", ProjectID: "p", First: true, Order: 4},
		{ID: "top-board", Kind: "board", Order: 5},
	}
	order := treeOrder(list, "p")
	if got, want := recordIDs(order), []string{"forum", "board", "f", "main", "a"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if d := treeDepths(order); d["board"] != 0 || d["a"] != 1 {
		t.Fatalf("depths %v", d)
	}
	// With no forum the board is still first.
	if got, want := recordIDs(treeOrder(slices.Delete(slices.Clone(list), 3, 4), "p")), []string{"board", "f", "main", "a"}; !slices.Equal(got, want) {
		t.Fatalf("order without a forum = %v, want %v", got, want)
	}
}

// The window's board message moves it to the project's board tab, opening
// it when it is closed; at the top level it is refused.
func TestWindowGoesToTheBoard(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	if err := os.MkdirAll(paths.ProjectDir("ab-642"), 0o700); err != nil {
		t.Fatal(err)
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("ab-642")
	c.send(protocol.Message{Type: protocol.TypeBoard, Project: "ab-642"})
	board := c.movedTo("", "ab-642")
	if r := ts.Get(board).Record; r.Kind != "board" || r.ProjectID != "ab-642" {
		t.Fatalf("moved to %+v", r)
	}
	c.send(protocol.Message{Type: protocol.TypeGoToNumber, Index: 2})
	c.focusedOn(ids["main"])
	c.send(protocol.Message{Type: protocol.TypeBoard, Project: "ab-642"})
	c.focusedOn(board)
	if got := boardTabs(ts, "ab-642"); !slices.Equal(got, []string{board}) {
		t.Fatalf("board tabs %v", got)
	}
	c.send(protocol.Message{Type: protocol.TypeBoard, ID: "b1"})
	c.next("the top level refused", func(m protocol.Message) bool {
		return m.Type == protocol.TypeError && m.ID == "b1" && strings.Contains(m.Text, "top level has no board")
	})
}

// An archived project's board isn't opened: the window is told so and no
// board tab is made.
func TestWindowRefusedTheBoardOfAnArchivedProject(t *testing.T) {
	srv, ts, _, c := projectWindow(t)
	if err := srv.work.Archive("ab-700"); err != nil {
		t.Fatal(err)
	}
	c.send(protocol.Message{Type: protocol.TypeBoard, Project: "ab-700", ID: "b9"})
	c.next("the archived project refused", func(m protocol.Message) bool {
		return m.Type == protocol.TypeError && m.ID == "b9" && strings.Contains(m.Text, "is archived, so its board can't be opened")
	})
	if got := boardTabs(ts, "ab-700"); len(got) != 0 {
		t.Fatalf("a board tab for an archived project: %v", got)
	}
}
