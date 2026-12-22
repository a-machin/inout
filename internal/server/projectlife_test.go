package server

import (
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// lifeBase is the time lifeServer's clock starts at.
var lifeBase = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

// lifeServer is a server with a projects store, a clock at lifeBase plus
// the returned minutes, tab "harness" in the harness's role and a tab for
// each name, and project "SD-616" made. Its events aren't read: a test
// hands noteActivity what it wants noticed.
func lifeServer(t *testing.T, names ...string) (*Server, *Tabs, map[string]string, string, *atomic.Int64, work.Project) {
	t.Helper()
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	srv.work = ws
	var at atomic.Int64
	srv.setClock(func() time.Time { return lifeBase.Add(time.Duration(at.Load()) * time.Minute) })
	ids := map[string]string{}
	for _, name := range append([]string{"harness"}, names...) {
		ids[name] = mustNew(t, ts, "shell", dir, name)
	}
	inProject(ts, ids["harness"], "", roles.Harness, "", "")
	withSession(ts, ids["harness"], "sess-harness")
	p, err := ws.Create("SD-616", "", lifeBase.Add(-48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.ProjectDir(p.ID), 0o700); err != nil {
		t.Fatal(err)
	}
	return srv, ts, ids, dir, &at, p
}

// storedProject is project id as the store has it now.
func storedProject(t *testing.T, srv *Server, id string) work.Project {
	t.Helper()
	p, ok := srv.work.Get(id)
	if !ok {
		t.Fatalf("no project %s", id)
	}
	return p
}

// A session changing state counts as activity in its project.
func TestStateChangeTouchesProject(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	id := ids["w"]
	inProject(ts, id, p.ID, "builder", "1B1", "")
	withState(ts, id, "s1", claude.Working)
	srv.noteActivity(Event{Kind: EventChanged, Tab: id})
	at.Store(60)
	withState(ts, id, "s1", claude.Done)
	srv.noteActivity(Event{Kind: EventChanged, Tab: id})
	if got, want := storedProject(t, srv, p.ID).LastActive(), lifeBase.Add(time.Hour); !got.Equal(want) {
		t.Fatalf("last active %v, want %v", got, want)
	}
}

// A change event that changes nothing the project cares about (a title, a
// spinner) isn't activity.
func TestUnchangedStateDoesNotTouch(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	id := ids["w"]
	inProject(ts, id, p.ID, "builder", "1B1", "")
	withState(ts, id, "s1", claude.Done)
	srv.noteActivity(Event{Kind: EventChanged, Tab: id})
	before := storedProject(t, srv, p.ID).Active
	at.Store(60)
	srv.noteActivity(Event{Kind: EventChanged, Tab: id})
	if got := storedProject(t, srv, p.ID).Active; got != before {
		t.Fatalf("active moved from %d to %d with nothing changed", before, got)
	}
}

// A done session in an archived project that a post wakes, so it needs A,
// brings the project back, active now.
func TestWakeRestoresArchivedProject(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	id := ids["w"]
	inProject(ts, id, p.ID, "builder", "1B1", "")
	withState(ts, id, "s1", claude.Done)
	srv.noteActivity(Event{Kind: EventChanged, Tab: id})
	if err := srv.work.ArchiveAt(p.ID, srv.now()); err != nil {
		t.Fatal(err)
	}
	at.Store(25 * 60)
	withState(ts, id, "s1", claude.NeedsYou)
	srv.noteActivity(Event{Kind: EventChanged, Tab: id})
	got := storedProject(t, srv, p.ID)
	if got.Archived || !got.LastActive().Equal(lifeBase.Add(25*time.Hour)) {
		t.Fatalf("project %+v, want restored and active at %v", got, lifeBase.Add(25*time.Hour))
	}
}

// Tabs brought back when the server starts are what was seen before: a
// session that needed A when InOut stopped doesn't bring its archived
// project back, nor count as activity.
func TestRestartDoesNotRestore(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	id := ids["w"]
	inProject(ts, id, p.ID, "builder", "1B1", "")
	withState(ts, id, "s1", claude.NeedsYou)
	if err := srv.work.ArchiveAt(p.ID, srv.now()); err != nil {
		t.Fatal(err)
	}
	before := storedProject(t, srv, p.ID).Active
	at.Store(60)
	srv.seedSeen()
	srv.noteActivity(Event{Kind: EventAdded, Tab: id})
	got := storedProject(t, srv, p.ID)
	if !got.Archived || got.Active != before {
		t.Fatalf("project %+v after a restart, want archived with active %d", got, before)
	}
}

// project-restore, harness only, brings an archived project back.
func TestRestoreOpAndMessage(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	inProject(ts, ids["w"], p.ID, "builder", "main", "")
	if err := srv.work.ArchiveAt(p.ID, srv.now()); err != nil {
		t.Fatal(err)
	}
	at.Store(60)
	if _, fail := opCall(t, srv, "project-restore", ids["w"], map[string]any{"project": p.ID}); fail != "only the harness can restore a project" {
		t.Fatalf("a builder's project-restore failed with %q", fail)
	}
	if !storedProject(t, srv, p.ID).Archived {
		t.Fatal("a builder restored the project")
	}
	if _, fail := opCall(t, srv, "project-restore", ids["harness"], map[string]any{"project": "nope"}); fail != `no project "nope"` {
		t.Fatalf("restoring an unknown project failed with %q", fail)
	}
	got, fail := opCall(t, srv, "project-restore", ids["harness"], map[string]any{"project": p.ID})
	if fail != "" || got != "restored "+p.ID {
		t.Fatalf("project-restore gave %q, %q", got, fail)
	}
	if q := storedProject(t, srv, p.ID); q.Archived || !q.LastActive().Equal(lifeBase.Add(time.Hour)) {
		t.Fatalf("project %+v after project-restore", q)
	}
	// Restoring one that isn't archived does nothing.
	if got, fail := opCall(t, srv, "project-restore", ids["harness"], map[string]any{"project": p.ID}); fail != "" || got != "restored "+p.ID {
		t.Fatalf("project-restore again gave %q, %q", got, fail)
	}
}

// A window's restore-project brings an archived project back.
func TestRestoreProjectMessage(t *testing.T) {
	srv, _, _, c := projectWindow(t)
	if err := srv.work.Archive("sd-700"); err != nil {
		t.Fatal(err)
	}
	c.send(protocol.Message{Type: protocol.TypeRestoreProject, Project: "sd-700"})
	eventually(t, 5*time.Second, "sd-700 to come back", func() bool {
		p, _ := srv.work.Get("sd-700")
		return !p.Archived
	})
	c.send(protocol.Message{Type: protocol.TypeRestoreProject, ID: "r1", Project: "nope"})
	if e := c.next("the refusal", isType(protocol.TypeError)); e.ID != "r1" || e.Text != `no project "nope"` {
		t.Fatalf("error %+v", e)
	}
}

// A closed tab of an archived project comes back in it, and brings it
// back.
func TestReopenBringsArchivedProjectBack(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	id := ids["w"]
	inProject(ts, id, p.ID, "builder", "1B1", "")
	closeAndWait(t, ts, id)
	if err := srv.work.ArchiveAt(p.ID, srv.now()); err != nil {
		t.Fatal(err)
	}
	at.Store(60)
	var got struct {
		ID string `json:"id"`
	}
	opAnswer(t, srv, "reopen-tab", ids["harness"], map[string]any{"index": 0}, &got)
	if r := ts.Get(got.ID).Record; r.ProjectID != p.ID || r.Key != "1B1" {
		t.Fatalf("the tab came back with project %q, key %q", r.ProjectID, r.Key)
	}
	if q := storedProject(t, srv, p.ID); q.Archived || !q.LastActive().Equal(lifeBase.Add(time.Hour)) {
		t.Fatalf("project %+v after the reopen", q)
	}
}

// A forum post is activity in its project.
func TestForumPostTouchesProject(t *testing.T) {
	srv, _, _, _, at, p := lifeServer(t)
	at.Store(90)
	if _, err := srv.postToForum(p.ID, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "Hi"}); err != nil {
		t.Fatal(err)
	}
	if got, want := storedProject(t, srv, p.ID).LastActive(), lifeBase.Add(90*time.Minute); !got.Equal(want) {
		t.Fatalf("last active %v, want %v", got, want)
	}
}

// A standing project is known by its name, ignoring case and spaces at
// either end.
func TestIsStanding(t *testing.T) {
	srv, _, _, _, _, p := lifeServer(t)
	if srv.isStanding(p) {
		t.Fatal("SD-616 is standing with none set")
	}
	set := srv.tabs.cfg()
	set.StandingProjects = []settings.StandingProject{{Name: "General"}, {Name: " sd-616 "}}
	srv.tabs.setSettings(set)
	if !srv.isStanding(p) {
		t.Fatal("SD-616 isn't standing")
	}
}

// quietFor sets lifeServer's clock to d after its project's last activity.
func quietFor(at *atomic.Int64, d time.Duration) {
	at.Store(int64((d - 48*time.Hour) / time.Minute))
}

// A project whose sessions are all done, quiet for a day, archives itself.
// Its tab stays open, in the bar.
func TestAutoArchivesQuietDoneProject(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	id := ids["w"]
	inProject(ts, id, p.ID, "builder", "1B1", "")
	withState(ts, id, "s1", claude.Done)
	quietFor(at, 25*time.Hour)
	if got := srv.autoArchive(srv.now()); len(got) != 1 || got[0] != p.ID {
		t.Fatalf("archived %v, want [%s]", got, p.ID)
	}
	if !storedProject(t, srv, p.ID).Archived {
		t.Fatal("the project isn't archived")
	}
	tab := ts.Get(id)
	if tab == nil || !tab.Record.InBar() {
		t.Fatalf("the done session's tab was closed or hidden: %+v", tab)
	}
	// An archived project isn't archived again.
	if got := srv.autoArchive(srv.now()); len(got) != 0 {
		t.Fatalf("archived %v a second time", got)
	}
}

// A project quiet for less than a day stays.
func TestAutoArchiveWaitsForIdle(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	inProject(ts, ids["w"], p.ID, "builder", "1B1", "")
	withState(ts, ids["w"], "s1", claude.Done)
	quietFor(at, 23*time.Hour)
	if got := srv.autoArchive(srv.now()); len(got) != 0 || storedProject(t, srv, p.ID).Archived {
		t.Fatalf("archived %v after 23 hours", got)
	}
}

// A project with a session that isn't finished, a flagged one, a Claude
// still starting, a plain shell that printed lately, or a standing project
// isn't archived however quiet it has been.
func TestAutoArchiveSkips(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project)
	}{
		{"working", func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project) {
			withState(ts, id, "s1", claude.Working)
		}},
		{"needs you", func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project) {
			withState(ts, id, "s1", claude.NeedsYou)
		}},
		{"done but flagged", func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project) {
			ts.update(id, func(r *store.TabRecord) bool {
				r.Claude = &claude.Session{ID: "s1", State: claude.Done, Look: "Which way?"}
				return true
			})
		}},
		{"claude starting", func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project) {
			ts.update(id, func(r *store.TabRecord) bool { r.Kind, r.Claude = "claude", nil; return true })
		}},
		{"standing", func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project) {
			withState(ts, id, "s1", claude.Done)
			set := srv.tabs.cfg()
			set.StandingProjects = []settings.StandingProject{{Name: "sd-616"}}
			srv.tabs.setSettings(set)
		}},
		{"working in a float", func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project) {
			withState(ts, id, "s1", claude.Done)
			f := shellOf(t, ts, id)
			withState(ts, f, "s2", claude.Working)
		}},
		{"shell output", func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project) {
			outputAgo(t, srv, ts, id, p, time.Hour)
		}},
		{"output after claude ended", func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project) {
			ts.update(id, func(r *store.TabRecord) bool { r.Resume = "s1"; return true })
			outputAgo(t, srv, ts, id, p, time.Hour)
		}},
		{"command output", func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project) {
			ts.update(id, func(r *store.TabRecord) bool { r.Kind = "command"; return true })
			outputAgo(t, srv, ts, id, p, time.Hour)
		}},
		{"forum on screen", func(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project) {
			ts.update(id, func(r *store.TabRecord) bool { r.Kind = "forum"; return true })
			c := pipeClient(t, srv)
			c.hello()
			c.show(id, 80, 24, id)
			eventually(t, 10*time.Second, "the window to show the forum", func() bool { return srv.shownInWindow(id) })
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, ids, _, at, p := lifeServer(t, "w")
			inProject(ts, ids["w"], p.ID, "builder", "1B1", "")
			quietFor(at, 25*time.Hour)
			tc.set(t, srv, ts, ids["w"], p)
			if got := srv.autoArchive(srv.now()); len(got) != 0 || storedProject(t, srv, p.ID).Archived {
				t.Fatalf("archived %v", got)
			}
		})
	}
}

// outputAgo has tab id's last output be ago before the clock, and project
// p quiet for 25 hours. A tab's output is stamped with the real time, so the
// clock is set an hour past ago from that: whatever the tab itself prints
// is then earlier still.
func outputAgo(t *testing.T, srv *Server, ts *Tabs, id string, p work.Project, ago time.Duration) {
	t.Helper()
	now := time.Now().Add(ago + time.Hour)
	srv.setClock(func() time.Time { return now })
	if err := srv.work.Touch(p.ID, now.Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	ts.mu.Lock()
	e := ts.tabs[id]
	ts.mu.Unlock()
	ts.outputAt(e, now.Add(-ago))
}

// A shell, a shell left after its Claude ended and a command tab don't
// stop a project archiving once their output is a day old.
func TestAutoArchiveOldOutput(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(r *store.TabRecord)
	}{
		{"shell", func(r *store.TabRecord) {}},
		{"claude ended", func(r *store.TabRecord) { r.Resume = "s1" }},
		{"command", func(r *store.TabRecord) { r.Kind = "command" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, ids, _, _, p := lifeServer(t, "w")
			inProject(ts, ids["w"], p.ID, "builder", "1B1", "")
			ts.update(ids["w"], func(r *store.TabRecord) bool { tc.set(r); return true })
			outputAgo(t, srv, ts, ids["w"], p, 25*time.Hour)
			if got := srv.autoArchive(srv.now()); len(got) != 1 || got[0] != p.ID {
				t.Fatalf("archived %v, want [%s]", got, p.ID)
			}
		})
	}
}

// Activity between autoArchive reading a project and archiving it (a
// session waking, say) stops the archive.
func TestAutoArchiveLosesToActivity(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	inProject(ts, ids["w"], p.ID, "builder", "1B1", "")
	withState(ts, ids["w"], "s1", claude.Done)
	quietFor(at, 25*time.Hour)
	srv.beforeArchive = func(id string) {
		if err := srv.work.Touch(id, srv.now()); err != nil {
			t.Error(err)
		}
	}
	if got := srv.autoArchive(srv.now()); len(got) != 0 || storedProject(t, srv, p.ID).Archived {
		t.Fatalf("archived %v despite activity", got)
	}
}

// A done session's project isn't archived while a window shows the session.
func TestAutoArchiveSkipsProjectOnScreen(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	id := ids["w"]
	inProject(ts, id, p.ID, "builder", "1B1", "")
	withState(ts, id, "s1", claude.Done)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	eventually(t, 10*time.Second, "the window to show 1B1", func() bool { return srv.shownInWindow(id) })
	quietFor(at, 25*time.Hour)
	if got := srv.autoArchive(srv.now()); len(got) != 0 || storedProject(t, srv, p.ID).Archived {
		t.Fatalf("archived %v while on screen", got)
	}
}

// A project with no tabs, quiet for a day, archives itself.
func TestAutoArchiveEmptyProject(t *testing.T) {
	srv, _, _, _, at, p := lifeServer(t)
	quietFor(at, 25*time.Hour)
	if got := srv.autoArchive(srv.now()); len(got) != 1 || got[0] != p.ID {
		t.Fatalf("archived %v, want [%s]", got, p.ID)
	}
	if q := storedProject(t, srv, p.ID); !q.Archived || q.ArchivedAt != lifeBase.Add(-23*time.Hour).Unix() {
		t.Fatalf("project %+v, want archived at %v", q, lifeBase.Add(-23*time.Hour))
	}
}

// A tab opened into an archived project brings it back, active now.
func TestOpenedTabRestoresArchivedProject(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	if err := srv.work.ArchiveAt(p.ID, srv.now()); err != nil {
		t.Fatal(err)
	}
	at.Store(60)
	inProject(ts, ids["w"], p.ID, "", "", "")
	srv.noteActivity(Event{Kind: EventAdded, Tab: ids["w"]})
	if q := storedProject(t, srv, p.ID); q.Archived || !q.LastActive().Equal(lifeBase.Add(time.Hour)) {
		t.Fatalf("project %+v after a tab opened in it", q)
	}
}

// Closing the tabs of an archived project doesn't move its activity time.
func TestClosingTabsOfArchivedProjectLeavesActive(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	id := ids["w"]
	inProject(ts, id, p.ID, "builder", "1B1", "")
	withState(ts, id, "s1", claude.Done)
	srv.noteActivity(Event{Kind: EventAdded, Tab: id})
	if err := srv.work.ArchiveAt(p.ID, srv.now()); err != nil {
		t.Fatal(err)
	}
	before := storedProject(t, srv, p.ID).Active
	at.Store(60)
	closeAndWait(t, ts, id)
	srv.noteActivity(Event{Kind: EventRemoved, Tab: id})
	if q := storedProject(t, srv, p.ID); !q.Archived || q.Active != before {
		t.Fatalf("project %+v, want archived with active %d", q, before)
	}
}

// A tab being closed with its project doesn't bring the project back by
// starting work; a new tab opened in it still does.
func TestClosingTabLeavesProjectArchived(t *testing.T) {
	srv, ts, ids, dir, _, p := lifeServer(t, "m")
	m := ids["m"]
	inProject(ts, m, p.ID, "planner", "main", "")
	withState(ts, m, "s-m", claude.Done)
	srv.noteActivity(Event{Kind: EventAdded, Tab: m})
	if _, fail := opCall(t, srv, "project-close", m, nil); fail != "" {
		t.Fatal(fail)
	}
	withState(ts, m, "s-m", claude.Working)
	if ts.Get(m) == nil {
		t.Fatal("the main agent went before it could start work")
	}
	srv.noteActivity(Event{Kind: EventChanged, Tab: m})
	if !storedProject(t, srv, p.ID).Archived {
		t.Fatal("a tab being closed brought its project back")
	}
	eventually(t, 10*time.Second, "the main agent to close", func() bool { return ts.Get(m) == nil })
	srv.noteActivity(Event{Kind: EventRemoved, Tab: m})
	if srv.isClosing(m) {
		t.Fatal("a tab that has gone is still noted as closing")
	}
	n := mustNew(t, ts, "shell", dir, "n")
	inProject(ts, n, p.ID, "", "", "")
	srv.noteActivity(Event{Kind: EventAdded, Tab: n})
	if storedProject(t, srv, p.ID).Archived {
		t.Fatal("a new tab didn't bring the project back")
	}
}

// The projects InOut keeps never archive themselves, however long they are
// quiet and whether or not they have a tab open; one beside them does.
func TestStandingProjectsNeverArchiveThemselves(t *testing.T) {
	srv, ts, ids, _, at, other := lifeServer(t, "w")
	names := []string{"InOut", "General", "Weekly improvements"}
	set := srv.tabs.cfg()
	set.StandingProjects = nil
	var standing []string
	for _, name := range names {
		set.StandingProjects = append(set.StandingProjects, settings.StandingProject{Name: name})
		p, err := srv.work.Create(name, "", lifeBase.Add(-48*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		standing = append(standing, p.ID)
	}
	srv.tabs.setSettings(set)
	inProject(ts, ids["w"], standing[2], "standing", "main", "")
	withState(ts, ids["w"], "s1", claude.Done)
	for _, d := range []time.Duration{25 * time.Hour, 8 * 24 * time.Hour, 60 * 24 * time.Hour} {
		quietFor(at, d)
		srv.autoArchive(srv.now())
		for _, id := range standing {
			if storedProject(t, srv, id).Archived {
				t.Fatalf("%s archived itself after %v", id, d)
			}
		}
	}
	if !storedProject(t, srv, other.ID).Archived {
		t.Fatal("the ordinary project didn't archive itself")
	}
}

// A window in a project keeps it, with nothing open in it too.
func TestAutoArchiveSkipsProjectAWindowIsIn(t *testing.T) {
	srv, _, _, _, at, p := lifeServer(t)
	c := pipeClient(t, srv)
	c.hello()
	eventually(t, 10*time.Second, "the window", func() bool { return len(srv.windows()) == 1 })
	w := srv.windows()[0]
	w.mu.Lock()
	w.project = p.ID
	w.mu.Unlock()
	quietFor(at, 25*time.Hour)
	if got := srv.autoArchive(srv.now()); len(got) != 0 {
		t.Fatalf("archived %v with a window in it", got)
	}
}

// A project that archived itself keeps its tabs over a restart; closed by
// hand, they'd go (TestStartClosesAnArchivedProjectsTabs).
func TestRestartKeepsTabsOfProjectThatArchivedItself(t *testing.T) {
	setup(t)
	ws, err := loadProjects()
	if err != nil {
		t.Fatal(err)
	}
	p, err := ws.Create("SD-616", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	first := newTabs(t)
	its := floatShell(t, first, "")
	first.update(its, func(r *store.TabRecord) bool { r.FloatShell, r.ProjectID = false, p.ID; return true })
	pid := pidOf(first, its)
	first.DetachAll()
	if ok, err := ws.ArchiveIfQuiet(p.ID, 0, time.Now()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	_, next := startAgain(t)
	eventually(t, 10*time.Second, "the tab to come back", func() bool { return next.Get(its) != nil })
	time.Sleep(500 * time.Millisecond)
	if next.Get(its) == nil || !isRunning(pid) {
		t.Fatal("the restart closed the tab")
	}
}

// A session needing A brings its project back even when a newer one has
// taken its name; asking for it back by hand is refused.
func TestWakeRestoresProjectWhoseNameIsTaken(t *testing.T) {
	srv, ts, ids, _, _, p := lifeServer(t, "w")
	inProject(ts, ids["w"], p.ID, "builder", "1B1", "")
	withState(ts, ids["w"], "s1", claude.Done)
	srv.seedSeen()
	if ok, err := srv.work.ArchiveIfQuiet(p.ID, storedProject(t, srv, p.ID).Active, srv.now()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := srv.work.Create(p.Name, "", srv.now()); err != nil {
		t.Fatal(err)
	}
	if err := srv.restoreProject(p.ID); err == nil {
		t.Fatal("restoring it by hand wasn't refused")
	}
	withState(ts, ids["w"], "s1", claude.NeedsYou)
	srv.noteActivity(Event{Kind: EventChanged, Tab: ids["w"]})
	if q := storedProject(t, srv, p.ID); q.Archived || q.Name != p.Name+" (2)" {
		t.Fatalf("the project is %+v", q)
	}
}

// A Claude in a float over a project's tab counts as one of its sessions:
// it brings the project back.
func TestFloatClaudeRestoresArchivedProject(t *testing.T) {
	srv, ts, ids, _, _, p := lifeServer(t, "w")
	inProject(ts, ids["w"], p.ID, "builder", "1B1", "")
	f := shellOf(t, ts, ids["w"])
	srv.seedSeen()
	if ok, err := srv.work.ArchiveIfQuiet(p.ID, storedProject(t, srv, p.ID).Active, srv.now()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	withState(ts, f, "s2", claude.NeedsYou)
	srv.noteActivity(Event{Kind: EventChanged, Tab: f})
	if storedProject(t, srv, p.ID).Archived {
		t.Fatal("the project stayed archived")
	}
}

// A tab closed while it's still coming back may start before it goes, which
// doesn't bring its project back; nor does a change to one that's kept.
func TestTabStillComingBackLeavesProjectArchived(t *testing.T) {
	srv, ts, _, _, _, p := lifeServer(t)
	ts.mu.Lock()
	ts.pending["back"] = store.TabRecord{ID: "back", Kind: "shell", ProjectID: p.ID}
	ts.returning["back"] = true
	ts.mu.Unlock()
	srv.seedSeen()
	if err := srv.work.ArchiveAt(p.ID, srv.now()); err != nil {
		t.Fatal(err)
	}
	ts.Rename("back", "renamed")
	srv.noteActivity(Event{Kind: EventChanged, Tab: "back"})
	srv.noteActivity(Event{Kind: EventAdded, Tab: "back"})
	ts.Close("back")
	srv.noteActivity(Event{Kind: EventRemoved, Tab: "back"})
	srv.noteActivity(Event{Kind: EventAdded, Tab: "back"})
	if !storedProject(t, srv, p.ID).Archived {
		t.Fatal("it brought its project back")
	}
}
