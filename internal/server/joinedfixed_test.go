package server

import (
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
)

// joinPrograms is join with the server where the programs of project pa's
// tabs find it, and the window on a2, in pa.
func joinPrograms(t *testing.T) *joined {
	t.Helper()
	j := join(t, false)
	if err := os.MkdirAll(paths.ProjectDir("pa"), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := listen(paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	j.srv.wg.Add(1)
	go j.srv.accept(ln)
	t.Cleanup(func() { ln.Close() })
	j.do(func() tea.Cmd { return j.m.SelectTab(j.ids["a2"]) })
	j.still(standing{tab: j.ids["a2"], project: "pa"})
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
