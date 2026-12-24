package server

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/app"
	notesbuiltin "github.com/AaronMachin/inout/internal/builtin/notes"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/testprocs"
)

// joinPrograms is join with the server where the programs of project pa's
// tabs find it, and the window on a2, in pa.
func joinPrograms(t *testing.T) *joined {
	t.Helper()
	j := join(t, false)
	if err := os.MkdirAll(paths.ProjectDir("pa"), 0o700); err != nil {
		t.Fatal(err)
	}
	j.forPrograms()
	t.Cleanup(func() { j.programs.Close() })
	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["a2"]) })
	j.still(standing{tab: j.ids["a2"], project: "pa"})
	return j
}

// forPrograms has the server answer the programs of its tabs, as the window's
// own connection is made apart from theirs.
func (j *joined) forPrograms() {
	j.t.Helper()
	ln, err := listen(paths.Socket())
	if err != nil {
		j.t.Fatal(err)
	}
	j.programs = ln
	j.srv.wg.Add(1)
	go j.srv.accept(ln)
}

// joinNotes is joinPrograms with the notes' plugin running.
func joinNotes(t *testing.T) *joined {
	t.Helper()
	j := joinPrograms(t)
	plugin.RegisterBuiltin(notesbuiltin.Builtin())
	t.Cleanup(func() { plugin.ForgetBuiltin("notes") })
	// No claude, and never A's own floatterm's Asks.
	none := filepath.Join(t.TempDir(), "none")
	set := j.ts.cfg()
	set.Plugins = map[string]json.RawMessage{"notes": fmt.Appendf(nil, `{"claude": %q, "floattermAsks": %q}`, none, none)}
	j.ts.setSettings(set)
	j.srv.loadPlugins()
	waitPlugin(t, j.srv, "notes", plugin.StateRunning)
	return j
}

// drawn is the window as A sees it.
func (j *joined) drawn() (s string) {
	j.do(func() tea.Cmd { s = ansi.Strip(j.m.View().Content); return nil })
	return s
}

// sees waits for the window to say all of want.
func (j *joined) sees(when string, want ...string) {
	j.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		s := j.drawn()
		if !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(s, w) }) {
			return
		}
		if time.Now().After(deadline) {
			j.t.Fatalf("%s: the window doesn't say all of %q:\n%s", when, want, s)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// size is how big tab id's program was last told its screen is.
func (j *joined) programSize(id string) (cols, rows int) {
	j.t.Helper()
	told := make(chan struct{})
	if !j.srv.input(id, "a look", func(in *tabInput) { cols, rows = in.cols, in.rows; close(told) }) {
		j.t.Fatalf("no tab %s", id)
	}
	<-told
	return cols, rows
}

// survivesTheFloat types in pa's tab called name in its float, after the
// keys that start it there, and looks for it in the float, in the main area
// and in the float again. ready is what its program says once it's up.
func (j *joined) survivesTheFloat(name, key, ready, start string) {
	j.t.Helper()
	const typed = "half a thought"
	j.ctrl('\\')
	j.ctrl('b')
	j.typed(key)
	j.sees("opened", ready)
	float := j.window()
	if float.tab != j.ids["a2"] || float.float == "" || float.float == "starting" {
		j.t.Fatalf("the window is at %+v, want a2 with the %s in the float", float, name)
	}
	tab := float.float
	inFloat, _ := j.programSize(tab)
	j.typed(start + typed)
	j.sees("typed in the float", typed)

	j.ctrl('\\')
	j.do(func() tea.Cmd { return j.m.GoToFixed("pa", name) })
	main := standing{tab: float.float, project: "pa"}
	j.still(main)
	j.sees("in the main area", typed)
	inMain, rows := j.programSize(tab)
	if inMain == inFloat {
		j.t.Errorf("it's %d wide in the main area and the float", inMain)
	}

	// Over itself it has the float's size, and the main area's once that
	// closes.
	j.do(func() tea.Cmd { return j.m.OpenScope(app.ProjectFloat, name) })
	width := func(when string, want int) {
		j.t.Helper()
		eventually(j.t, 5*time.Second, when, func() bool { w, _ := j.programSize(tab); return w == want })
	}
	width("it to have the float's width", inFloat)
	j.sees("back in the float", typed, "pa › ")
	j.typed(", and more")
	j.sees("typed on in the float", typed+", and more")
	j.ctrl('\\')
	width("it to have the main area's width", inMain)
	j.still(main)
	if _, r := j.programSize(tab); r != rows {
		j.t.Errorf("it's %d rows, want %d as before", r, rows)
	}
	j.sees("in the main area again", typed+", and more")
	j.notePrograms()
}

// A post half typed in the forum is there in the main area and the float, as
// it's the one tab.
func TestForumDraftSurvivesTheFloat(t *testing.T) {
	joinPrograms(t).survivesTheFloat("forum", "f", "type to post", "")
}

// And so is a card half typed on the board.
func TestHalfTypedCardSurvivesTheFloat(t *testing.T) {
	joinPrograms(t).survivesTheFloat("board", "B", "a add", "a")
}

// What A types for notes that aren't open yet is in them, though A closed the
// float before they came and the window never showed them.
func TestTypedNotesReachTheirEditorWhenClosedEarly(t *testing.T) {
	j := joinNotes(t)
	j.do(func() tea.Cmd { return j.m.OpenScope(app.ProjectFloat, "notes") })
	j.typed("milk and eggs")
	j.give(tea.KeyPressMsg{Code: tea.KeyEscape})
	if w := j.window(); w.float != "" {
		t.Fatalf("the window is at %+v, want the float closed", w)
	}
	eventually(t, 10*time.Second, "the notes to open", func() bool { id, err := j.ts.notesOf("pa"); return id != "" && err == nil })
	if w := j.window(); w.float != "" || w.tab != j.ids["a2"] {
		t.Fatalf("with the notes there the window is at %+v, want it on a2", w)
	}
	j.do(func() tea.Cmd { return j.m.OpenScope(app.ProjectFloat, "notes") })
	j.sees("opened again", "milk and eggs", "pa › Notes")
	j.notePrograms()
}

// restarted has a new server take over, as after a Mac restart when lost has
// the holders of those tabs gone: it lists every tab and brings none back until
// the func it gives is called.
func (j *joined) restarted(lost ...string) (bringBack func()) {
	j.t.Helper()
	j.notePrograms()
	was := j.conn.Load()
	j.programs.Close() // the old server waits for it to be done with
	bringBack = j.replace(func(recs []store.TabRecord) []store.TabRecord {
		for _, id := range lost {
			testprocs.KillContaining("hold --id " + id + " ")
		}
		return recs
	})
	j.forPrograms()
	j.connectedTo(was)
	return bringBack
}

// Notes a restarted server lists and hasn't brought back have no editor yet.
// What A types for them meanwhile is in their file, wherever they were typed
// and whatever A did next.
func TestNotesTypedWhileTheyComeBackAreSaved(t *testing.T) {
	inFloat := func(j *joined) { j.do(func() tea.Cmd { return j.m.OpenScope(app.ProjectFloat, "notes") }) }
	for name, c := range map[string]struct {
		open, then func(j *joined)
		says       string // "Starting" when it's ""
		lost       bool
	}{
		"in the float":                  {open: inFloat, then: func(*joined) {}, lost: true},
		"in the float, its editor kept": {open: inFloat, then: func(*joined) {}},
		"in the float, then closed":     {open: inFloat, then: func(j *joined) { j.give(tea.KeyPressMsg{Code: tea.KeyEscape}) }, lost: true},
		"in the main area": {
			open: func(j *joined) { j.do(func() tea.Cmd { return j.m.GoToFixed("pa", "notes") }) },
			then: func(j *joined) { j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["a2"]) }) },
			says: "Bringing this tab back", lost: true},
	} {
		t.Run(name, func(t *testing.T) {
			j := joinNotes(t)
			id := openedNotes(t, j.srv, "pa").Record.ID
			var lost []string
			if c.lost {
				lost = []string{id}
			}
			bringBack := j.restarted(lost...)
			c.open(j)
			j.settle(200 * time.Millisecond)
			if s := j.drawn(); !strings.Contains(s, cmp.Or(c.says, "Starting")) {
				t.Error("nothing says the notes are starting")
			}
			j.typed("milk and eggs")
			c.then(j)
			j.settle(200 * time.Millisecond)
			bringBack()
			notesSaved(t, "pa", "milk and eggs")
			j.notePrograms()
		})
	}
}

// Notes that couldn't be opened keep what A typed over the restart of InOut
// that the bottom bar asks for, until their editor is back.
func TestKeptNotesAreSavedAfterARestart(t *testing.T) {
	j := joinNotes(t)
	id := openedNotes(t, j.srv, "pa").Record.ID
	j.notePrograms()
	j.ts.holdAside(id, errNotesHeld)
	j.settle(100 * time.Millisecond)
	// All typed before the refusal, as what follows one is ignored until A pauses.
	j.do(func() tea.Cmd {
		cmds := []tea.Cmd{j.m.OpenScope(app.ProjectFloat, "notes")}
		for _, r := range "milk and eggs" {
			_, cmd := j.m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			cmds = append(cmds, cmd)
		}
		return tea.Batch(cmds...)
	})
	j.sees("refused", "their editor is running but")
	if w := j.window(); w.float != "" {
		t.Fatalf("the window is at %+v, want the float closed", w)
	}
	bringBack := j.restarted(id)
	j.settle(200 * time.Millisecond)
	bringBack()
	notesSaved(t, "pa", "milk and eggs")
	j.notePrograms()
}
