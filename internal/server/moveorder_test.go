package server

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// What's asked for after a move that's still going, and depends on it, comes
// after it.
func TestWhatFollowsAMoveWaitsForIt(t *testing.T) {
	isError := isType(protocol.TypeError)
	// moving asks for b1 to be moved from Beta to Alpha, which waits for goOn.
	moving := func(t *testing.T, before func(ts *Tabs, b1 string)) (srv *Server, ts *Tabs, w *testClient, b1 string, goOn func()) {
		srv, ts, shell := notesProjects(t)
		b1 = shell("b1", "beta")
		before(ts, b1)
		w = windowOn(t, srv, b1)
		srv.mainMu.Lock()
		w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: "alpha"})
		return srv, ts, w, b1, func() {
			time.Sleep(200 * time.Millisecond) // what follows would have been done by now
			srv.mainMu.Unlock()
		}
	}
	asIs := func(*Tabs, string) {}
	t.Run("moved again", func(t *testing.T) {
		_, ts, w, b1, goOn := moving(t, asIs)
		w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: ""})
		goOn()
		eventually(t, 10*time.Second, "b1 to be at the top level", projectIs(ts, b1, ""))
		w.none("an error", 300*time.Millisecond, isError)
		if !projectIs(ts, b1, "")() {
			t.Fatal("the first move came last")
		}
	})
	t.Run("the project it left archived", func(t *testing.T) {
		_, ts, w, b1, goOn := moving(t, asIs)
		w.send(protocol.Message{Type: protocol.TypeArchiveProject, Project: "beta"})
		goOn()
		eventually(t, 10*time.Second, "b1 to move", projectIs(ts, b1, "alpha"))
		w.none("an error", time.Second, isError)
		if ts.Get(b1) == nil {
			t.Fatal("b1 was closed with the project it had been moved out of")
		}
	})
	t.Run("the project it couldn't leave archived", func(t *testing.T) {
		srv, ts, w, b1, goOn := moving(t, func(ts *Tabs, b1 string) {
			inProject(ts, b1, "beta", "planner", "main", "Beta")
			a1, err := ts.New("command", t.TempDir(), "", []string{"sleep", "60"})
			if err != nil {
				t.Fatal(err)
			}
			inProject(ts, a1.Record.ID, "beta", "planner", "main", "Beta two") // two main agents can't move together
			ts.update(a1.Record.ID, func(r *store.TabRecord) bool { r.Parent = b1; return true })
		})
		w.send(protocol.Message{Type: protocol.TypeArchiveProject, ID: "a1", Project: "beta"})
		goOn()
		refused := w.next("the archiving refused", func(m protocol.Message) bool { return isError(m) && m.ID == "a1" })
		if want := "Beta wasn't archived, as a session couldn't be moved out of it."; refused.Text != want {
			t.Errorf("told %q, want %q", refused.Text, want)
		}
		if p, _ := srv.work.Get("beta"); p.Archived || ts.Get(b1) == nil {
			t.Fatalf("archived %v, b1 %v, want neither archived nor closed", p.Archived, ts.Get(b1))
		}
		// Asked again, now that A knows, it's done.
		w.send(protocol.Message{Type: protocol.TypeArchiveProject, Project: "beta"})
		eventually(t, 10*time.Second, "beta to be archived", func() bool { p, _ := srv.work.Get("beta"); return p.Archived })
	})
	t.Run("closed", func(t *testing.T) {
		_, ts, w, b1, goOn := moving(t, asIs)
		w.send(protocol.Message{Type: protocol.TypeClose, Tab: b1})
		goOn()
		eventually(t, 10*time.Second, "b1 to close", func() bool { return ts.Get(b1) == nil })
		w.none("an error", 500*time.Millisecond, isError)
	})
}
