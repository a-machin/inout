package server

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/testprocs"
)

// These tests are about the real window while its server really restarts:
// the old one lets go of its tabs, and a new one reads what it saved and
// brings them back one at a time, answering the window meanwhile.

// replace has a new server take over from the one running, as inout restart
// does. change may alter what the old one saved. The new one brings no tab
// back until the func it gives is called.
func (j *joined) replace(change func([]store.TabRecord) []store.TabRecord) (bringBack func()) {
	j.t.Helper()
	j.swap.Lock()
	defer j.swap.Unlock()
	old := j.ts
	j.srv.takeLastKeys()
	old.DetachAll()
	j.srv.close()
	ws, records, err := loadState(time.Now())
	if err != nil {
		j.t.Fatal(err)
	}
	if change != nil {
		records = change(records)
	}
	ts := NewTabs(old.cfg())
	ts.claudeHome = old.claudeHome
	j.t.Cleanup(ts.CloseAll)
	records = prepareStart(ts, records)
	srv := newServer(ts, "")
	srv.work = ws
	go srv.readEvents()
	j.srv, j.ts = srv, ts
	ts.startMu.Lock()
	go ts.restore(records)
	held := true
	bringBack = func() {
		if held {
			held = false
			ts.startMu.Unlock()
		}
	}
	j.t.Cleanup(bringBack)
	return bringBack
}

// typedIn is the tabs whose screen has text on it: what's typed in sleep is
// echoed there.
func (j *joined) typedIn(text string) []string {
	var in []string
	for _, tab := range j.ts.List() {
		if strings.Contains(strings.Join(tab.Term.View().Lines, "\n"), text) {
			in = append(in, tab.Record.Name)
		}
	}
	return in
}

// many opens tabs enough in pa and at the top level that a restart takes a
// while over them, and has A on the last, in pb.
func (j *joined) many() (last string) {
	j.t.Helper()
	for i := range 8 {
		tab, err := j.ts.New("command", j.t.TempDir(), fmt.Sprintf("t%d", i), []string{"sleep", "3000"})
		if err != nil {
			j.t.Fatal(err)
		}
		if i%2 == 0 {
			inProject(j.ts, tab.Record.ID, "pa", "", "", "")
		}
	}
	last = j.extra("pb")
	j.ts.Rename(last, "last")
	// Picked the moment it moved into pb, it can lose to pb's other tab, as
	// the window goes into the project: picked again until it holds.
	on := standing{tab: last, project: "pb"}
	eventually(j.t, 20*time.Second, "the window to be on the last tab", func() bool {
		if w, s := j.settle(40 * time.Millisecond); w == on && s == on {
			return true
		}
		j.do(func() tea.Cmd { return j.m.SelectTab(last) })
		return false
	})
	j.still(on)
	return last
}

// connectedTo waits for the window to have said to the new server where it is.
func (j *joined) connectedTo(was *joinedConn) {
	j.t.Helper()
	eventually(j.t, 20*time.Second, "the window to connect again", func() bool { return j.conn.Load() != was })
	j.settle(100 * time.Millisecond)
}

// A restart leaves A on the session they were on, in its project, whatever
// had come back when the window connected. What they type meanwhile never
// reaches another.
func TestRestartBringsABackToTheirSession(t *testing.T) {
	for _, when := range []string{"before any is back", "as they come back"} {
		for _, over := range []string{"nothing", "the harness", "a shell in a float"} {
			t.Run(when+", under "+over, func(t *testing.T) {
				j := join(t, false)
				on := standing{tab: j.many(), project: "pb"}
				switch over {
				case "the harness":
					j.ctrl(tea.KeySpace)
					on.float = j.opened()
				case "a shell in a float":
					j.shells()
					on.float = j.opened()
				}
				for range 3 {
					was := j.conn.Load()
					bringBack := j.replace(nil)
					if when == "as they come back" {
						bringBack()
					}
					for range 40 {
						j.typed("q")
						time.Sleep(5 * time.Millisecond)
					}
					j.connectedTo(was)
					j.typed("qqq")
					if when != "as they come back" {
						if w := j.window(); w != on {
							t.Errorf("with none back yet the window is at %+v, want %+v", w, on)
						}
					}
					bringBack()
					j.back()
					if w, s := j.agree(); w != s || w != on {
						t.Errorf("the window is at %+v, the server at %+v, want %+v", w, s, on)
					}
					j.typed("qqq")
					j.settle(100 * time.Millisecond)
					if in := slices.DeleteFunc(j.typedIn("qq"), func(n string) bool { return n == "last" || on.float != "" && n == j.ts.Get(on.float).Record.Name }); len(in) > 0 {
						t.Fatalf("what A typed reached %v", in)
					}
				}
				if on.float != "" {
					j.do(func() tea.Cmd { return j.m.CloseFloat() })
					on.float = ""
					if w, s := j.agree(); w != s || w != on {
						t.Errorf("with the float closed the window is at %+v, the server at %+v, want %+v", w, s, on)
					}
				}
				j.notePrograms()
			})
		}
	}
}

// back waits for every saved tab to have been dealt with.
func (j *joined) back() {
	j.t.Helper()
	eventually(j.t, 20*time.Second, "the tabs to be back", func() bool {
		j.ts.mu.Lock()
		defer j.ts.mu.Unlock()
		return len(j.ts.returning) == 0
	})
}

// A session that ended while the server was away has gone: A is on the one
// next to it in its project, as when it ends with the server there.
func TestRestartWithTheSessionGone(t *testing.T) {
	for name, gone := range map[string]func(id string) func([]store.TabRecord) []store.TabRecord{
		"its program ended": func(id string) func([]store.TabRecord) []store.TabRecord {
			return func(recs []store.TabRecord) []store.TabRecord {
				if err := os.WriteFile(paths.HolderExit(id), nil, 0o600); err != nil {
					t.Error(err)
				}
				testprocs.KillContaining("hold --id " + id + " ")
				return recs
			}
		},
		"it isn't saved": func(id string) func([]store.TabRecord) []store.TabRecord {
			return func(recs []store.TabRecord) []store.TabRecord {
				return slices.DeleteFunc(recs, func(r store.TabRecord) bool { return r.ID == id })
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			j := join(t, false)
			last := j.many()
			j.notePrograms()
			was := j.conn.Load()
			bringBack := j.replace(gone(last))
			j.connectedTo(was)
			bringBack()
			j.back()
			want := standing{tab: j.ids["b1"], project: "pb"}
			if w, s := j.agree(); w != s || w != want {
				t.Errorf("the window is at %+v, the server at %+v, want %+v", w, s, want)
			}
		})
	}
}

// With an empty project picked A stays there, and a project picked before
// its tabs are back has them once they are.
func TestRestartInAnEmptyProject(t *testing.T) {
	for _, pick := range []bool{false, true} {
		t.Run(fmt.Sprintf("another picked %v", pick), func(t *testing.T) {
			j := join(t, false)
			j.many()
			j.put(true)
			was := j.conn.Load()
			bringBack := j.replace(nil)
			j.connectedTo(was)
			want := standing{project: "pc"}
			if pick {
				j.do(func() tea.Cmd { return j.m.SelectProject("pa") })
				j.settle(100 * time.Millisecond)
				want = standing{tab: j.ids["a2"], project: "pa"}
			}
			bringBack()
			j.back()
			if w, s := j.agree(); w != s || w != want {
				t.Errorf("the window is at %+v, the server at %+v, want %+v", w, s, want)
			}
			j.notePrograms()
		})
	}
}

// A file offered to a session A is on is offered again once it's back, as
// the window that had it starts afresh.
func TestRestartOffersAgain(t *testing.T) {
	j := join(t, false)
	last := j.many()
	file := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := j.srv.offer(last, file, 0); err != nil {
		t.Fatal(err)
	}
	j.settle(100 * time.Millisecond)
	was := j.conn.Load()
	var offered atomic.Int32
	bringBack := j.replace(nil)
	j.connectedTo(was)
	heard := func(m protocol.Message) {
		if m.Type == protocol.TypeOffer && m.Tab == last {
			offered.Add(1)
		}
	}
	j.heard.Store(&heard)
	bringBack()
	j.back()
	eventually(t, 5*time.Second, "the offer", func() bool { return offered.Load() > 0 })
	j.notePrograms()
}

// A project's last session is never its planner, though A is on it as the
// server starts and it isn't back yet.
func TestRestartOnThePlannerIsntTheLastSession(t *testing.T) {
	j := join(t, false)
	planner := j.extra("pb")
	inProject(j.ts, planner, "pb", "planner", "main", "")
	j.srv.rememberLastTab("pb", j.ids["b1"])
	eventually(t, 5*time.Second, "b1 to be saved as the last", j.srv.lastTabs.idle)
	was := j.conn.Load()
	bringBack := j.replace(nil)
	j.connectedTo(was)
	eventually(t, 5*time.Second, "the last tabs to be saved", j.srv.lastTabs.idle)
	if p, _ := j.srv.work.Get("pb"); p.LastTab != j.ids["b1"] {
		t.Errorf("pb's last session is %q, want b1 (%s), and the planner is %s", p.LastTab, j.ids["b1"], planner)
	}
	bringBack()
	j.back()
	j.notePrograms()
}
