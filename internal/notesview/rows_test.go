package notesview

import (
	"strings"
	"testing"
)

// Up, down and the page keys go by row on the screen, through the rows of a
// line that's wrapped, and come back to the column they left through a
// shorter one.
func TestNotesMovesByRow(t *testing.T) {
	long := strings.Repeat("abcdefghij", 3) // three rows
	for _, c := range []struct {
		name, text string
		x, y       int // where the cursor starts
		keys       []string
		want       [2]int
	}{
		{"down in a wrapped line", long + "\nend", 4, 1, []string{"down"}, [2]int{4, 2}},
		{"down out of it", long + "\nend me", 4, 3, []string{"down"}, [2]int{4, 4}},
		{"up into its last row", long + "x\nend", 0, 5, []string{"up"}, [2]int{0, 4}},
		{"up in it", long, 7, 3, []string{"up", "up"}, [2]int{7, 1}},
		{"up at the top", long, 7, 1, []string{"up"}, [2]int{7, 1}},
		{"down at the bottom", long, 7, 3, []string{"down"}, [2]int{7, 3}},
		{"through a short line", "abcdef\nab\nabcdef", 5, 1, []string{"down", "down"}, [2]int{5, 3}},
		{"through an empty line and back", "abcdef\n\nabcdef", 5, 1, []string{"down", "down", "up", "up"}, [2]int{5, 1}},
		{"another key forgets the column", "abcdef\nab\nabcdef", 5, 1, []string{"down", "left", "down"}, [2]int{1, 3}},
		{"from the end of a full row", long + "\nend", 0, 1, []string{"end", "up"}, [2]int{0, 3}},
		{"down from the end of a full row", long + "\nend", 0, 1, []string{"end", "down"}, [2]int{0, 4}},
		{"a page down", long + "\n" + long + "\n" + long, 3, 1, []string{"pgdown"}, [2]int{3, 5}},
		{"a page down and up", long + "\n" + long + "\n" + long, 3, 2, []string{"pgdown", "pgup"}, [2]int{3, 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeFiles()
			f.text["project"] = c.text
			h := 12
			if strings.HasPrefix(c.name, "a page") {
				h = 7 // five rows of notes
			}
			m := editor(t, f, 10, h)
			click(m, c.x, c.y)
			press(m, c.keys...)
			if got := cursor(t, m); got != c.want {
				t.Fatalf("the cursor is at %v, want %v\n%s", got, c.want, plain(m))
			}
		})
	}
}

// Every row on the screen is reached by down, and by up, one press each.
func TestNotesDownReachesEveryRow(t *testing.T) {
	f := newFakeFiles()
	f.text["project"] = "one\n" + strings.Repeat("中", 13) + "\n\n" + strings.Repeat("y", 20) + "\n\tz" + strings.Repeat(family, 9)
	m := editor(t, f, 10, 30)
	n := m.tabs[0]
	all, _, _ := n.wrapped(10)
	at := func() int { _, cy, _ := n.wrapped(10); return cy }
	for i := range all {
		if at() != i {
			t.Fatalf("after %d downs the cursor is in row %d", i, at())
		}
		press(m, "down")
	}
	for i := len(all) - 1; i >= 0; i-- {
		if at() != i {
			t.Fatalf("going up the cursor is in row %d, want %d", at(), i)
		}
		press(m, "up")
	}
}
