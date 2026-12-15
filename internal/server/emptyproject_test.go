package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// These tests are about a window in a project with no tabs.

// emptyProject is a window on b1 that has just picked sd-800, which has no
// tabs, and repo, the folder of its own it's given when withFolder.
func emptyProject(t *testing.T, withFolder bool) (srv *Server, ts *Tabs, ids map[string]string, c *testClient, repo string) {
	t.Helper()
	srv, ts, ids, c = projectWindow(t)
	if _, err := srv.work.Create("SD-800", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if withFolder {
		repo = t.TempDir()
		if err := srv.work.SetRepo("sd-800", repo); err != nil {
			t.Fatal(err)
		}
	}
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.inProjectNow("sd-700")
	c.send(protocol.Message{Type: protocol.TypeProject, Project: "sd-800"})
	c.inProjectNow("sd-800")
	return srv, ts, ids, c, repo
}

func realDir(dir string) string { d, _ := filepath.EvalSymlinks(dir); return d }

// A new tab opens in the empty project A is in, at its top, in its folder,
// or the home folder when it has none: never beside the tab A left, or in
// that tab's folder.
func TestNewTabInAnEmptyProject(t *testing.T) {
	for _, withFolder := range []bool{true, false} {
		for _, when := range []string{"just picked", "after a float", "nothing shown"} {
			name := when + ", no folder"
			if withFolder {
				name = when
			}
			t.Run(name, func(t *testing.T) {
				srv, ts, ids, c, want := emptyProject(t, withFolder)
				if !withFolder {
					want, _ = os.UserHomeDir()
					if err := os.MkdirAll(want, 0o755); err != nil { // the test's own
						t.Fatal(err)
					}
				}
				switch when {
				case "after a float":
					shell := shellOf(t, ts, ids["harness"])
					c.over(srv, shell, "")
					c.show("", 80, 24)
					eventually(t, 5*time.Second, "the float to go", func() bool { return c.srvFocus(srv) == "" })
				case "nothing shown":
					c.show("", 80, 24)
				}
				added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "shell"})
				r := ts.Get(added).Record
				if r.ProjectID != "sd-800" || r.Parent != "" {
					t.Errorf("the new tab is in %q under %q, want the top of sd-800", r.ProjectID, r.Parent)
				}
				if realDir(r.Cwd) != realDir(want) {
					t.Errorf("the new tab is in folder %s, want %s", r.Cwd, want)
				}
				if got := window(srv).projectNow(); got != "sd-800" {
					t.Errorf("the window went to %q", got)
				}
			})
		}
	}
}

// With a tab open in its project, or at the top level, a new tab opens
// beside or under the one A is on, as it did.
func TestNewTabWithAProjectsTabOpen(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	for tab, want := range map[string][2]string{"b1": {"sd-700", ids["b1"]}, "top": {"", ""}} {
		c.show(ids[tab], 80, 24, ids[tab])
		c.took()
		added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "shell"})
		if r := ts.Get(added).Record; r.ProjectID != want[0] || r.Parent != want[1] {
			t.Errorf("from %s the new tab is in %q under %q, want %q", tab, r.ProjectID, r.Parent, want)
		}
	}
}
