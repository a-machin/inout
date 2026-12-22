package server

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// Fault 2: a real window, opened as inout opens one (NeedsYou is what the
// server's welcome names), on a real server where a float shell waits on A.
// It should land on the float open on that shell, as ctrl+shift+g does.
func TestOnscreenC2ANewWindowLandsOnTheFloatShell(t *testing.T) {
	for _, kind := range []string{"global", "project", "owned by the main harness", "owned by the project's harness", "pin of the project's harness"} {
		for _, ownerToo := range []bool{false, true} {
			name := kind
			if ownerToo {
				name += ", its harness asking later"
			}
			t.Run(name, func(t *testing.T) {
				srv, ts, ids, dir, _ := harnessServer(t, "main", "b1")
				if _, err := srv.work.Create("SD-616", "", time.Now()); err != nil {
					t.Fatal(err)
				}
				inProject(ts, ids["main"], "sd-616", "planner", "main", "SD-616")
				inProject(ts, ids["b1"], "sd-616", "", "", "")
				var shell string
				owner := ids["main"]
				switch kind {
				case "global":
					shell, owner = floatShell(t, ts, ""), ids["harness"]
				case "project":
					shell = floatShell(t, ts, "sd-616")
				default:
					if kind == "owned by the main harness" {
						owner = ids["harness"]
					}
					f, err := ownedShell(ts, owner, os.TempDir())
					if err != nil {
						t.Fatal(err)
					}
					shell = f.Record.ID
					if kind == "pin of the project's harness" {
						ts.update(shell, func(r *store.TabRecord) bool { r.Pin = "p1"; return true })
					}
				}
				asks(t, ts, shell, "Which region?")
				if ownerToo {
					time.Sleep(1100 * time.Millisecond) // a window has whole seconds
					asks(t, ts, owner, "Later")
				}
				named := ts.needsYou()
				t.Logf("the server names the owner: %v, the shell: %v", named == owner, named == shell)

				j := &joined{t: t, srv: srv, ts: ts, ids: ids, msgs: make(chan any), done: make(chan struct{})}
				var err error
				if j.ln, err = net.Listen("unix", filepath.Join(dir, "c2.sock")); err != nil {
					t.Fatal(err)
				}
				first, err := j.connect(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { close(j.done); j.conn.Load().nc.Close(); j.ln.Close() })
				win, err := settings.Load(filepath.Join(dir, "none.json"))
				if err != nil {
					t.Fatal(err)
				}
				win.Motion = "off"
				j.m = app.New(first, app.Options{Settings: win, Home: dir, NeedsYou: named})
				go func() {
					for {
						select {
						case <-j.done:
							return
						case msg := <-j.msgs:
							if f, is := msg.(func()); is {
								f()
								continue
							}
							_, cmd := j.m.Update(msg)
							j.run(cmd)
						}
					}
				}()
				j.do(func() tea.Cmd { return j.m.Init() })
				j.size(200, 50)
				eventually(t, 5*time.Second, "the window to open on something", func() bool { return j.window().tab != "" })
				w, s := j.settle(300 * time.Millisecond)
				if w.float != shell || s.float != shell {
					t.Errorf("the window stands at %+v and the server has it at %+v; want the float on shell %s (owner %s)", w, s, shell, owner)
				}
			})
		}
	}
}
