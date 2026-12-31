package notesview

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// again is the editor after m on the same files, once m has ended.
func again(t *testing.T, m *Model, f Files) *Model {
	t.Helper()
	if err := m.FlushNow(); err != nil {
		t.Fatal(err)
	}
	next := New(f, "project", "mine")
	next.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	next.Update(next.read()())
	return next
}

// diskNotes is files on disk with a project's notes and A's own in them, and
// the folder they're in.
func diskNotes(t *testing.T, project, mine string) (diskFiles, string) {
	t.Helper()
	dir := t.TempDir()
	put(t, dir, "notes.md", project)
	put(t, dir, "mine.md", mine)
	return diskFiles{"project": dir + "/notes.md", "mine": dir + "/mine.md"}, dir
}

func startOn(f Files) *Model {
	m := New(f, "project", "mine")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	m.Update(m.read()())
	return m
}

func TestNotesFirstOpenAtTheEnd(t *testing.T) {
	f, _ := diskNotes(t, "one\ntwo", "a")
	m := startOn(f)
	if got := cursor(t, m); got != [2]int{0, 3} {
		t.Fatalf("the cursor is at %v, want the line under the text", got)
	}
	press(m, "!", "tab", "?")
	if p, own := m.tabs[0].text(), m.tabs[1].text(); p != "one\ntwo\n!" || own != "a\n?" {
		t.Fatalf("typed into %q and %q, want it on a line of its own at the ends", p, own)
	}
}

// The line under notes with no line break at their end is only there to type
// on: the file isn't changed until A does, and then only as they change it.
func TestNotesLineUnderTheText(t *testing.T) {
	for _, c := range []struct {
		name string
		keys []string
		want string
	}{
		{"opened", nil, "one\ntwo"},
		{"moved", []string{"up", "down"}, "one\ntwo"},
		{"typed above it", []string{"up", "up", "X"}, "Xone\ntwo"},
		{"typed on it", []string{"X"}, "one\ntwo\nX"},
		{"a line break on it", []string{"enter"}, "one\ntwo\n\n"},
		{"taken back to the text", []string{"backspace", "X"}, "one\ntwoX"},
		{"taken back, not typed", []string{"backspace"}, "one\ntwo"},
		{"deleted from the text", []string{"left", "delete", "X"}, "one\ntwoX"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, dir := diskNotes(t, "one\ntwo", "a\n")
			m := startOn(f)
			press(m, c.keys...)
			m.Update(saveMsg{m.gen})
			m.Update(pollMsg{})
			m.FlushNow()
			if got := folder(t, dir); got["notes.md"] != c.want || got["mine.md"] != "a\n" {
				t.Fatalf("the files have %q and %q, want %q", got["notes.md"], got["mine.md"], c.want)
			}
		})
	}
}

// Still there when the file changes under it, so typing joins no line.
func TestNotesLineUnderChangedText(t *testing.T) {
	f, dir := diskNotes(t, "one\ntwo", "")
	m := startOn(f)
	putLater(t, dir, "notes.md", "one\nfour")
	m.Update(pollMsg{})
	press(m, "X")
	if got := m.tabs[0].text(); got != "one\nfour\nX" {
		t.Fatalf("typed into %q", got)
	}
}

// A is in the middle of a sentence in each of the notes as the editor ends.
// The next has both cursors there and shows the same one.
func TestNotesNextEditorGoesOn(t *testing.T) {
	f, _ := diskNotes(t, "one\ntwo\nthree", "a\nb")
	m := startOn(f)
	press(m, "up", "up", "end", "left", "X", "tab", "up", "up", "end", "Y")
	m = again(t, m, f)
	if m.cur != 1 {
		t.Fatal("A was in their own notes, and the project's are shown")
	}
	press(m, "Z", "tab", "Z")
	if p, own := m.tabs[0].text(), m.tabs[1].text(); p != "one\ntwXZo\nthree" || own != "aYZ\nb" {
		t.Fatalf("went on in %q and %q", p, own)
	}
}

// What A types before the notes have been read goes where they were, in the
// one they were in, unless they go to one themselves.
func TestNotesTypedAsTheNextEditorStarts(t *testing.T) {
	for _, picks := range []bool{false, true} {
		f, _ := diskNotes(t, "one\ntwo", "a\nb")
		m := startOn(f)
		press(m, "tab", "up", "up", "end", "Y")
		if err := m.FlushNow(); err != nil {
			t.Fatal(err)
		}
		m = New(f, "project", "mine")
		read := m.read()()
		if picks {
			press(m, "tab", "tab") // to their own and back
		}
		press(m, "Z")
		m.Update(read)
		want := [2]string{"one\ntwo", "aYZ\nb"}
		if picks {
			want = [2]string{"one\ntwo\nZ", "aY\nb"}
		}
		if got := [2]string{m.tabs[0].text(), m.tabs[1].text()}; got != want {
			t.Fatalf("picked %v: typed into %q, want %q", picks, got, want)
		}
	}
}

// unreadFiles is files of which those in fails can't be read.
type unreadFiles struct {
	diskFiles
	fails map[string]bool
	lost  bool // nor is it known where any are
}

func (f *unreadFiles) Read(name string) (string, time.Time, error) {
	if f.lost || f.fails[name] {
		return "", time.Time{}, errors.New("permission denied")
	}
	return f.diskFiles.Read(name)
}

func (f *unreadFiles) Place(name string) *Place {
	if f.lost {
		return nil
	}
	return f.diskFiles.Place(name)
}

// A was in their own notes, which the next editor can't read at first. What
// they type isn't put in the project's, which Claudes read, but waits.
func TestNotesOwnNotesUnreadAtFirst(t *testing.T) {
	for _, lost := range []bool{false, true} {
		f, dir := diskNotes(t, "one\ntwo", "a\nb")
		m := startOn(f)
		press(m, "tab", "up", "up", "end", "Y")
		m.FlushNow()
		u := &unreadFiles{diskFiles: f, fails: map[string]bool{"mine": true}, lost: lost}
		m = startOn(u)
		if got := footer(m); !strings.Contains(got, "can't read the notes: permission denied") {
			t.Fatalf("footer %q", got)
		}
		if !lost && m.cur != 1 {
			t.Fatal("the project's notes are shown")
		}
		press(m, "Z")
		m.Update(pollMsg{})
		u.lost, u.fails = false, nil
		m.Update(pollMsg{})
		if m.cur != 1 {
			t.Fatalf("lost %v: the project's notes are shown once A's own can be read", lost)
		}
		press(m, "!")
		m.FlushNow()
		if got := folder(t, dir); got["notes.md"] != "one\ntwo" || got["mine.md"] != "aYZ!\nb" {
			t.Fatalf("lost %v: the files have %q", lost, got)
		}
	}
}

// Neither note is found until the editor is ending: what A typed is put by
// for their own notes, where they were, and not beside the project's.
func TestNotesFoundAsTheEditorEnds(t *testing.T) {
	f, dir := diskNotes(t, "one\n", "a\n")
	m := startOn(f)
	press(m, "tab")
	m.FlushNow()
	u := &unreadFiles{diskFiles: f, lost: true}
	m = startOn(u)
	press(m, "Z")
	m.Update(pollMsg{})
	u.lost = false
	m.FlushNow()
	if got := folder(t, dir); got["notes.md.unsaved"] != "" || got["mine.md.unsaved"] != "Z" {
		t.Fatalf("the folder has %q", got)
	}
}

// A goes to the project's notes while their own can't be read: they stay
// there, in the next editor too.
func TestNotesLeftUnreadOwnNotes(t *testing.T) {
	for _, click0 := range []bool{false, true} {
		f, _ := diskNotes(t, "one\ntwo\n", "a\nb")
		m := startOn(f)
		press(m, "tab")
		m.FlushNow()
		u := &unreadFiles{diskFiles: f, fails: map[string]bool{"mine": true}}
		m = startOn(u)
		if click0 {
			click(m, 1, 0)
		} else {
			press(m, "tab")
		}
		m.Update(pollMsg{})
		next := startOn(f)
		u.fails = nil
		m.Update(pollMsg{})
		if m.cur != 0 || next.cur != 0 {
			t.Fatalf("click %v: shows note %d, and the next editor %d, want the project's", click0, m.cur, next.cur)
		}
	}
}

// A was in their own notes, empty, and goes to the project's just before the
// editor ends: that's the one the next shows.
func TestNotesLeftEmptyOwnNotes(t *testing.T) {
	f, _ := diskNotes(t, "one\n", "")
	m := startOn(f)
	press(m, "tab")
	m = again(t, m, f)
	if m.cur != 1 {
		t.Fatal("A's own notes aren't shown")
	}
	press(m, "tab")
	if m = again(t, m, f); m.cur != 0 {
		t.Fatal("A's own notes are shown again")
	}
}

// A cursor file with no place in it is as none.
func TestNotesPlaceFileWithNoPlace(t *testing.T) {
	for _, text := range []string{"null", "{}", "", "[]", `{"shown":true}`} {
		f, _ := diskNotes(t, "one\ntwo", "")
		path := f.placeFile("project")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		m := startOn(f)
		press(m, "!")
		if got := m.tabs[0].text(); got != "one\ntwo\n!" {
			t.Errorf("with %q typed into %q, want it at the end", text, got)
		}
	}
}

// The cursor is kept while the editor runs too, as it may be killed.
func TestNotesPlaceKeptAsItRuns(t *testing.T) {
	f, _ := diskNotes(t, "one\ntwo", "")
	m := startOn(f)
	press(m, "up", "up", "end")
	m.Update(pollMsg{})
	if p := f.Place("project"); p == nil || p.Row != 0 || p.Col != 3 || !p.Shown {
		t.Fatalf("moved and not typed: kept %+v", p)
	}
	press(m, "X")
	m.Update(saveMsg{m.gen})
	if p := f.Place("project"); p == nil || p.Col != 4 || p.Line != "oneX" {
		t.Fatalf("typed: kept %+v", p)
	}
}

// A file that couldn't be read keeps the place it had.
func TestNotesPlaceOfAnUnreadFile(t *testing.T) {
	f, _ := diskNotes(t, "one\ntwo", "")
	m := startOn(f)
	press(m, "up", "up", "end")
	m.FlushNow()
	m = New(f, "project", "mine") // ends before it has read them
	press(m, "x")
	m.FlushNow()
	if p := f.Place("project"); p == nil || p.Row != 0 || p.Col != 3 {
		t.Fatalf("kept %+v, want the end of the first line", p)
	}
}

// Text that couldn't be saved is taken up by the next editor, with the
// cursor where it was in that.
func TestNotesPlaceInUnsavedText(t *testing.T) {
	m, f, _ := onDisk(t, "one\ntwo")
	press(m, "X")
	row, col := m.tabs[0].row, m.tabs[0].col
	f.writeErr = errors.New("the disk is full")
	m.FlushNow()
	f.writeErr = nil
	next := startOn(f)
	if n := next.tabs[0]; !strings.Contains(n.text(), "X") || n.row != row || n.col != col {
		t.Fatalf("%q with the cursor at %d,%d, want %d,%d", n.text(), n.row, n.col, row, col)
	}
}

// The notes changed before they were open again: the cursor goes to the text
// it was in, or failing that near it.
func TestNotesPlaceInChangedNotes(t *testing.T) {
	const plan = "# Plan\nbuy milk\n\n- [ ] \nring the bank\n- [ ] \nend"
	for _, c := range []struct {
		name     string
		row, col int
		now      string
		want     string // with ! typed at the cursor, or "call mum" on an empty last line
		was      string // plan when empty
	}{
		{"unchanged", 1, 3, plan, "# Plan\nbuy! milk\n\n- [ ] \nring the bank\n- [ ] \nend", ""},
		{"lines added above", 1, 3, "x\ny\n" + plan, "x\ny\n# Plan\nbuy! milk\n\n- [ ] \nring the bank\n- [ ] \nend", ""},
		{"lines added below", 6, 3, plan + "\nmore", plan + "!\nmore", ""},
		{"the second of two the same", 5, 6, "- [ ] \n" + plan, "- [ ] \n# Plan\nbuy milk\n\n- [ ] \nring the bank\n- [ ] !\nend", ""},
		{"on an empty line", 2, 0, "\n\n" + plan, "\n\n# Plan\nbuy milk\n!\n- [ ] \nring the bank\n- [ ] \nend", ""},
		{"its line added to at the front", 1, 3, "# Plan\nplease buy milk\n\nend", "# Plan\nplease buy! milk\n\nend", ""},
		{"its line added to at the end", 1, 8, "# Plan\nbuy milk and eggs\n\nend", "# Plan\nbuy milk! and eggs\n\nend", ""},
		{"its line changed, and moved", 1, 8, "x\n# Plan\nget bread\n\nend", "x\n# Plan\nget bread!\n\nend", ""},
		{"its line gone", 4, 4, "# Plan\nbuy milk\n\n- [ ] \n- [ ] \nend", "# Plan\nbuy milk\n\n- [ ] \n- [ ] !\nend", ""},
		{"all shorter", 6, 3, "a\nbc", "a\nbc!", ""},
		{"all gone", 6, 3, "", "!", ""},
		// A left off at the end, on an empty line (col -1).
		{"at the end, one line added", 0, -1, "- milk\n- done X\n", "- milk\n- done X\ncall mum", "- milk\n"},
		{"at the end, three lines added", 0, -1, "- milk\n- a\n\n- b\n", "- milk\n- a\n\n- b\ncall mum", "- milk\n"},
		{"at the end, three added with no break", 0, -1, "- milk\n- a\n- b\n- c", "- milk\n- a\n- b\n- c\ncall mum", "- milk\n"},
		{"at the end, nothing added", 0, -1, "- milk\n", "- milk\ncall mum", "- milk\n"},
		{"left empty", 0, -1, "# Plan\n- x", "# Plan\n- x\ncall mum", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			was, typed := plan, "!"
			if c.was != "" || c.col < 0 {
				was, typed = c.was, "call mum"
			}
			f, dir := diskNotes(t, was, "")
			m := startOn(f)
			if c.col >= 0 {
				m.tabs[0].row, m.tabs[0].col = c.row, c.col
			}
			m.FlushNow()
			put(t, dir, "notes.md", c.now)
			m = startOn(f)
			press(m, typed)
			if got := m.tabs[0].text(); got != c.want {
				t.Fatalf("typed into %q, want %q", got, c.want)
			}
		})
	}
}

// A new build of the editor shows just what the old one did, the text and
// the cursor, scrolled the same, in either note.
func TestSwapKeepsThePlace(t *testing.T) {
	long := strings.Repeat("a line that goes on for longer than the window is wide, so it is on two rows of it\n", 40)
	for name, do := range map[string]func(*Model){
		"as it opens": func(*Model) {},
		"typed in":    func(m *Model) { press(m, "up", "up", "!") },
		"scrolled away from the cursor": func(m *Model) {
			for range 5 {
				m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
			}
		},
		"in the user's own": func(m *Model) { press(m, "tab", "up", "?") },
	} {
		f, _ := diskNotes(t, long, long)
		m := startOn(f)
		do(m)
		m.save()
		at, ok := m.carry()
		if !ok {
			t.Fatalf("%s: it isn't free to be swapped", name)
		}
		if err := m.FlushNow(); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(at)
		if err != nil {
			t.Fatal(err)
		}
		var s scrolled
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		next := New(f, "project", "mine")
		next.resume(s)
		next.Update(tea.WindowSizeMsg{Width: 80, Height: 10}) // before the notes are read
		next.Update(next.read()())
		was, now := m.View(), next.View()
		if ansi.Strip(now.Content) != ansi.Strip(was.Content) {
			t.Errorf("%s: it shows\n%s\nand showed\n%s", name, ansi.Strip(now.Content), ansi.Strip(was.Content))
		}
		if (now.Cursor == nil) != (was.Cursor == nil) || now.Cursor != nil && now.Cursor.Position != was.Cursor.Position {
			t.Errorf("%s: the cursor is at %+v, was at %+v", name, now.Cursor, was.Cursor)
		}
	}
}

// The editor isn't swapped while there's text that is only in it.
func TestNoSwapWhileTheTextIsntSaved(t *testing.T) {
	free := func(m *Model) bool { _, ok := m.carry(); return ok }
	f, _ := diskNotes(t, "one", "a")
	if free(New(f, "project", "mine")) {
		t.Error("free before the notes are read")
	}
	m := startOn(f)
	if !free(m) {
		t.Fatal("it isn't free as it opens")
	}
	press(m, "x")
	if free(m) {
		t.Error("free with text not saved")
	}
	m.save()
	if !free(m) {
		t.Error("it isn't free once that's saved")
	}
	m.tabs[1].err = "can't read the notes"
	if free(m) {
		t.Error("free with a note that can't be read")
	}
}
