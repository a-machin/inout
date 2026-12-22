package notesview

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/vt"
)

const (
	family = "👨‍👩‍👧‍👦" // four emoji with joiners between, drawn as one
	flag   = "🇬🇧"      // two characters, drawn as one
	heart  = "❤️"      // a heart and the selector that makes it an emoji
	acute  = "é"      // an e and the accent drawn over it
)

func wideEditor(t *testing.T, w int, text string) *Model {
	t.Helper()
	f := newFakeFiles()
	f.text["project"] = text
	return editor(t, f, w, 12)
}

// cursor is the screen column and row the cursor is drawn at.
func cursor(t *testing.T, m *Model) [2]int {
	t.Helper()
	c := m.View().Cursor
	if c == nil {
		t.Fatal("no cursor on the screen")
	}
	return [2]int{c.X, c.Y}
}

// A click puts the cursor on the character drawn there, and what's typed
// next goes before that character.
func TestNotesClickByColumn(t *testing.T) {
	for _, c := range []struct {
		name, text string
		x, y       int
		want       string // after typing "!"
		at         [2]int // the cursor before it
	}{
		{"past emoji", "✅✅ab", 4, 1, "✅✅!ab", [2]int{4, 1}},
		{"second half of an emoji", "✅✅ab", 3, 1, "✅!✅ab", [2]int{2, 1}},
		{"second half of a Chinese character", "中文", 1, 1, "!中文", [2]int{0, 1}},
		{"past a family", family + "ab", 2, 1, family + "!ab", [2]int{2, 1}},
		{"second half of a family", "a" + family + "b", 2, 1, "a!" + family + "b", [2]int{1, 1}},
		{"past a flag", flag + flag + "b", 4, 1, flag + flag + "!b", [2]int{4, 1}},
		{"past a heart", heart + "b", 2, 1, heart + "!b", [2]int{2, 1}},
		{"past an accent", acute + acute + "b", 2, 1, acute + acute + "!b", [2]int{2, 1}},
		{"on an accented letter", "a" + acute + "b", 1, 1, "a!" + acute + "b", [2]int{1, 1}},
		{"past a tab", "a\tb", 8, 1, "a\t!b", [2]int{8, 1}},
		{"in a tab's gap", "a\tb", 5, 1, "a!\tb", [2]int{1, 1}},
		{"past the end", "✅", 9, 1, "✅!", [2]int{2, 1}},
		{"on a second row", strings.Repeat("中", 12), 2, 2, strings.Repeat("中", 11) + "!中", [2]int{2, 2}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := wideEditor(t, 20, c.text)
			click(m, c.x, c.y)
			if got := cursor(t, m); got != c.at {
				t.Errorf("the cursor is at %v, want %v", got, c.at)
			}
			press(m, "!")
			if got := m.tabs[0].text(); got != c.want {
				t.Errorf("typed after the click: %q, want %q", got, c.want)
			}
		})
	}
}

// A line is wrapped where the next character doesn't fit, and one two
// columns wide isn't split between rows.
func TestNotesWrapsByColumn(t *testing.T) {
	for _, c := range []struct {
		name, text string
		w          int
		want       []string
	}{
		{"fifteen Chinese characters", strings.Repeat("中", 15), 20, []string{strings.Repeat("中", 10), strings.Repeat("中", 5)}},
		{"no room for the second half", "abc中文", 4, []string{"abc", "中文"}},
		{"families", strings.Repeat(family, 3), 4, []string{family + family, family}},
		{"flags", strings.Repeat(flag, 3), 4, []string{flag + flag, flag}},
		{"accents", strings.Repeat(acute, 5), 4, []string{strings.Repeat(acute, 4), acute}},
		{"a tab", "a\tb", 20, []string{"a       b"}},
		{"a tab at the end of a row", "abcdefghi\tb", 12, []string{"abcdefghi   ", "b"}},
		{"an escape in the file", "a\x1b[31mb", 20, []string{"a␛[31mb"}},
		{"a one-character escape in the file", "a\u009b31mb", 20, []string{"a␛31mb"}},
		{"the other one-character controls", "\u0080a\u0085\u0090b\u009f", 20, []string{"�a��b�"}},
		{"a control after an accent", acute + "\u009bx", 20, []string{acute + "␛x"}},
		{"a character past the controls", "a\u00a0b", 20, []string{"a\u00a0b"}},
		{"a character wider than the notes", "中", 1, []string{" "}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := wideEditor(t, c.w, c.text)
			got, _, _ := m.tabs[0].wrapped(c.w)
			if strings.Join(got, "|") != strings.Join(c.want, "|") {
				t.Errorf("rows %q, want %q", got, c.want)
			}
			if m.tabs[0].text() != c.text {
				t.Errorf("the text itself is now %q", m.tabs[0].text())
			}
		})
	}
}

// A full row of wide characters puts a cursor at its end on the next one.
func TestNotesCursorAfterAFullWideRow(t *testing.T) {
	m := wideEditor(t, 20, strings.Repeat("中", 10)+"\nunder")
	press(m, "end")
	if got := cursor(t, m); got != [2]int{0, 2} {
		t.Fatalf("the cursor is at %v, want 0,2", got)
	}
	if r := rows(m); !strings.HasPrefix(r[3], "under") {
		t.Fatalf("the next line isn't below the cursor's row: %q", r)
	}
	press(m, "left")
	if got := cursor(t, m); got != [2]int{18, 1} {
		t.Fatalf("after left the cursor is at %v, want 18,1", got)
	}
}

// Up and down keep the cursor's column on the screen, through a row where it's
// in the middle of something wide.
func TestNotesUpAndDownByColumn(t *testing.T) {
	m := wideEditor(t, 20, "abcdef\n✅✅ab\n\tx\n"+acute+acute+acute)
	click(m, 4, 1)
	for i, want := range [][2]int{{4, 2}, {0, 3}, {3, 4}} { // in the tab's gap is on the tab
		press(m, "down")
		if got := cursor(t, m); got != want {
			t.Fatalf("down %d put the cursor at %v, want %v", i+1, got, want)
		}
	}
	click(m, 2, 4)
	press(m, "up", "up")
	if got := cursor(t, m); got != [2]int{2, 2} {
		t.Fatalf("up twice put the cursor at %v, want 2,2", got)
	}
	click(m, 3, 1) // over the second half of the second emoji
	press(m, "down")
	if got := cursor(t, m); got != [2]int{2, 2} {
		t.Fatalf("down to a wide character put the cursor at %v, want 2,2", got)
	}
}

// Left, right, backspace and delete take what's drawn as one character as one.
func TestNotesEditsWholeCharacters(t *testing.T) {
	for _, c := range []string{family, flag, heart, acute, "中", "\t"} {
		m := wideEditor(t, 20, "a"+c+"b")
		press(m, "right", "right", "!")
		if got := m.tabs[0].text(); got != "a"+c+"!b" {
			t.Errorf("right over %q, then typed: %q", c, got)
		}
		press(m, "backspace", "left", "!")
		if got := m.tabs[0].text(); got != "a!"+c+"b" {
			t.Errorf("left over %q, then typed: %q", c, got)
		}
		press(m, "delete")
		if got := m.tabs[0].text(); got != "a!b" {
			t.Errorf("delete on %q: %q", c, got)
		}
		m = wideEditor(t, 20, "a"+c+"b")
		press(m, "right", "right", "backspace")
		if got := m.tabs[0].text(); got != "ab" {
			t.Errorf("backspace after %q: %q", c, got)
		}
	}
}

// screen is a terminal like the one a tab runs in. It takes a line feed to
// start a new line, as a pty does it.
type screen struct {
	mu sync.Mutex
	*vt.Emulator
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.Emulator.Write(bytes.ReplaceAll(p, []byte("\n"), []byte("\r\n")))
	return len(p), err
}

// look gives the first rows of the screen and where its cursor is.
func (s *screen) look(n int) (string, [2]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for y := 1; y <= n; y++ {
		var row strings.Builder
		for x := 0; x < s.Width(); x++ {
			if c := s.CellAt(x, y); c != nil {
				row.WriteString(c.Content)
			}
		}
		out = append(out, strings.TrimRight(row.String(), " "))
	}
	p := s.CursorPosition()
	return strings.Join(out, "|"), [2]int{p.X, p.Y}
}

// The terminal a tab runs in draws the text and the cursor where the editor
// takes them to be, with joined emoji too.
func TestNotesDrawnAsMeasured(t *testing.T) {
	s := &screen{Emulator: vt.NewEmulator(20, 8)}
	in, typed := io.Pipe()
	defer typed.Close()
	go io.Copy(typed, s.Emulator) // its answers to what the program asks
	f := newFakeFiles()
	f.text["project"] = family + heart + flag + acute + "ab\nzz\tb\n" + strings.Repeat(family, 10)
	m := New(f, "project", "mine")
	p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(s),
		tea.WithWindowSize(20, 8), tea.WithEnvironment([]string{"TERM=xterm-256color"}), tea.WithoutSignals())
	done := make(chan error, 1)
	go func() { done <- runProgram(p, m) }()
	defer func() { p.Quit(); <-done }()
	wait := func(step, rows string, at [2]int) {
		t.Helper()
		rows += "|" + strings.Repeat(family, 10) // a full row
		var gotRows string
		var gotAt [2]int
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
			if gotRows, gotAt = s.look(3); gotRows == rows && gotAt == at {
				return
			}
		}
		t.Fatalf("%s: drawn %q with the cursor at %v, want %q at %v", step, gotRows, gotAt, rows, at)
	}
	first := family + heart + flag + acute
	wait("opened", first+"ab|zz      b", [2]int{0, 1})
	p.Send(tea.MouseClickMsg{X: 7, Y: 1, Button: tea.MouseLeft})
	wait("clicked on a", first+"ab|zz      b", [2]int{7, 1})
	p.Send(tea.KeyPressMsg{Code: '!', Text: "!"})
	wait("typed", first+"!ab|zz      b", [2]int{8, 1})
	p.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	wait("down", first+"!ab|zz      b", [2]int{8, 2})
	for range 5 {
		p.Send(tea.KeyPressMsg{Code: tea.KeyLeft})
	}
	wait("left to the line before", first+"!ab|zz      b", [2]int{9, 1})
}
