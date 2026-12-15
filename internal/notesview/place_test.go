package notesview

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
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
	press(m, "!", "tab", "?")
	if p, own := m.tabs[0].text(), m.tabs[1].text(); p != "one\ntwo!" || own != "a?" {
		t.Fatalf("typed into %q and %q, want it at the ends", p, own)
	}
}

// A is in the middle of a sentence in each of the notes as the editor ends.
// The next has both cursors there and shows the same one.
func TestNotesNextEditorGoesOn(t *testing.T) {
	f, _ := diskNotes(t, "one\ntwo\nthree", "a\nb")
	m := startOn(f)
	press(m, "up", "left", "X", "tab", "up", "Y")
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
		press(m, "tab", "up", "Y")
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
			want = [2]string{"one\ntwoZ", "aY\nb"}
		}
		if got := [2]string{m.tabs[0].text(), m.tabs[1].text()}; got != want {
			t.Fatalf("picked %v: typed into %q, want %q", picks, got, want)
		}
	}
}

// The cursor is kept while the editor runs too, as it may be killed.
func TestNotesPlaceKeptAsItRuns(t *testing.T) {
	f, _ := diskNotes(t, "one\ntwo", "")
	m := startOn(f)
	press(m, "up")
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
	press(m, "up")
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
	const was = "# Plan\nbuy milk\n\n- [ ] \nring the bank\n- [ ] \nend"
	for _, c := range []struct {
		name     string
		row, col int
		now      string
		want     string // with ! typed at the cursor
	}{
		{"unchanged", 1, 3, was, "# Plan\nbuy! milk\n\n- [ ] \nring the bank\n- [ ] \nend"},
		{"lines added above", 1, 3, "x\ny\n" + was, "x\ny\n# Plan\nbuy! milk\n\n- [ ] \nring the bank\n- [ ] \nend"},
		{"lines added below", 6, 3, was + "\nmore", was + "!\nmore"},
		{"the second of two the same", 5, 6, "- [ ] \n" + was, "- [ ] \n# Plan\nbuy milk\n\n- [ ] \nring the bank\n- [ ] !\nend"},
		{"on an empty line", 2, 0, "\n\n" + was, "\n\n# Plan\nbuy milk\n!\n- [ ] \nring the bank\n- [ ] \nend"},
		{"its line added to at the front", 1, 3, "# Plan\nplease buy milk\n\nend", "# Plan\nplease buy! milk\n\nend"},
		{"its line added to at the end", 1, 8, "# Plan\nbuy milk and eggs\n\nend", "# Plan\nbuy milk! and eggs\n\nend"},
		{"its line changed, and moved", 1, 8, "x\n# Plan\nget bread\n\nend", "x\n# Plan\nget bread!\n\nend"},
		{"its line gone", 4, 4, "# Plan\nbuy milk\n\n- [ ] \n- [ ] \nend", "# Plan\nbuy milk\n\n- [ ] \n- [ ] !\nend"},
		{"all shorter", 6, 3, "a\nbc", "a\nbc!"},
		{"all gone", 6, 3, "", "!"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, dir := diskNotes(t, was, "")
			m := startOn(f)
			m.tabs[0].row, m.tabs[0].col = c.row, c.col
			m.FlushNow()
			put(t, dir, "notes.md", c.now)
			m = startOn(f)
			press(m, "!")
			if got := m.tabs[0].text(); got != c.want {
				t.Fatalf("typed into %q, want %q", got, c.want)
			}
		})
	}
}
