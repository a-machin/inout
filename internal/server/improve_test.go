package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/improve/repo"
	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// improveServer is a server with projects and a made-up home folder.
func improveServer(t *testing.T) (*Server, *Tabs, string, *[]string) {
	t.Helper()
	// Before the server, so they are put back after it has stopped: a loop
	// still running must never see the real home folder.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("INOUT_INSTRUCTIONS_HOME", home)
	srv, ts, argv := standingServer(t)
	for _, dir := range []string{".claude/projects", ".claude/skills"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".claude/CLAUDE.md"), []byte("# Rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var said []string
	srv.notify = func(_, text, _ string) { said = append(said, text) }
	return srv, ts, argv, &said
}

func improveRun(t *testing.T, srv *Server, force bool) (string, error) {
	t.Helper()
	raw, _ := json.Marshal(map[string]bool{"force": force})
	got, err := srv.callsBy[improveRunOp]("", 0, raw)
	id, _ := got.(string)
	return id, err
}

func TestImproveRunStartsASession(t *testing.T) {
	srv, ts, argv, said := improveServer(t)
	set := *ts.set.Load()
	set.Notify = true
	ts.setSettings(set)
	srv.registerImprove()
	id, err := improveRun(t, srv, true)
	if err != nil {
		t.Fatal(err)
	}
	r, err := improve.ReadRun(id)
	if err != nil || r.State != improve.Analysing {
		t.Fatalf("%+v %v", r, err)
	}
	p, ok := srv.work.FindByName(weekly.ProjectName)
	if !ok || p.Main != "" || p.Repo != "" || r.Session.Project != p.ID {
		t.Fatalf("project %+v, session %+v", p, r.Session)
	}
	tab := ts.Get(r.Session.Tab)
	if tab == nil {
		t.Fatal("no tab")
	}
	rec := tab.Record
	if rec.Role != "improver" || rec.Key != r.Session.Key || rec.Title != "Weekly suggestions "+id ||
		rec.Cwd != paths.Improvements() || rec.ProjectID != p.ID || rec.Parent != "" || rec.OpenedBy != nil {
		t.Fatalf("%+v", rec)
	}
	eventually(t, 5*time.Second, "the prompt in claude's argv", func() bool {
		b, _ := os.ReadFile(argv)
		return strings.Contains(string(b), "inout improve ready "+id)
	})
	if len(*said) != 1 || !strings.Contains((*said)[0], "reading your week") {
		t.Fatalf("%q", *said)
	}
	if h := srv.history.list(); len(h) == 0 || !strings.Contains(h[0].Text, "reading your week") {
		t.Fatalf("%+v", h)
	}
	if _, err := improveRun(t, srv, true); err == nil || !strings.Contains(err.Error(), "still going") {
		t.Fatal(err)
	}
}

func TestImproveProjectComesBack(t *testing.T) {
	srv, _, _, _ := improveServer(t)
	p, err := srv.work.Create(weekly.ProjectName, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.work.Archive(p.ID); err != nil {
		t.Fatal(err)
	}
	s, err := srv.openImprover(weekly.Opening{Key: "W52", Title: "x", Cwd: t.TempDir(), Prompt: "hello"})
	if err != nil || s.Project != p.ID {
		t.Fatalf("%+v %v", s, err)
	}
	if got, _ := srv.work.Get(p.ID); got.Archived || len(srv.work.List()) != 1 {
		t.Fatalf("%+v", srv.work.List())
	}
}

// The project InOut made before the weekly suggestions had that name is still
// theirs, and there's never a second one: it's given the name of now, unless
// the user renamed it, or their standingProjects has it by the old one, which
// the next start would then make again.
func TestTheWeeklyProjectOfBefore(t *testing.T) {
	const old = "Weekly improvements"
	for name, c := range map[string]struct {
		made     string // what it's called, "" for none yet
		known    bool   // the runs keep its id
		archived bool
		standing bool
		marked   bool   // it was in standingProjects, which can't be read now
		listed   bool   // standingProjects has the new name
		start    string // what a start leaves it called, "" for want
		taken    bool   // the user has another project by the new name
		want     string
	}{
		"none yet":                       {want: weekly.ProjectName},
		"the old name":                   {made: old, known: true, want: weekly.ProjectName},
		"the old name, its id lost":      {made: old, start: old, want: weekly.ProjectName},
		"renamed by the user":            {made: "My week", known: true, want: "My week"},
		"the old name, archived":         {made: old, known: true, archived: true, want: weekly.ProjectName},
		"archived, its id lost":          {made: old, archived: true, start: old, want: weekly.ProjectName},
		"it was in standingProjects":     {made: old, known: true, marked: true, want: old},
		"the new name is in them":        {made: old, known: true, listed: true, want: weekly.ProjectName},
		"in standingProjects":            {made: old, known: true, standing: true, want: old},
		"the new name is another's":      {made: old, known: true, taken: true, want: old},
		"the new name, from a run since": {made: weekly.ProjectName, known: true, want: weekly.ProjectName},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, _, _ := improveServer(t)
			n, id := 1, ""
			if c.made != "" {
				p, err := srv.work.Create(c.made, "", time.Now())
				if err != nil {
					t.Fatal(err)
				}
				id = p.ID
				if c.known {
					keepWeeklyProject(t, id)
				}
				if c.archived {
					if err := srv.work.Archive(id); err != nil {
						t.Fatal(err)
					}
				}
			}
			if c.taken {
				n++
				if _, err := srv.work.Create(weekly.ProjectName, "", time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			if c.standing || c.listed {
				name := old
				if c.listed {
					name = weekly.ProjectName
				}
				set := *ts.set.Load()
				set.StandingProjects = []settings.StandingProject{{Name: name}}
				ts.setSettings(set)
			}
			if c.marked {
				if err := srv.work.SetStanding([]string{old}); err != nil {
					t.Fatal(err)
				}
			}
			srv.renameWeeklyAtStart()
			if p, _ := srv.work.Get(id); id != "" && (p.Name != cmp.Or(c.start, c.want) || p.Archived != c.archived) {
				t.Fatalf("after a start it's %+v, want it called %q", p, c.want)
			}
			srv.ensureStanding(ts.set.Load().StandingProjects)
			s, err := srv.openImprover(weekly.Opening{Key: "W52", Title: "x", Cwd: t.TempDir(), Prompt: "hello"})
			if err != nil || id != "" && s.Project != id {
				t.Fatalf("the run is in %+v, want %q: %v", s, id, err)
			}
			if p, _ := srv.work.Get(s.Project); p.Name != c.want || p.Archived || len(srv.work.List()) != n {
				t.Fatalf("%+v, want one called %q", srv.work.List(), c.want)
			}
		})
	}
}

// keepWeeklyProject has the runs remember project id as theirs.
func keepWeeklyProject(t *testing.T, id string) {
	t.Helper()
	if err := os.MkdirAll(paths.Improvements(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.Improvements(), "last-run.json"), []byte(`{"project":"`+id+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := weekly.Project(); got != id {
		t.Fatalf("the runs' project is %q, want %q", got, id)
	}
}

func TestImproverLookAndClose(t *testing.T) {
	srv, ts, _, _ := improveServer(t)
	s, err := srv.openImprover(weekly.Opening{Key: "W52", Title: "x", Cwd: t.TempDir(), Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	state := func(st claude.State) {
		ts.mu.Lock()
		ts.tabs[s.Tab].tab.Record.Claude = &claude.Session{State: st}
		ts.mu.Unlock()
	}
	if l := srv.lookImprover(s.Tab); !l.Open || l.Begun {
		t.Fatalf("before its first event: %+v", l)
	}
	state(claude.NeedsYou)
	if l := srv.lookImprover(s.Tab); !l.Open || !l.Begun || !l.Waiting || l.Working || l.Changed.IsZero() {
		t.Fatalf("%+v", l)
	}
	state(claude.Working)
	if l := srv.lookImprover(s.Tab); !l.Working || l.Waiting {
		t.Fatalf("%+v", l)
	}
	srv.closeImprover(s.Tab)
	if ts.Get(s.Tab) == nil {
		t.Fatal("closed a session that was working")
	}
	state(claude.Paused)
	srv.closeImprover(s.Tab)
	if ts.Get(s.Tab) == nil {
		t.Fatal("closed a session that has only stopped")
	}
	// One that a low token use ended is asleep, and nothing else takes it away.
	ts.update(s.Tab, func(r *store.TabRecord) bool { r.Asleep = true; return true })
	srv.closeImprover(s.Tab)
	eventually(t, 5*time.Second, "the idle session to close", func() bool { return ts.Get(s.Tab) == nil })
	if l := srv.lookImprover(s.Tab); l.Open {
		t.Fatalf("%+v", l)
	}
	// A tab that isn't an improver is never closed.
	tab, err := ts.Open("", Opening{Kind: "claude", Key: "main", Project: "p", Root: true})
	if err != nil {
		t.Fatal(err)
	}
	ts.mu.Lock()
	ts.tabs[tab.Record.ID].tab.Record.Claude = &claude.Session{State: claude.Done}
	ts.mu.Unlock()
	srv.closeImprover(tab.Record.ID)
	if ts.Get(tab.Record.ID) == nil {
		t.Fatal("closed somebody else's tab")
	}
}

func TestAReopenedImproverIsFound(t *testing.T) {
	srv, ts, _, _ := improveServer(t)
	s, err := srv.openImprover(weekly.Opening{Key: "W52", Title: "x", Cwd: t.TempDir(), Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	ts.Close(s.Tab)
	eventually(t, 5*time.Second, "the session to close", func() bool { return ts.Get(s.Tab) == nil })
	got, err := ts.Reopen(s.Tab, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	now := got.Tab.Record.ID
	if l := srv.lookImprover(s.Tab); !l.Open || l.ID != now || now == s.Tab {
		t.Fatalf("%+v, reopened as %s", l, now)
	}
	ts.mu.Lock()
	ts.tabs[now].tab.Record.Claude = &claude.Session{State: claude.Done}
	ts.mu.Unlock()
	srv.closeImprover(s.Tab)
	eventually(t, 5*time.Second, "the reopened session to close", func() bool { return ts.Get(now) == nil })
}

// A start brings tabs back over minutes, and one may be out of reach until the
// next: neither is closed.
func TestAnImproverStillComingBackIsOpen(t *testing.T) {
	srv, ts, _, _ := improveServer(t)
	ts.mu.Lock()
	ts.pending["back"] = store.TabRecord{ID: "back", Kind: "claude", Claude: &claude.Session{State: claude.NeedsYou, LastPrompt: "hello"}}
	ts.heldAside["aside"] = store.TabRecord{ID: "aside", Kind: "claude"}
	ts.pending["going"] = store.TabRecord{ID: "going", Kind: "claude", Closing: true}
	ts.mu.Unlock()
	t.Cleanup(func() {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		clear(ts.pending)
		clear(ts.heldAside)
	})
	if l := srv.lookImprover("back"); !l.Open || !l.Begun || l.Waiting {
		t.Errorf("being brought back: %+v", l)
	}
	if l := srv.lookImprover("aside"); !l.Open {
		t.Errorf("out of reach: %+v", l)
	}
	if l := srv.lookImprover("going"); l.Open {
		t.Errorf("closed as it was brought back: %+v", l)
	}
}

func TestImproveCommitsHandEdits(t *testing.T) {
	srv, _, _, _ := improveServer(t)
	old := commitEvery
	commitEvery = 50 * time.Millisecond
	t.Cleanup(func() { commitEvery = old })
	srv.startImprove()
	log := func() string {
		out, _ := exec.Command("git", "--git-dir", paths.Instructions(), "log", "--format=%s", "main").Output()
		return string(out)
	}
	eventually(t, 20*time.Second, "the first commit", func() bool { return strings.Contains(log(), "Initial snapshot") })
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".claude/CLAUDE.md"), []byte("# Rules\nnew\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	eventually(t, 20*time.Second, "the hand edit's commit", func() bool { return strings.Contains(log(), "Hand edit: .claude/CLAUDE.md") })
}

func TestAThrowawayLeavesTheRealHomeAlone(t *testing.T) {
	srv, _, _, _ := improveServer(t)
	other, old := t.TempDir(), realHome
	real := os.Getenv("HOME") // the test's stand-in for it
	realHome = func() (string, error) { return real, nil }
	t.Cleanup(func() { realHome = old })
	for name, env := range map[string][2]string{
		"both real":         {real, ""},
		"transcripts' real": {real, other}, // the digest reads HOME
		"files' real":       {other, real},
	} {
		t.Setenv("HOME", env[0])
		t.Setenv("INOUT_INSTRUCTIONS_HOME", env[1])
		if othersFiles() == nil {
			t.Errorf("%s: it would read the real home", name)
		}
	}
	srv.startImprove()
	if _, err := improveRun(t, srv, true); err == nil || !strings.Contains(err.Error(), "INOUT_STATE_DIR") {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(paths.Instructions()); !os.IsNotExist(err) {
		t.Fatalf("it made a repo of the real home: %v", err)
	}
	t.Setenv("HOME", other)
	t.Setenv("INOUT_INSTRUCTIONS_HOME", "")
	if err := othersFiles(); err != nil {
		t.Errorf("a made-up home: %v", err)
	}
}

func TestCommitTroubleIsSaidOnceItLasts(t *testing.T) {
	a, b := errors.New("a"), errors.New("b")
	day := make([]error, 24*60/5+3) // every five minutes, for a day
	for i := range day {
		day[i] = a
	}
	said := make([]bool, len(day))
	said[2], said[len(day)-1] = true, true
	for name, c := range map[string]struct {
		looks []error
		say   []bool
	}{
		"passing":            {[]error{a, a, nil, a, a, nil}, []bool{false, false, false, false, false, false}},
		"lasting":            {[]error{a, a, a, a}, []bool{false, false, true, false}},
		"lasting a day":      {day, said},
		"a new error":        {[]error{a, a, a, b, b, b, b}, []bool{false, false, true, false, false, true, false}},
		"one between":        {[]error{a, a, a, b, a, a, a}, []bool{false, false, true, false, false, false, false}},
		"never the same":     {[]error{a, b, errors.New("c"), errors.New("d")}, []bool{false, false, true, false}},
		"back the same hour": {[]error{a, a, a, nil, a, a, a}, []bool{false, false, true, false, false, false, false}},
	} {
		var trouble commitTrouble
		for i, err := range c.looks {
			if got := trouble.look(err, lifeBase.Add(time.Duration(i)*commitEvery)); got != c.say[i] {
				t.Errorf("%s: look %d said %v", name, i+1, got)
			}
		}
	}
}

func TestATypoInTheTrackListIsSaid(t *testing.T) {
	srv, _, _, _ := improveServer(t)
	old := commitEvery
	commitEvery = 50 * time.Millisecond
	t.Cleanup(func() { commitEvery = old })
	if err := os.MkdirAll(paths.Improvements(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Open().Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.Instructions(), "track"), []byte(".claude/[\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.startImprove()
	said := func() (n int) {
		for _, h := range srv.history.list() {
			if strings.Contains(h.Text, "history of your instruction files") && strings.Contains(h.Text, "track: line 1") {
				n++
			}
		}
		return n
	}
	eventually(t, 20*time.Second, "the notification", func() bool { return said() > 0 })
	time.Sleep(500 * time.Millisecond)
	if n := said(); n != 1 {
		t.Fatalf("said %d times", n)
	}
}

// A run's session is whoever's asked for it, and the user's when it's the week's.
func TestWhoseAWeeklyRunIs(t *testing.T) {
	srv, ts, _, _ := improveServer(t)
	srv.registerImprove()
	one, _ := sessionTab(t, ts, t.TempDir(), "1B1", claude.Working)
	sleeps := Opening{Kind: "command", Argv: []string{"sleep", "60"}}
	users, err := ts.New("command", t.TempDir(), "", sleeps.Argv)
	must(t, err)
	usersNext, err := ts.Open(users.Record.ID, sleeps)
	must(t, err)
	its, err := ts.Open(one, sleeps)
	must(t, err)
	if srv.usersShell(usersNext.Record.ID, 0) {
		t.Error("a shell opened from another may do what only the user can")
	}
	raw := json.RawMessage(`{"force": true}`)
	for _, c := range []struct {
		what    string
		start   func() (any, error)
		how, by string
	}{
		{"an agent", func() (any, error) { return srv.callsBy[improveRunOp](one, 0, raw) }, store.PlacedStarted, one},
		{"an agent's shell", func() (any, error) { return srv.callsBy[improveRunOp](its.Record.ID, 0, raw) }, store.PlacedStarted, one},
		{"a shell the user opened from another", func() (any, error) { return srv.callsBy[improveRunOp](usersNext.Record.ID, 0, raw) }, store.PlacedUser, ""},
		{"somebody InOut can't place", func() (any, error) { return srv.callsBy[improveRunOp]("", 0, raw) }, store.PlacedUnknown, ""},
		{"the user", func() (any, error) { return srv.calls[improveRunOwn](one, raw) }, store.PlacedUser, ""},
	} {
		id, err := c.start()
		must(t, err)
		run, err := improve.ReadRun(id.(string))
		must(t, err)
		tab := ts.Get(run.Session.Tab)
		if tab == nil || tab.Record.Placed == nil || tab.Record.Placed.How != c.how || tab.Record.Placed.By != c.by {
			t.Fatalf("one %s asked for: %+v", c.what, tab)
		}
		ts.Close(run.Session.Tab)
		must(t, improve.UpdateRun(context.Background(), run.ID, func(r *improve.Run) error { r.State = improve.Failed; return nil }))
	}
	s, err := srv.openImprover(weekly.Opening{Key: "W52", Title: "x", Cwd: t.TempDir(), Prompt: "hello"})
	must(t, err)
	if p := ts.Get(s.Tab).Record.Placed; !p.ByUser() {
		t.Errorf("the week's own is placed %+v", p)
	}
}

// One that says it's from a tab that isn't open is refused, as it would go by the step
// of whichever it named.
func TestAWeeklyRunFromATabThatIsNotOpen(t *testing.T) {
	srv, ts, _, _ := improveServer(t)
	srv.registerImprove()
	one, _ := sessionTab(t, ts, t.TempDir(), "1B1", claude.Working)
	ts.Close(one)
	eventually(t, busy, "it to close", func() bool { return ts.Get(one) == nil })
	before := len(ts.List())
	id, err := srv.callsBy[improveRunOp](one, 0, json.RawMessage(`{"force": true}`))
	if err == nil || !strings.Contains(err.Error(), "no tab has the id "+one) {
		t.Errorf("it was answered %v, %v", id, err)
	}
	if n := len(ts.List()); n != before {
		t.Errorf("%d tabs are open, and %d were", n, before)
	}
}
