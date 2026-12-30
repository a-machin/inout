package server

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// repoServer is a server with ab-616 and the projects one and home (the
// repo's home) in repo /r, gone archived in it with cards, and elsewhere in
// another repo.
func repoServer(t *testing.T) (*Server, *Tabs, string) {
	t.Helper()
	srv, ts, dir := forumServer(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"AB-616", "One", "Gone", "Elsewhere", "Home"} {
		p, err := srv.work.Create(name, "", time.Unix(1, 0))
		must(err)
		must(os.MkdirAll(paths.ProjectDir(p.ID), 0o700))
	}
	for _, id := range []string{"ab-616", "one", "gone"} {
		must(srv.work.SetRepo(id, "/r"))
	}
	must(srv.work.SetRepo("elsewhere", "/other"))
	must(srv.work.SetHome("home", "/r"))
	must(srv.work.Archive("gone"))
	return srv, ts, dir
}

func addTo(t *testing.T, srv *Server, project, title, column string, at int64) board.Card {
	t.Helper()
	b, err := srv.boardFor(project)
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.Add(board.Card{Title: title, Column: column, By: board.From{Key: aKey}}, time.Unix(at, 0))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func laneIDs(l board.Lanes) []string {
	var out []string
	for _, x := range l.Lanes {
		out = append(out, x.Project)
	}
	return out
}

// The board tab is given every project of the repo: the home first, then the
// one changed last, those with no cards at the end. Archived ones are only
// counted, until asked for.
func TestBoardLanes(t *testing.T) {
	srv, ts, _ := repoServer(t)
	addTo(t, srv, "one", "newest", board.Done, 50)
	addTo(t, srv, "gone", "left", board.Todo, 90)
	addTo(t, srv, "gone", "finished", board.Done, 90)
	addTo(t, srv, "elsewhere", "not here", board.Todo, 90)
	tab, err := srv.ensureBoardTab("ab-616")
	if err != nil {
		t.Fatal(err)
	}
	var got board.Lanes
	lanes := func(args map[string]any) {
		t.Helper()
		if fail := boardCall(t, srv, "board-lanes", tab, args, &got); fail != "" {
			t.Fatal(fail)
		}
	}
	lanes(nil)
	if want := []string{"home", "one", "ab-616"}; !slices.Equal(laneIDs(got), want) || got.From != "ab-616" || got.Unfinished != 1 || got.Archived != 1 {
		t.Fatalf("lanes %v, want %v: %+v", laneIDs(got), want, got)
	}
	if !got.Lanes[0].Home || got.Lanes[0].Name != "r" || len(got.Lanes[1].Cards) != 1 {
		t.Fatalf("lanes %+v", got.Lanes)
	}
	addTo(t, srv, "ab-616", "newer", board.Todo, 60)
	if fail := boardCall(t, srv, "board-fold", tab, map[string]any{"project": "one", "folded": true}, nil); fail != "" {
		t.Fatal(fail)
	}
	lanes(map[string]any{"archived": true})
	if want := []string{"home", "ab-616", "one", "gone"}; !slices.Equal(laneIDs(got), want) || !got.Lanes[3].Archived || !got.Lanes[2].Folded {
		t.Fatalf("with the archived: %+v", got)
	}
	// The fold is still there for a server started later.
	srv.boardNotes = nil
	lanes(nil)
	if !got.Lanes[2].Folded || got.Lanes[1].Folded {
		t.Fatalf("folds after a restart: %+v", got)
	}
	agent, _ := sessionTab(t, ts, t.TempDir(), "1B2", claude.Done)
	for _, op := range []string{"board-lanes", "board-fold"} {
		if fail := boardCall(t, srv, op, agent, map[string]any{"project": "one", "id": "b1"}, nil); fail == "" {
			t.Errorf("%s from a session wasn't refused", op)
		}
	}
}

// The Board row's counts are the repo's, on each of its projects.
func TestBoardCountsAreTheRepos(t *testing.T) {
	srv, _, _ := repoServer(t)
	addTo(t, srv, "one", "a", board.Todo, 5)
	addTo(t, srv, "home", "b", board.Todo, 5)
	addTo(t, srv, "home", "c", board.Doing, 5)
	addTo(t, srv, "gone", "old", board.Todo, 5)
	addTo(t, srv, "elsewhere", "theirs", board.Doing, 5)
	srv.boardRepos(srv.work.List())
	for _, p := range srv.work.List() {
		srv.refreshBoardFacts(p.ID, true)
	}
	facts := srv.repoBoardFacts(srv.work.List())
	for project, want := range map[string][2]int{"ab-616": {2, 1}, "one": {2, 1}, "home": {2, 1}, "elsewhere": {0, 1}} {
		if todo, doing := facts(project); todo != want[0] || doing != want[1] {
			t.Errorf("%s counts %d, %d, want %v", project, todo, doing, want)
		}
	}
}

// One project's file that can't be read takes only its own lane.
func TestBoardLaneThatCantBeRead(t *testing.T) {
	srv, _, _ := repoServer(t)
	addTo(t, srv, "one", "fine", board.Todo, 5)
	if err := os.WriteFile(boardFile("home"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	tab, err := srv.ensureBoardTab("one")
	if err != nil {
		t.Fatal(err)
	}
	var got board.Lanes
	if fail := boardCall(t, srv, "board-lanes", tab, nil, &got); fail != "" {
		t.Fatal(fail)
	}
	if !strings.HasPrefix(got.Lanes[0].Err, board.Unreadable) || got.Lanes[1].Err != "" || len(got.Lanes[1].Cards) != 1 {
		t.Fatalf("%+v", got.Lanes)
	}
}

// A project keeps its lane once the tabs its repo was guessed from close.
func TestBoardRemembersTheRepo(t *testing.T) {
	srv, ts, dir := repoServer(t)
	if err := srv.work.SetRepo("one", ""); err != nil {
		t.Fatal(err)
	}
	id, _ := sessionTab(t, ts, dir, "main", claude.Done)
	ts.mu.Lock()
	ts.tabs[id].tab.Record.ProjectID, ts.tabs[id].tab.Record.Repo, ts.tabs[id].tab.RepoGit = "one", "/r", true
	ts.mu.Unlock()
	ids := func() []string {
		var out []string
		live, _ := srv.boardProjects("home")
		for _, p := range live {
			out = append(out, p.ID)
		}
		return out
	}
	want := []string{"home", "ab-616", "one"}
	if got := ids(); !slices.Equal(got, want) {
		t.Fatalf("with its tab open: %v", got)
	}
	closeAndWait(t, ts, id)
	srv.boardNotes = nil
	if got := ids(); !slices.Equal(got, want) {
		t.Fatalf("with its tab closed: %v, want %v", got, want)
	}
}

// A shell passing through a repo puts its project on that board only while it
// is there, and taking back a chosen repo forgets it.
func TestBoardForgetsAPassingRepo(t *testing.T) {
	srv, ts, dir := repoServer(t)
	set := func(repo string) {
		t.Helper()
		if err := srv.work.SetRepo("one", repo); err != nil {
			t.Fatal(err)
		}
	}
	on := func() string { return srv.boardRepos(srv.work.List())["one"] }
	if on() != "/r" {
		t.Fatal("not in its repo")
	}
	set("")
	if on() != "/r" {
		t.Fatal("the last known repo isn't used")
	}
	srv.forgetBoardRepo("one")
	if got := on(); got != "" {
		t.Fatalf("still in %q", got)
	}
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	repo := func(root string) {
		ts.mu.Lock()
		e := ts.tabs[id]
		e.tab.Record.Kind, e.tab.Record.ProjectID, e.tab.Record.Repo, e.tab.RepoGit = "shell", "one", root, root != ""
		ts.mu.Unlock()
	}
	repo("/r")
	if on() != "/r" {
		t.Fatal("not there while the shell is")
	}
	repo("")
	if got := on(); got != "" {
		t.Fatalf("still in %q once the shell has left", got)
	}
}

// A session names another project of its repo, by id or name, and a card of
// it as project/b1. A bare id is always its own project's. Another repo's
// board, an archived one's and one that isn't there are refused.
func TestBoardOpsOnAnotherProject(t *testing.T) {
	srv, ts, dir := repoServer(t)
	tab, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	addTo(t, srv, "ab-616", "own", board.Todo, 5)
	addTo(t, srv, "elsewhere", "theirs", board.Todo, 5)
	addTo(t, srv, "gone", "old", board.Todo, 5)
	call := func(op string, args map[string]any, out any) {
		t.Helper()
		if fail := boardCall(t, srv, op, tab, args, out); fail != "" {
			t.Fatalf("%s %v: %s", op, args, fail)
		}
	}
	var c board.Card
	call("board-add", map[string]any{"title": "for one", "project": "One"}, &c)
	if c.ID != "b1" || c.By.Key != "ab-616/1B2" {
		t.Fatalf("added %+v", c)
	}
	call("board-update", map[string]any{"id": "one/b1", "column": "doing"}, &c)
	if c.Title != "for one" || c.On != "ab-616/1B2" {
		t.Fatalf("updated %+v", c)
	}
	call("board-update", map[string]any{"id": "b1", "project": "one", "title": "renamed"}, &c)
	if c.Title != "renamed" {
		t.Fatalf("updated %+v", c)
	}
	call("board-update", map[string]any{"id": "one/b1", "project": "One", "notes": "both"}, &c)
	if c.Notes != "both" {
		t.Fatalf("updated %+v", c)
	}
	call("board-update", map[string]any{"id": "b1", "title": "still own"}, &c)
	if c.By.Key != aKey {
		t.Fatalf("a bare id reached %+v", c)
	}
	var cards []board.Card
	call("board-list", map[string]any{}, &cards)
	if len(cards) != 1 || cards[0].Title != "still own" {
		t.Fatalf("own cards %+v", cards)
	}
	call("board-list", map[string]any{"project": "one"}, &cards)
	if len(cards) != 1 || cards[0].Title != "renamed" {
		t.Fatalf("one's cards %+v", cards)
	}
	var lanes []board.Lane
	call("board-list", map[string]any{"repo": true, "column": "doing"}, &lanes)
	if len(lanes) != 3 || lanes[0].Project != "home" || lanes[0].Cards == nil {
		t.Fatalf("the repo's cards %+v", lanes)
	}
	for _, l := range lanes {
		if want := map[string]int{"one": 1}[l.Project]; len(l.Cards) != want {
			t.Fatalf("%s has %+v in doing", l.Project, l.Cards)
		}
	}
	for _, args := range []map[string]any{
		{"id": "elsewhere/b1", "title": "x"}, {"id": "b1", "project": "elsewhere", "title": "x"},
		{"id": "gone/b1", "title": "x"}, {"id": "nope/b1", "title": "x"}, {"id": "one/b1", "project": "home", "title": "x"},
	} {
		if fail := boardCall(t, srv, "board-update", tab, args, nil); fail == "" {
			t.Errorf("%v wasn't refused", args)
		}
	}
	if fail := boardCall(t, srv, "board-list", tab, map[string]any{"project": "elsewhere"}, nil); !strings.Contains(fail, "elsewhere") {
		t.Errorf("listing another repo's board: %q", fail)
	}
	if fail := boardCall(t, srv, "board-delete", tab, map[string]any{"id": "one/b1"}, nil); fail != "" {
		t.Errorf("a session deleting its own card on another board: %q", fail)
	}
}

// The board moves a card to another project's board, and can take one out of
// an archived project but not put one in.
func TestBoardMovesCardsBetweenLanes(t *testing.T) {
	srv, _, _ := repoServer(t)
	addTo(t, srv, "one", "goes", board.Todo, 5)
	addTo(t, srv, "gone", "saved", board.Todo, 5)
	tab, err := srv.ensureBoardTab("ab-616")
	if err != nil {
		t.Fatal(err)
	}
	var c board.Card
	if fail := boardCall(t, srv, "board-move", tab, map[string]any{"id": "one/b1", "project": "home", "column": "doing"}, &c); fail != "" {
		t.Fatal(fail)
	}
	if c.ID != "b1" || c.Was != "one/b1" || c.Column != board.Doing {
		t.Fatalf("moved %+v", c)
	}
	if _, doing := srv.boardFacts("home"); doing != 1 {
		t.Fatalf("home counts %d doing", doing)
	}
	if fail := boardCall(t, srv, "board-move", tab, map[string]any{"id": "gone/b1", "project": "home"}, &c); fail != "" || c.ID != "b2" {
		t.Fatalf("out of an archived project: %+v, %s", c, fail)
	}
	for _, to := range []string{"gone", "elsewhere", ""} {
		if fail := boardCall(t, srv, "board-move", tab, map[string]any{"id": "home/b1", "project": to}, nil); fail == "" {
			t.Errorf("a move to %q wasn't refused", to)
		}
	}
}

// A card sent goes to its own lane's main agent, not the one of the project
// the board was opened from.
func TestBoardSendsToTheLanesMain(t *testing.T) {
	srv, ts, dir := repoServer(t)
	addTo(t, srv, "one", "for one's main", board.Todo, 5)
	mine, mineOut := sessionTab(t, ts, dir, "main", claude.Done)
	other, otherOut := sessionTab(t, ts, t.TempDir(), "main", claude.Done)
	ts.update(other, func(r *store.TabRecord) bool { r.ProjectID = "one"; return true })
	if srv.mainOf("ab-616") != mine || srv.mainOf("one") != other {
		t.Fatal("not the main agents")
	}
	tab, err := srv.ensureBoardTab("ab-616")
	if err != nil {
		t.Fatal(err)
	}
	var sent board.Sent
	if fail := boardCall(t, srv, "board-send", tab, map[string]any{"id": "one/b1"}, &sent); fail != "" {
		t.Fatal(fail)
	}
	if sent.On != "main" || sent.Column != board.Doing {
		t.Fatalf("sent %+v", sent)
	}
	eventually(t, 10*time.Second, "the card in one's main agent", func() bool { return strings.Contains(typed(otherOut), "for one's main") })
	if got := typed(mineOut); got != "" {
		t.Fatalf("ab-616's main agent got %q", got)
	}
}

// The repo has one board tab: it moves to the project it is opened from.
func TestOneBoardTabPerRepo(t *testing.T) {
	srv, ts, _ := repoServer(t)
	first, err := srv.ensureBoardTab("ab-616")
	if err != nil {
		t.Fatal(err)
	}
	second, err := srv.ensureBoardTab("one")
	if err != nil || second != first {
		t.Fatalf("opened from one: %s, %v; want %s", second, err, first)
	}
	if r := ts.Get(first).Record; r.ProjectID != "one" {
		t.Fatalf("the board tab is in %q", r.ProjectID)
	}
	other, err := srv.ensureBoardTab("elsewhere")
	if err != nil || other == first {
		t.Fatalf("another repo's board: %s, %v", other, err)
	}
	var got board.Lanes
	if fail := boardCall(t, srv, "board-lanes", first, nil, &got); fail != "" || got.From != "one" || len(got.Lanes) != 3 {
		t.Fatalf("%+v, %s", got, fail)
	}
}

// Board tabs saved one to a project, before this, come down to one per repo.
func TestExtraBoardTabsClose(t *testing.T) {
	srv, ts, _ := repoServer(t)
	var ids []string
	for _, p := range []string{"ab-616", "one", "home", "elsewhere"} {
		tab, err := ts.OpenBoard(p)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tab.Record.ID)
	}
	srv.tidyBoardTabs()
	left := func() []string {
		var out []string
		for _, tab := range ts.List() {
			if tab.Record.Kind == "board" {
				out = append(out, tab.Record.ID)
			}
		}
		return out
	}
	want := []string{ids[0], ids[3]}
	eventually(t, 10*time.Second, "the extra board tabs to close", func() bool { return slices.Equal(left(), want) })
}

// With two board tabs open for a repo, the one a window has just put in a pane
// stays, and not the one that was opened first.
func TestTheBoardPutInAPaneIsTheOneThatStays(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	if _, err := srv.work.Create("AB-800", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"ab-616", "ab-700", "ab-800"} {
		if err := srv.work.SetRepo(p, "/r"); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(paths.ProjectDir(p), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	first, err := ts.OpenBoard("ab-700")
	if err != nil {
		t.Fatal(err)
	}
	inPane, err := ts.OpenBoard("ab-616") // listed first, as its project is
	if err != nil {
		t.Fatal(err)
	}
	c.showPanes(ids["b1"], inPane.Record.ID)
	c.send(protocol.Message{Type: protocol.TypeBoard, Project: "ab-800", Tab: inPane.Record.ID, Stay: true})
	if got := c.next("the board", isType(protocol.TypeBoard)); got.Tab != inPane.Record.ID {
		t.Fatalf("the board is %s, want the one in the pane, %s", got.Tab, inPane.Record.ID)
	}
	eventually(t, 10*time.Second, "the other to close", func() bool { return ts.Get(first.Record.ID) == nil })
	if tab := ts.Get(inPane.Record.ID); tab == nil || tab.Record.ProjectID != "ab-800" {
		t.Fatalf("the one in the pane is %+v", tab)
	}
	// One that has gone isn't kept: the repo's own is.
	c.send(protocol.Message{Type: protocol.TypeBoard, Project: "ab-616", Tab: first.Record.ID, Stay: true})
	if got := c.next("the board again", isType(protocol.TypeBoard)); got.Tab != inPane.Record.ID {
		t.Fatalf("the board is %s", got.Tab)
	}
}

// The window that opens the board from another project is moved to it there.
func TestWindowTakesTheBoardAlong(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	for _, p := range []string{"ab-616", "ab-700"} {
		if err := srv.work.SetRepo(p, "/r"); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(paths.ProjectDir(p), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	c.show(ids["a2"], 80, 24, ids["a2"])
	c.inProjectNow("ab-616")
	c.send(protocol.Message{Type: protocol.TypeBoard, Project: "ab-616"})
	board := c.movedTo("", "ab-616")
	c.pick(ids["b1"], 80, 24, ids["b1"])
	c.inProjectNow("ab-700")
	c.send(protocol.Message{Type: protocol.TypeBoard, Project: "ab-700"})
	c.movedTo(board, "ab-700")
	if r := ts.Get(board).Record; r.ProjectID != "ab-700" {
		t.Fatalf("the board is in %q", r.ProjectID)
	}
}

// The board tab is told which of the sessions on cards in progress are at
// work or need the user, and an edit to a card that has changed is refused.
func TestBoardSaysWhoIsAtWork(t *testing.T) {
	srv, ts, dir := repoServer(t)
	mainTab(t, ts, dir, claude.Working)
	project := "ab-616"
	for _, c := range []board.Card{
		{Title: "one", Column: board.Doing, On: "main"}, {Title: "two", Column: board.Done, On: "main"},
		{Title: "three", Column: board.Doing, On: "9Z9"}, {Title: "four", Column: board.Doing},
	} {
		b, err := srv.boardFor(project)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Add(c, time.Unix(5, 0)); err != nil {
			t.Fatal(err)
		}
	}
	tab, err := srv.ensureBoardTab(project)
	if err != nil {
		t.Fatal(err)
	}
	var got board.Lanes
	if fail := boardCall(t, srv, "board-lanes", tab, nil, &got); fail != "" {
		t.Fatal(fail)
	}
	for _, l := range got.Lanes {
		if want := map[string]string{"main": board.OnWorking}; l.Project == project && !maps.Equal(l.Now, want) || l.Project != project && l.Now != nil {
			t.Errorf("%s: %v", l.Project, l.Now)
		}
	}
	args := map[string]any{"id": "b1", "title": "mine", "was": board.Text{Title: "not one"}}
	if fail := boardCall(t, srv, "board-update", tab, args, nil); fail != board.ErrChanged.Error() {
		t.Errorf("a stale edit: %q", fail)
	}
}

// harnessTab is the main harness, at the top level.
func harnessTab(t *testing.T, ts *Tabs, dir string) string {
	t.Helper()
	id, _ := sessionTab(t, ts, dir, "", claude.Done)
	inProject(ts, id, "", roles.Harness, "", "")
	return id
}

// The harness has no board of its own, and reaches every open project's by
// name, in any repo.
func TestTheHarnessUsesTheBoards(t *testing.T) {
	srv, ts, dir := repoServer(t)
	top := harnessTab(t, ts, dir)
	call := func(op string, args map[string]any, out any) string {
		t.Helper()
		return boardCall(t, srv, op, top, args, out)
	}
	for op, args := range map[string]map[string]any{"board-list": {}, "board-add": {"title": "x"}, "board-update": {"id": "b1"}, "board-delete": {"id": "b1"}} {
		if fail := call(op, args, nil); fail != errNameTheProject.Error() {
			t.Errorf("%s with no project: %q", op, fail)
		}
	}
	var c board.Card
	if fail := call("board-add", map[string]any{"title": "from the top", "project": "Elsewhere", "column": "doing"}, &c); fail != "" || c.By.Name() != "Main harness" || c.On != "" {
		t.Fatalf("added %+v, %q", c, fail)
	}
	if fail := call("board-update", map[string]any{"id": "elsewhere/b1", "title": "renamed"}, &c); fail != "" || c.Title != "renamed" {
		t.Fatalf("updated %+v, %q", c, fail)
	}
	if fail := call("board-move", map[string]any{"id": "elsewhere/b1", "project": "One"}, &c); fail != "" || c.Was != "elsewhere/b1" {
		t.Fatalf("moved %+v, %q", c, fail)
	}
	var cards []board.Card
	if fail := call("board-list", map[string]any{"project": "one"}, &cards); fail != "" || len(cards) != 1 {
		t.Fatalf("listed %+v, %q", cards, fail)
	}
	var lanes []board.Lane
	if fail := call("board-list", map[string]any{"project": "one", "repo": true}, &lanes); fail != "" || len(lanes) != 3 {
		t.Fatalf("the repo's lanes %+v, %q", lanes, fail)
	}
	if fail := call("board-add", map[string]any{"title": "x", "project": "gone"}, nil); !strings.Contains(fail, `no open project is called "gone"`) {
		t.Errorf("adding to an archived one: %q", fail)
	}
	if fail := call("board-delete", map[string]any{"id": "one/b1"}, nil); fail != "" {
		t.Error(fail)
	}
	if fail := call("board-move", map[string]any{"id": "b1", "project": "one"}, nil); !strings.Contains(fail, "project-id/b1") {
		t.Errorf("a move of a bare id: %q", fail)
	}
	// Any card, not only those it added.
	addTo(t, srv, "elsewhere", "the user's", board.Todo, 5)
	for _, op := range []string{"board-delete", "board-restore"} {
		if fail := call(op, map[string]any{"id": "elsewhere/b2"}, nil); fail != "" {
			t.Errorf("%s: %q", op, fail)
		}
	}
	if fail := call("board-move", map[string]any{"id": "elsewhere/b2", "project": "one"}, nil); fail != "" {
		t.Error(fail)
	}
}

// A session moves a card it added to another project of its repo, and a main
// agent any card.
func TestSessionsMoveCards(t *testing.T) {
	srv, ts, dir := repoServer(t)
	session, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	main, _ := sessionTab(t, ts, dir, "main", claude.Done)
	if err := srv.work.SetMain("ab-616", main); err != nil {
		t.Fatal(err)
	}
	addTo(t, srv, "ab-616", "the user's", board.Todo, 5)
	boardCall(t, srv, "board-add", session, map[string]any{"title": "its own"}, nil)
	var c struct {
		board.Card
		Undo string
	}
	if fail := boardCall(t, srv, "board-move", session, map[string]any{"id": "b1", "project": "One"}, nil); fail != errNotItsCard.Error() {
		t.Errorf("a session moved the user's: %q", fail)
	}
	if fail := boardCall(t, srv, "board-move", session, map[string]any{"id": "b2", "project": "One"}, &c); fail != "" || c.Was != "ab-616/b2" || !strings.Contains(c.Undo, "ab-616") || !strings.Contains(c.Undo, "one/b1") {
		t.Errorf("moved %+v, %q", c, fail)
	}
	if fail := boardCall(t, srv, "board-move", main, map[string]any{"id": "b1", "project": "one"}, &c); fail != "" || c.Title != "the user's" {
		t.Errorf("a main agent moved %+v, %q", c, fail)
	}
	at := c.ID
	// To doing it has whoever moved it, as a move on one board does.
	boardCall(t, srv, "board-add", main, map[string]any{"title": "started there"}, &c)
	if fail := boardCall(t, srv, "board-move", main, map[string]any{"id": c.ID, "project": "one", "column": "doing"}, &c); fail != "" || c.On != "ab-616/main" {
		t.Errorf("%q is on it, %q", c.On, fail)
	}
	if fail := boardCall(t, srv, "board-move", main, map[string]any{"id": at, "from": "One", "project": "ab-616"}, &c); fail != "" || c.Was != "one/"+at {
		t.Errorf("back from the project named: %+v, %q", c, fail)
	}
	for _, args := range []map[string]any{{"do": "delete", "title": "x"}, {"do": "burn"}, {"do": "leave", "take": true}, {"moveTo": "one", "notes": "x"}} {
		args["id"] = c.ID
		if fail := boardCall(t, srv, "board-update", main, args, nil); fail != errAlone.Error() {
			t.Errorf("%v gave %q", args, fail)
		}
	}
	for _, to := range []string{"gone", "elsewhere", ""} {
		if fail := boardCall(t, srv, "board-move", main, map[string]any{"id": "one/b1", "project": to}, nil); fail == "" {
			t.Errorf("a move to %q wasn't refused", to)
		}
	}
}

// An archived project's cards can be read, by name or beside the repo's, and
// not changed.
func TestReadingAnArchivedProjectsCards(t *testing.T) {
	srv, ts, dir := repoServer(t)
	session, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	addTo(t, srv, "gone", "left behind", board.Todo, 5)
	var cards []board.Card
	if fail := boardCall(t, srv, "board-list", session, map[string]any{"project": "Gone"}, &cards); fail != "" || len(cards) != 1 || cards[0].Title != "left behind" {
		t.Fatalf("%+v, %q", cards, fail)
	}
	has := func(args map[string]any) bool {
		var lanes []board.Lane
		if fail := boardCall(t, srv, "board-list", session, args, &lanes); fail != "" {
			t.Fatal(fail)
		}
		return slices.ContainsFunc(lanes, func(l board.Lane) bool { return l.Project == "gone" && l.Archived })
	}
	if has(map[string]any{"repo": true}) || !has(map[string]any{"repo": true, "archived": true}) {
		t.Error("the archived lane should show only when asked for")
	}
	if !has(map[string]any{"archived": true}) {
		t.Error("archived by itself doesn't give the archived lane")
	}
	for _, with := range []string{"repo", "archived"} {
		if fail := boardCall(t, srv, "board-list", session, map[string]any{"deleted": true, with: true}, nil); !strings.Contains(fail, "one project at a time") {
			t.Errorf("deleted with %s: %q", with, fail)
		}
	}
	for op, args := range map[string]map[string]any{"board-update": {"id": "gone/b1", "title": "x"}, "board-delete": {"id": "gone/b1"}, "board-restore": {"id": "gone/b1"}, "board-move": {"id": "gone/b1", "project": "one"}} {
		if fail := boardCall(t, srv, op, session, args, nil); !strings.Contains(fail, "no open project") {
			t.Errorf("%s: %q", op, fail)
		}
	}
}

// A float over a main agent or the harness isn't one.
func TestAFloatOverAMainAgentIsNotOne(t *testing.T) {
	srv, ts, dir := repoServer(t)
	main, _ := sessionTab(t, ts, dir, "main", claude.Done)
	if err := srv.work.SetMain("ab-616", main); err != nil {
		t.Fatal(err)
	}
	top := harnessTab(t, ts, dir)
	over := func(owner string) string {
		id, _ := sessionTab(t, ts, dir, "", claude.Done)
		ts.update(id, func(r *store.TabRecord) bool { r.FloatOf, r.ProjectID, r.Title = owner, "", ""; return true })
		return id
	}
	addTo(t, srv, "ab-616", "the user's", board.Todo, 5)
	addTo(t, srv, "ab-616", "deleted", board.Todo, 5)
	on := addTo(t, srv, "ab-616", "taken", board.Doing, 5)
	b, _ := srv.boardFor("ab-616")
	who := "1B1"
	if _, err := b.Update(on.ID, board.Change{On: &who}, time.Unix(6, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Delete("b2", nil, srv.clock()); err != nil {
		t.Fatal(err)
	}
	ops := map[string]map[string]any{
		"board-delete": {"id": "ab-616/b1"}, "board-restore": {"id": "ab-616/b2"}, "board-move": {"id": "ab-616/b1", "project": "one"},
	}
	for _, c := range []struct{ caller, want string }{{over(main), errNotItsCard.Error()}, {over(top), errNotInProject.Error()}} {
		for op, args := range ops {
			if fail := boardCall(t, srv, op, c.caller, args, nil); fail != c.want {
				t.Errorf("%s gave %q, want %q", op, fail, c.want)
			}
		}
		if fail := boardCall(t, srv, "board-update", c.caller, map[string]any{"id": "ab-616/b3", "take": false}, nil); fail == "" {
			t.Error("a float took somebody else off a card")
		}
	}
	// A float has the cards that the tab it's over added.
	var own board.Card
	if fail := boardCall(t, srv, "board-add", main, map[string]any{"title": "main's"}, &own); fail != "" {
		t.Fatal(fail)
	}
	for _, op := range []string{"board-delete", "board-restore"} {
		if fail := boardCall(t, srv, op, over(main), map[string]any{"id": own.ID}, nil); fail != "" {
			t.Errorf("%s of a card the tab under it added: %q", op, fail)
		}
	}
	// The main agent itself may do each.
	for _, op := range []string{"board-restore", "board-delete", "board-move"} {
		args := ops[op]
		if op == "board-move" {
			args = map[string]any{"id": "ab-616/b2", "project": "one"}
		}
		if fail := boardCall(t, srv, op, main, args, nil); fail != "" {
			t.Errorf("the main agent's %s: %q", op, fail)
		}
	}
	if fail := boardCall(t, srv, "board-update", main, map[string]any{"id": "ab-616/b3", "take": false}, nil); fail != "" {
		t.Error(fail)
	}
}

// A session reopened in another tab still has the cards it added.
func TestAReopenedSessionKeepsItsCards(t *testing.T) {
	srv, ts, dir := repoServer(t)
	was, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	now, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	boardCall(t, srv, "board-add", was, map[string]any{"title": "x"}, nil)
	if fail := boardCall(t, srv, "board-delete", now, map[string]any{"id": "b1"}, nil); fail != errNotItsCard.Error() {
		t.Fatalf("before it's reopened: %q", fail)
	}
	ts.record.Reopened(ts.Get(was).Record, now)
	if fail := boardCall(t, srv, "board-delete", now, map[string]any{"id": "b1"}, nil); fail != "" {
		t.Error(fail)
	}
}
