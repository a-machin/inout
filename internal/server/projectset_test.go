package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fmt"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/work"
)

// A project's settings page changes a setting, and a second window hears.
func TestProjectSetReachesEveryWindow(t *testing.T) {
	srv, _, _, one := projectWindow(t)
	two := pipeClient(t, srv)
	two.hello()
	colour := func(m protocol.Message) any {
		for _, p := range m.ProjectSettings {
			if p.ID == "ab-700" {
				v, _ := settingOf(t, p.Settings, "colour")
				return v
			}
		}
		return nil
	}
	one.send(protocol.Message{Type: protocol.TypeProjectSet, ID: "s1", Project: "ab-700", Name: "colour", Text: "#88c0d0"})
	if m := one.next("the answer", isType(protocol.TypeProjectSet)); m.ID != "s1" {
		t.Fatalf("answered %+v", m)
	}
	two.next("the colour", func(m protocol.Message) bool { return colour(m) == "#88c0d0" })
	one.send(protocol.Message{Type: protocol.TypeProjectSet, ID: "s2", Project: "ab-700", Name: "colour", Clear: true})
	two.next("no colour", func(m protocol.Message) bool { return colour(m) == "" })
	for name, text := range map[string]string{"colour": "teal", "sleepAfterHours": "ages", "shell": "/bin/sh"} {
		one.send(protocol.Message{Type: protocol.TypeProjectSet, ID: "bad-" + name, Project: "ab-700", Name: name, Text: text})
		if m := one.next("the refusal", isType(protocol.TypeError)); m.ID != "bad-"+name || m.Text == "" {
			t.Errorf("%s was answered with %+v", name, m)
		}
	}
}

// The name and the repo are the project's record's, as a rename and
// project_set_repo leave them.
func TestProjectSetNameAndRepo(t *testing.T) {
	srv, _, _, c := projectWindow(t)
	two := pipeClient(t, srv)
	two.hello()
	repo := gitRepo(t, "kitchen")
	ask := func(id, name, text string, clear bool) protocol.Message {
		t.Helper()
		c.send(protocol.Message{Type: protocol.TypeProjectSet, ID: id, Project: "ab-700", Name: name, Text: text, Clear: clear})
		return c.next("the answer to "+id, func(m protocol.Message) bool { return m.ID == id })
	}
	if m := ask("n1", "name", " Kitchen timer ", false); m.Type != protocol.TypeProjectSet {
		t.Fatalf("the name was answered with %+v", m)
	}
	two.next("the new name in the other window", func(m protocol.Message) bool {
		return slices.ContainsFunc(m.Projects, func(p protocol.ProjectInfo) bool { return p.ID == "ab-700" && p.Name == "Kitchen timer" })
	})
	if m := ask("n2", "name", "ab-642", false); m.Type != protocol.TypeError || !strings.Contains(m.Text, "another project") {
		t.Errorf("a taken name was answered with %+v", m)
	}
	if m := ask("r1", "repo", repo, false); m.Type != protocol.TypeProjectSet {
		t.Fatalf("the repo was answered with %+v", m)
	}
	p, _ := srv.work.Get("ab-700")
	if p.Name != "Kitchen timer" || p.Repo != repo {
		t.Errorf("the record is %+v", p)
	}
	if m := ask("r2", "repo", "/nowhere/at/all", false); m.Type != protocol.TypeError {
		t.Errorf("a folder that isn't there was answered with %+v", m)
	}
	// Without waiting for the first: they're stored in the order asked.
	c.send(protocol.Message{Type: protocol.TypeProjectSet, ID: "r3a", Project: "ab-700", Name: "repo", Text: repo})
	ask("r3", "repo", "", true)
	if p, _ := srv.work.Get("ab-700"); p.Repo != "" {
		t.Errorf("its repo is still %q", p.Repo)
	}
}

// ownSettings writes project id's own settings file.
func ownSettings(t *testing.T, srv *Server, id, name, value string) {
	t.Helper()
	if err := srv.changeProjectSettings(id, name, &value, by{}); err != nil {
		t.Fatal(err)
	}
}

func TestAProjectsOwnNotify(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true, func(s *Server) { // before it reads any events
		ws, err := work.Open(paths.ProjectsFile())
		if err != nil {
			t.Fatal(err)
		}
		s.work = ws
	})
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, id, p.ID, "builder", "1B1", "")
	rec := ts.Get(id).Record
	ownSettings(t, srv, p.ID, "notify", "off")
	for _, news := range []claudeNews{newsDone, newsStopped} {
		if srv.claudeNews(id, news, rec); len(n.take()) != 0 {
			t.Errorf("with its own off, it's told of news %d", news)
		}
	}
	cfg := ts.cfg()
	cfg.Notify = false
	ts.setSettings(cfg)
	ownSettings(t, srv, p.ID, "notify", "on")
	for _, news := range []claudeNews{newsDone, newsStopped} {
		srv.claudeNews(id, news, rec)
		if got := n.take(); len(got) != 1 {
			t.Errorf("with its own on and the main one off, news %d gave %v", news, got)
		}
	}
}

func TestAProjectsOwnSleep(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	ownSettings(t, srv, ts.Get(id).Record.ProjectID, "sleepAfterHours", "0")
	if got := srv.sleepIdle(later2h()); len(got) != 0 {
		t.Fatalf("put to sleep %v, in a project where none sleep", got)
	}
	cfg := ts.cfg()
	cfg.SleepAfterHours = 0
	ts.setSettings(cfg)
	ownSettings(t, srv, ts.Get(id).Record.ProjectID, "sleepAfterHours", "1")
	if got := srv.sleepIdle(later2h()); !slices.Equal(got, []string{id}) {
		t.Fatalf("put to sleep %v, want %s", got, id)
	}
}

// A project's file that can't be read may have said never.
func TestAProjectWithAMistakeInItsSleepStaysAwake(t *testing.T) {
	for _, tt := range []struct {
		file   string
		sleeps bool
	}{{`{"sleepAfterHours": 0,`, false}, {`{"sleepAfterHours": "never"}`, false}, {`{"notify": "never"}`, true}} {
		srv, ts, id, _ := sleeper(t)
		file := paths.ProjectSettings(ts.Get(id).Record.ProjectID)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(tt.file), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := srv.sleepIdle(later2h()); (len(got) == 1) != tt.sleeps {
			t.Errorf("%s: put to sleep %v", tt.file, got)
		}
	}
}

func TestAProjectsOwnArchiveTime(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	inProject(ts, ids["w"], p.ID, "builder", "1B1", "")
	withState(ts, ids["w"], "s1", claude.Done)
	cfg := ts.cfg()
	cfg.ArchiveAfterHours = 0 // its own counts all the same
	ts.setSettings(cfg)
	for _, step := range []struct {
		own   string
		quiet time.Duration
		goes  bool
	}{{"0", 45 * time.Hour, false}, {"47", 46 * time.Hour, false}, {"12", 13 * time.Hour, true}} {
		ownSettings(t, srv, p.ID, "archiveAfterHours", step.own)
		quietFor(at, step.quiet)
		if got := srv.autoArchive(srv.now()); (len(got) == 1) != step.goes {
			t.Errorf("own %s, quiet for %s: archived %v", step.own, step.quiet, got)
		}
	}
}

// A project's file that can't be read may have said never.
func TestAProjectWithAMistakeInItsArchiveTimeStays(t *testing.T) {
	for _, tt := range []struct {
		file string
		goes bool
	}{{`{"archiveAfterHours": 0,`, false}, {`{"archiveAfterHours": "never"}`, false}, {`{"notify": "never"}`, true}} {
		srv, ts, ids, _, at, p := lifeServer(t, "w")
		inProject(ts, ids["w"], p.ID, "builder", "1B1", "")
		withState(ts, ids["w"], "s1", claude.Done)
		file := paths.ProjectSettings(p.ID)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(tt.file), 0o600); err != nil {
			t.Fatal(err)
		}
		quietFor(at, 25*time.Hour)
		if got := srv.autoArchive(srv.now()); (len(got) == 1) != tt.goes {
			t.Errorf("%s: archived %v", tt.file, got)
		}
	}
}

// keepsBreaking has project's file swap between good and bad, each whole, until
// the test ends.
func keepsBreaking(t *testing.T, project, good, bad string) {
	t.Helper()
	file := paths.ProjectSettings(project)
	must(t, os.MkdirAll(filepath.Dir(file), 0o700))
	put := func(text string) error {
		if err := os.WriteFile(file+".new", []byte(text), 0o600); err != nil {
			return err
		}
		return os.Rename(file+".new", file)
	}
	must(t, put(good))
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if err := put([]string{bad, good}[i%2]); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-stopped })
}

// A mistake that comes into a project's file while it's being looked at doesn't
// pass for having nothing set: its budget still stops it, and it's neither
// archived nor put to sleep on the main setting's say.
func TestAFileThatBreaksWhileItsReadLiftsNothing(t *testing.T) {
	const looks = 1500
	t.Run("budget", func(t *testing.T) {
		srv, _, project, _, _ := budgetServer(t, "50", "now")
		week(t, srv, 60, time.Now().Add(48*time.Hour))
		keepsBreaking(t, project, `{"weekBudget": 50}`, `{"weekBudget": "50%"}`)
		for i := range looks {
			if srv.checkBudgets(); !srv.budgetStopped(project) {
				t.Fatalf("look %d let its sessions carry on", i)
			}
		}
	})
	t.Run("archive", func(t *testing.T) {
		srv, ts, ids, _, at, p := lifeServer(t, "w")
		inProject(ts, ids["w"], p.ID, "builder", "1B1", "")
		withState(ts, ids["w"], "s1", claude.Done)
		quietFor(at, 25*time.Hour)
		keepsBreaking(t, p.ID, `{"archiveAfterHours": 0}`, `{"archiveAfterHours": "never"}`)
		for i := range looks {
			if got := srv.autoArchive(srv.now()); len(got) != 0 {
				t.Fatalf("look %d archived it", i)
			}
		}
	})
	t.Run("sleep", func(t *testing.T) {
		srv, ts, id, _ := sleeper(t)
		keepsBreaking(t, ts.Get(id).Record.ProjectID, `{"sleepAfterHours": 0}`, `{"sleepAfterHours": "never"}`)
		for i := range looks {
			if got := srv.sleepIdle(later2h()); len(got) != 0 {
				t.Fatalf("look %d put it to sleep", i)
			}
		}
	})
}

// What a project's page changes can be taken back, its name and repo too, once.
func TestProjectSetUndoes(t *testing.T) {
	srv, _, _, c := projectWindow(t)
	n := 0
	ask := func(m protocol.Message) protocol.Message {
		t.Helper()
		n++
		m.Type, m.ID, m.Project = protocol.TypeProjectSet, fmt.Sprint("u", n), "ab-700"
		c.send(m)
		return c.next("the answer", func(a protocol.Message) bool { return a.ID == m.ID })
	}
	last := func() settingslog.Change {
		t.Helper()
		all, err := settingslog.Changes(paths.SettingChanges(), 0)
		if err != nil || len(all) == 0 {
			t.Fatalf("the list has %v, %v", all, err)
		}
		return all[0]
	}
	was, _ := srv.work.Get("ab-700")
	ask(protocol.Message{Name: "colour", Text: "#88c0d0"})
	colour := last()
	if colour.By != "" || colour.Project != "ab-700" || string(colour.To) != `"#88c0d0"` {
		t.Errorf("the list has %+v", colour)
	}
	ask(protocol.Message{Name: "name", Text: "Kitchen timer"})
	name := last()
	if a := ask(protocol.Message{Undoes: name.ID, Text: name.At.Add(-time.Second).Format(time.RFC3339Nano)}); a.Type != protocol.TypeError || a.Text != settingslog.ErrStepped.Error() {
		t.Fatalf("one seen before its last step was answered with %+v", a)
	}
	if a := ask(protocol.Message{Undoes: name.ID, Text: name.At.Format(time.RFC3339Nano)}); a.Type != protocol.TypeProjectSet {
		t.Fatalf("undoing the name was answered with %+v", a)
	}
	if p, _ := srv.work.Get("ab-700"); p.Name != was.Name {
		t.Errorf("the name is %q", p.Name)
	}
	if a := ask(protocol.Message{Undoes: name.ID}); a.Type != protocol.TypeError {
		t.Errorf("a second time was answered with %+v", a)
	}
	if a := ask(protocol.Message{Undoes: colour.ID}); a.Type != protocol.TypeProjectSet {
		t.Fatalf("undoing the colour was answered with %+v", a)
	}
	if v, set := srv.projectSettings("ab-700").OwnText("colour"); set {
		t.Errorf("the colour is still %q", v)
	}
	if u := last(); u.Undoes != colour.ID {
		t.Errorf("the undo is in the list as %+v", u)
	}
	c.send(protocol.Message{Type: protocol.TypeRenameProject, Project: "ab-700", Name: "Egg timer"})
	c.next("that the list has it", isType(protocol.TypeSettingsNoted))
	renamed := last()
	if renamed.Name != "name" || string(renamed.To) != `"Egg timer"` {
		t.Errorf("a rename from the list on the left is %+v", renamed)
	}
	if _, err := settingslog.Record(paths.SettingChanges(), settingslog.Change{Project: "ab-700", By: "Helper", Move: settings.Move{Name: "name", To: json.RawMessage(`"Oven"`)}}); err != nil {
		t.Fatal(err)
	}
	if err := srv.work.Rename("ab-700", "Oven"); err != nil {
		t.Fatal(err)
	}
	if a := ask(protocol.Message{Undoes: renamed.ID}); a.Type != protocol.TypeError || !strings.Contains(a.Text, "by Helper") {
		t.Errorf("one changed since was answered with %+v", a)
	}
	if a := ask(protocol.Message{Undoes: "gone"}); a.Type != protocol.TypeError {
		t.Errorf("one that isn't there was answered with %+v", a)
	}
}
