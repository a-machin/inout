package server

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// These tests are about what a window can do while a project's notes close,
// which takes as long as their editor does (notestab.go).

// shortNotesEnd gives a notes editor a second to end, for a test that waits
// for that to be up with its holder stopped. Call it first, so it's put back
// once the tabs have gone.
func shortNotesEnd(t *testing.T) {
	was := notesEndWait
	notesEndWait = time.Second
	t.Cleanup(func() { notesEndWait = was })
}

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

// readyNotes has w go to project's notes, and waits for the editor to be up.
func readyNotes(t *testing.T, ts *Tabs, w *testClient, project string) *Tab {
	t.Helper()
	f, screen := openNotes(t, ts, w, project)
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

// TestStuckNotesHoldUpNoKeys: the notes are closed and asked for again while
// their editor is stuck, so the ask waits for that to be killed, 3 seconds
// on. Everything the window sends after it is acted on before then.
func TestStuckNotesHoldUpNoKeys(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1 := shell("b1", "beta")
	w := windowOn(t, srv, b1)
	f := readyNotes(t, ts, w, "beta")
	heardMove(t, srv)
	stopProcess(t, f.Term.ProgramPID())

	start := time.Now()
	w.send(protocol.Message{Type: protocol.TypeClose, Tab: f.Record.ID})
	w.next("a list without the closing notes", listing(f.Record.ID, false))
	w.send(protocol.Message{Type: protocol.TypeNotes, ID: "notes-9", Project: "beta"})
	w.show(b1, 80, 24, b1)
	w.typeText(b1, "echo typed-$((6*7))\r")
	eventually(t, 10*time.Second, "what's typed to reach b1", func() bool { return strings.Contains(lastLines(ts.Get(b1).Term, 24), "typed-42") })
	if ids := notesTabs(ts); !slices.Equal(ids, []string{f.Record.ID}) {
		t.Fatalf("notes tabs %v after %v, so nothing was waiting for %s", ids, time.Since(start), f.Record.ID)
	}
	m := w.next("the window to go to the next notes, or an error", func(m protocol.Message) bool {
		return m.Type == protocol.TypeError || m.Type == protocol.TypeScreen && m.Focused != "" && m.Focused != b1 && m.Focused != f.Record.ID
	})
	if m.Type == protocol.TypeError {
		t.Fatalf("the window was told %q", m.Text)
	}
	if r := ts.Get(m.Focused).Record; r.Kind != "notes" || r.ProjectID != "beta" || ts.Get(f.Record.ID) != nil {
		t.Fatalf("went to %+v", r)
	}
}

// TestNextPassesClosingNotes: next doesn't stop on notes that are closing, nor
// does going to their project, as what's typed there would be lost.
func TestNextPassesClosingNotes(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1, b2 := shell("b1", "beta"), shell("b2", "beta")
	a1 := shell("a1", "alpha")
	w := windowOn(t, srv, b1)
	f := readyNotes(t, ts, w, "beta")
	heardMove(t, srv)
	stopProcess(t, holderOf(t, f)) // so they're closing until notesEndWait is up
	w.send(protocol.Message{Type: protocol.TypeClose, Tab: f.Record.ID})
	w.next("a list without the closing notes", listing(f.Record.ID, false))
	w.show(b2, 80, 24, b2)
	w.send(protocol.Message{Type: protocol.TypeNext}) // round to the first, where the notes were
	m := w.next("the window to go on", func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && m.Focused != "" && m.Focused != b2
	})
	if m.Focused != b1 {
		t.Fatalf("next went to %s, want b1 (%s), and not the closing notes (%s)", m.Focused, b1, f.Record.ID)
	}
	eventually(t, 5*time.Second, "the move to be over", func() bool { return window(srv).movingTo() == "" })
	w.show(a1, 80, 24, a1)
	w.inProjectNow("alpha")
	w.send(protocol.Message{Type: protocol.TypeProject, Project: "beta"})
	if on := w.movedTo("", "beta"); on == f.Record.ID {
		t.Fatal("going to Beta went to the closing notes")
	}
}

// TestNotesThatNeverClose: the holder of the notes' editor is stuck, so it
// can't be ended. No second one is started, and after the wait the notes are
// listed and used again.
func TestNotesThatNeverClose(t *testing.T) {
	shortNotesEnd(t)
	srv, ts, shell := notesProjects(t)
	w := windowOn(t, srv, shell("b1", "beta"))
	f := readyNotes(t, ts, w, "beta")
	goOn := stopProcess(t, holderOf(t, f))
	w.send(protocol.Message{Type: protocol.TypeClose, Tab: f.Record.ID})
	w.next("a list without the closing notes", listing(f.Record.ID, false))
	w.next("the notes listed again", listing(f.Record.ID, true))
	if id, err := srv.ensureNotesTab("beta"); err != nil || id != f.Record.ID {
		t.Fatalf("the notes opened again: %q, %v; want tab %s", id, err, f.Record.ID)
	}
	if ids := notesTabs(ts); len(ids) != 1 {
		t.Fatalf("notes tabs %v, want one", ids)
	}
	goOn()
	eventually(t, 10*time.Second, "the editor to end once it can", func() bool { return ts.Get(f.Record.ID) == nil })
}

// TestNotesThatNeverCloseGoBackToTheirSplit: a window takes notes that leave
// its list out of their split, so the server says it has too, and says so again
// once they're back.
func TestNotesThatNeverCloseGoBackToTheirSplit(t *testing.T) {
	shortNotesEnd(t)
	srv, ts, shell := notesProjects(t)
	b1, b2, b3 := shell("b1", "beta"), shell("b2", "beta"), shell("b3", "beta")
	w := windowOn(t, srv, b1)
	f := readyNotes(t, ts, w, "beta")
	id := f.Record.ID
	with := layout.Panes{Kids: []layout.Panes{{Tab: b1, Share: 1}, {Tab: id, Share: 1}, {Tab: b2, Share: 1}}}
	w.send(protocol.Message{Type: protocol.TypeSplits, Splits: []layout.Panes{with}, Asked: 1})
	w.next("the split taken", func(m protocol.Message) bool { return m.Type == protocol.TypeSplits && m.Asked == 1 })
	stopProcess(t, holderOf(t, f))
	w.send(protocol.Message{Type: protocol.TypeClose, Tab: id})
	w.next("a list without the closing notes", listing(id, false))
	w.wantSplits(1, with.Without(id))
	w.next("the notes listed again", listing(id, true))
	w.wantSplits(1, with)

	// A split of just the two is none while they close, and one made meanwhile
	// from other tabs leaves it be.
	two, other := pair(id, b1), pair(b2, b3)
	w.send(protocol.Message{Type: protocol.TypeSplits, Splits: []layout.Panes{two}, Asked: 2})
	w.next("the second split taken", func(m protocol.Message) bool { return m.Type == protocol.TypeSplits && m.Asked == 2 })
	w.send(protocol.Message{Type: protocol.TypeClose, Tab: id})
	w.next("a list without the closing notes again", listing(id, false))
	w.wantSplits(2)
	w.split(3, other)
	w.next("the notes listed again after that", listing(id, true))
	w.wantSplits(3, other, two)
}

// TestNotesKilledAreNeverListedAgain: an editor that had only just started and
// doesn't end is killed, 2 seconds and then 3 after it's closed. It isn't
// listed again before that, as keys typed then would be lost.
func TestNotesKilledAreNeverListedAgain(t *testing.T) {
	_, ts, _ := notesProjects(t)
	rec := asNotes(store.TabRecord{ID: newID(), ProjectID: "beta", Cwd: os.TempDir()})
	rec.Argv = []string{"/bin/sh", "-c", "trap '' HUP; while :; do sleep 1; done"} // it never draws, nor ends
	tab, err := ts.add(rec, "", false)
	if err != nil {
		t.Fatal(err)
	}
	ts.Close(tab.Record.ID)
	eventually(t, 15*time.Second, "it to be killed", func() bool {
		if slices.ContainsFunc(ts.forWindows(), func(l *Tab) bool { return l.Record.ID == tab.Record.ID }) {
			t.Fatal("it was listed again before it was killed")
		}
		return ts.Get(tab.Record.ID) == nil
	})
}

// TestNotesToldTwiceToClose: notes told to close again, before they're taken
// to have stayed, have the whole time again before they're listed.
func TestNotesToldTwiceToClose(t *testing.T) {
	shortNotesEnd(t)
	srv, ts, _ := notesProjects(t)
	f := openedNotes(t, srv, "beta")
	stopProcess(t, holderOf(t, f)) // so it never ends
	listed := func() bool {
		return slices.ContainsFunc(ts.forWindows(), func(tab *Tab) bool { return tab.Record.ID == f.Record.ID })
	}
	ts.Close(f.Record.ID)
	time.Sleep(notesEndWait / 2)
	again := time.Now()
	ts.Close(f.Record.ID)
	eventually(t, 15*time.Second, "the notes to be listed again", listed)
	if took := time.Since(again); took < notesEndWait {
		t.Fatalf("listed %v after the second time", took)
	}
}

// TestNotesWithAStuckHolderAreListedAgain: the holder reads nothing, and what
// was sent to it before fills its socket, so telling it to close never
// returns. The notes are still listed again after the wait.
func TestNotesWithAStuckHolderAreListedAgain(t *testing.T) {
	shortNotesEnd(t)
	srv, ts, _ := notesProjects(t)
	f := openedNotes(t, srv, "beta")
	stopProcess(t, holderOf(t, f))
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		f.Term.Paste(strings.Repeat("milk ", 1<<20))
	}()
	select {
	case <-sent:
		t.Fatal("the socket took it all, so closing can't be held up")
	case <-time.After(time.Second):
	}
	ts.Close(f.Record.ID)
	eventually(t, 15*time.Second, "the notes to be listed again", func() bool {
		return slices.ContainsFunc(ts.forWindows(), func(tab *Tab) bool { return tab.Record.ID == f.Record.ID })
	})
}

// TestFrozenNotesKeepOneEditor: the notes' editor is frozen, or what holds it
// is, and the session they were opened from is closed. The notes are still in
// that editor, and no second one opens beside it.
func TestFrozenNotesKeepOneEditor(t *testing.T) {
	for _, holder := range []bool{false, true} {
		t.Run(fmt.Sprintf("holder %v", holder), func(t *testing.T) {
			srv, ts, shell := notesProjects(t)
			b1, b2 := shell("b1", "beta"), shell("b2", "beta")
			w := windowOn(t, srv, b1)
			f := readyNotes(t, ts, w, "beta")
			freeze := f.Term.ProgramPID()
			if holder {
				freeze = holderOf(t, f)
			}
			goOn := stopProcess(t, freeze)
			closeAndWait(t, ts, b1)
			w.show(b2, 80, 24, b2)
			if id, err := srv.ensureNotesTab("beta"); err != nil || id != f.Record.ID {
				t.Fatalf("the notes are in %q (%v), want %s", id, err, f.Record.ID)
			}
			if ids := notesTabs(ts); len(ids) != 1 {
				t.Fatalf("notes tabs %v, want one", ids)
			}
			goOn()
			typeKeys(w, f.Record.ID, "milk")
			notesSaved(t, "beta", "milk")
		})
	}
}

// TestSessionMovesWithItsNotesFrozen: a session goes to another project at
// once, whatever its project's notes are doing.
func TestSessionMovesWithItsNotesFrozen(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1 := shell("b1", "beta")
	w := windowOn(t, srv, b1)
	f := readyNotes(t, ts, w, "beta")
	stopProcess(t, holderOf(t, f))
	start := time.Now()
	w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: "alpha"})
	eventually(t, 10*time.Second, "b1 to move", projectIs(ts, b1, "alpha"))
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("it took %v", took)
	}
}
