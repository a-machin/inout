package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// exitedHarness starts project's harness, with a conversation to resume, ends its
// program as an exit does (not by InOut closing the tab), and gives its record.
func exitedHarness(t *testing.T, srv *Server, ts *Tabs, project string) store.TabRecord {
	t.Helper()
	p, _ := srv.work.Get(project)
	id, err := srv.ensureMain(p, settings.StandingProject{})
	if err != nil || id == "" {
		t.Fatalf("ensureMain gave %q, %v", id, err)
	}
	tab := ts.Get(id)
	transcripts(t, ts, tab.Record.ClaudeSession)
	eventually(t, 5*time.Second, "its program", func() bool { return tab.Term.ProgramPID() > 0 })
	syscall.Kill(-tab.Term.ProgramPID(), syscall.SIGKILL)
	eventually(t, 10*time.Second, "the harness to go", func() bool { return ts.Get(id) == nil })
	return tab.Record
}

// Enter on the exited harness's row, and its key, bring it back in its
// conversation: a real window on a real server.
func TestAnExitedHarnessStartsAgainFromItsRow(t *testing.T) {
	for how, do := range map[string]func(j *joined){
		"key": func(j *joined) { j.give(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl | tea.ModShift}) },
		"enter": func(j *joined) {
			j.do(func() tea.Cmd { j.m.Focus(app.BlockList); return nil })
			j.typed("gg\r") // the harness, the first row the keys stop on
		},
	} {
		t.Run(how, func(t *testing.T) {
			j := join(t, false)
			j.put(false)
			was := exitedHarness(t, j.srv, j.ts, "pa")
			j.notePrograms()
			if p, _ := j.srv.work.Get("pa"); p.Main != was.ID || j.srv.mainOf("pa") != "" {
				t.Fatalf("after the exit Main is %q and mainOf %q", p.Main, j.srv.mainOf("pa"))
			}
			if c := j.ts.ClosedTabs(); len(c) != 1 || c[0].Record.ID != was.ID || c[0].Record.Key != "main" || c[0].Record.ProjectID != "pa" {
				t.Fatalf("tab history %+v", c)
			}
			j.agree()
			do(j)
			deadline := time.Now().Add(3 * time.Second)
			for j.srv.mainOf("pa") == "" && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			id := j.srv.mainOf("pa")
			if id == "" {
				t.Fatalf("no harness came back, and the window is at %+v", j.window())
			}
			if r := j.ts.Get(id).Record; r.ClaudeSession != was.ClaudeSession {
				t.Fatalf("it came back in session %s, want %s", r.ClaudeSession, was.ClaudeSession)
			}
			// It's the main agent before the window is taken to it.
			if w, s := j.agree(standing{tab: id, project: "pa"}); w != s || w.tab != id {
				t.Fatalf("the window is at %+v, the server at %+v, want both on it", w, s)
			}
			if p, _ := j.srv.work.Get("pa"); p.Main != id {
				t.Errorf("the project's Main is %q, want %q", p.Main, id)
			}
		})
	}
}

// restartServer is a server with an empty project, pa.
func restartServer(t *testing.T) (*Server, *Tabs, string) {
	t.Helper()
	srv, ts, _ := harnessTabServer(t)
	ts.claudeHome = t.TempDir()
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	srv.work = ws
	p, err := ws.Create("pa", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return srv, ts, p.ID
}

// harnessesOf is how many of project's harnesses are open.
func harnessesOf(ts *Tabs, project string) (n int) {
	for _, tab := range ts.List() {
		if tab.Record.Key == "main" && tab.Record.ProjectID == project {
			n++
		}
	}
	return n
}

// However many windows and keys ask at once, one harness starts, in the
// conversation the last one was in.
func TestStartMainTwiceAtOnceStartsOne(t *testing.T) {
	srv, ts, p := restartServer(t)
	was := exitedHarness(t, srv, ts, p)
	ids, errs := make([]string, 4), make([]error, 4)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() { ids[i], errs[i] = srv.startMain(p, "") })
	}
	wg.Wait()
	for i := range ids {
		if errs[i] != nil || ids[i] == "" || ids[i] != ids[0] {
			t.Errorf("ask %d gave %q, %v; the first %q", i, ids[i], errs[i], ids[0])
		}
	}
	if n := harnessesOf(ts, p); n != 1 {
		t.Fatalf("%d harnesses", n)
	}
	if r := ts.Get(ids[0]).Record; r.ClaudeSession != was.ClaudeSession || !slices.Contains(r.Argv, "--resume") {
		t.Errorf("it came back as %+v", r)
	}
}

// A record kept as a shell that names the conversation to resume comes back in
// it all the same, as Claude in its role.
func TestStartMainResumesARecordKeptAsAShell(t *testing.T) {
	srv, ts, p := restartServer(t)
	was := exitedHarness(t, srv, ts, p)
	got, err := ts.Reopen(was.ID, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	ts.update(got.Tab.Record.ID, func(r *store.TabRecord) bool {
		r.Kind, r.ClaudeSession, r.Resume, r.Claude = "shell", "", was.ClaudeSession, nil
		return true
	})
	ts.Close(got.Tab.Record.ID)
	eventually(t, 10*time.Second, "it to go", func() bool { return harnessesOf(ts, p) == 0 })
	if c := ts.ClosedTabs()[0].Record; c.Kind != "shell" || c.Resume != was.ClaudeSession || c.Key != "main" {
		t.Fatalf("kept as %+v", c)
	}
	id, err := srv.startMain(p, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := ts.Get(id).Record; r.Kind != "claude" || r.ClaudeSession != was.ClaudeSession || r.Role != was.Role || r.Key != "main" || !slices.Contains(r.Argv, "--resume") {
		t.Errorf("it came back as %+v", r)
	}
}

// With no conversation on record it starts afresh, as Claude in the role and
// folder it had, and never as a shell.
func TestStartMainWithNothingToResumeStartsAfresh(t *testing.T) {
	srv, ts, p := restartServer(t)
	was := exitedHarness(t, srv, ts, p)
	dir := t.TempDir()
	got, err := ts.Reopen(was.ID, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	ts.update(got.Tab.Record.ID, func(r *store.TabRecord) bool {
		r.Kind, r.ClaudeSession, r.Resume, r.Claude, r.Cwd = "shell", "", "", nil, dir
		return true
	})
	ts.Close(got.Tab.Record.ID)
	eventually(t, 10*time.Second, "it to go", func() bool { return harnessesOf(ts, p) == 0 })
	id, err := srv.startMain(p, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := ts.Get(id).Record; r.Kind != "claude" || r.Key != "main" || r.Role != was.Role || r.Cwd != dir || r.ClaudeSession == was.ClaudeSession {
		t.Errorf("it started as %+v", r)
	}
	if n := harnessesOf(ts, p); n != 1 {
		t.Errorf("%d harnesses", n)
	}
}

// A project that never had a harness gets one, and an archived one doesn't.
func TestStartMainInAProjectWithoutOne(t *testing.T) {
	srv, ts, p := restartServer(t)
	id, err := srv.startMain(p, "")
	if err != nil || harnessesOf(ts, p) != 1 {
		t.Fatalf("it gave %q, %v", id, err)
	}
	ts.Close(id)
	eventually(t, 10*time.Second, "it to go", func() bool { return harnessesOf(ts, p) == 0 })
	if err := srv.work.Archive(p); err != nil {
		t.Fatal(err)
	}
	if id, err := srv.startMain(p, ""); err == nil || !strings.Contains(err.Error(), "restore it first") {
		t.Errorf("archived, it gave %q, %v", id, err)
	}
}

// Its conversation being open in another tab, or in a shell of a float, is said:
// that tab isn't the harness. The tab history keeps it, so it comes back in it
// once that one is closed.
func TestStartMainWithItsConversationOpenElsewhere(t *testing.T) {
	for name, open := range map[string]func(ts *Tabs) string{
		"a session": func(ts *Tabs) string {
			tab, err := ts.New("command", t.TempDir(), "mine", []string{"sleep", "300"})
			if err != nil {
				t.Fatal(err)
			}
			return tab.Record.ID
		},
		"a float's shell": func(ts *Tabs) string { return floatShell(t, ts, "") },
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, p := restartServer(t)
			was := exitedHarness(t, srv, ts, p)
			other := open(ts)
			ts.update(other, func(r *store.TabRecord) bool {
				r.Kind, r.ClaudeSession = "claude", was.ClaudeSession
				return true
			})
			if id, err := srv.startMain(p, ""); err == nil || !strings.Contains(err.Error(), "is open in") || harnessesOf(ts, p) != 0 {
				t.Fatalf("gave %q, %v, with %d harnesses", id, err, harnessesOf(ts, p))
			}
			ts.Close(other)
			eventually(t, 5*time.Second, "the other to go", func() bool { return ts.Get(other) == nil })
			id, err := srv.startMain(p, "")
			if err != nil {
				t.Fatal(err)
			}
			if got := ts.Get(id).Record.ClaudeSession; got != was.ClaudeSession {
				t.Errorf("it came back in %s, want %s", got, was.ClaudeSession)
			}
		})
	}
}

// repoAgentServer is restartServer with pa the home of a repo, whose main
// agent has exited with a conversation to go back to.
func repoAgentServer(t *testing.T) (srv *Server, ts *Tabs, project, repo string, was store.TabRecord) {
	t.Helper()
	srv, ts, project = restartServer(t)
	must(t, roles.InstallBuiltins(paths.Roles()))
	repo = gitRepo(t, "app")
	p, _ := srv.work.Get(project)
	if _, err := srv.makeHome(p, repo); err != nil {
		t.Fatal(err)
	}
	return srv, ts, project, repo, exitedHarness(t, srv, ts, project)
}

// A repo's main agent that has exited comes back in its conversation from its
// row, which asks for the repo's home, as it does from the harness's key.
func TestAnExitedRepoAgentStartsAgainInItsConversation(t *testing.T) {
	for how, start := range map[string]func(srv *Server, project string) error{
		"its row": func(srv *Server, project string) error { _, err := srv.repoHomeFor(project); return err },
		"repo-home-create": func(srv *Server, project string) error {
			p, _ := srv.work.Get(project)
			_, err := srv.openHome(p, p.Home)
			return err
		},
		"its key": func(srv *Server, project string) error { _, err := srv.startMain(project, ""); return err },
	} {
		t.Run(how, func(t *testing.T) {
			srv, ts, p, _, was := repoAgentServer(t)
			if err := start(srv, p); err != nil {
				t.Fatal(err)
			}
			if n := harnessesOf(ts, p); n != 1 {
				t.Fatalf("%d main agents", n)
			}
			if r := ts.Get(srv.mainOf(p)).Record; r.ClaudeSession != was.ClaudeSession || r.Role != "repo" || !slices.Contains(r.Argv, "--resume") {
				t.Errorf("it came back as %+v", r)
			}
		})
	}
}

// A repo's main agent started for the first time by the harness's key is in the
// repo's folder in the repo's role, as from its row.
func TestStartMainInARepoHomeWithoutOne(t *testing.T) {
	srv, ts, p := restartServer(t)
	must(t, roles.InstallBuiltins(paths.Roles()))
	repo := gitRepo(t, "app")
	was, _ := srv.work.Get(p)
	if _, err := srv.makeHome(was, repo); err != nil {
		t.Fatal(err)
	}
	id, err := srv.startMain(p, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := ts.Get(id).Record; r.Cwd != repo || r.Role != "repo" {
		t.Errorf("it started as %q in %s, want repo in %s", r.Role, r.Cwd, repo)
	}
}

// A harness from before its project was a repo's home isn't the repo's main
// agent: closed, the repo's starts in its place, by either way of asking.
func TestAHomesOldHarnessGivesWayToTheRepoAgent(t *testing.T) {
	for how, start := range map[string]func(srv *Server, p work.Project) (string, error){
		"repo-home-create": func(srv *Server, p work.Project) (string, error) {
			got, err := srv.openHome(p, p.Home)
			return got.Tab, err
		},
		"its key": func(srv *Server, p work.Project) (string, error) { return srv.startMain(p.ID, "") },
	} {
		t.Run(how, func(t *testing.T) {
			srv, ts, project := restartServer(t)
			must(t, roles.InstallBuiltins(paths.Roles()))
			was := exitedHarness(t, srv, ts, project)
			repo := gitRepo(t, "app")
			p, _ := srv.work.Get(project)
			p, err := srv.makeHome(p, repo)
			must(t, err)
			id, err := start(srv, p)
			must(t, err)
			if r := ts.Get(id).Record; r.Role != "repo" || r.Cwd != repo || r.ClaudeSession == was.ClaudeSession {
				t.Errorf("it started as %q in %s, session %s (was %s)", r.Role, r.Cwd, r.ClaudeSession, was.ClaudeSession)
			}
		})
	}
}

// Enter on the stopped repo agent's row starts it in its conversation and goes
// there, both sides agreeing, with column 2 still on pa.
func TestAnExitedRepoAgentFromItsRow(t *testing.T) {
	j := joinPrograms(t)
	agent := j.inOneRepo()
	j.toAgent(agent)
	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["a2"]) })
	j.still(standing{tab: j.ids["a2"], project: "pa"})
	j.ts.Close(agent)
	j.listing("the agent closed", "pa", "app main agent", "stopped")
	j.do(func() tea.Cmd { j.m.Focus(app.BlockList); return nil })
	j.typed("ggjjjj\r") // past the harness, Notes, Forum and the REPO heading
	eventually(t, 15*time.Second, "the agent to start", func() bool { return j.srv.mainOf("pc") != "" })
	j.still(standing{tab: j.srv.mainOf("pc"), project: "pc"})
	j.listing("at the agent", "pa", "app main agent", "a2")
	j.notePrograms()
}

// One whose folder has gone, a worktree that was removed say, starts afresh in
// the repo. Resumed it would be in A's home folder.
func TestARepoAgentWhoseFolderHasGoneStartsInTheRepo(t *testing.T) {
	srv, ts, project := restartServer(t)
	must(t, roles.InstallBuiltins(paths.Roles()))
	repo, gone := gitRepo(t, "app"), filepath.Join(t.TempDir(), "worktree")
	must(t, os.Mkdir(gone, 0o700))
	p, _ := srv.work.Get(project)
	p, err := srv.makeHome(p, repo)
	must(t, err)
	id, err := srv.ensureMain(p, settings.StandingProject{Cwd: gone})
	must(t, err)
	transcripts(t, ts, ts.Get(id).Record.ClaudeSession)
	ts.Close(id)
	eventually(t, 10*time.Second, "it to go", func() bool { return harnessesOf(ts, project) == 0 })
	must(t, os.RemoveAll(gone))
	got, err := srv.openHome(p, repo)
	must(t, err)
	if r := ts.Get(got.Tab).Record; r.Cwd != repo || r.Role != "repo" {
		t.Errorf("it started as %q in %s, want repo in %s", r.Role, r.Cwd, repo)
	}
}

// What's over in a repo's memory is tidied away when its agent is resumed, as
// when one starts.
func TestAResumedRepoAgentsMemoryIsTidied(t *testing.T) {
	srv, _, p, _, _ := repoAgentServer(t)
	must(t, os.MkdirAll(paths.ProjectDir(p), 0o700))
	must(t, os.WriteFile(repoMemoryFile(p), []byte("# Memory\n\n## For good\n\n- keep\n\n## For now\n\n- old (until 2020-01-01)\n"), 0o600))
	if _, err := srv.startMain(p, ""); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(repoMemoryFile(p))
	must(t, err)
	if got := string(b); strings.Contains(got, "old") || !strings.Contains(got, "keep") {
		t.Errorf("its memory is\n%s", got)
	}
}

// One ended with /exit comes back in its conversation, from what Claude's own
// events leave in the tab history.
func TestStartMainAfterExit(t *testing.T) {
	srv, ts, p := restartServer(t)
	pr, _ := srv.work.Get(p)
	id, err := srv.ensureMain(pr, settings.StandingProject{})
	must(t, err)
	was := ts.Get(id).Record
	eventually(t, 5*time.Second, "its program", func() bool { return ts.Get(id).Term.ProgramPID() > 0 })
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: was.ClaudeSession, Cwd: was.Cwd})
	transcripts(t, ts, was.ClaudeSession)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionEnd", SessionID: was.ClaudeSession, Reason: "prompt_input_exit"})
	syscall.Kill(-pid, syscall.SIGKILL)
	eventually(t, 10*time.Second, "the harness to go", func() bool { return ts.Get(id) == nil })
	if c := ts.ClosedTabs(); len(c) != 1 || !strings.HasPrefix(c[0].Reason, "Claude ended (/exit)") {
		t.Fatalf("tab history %+v", c)
	}
	back, err := srv.startMain(p, "")
	must(t, err)
	if r := ts.Get(back).Record; r.Kind != "claude" || r.ClaudeSession != was.ClaudeSession || r.Role != was.Role || r.Key != "main" || !slices.Contains(r.Argv, "--resume") {
		t.Errorf("it came back as %+v", r)
	}
}
