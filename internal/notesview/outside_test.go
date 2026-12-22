package notesview

// These tests are about the cursor when something else changes the notes
// while they're open.

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func add(t *testing.T, dir, text string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "notes.md"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, "notes.md", string(b)+text)
}

// A is on an empty last line and lines are added: what they type next is on
// a line of its own after them.
func TestNotesLinesAddedUnderTheCursor(t *testing.T) {
	for _, c := range []struct {
		name, text string
		keys       []string // before the lines come
		added      []string
		want       string
	}{
		{"one", "- milk\n", nil, []string{"- done X\n"}, "- milk\n- done X\ncall mum"},
		{"to empty notes", "", nil, []string{"- done X\n"}, "- done X\ncall mum"},
		{"twice, with no break at the end at first", "- milk", nil, []string{"\n- done X\n", "- done Y\n"}, "- milk\n- done X\n- done Y\ncall mum"},
		{"with no break at the end", "- milk\n", nil, []string{"- done X"}, "- milk\n- done X\ncall mum"},
		{"as A's text waits to be saved", "- milk\n", []string{"eggs", "enter"}, []string{"- done X\n"}, "- milk\neggs\n- done X\ncall mum"},
		{"after A's text was saved", "- milk\n", []string{"eggs", "enter", "save"}, []string{"- done X\n"}, "- milk\neggs\n- done X\ncall mum"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, dir := diskNotes(t, c.text, "")
			m := startOn(f)
			for _, k := range c.keys {
				if k == "save" {
					m.Update(saveMsg{m.gen})
					continue
				}
				press(m, k)
			}
			for _, text := range c.added {
				add(t, dir, text)
				m.Update(saveMsg{m.gen})
				m.Update(pollMsg{})
			}
			press(m, "call mum")
			m.FlushNow()
			if got := folder(t, dir); got["notes.md"] != c.want || len(got) != 2 {
				t.Fatalf("the folder has %q, want notes.md with %q", got, c.want)
			}
		})
	}
}

// Lines added below the cursor don't scroll the notes while it's on screen.
func TestNotesLinesAddedDontScroll(t *testing.T) {
	f, dir := diskNotes(t, strings.Repeat("line\n", 20), "")
	m := startOn(f) // 8 rows of notes
	press(m, "up", "up", "up")
	top := m.tabs[0].top
	add(t, dir, "more\nmore\n")
	m.Update(pollMsg{})
	if m.tabs[0].top != top {
		t.Fatalf("scrolled from row %d to %d", top, m.tabs[0].top)
	}
	short, dir := diskNotes(t, "one\n", "")
	m = startOn(short)
	add(t, dir, "two\n")
	m.Update(pollMsg{})
	if got := cursor(t, m); m.tabs[0].top != 0 || got != [2]int{0, 3} {
		t.Fatalf("top row %d, the cursor at %v", m.tabs[0].top, got)
	}
}

// Lines come from outside at random as A types at the end: none of them is
// joined by A's words, and the file changes only as either writes it.
func TestNotesOutsideChangesAtRandom(t *testing.T) {
	whole := regexp.MustCompile(`^(a\d+ )*$|^c\d+$`)
	for seed := range int64(60) {
		r := rand.New(rand.NewSource(seed))
		f, dir := diskNotes(t, []string{"", "c0", "c0\n", "c0\n\nc0\n"}[r.Intn(4)], "")
		path := filepath.Join(dir, "notes.md")
		m := startOn(f)
		var log []string
		step := func(s string) { log = append(log, s) }
		for i := 1; i < 30; i++ {
			n := m.tabs[0]
			switch r.Intn(5) {
			case 0:
				step("type")
				press(m, fmt.Sprintf("a%d ", i))
			case 1:
				step("enter")
				press(m, "enter")
			case 2:
				step("save")
				m.Update(saveMsg{m.gen})
			case 3:
				step("poll")
				m.Update(pollMsg{})
			case 4:
				b, _ := os.ReadFile(path)
				lines := strings.Split(string(b), "\n")
				at := len(lines) - 1
				if last := lines[at]; last != "" {
					at++
					lines = append(lines, "")
				}
				if n.place().AtEnd && !n.dirty {
					at = r.Intn(at + 1) // anywhere, as A is on no line of text
				}
				step(fmt.Sprintf("add c%d at %d", i, at))
				lines = append(lines[:at:at], append([]string{fmt.Sprintf("c%d", i)}, lines[at:]...)...)
				now := strings.Join(lines, "\n")
				if r.Intn(2) == 0 {
					now = strings.TrimSuffix(now, "\n")
				}
				put(t, dir, "notes.md", now)
				dirty := n.dirty
				m.Update(pollMsg{})
				if b, _ := os.ReadFile(path); !dirty && string(b) != now {
					t.Fatalf("seed %d: the file was %q and is %q: %q", seed, now, b, log)
				}
			}
		}
		m.FlushNow()
		b, _ := os.ReadFile(path)
		for _, l := range strings.Split(string(b), "\n") {
			if !whole.MatchString(l) {
				t.Fatalf("seed %d: line %q in %q: %q", seed, l, b, log)
			}
		}
	}
}

// Something else adds lines above the one A is in the middle of: what they
// type next is still in that line.
func TestNotesLinesAddedAboveTheCursor(t *testing.T) {
	f, dir := diskNotes(t, "alpha\nbravo\n", "")
	m := startOn(f)
	press(m, "up", "up", "up", "end", "!")
	m.Update(saveMsg{m.gen})
	put(t, dir, "notes.md", "# Claude\nnew line\nalpha!\nbravo\n")
	m.Update(pollMsg{})
	press(m, "?")
	m.FlushNow()
	if got, want := folder(t, dir)["notes.md"], "# Claude\nnew line\nalpha!?\nbravo\n"; got != want {
		t.Fatalf("notes.md has %q, want %q", got, want)
	}
}

// Lines added above the cursor, on the last line of notes with no newline at
// their end, leave it in that line.
func TestNotesLinesAddedAboveTheLastLine(t *testing.T) {
	f, dir := diskNotes(t, "alpha\nbravo", "")
	m := startOn(f)
	press(m, "up", "end")
	m.FlushNow()
	put(t, dir, "notes.md", "new\nalpha\nbravo")
	m.Update(pollMsg{})
	press(m, "XX")
	m.FlushNow()
	if got := folder(t, dir)["notes.md"]; got != "new\nalpha\nbravoXX" {
		t.Fatalf("notes.md is %q", got)
	}
}
