package server

import (
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// These tests are about what a window can do while a project's notes close,
// which takes as long as their editor does (notestab.go).

// stopProcess stops process pid until the test ends, or go on is called.
func stopProcess(t *testing.T, pid int) (goOn func()) {
	t.Helper()
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	goOn = func() { syscall.Kill(pid, syscall.SIGCONT) }
	t.Cleanup(goOn)
	return goOn
}

// holderOf is the process that holds tab's program.
func holderOf(t *testing.T, tab *Tab) int {
	t.Helper()
	out, err := exec.Command("ps", "-o", "ppid=", "-p", strconv.Itoa(tab.Term.ProgramPID())).Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || pid <= 1 {
		t.Fatalf("the holder's pid is %q (%v)", out, err)
	}
	return pid
}

// readyNotes has w open owner's notes, and waits for the editor to be up.
func readyNotes(t *testing.T, ts *Tabs, w *testClient, owner string) *Tab {
	t.Helper()
	f, screen := openNotes(t, ts, w, owner)
	eventually(t, 10*time.Second, "the editor to be ready", func() bool { return strings.Contains(screen(), "saved") })
	w.next("a list with the notes", listing(f.Record.ID, true))
	return f
}

// listing matches a tab list that has tab id in it, or hasn't.
func listing(id string, has bool) func(protocol.Message) bool {
	return func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && slices.Contains(tabIDs(m.Tabs), id) == has
	}
}

func projectIs(ts *Tabs, id, project string) func() bool {
	return func() bool { tab := ts.Get(id); return tab != nil && tab.Record.ProjectID == project }
}

// TestStuckNotesHoldUpNoKeys: b1 moves while its notes' editor is stuck, so
// the move waits for that to be killed, 3 seconds on. Everything the window
// sends after the move is acted on before then.
func TestStuckNotesHoldUpNoKeys(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1, b2 := shell("b1", "beta"), shell("b2", "beta")
	w := windowOn(t, srv, b1)
	f := readyNotes(t, ts, w, b1)
	stopProcess(t, f.Term.ProgramPID())

	start := time.Now()
	w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: "alpha"})
	w.next("a list without the closing notes", listing(f.Record.ID, false))
	// As the window does when the notes go: their tab, for b1's project as
	// it knows it, which b1 is leaving.
	w.send(protocol.Message{Type: protocol.TypeNew, ID: "float-9", FloatOf: b1, Space: "notes.project"})
	w.send(protocol.Message{Type: protocol.TypeNew, FloatOf: b1}) // and a floating terminal
	w.show(b2, 80, 24, b2)
	w.typeText(b2, "echo typed-$((6*7))\r")
	eventually(t, 10*time.Second, "what's typed to reach b2", func() bool { return strings.Contains(lastLines(ts.Get(b2).Term, 24), "typed-42") })
	eventually(t, 10*time.Second, "the floating terminal", func() bool {
		return slices.ContainsFunc(ts.List(), func(tab *Tab) bool { return tab.Record.FloatOf == b1 && tab.Record.Space == "" })
	})
	if ts.Get(f.Record.ID) == nil || projectIs(ts, b1, "alpha")() {
		t.Fatalf("the editor had gone after %v, so nothing was waiting for it", time.Since(start))
	}
	eventually(t, 10*time.Second, "b1 to move", projectIs(ts, b1, "alpha"))
	w.none("an error, or notes for b1 in the project it moved to", time.Second, func(m protocol.Message) bool {
		return m.Type == protocol.TypeError || m.Type == protocol.TypeTabs && slices.ContainsFunc(m.Tabs, func(i protocol.TabInfo) bool { return i.Space == projectNotesSpace })
	})
}

// TestStuckNotesKeepTheOrder: what's asked for after a move that waits, and
// depends on it, comes after it.
func TestStuckNotesKeepTheOrder(t *testing.T) {
	stuck := func(t *testing.T) (ts *Tabs, w *testClient, b1 string) {
		srv, ts, shell := notesProjects(t)
		b1 = shell("b1", "beta")
		w = windowOn(t, srv, b1)
		stopProcess(t, readyNotes(t, ts, w, b1).Term.ProgramPID())
		w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: "alpha"})
		return ts, w, b1
	}
	isError := isType(protocol.TypeError)
	t.Run("moved again", func(t *testing.T) {
		ts, w, b1 := stuck(t)
		w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: ""})
		eventually(t, 10*time.Second, "b1 to be at the top level", projectIs(ts, b1, ""))
		w.none("an error", 300*time.Millisecond, isError)
		if !projectIs(ts, b1, "")() {
			t.Fatal("the first move came last")
		}
	})
	t.Run("the project it left archived", func(t *testing.T) {
		ts, w, b1 := stuck(t)
		w.send(protocol.Message{Type: protocol.TypeArchiveProject, Project: "beta"})
		eventually(t, 10*time.Second, "b1 to move", projectIs(ts, b1, "alpha"))
		w.none("an error", time.Second, isError)
		if ts.Get(b1) == nil {
			t.Fatal("b1 was closed with the project it had been moved out of")
		}
	})
	t.Run("the project it couldn't leave archived", func(t *testing.T) {
		srv, ts, shell := notesProjects(t)
		b1 := shell("b1", "beta")
		w := windowOn(t, srv, b1)
		stopProcess(t, holderOf(t, readyNotes(t, ts, w, b1)))
		w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: "alpha"})
		w.send(protocol.Message{Type: protocol.TypeArchiveProject, ID: "a1", Project: "beta"})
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
		ts, w, b1 := stuck(t)
		w.send(protocol.Message{Type: protocol.TypeClose, Tab: b1})
		eventually(t, 10*time.Second, "b1 to close", func() bool { return ts.Get(b1) == nil })
		w.none("an error", 4*time.Second, isError)
	})
}

// TestNotesAskedForAsTheirOwnerEnds: the window asks for the notes again of
// a session that's ending, as it's listed for a moment after them. It hears
// nothing of that, as an error would close the notes it has open.
func TestNotesAskedForAsTheirOwnerEnds(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1, b2 := shell("b1", "beta"), shell("b2", "beta")
	w := windowOn(t, srv, b2)
	f := readyNotes(t, ts, w, b1)
	w.send(protocol.Message{Type: protocol.TypeClose, Tab: b1})
	w.next("a list without the closing notes", listing(f.Record.ID, false))
	w.send(protocol.Message{Type: protocol.TypeNew, ID: "float-9", FloatOf: b1, Space: "notes.project"})
	eventually(t, 10*time.Second, "b1 to close", func() bool { return ts.Get(b1) == nil })
	w.send(protocol.Message{Type: protocol.TypeNew, ID: "float-10", FloatOf: b1, Space: "notes.project"})
	w.send(protocol.Message{Type: protocol.TypeNew, ID: "float-11", FloatOf: b2, Space: "notes.project"})
	m := w.next("the notes in b2, or an error", func(m protocol.Message) bool {
		return m.Type == protocol.TypeError || m.Type == protocol.TypeTabs && slices.ContainsFunc(m.Tabs, func(i protocol.TabInfo) bool { return i.Space == projectNotesSpace })
	})
	if m.Type == protocol.TypeError {
		t.Fatalf("the window was told %q", m.Text)
	}
	if ids := notesTabs(ts); len(ids) != 1 || ts.Get(ids[0]).Record.FloatOf != b2 {
		t.Fatalf("notes tabs %v, want one of b2's", ids)
	}
}

// TestNotesThatNeverClose: the holder of the notes' editor is stuck, so it
// can't be ended. The tab isn't moved, as its notes would be the other
// project's, and after the wait the notes are listed and used again.
func TestNotesThatNeverClose(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1 := shell("b1", "beta")
	w := windowOn(t, srv, b1)
	f := readyNotes(t, ts, w, b1)
	goOn := stopProcess(t, holderOf(t, f))
	w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: "alpha"})
	w.next("a list without the closing notes", listing(f.Record.ID, false))
	var refused string
	listed := false
	w.next("the move refused and the notes listed again", func(m protocol.Message) bool {
		if m.Type == protocol.TypeError {
			refused = m.Text
		}
		listed = listed || listing(f.Record.ID, true)(m)
		return refused != "" && listed
	})
	if want := "the tab hasn't moved, as its notes haven't closed: try again in a moment"; refused != want {
		t.Fatalf("told %q, want %q", refused, want)
	}
	if !projectIs(ts, b1, "beta")() {
		t.Fatal("b1 moved with Beta's notes open")
	}
	if tab, err := srv.openSpace(b1, "notes.project"); err != nil || tab.Record.ID != f.Record.ID {
		t.Fatalf("the notes opened again: %v, want tab %s", fmt.Sprint(tab, err), f.Record.ID)
	}
	goOn()
	eventually(t, 10*time.Second, "the editor to end once it can", func() bool { return ts.Get(f.Record.ID) == nil })
	w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: "alpha"})
	eventually(t, 10*time.Second, "b1 to move", projectIs(ts, b1, "alpha"))
}

// TestNotesThatNeverCloseWithTheirOwnerGone: b1 has gone and the editor of
// its notes can't be ended. After the wait Beta's notes open in b2.
func TestNotesThatNeverCloseWithTheirOwnerGone(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1, b2 := shell("b1", "beta"), shell("b2", "beta")
	w := windowOn(t, srv, b2)
	f := readyNotes(t, ts, w, b1)
	stopProcess(t, holderOf(t, f))
	ts.Close(b1)
	eventually(t, 10*time.Second, "b1 to close", func() bool { return ts.Get(b1) == nil })
	eventually(t, 15*time.Second, "Beta's notes in b2", func() bool {
		tab, err := srv.openSpace(b2, "notes.project")
		return err == nil && tab.Record.FloatOf == b2 && tab.Record.ID != f.Record.ID
	})
}
