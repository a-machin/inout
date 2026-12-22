package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/improve"
	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/paths"
)

// improveServer is a server with projects and a made-up home folder.
func improveServer(t *testing.T) (*Server, *Tabs, string, *[]string) {
	t.Helper()
	srv, ts, argv := standingServer(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("INOUT_INSTRUCTIONS_HOME", home)
	for _, dir := range []string{".claude/projects", ".claude/skills"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".claude/CLAUDE.md"), []byte("# Rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var said []string
	srv.notify = func(_, text string) { said = append(said, text) }
	return srv, ts, argv, &said
}

func improveRun(t *testing.T, srv *Server, force bool) (string, error) {
	t.Helper()
	raw, _ := json.Marshal(map[string]bool{"force": force})
	got, err := srv.calls["improve-run"]("", raw)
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
	if rec.Role != "improver" || rec.Key != r.Session.Key || rec.Title != "Weekly improvements "+id ||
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
	state(claude.NeedsYou)
	if l := srv.lookImprover(s.Tab); !l.Open || !l.Waiting || l.Working || l.Changed.IsZero() {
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
	state(claude.Done)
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
	real, err := realHome()
	if err != nil {
		t.Skip(err)
	}
	t.Setenv("HOME", real)
	t.Setenv("INOUT_INSTRUCTIONS_HOME", "")
	srv.startImprove()
	if _, err := improveRun(t, srv, true); err == nil || !strings.Contains(err.Error(), "INOUT_INSTRUCTIONS_HOME") {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(paths.Instructions()); !os.IsNotExist(err) {
		t.Fatalf("it made a repo of the real home: %v", err)
	}
}
