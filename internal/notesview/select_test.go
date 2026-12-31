package notesview

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// selecting is an editor of text, w wide with five rows of notes, and what it
// has copied.
func selecting(t *testing.T, w int, text string) (*Model, *[]string) {
	t.Helper()
	f := newFakeFiles()
	f.text["project"] = text
	m := editor(t, f, w, 7)
	var copied []string
	m.copy = func(s string) error { copied = append(copied, s); return nil }
	return m, &copied
}

func dragTo(m *Model, x, y int) {
	m.Update(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// drag presses at x, y, drags to x2, y2 and lets go, doing what comes of it.
func drag(m *Model, x, y, x2, y2 int) {
	click(m, x, y)
	dragTo(m, x2, y2)
	letGo(m, x2, y2)
}

func letGo(m *Model, x, y int) {
	if _, cmd := m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}); cmd != nil {
		m.Update(cmd())
	}
}

// A drag selects what's between the press and the pointer, both ways, and
// letting go copies it as it's in the notes: a wrapped line is one line.
func TestNotesDragCopies(t *testing.T) {
	long := strings.Repeat("abcdefghij", 3)
	for _, c := range []struct {
		name, text     string
		x, y, x2, y2   int
		want, reversed string // the text copied, and what's drawn as selected
	}{
		{"along a line", "hello you", 0, 1, 4, 1, "hello", "hello"},
		{"backwards", "hello you", 4, 1, 0, 1, "hello", "hello"},
		{"over lines", "one\ntwo\nthree", 1, 1, 1, 3, "ne\ntwo\nth", "ne two th"},
		{"up over lines", "one\ntwo\nthree", 1, 3, 1, 1, "ne\ntwo\nth", "ne two th"},
		{"in a wrapped line", long, 5, 1, 4, 3, "fghij" + "abcdefghij" + "abcde", "fghijabcdefghijabcde"},
		{"past the end of a line", "one\ntwo", 1, 1, 9, 1, "ne", "ne"},
		{"to under the text", "one\ntwo", 1, 1, 5, 5, "ne\ntwo", "ne two"},
		{"onto an empty line", "one\n\ntwo", 0, 1, 0, 2, "one\n", "one "},
		{"something wide", "a✅b", 1, 1, 2, 1, "✅", "✅"},
		{"into something wide", "a" + family + "b", 0, 1, 1, 1, "a" + family, "a" + family},
		{"a wide row's blank last cell", strings.Repeat("中", 6) + "b", 0, 1, 10, 1, strings.Repeat("中", 5), strings.Repeat("中", 5)},
		{"Windows notes", "one\r\ntwo", 0, 1, 2, 2, "one\ntwo", "one two"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := 10
			if c.x2 == w {
				w++ // so a wide character doesn't fit in the last cell
			}
			m, copied := selecting(t, w, c.text)
			drag(m, c.x, c.y, c.x2, c.y2)
			if len(*copied) != 1 || (*copied)[0] != c.want {
				t.Fatalf("copied %q, want %q", *copied, c.want)
			}
			if got := reversed(m); strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(c.reversed, " ", "") {
				t.Errorf("drawn as selected: %q, want %q", got, c.reversed)
			}
			if got := m.tabs[0].text(); got != c.text {
				t.Errorf("the notes are now %q", got)
			}
			if !strings.Contains(footer(m), "copied") {
				t.Errorf("the footer has %q", footer(m))
			}
		})
	}
}

// reversed is what View draws reversed in the notes.
func reversed(m *Model) string {
	lines := strings.Split(m.View().Content, "\n")
	var out strings.Builder
	for _, l := range lines[1 : len(lines)-1] {
		for i, part := range strings.Split(l, "\x1b[7m") {
			if i > 0 {
				text, _, _ := strings.Cut(part, "\x1b[")
				out.WriteString(text)
			}
		}
	}
	return ansi.Strip(out.String())
}

// A click selects nothing and copies nothing, and takes a selection away.
func TestNotesClickSelectsNothing(t *testing.T) {
	m, copied := selecting(t, 10, "hello you")
	drag(m, 0, 1, 4, 1)
	click(m, 2, 1)
	letGo(m, 2, 1)
	if len(*copied) != 1 || reversed(m) != "" {
		t.Fatalf("copied %q, %q is selected", *copied, reversed(m))
	}
	click(m, 2, 1)
	dragTo(m, 2, 1) // the hand shook in the same place
	letGo(m, 2, 1)
	if len(*copied) != 1 {
		t.Fatalf("copied %q", *copied)
	}
}

// Backspace and delete take the selected text out. Typing leaves it, as a
// drag is how the user copies and there's no undo.
func TestNotesKeysOnASelection(t *testing.T) {
	for key, want := range map[string]string{
		"backspace": "oree", "delete": "oree", "x": "one\ntwo\nthxree", "enter": "one\ntwo\nth\nree", "left": "one\ntwo\nthree",
	} {
		t.Run(key, func(t *testing.T) {
			m, _ := selecting(t, 10, "one\ntwo\nthree")
			drag(m, 1, 1, 1, 3)
			press(m, key)
			if got := m.tabs[0].text(); got != want || reversed(m) != "" {
				t.Fatalf("the notes are %q, want %q, with %q selected", got, want, reversed(m))
			}
			if m.tabs[0].dirty != (key != "left") {
				t.Fatalf("dirty is %v", m.tabs[0].dirty)
			}
			if n := m.tabs[0]; len(n.lines) != len(n.crlf) {
				t.Fatalf("%d lines with %d breaks", len(n.lines), len(n.crlf))
			}
		})
	}
	m, _ := selecting(t, 10, "one\ntwo")
	drag(m, 0, 1, 2, 1)
	m.Update(tea.PasteMsg{Content: "!"})
	if got := m.tabs[0].text(); got != "one!\ntwo" || reversed(m) != "" {
		t.Fatalf("pasted over a selection: %q", got)
	}
}

// A drag past the top or the bottom scrolls, so more than a screen can be
// selected.
func TestNotesDragScrolls(t *testing.T) {
	m, copied := selecting(t, 10, "1\n2\n3\n4\n5\n6\n7\n8")
	click(m, 0, 1)
	dragTo(m, 0, 6) // the footer
	for range 9 {
		m.Update(edgeMsg{})
	}
	letGo(m, 0, 6)
	if got := (*copied)[0]; got != "1\n2\n3\n4\n5\n6\n7\n8" {
		t.Fatalf("copied %q", got)
	}
	click(m, 0, 5)
	dragTo(m, 0, 0)
	for range 9 {
		m.Update(edgeMsg{})
	}
	letGo(m, 0, 0)
	if got := (*copied)[1]; got != "1\n2\n3\n4\n5\n6\n7\n8" {
		t.Fatalf("copied %q", got)
	}
}

// The file changes elsewhere: what was selected may have gone, so nothing is.
func TestNotesSelectionGoesWithItsText(t *testing.T) {
	f := newFakeFiles()
	f.text["project"] = "one\ntwo\nthree"
	m := editor(t, f, 10, 7)
	m.copy = func(string) error { return nil }
	drag(m, 1, 1, 1, 3)
	f.text["project"] = "new"
	m.Update(pollMsg{})
	if got := reversed(m); got != "" {
		t.Fatalf("%q is selected", got)
	}
	press(m, "backspace")
	if got := m.tabs[0].text(); len(got) != 2 {
		t.Fatalf("backspace left %q", got)
	}
	// As a drag is under way, too.
	click(m, 0, 1)
	f.text["project"] = ""
	m.Update(pollMsg{})
	dragTo(m, 1, 1)
	letGo(m, 1, 1)
}

// Ctrl+c with text selected copies it, and doesn't end the editor.
func TestNotesCtrlCCopies(t *testing.T) {
	m, copied := selecting(t, 10, "hello you")
	drag(m, 0, 1, 4, 1)
	m.Update(press(m, "ctrl+c")())
	if len(*copied) != 2 || reversed(m) != "hello" {
		t.Fatalf("copied %q, with %q selected", *copied, reversed(m))
	}
	press(m, "left")
	if _, quit := press(m, "ctrl+c")().(tea.QuitMsg); !quit {
		t.Fatal("ctrl+c with nothing selected doesn't end it")
	}
}

// The footer says when the clipboard can't be written.
func TestNotesCopyFails(t *testing.T) {
	m, _ := selecting(t, 80, "hello")
	m.copy = func(string) error { return errors.New("pbcopy broke") }
	drag(m, 0, 1, 4, 1)
	if got := footer(m); !strings.Contains(got, "couldn't copy: pbcopy broke") {
		t.Fatalf("the footer has %q", got)
	}
}

// The text stays where it is under the pointer from the press until the
// button is let go, whatever row the cursor was adding or leaving blank.
func TestNotesDragHoldsTheTextStill(t *testing.T) {
	t.Run("the cursor was after a full row", func(t *testing.T) {
		m, copied := selecting(t, 10, "abcdefghij\nsecond\nthird\nfourth")
		press(m, "end")
		drag(m, 0, 3, 5, 3)
		if (*copied)[0] != "second" {
			t.Fatalf("copied %q", *copied)
		}
	})
	t.Run("it goes to the end of one", func(t *testing.T) {
		m, copied := selecting(t, 10, "abcdefghij\nsecond\nthird\nfourth")
		click(m, 0, 1)
		dragTo(m, 9, 1)
		dragTo(m, 5, 2)
		letGo(m, 5, 2)
		if (*copied)[0] != "abcdefghij\nsecond" {
			t.Fatalf("copied %q", *copied)
		}
	})
	t.Run("lines were taken out at the end", func(t *testing.T) {
		var text []string
		for i := range 30 {
			text = append(text, fmt.Sprintf("line%02d", i))
		}
		m, copied := selecting(t, 20, strings.Join(text, "\n"))
		press(m, "pgdown", "pgdown", "pgdown", "pgdown", "pgdown", "pgdown", "end")
		for range 14 {
			press(m, "backspace")
		}
		if r := rows(m); strings.TrimSpace(r[1]) == "" || strings.TrimSpace(r[5]) == "" {
			t.Fatalf("there's room under the notes with more above:\n%s", plain(m))
		}
		want := strings.TrimSpace(rows(m)[2])
		click(m, 0, 2)
		dragTo(m, 1, 2)
		dragTo(m, 5, 2)
		letGo(m, 5, 2)
		if (*copied)[0] != want {
			t.Fatalf("copied %q, want %q", *copied, want)
		}
	})
}
