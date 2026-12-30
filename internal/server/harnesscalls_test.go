package server

import (
	"encoding/json"
	"fmt"
	"github.com/AaronMachin/inout/internal/settings"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// harnessServer is callServer with the builtin roles and
// the builder role installed, the fake claude first on PATH (its arguments
// go to the returned file), HOME a temp folder, and tab "harness" in the
// harness's role at the top level with a Claude session.
func harnessServer(t *testing.T, names ...string) (*Server, *Tabs, map[string]string, string, string) {
	t.Helper()
	srv, ts, ids, dir := callServer(t, append([]string{"harness"}, names...)...)
	_, argvFile := builderRole(t, dir)
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(dir, "home"))
	inProject(ts, ids["harness"], "", roles.Harness, "", "")
	withSession(ts, ids["harness"], "sess-harness")
	return srv, ts, ids, dir, argvFile
}

// withState gives tab id a Claude session in state.
func withState(ts *Tabs, id, session string, state claude.State) {
	ts.update(id, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: session, State: state}
		return true
	})
}

// projects-list gives any caller every project with its main agent, how many sessions
// it has, how many wait on A, and whether it's archived.
func TestProjectsList(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "main", "worker", "shell", "old")
	a, err := srv.work.Create("AB-616 Sign-in", "AB-616", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	b, err := srv.work.Create("Tidy up", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.work.Archive(b.ID); err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], a.ID, "planner", "main", "AB-616 Sign-in")
	withState(ts, ids["main"], "s-main", claude.Done)
	inProject(ts, ids["worker"], a.ID, "builder", "1B1", "Expired sign-in")
	withState(ts, ids["worker"], "s-worker", claude.NeedsYou)
	inProject(ts, ids["shell"], a.ID, "", "", "")
	inProject(ts, ids["old"], b.ID, "builder", "", "")
	withState(ts, ids["old"], "s-old", claude.Working)

	var got []projectSummary
	opAnswer(t, srv, "projects-list", ids["harness"], nil, &got)
	want := []projectSummary{
		{ID: a.ID, Name: "AB-616 Sign-in", Ticket: "AB-616", Main: ids["main"], Sessions: 2, Waiting: 1},
		{ID: b.ID, Name: "Tidy up", Sessions: 1, Archived: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("projects-list gave %+v\nwant %+v", got, want)
	}
	// Any session can list them, not only the harness.
	var fromWorker []projectSummary
	opAnswer(t, srv, "projects-list", ids["worker"], nil, &fromWorker)
	if !slices.Equal(fromWorker, want) {
		t.Fatalf("projects-list from a worker gave %+v\nwant %+v", fromWorker, want)
	}
}

// project-status gives a project's tree in tree order with each tab's key,
// title, role, state, idle seconds and decisions now line; the harness
// names the project, a main agent gets its own.
func TestProjectStatus(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "worker", "main", "sub", "loose")
	p, err := srv.work.Create("AB-616", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], p.ID, "planner", "main", "AB-616")
	withState(ts, ids["main"], "s-main", claude.Done)
	inProject(ts, ids["worker"], p.ID, "builder", "1B1", "Expired sign-in")
	withState(ts, ids["worker"], "s-worker", claude.NeedsYou)
	inProject(ts, ids["sub"], p.ID, "", "", "")
	ts.update(ids["worker"], func(r *store.TabRecord) bool { r.Parent = ids["main"]; return true })
	ts.update(ids["sub"], func(r *store.TabRecord) bool { r.Parent = ids["worker"]; return true })
	// The decisions plugin's session record for the worker.
	record := filepath.Join(os.Getenv("HOME"), ".claude", "decisions", "inout-1234", "session-s-worker.json")
	if err := os.MkdirAll(filepath.Dir(record), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, []byte(`{"title":"x","now":{"text":"Waiting on A for the copy","waitsOn":["d3"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var got projectStatus
	opAnswer(t, srv, "project-status", ids["harness"], map[string]any{"project": p.ID}, &got)
	if got.ID != p.ID || got.Name != "AB-616" || got.Main != ids["main"] {
		t.Fatalf("project-status gave %+v", got)
	}
	var lines []string
	for _, tab := range got.Tabs {
		if tab.IdleSeconds < 0 {
			t.Errorf("tab %s idle %d", tab.ID, tab.IdleSeconds)
		}
		lines = append(lines, fmt.Sprintf("%d %s|%s|%s|%s|%s|%s", tab.Depth, tab.ID, tab.Key, tab.Title, tab.Role, tab.State, tab.Now))
	}
	want := []string{
		"0 " + ids["main"] + "|main|AB-616|planner|done|",
		"1 " + ids["worker"] + "|1B1|Expired sign-in|builder|needs_you|Waiting on A for the copy",
		"2 " + ids["sub"] + "|||||",
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("project-status tabs\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}

	// The main agent reads its own project without naming it.
	var own projectStatus
	opAnswer(t, srv, "project-status", ids["main"], nil, &own)
	if own.ID != p.ID || len(own.Tabs) != 3 {
		t.Fatalf("the main agent's own status %+v", own)
	}
	if _, fail := opCall(t, srv, "project-status", ids["harness"], map[string]any{"project": "nope"}); fail != `no project "nope"` {
		t.Fatalf("an unknown project failed with %q", fail)
	}
}

// sessionNow is the decisions session record's now line, or "" when there
// is none or it can't be read.
func TestSessionNow(t *testing.T) {
	root := t.TempDir()
	t.Setenv("INOUT_DECISIONS_DIR", root)
	dir := filepath.Join(root, "repo-1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "session-a.json"), []byte(`{"now":{"text":"Writing the brief"}}`), 0o600)
	os.WriteFile(filepath.Join(dir, "session-bad.json"), []byte(`not json`), 0o600)
	// A session with records in three repo folders: the first has no now
	// line and the second can't be read, so the third's is used.
	for i, body := range []string{`{"title":"no now line"}`, `not json`, `{"now":{"text":"In the third"}}`} {
		d := filepath.Join(root, fmt.Sprintf("repo-2-%d", i))
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(d, "session-many.json"), []byte(body), 0o600)
	}
	for session, want := range map[string]string{"a": "Writing the brief", "bad": "", "missing": "", "": "", "*": "", "many": "In the third"} {
		if got := sessionNow(session); got != want {
			t.Errorf("sessionNow(%q) = %q, want %q", session, got, want)
		}
	}
}

// project-create "planned" makes the project and starts its main agent as
// a planner in the project's folder, with key main, at the project's root,
// opened by the harness, and records it as the project's main agent.
func TestProjectCreatePlanned(t *testing.T) {
	srv, ts, ids, _, argvFile := harnessServer(t)
	var got projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"name": "AB-901 Reply", "ticket": "AB-901",
		"shape": "planned", "prompt": "A wants the reply to AB-901 planned."}, &got)
	p, ok := srv.work.Get(got.Project)
	if !ok || p.ID != "ab-901-reply" || p.Name != "AB-901 Reply" || p.Ticket != "AB-901" || p.Main != got.Tab {
		t.Fatalf("project %+v (answer %+v)", p, got)
	}
	rec := ts.Get(got.Tab).Record
	planner, err := roles.Load(paths.Roles(), "planner")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Kind != "claude" || rec.Role != "planner" || rec.Key != "main" || rec.Title != "AB-901 Reply" ||
		rec.Name != "main AB-901 Reply" || rec.ProjectID != p.ID || rec.Parent != "" || rec.Cwd != paths.ProjectDir(p.ID) ||
		rec.OpenedBy == nil || *rec.OpenedBy != (store.Opener{Tab: ids["harness"], Session: "sess-harness"}) {
		t.Fatalf("record %+v", rec)
	}
	want := append(roleArgv(t, planner, "")[1:], "--session-id", rec.ClaudeSession, "--name=main AB-901 Reply", "--", "A wants the reply to AB-901 planned.")
	if got := fakeClaudeArgv(t, argvFile); !slices.Equal(got, want) {
		t.Fatalf("claude got %q\nwant %q", got, want)
	}
	if srv.mainOf(p.ID) != got.Tab {
		t.Fatalf("mainOf is %q", srv.mainOf(p.ID))
	}
	if err := mayTouch("send-tab", ts.Get(ids["harness"]).Record, rec, nil); err != nil {
		t.Fatalf("the harness may not type into the main agent it started: %v", err)
	}
}

// project-create "single" starts one session in the role given, with key
// main, in the folder given.
func TestProjectCreateSingle(t *testing.T) {
	srv, ts, ids, dir, argvFile := harnessServer(t)
	var got projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"name": "Fix typo", "shape": "single",
		"role": "builder", "prompt": "Fix the typo.", "cwd": dir}, &got)
	rec := ts.Get(got.Tab).Record
	if rec.Role != "builder" || rec.Key != "main" || rec.ProjectID != got.Project || rec.Cwd != dir || rec.Parent != "" {
		t.Fatalf("record %+v", rec)
	}
	if p, _ := srv.work.Get(got.Project); p.Main != got.Tab {
		t.Fatalf("project %+v", p)
	}
	if argv := fakeClaudeArgv(t, argvFile); argv[len(argv)-1] != "Fix the typo." {
		t.Fatalf("claude got %q", argv)
	}
}

// A main agent makes a project too. It has to say what it's about, carries on
// in one that is the same work, and the new one is in its repo when no folder
// is given.
func TestProjectCreateByAMainAgent(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t, "main")
	repo := filepath.Join(dir, "kitchen-timer")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	repo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	home, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.work.SetRepo(home.ID, repo); err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], home.ID, "builder", "main", "Kitchen timer")
	args := map[string]any{"name": "Louder bell", "shape": "single", "role": "builder"}
	if _, fail := opCall(t, srv, "project-create", ids["main"], args); fail != "say what the project is about, in a sentence or two (about)" {
		t.Fatalf("one with no about failed with %q", fail)
	}
	args["about"] = "Makes the timer's bell loud enough to hear from the garden."
	var got projectCreated
	opAnswer(t, srv, "project-create", ids["main"], args, &got)
	p, _ := srv.work.Get(got.Project)
	if rec := ts.Get(got.Tab).Record; p.Repo != repo || p.Main != got.Tab || rec.Key != "main" || rec.ProjectID != p.ID || rec.Cwd != repo {
		t.Fatalf("project %+v, record %+v", p, rec)
	}
	if about, _ := srv.projectAbout(p.ID); about != args["about"] {
		t.Fatalf("about %q", about)
	}
	args["name"] = "Louder bell again"
	if _, fail := opCall(t, srv, "project-create", ids["main"], args); !strings.Contains(fail, "looks like the same work") {
		t.Fatalf("the same work again failed with %q", fail)
	}
	if log, err := os.ReadFile(paths.MainAgentActs()); err != nil || strings.Count(string(log), `"did":"made","project":"`+p.ID+`"`) != 1 {
		t.Fatalf("the log has %s (%v)", log, err)
	}
	if _, fail := opCallAny(t, srv, "roles-list", ids["main"], nil); fail != "" {
		t.Fatalf("roles-list failed with %q", fail)
	}
}

// project-create refuses what it can't start, before making a project.
func TestProjectCreateRefuses(t *testing.T) {
	srv, _, ids, dir, _ := harnessServer(t)
	for _, tc := range []struct {
		args map[string]any
		fail string
	}{
		{map[string]any{"shape": "planned"}, "a project needs a name"},
		{map[string]any{"name": "x"}, `shape is "single" or "planned"`},
		{map[string]any{"name": "x", "shape": "single"}, "a single-session project needs a role"},
		{map[string]any{"name": "x", "shape": "single", "role": "harness"}, "only InOut starts the harness"},
		{map[string]any{"name": "x", "shape": "single", "role": "nobody"}, "no role nobody"},
		{map[string]any{"name": "x", "shape": "planned", "role": "builder"}, "a planned project's main agent is a planner"},
		{map[string]any{"name": "x", "shape": "planned", "cwd": filepath.Join(dir, "none")}, "no folder " + filepath.Join(dir, "none")},
	} {
		if _, fail := opCall(t, srv, "project-create", ids["harness"], tc.args); !strings.Contains(fail, tc.fail) {
			t.Errorf("project-create %v failed with %q, want %q", tc.args, fail, tc.fail)
		}
	}
	if list := srv.work.List(); len(list) != 0 {
		t.Fatalf("refusals made projects %+v", list)
	}
}

// move-tab leaves a tab under the moving one that is in another project
// where it is: here a project's main agent, whose parent is at the top
// level, doesn't count as moving into a project that has one.
func TestMoveTabLeavesOtherProjects(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a", "pmain", "qmain")
	p, err := srv.work.Create("AB-616", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	q, err := srv.work.Create("AB-700", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["pmain"], p.ID, "planner", "main", "AB-616")
	inProject(ts, ids["qmain"], q.ID, "planner", "main", "AB-700")
	ts.update(ids["pmain"], func(r *store.TabRecord) bool { r.Parent = ids["a"]; return true })
	if got, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": ids["a"], "project": q.ID}); fail != "" || got != "moved 1 tabs" {
		t.Fatalf("move-tab gave %q, %q", got, fail)
	}
	if r := ts.Get(ids["pmain"]).Record; r.ProjectID != p.ID || r.Key != "main" {
		t.Fatalf("AB-616's main agent went along: %+v", r)
	}
}

// A main agent moved into a project that has one joins it as an ordinary
// session under that project's main agent, with its own sessions still
// under it. The project it left, now empty, is archived.
func TestMoveMainIntoProjectWithMain(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a", "a1", "b")
	p, _ := srv.work.Create("AB-616", "", time.Now())
	q, _ := srv.work.Create("AB-700", "", time.Now())
	inProject(ts, ids["a"], p.ID, "planner", "main", "AB-616")
	inProject(ts, ids["a1"], p.ID, "builder", "1", "one")
	inProject(ts, ids["b"], q.ID, "planner", "main", "AB-700")
	ts.update(ids["a1"], func(r *store.TabRecord) bool { r.Parent = ids["a"]; return true })
	srv.work.SetMain(p.ID, ids["a"])
	srv.work.SetMain(q.ID, ids["b"])
	if got, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": ids["a"], "project": q.ID}); fail != "" || got != "moved 2 tabs" {
		t.Fatalf("move-tab gave %q, %q", got, fail)
	}
	a := ts.Get(ids["a"]).Record
	if a.Key != "" || a.Parent != ids["b"] || a.ProjectID != q.ID {
		t.Fatalf("the main agent moved in is %+v", a)
	}
	if a.OpenedBy == nil || a.OpenedBy.Tab != ids["b"] {
		t.Fatalf("the main agent moved in was opened by %+v, want the project's main agent", a.OpenedBy)
	}
	if c := ts.Get(ids["a1"]).Record; c.Parent != ids["a"] || c.ProjectID != q.ID {
		t.Fatalf("its session is %+v", c)
	}
	if srv.mainOf(q.ID) != ids["b"] {
		t.Fatalf("AB-700's main agent is %q", srv.mainOf(q.ID))
	}
	if got, _ := srv.work.Get(q.ID); got.Main != ids["b"] {
		t.Fatalf("AB-700 names %q as its main agent", got.Main)
	}
	if got, _ := srv.work.Get(p.ID); !got.Archived || got.Main != "" {
		t.Fatalf("AB-616, left with no tabs, is %+v", got)
	}
	if ts.Get(ids["a"]) == nil {
		t.Fatal("the tab was closed")
	}
}

// A tab can't be moved into an archived project: it's restored first.
func TestMoveIntoArchivedProjectRefused(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a")
	q, _ := srv.work.Create("AB-700", "", time.Now())
	if err := srv.work.Archive(q.ID); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"id": ids["a"], "project": q.ID}
	_, fail := opCall(t, srv, "move-tab", ids["harness"], args)
	if want := "project " + q.ID + " is archived, so no tab can be moved into it"; fail != want {
		t.Fatalf("move-tab failed with %q, want %q", fail, want)
	}
	if got, _ := srv.work.Get(q.ID); !got.Archived || ts.Get(ids["a"]).Record.ProjectID != "" {
		t.Fatal("a refused move changed something")
	}
	if _, fail := opCall(t, srv, "project-restore", ids["harness"], map[string]any{"project": q.ID}); fail != "" {
		t.Fatal(fail)
	}
	if _, fail := opCall(t, srv, "move-tab", ids["harness"], args); fail != "" {
		t.Fatal(fail)
	}
}

// A main agent still coming back after a restart can be moved under another,
// and a project whose only other tab is still coming back isn't archived.
func TestMoveCountsTabsStillComingBack(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a", "bmain")
	p, _ := srv.work.Create("AB-616", "", time.Now())
	q, _ := srv.work.Create("AB-700", "", time.Now())
	inProject(ts, ids["a"], p.ID, "builder", "1B1", "")
	inProject(ts, ids["bmain"], q.ID, "planner", "main", "AB-700")
	ts.mu.Lock()
	ts.pending["back"] = store.TabRecord{ID: "back", Name: "back", Kind: "claude", ProjectID: p.ID, Key: "main", Order: 1000}
	ts.returning["back"] = true
	ts.mu.Unlock()
	for _, step := range []struct {
		id       string
		archived bool
	}{{ids["a"], false}, {"back", true}} {
		if _, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": step.id, "project": q.ID}); fail != "" {
			t.Fatal(fail)
		}
		if got, _ := srv.work.Get(p.ID); got.Archived != step.archived {
			t.Fatalf("after moving %s, archived is %v", step.id, got.Archived)
		}
	}
	r, _ := ts.listedRecord("back")
	if r.ProjectID != q.ID || r.Key != "" || r.Parent != ids["bmain"] || r.OpenedBy == nil || r.OpenedBy.Tab != ids["bmain"] {
		t.Fatalf("the main agent coming back is %+v", r)
	}
}

// Moving a session out of a project that still has its main agent leaves
// that project active.
func TestMoveLeavesNonEmptyProjectAlone(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "pmain", "s")
	p, _ := srv.work.Create("AB-616", "", time.Now())
	inProject(ts, ids["pmain"], p.ID, "planner", "main", "AB-616")
	inProject(ts, ids["s"], p.ID, "builder", "1", "one")
	srv.work.SetMain(p.ID, ids["pmain"])
	if _, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": ids["s"], "project": ""}); fail != "" {
		t.Fatal(fail)
	}
	if got, _ := srv.work.Get(p.ID); got.Archived {
		t.Fatal("AB-616 was archived with its main agent still in it")
	}
}

// move-tab moves a tab and the tabs under it to a project or the top
// level.
func TestMoveTab(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a", "child", "pmain", "qmain")
	p, err := srv.work.Create("AB-616", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ts.update(ids["child"], func(r *store.TabRecord) bool { r.Parent = ids["a"]; return true })
	if got, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": ids["a"], "project": p.ID}); fail != "" || got != "moved 2 tabs" {
		t.Fatalf("move-tab gave %q, %q", got, fail)
	}
	if ts.Get(ids["a"]).Record.ProjectID != p.ID || ts.Get(ids["child"]).Record.ProjectID != p.ID {
		t.Fatal("the tabs didn't move")
	}
	if _, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": ids["a"], "project": ""}); fail != "" {
		t.Fatal(fail)
	}
	if ts.Get(ids["child"]).Record.ProjectID != "" {
		t.Fatal("the child didn't move to the top level")
	}
	// Main agents: one moves into a project with none and becomes its main
	// agent, Project.Main following; at the top level it loses key main.
	q, err := srv.work.Create("AB-700", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["pmain"], p.ID, "planner", "main", "AB-616")
	inProject(ts, ids["qmain"], q.ID, "planner", "main", "AB-700")
	srv.work.SetMain(p.ID, ids["pmain"])
	srv.work.SetMain(q.ID, ids["qmain"])
	if _, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": ids["qmain"], "project": ""}); fail != "" {
		t.Fatal(fail)
	}
	if r := ts.Get(ids["qmain"]).Record; r.Key != "" || r.ProjectID != "" || r.Name != "qmain" {
		t.Fatalf("a main agent moved to the top level %+v", r)
	}
	if got, _ := srv.work.Get(q.ID); got.Main != "" || srv.mainOf(q.ID) != "" {
		t.Fatalf("AB-700 still has main %q / %q", got.Main, srv.mainOf(q.ID))
	}
	// Left with no tabs, AB-700 was archived.
	if _, fail := opCall(t, srv, "project-restore", ids["harness"], map[string]any{"project": q.ID}); fail != "" {
		t.Fatal(fail)
	}
	if _, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": ids["pmain"], "project": q.ID}); fail != "" {
		t.Fatal(fail)
	}
	if got, _ := srv.work.Get(q.ID); got.Main != ids["pmain"] || srv.mainOf(q.ID) != ids["pmain"] {
		t.Fatalf("AB-700's main is %q / %q, want the one moved in", got.Main, srv.mainOf(q.ID))
	}
	if got, _ := srv.work.Get(p.ID); got.Main != "" {
		t.Fatalf("AB-616 still names %q as its main agent", got.Main)
	}
	var list []projectSummary
	opAnswer(t, srv, "projects-list", ids["harness"], nil, &list)
	// AB-616, left with no tabs, is archived and so listed last.
	if len(list) != 2 || list[0].ID != q.ID || list[0].Main != ids["pmain"] || list[1].Main != "" || !list[1].Archived {
		t.Fatalf("projects-list gave %+v", list)
	}

	for _, tc := range []struct {
		args map[string]any
		fail string
	}{
		{map[string]any{"id": ids["a"], "project": "nope"}, `no project "nope"`},
		{map[string]any{"id": "nope", "project": p.ID}, "no tab has the id nope"},
		{map[string]any{"id": ids["harness"], "project": p.ID}, "the harness stays at the top level"},
	} {
		if _, fail := opCall(t, srv, "move-tab", ids["harness"], tc.args); fail != tc.fail {
			t.Errorf("move-tab %v failed with %q, want %q", tc.args, fail, tc.fail)
		}
	}
}

// roles-list gives every role with its description and line; role-write
// saves a new one, never the harness and never over one that's there.
func TestRolesListAndWrite(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	content := "---\nname: tester\ndescription: Writes tests.\n---\nYou write tests.\n"
	path, fail := opCall(t, srv, "role-write", ids["harness"], map[string]any{"name": "tester", "content": content})
	if fail != "" || path != filepath.Join(paths.Roles(), "tester.md") {
		t.Fatalf("role-write gave %q, %q", path, fail)
	}
	if err := os.WriteFile(filepath.Join(paths.Roles(), "broken.md"), []byte("no frontmatter"), 0o600); err != nil {
		t.Fatal(err)
	}
	var listed rolesListed
	opAnswer(t, srv, "roles-list", ids["harness"], nil, &listed)
	if !strings.Contains(listed.Problems, "broken.md") {
		t.Errorf("a role file that won't read isn't named: %q", listed.Problems)
	}
	var names []string
	for _, r := range listed.Roles {
		names = append(names, r.Name)
		if r.Name == "tester" && (r.Description != "Writes tests." || r.About != "tester: all tools") {
			t.Errorf("tester listed as %+v", r)
		}
	}
	if !slices.Contains(names, "tester") || !slices.Contains(names, "planner") || !slices.Contains(names, "builder") {
		t.Fatalf("roles-list gave %q", names)
	}
	if _, fail := opCall(t, srv, "role-write", ids["harness"], map[string]any{"name": "tester", "content": content}); fail != "a role called tester is already there" {
		t.Fatalf("writing tester again failed with %q", fail)
	}
	if _, fail := opCall(t, srv, "role-write", ids["harness"], map[string]any{"name": "harness",
		"content": "---\nname: harness\ndescription: x\n---\nx\n"}); fail != "the harness role is InOut's own and can't be written" {
		t.Fatalf("writing the harness failed with %q", fail)
	}
}

// project-grow starts a planner as the project's main agent above the
// session that asked, which becomes its child with key 0.
func TestProjectGrowPutsPlannerAbove(t *testing.T) {
	srv, ts, ids, _, argvFile := harnessServer(t)
	var made projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"name": "Fix sign-in", "shape": "single",
		"role": "builder", "prompt": "Fix it."}, &made)
	session := made.Tab
	fakeClaudeArgv(t, argvFile)
	os.Remove(argvFile)
	withSession(ts, session, "sess-single")
	if got := forumTabs(ts, made.Project); len(got) != 0 {
		t.Fatalf("a single-session project opened its forum as it started: %v", got)
	}

	planner, fail := opCall(t, srv, "project-grow", session, map[string]any{"brief": "Sign-in is three pieces of work."})
	if fail != "" {
		t.Fatalf("project-grow failed: %s", fail)
	}
	rec := ts.Get(planner).Record
	if rec.Role != "planner" || rec.Key != "main" || rec.ProjectID != made.Project || rec.Parent != "" ||
		rec.Title != "Fix sign-in" || rec.Name != "main Fix sign-in" || rec.Cwd != paths.ProjectDir(made.Project) ||
		rec.OpenedBy != nil {
		t.Fatalf("planner %+v", rec)
	}
	if argv := fakeClaudeArgv(t, argvFile); argv[len(argv)-1] != "Sign-in is three pieces of work." {
		t.Fatalf("claude got %q", argv)
	}
	old := ts.Get(session).Record
	if old.Key != "0" || old.Parent != planner || old.ProjectID != made.Project || old.Name != "0 Fix sign-in" ||
		old.OpenedBy == nil || *old.OpenedBy != (store.Opener{Tab: planner, Session: rec.ClaudeSession}) {
		t.Fatalf("the session that grew %+v", old)
	}
	// The planner steers the session under it, as one it started; the
	// session can't type into or close its main agent.
	withSession(ts, planner, rec.ClaudeSession)
	for _, op := range []string{"send-tab", "close-tab"} {
		if err := mayTouch(op, ts.Get(planner).Record, ts.Get(session).Record, nil); err != nil {
			t.Errorf("the planner may not %s the session under it: %v", op, err)
		}
		if err := mayTouch(op, ts.Get(session).Record, ts.Get(planner).Record, nil); err == nil {
			t.Errorf("the session under the planner may %s it", op)
		}
	}
	if p, _ := srv.work.Get(made.Project); p.Main != planner || srv.mainOf(made.Project) != planner {
		t.Fatalf("project %+v, mainOf %q", p, srv.mainOf(made.Project))
	}
	// Its main agent now a planner, the project has its forum, pinned first.
	order := treeOrder(recordsOf(ts), made.Project)
	if len(order) != 3 || order[0].Kind != "forum" || order[1].ID != planner || order[2].ID != session {
		t.Fatalf("tree %+v", order)
	}
	// Once planned, it can't grow again: the planner is the main agent now.
	if _, fail := opCall(t, srv, "project-grow", planner, map[string]any{"brief": "x"}); fail != "only a one-session project's session can grow it" {
		t.Fatalf("a planner growing failed with %q", fail)
	}
	if _, fail := opCall(t, srv, "project-grow", session, map[string]any{"brief": "x"}); fail != "only a one-session project's session can grow it" {
		t.Fatalf("the old session growing again failed with %q", fail)
	}
}

// Two project-grow calls at once from the same session open one planner.
func TestProjectGrowOnce(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t)
	var made projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"name": "Fix sign-in", "shape": "single",
		"role": "builder"}, &made)
	withSession(ts, made.Tab, "sess-single")
	fails := make(chan string, 2)
	for range 2 {
		go func() {
			_, fail := opCall(t, srv, "project-grow", made.Tab, map[string]any{"brief": "Bigger."})
			fails <- fail
		}()
	}
	got := []string{<-fails, <-fails}
	slices.Sort(got)
	if got[0] != "" || got[1] != "only a one-session project's session can grow it" {
		t.Fatalf("two grows failed with %q", got)
	}
	planners := 0
	for _, r := range recordsOf(ts) {
		if r.Role == "planner" {
			planners++
		}
	}
	if planners != 1 {
		t.Fatalf("%d planners, want 1", planners)
	}
}

// project-create with project carries on in that project rather than
// making one: an archived project comes back, the new main agent goes above
// the one still open there, which becomes its child with key 0, and a
// planned project's forum opens.
func TestProjectCreateCarriesOnInProject(t *testing.T) {
	srv, ts, ids, _, argvFile := harnessServer(t)
	var made projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"name": "InOut redesign", "shape": "single",
		"role": "builder", "prompt": "Draw it."}, &made)
	designer := made.Tab
	withState(ts, designer, "sess-designer", claude.Done)
	if err := srv.work.Archive(made.Project); err != nil {
		t.Fatal(err)
	}
	fakeClaudeArgv(t, argvFile)
	os.Remove(argvFile)

	var got projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"project": made.Project, "shape": "planned",
		"prompt": "Build it."}, &got)
	if got.Project != made.Project {
		t.Fatalf("carried on in %q, want %q", got.Project, made.Project)
	}
	p, _ := srv.work.Get(made.Project)
	if p.Archived || p.Name != "InOut redesign" || p.Main != got.Tab {
		t.Fatalf("project %+v", p)
	}
	planner := ts.Get(got.Tab).Record
	if planner.Role != "planner" || planner.Key != "main" || planner.ProjectID != made.Project || planner.Parent != "" ||
		planner.Title != "InOut redesign" || planner.Cwd != paths.ProjectDir(made.Project) || srv.mainOf(made.Project) != got.Tab {
		t.Fatalf("planner %+v, mainOf %q", planner, srv.mainOf(made.Project))
	}
	if argv := fakeClaudeArgv(t, argvFile); argv[len(argv)-1] != "Build it." {
		t.Fatalf("claude got %q", argv)
	}
	old := ts.Get(designer).Record
	if old.Key != "0" || old.Parent != got.Tab || old.ProjectID != made.Project ||
		old.OpenedBy == nil || old.OpenedBy.Tab != got.Tab {
		t.Fatalf("the designer %+v", old)
	}
	if f := forumTabs(ts, made.Project); len(f) != 1 {
		t.Fatalf("forum tabs %v", f)
	}
	if list := srv.work.List(); len(list) != 1 {
		t.Fatalf("projects %+v", list)
	}
}

// A project made in a repo keeps it as its repo, so there's nothing to guess.
// The home folder isn't taken for one, and one already stored stays.
func TestProjectCreateKeepsItsRepo(t *testing.T) {
	srv, _, ids, dir, _ := harnessServer(t)
	repo, home := filepath.Join(dir, "garden"), filepath.Join(dir, "home")
	for _, d := range []string{filepath.Join(repo, "sub"), filepath.Join(home, "notes")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, repo, "init", "-q")
	gitIn(t, home, "init", "-q")
	t.Setenv("HOME", home)
	stored := func(args map[string]any) string {
		t.Helper()
		args["shape"], args["role"] = "single", "builder"
		var made projectCreated
		opAnswer(t, srv, "project-create", ids["harness"], args, &made)
		p, _ := srv.work.Get(made.Project)
		return p.Repo
	}
	real, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	if got := stored(map[string]any{"name": "Beds", "cwd": filepath.Join(repo, "sub")}); got != real {
		t.Errorf("made in the repo: %q, want %q", got, real)
	}
	if got := stored(map[string]any{"name": "Letters", "cwd": filepath.Join(home, "notes")}); got != "" {
		t.Errorf("made in the home folder: %q", got)
	}
	p, err := srv.work.Create("Paths", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := stored(map[string]any{"project": p.ID, "cwd": repo}); got != real {
		t.Errorf("carried on in the repo: %q", got)
	}
	if err := srv.work.SetRepo(p.ID, "/chosen"); err != nil {
		t.Fatal(err)
	}
	if got := stored(map[string]any{"project": p.ID, "cwd": repo}); got != "/chosen" {
		t.Errorf("one was chosen, now %q", got)
	}
}

// Carrying on in a project whose main agent has closed starts one as for a
// new project, with no other tabs.
func TestProjectCreateCarriesOnWithNoMain(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t)
	p, err := srv.work.Create("AB-616", "AB-616", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var got projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"project": p.ID, "shape": "single",
		"role": "builder", "prompt": "Carry on."}, &got)
	if got.Project != p.ID {
		t.Fatalf("carried on in %q", got.Project)
	}
	var in []store.TabRecord
	for _, r := range recordsOf(ts) {
		if r.ProjectID == p.ID {
			in = append(in, r)
		}
	}
	if len(in) != 1 || in[0].ID != got.Tab || in[0].Key != "main" || in[0].Role != "builder" || in[0].Title != "AB-616" {
		t.Fatalf("project's tabs %+v", in)
	}
	if q, _ := srv.work.Get(p.ID); q.Main != got.Tab {
		t.Fatalf("project %+v", q)
	}
	if list := srv.work.List(); len(list) != 1 {
		t.Fatalf("projects %+v", list)
	}
}

// When a tab in the project already has key 0, the old main agent goes
// under the new one with no key, so no two tabs share one.
func TestProjectCreateCarryOnKeyZeroTaken(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a", "z")
	p, _ := srv.work.Create("AB-616", "", time.Now())
	inProject(ts, ids["a"], p.ID, "builder", "main", "AB-616")
	inProject(ts, ids["z"], p.ID, "builder", "0", "earlier")
	srv.work.SetMain(p.ID, ids["a"])
	var got projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"project": p.ID, "shape": "planned"}, &got)
	if a := ts.Get(ids["a"]).Record; a.Key != "" || a.Parent != got.Tab {
		t.Fatalf("the old main agent %+v", a)
	}
	if z := ts.Get(ids["z"]).Record; z.Key != "0" {
		t.Fatalf("the tab with key 0 %+v", z)
	}
	if srv.mainOf(p.ID) != got.Tab {
		t.Fatalf("mainOf %q, want %q", srv.mainOf(p.ID), got.Tab)
	}
}

// A tab still being restored counts when looking for a tab with key 0.
func TestProjectCreateCarryOnKeyZeroPending(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a")
	p, _ := srv.work.Create("AB-616", "", time.Now())
	inProject(ts, ids["a"], p.ID, "builder", "main", "AB-616")
	srv.work.SetMain(p.ID, ids["a"])
	ts.mu.Lock()
	ts.pending["zp"] = store.TabRecord{ID: "zp", Kind: "claude", ProjectID: p.ID, Key: "0"}
	ts.mu.Unlock()
	var got projectCreated
	opAnswer(t, srv, "project-create", ids["harness"], map[string]any{"project": p.ID, "shape": "planned"}, &got)
	if a := ts.Get(ids["a"]).Record; a.Key != "" || a.Parent != got.Tab {
		t.Fatalf("the old main agent %+v", a)
	}
}

// A main agent still being restored is the project's main agent: carrying
// on is refused until it is back, and no tab opens.
func TestProjectCreateCarryOnMainPending(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t)
	p, _ := srv.work.Create("AB-616", "", time.Now())
	ts.mu.Lock()
	ts.pending["mp"] = store.TabRecord{ID: "mp", Kind: "claude", ProjectID: p.ID, Key: "main"}
	ts.mu.Unlock()
	before := len(ts.List())
	_, fail := opCall(t, srv, "project-create", ids["harness"], map[string]any{"project": p.ID, "shape": "planned"})
	if fail != p.ID+"'s main agent is still coming back; try again shortly" {
		t.Fatalf("project-create failed with %q", fail)
	}
	if n := len(ts.List()); n != before {
		t.Fatalf("%d tabs, want %d", n, before)
	}
}

// Carrying on in a project that doesn't exist fails, naming it.
func TestProjectCreateUnknownProject(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	if _, fail := opCall(t, srv, "project-create", ids["harness"], map[string]any{"project": "nope", "shape": "planned"}); fail != `no project "nope"` {
		t.Fatalf("project-create failed with %q", fail)
	}
	if list := srv.work.List(); len(list) != 0 {
		t.Fatalf("projects %+v", list)
	}
}

// recordsOf is every tab's record.
func recordsOf(ts *Tabs) []store.TabRecord {
	var out []store.TabRecord
	for _, tab := range ts.List() {
		out = append(out, tab.Record)
	}
	return out
}

// harness-history finds lines A and the harness wrote in the harness
// folder's earlier conversations, with each conversation's date, newest
// conversation first, never the current one, at most 30.
func TestHarnessHistory(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t)
	withSession(ts, ids["harness"], "current")
	// Where Claude Code keeps the conversations of sessions started there.
	dir := filepath.Join(os.Getenv("HOME"), ".claude", "projects", regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(paths.Harness(), "-"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	entry := func(kind, at string, content any) string {
		b, _ := json.Marshal(map[string]any{"type": kind, "timestamp": at, "message": map[string]any{"role": kind, "content": content}})
		return string(b)
	}
	write := func(name string, mod time.Time, lines ...string) {
		t.Helper()
		f := filepath.Join(dir, name+".jsonl")
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(f, mod, mod)
	}
	now := time.Now()
	write("old", now.Add(-48*time.Hour),
		`{"type":"mode","mode":"normal"}`,
		entry("user", "2026-12-01T09:00:00Z", "What's happening with AB-616?"),
		entry("assistant", "2026-12-01T09:00:05Z", []any{
			map[string]any{"type": "thinking", "thinking": "ab-616 is in the thinking"},
			map[string]any{"type": "text", "text": "Nothing yet.\nAB-616 has two sessions waiting."},
		}),
		entry("user", "2026-12-01T09:01:00Z", []any{map[string]any{"type": "tool_result", "content": "AB-616 tool output"}}))
	write("new", now.Add(-time.Hour), entry("user", "2026-12-03T10:00:00Z", "Archive ab-616 please"))
	write("current", now, entry("user", "2026-12-04T10:00:00Z", "AB-616 again"))

	got, fail := opCall(t, srv, "harness-history", ids["harness"], map[string]any{"query": "ab-616"})
	if fail != "" {
		t.Fatal(fail)
	}
	want := strings.Join([]string{
		"2026-12-03 A: Archive ab-616 please",
		"2026-12-01 A: What's happening with AB-616?",
		"2026-12-01 harness: AB-616 has two sessions waiting.",
	}, "\n")
	if got != want {
		t.Fatalf("harness-history gave\n%s\nwant\n%s", got, want)
	}

	var many []string
	for i := range 40 {
		many = append(many, entry("user", "2026-11-30T09:00:00Z", fmt.Sprintf("needle %d", i)))
	}
	write("many", now.Add(-72*time.Hour), many...)
	got, _ = opCall(t, srv, "harness-history", ids["harness"], map[string]any{"query": "needle"})
	if n := len(strings.Split(got, "\n")); n != 30 {
		t.Fatalf("%d lines, want 30", n)
	}
	got, _ = opCall(t, srv, "harness-history", ids["harness"], map[string]any{"query": "nowhere"})
	if got != `Nothing in the harness's earlier conversations has "nowhere".` {
		t.Fatalf("no match gave %q", got)
	}
	if _, fail := opCall(t, srv, "harness-history", ids["harness"], map[string]any{"query": " "}); fail != "harness_history needs a query" {
		t.Fatalf("an empty query failed with %q", fail)
	}
}

// Only the harness and main agents make, close and restore projects, move tabs
// and list roles, and only the harness writes roles and searches its history;
// a main agent reads only its own
// project's status; only a one-session project's session grows it.
func TestHarnessToolsRefusedForOthers(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t, "builder", "main", "othermain")
	p, err := srv.work.Create("AB-616", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	q, err := srv.work.Create("AB-700", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], p.ID, "planner", "main", "AB-616")
	inProject(ts, ids["builder"], p.ID, "builder", "1B1", "")
	inProject(ts, ids["othermain"], q.ID, "builder", "main", "AB-700")
	float, err := ownedShell(ts, ids["harness"], dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		op, caller string
		args       map[string]any
		fail       string
	}{
		{"project-create", ids["builder"], map[string]any{"name": "x", "shape": "planned"}, "only the harness or a main agent can make a project"},
		{"project-create", float.Record.ID, map[string]any{"name": "x", "shape": "planned"}, "only the harness or a main agent can make a project"},
		{"move-tab", ids["builder"], map[string]any{"id": ids["builder"], "project": ""}, "only the harness or a main agent can move a tab"},
		{"roles-list", ids["builder"], nil, "only the harness or a main agent can list roles"},
		{"role-write", ids["main"], map[string]any{"name": "x", "content": "x"}, "only the harness can write a role"},
		{"harness-history", ids["builder"], map[string]any{"query": "x"}, "only the harness can search its history"},
		{"project-status", ids["main"], map[string]any{"project": q.ID}, "only the harness or this project's main agent can read its status"},
		{"project-status", ids["builder"], nil, "only the harness or this project's main agent can read its status"},
		{"project-status", ids["harness"], nil, "project_status needs a project"},
		{"project-grow", ids["builder"], map[string]any{"brief": "x"}, "only a one-session project's session can grow it"},
		{"project-grow", ids["main"], map[string]any{"brief": "x"}, "only a one-session project's session can grow it"},
		{"project-grow", ids["harness"], map[string]any{"brief": "x"}, "only a one-session project's session can grow it"},
		{"project-grow", ids["othermain"], nil, "project_grow needs a brief"},
		{"project-restore", ids["builder"], map[string]any{"project": p.ID}, "only the harness or a main agent can restore a project"},
		{"project-restore", float.Record.ID, map[string]any{"project": p.ID}, "only the harness or a main agent can restore a project"},
		{"project-close", ids["builder"], nil, "only the harness or a main agent can close a project"},
	} {
		if _, fail := opCall(t, srv, tc.op, tc.caller, tc.args); fail != tc.fail {
			t.Errorf("%s from %s failed with %q, want %q", tc.op, tc.caller, fail, tc.fail)
		}
	}
	if list := srv.work.List(); len(list) != 2 {
		t.Fatalf("refusals made projects: %+v", list)
	}
	if ts.Get(ids["builder"]).Record.ProjectID != p.ID {
		t.Fatal("a refused move moved the tab")
	}
}

// project-set-repo stores a project's repo for the harness or the project's
// main agent: "" clears it, a full path gives that folder's git root, a name
// must match exactly one repo the server knows.
func TestProjectSetRepo(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t, "main", "worker")
	p, err := srv.work.Create("AB-616", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	other, err := srv.work.Create("Tidy up", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], p.ID, "planner", "main", "AB-616")
	inProject(ts, ids["worker"], p.ID, "builder", "1B1", "Expired sign-in")
	// A git repo called kitchen-timer, and a folder inside it.
	repo := filepath.Join(dir, "kitchen-timer")
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	repo, err = filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	info := func(id string) protocol.ProjectInfo {
		for _, i := range projectInfos(srv.work.List(), ts.List(), nil, nil) {
			if i.ID == id {
				return i
			}
		}
		t.Fatalf("no project %s", id)
		return protocol.ProjectInfo{}
	}
	set := func(caller string, args map[string]any) (projectSetRepoAnswer, string) {
		t.Helper()
		raw, _ := json.Marshal(args)
		reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "project-set-repo", Caller: caller, Args: raw})
		var got projectSetRepoAnswer
		if reply.Error == "" {
			if err := json.Unmarshal(reply.Data, &got); err != nil {
				t.Fatal(err)
			}
		}
		return got, reply.Error
	}

	// The main agent, by a path inside the repo: the repo's root is stored.
	got, fail := set(ids["main"], map[string]any{"repo": filepath.Join(repo, "sub")})
	if fail != "" || got != (projectSetRepoAnswer{p.ID, repo}) {
		t.Fatalf("by path gave %+v, %q", got, fail)
	}
	if i := info(p.ID); i.Repo != repo || !i.RepoStored || i.RepoUnsure {
		t.Fatalf("after the path: %+v", i)
	}
	// The harness, by name: the repo the first project stores.
	got, fail = set(ids["harness"], map[string]any{"project": other.ID, "repo": "kitchen-timer"})
	if fail != "" || got != (projectSetRepoAnswer{other.ID, repo}) {
		t.Fatalf("by name gave %+v, %q", got, fail)
	}
	// Empty clears it.
	got, fail = set(ids["main"], map[string]any{"repo": ""})
	if fail != "" || got.Repo != "" || info(p.ID).RepoStored {
		t.Fatalf("clearing gave %+v, %q, %+v", got, fail, info(p.ID))
	}
	for name, tc := range map[string]struct {
		caller string
		args   map[string]any
		want   string
	}{
		"a folder outside git":     {ids["main"], map[string]any{"repo": dir}, dir + " isn't in a git repo"},
		"an unknown name":          {ids["main"], map[string]any{"repo": "nowhere"}, `no repo called "nowhere"; the ones known are ` + repo},
		"an ordinary session":      {ids["worker"], map[string]any{"repo": repo}, "only the harness or this project's main agent can set its repo"},
		"the harness, no project":  {ids["harness"], map[string]any{"repo": repo}, "project_set_repo needs a project"},
		"a main agent, another":    {ids["main"], map[string]any{"project": other.ID, "repo": repo}, "only the harness or this project's main agent can set its repo"},
		"the harness, bad project": {ids["harness"], map[string]any{"project": "nope", "repo": repo}, `no project "nope"`},
	} {
		if _, fail := set(tc.caller, tc.args); !strings.HasPrefix(fail, tc.want) {
			t.Errorf("%s: failed with %q, want %q", name, fail, tc.want)
		}
	}
	if i := info(p.ID); i.RepoStored {
		t.Errorf("a refused call stored %q", i.Repo)
	}
}

// A standing project is never archived for being empty: its main agent
// comes back on launch only while it is active.
func TestMoveLeavesStandingProjectUnarchived(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a")
	p, _ := srv.work.Create("AB-616", "", time.Now())
	inProject(ts, ids["a"], p.ID, "planner", "main", "AB-616")
	srv.work.SetMain(p.ID, ids["a"])
	set := srv.tabs.cfg()
	set.StandingProjects = []settings.StandingProject{{Name: "AB-616"}}
	srv.tabs.setSettings(set)
	if _, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": ids["a"], "project": ""}); fail != "" {
		t.Fatal(fail)
	}
	if got, _ := srv.work.Get(p.ID); got.Archived {
		t.Fatal("the standing project was archived")
	}
}

// closingProject is a project made on srv with main agent m, its forum
// tab open and session s done.
func closingProject(t *testing.T, srv *Server, ts *Tabs, m, s string) (string, string) {
	t.Helper()
	p, err := srv.work.Create("AB-616", "AB-616", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.ProjectDir(p.ID), 0o700); err != nil {
		t.Fatal(err)
	}
	inProject(ts, m, p.ID, "planner", "main", "AB-616")
	withState(ts, m, "s-m", claude.Working)
	inProject(ts, s, p.ID, "builder", "1B1", "Expired sign-in")
	withState(ts, s, "s-s", claude.Done)
	forum, err := srv.ensureForumTab(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	return p.ID, forum
}

// projectTabs is the ids of project's tabs.
func projectTabs(ts *Tabs, project string) []string {
	var out []string
	for _, tab := range ts.List() {
		if tab.Record.ProjectID == project {
			out = append(out, tab.Record.ID)
		}
	}
	return out
}

// A main agent closes its own project: archived, the forum tab and the
// session closed, its own tab last.
func TestProjectCloseByMainAgent(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s")
	p, forum := closingProject(t, srv, ts, ids["m"], ids["s"])
	got, fail := opCall(t, srv, "project-close", ids["m"], nil)
	if fail != "" || got != "closed "+p+": 3 tabs" {
		t.Fatalf("project-close gave %q, %q", got, fail)
	}
	if q, _ := srv.work.Get(p); !q.Archived {
		t.Fatal("the project wasn't archived")
	}
	eventually(t, 10*time.Second, "the project's tabs to close", func() bool { return len(projectTabs(ts, p)) == 0 })
	if ts.Get(forum) != nil {
		t.Fatal("the forum tab is still open")
	}
	closed := ts.ClosedTabs()
	if len(closed) < 2 || closed[0].Record.ID != ids["m"] || closed[1].Record.ID != ids["s"] {
		t.Fatalf("closed tabs %+v, want the main agent's last, after the session's", closed)
	}
	if ts.Get(ids["harness"]) == nil {
		t.Fatal("a tab outside the project closed")
	}
}

// Closing refuses while a session is working or waiting on A, naming them
// in bar order, and changes nothing.
func TestProjectCloseRefusesWhileWorking(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "a", "b", "s")
	p, forum := closingProject(t, srv, ts, ids["m"], ids["s"])
	inProject(ts, ids["a"], p, "builder", "1B2", "")
	withState(ts, ids["a"], "s-a", claude.Working)
	inProject(ts, ids["b"], p, "builder", "1B3", "")
	withState(ts, ids["b"], "s-b", claude.NeedsYou)
	_, fail := opCall(t, srv, "project-close", ids["m"], map[string]any{"project": p})
	if want := "can't close " + p + " yet: a is working, b is waiting on the user"; fail != want {
		t.Fatalf("project-close failed with %q, want %q", fail, want)
	}
	if q, _ := srv.work.Get(p); q.Archived {
		t.Fatal("the project was archived")
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(projectTabs(ts, p)); n != 5 || ts.Get(forum) == nil {
		t.Fatalf("%d of the project's tabs left, want 5", n)
	}
}

// The harness closes any project by id; a flagged but done session doesn't
// hold it up.
func TestProjectCloseByHarness(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	withState(ts, ids["m"], "s-m", claude.Done)
	if _, fail := opCall(t, srv, "look", ids["s"], map[string]any{"text": "Done, have a look"}); fail != "" {
		t.Fatal(fail)
	}
	if _, fail := opCall(t, srv, "project-close", ids["harness"], nil); fail != "project_close needs a project" {
		t.Fatalf("project-close with no project failed with %q", fail)
	}
	got, fail := opCall(t, srv, "project-close", ids["harness"], map[string]any{"project": p})
	if fail != "" || got != "closed "+p+": 3 tabs" {
		t.Fatalf("project-close gave %q, %q", got, fail)
	}
	if q, _ := srv.work.Get(p); !q.Archived {
		t.Fatal("the project wasn't archived")
	}
	eventually(t, 10*time.Second, "the project's tabs to close", func() bool { return len(projectTabs(ts, p)) == 0 })
	if closed := ts.ClosedTabs(); len(closed) < 2 || closed[0].Record.ID != ids["m"] {
		t.Fatalf("closed tabs %+v, want the main agent's last", closed)
	}
	if ts.Get(ids["harness"]) == nil {
		t.Fatal("the harness closed")
	}
}

// Any main agent closes any project, by its id or its name, and the log says
// which project and who. It stays open itself.
func TestProjectCloseByAnotherMainAgent(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s", "other")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	q, err := srv.work.Create("Garden", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["other"], q.ID, "builder", "main", "Garden")
	if _, fail := opCall(t, srv, "project-close", ids["other"], map[string]any{"project": p}); fail != "can't close "+p+" yet: m is working" {
		t.Fatalf("project-close with its main agent working failed with %q", fail)
	}
	withState(ts, ids["m"], "s-m", claude.Done)
	if got, fail := opCall(t, srv, "project-close", ids["other"], map[string]any{"project": " ab-616 "}); fail != "" || got != "closed "+p+": 3 tabs" {
		t.Fatalf("project-close gave %q, %q", got, fail)
	}
	if got, _ := srv.work.Get(p); !got.Archived {
		t.Fatal("the project wasn't archived")
	}
	if got, _ := srv.work.Get(q.ID); got.Archived || ts.Get(ids["other"]) == nil {
		t.Fatal("the caller's own project closed")
	}
	if got, fail := opCall(t, srv, "project-restore", ids["other"], map[string]any{"project": "AB-616"}); fail != "" || got != "restored "+p {
		t.Fatalf("project-restore gave %q, %q", got, fail)
	}
	if got, _ := srv.work.Get(p); got.Archived {
		t.Fatal("the project wasn't restored")
	}
	log, err := os.ReadFile(paths.MainAgentActs())
	if err != nil {
		t.Fatal(err)
	}
	for _, did := range []string{"archived", "restored"} {
		if !strings.Contains(string(log), `"did":"`+did+`","project":"`+p+`"`) {
			t.Errorf("the log lacks %s: %s", did, log)
		}
	}
}

// An archived project whose id is an open one's name doesn't hide it, nor the
// other way round.
func TestProjectNamedPrefersTheOneAskedFor(t *testing.T) {
	srv, _, _, _, _ := harnessServer(t)
	make := func(name string, archived bool) string {
		p, err := srv.work.Create(name, "", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if archived {
			if err := srv.work.Archive(p.ID); err != nil {
				t.Fatal(err)
			}
		}
		return p.ID
	}
	old, open := make("Back garden", true), make("Back Garden", false)
	for archived, want := range map[bool]string{true: old, false: open} {
		if p, err := srv.projectNamed(" back garden ", archived); err != nil || p.ID != want {
			t.Errorf("archived %v gave %q, %v, want %q", archived, p.ID, err, want)
		}
		// An id is that project, whatever another is called.
		if p, err := srv.projectNamed(old, archived); err != nil || p.ID != old {
			t.Errorf("its id, archived %v, gave %q, %v", archived, p.ID, err)
		}
	}
	second := make("Back garden", false)
	if _, err := srv.projectNamed("back garden", false); err == nil || !strings.Contains(err.Error(), open) || !strings.Contains(err.Error(), second) {
		t.Errorf("two of one name gave %v", err)
	}
	if _, err := srv.projectNamed("shed", false); err == nil || err.Error() != `no project "shed"` {
		t.Errorf("an unknown one gave %v", err)
	}
}

// A main agent doesn't put another above a project's own: only the harness
// does.
func TestAMainAgentLeavesAnothersMainAgentInCharge(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "mine", "theirs")
	p, _ := srv.work.Create("Garden", "", time.Now())
	q, _ := srv.work.Create("Shed", "", time.Now())
	inProject(ts, ids["mine"], p.ID, "builder", "main", "Garden")
	inProject(ts, ids["theirs"], q.ID, "planner", "main", "Shed")
	args := map[string]any{"project": q.ID, "shape": "single", "role": "builder"}
	if _, fail := opCallAny(t, srv, "project-create", ids["mine"], args); !strings.Contains(fail, "has a main agent already") {
		t.Fatalf("carrying on there failed with %q", fail)
	}
	if srv.mainOf(q.ID) != ids["theirs"] {
		t.Fatal("its main agent was replaced")
	}
}

// Archiving what was closed twice says so.
func TestProjectCloseOfAnArchivedProject(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	p, _ := srv.work.Create("Garden", "", time.Now())
	must(t, srv.work.Archive(p.ID))
	if _, fail := opCall(t, srv, "project-close", ids["harness"], map[string]any{"project": "Garden"}); fail != p.ID+" is archived already" {
		t.Fatalf("it failed with %q", fail)
	}
}

// A closed main agent that's opened again from the tab history is its
// project's again, so nothing says it was finished.
func TestReopeningAMainAgentClearsTheMark(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	must(t, srv.work.FinishMain(p))
	srv.reopened(Reopened{Tab: ts.Get(ids["m"]), Was: "before"})
	if got, _ := srv.work.Get(p); got.MainFinished || got.Main != ids["m"] {
		t.Fatalf("the project is %+v", got)
	}
}

// A project with no session left open can be closed too.
func TestProjectCloseWithNoTabs(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	p, err := srv.work.Create("Garden", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got, fail := opCall(t, srv, "project-close", ids["harness"], map[string]any{"project": p.ID}); fail != "" || got != "closed "+p.ID+": 0 tabs" {
		t.Fatalf("project-close gave %q, %q", got, fail)
	}
}

// Closing a project's main agent leaves the project open, so the answer says
// how to archive it, and the window is told not to start it again unasked. A
// standing project's is only being closed.
func TestClosingAMainAgentOffersToArchive(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	withState(ts, ids["m"], "s-m", claude.Done)
	finished := func() bool { got, _ := srv.work.Get(p); return got.MainFinished }
	if got, fail := opCall(t, srv, "close-tab", ids["harness"], map[string]any{"id": ids["s"]}); fail != "" || got != "ok" || finished() {
		t.Fatalf("closing a session gave %q, %q, finished %v", got, fail, finished())
	}
	got, fail := opCall(t, srv, "close-tab", ids["harness"], map[string]any{"id": ids["m"]})
	if want := "ok, but AB-616 is still open without its main agent: if it's finished, archive it with project_close " + p; fail != "" || got != want {
		t.Fatalf("closing the main agent gave %q, %q", got, fail)
	}
	if !finished() {
		t.Fatal("the project doesn't say its main agent was closed")
	}
	if err := srv.work.SetMain(p, "x"); err != nil {
		t.Fatal(err)
	}
	if finished() {
		t.Fatal("a new main agent leaves the old one's mark")
	}
}

func TestClosingAStandingMainAgentOffersNothing(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	withState(ts, ids["m"], "s-m", claude.Done)
	set := ts.cfg()
	set.StandingProjects = []settings.StandingProject{{Name: "AB-616"}}
	ts.setSettings(set)
	got, fail := opCall(t, srv, "close-tab", ids["harness"], map[string]any{"id": ids["m"]})
	if q, _ := srv.work.Get(p); fail != "" || got != "ok" || q.MainFinished {
		t.Fatalf("closing it gave %q, %q, finished %v", got, fail, q.MainFinished)
	}
}

// Anyone but the harness and a main agent is refused.
func TestProjectCloseRefusesOthers(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s", "other", "top")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	q, err := srv.work.Create("AB-700", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["other"], q.ID, "builder", "main", "AB-700")
	inProject(ts, ids["top"], "", "builder", "", "")
	const refused = "only the harness or a main agent can close a project"
	for _, tc := range []struct {
		caller string
		args   map[string]any
	}{
		{ids["s"], nil},
		{ids["s"], map[string]any{"project": p}},
		{ids["top"], map[string]any{"project": p}},
	} {
		if _, fail := opCall(t, srv, "project-close", tc.caller, tc.args); fail != refused {
			t.Errorf("project-close from %s %v failed with %q", tc.caller, tc.args, fail)
		}
	}
	for _, id := range []string{p, q.ID} {
		if got, _ := srv.work.Get(id); got.Archived {
			t.Fatalf("project %s was archived", id)
		}
	}
}

// A standing project can be closed on purpose, and the answer says it
// won't come back on the next launch.
func TestProjectCloseStanding(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	set := ts.cfg()
	set.StandingProjects = []settings.StandingProject{{Name: "AB-616"}}
	ts.setSettings(set)
	got, fail := opCall(t, srv, "project-close", ids["harness"], map[string]any{"project": p})
	if fail != "can't close "+p+" yet: m is working" {
		t.Fatalf("project-close with the main agent working gave %q, %q", got, fail)
	}
	withState(ts, ids["m"], "s-m", claude.Done)
	got, fail = opCall(t, srv, "project-close", ids["harness"], map[string]any{"project": p})
	if want := "closed " + p + ": 3 tabs (a standing project, so it stays archived on the next launch)"; fail != "" || got != want {
		t.Fatalf("project-close gave %q, %q, want %q", got, fail, want)
	}
	if q, _ := srv.work.Get(p); !q.Archived {
		t.Fatal("the standing project wasn't archived")
	}
}

// A tab whose program is still starting, or that can't be reached, can't be
// closed, so closing is refused and names it.
func TestProjectCloseRefusesUnlistedTabs(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	withState(ts, ids["s"], "s-s", claude.Working)
	ts.mu.Lock()
	ts.pending["zp"] = store.TabRecord{ID: "zp", Name: "late", Kind: "claude", ProjectID: p, Order: 1000}
	ts.heldAside["zh"] = store.TabRecord{ID: "zh", Name: "lost", Kind: "claude", ProjectID: p, Order: 1001}
	ts.mu.Unlock()
	_, fail := opCall(t, srv, "project-close", ids["m"], nil)
	want := "can't close " + p + " yet: s is working, late is starting, lost can't be reached, so it can't be closed"
	if fail != want {
		t.Fatalf("project-close failed with %q, want %q", fail, want)
	}
	if q, _ := srv.work.Get(p); q.Archived {
		t.Fatal("the project was archived")
	}
}

// A Claude that has only just started is busy, and so is one in a float
// over a project's tab, the caller's own included, under that tab's name.
func TestProjectCloseRefusesStartingAndFloats(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s", "new")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	inProject(ts, ids["new"], p, "builder", "1B2", "")
	ts.update(ids["new"], func(r *store.TabRecord) bool { r.Kind, r.Claude, r.Resume = "claude", nil, ""; return true })
	for owner, state := range map[string]claude.State{"m": claude.Working, "s": claude.NeedsYou} {
		f := shellOf(t, ts, ids[owner])
		withState(ts, f, "f-"+owner, state)
	}
	_, fail := opCall(t, srv, "project-close", ids["m"], nil)
	if want := "can't close " + p + " yet: m is working, s is waiting on the user, new is starting"; fail != want {
		t.Fatalf("project-close failed with %q, want %q", fail, want)
	}
	if q, _ := srv.work.Get(p); q.Archived {
		t.Fatal("the project was archived")
	}
}

// The caller's own tab outlives its call, so the answer gets out: here it
// is the project's only tab, with nothing else to wait for.
func TestProjectCloseAnswersBeforeCallerGoes(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m")
	p, err := srv.work.Create("AB-616", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["m"], p.ID, "planner", "main", "AB-616")
	if got, fail := opCall(t, srv, "project-close", ids["m"], nil); fail != "" || got != "closed "+p.ID+": 1 tabs" {
		t.Fatalf("project-close gave %q, %q", got, fail)
	}
	time.Sleep(answerWait / 2)
	if ts.Get(ids["m"]) == nil {
		t.Fatal("the caller's tab went before its answer could reach it")
	}
	eventually(t, 10*time.Second, "the caller's tab to close", func() bool { return ts.Get(ids["m"]) == nil })
}

// A server stopping part-way through a close closes the main agent at
// once, rather than leave it open in an archived project: both as the tabs
// are about to be let go of, and when the server's work ends.
func TestProjectCloseFinishedByStop(t *testing.T) {
	for name, stop := range map[string]func(*Server){
		"before the tabs go": (*Server).closeMains,
		"server done":        (*Server).close,
	} {
		t.Run(name, func(t *testing.T) {
			dir := setup(t)
			ts := newTabs(t)
			srv := newServer(ts, "")
			if name != "server done" {
				t.Cleanup(srv.close)
			}
			ws, err := work.Open(paths.ProjectsFile())
			if err != nil {
				t.Fatal(err)
			}
			srv.work = ws
			p, err := ws.Create("AB-616", "", time.Now())
			if err != nil {
				t.Fatal(err)
			}
			m := mustNew(t, ts, "shell", dir, "m")
			inProject(ts, m, p.ID, "planner", "main", "AB-616")
			// Its holder kills it 3 s after the hangup it ignores.
			stuck, err := ts.New("command", dir, "stuck", []string{"sh", "-c", "trap '' HUP; echo ready; while :; do sleep 0.1; done"})
			if err != nil {
				t.Fatal(err)
			}
			waitScreen(t, stuck, "ready")
			inProject(ts, stuck.Record.ID, p.ID, "", "", "")
			if err := srv.archiveProject(p.ID, nil); err != nil {
				t.Fatal(err)
			}
			stop(srv)
			eventually(t, 10*time.Second, "the main agent to close", func() bool { return ts.Get(m) == nil })
			if ts.Get(stuck.Record.ID) == nil {
				t.Fatal("the main agent waited for the stuck tab")
			}
		})
	}
}

// A tab still coming back after a restart is closed with its project, but
// not while its Claude was working.
func TestProjectCloseReachesTabsStillComingBack(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "m", "s")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	back := func(state claude.State) {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		ts.pending["back"] = store.TabRecord{ID: "back", Name: "back", Kind: "claude", ProjectID: p, Order: 1000,
			Claude: &claude.Session{ID: "s-back", State: state}}
		ts.returning["back"] = true
	}
	back(claude.Working)
	if _, fail := opCall(t, srv, "project-close", ids["m"], nil); fail != "can't close "+p+" yet: back is working" {
		t.Fatalf("project-close failed with %q", fail)
	}
	back(claude.Done)
	if got, fail := opCall(t, srv, "project-close", ids["m"], nil); fail != "" || got != "closed "+p+": 4 tabs" {
		t.Fatalf("project-close gave %q, %q", got, fail)
	}
	// Each tab is told on a goroutine of its own, after the answer.
	eventually(t, 10*time.Second, "the tab coming back to be told to close", func() bool {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		return ts.pending["back"].Closing
	})
}

// A shell of the project's float closes with it, and holds the closing up
// while a Claude in it is working.
func TestProjectCloseTakesFloatShells(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t, "m", "s")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	sh, err := ts.NewFloatShell(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	id := sh.Record.ID
	ts.Rename(id, "scratch")
	withState(ts, id, "s-sh", claude.Working)
	if _, fail := opCall(t, srv, "project-close", ids["m"], nil); fail != "can't close "+p+" yet: scratch is working" {
		t.Fatalf("project-close failed with %q", fail)
	}
	withState(ts, id, "s-sh", claude.Done)
	if got, fail := opCall(t, srv, "project-close", ids["m"], nil); fail != "" || got != "closed "+p+": 3 tabs" {
		t.Fatalf("project-close gave %q, %q", got, fail)
	}
	eventually(t, 10*time.Second, "the shell to close", func() bool { return ts.Get(id) == nil })
}
