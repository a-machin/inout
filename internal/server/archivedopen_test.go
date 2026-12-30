package server

import (
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
)

// A project archived as one of its own tabs starts stays archived, and that
// tab is closed again, though the server hears of the tab opening before it's
// asked whether the project is archived.
func TestAProjectArchivedAsItsOwnTabOpensStaysArchived(t *testing.T) {
	sp := plugin.Space{ID: "tasks", Title: "Tasks", Kind: "tab", Scope: plugin.ScopeProject, Command: []string{"sleep", "60"}}
	for name, open := range map[string]func(*Server, *Tabs) error{
		"notes": func(srv *Server, _ *Tabs) error { _, err := srv.ensureNotesTab("alpha"); return err },
		"forum": func(srv *Server, _ *Tabs) error { _, err := srv.ensureForumTab("alpha"); return err },
		"board": func(srv *Server, _ *Tabs) error { _, err := srv.ensureBoardTab("alpha"); return err },
		"shell": func(_ *Server, ts *Tabs) error { _, err := ts.NewFloatShell("alpha", os.TempDir()); return err },
		"plugin's tab": func(_ *Server, ts *Tabs) error {
			_, err := ts.OpenSpaceTab("alpha", "fake", os.TempDir(), sp, os.Environ())
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, _ := notesProjects(t)
			launchedHook(func(string) {
				if err := srv.work.Archive("alpha"); err != nil {
					t.Error(err)
				}
			})
			t.Cleanup(func() { addLaunched.Store(nil) })
			ts.onArchived(func(project string) bool {
				if len(tabsIn(ts, project)) > 0 {
					heardAll(t, srv)
				}
				return srv.projectArchived(project)
			})
			if err := open(srv, ts); err == nil {
				t.Error("it opened")
			}
			heardAll(t, srv)
			if p, _ := srv.work.Get("alpha"); !p.Archived {
				t.Fatal("the project came back")
			}
			eventually(t, 10*time.Second, "the late tab to close", func() bool { return len(tabsIn(ts, "alpha")) == 0 })
		})
	}
}

// tabsIn is the ids of project's tabs.
func tabsIn(ts *Tabs, project string) []string {
	var ids []string
	for _, tab := range ts.List() {
		if tab.Record.ProjectID == project {
			ids = append(ids, tab.Record.ID)
		}
	}
	return ids
}

// heardAll waits until srv has done all it does for what has happened to its
// tabs so far. Events are taken in order, so that's once it has forgotten a tab
// said to have gone just now.
func heardAll(t *testing.T, srv *Server) {
	t.Helper()
	gone := newID()
	srv.seenMu.Lock()
	if srv.lastSeen == nil {
		srv.lastSeen = map[string]tabSeen{}
	}
	srv.lastSeen[gone] = tabSeen{}
	srv.seenMu.Unlock()
	srv.tabs.events.push(Event{EventRemoved, gone})
	eventually(t, 10*time.Second, "the server to hear of its tabs", func() bool {
		srv.seenMu.Lock()
		defer srv.seenMu.Unlock()
		_, seen := srv.lastSeen[gone]
		return !seen
	})
}

// One that opens after its project's tabs were listed to be closed, and before
// the project is archived, closes too.
func TestAProjectArchivedAsItsOwnTabOpensClosesALateOne(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	heardAll(t, srv)
	var asked atomic.Bool
	srv.setClock(func() time.Time { // asked for between the two
		if asked.CompareAndSwap(false, true) {
			if _, err := srv.ensureForumTab("alpha"); err != nil {
				t.Error(err)
			}
		}
		return time.Now()
	})
	if _, err := srv.archiveAndClose("alpha", "", "", whyArchived, nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the late forum to close", func() bool { return len(tabsIn(ts, "alpha")) == 0 })
	heardAll(t, srv)
	if p, _ := srv.work.Get("alpha"); !p.Archived {
		t.Error("the project came back")
	}
}
