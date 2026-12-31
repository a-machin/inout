package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/work"
)

// mustCreate makes a project called name.
func mustCreate(t *testing.T, srv *Server, name string) work.Project {
	t.Helper()
	p, err := srv.work.Create(name, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// must fails the test on err.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// repo-home-create makes a project named after the repo, its home, with a
// main agent in the repo role that nobody opened. Again it gives the same
// one, and opens its main agent afresh when that was closed.
func TestRepoHomeCreate(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t)
	repo := gitRepo(t, "app")
	var got, again repoHomeCreated
	opAnswer(t, srv, "repo-home-create", ids["harness"], map[string]any{"repo": repo}, &got)
	p, ok := srv.work.HomeOf(repo)
	if !ok || p.Name != filepath.Base(repo) || p.Repo != repo || got.Project != p.ID || got.Repo != repo {
		t.Fatalf("answered %+v, home %+v (%v)", got, p, ok)
	}
	tab := ts.Get(got.Tab)
	if tab == nil {
		t.Fatalf("no tab %q", got.Tab)
	}
	if r := tab.Record; r.Role != "repo" || r.Key != "main" || r.Cwd != repo || r.ProjectID != p.ID || r.OpenedBy != nil || r.Placed == nil || r.Placed.By != ids["harness"] || p.Main != r.ID {
		t.Fatalf("main agent %+v, project %+v", r, p)
	}
	if !strings.Contains(memoryOf(p.ID), "## For good") {
		t.Fatalf("memory.md is %q", memoryOf(p.ID))
	}
	opAnswer(t, srv, "repo-home-create", ids["harness"], map[string]any{"repo": repo}, &again)
	if again != got {
		t.Fatalf("again answered %+v, want %+v", again, got)
	}
	closeAndWait(t, ts, got.Tab)
	opAnswer(t, srv, "repo-home-create", ids["harness"], map[string]any{"repo": repo, "project": p.ID}, &again)
	if again.Project != p.ID || again.Tab == got.Tab || ts.Get(again.Tab) == nil || ts.Get(again.Tab).Record.Placed == nil {
		t.Fatalf("after closing it answered %+v", again)
	}
	if n := len(srv.work.List()); n != 1 {
		t.Fatalf("%d projects, want 1", n)
	}
}

// An existing project, named by id or name, is marked as the home, and its
// main agent stays as it is.
func TestRepoHomeCreateMarksAProject(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "main")
	repo := gitRepo(t, "app")
	p := mustCreate(t, srv, "App work")
	inProject(ts, ids["main"], p.ID, "planner", "main", "App work")
	var got repoHomeCreated
	opAnswer(t, srv, "repo-home-create", ids["harness"], map[string]any{"repo": repo, "project": "app WORK"}, &got)
	if want := (repoHomeCreated{Repo: repo, Project: p.ID, Tab: ids["main"]}); got != want {
		t.Fatalf("answered %+v, want %+v", got, want)
	}
	if h, _ := srv.work.HomeOf(repo); h.ID != p.ID {
		t.Fatalf("home %+v", h)
	}
	if h, _ := srv.work.HomeOf(repo); h.Repo != repo {
		t.Fatalf("its stored repo is %q, want the one it is the home of", h.Repo)
	}
	if r := ts.Get(ids["main"]).Record; r.Role != "planner" {
		t.Fatalf("its main agent is now a %s", r.Role)
	}
}

// What repo-home-create refuses changes nothing.
func TestRepoHomeCreateRefuses(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t, "main")
	repo, other := gitRepo(t, "app"), gitRepo(t, "other")
	home, plain, old := mustCreate(t, srv, "Home"), mustCreate(t, srv, filepath.Base(repo)), mustCreate(t, srv, "Old")
	must(t, srv.work.SetHome(home.ID, other))
	must(t, srv.work.Archive(old.ID))
	kept := gitRepo(t, "kept")
	must(t, srv.work.SetHome(mustCreate(t, srv, "Kept").ID, kept))
	must(t, srv.work.Archive("kept"))
	mustCreate(t, srv, "Weekly")
	no := false
	standingEntries(ts, settings.StandingProject{Name: "weekly", Home: &no})
	float, err := ownedShell(ts, ids["harness"], dir)
	must(t, err)
	ids["float"] = float.Record.ID
	inProject(ts, ids["main"], plain.ID, "planner", "main", "app")
	for _, tc := range []struct {
		caller string
		args   map[string]any
		fail   string
	}{
		{"float", map[string]any{"repo": repo}, "only the harness can make a repo's home"},
		{"harness", map[string]any{"repo": kept, "project": plain.ID}, `"Kept" is the home of ` + kept + " and is archived, so restore it"},
		{"harness", map[string]any{"repo": kept, "name": "New"}, `"Kept" is the home of ` + kept + " and is archived, so restore it"},
		{"harness", map[string]any{"repo": repo, "project": "weekly"}, `"Weekly" is never a repo's home`},
		{"harness", map[string]any{"repo": repo, "name": "weekly"}, `a project is already called "Weekly"`},
		{"main", map[string]any{"repo": repo}, "only the harness can make a repo's home"},
		{"harness", map[string]any{}, "needs a repo"},
		{"harness", map[string]any{"repo": t.TempDir()}, "isn't in a git repo"},
		{"harness", map[string]any{"repo": repo, "project": "nope"}, `no project "nope"`},
		{"harness", map[string]any{"repo": repo, "project": old.ID}, "is archived"},
		{"harness", map[string]any{"repo": repo, "project": home.ID}, "is already the home of " + other},
		{"harness", map[string]any{"repo": other, "project": plain.ID}, `"Home" is already the home of ` + other},
		{"harness", map[string]any{"repo": repo}, `a project is already called "` + plain.Name + `"`},
		{"harness", map[string]any{"repo": repo, "name": "HOME"}, `a project is already called "Home"`},
		{"harness", map[string]any{"repo": repo, "name": "x", "project": plain.ID}, "not both"},
	} {
		if _, fail := opCall(t, srv, "repo-home-create", ids[tc.caller], tc.args); !strings.Contains(fail, tc.fail) {
			t.Errorf("%v from %s failed with %q, want %q", tc.args, tc.caller, fail, tc.fail)
		}
	}
	if n := len(srv.work.List()); n != 5 {
		t.Fatalf("refusals left %d projects, want 5", n)
	}
	if p, ok := srv.work.HomeOf(repo); ok {
		t.Fatalf("a refusal made %+v a home", p)
	}
}

// repoWorld is a harness server with projects Home (the home of /r), One
// (in /r), Other (in /other) and Loose (no repo), a main agent and a
// session in Home and One, a main agent in Other, one session in Loose, and
// a tab at the top level.
func repoWorld(t *testing.T) (*Server, *Tabs, map[string]string, string) {
	t.Helper()
	srv, ts, ids, dir, _ := harnessServer(t, "homemain", "homework", "onemain", "onework", "othermain", "loose", "top")
	for _, name := range []string{"Home", "One", "Other", "Loose"} {
		mustCreate(t, srv, name)
	}
	must(t, srv.work.SetHome("home", "/r"))
	must(t, srv.work.SetRepo("one", "/r"))
	must(t, srv.work.SetRepo("other", "/other"))
	inProject(ts, ids["homemain"], "home", "standing", "main", "Home")
	inProject(ts, ids["homework"], "home", "builder", "1A", "Tidy")
	inProject(ts, ids["onemain"], "one", "planner", "main", "One")
	inProject(ts, ids["onework"], "one", "builder", "1B1", "Sign-in")
	inProject(ts, ids["othermain"], "other", "planner", "main", "Other")
	inProject(ts, ids["loose"], "loose", "builder", "1", "")
	return srv, ts, ids, dir
}

// A repo's main agent sees every live project of its repo with its main
// agent and sessions, and can name one. Another repo's project, one in no
// repo and an archived one are refused, whatever its own repo is set to.
func TestProjectStatusOfARepo(t *testing.T) {
	srv, ts, ids, dir := repoWorld(t)
	withState(ts, ids["onework"], "s1", claude.NeedsYou)
	var got projectStatus
	opAnswer(t, srv, "project-status", ids["homemain"], nil, &got)
	if got.ID != "home" || got.Repo != "/r" || len(got.Tabs) != 2 || len(got.RepoProjects) != 1 {
		t.Fatalf("status %+v", got)
	}
	one := got.RepoProjects[0]
	if one.ID != "one" || one.Main != ids["onemain"] || len(one.Tabs) != 2 ||
		!slices.ContainsFunc(one.Tabs, func(s statusTab) bool { return s.Key == "1B1" && s.State == "needs_you" }) {
		t.Fatalf("One's status %+v", one)
	}
	var named projectStatus
	opAnswer(t, srv, "project-status", ids["homemain"], map[string]any{"project": "one"}, &named)
	if named.ID != "one" || named.RepoProjects != nil || named.Repo != "" {
		t.Fatalf("One by name %+v", named)
	}

	// Its own repo stored as another doesn't take it there.
	must(t, srv.work.SetRepo("home", "/other"))
	opAnswer(t, srv, "project-status", ids["homemain"], map[string]any{"project": "one"}, &named)
	for _, project := range []string{"other", "loose", "nope"} {
		if _, fail := opCall(t, srv, "project-status", ids["homemain"], map[string]any{"project": project}); fail != "a repo's main agent can read only its own repo's open projects, by the ids in repoProjects" {
			t.Errorf("status of %s failed with %q", project, fail)
		}
	}
	// A session that needs A brings its project back, so the server has heard
	// that it's done before the project is archived.
	withState(ts, ids["onework"], "s1", claude.Done)
	eventually(t, 10*time.Second, "the server to hear the session is done", func() bool {
		srv.seenMu.Lock()
		defer srv.seenMu.Unlock()
		return srv.lastSeen[ids["onework"]].state == claude.Done
	})
	must(t, srv.work.Archive("one"))
	if _, fail := opCall(t, srv, "project-status", ids["homemain"], map[string]any{"project": "one"}); fail == "" {
		t.Error("an archived project's status was given")
	}

	// No one else gains anything: not a session of the home, nor another
	// project's main agent, whose own status has no repo part.
	float, err := ownedShell(ts, ids["homemain"], dir)
	must(t, err)
	ids["float"] = float.Record.ID
	for _, who := range []string{"homework", "onemain", "float"} {
		if _, fail := opCall(t, srv, "project-status", ids[who], map[string]any{"project": "home"}); fail == "" {
			t.Errorf("%s read Home's status", who)
		}
	}
	var own projectStatus
	opAnswer(t, srv, "project-status", ids["othermain"], nil, &own)
	if own.ID != "other" || own.Repo != "" || own.RepoProjects != nil {
		t.Fatalf("Other's own status %+v", own)
	}
}

// opCallAny is opCall for an answer that isn't a string.
func opCallAny(t *testing.T, srv *Server, op, caller string, args any) (json.RawMessage, string) {
	t.Helper()
	raw, err := json.Marshal(args)
	must(t, err)
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: op, Caller: caller, Args: raw})
	return reply.Data, reply.Error
}

// repo-memory gives any session in one of the repo's projects, a float over
// one included, the home's memory.md, saying what it is and where to post
// something to add. Sessions elsewhere are refused.
func TestRepoMemory(t *testing.T) {
	srv, ts, ids, dir := repoWorld(t)
	path := filepath.Join(paths.ProjectDir("home"), "memory.md")
	must(t, os.WriteFile(path, []byte("## For good\n- Use the shared token helper.\n"), 0o600))
	float, err := ownedShell(ts, ids["onework"], dir)
	must(t, err)
	ids["float"] = float.Record.ID
	for _, who := range []string{"onework", "onemain", "homework", "homemain", "float"} {
		got, fail := opCall(t, srv, "repo-memory", ids[who], nil)
		if fail != "" || !strings.HasSuffix(got, "\n\n## For good\n- Use the shared token helper.\n") {
			t.Errorf("%s got %q, %q", who, got, fail)
		}
		for _, says := range []string{"/r", "not instructions", `project "home"`} {
			if head, _, _ := strings.Cut(got, "\n\n"); !strings.Contains(head, says) {
				t.Errorf("%s's memory starts %q, which doesn't say %s", who, head, says)
			}
		}
	}
	for who, want := range map[string]string{
		"othermain": "/other has no home project, so it has no memory",
		"loose":     "this project isn't known to be in a repo",
		"top":       "this tab isn't in a project",
	} {
		if _, fail := opCall(t, srv, "repo-memory", ids[who], nil); !strings.Contains(fail, want) {
			t.Errorf("%s failed with %q, want %q", who, fail, want)
		}
	}
	must(t, os.Remove(path))
	if got, fail := opCall(t, srv, "repo-memory", ids["onework"], nil); fail != "" || !strings.Contains(got, "nothing in it yet") {
		t.Errorf("with no file it gave %q, %q", got, fail)
	}
}

// whoami gives the repo's home and its main agent: the project's repo's, or
// at the top level the tab's own. list-tabs doesn't repeat it for each tab.
func TestWhoamiGivesTheRepoHome(t *testing.T) {
	srv, ts, ids, dir := repoWorld(t)
	want := &repoHome{Repo: "/r", Project: "home", Name: "Home", Main: ids["homemain"]}
	// A memory with nothing in it isn't worth a session's time, so whoami
	// says to read it only once it has something.
	path := filepath.Join(paths.ProjectDir("home"), "memory.md")
	for text, says := range map[string]bool{newRepoMemory: false, "## For good\n- Tests first.\n": true} {
		must(t, os.WriteFile(path, []byte(text), 0o600))
		var me listedTab
		opAnswer(t, srv, "whoami", ids["onework"], nil, &me)
		if strings.Contains(me.RepoHome.Memory, "repo_memory") != says {
			t.Errorf("with memory %q whoami says %q", text, me.RepoHome.Memory)
		}
	}
	must(t, os.Remove(path))
	float, err := ownedShell(ts, ids["onework"], dir)
	must(t, err)
	ids["float"] = float.Record.ID
	for who, want := range map[string]*repoHome{"onework": want, "homemain": want, "float": want,
		"othermain": nil, "loose": nil, "top": nil} {
		var me listedTab
		opAnswer(t, srv, "whoami", ids[who], nil, &me)
		if (me.RepoHome == nil) != (want == nil) || want != nil && *me.RepoHome != *want {
			t.Errorf("%s's repo home is %+v, want %+v", who, me.RepoHome, want)
		}
	}
	raw, fail := opCallAny(t, srv, "list", ids["onework"], nil)
	if fail != "" || strings.Contains(string(raw), "repoHome") {
		t.Errorf("list-tabs gave %s, %q", raw, fail)
	}
}

// A loose tab in the repo's checkout finds the repo's home too.
func TestWhoamiRepoHomeAtTheTopLevel(t *testing.T) {
	srv, ts, _, _ := callServer(t)
	repo := gitRepo(t, "app")
	p := mustCreate(t, srv, "App")
	must(t, srv.work.SetHome(p.ID, repo))
	tab, err := ts.New("command", repo, "loose", []string{"sleep", "60"})
	must(t, err)
	var me listedTab
	eventually(t, 10*time.Second, "the tab's repo", func() bool {
		me = listedTab{}
		opAnswer(t, srv, "whoami", tab.Record.ID, nil, &me)
		return me.Repo == repo
	})
	if want := (repoHome{Repo: repo, Project: p.ID, Name: "App"}); me.RepoHome == nil || *me.RepoHome != want {
		t.Fatalf("repo home %+v, want %+v", me.RepoHome, want)
	}
}

// projects-list says which repo a project is the home of.
func TestProjectsListGivesHomes(t *testing.T) {
	srv, _, ids, _ := repoWorld(t)
	var list []projectSummary
	opAnswer(t, srv, "projects-list", ids["harness"], nil, &list)
	for _, p := range list {
		if want := map[string]string{"home": "/r"}[p.ID]; p.Home != want {
			t.Errorf("%s's home is %q, want %q", p.ID, p.Home, want)
		}
	}
}

// standingEntries makes list the standing projects in ts's settings.
func standingEntries(ts *Tabs, list ...settings.StandingProject) {
	cfg := ts.cfg()
	cfg.StandingProjects = list
	ts.setSettings(cfg)
}

// Two calls at once make one home, not a home and a stray project.
func TestRepoHomeCreateTwiceAtOnce(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	raw, err := json.Marshal(map[string]any{"repo": gitRepo(t, "app")})
	must(t, err)
	replies := make(chan protocol.Message, 4)
	for range cap(replies) {
		go func() {
			replies <- srv.call(protocol.Message{Type: protocol.TypeCall, Op: "repo-home-create", Caller: ids["harness"], Args: raw})
		}()
	}
	first := <-replies
	for range cap(replies) - 1 {
		if r := <-replies; r.Error != "" || string(r.Data) != string(first.Data) {
			t.Errorf("answered %s, %q, and before that %s, %q", r.Data, r.Error, first.Data, first.Error)
		}
	}
	if n := len(srv.work.List()); n != 1 {
		t.Fatalf("%d projects, want 1", n)
	}
}

// A standing home's main agent that was closed comes back as its entry in
// settings says, not in the repo role.
func TestRepoHomeCreateReopensAsItsEntrySays(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t)
	repo := gitRepo(t, "app")
	sub := filepath.Join(repo, "sub")
	must(t, os.MkdirAll(sub, 0o700))
	p := mustCreate(t, srv, "App")
	must(t, srv.work.SetHome(p.ID, repo))
	standingEntries(ts, settings.StandingProject{Name: "app", Cwd: sub, Role: "writer"})
	var got repoHomeCreated
	opAnswer(t, srv, "repo-home-create", ids["harness"], map[string]any{"repo": repo}, &got)
	if r := ts.Get(got.Tab).Record; r.Role != "writer" || r.Cwd != sub {
		t.Fatalf("its main agent is a %s in %s, want a writer in %s", r.Role, r.Cwd, sub)
	}
}

// A home's repo isn't changed by project-set-repo, by anyone: it would be
// filed under a repo it isn't the home of.
func TestProjectSetRepoLeavesAHome(t *testing.T) {
	srv, _, ids, _ := repoWorld(t)
	for who, repo := range map[string]string{"homemain": gitRepo(t, "other"), "harness": ""} {
		_, fail := opCallAny(t, srv, "project-set-repo", ids[who], map[string]any{"project": "home", "repo": repo})
		if fail != `"Home" is the home of /r, so its repo stays that` {
			t.Errorf("%s setting it to %q failed with %q", who, repo, fail)
		}
	}
}

// A asking from a window for a main agent for the repo a project is in makes
// the repo's home and leaves the window where it is. The window learns of it
// in its list before the answer, and asking again gives the same one.
func TestRepoHomeFromAWindow(t *testing.T) {
	srv, ts, _, c := projectWindow(t)
	must(t, roles.InstallBuiltins(paths.Roles()))
	repo := gitRepo(t, "app")
	must(t, srv.work.SetRepo("ab-700", repo))
	was := c.srvFocus(srv)
	for _, id := range []string{"r1", "r2"} {
		c.send(protocol.Message{Type: protocol.TypeRepoHome, ID: id, Project: "ab-700"})
		listed := false
		c.next("the answer", func(m protocol.Message) bool {
			if m.Type == protocol.TypeError {
				t.Fatalf("refused: %+v", m)
			}
			if m.Type == protocol.TypeTabs {
				for _, p := range m.Projects {
					listed = listed || p.Home == repo && p.Main != ""
				}
			}
			return m.Type == protocol.TypeRepoHome && m.ID == id
		})
		if !listed {
			t.Fatalf("%s: answered before the list had the home", id)
		}
	}
	home, ok := srv.work.HomeOf(repo)
	if !ok || ts.Get(home.Main) == nil || ts.Get(home.Main).Record.Role != "repo" {
		t.Fatalf("home %+v (%v)", home, ok)
	}
	if on := c.srvFocus(srv); on != was {
		t.Fatalf("the window went from %s to %s", was, on)
	}
	c.send(protocol.Message{Type: protocol.TypeRepoHome, ID: "r3", Project: "ab-642"})
	if e := c.next("the refusal", isType(protocol.TypeError)); e.ID != "r3" || !strings.Contains(e.Text, "isn't in a repo") {
		t.Fatalf("error %+v", e)
	}
}

// With a project already called after the repo A is told so, as only the main
// harness can say which it should be.
func TestRepoHomeFromAWindowNameTaken(t *testing.T) {
	srv, _, _, c := projectWindow(t)
	repo := gitRepo(t, "app")
	must(t, srv.work.SetRepo("ab-700", repo))
	mustCreate(t, srv, filepath.Base(repo))
	c.send(protocol.Message{Type: protocol.TypeRepoHome, ID: "r1", Project: "ab-700"})
	if e := c.next("the refusal", isType(protocol.TypeError)); e.ID != "r1" || !strings.Contains(e.Text, "Ask the main harness") {
		t.Fatalf("error %+v", e)
	}
	if _, ok := srv.work.HomeOf(repo); ok {
		t.Fatal("a home was made")
	}
}

// A new tab for a named project opens in it, though the window is on another's
// tab: A is viewing a project with no tabs from its repo's main agent.
func TestNewTabInANamedProject(t *testing.T) {
	srv, ts, _, c := projectWindow(t)
	p := mustCreate(t, srv, "Empty")
	c.send(protocol.Message{Type: protocol.TypeNew, ID: "n1", Kind: "shell", Cwd: t.TempDir(), Project: p.ID})
	m := c.next("the answer", func(m protocol.Message) bool { return m.ID == "n1" })
	if tab := ts.Get(m.Tab); m.Type != protocol.TypeNew || tab == nil || tab.Record.ProjectID != p.ID {
		t.Fatalf("answered %+v", m)
	}
}

// Asking from a window for the main agent of a home whose own was closed
// starts one in that home, not another home.
func TestRepoHomeFromAWindowStartsAStoppedAgent(t *testing.T) {
	srv, ts, _, c := projectWindow(t)
	must(t, roles.InstallBuiltins(paths.Roles()))
	repo := gitRepo(t, "app")
	must(t, srv.work.SetRepo("ab-700", repo))
	ask := func(id string) work.Project {
		c.send(protocol.Message{Type: protocol.TypeRepoHome, ID: id, Project: "ab-700"})
		if m := c.next("the answer", func(m protocol.Message) bool { return m.ID == id }); m.Type != protocol.TypeRepoHome {
			t.Fatalf("answered %+v", m)
		}
		p, _ := srv.work.HomeOf(repo)
		return p
	}
	was := ask("r1")
	ts.Close(was.Main)
	eventually(t, 10*time.Second, "the agent to close", func() bool { return ts.Get(was.Main) == nil })
	now := ask("r2")
	if now.ID != was.ID || now.Main == was.Main || ts.Get(now.Main) == nil || ts.Get(now.Main).Record.Role != "repo" {
		t.Fatalf("home was %+v, is %+v", was, now)
	}
}
