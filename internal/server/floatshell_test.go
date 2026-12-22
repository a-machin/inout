package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// This file tests the shells that belong to a float: to a project, or to no
// one, and never to a tab.

// floatShell opens a shell of project's, "" for a global one.
func floatShell(t *testing.T, ts *Tabs, project string) string {
	t.Helper()
	tab, err := ts.NewFloatShell(project, os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return tab.Record.ID
}

// askShell asks for a shell of project's as a window does, with tab open,
// and gives the one the server answers with.
func askShell(t *testing.T, c *testClient, project, tab string) protocol.TabInfo {
	t.Helper()
	c.send(protocol.Message{Type: protocol.TypeNew, ID: "float-1", Kind: "shell", FloatShell: true, Project: project, Tab: tab})
	var listed []protocol.TabInfo
	m := c.next("the answer", func(m protocol.Message) bool {
		if m.Type == protocol.TypeTabs {
			listed = m.Tabs
		}
		return m.ID == "float-1"
	})
	if m.Type != protocol.TypeNew {
		t.Fatalf("answered %+v", m)
	}
	i := slices.IndexFunc(listed, func(t protocol.TabInfo) bool { return t.ID == m.Tab })
	if i < 0 {
		t.Fatalf("answered with %s, which no list sent before has", m.Tab)
	}
	return listed[i]
}

// runs reports whether tab id is listed with its program running.
func runs(ts *Tabs, id string) bool {
	tab := ts.Get(id)
	return tab != nil && isRunning(tab.Term.ProgramPID())
}

// wantKept checks the tabs outlast what just happened.
func wantKept(t *testing.T, ts *Tabs, after string, tabs ...string) {
	t.Helper()
	time.Sleep(300 * time.Millisecond)
	for _, id := range tabs {
		if !runs(ts, id) {
			t.Errorf("%s: shell %s has gone", after, id)
		}
	}
}

func TestFloatShellIsNotInTheBar(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	info := askShell(t, c, "sd-616", ids["b1"])
	if !info.FloatShell || info.ProjectID != "sd-616" || info.FloatOf != "" || info.Kind != "shell" {
		t.Fatalf("the window is told %+v", info)
	}
	r := ts.Get(info.ID).Record
	if r.InBar() || !r.InFloat() || r.Emoji != "" {
		t.Fatalf("record %+v", r)
	}
	if order := recordIDs(treeOrder(tabRecords(ts.List()), "sd-616")); slices.Contains(order, info.ID) {
		t.Fatalf("the project's tabs %v have the shell", order)
	}
	var list []listedTab
	opAnswer(t, srv, "list", ids["main"], nil, &list)
	if slices.ContainsFunc(list, func(l listedTab) bool { return l.ID == info.ID }) {
		t.Fatal("list has the shell")
	}
	// It's always a new one.
	if again := askShell(t, c, "sd-616", ids["b1"]); again.ID == info.ID {
		t.Fatal("a second ask gave the first shell")
	}
}

func TestFloatShellStartsInTheProjectFolder(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	info := askShell(t, c, "sd-616", ids["b1"])
	want := realDir(paths.ProjectDir("sd-616"))
	eventually(t, 5*time.Second, "the shell to be in "+want, func() bool { return realDir(liveCwd(ts.Get(info.ID))) == want })
}

func TestGlobalShellStartsInTheOpenTabsFolder(t *testing.T) {
	_, ts, _, c := projectWindow(t)
	dir := t.TempDir()
	open, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	info := askShell(t, c, "", open.Record.ID)
	if !info.FloatShell || info.ProjectID != "" {
		t.Fatalf("the window is told %+v", info)
	}
	eventually(t, 5*time.Second, "the shell to be in "+dir, func() bool { return realDir(liveCwd(ts.Get(info.ID))) == realDir(dir) })
}

func TestFloatShellOutlivesTheMainAgent(t *testing.T) {
	_, ts, ids, _ := projectWindow(t)
	shell := floatShell(t, ts, "sd-616")
	for _, name := range []string{"a2", "main"} {
		ts.Close(ids[name])
		eventually(t, 5*time.Second, name+" to close", func() bool { return ts.Get(ids[name]) == nil })
	}
	wantKept(t, ts, "its project's sessions ended", shell)
}

func TestGlobalShellOutlivesTheHarness(t *testing.T) {
	_, ts, ids, _ := projectWindow(t)
	shell := floatShell(t, ts, "")
	ts.Close(ids["harness"])
	eventually(t, 5*time.Second, "the harness to close", func() bool { return ts.Get(ids["harness"]) == nil })
	wantKept(t, ts, "the main harness ended", shell)
}

func TestArchivingClosesItsShells(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	its, others, global := floatShell(t, ts, "sd-616"), floatShell(t, ts, "sd-700"), floatShell(t, ts, "")
	c.send(protocol.Message{Type: protocol.TypeArchiveProject, Project: "sd-616"})
	eventually(t, 10*time.Second, "the project's tabs and shell to close", func() bool {
		return ts.Get(ids["main"]) == nil && ts.Get(ids["a2"]) == nil && ts.Get(its) == nil
	})
	wantKept(t, ts, "archiving sd-616", others, global)
}

// A project archived while its shell and session are still to be brought back
// has them closed once they are, the session into the closed tabs, rather than
// left running where nothing shows it.
func TestArchivingWhileAShellIsStillToComeBack(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	shell := func(id, project string) store.TabRecord {
		return store.TabRecord{ID: id, Kind: "shell", Cwd: os.TempDir(), ProjectID: project, FloatShell: true, Order: 9}
	}
	session := shell("session", "sd-616")
	session.FloatShell = false
	records := prepareStart(ts, []store.TabRecord{shell("its", "sd-616"), session, shell("others", "sd-700"), shell("global", "")})
	c.send(protocol.Message{Type: protocol.TypeArchiveProject, Project: "sd-616"})
	eventually(t, 10*time.Second, "the project's open tabs to close", func() bool { return ts.Get(ids["main"]) == nil && ts.Get(ids["a2"]) == nil })
	ts.restore(records)
	eventually(t, 10*time.Second, "its shell to close", func() bool { return ts.Get("its") == nil })
	wantKept(t, ts, "archiving sd-616", "others", "global")
	eventually(t, 10*time.Second, "the session to be in the closed tabs", func() bool {
		return ts.Get("session") == nil &&
			slices.ContainsFunc(ts.ClosedTabs(), func(c closedTab) bool { return c.Record.ID == "session" })
	})
}

// startAgain is a server starting as run starts one, from what is saved.
func startAgain(t *testing.T) (*Server, *Tabs) {
	t.Helper()
	ws, records, err := loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	records = prepareStart(ts, records)
	srv := newServer(ts, "test")
	t.Cleanup(srv.close)
	srv.work = ws
	ts.restore(records)
	return srv, ts
}

// One that couldn't be reached as its project was archived is brought back by
// a later start, which closes it.
func TestStartClosesAnArchivedProjectsShell(t *testing.T) {
	setup(t)
	ws, err := loadProjects()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"SD-616", "SD-700"} {
		if _, err := ws.Create(name, "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := ws.Archive("sd-616"); err != nil {
		t.Fatal(err)
	}
	first := newTabs(t)
	its, others, global := floatShell(t, first, "sd-616"), floatShell(t, first, "sd-700"), floatShell(t, first, "")
	pid := pidOf(first, its)
	first.DetachAll()
	_, next := startAgain(t)
	eventually(t, 10*time.Second, "the archived project's shell to end", func() bool { return next.Get(its) == nil && !isRunning(pid) })
	wantKept(t, next, "the start", others, global)
}

// A projects store that can't be read leaves the server knowing no projects,
// which is no reason to end what runs in them.
func TestStartKeepsTheShellsOfProjectsItCantRead(t *testing.T) {
	setup(t)
	first := newTabs(t)
	shell := floatShell(t, first, "sd-616")
	pid := pidOf(first, shell)
	first.DetachAll()
	if err := os.WriteFile(paths.ProjectsFile(), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, next := startAgain(t)
	if got := srv.work.List(); len(got) != 0 {
		t.Fatalf("the server has projects %+v, want none", got)
	}
	time.Sleep(time.Second) // a shell being closed would have gone by now
	if !runs(next, shell) || pidOf(next, shell) != pid {
		t.Fatal("the shell isn't listed and running the program it was")
	}
	// A new one is still refused, as its project isn't there.
	if _, err := next.NewFloatShell("sd-616", os.TempDir()); err == nil {
		t.Fatal("a new shell opened for a project that isn't there")
	}
}

func TestNewShellRefusedForAnArchivedProject(t *testing.T) {
	srv, ts, _, c := projectWindow(t)
	if err := srv.work.Archive("sd-700"); err != nil {
		t.Fatal(err)
	}
	before := len(ts.List())
	for _, project := range []string{"sd-700", "nope"} {
		c.send(protocol.Message{Type: protocol.TypeNew, ID: "float-1", Kind: "shell", FloatShell: true, Project: project})
		if m := c.next("an answer", func(m protocol.Message) bool { return m.ID == "float-1" }); m.Type != protocol.TypeError || m.Text == "" {
			t.Fatalf("a shell of %s answered %+v", project, m)
		}
	}
	if got := len(ts.List()); got != before {
		t.Fatalf("%d tabs, want %d", got, before)
	}
	// Archived while its program starts, it's closed again.
	launchedHook(func(string) {
		if err := srv.work.Archive("sd-616"); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(func() { addLaunched.Store(nil) })
	if tab, err := ts.NewFloatShell("sd-616", os.TempDir()); err == nil {
		t.Fatalf("archived as it started, it opened as %s", tab.Record.ID)
	}
	eventually(t, 5*time.Second, "the late shell to close", func() bool { return len(ts.List()) == before })
}

func TestRestartKeepsFloatShells(t *testing.T) {
	setup(t)
	first := newTabs(t)
	a, b := floatShell(t, first, "sd-616"), floatShell(t, first, "")
	pids := map[string]int{a: pidOf(first, a), b: pidOf(first, b)}
	first.DetachAll()
	// One whose program was lost is started again.
	records := append(saved(t), store.TabRecord{ID: "lost", Kind: "shell", Cwd: os.TempDir(), Argv: []string{"/bin/sh", "-l"},
		ProjectID: "sd-616", FloatShell: true, Order: 9})
	next := newTabs(t)
	Start(next, records)
	if got := ids(next.List()); !slices.Equal(got, []string{a, b, "lost"}) {
		t.Fatalf("listed %v, want %v", got, []string{a, b, "lost"})
	}
	for id, project := range map[string]string{a: "sd-616", b: "", "lost": "sd-616"} {
		r := next.Get(id).Record
		if !r.FloatShell || r.ProjectID != project || !runs(next, id) {
			t.Errorf("%s came back as %+v", id, r)
		}
		if pid, was := pidOf(next, id), pids[id]; was != 0 && pid != was {
			t.Errorf("%s runs as %d, was %d", id, pid, was)
		}
	}
}

// oldShells is records as the build before this one saved them.
func oldShells() []store.TabRecord {
	return []store.TabRecord{
		{ID: "h", Kind: "claude", Role: roles.Harness, Order: 0},
		{ID: "s", Kind: "claude", ProjectID: "sd-616", Pins: []store.Pin{{ID: "p1", Text: "x"}}, Order: 1},
		{ID: "ofHarness", Kind: "shell", FloatOf: "h", Order: 2},
		{ID: "ofSession", Kind: "claude", FloatOf: "s", Order: 3},
		{ID: "ofGone", Kind: "shell", FloatOf: "gone", Order: 4},
		{ID: "pin", Kind: "command", FloatOf: "s", Pin: "p1", Order: 5},
		{ID: "space", Kind: "command", FloatOf: "s", Space: "decisions/decisions.main", Order: 6},
		{ID: "panel", Kind: "panel", PanelOf: "fake/side", Order: 7},
	}
}

// newShells is oldShells as this build has them.
func newShells() []store.TabRecord {
	want := oldShells()
	want[2].FloatOf, want[2].FloatShell = "", true
	want[3].FloatOf, want[3].FloatShell, want[3].ProjectID = "", true, "sd-616"
	want[4].FloatOf, want[4].FloatShell = "", true
	return want
}

func TestOldShellsBecomeFloatShells(t *testing.T) {
	old := oldShells()
	if got := asFloatShells(old); !reflect.DeepEqual(got, newShells()) {
		t.Fatalf("converted to\n%+v\nwant\n%+v", got, newShells())
	}
	if !reflect.DeepEqual(old, oldShells()) {
		t.Fatal("the records given were changed")
	}
	// A starting server reads them so.
	setup(t)
	if err := store.Save(paths.Tabs(), oldShells()); err != nil {
		t.Fatal(err)
	}
	_, records, err := loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		if want := strings.HasPrefix(r.ID, "of"); r.FloatShell != want {
			t.Errorf("a starting server has %s with floatShell %v", r.ID, r.FloatShell)
		}
	}
}

// When groups couldn't be made into projects, a shell's owner has no project
// yet. Its shell stays the owner's, running, until a start that can tell.
func TestOldShellsWaitForTheProjectsUpgrade(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	owner, err := first.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	first.update(owner.Record.ID, func(r *store.TabRecord) bool { r.Group = "Dev Env"; return true })
	shell := shellOf(t, first, owner.Record.ID)
	pid := pidOf(first, shell)
	first.DetachAll()

	// A project's folder can't be made.
	if err := os.WriteFile(paths.Projects(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, records, err := loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	second := newTabs(t)
	Start(second, records)
	tab := second.Get(shell)
	if tab == nil || tab.Record.FloatShell || tab.Record.FloatOf != owner.Record.ID || pidOf(second, shell) != pid {
		t.Fatalf("after the failed upgrade the shell is %+v", tab)
	}
	second.DetachAll()

	if err := os.Remove(paths.Projects()); err != nil {
		t.Fatal(err)
	}
	if _, records, err = loadState(time.Now()); err != nil {
		t.Fatal(err)
	}
	third := newTabs(t)
	Start(third, records)
	tab = third.Get(shell)
	if tab == nil || !tab.Record.FloatShell || tab.Record.ProjectID != "dev-env" || pidOf(third, shell) != pid {
		t.Fatalf("after the upgrade the shell is %+v", tab)
	}
}

func TestConvertingTwiceIsTheSame(t *testing.T) {
	once := asFloatShells(oldShells())
	if twice := asFloatShells(once); !reflect.DeepEqual(twice, newShells()) {
		t.Fatalf("converted again to\n%+v\nwant\n%+v", twice, newShells())
	}
}

// A server stopped with some of the shells back and others not yet leaves
// them all to the next.
func TestRestartPartWayThroughConverting(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	owner, err := first.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	inProject(first, owner.Record.ID, "sd-616", "", "", "")
	pids := map[string]int{}
	for range 3 {
		id := shellOf(t, first, owner.Record.ID)
		pids[id] = pidOf(first, id)
	}
	first.DetachAll()

	second := newTabs(t)
	records := prepareStart(second, asFloatShells(saved(t)))
	run := &restoreRun{}
	for _, r := range records[:2] { // the owner and one shell
		if !second.startOne(r, "", run) {
			t.Fatal("the second server stopped early")
		}
	}
	got := len(second.List())
	second.DetachAll()
	if got != 2 {
		t.Fatalf("the second server had brought back %d, want 2", got)
	}

	third := newTabs(t)
	Start(third, asFloatShells(saved(t)))
	if got := len(third.List()); got != 4 {
		t.Fatalf("the third server has %v, want the owner and 3 shells", ids(third.List()))
	}
	for id, pid := range pids {
		tab := third.Get(id)
		if tab == nil || !tab.Record.FloatShell || tab.Record.FloatOf != "" || tab.Record.ProjectID != "sd-616" {
			t.Fatalf("shell %s came back as %+v", id, tab)
		}
		if got := pidOf(third, id); got != pid || !isRunning(pid) {
			t.Errorf("shell %s runs as %d, was %d", id, got, pid)
		}
	}
}

// The build before this one shows a shell as an ordinary session: in the
// bar, in its project, and with no owner whose going would close it.
func TestOlderBuildReadsTheRecords(t *testing.T) {
	type oldRecord struct {
		ID        string `json:"id"`
		Kind      string `json:"kind"`
		FloatOf   string `json:"floatOf,omitempty"`
		PanelOf   string `json:"panelOf,omitempty"`
		ProjectID string `json:"projectId,omitempty"`
	}
	setup(t)
	if err := store.Save(paths.Tabs(), asFloatShells(oldShells())); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(paths.Tabs())
	if err != nil {
		t.Fatal(err)
	}
	var got []oldRecord
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	shells := 0
	for _, r := range got {
		if !strings.HasPrefix(r.ID, "of") {
			continue
		}
		shells++
		if r.FloatOf != "" || r.PanelOf != "" || r.ID == "ofSession" && r.ProjectID != "sd-616" {
			t.Errorf("an older build reads %+v", r)
		}
	}
	if shells != 3 {
		t.Fatalf("it reads %d shells, want 3", shells)
	}
}

// gotoShell has the window told to show shell of project, and checks it was
// sent a list with the shell first and wasn't moved.
func gotoShell(t *testing.T, srv *Server, c *testClient, shell, project string, do func()) {
	t.Helper()
	w := window(srv)
	on, in := w.focusedNow(), w.projectNow()
	c.none("stale messages", 200*time.Millisecond, func(protocol.Message) bool { return false })
	do()
	listed := false
	m := c.next("to be sent to the shell", func(m protocol.Message) bool {
		if m.Type == protocol.TypeTabs {
			listed = slices.ContainsFunc(m.Tabs, func(t protocol.TabInfo) bool { return t.ID == shell && t.ProjectID == project })
		}
		return m.Type == protocol.TypeShell
	})
	if m.Tab != shell || m.Project != project || !listed {
		t.Fatalf("sent %+v, listed before it: %v; want shell %s of %q", m, listed, shell, project)
	}
	if w.focusedNow() != on || w.projectNow() != in {
		t.Fatalf("the server moved the window to %s in %q", w.focusedNow(), w.projectNow())
	}
}

func TestGotoAShellSendsItsFloat(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.inProjectNow("sd-700")
	for _, project := range []string{"sd-616", ""} {
		shell := floatShell(t, ts, project)
		gotoShell(t, srv, c, shell, project, func() {
			if _, fail := opCall(t, srv, "goto", ids["main"], map[string]any{"id": shell}); fail != "" {
				t.Fatal(fail)
			}
		})
	}
}

// Reopening a closed tab whose conversation is open in a shell goes to the
// shell, in its float.
func TestReopeningGoesToTheShellWithItsClaude(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.inProjectNow("sd-700")
	shell := floatShell(t, ts, "sd-616")
	withSession(ts, shell, "sess-x")
	ts.update(ids["a2"], func(r *store.TabRecord) bool { r.Kind, r.ClaudeSession = "claude", "sess-x"; return true })
	ts.Close(ids["a2"])
	eventually(t, 5*time.Second, "a2 to close", func() bool { return ts.Get(ids["a2"]) == nil })
	gotoShell(t, srv, c, shell, "sd-616", func() { c.send(protocol.Message{Type: protocol.TypeReopen, Tab: ids["a2"]}) })
}

func TestFloatShellNewsIsItsOwn(t *testing.T) {
	for _, project := range []string{"P", ""} {
		t.Run("in project "+project, func(t *testing.T) {
			srv, ts, n, id, _ := notifyServer(t, true)
			inProject(ts, id, "P", "", "main", "")
			shell := floatShell(t, ts, project)
			ts.Rename(shell, "try a fix")
			newest := func(want string) {
				t.Helper()
				e := srv.history.list()[0]
				if e.Tab != shell || e.Name != "try a fix" || e.Kind != want || e.Project != project {
					t.Fatalf("recorded %+v, want %s of the shell %s in project %q", e, want, shell, project)
				}
			}
			asks(t, ts, shell, "Which region?")
			newest(protocol.NotifyNeedsYou)
			if got, want := n.take(), []string{"InOut: try a fix needs you: Which region?"}; !slices.Equal(got, want) {
				t.Fatalf("notified %q, want %q", got, want)
			}
			if got, fail := lookCall(t, srv, shell, "See this"); got != "flagged" {
				t.Fatalf("look answered %q, %q", got, fail)
			}
			newest(protocol.NotifyLook)
			if line, _ := look(ts, id); line != "" {
				t.Fatalf("the main agent is lit up with %q", line)
			}
			syscall.Kill(pidOf(ts, shell), syscall.SIGKILL)
			eventually(t, 10*time.Second, "the stopped entry", func() bool { return srv.history.list()[0].Kind == protocol.NotifyStopped })
			newest(protocol.NotifyStopped)
		})
	}
}

func TestWhoamiInAFloatShell(t *testing.T) {
	srv, ts, ids, _ := projectWindow(t)
	shell := floatShell(t, ts, "sd-616")
	withState(ts, shell, "s-shell", claude.Working)
	withState(ts, ids["main"], "s-main", claude.Done)
	raw, fail := rawCall(t, srv, "whoami", shell, nil)
	if fail != "" {
		t.Fatal(fail)
	}
	var got listedTab
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != shell || got.Project != "sd-616" || got.ProjectName != "SD-616" || got.Main != ids["main"] ||
		got.State != "working" || got.Role != "" || got.Key != "" {
		t.Fatalf("whoami %+v", got)
	}
	if strings.Contains(string(raw), `"number"`) {
		t.Fatalf("whoami gives a number: %s", raw)
	}
	// Everything else always has one, 0 or not.
	if raw, err := json.Marshal(listedTab{}); err != nil || !strings.Contains(string(raw), `"number":0`) {
		t.Fatalf("a listed tab is %s, %v", raw, err)
	}
}

// What a shell's Claude opens is in the shell's project with nothing above
// it, as no tab of the list is the shell.
func TestTabOpenedFromAFloatShell(t *testing.T) {
	srv, ts, _, _ := projectWindow(t)
	for _, project := range []string{"sd-616", ""} {
		shell := floatShell(t, ts, project)
		for _, under := range []bool{false, true} {
			id, fail := opCall(t, srv, "new-tab", shell, map[string]any{"kind": "command", "argv": []string{"sleep", "60"}, "under": under})
			if fail != "" {
				t.Fatal(fail)
			}
			if r := ts.Get(id).Record; r.ProjectID != project || r.Parent != "" || r.OpenedBy == nil || r.OpenedBy.Tab != shell {
				t.Errorf("from a shell of %q, under %v: %+v", project, under, r)
			}
		}
	}
}

// A window in a project with nothing open but a shell opens a new tab in the
// project, not at the top level.
func TestNewTabWithOnlyAShellOpen(t *testing.T) {
	srv, ts, _, c, _ := emptyProject(t, true)
	shell := floatShell(t, ts, "sd-800")
	c.over(srv, shell, "")
	id := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, Kind: "shell"})
	if r := ts.Get(id).Record; r.ProjectID != "sd-800" || !r.InBar() {
		t.Fatalf("opened %+v, want a tab of sd-800", r)
	}
}

// Nothing of a tab's own opens on a shell.
func TestNoFloatOverAFloatShell(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	shell := floatShell(t, ts, "")
	if _, err := ts.OpenPin(shell, "pin"); err == nil || !strings.Contains(err.Error(), "no such tab") {
		t.Errorf("a pin opened on a shell: %v", err)
	}
	if _, err := ts.OpenSpace(shell, "fake", t.TempDir(), notesSpace, nil); err == nil {
		t.Error("a space opened on a shell")
	}
	if err := ts.AddPin(shell, "text"); err == nil {
		t.Error("text was pinned to a shell")
	}
}

func TestForumPostsNotGivenToAFloatShell(t *testing.T) {
	srv, ts, dir := forumServer(t)
	if _, err := srv.work.Create("SD-616", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	main, _ := sessionTab(t, ts, dir, "main", claude.Done)
	shell := floatShell(t, ts, forumProject)
	post, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "Heads up", Affects: []string{"all"}})
	if err != nil {
		t.Fatal(err)
	}
	var got forumPending
	opAnswer(t, srv, "forum-pending", shell, nil, &got)
	if len(got.Posts) != 0 {
		t.Fatalf("the shell was given %+v", got.Posts)
	}
	if _, fail := opCall(t, srv, "forum-delivered", shell, map[string]any{"ids": []string{post.ID}}); fail != "" {
		t.Fatal(fail)
	}
	pf, err := srv.forumFor(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	pf.mu.Lock()
	marked := pf.has(shell, post.ID, false)
	pf.mu.Unlock()
	if marked {
		t.Error("the post is marked as given to the shell")
	}
	if left := srv.unseenPosts(main); len(left) != 1 || left[0].ID != post.ID {
		t.Fatalf("the main agent is offered %+v, want %s", left, post.ID)
	}
}

// standInServer is a server with a plugin that hears everything, the main
// harness and P's main agent, and a shell of P's, of Q's, which has no main
// agent, and a global one.
func standInServer(t *testing.T) (srv *Server, ts *Tabs, msgs, harness, main string, shells map[string]string) {
	t.Helper()
	dir := setup(t)
	msgs = installToolFake(t, []string{"tabs.read", "claude.events", "claude.deliver"}, []string{"startup"}, map[string]any{
		"toolResult": json.RawMessage(`{"content":[]}`),
		"subscribe":  []string{"tab/opened", "tab/changed", "tab/closed", "claude/sessionStart", "claude/stop", "claude/state"}})
	srv, ts = pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	var made []string
	for range 2 {
		tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, tab.Record.ID)
	}
	harness, main = made[0], made[1]
	inProject(ts, harness, "", roles.Harness, "", "")
	inProject(ts, main, "P", "", "main", "")
	shells = map[string]string{}
	for _, p := range []string{"Q", "P", ""} {
		shells[p] = floatShell(t, ts, p)
	}
	return srv, ts, msgs, harness, main, shells
}

func TestPluginsToldTheStandIn(t *testing.T) {
	srv, ts, msgs, harness, main, shells := standInServer(t)
	stands := map[string]string{"P": main, "": harness}
	for _, p := range []string{"Q", "P", ""} { // the one told of nothing first
		id := shells[p]
		hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "SessionStart", SessionID: "s-" + p, Cwd: os.TempDir()})
		hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "Stop", SessionID: "s-" + p})
	}
	eventually(t, 10*time.Second, "the events", func() bool {
		return len(heard(msgs, "claude/sessionStart")) >= 2 && len(heard(msgs, "claude/stop")) >= 2 && len(heard(msgs, "claude/state")) >= 2
	})
	for _, method := range []string{"claude/sessionStart", "claude/stop", "claude/state"} {
		for _, e := range heard(msgs, method) {
			p := strings.TrimPrefix(e["session"].(string), "s-")
			if stands[p] == "" || e["tab"] != stands[p] || e["float"] != shells[p] {
				t.Errorf("%s of %q's shell told as %v", method, p, e)
			}
		}
	}
	// A tool call reaches the plugin as the stand-in's, and with none is
	// refused: the plugin's answer would have no tab to go to.
	if _, fail := rawCall(t, srv, "plugin-tool", shells["Q"], map[string]any{"tool": "fake_get"}); !strings.Contains(fail, "this project has no main agent") {
		t.Errorf("the tool call of a shell with no main agent: %q", fail)
	}
	if calls := heard(msgs, "mcp/call"); len(calls) != 0 {
		t.Fatalf("the plugin was sent %v", calls)
	}
	for _, p := range []string{"P", ""} {
		if _, fail := rawCall(t, srv, "plugin-tool", shells[p], map[string]any{"tool": "fake_get"}); fail != "" {
			t.Fatal(fail)
		}
		calls := heard(msgs, "mcp/call")
		if got := calls[len(calls)-1]; got["tab"] != stands[p] || got["projectId"] != p {
			t.Errorf("the tool call of %q's shell told as %v", p, got)
		}
	}
	ts.Close(harness)
	eventually(t, 5*time.Second, "the harness to close", func() bool { return ts.Get(harness) == nil })
	if _, fail := rawCall(t, srv, "plugin-tool", shells[""], map[string]any{"tool": "fake_get"}); !strings.Contains(fail, "the main harness isn't open") {
		t.Errorf("the tool call of a global shell with no harness: %q", fail)
	}
	for _, id := range shells {
		ts.Close(id)
	}
	ts.Close(main)
	eventually(t, 10*time.Second, "the main agent's closing to be told", func() bool { return len(heard(msgs, "tab/closed")) > 0 })
	for _, method := range []string{"tab/opened", "tab/changed", "tab/closed"} {
		for _, e := range heard(msgs, method) {
			id, _ := e["id"].(string)
			for p, shell := range shells {
				if id == shell || tabOf(e) == shell {
					t.Errorf("%s told of %q's shell: %v", method, p, e)
				}
			}
		}
	}
}

// A Claude in a shell runs hooks and watches for itself only: the main agent
// (or for a global shell the main harness) keeps its watcher and its text.
func TestFloatShellLeavesItsStandInsDeliveries(t *testing.T) {
	for _, p := range []string{"P", ""} {
		t.Run(cmp.Or(p, "global"), func(t *testing.T) {
			srv, ts, msgs, harness, main, shells := standInServer(t)
			stand, shell := main, shells[p]
			if p == "" {
				stand = harness
			}
			withSession(ts, stand, "m1")
			c := watching(t, srv, stand, "m1")
			deliver(t, srv, stand, "seen", "v", "m1", true)
			deliveryTo(t, c) // sent to its watcher, and not yet acked
			queue(t, srv, stand, "its", "for m1", "m1")
			queue(t, srv, stand, "any", "for any", "")

			for _, name := range []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "Stop"} {
				got := hookReply(t, srv, shell, pidOf(ts, shell), claude.Event{Name: name, SessionID: "s1"})
				if strings.Contains(got.Context+got.Block, "for ") {
					t.Fatalf("the shell's %s was given %q", name, got.Context+got.Block)
				}
			}
			own := watching(t, srv, shell, "s1")
			if tryAck(srv, shell, "seen", true) == "" {
				t.Fatal("the shell acked its stand-in's delivery")
			}
			quiet(t, c) // neither closed nor sent anything again
			if got := deliver(t, srv, stand, "next", "w", "", true); got != `{"queued":true,"watching":true}` {
				t.Fatalf("with the shell watching, the reply was %s", got)
			}
			if d := deliveryTo(t, c); d["id"] != "next" {
				t.Fatalf("the stand-in's watcher got %v", d)
			}
			quiet(t, own)
			ts.Close(shell)
			closedBy(t, own)
			ack(t, srv, stand, "seen", true)
			ack(t, srv, stand, "next", true)
			got := hookReply(t, srv, stand, pidOf(ts, stand), claude.Event{Name: "PostToolUse", SessionID: "m1"})
			if got.Context != "for m1\n\nfor any" {
				t.Fatalf("the stand-in's hook got %q", got.Context)
			}
			eventually(t, 5*time.Second, "claude/delivered for each", func() bool { return len(heard(msgs, "claude/delivered")) == 3 })
			if back := heard(msgs, "claude/undelivered"); len(back) != 0 {
				t.Fatalf("handed back as undelivered: %v", back)
			}
		})
	}
}

// A plugin answering a shell's tool call has the stand-in's tab and the
// shell's session. It's never given the shell's id, so its text can't reach
// the shell: the stand-in's next hook hands it back.
func TestTextForAFloatShellsSessionGoesBack(t *testing.T) {
	srv, ts, msgs, _, main, shells := standInServer(t)
	withSession(ts, main, "m1")
	shell := shells["P"]
	withSession(ts, shell, "s1")
	c, own := watching(t, srv, main, "m1"), watching(t, srv, shell, "s1")
	if _, fail := rawCall(t, srv, "plugin-tool", shell, map[string]any{"tool": "fake_get"}); fail != "" {
		t.Fatal(fail)
	}
	call := heard(msgs, "mcp/call")[0]
	if call["tab"] != main || call["session"] != "s1" {
		t.Fatalf("the tool call was told as %v", call)
	}
	if got := deliver(t, srv, main, "a", "x", "s1", true); got != `{"queued":true,"watching":false}` {
		t.Fatalf("the reply was %s", got)
	}
	quiet(t, c)
	quiet(t, own)
	for _, h := range []struct{ tab, session string }{{shell, "s1"}, {main, "m1"}} {
		if got := hookReply(t, srv, h.tab, pidOf(ts, h.tab), claude.Event{Name: "PostToolUse", SessionID: h.session}); got.Context != "" {
			t.Fatalf("%s's hook was given %q", h.session, got.Context)
		}
	}
	eventually(t, 5*time.Second, "claude/undelivered", func() bool { return len(heard(msgs, "claude/undelivered")) == 1 })
	if got := heard(msgs, "claude/undelivered")[0]; got["tab"] != main || got["reason"] != "session" {
		t.Fatalf("claude/undelivered %v", got)
	}

	// Text left for the shell's own id is refused, not left for the main agent.
	raw, _ := json.Marshal(map[string]any{"tab": shell, "id": "b", "text": "y"})
	_, err := srv.pluginMethods["claude/deliver"](plugin.Caller{Plugin: "fake"}, raw)
	var refused *plugin.Error
	if !errors.As(err, &refused) || refused.Code != plugin.CodeNoSuchThing {
		t.Fatalf("text for the shell's id: %v", err)
	}
	if got, _ := srv.deliveries.take(main, "m1", false); len(got) != 0 {
		t.Fatalf("the main agent's queue has %v", deliveryIDs(got))
	}
}

// A file a shell's Claude offers is its stand-in's, where A is shown it.
func TestOfferFromAFloatShell(t *testing.T) {
	srv, ts, ids, _ := projectWindow(t)
	shell := floatShell(t, ts, "sd-616")
	file := filepath.Join(t.TempDir(), "plan.md")
	if _, err := srv.offer(shell, file, 0); err != nil {
		t.Fatal(err)
	}
	if got := ts.offersWaiting(ids["main"]); len(got) != 1 || got[0].Path != file {
		t.Fatalf("the main agent has %+v waiting, want the shell's offer", got)
	}
}

func TestWaitingShellIsNamedToANewWindow(t *testing.T) {
	srv, ts, ids, _ := projectWindow(t)
	shell := floatShell(t, ts, "sd-616")
	asks(t, ts, shell, "Which region?")
	asks(t, ts, ids["b1"], "Later")
	c := pipeClient(t, srv)
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	if m := c.next("welcome", isType(protocol.TypeWelcome)); m.NeedsYou != shell {
		t.Fatalf("a new window is told %q waits longest, want the shell %s", m.NeedsYou, shell)
	}
}
