package app

import (
	"fmt"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// projectRows is the project float's column as the design draws it.
func projectRows() []floatRow {
	return []floatRow{
		{Key: "harness", N: 1, Mark: "✳", Title: "Project harness", Hint: "^⇧s"},
		{Key: "notes", N: 2, Mark: "✎", Title: "Notes", Hint: "^⇧e"},
		{Key: "forum", N: 3, Mark: "#", Title: "Forum", Hint: "^bf"},
		{Key: "board", N: 4, Mark: "☐", Title: "Board", Hint: "^bB"},
		{},
		{Title: "SHELLS"},
		{Key: "s1", N: 5, Mark: "⌗", Title: "zsh"},
		{Key: "s2", N: 6, Mark: "●", Title: "npm run dev", Waiting: true},
		{Key: "p1", N: 7, Mark: "📌", Title: "TypeError: cannot read properties"},
		{New: true},
	}
}

// manyRows is n shells then + New shell.
func manyRows(n int) []floatRow {
	var rows []floatRow
	for i := range n {
		rows = append(rows, floatRow{Key: fmt.Sprint("s", i), Mark: "⌗", Title: fmt.Sprint("shell ", i)})
	}
	return append(rows, floatRow{New: true})
}

func plainRows(rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = ansi.Strip(r)
	}
	return out
}

func TestFloatFrame(t *testing.T) {
	for window, want := range map[Rect]Rect{
		{W: 200, H: 50}:             {X: 16, Y: 4, W: 168, H: 42},
		{W: 130, H: 40}:             {X: 10, Y: 3, W: 110, H: 34},
		{W: 120, H: 40}:             {X: 9, Y: 3, W: 102, H: 34},
		{W: 100, H: 30}:             {X: 5, Y: 2, W: 90, H: 26},
		{W: 80, H: 24}:              {X: 2, Y: 1, W: 76, H: 22},
		{W: 60, H: 10}:              {X: 2, Y: 1, W: 56, H: 8},
		{X: 3, Y: 2, W: 200, H: 50}: {X: 19, Y: 6, W: 168, H: 42},
	} {
		if got := FloatFrame(window); got != want {
			t.Errorf("FloatFrame(%+v) = %+v, want %+v", window, got, want)
		}
	}
}

// At every width the two sides are the same, no size is below 0, and a
// narrower window never has a wider margin.
func TestFloatFrameMargins(t *testing.T) {
	was := 0
	for w := range 300 {
		r := FloatFrame(Rect{W: w, H: w})
		if r.W < 0 || r.H < 0 {
			t.Errorf("at %d by %d the frame is %+v", w, w, r)
		}
		if w >= 4 && (r.X < 2 || r.Y < 1 || r.X*2+r.W != w || r.Y*2+r.H != w) {
			t.Errorf("at %d by %d the window doesn't show evenly round %+v", w, w, r)
		}
		if r.X < was {
			t.Errorf("the margin is %d at %d columns and %d at %d", was, w-1, r.X, w)
		}
		was = r.X
	}
}

// The column is narrow when the full one and its line would leave the tab
// under 70.
func TestFloatColumn(t *testing.T) {
	for inner, want := range map[int]int{166: 28, 99: 28, 98: 5, 74: 5, 22: 5} {
		if got := floatColumn(inner); got != want {
			t.Errorf("floatColumn(%d) = %d, want %d", inner, got, want)
		}
	}
}

func TestDrawFloatRows(t *testing.T) {
	m := start(t, testSettings(t), 120, 32, threeTabs).m
	for w, want := range map[int][]string{
		floatColW: {
			" 1 ✳ Project harness    ^⇧s ",
			" 2 ✎ Notes              ^⇧e ",
			" 3 # Forum              ^bf ",
			" 4 ☐ Board              ^bB ",
			"                            ",
			" SHELLS                     ",
			" 5 ⌗ zsh                    ",
			" 6 ● npm run dev            ",
			" 7 📌 TypeError: cannot re… ",
			" + New shell                ",
			"                            ",
			"                            ",
		},
		floatColNarrow: {
			" 1 ✳ ", " 2 ✎ ", " 3 # ", " 4 ☐ ", "     ", "     ", " 5 ⌗ ", " 6 ● ", " 7 📌", " +   ", "     ", "     ",
		},
	} {
		got := plainRows(m.drawFloatRows(projectRows(), "forum", 0, w, 12))
		if g, want := strings.Join(got, "|\n"), strings.Join(want, "|\n"); g != want {
			t.Errorf("%d wide:\n%s|\nwant\n%s|", w, g, want)
		}
	}
}

// Names are measured in cells: a wide character that would cross the edge, or
// the key at the right, goes.
func TestDrawFloatRowsWideNames(t *testing.T) {
	m := start(t, testSettings(t), 120, 32, threeTabs).m
	rows := []floatRow{
		{Key: "a", N: 1, Mark: "⌗", Title: strings.Repeat("日本語", 6)},
		{Key: "b", N: 2, Mark: "📌", Title: strings.Repeat("日本語", 6)},
		{Key: "c", N: 3, Mark: "✳", Title: strings.Repeat("日本語", 6), Hint: "^⇧s"},
		{Key: "d", N: 4, Mark: "✳", Title: strings.Repeat("👩‍💻", 20), Hint: "^⇧s"},
		{Key: "e", Mark: "⌗", Title: "no number"},
	}
	for w := range 40 {
		for _, on := range []string{"", "a", "d"} {
			for i, r := range m.drawFloatRows(rows, on, 0, w, 6) {
				if n := ansi.StringWidth(r); n != w {
					t.Errorf("row %d is %d cells at %d wide: %q", i, n, w, ansi.Strip(r))
				}
			}
		}
	}
	got := plainRows(m.drawFloatRows(rows, "", 0, floatColW, 5))
	if !strings.HasSuffix(strings.TrimRight(strings.TrimSuffix(got[2], "^⇧s "), " "), "…") {
		t.Errorf("the name isn't cut before its key: %q", got[2])
	}
	if !strings.HasPrefix(got[4], "   ⌗ no number") {
		t.Errorf("a row with no number doesn't line up: %q", got[4])
	}
}

// A name one letter too long to sit beside its key takes the cell after it.
func TestWeeklySuggestionsIsWholeInTheFloatsList(t *testing.T) {
	m := start(t, testSettings(t), 120, 32, threeTabs).m
	row := func(title string) string {
		return plainRows(m.drawFloatRows([]floatRow{{Key: "a", N: 3, Mark: "±", Title: title, Hint: "^b I"}}, "", 0, floatColW, 1))[0]
	}
	if got := row("Weekly suggestions"); got != " 3 ± Weekly suggestions ^b I" {
		t.Errorf("it's %q", got)
	}
	if got := row("Weekly suggestions!"); got != " 3 ± Weekly suggesti… ^b I " && got != " 3 ± Weekly suggestio… ^b I " {
		t.Errorf("a longer one is %q", got)
	}
}

// The showing row is bold on the selected background from edge to edge, at
// both widths, and a waiting tab's mark is purple whether or not it shows.
func TestDrawFloatRowsColours(t *testing.T) {
	m := start(t, testSettings(t), 120, 32, threeTabs).m
	th := m.theme
	for _, w := range []int{floatColW, floatColNarrow} {
		for _, on := range []string{"s2", "harness"} {
			rows := projectRows()
			buf := uv.NewScreenBuffer(w, len(rows))
			uv.NewStyledString(strings.Join(m.drawFloatRows(rows, on, 0, w, len(rows)), "\n")).Draw(buf, buf.Bounds())
			for y, r := range rows {
				showing := r.Key == on
				for x := range w {
					c := buf.CellAt(x, y)
					if got := sameColour(c.Style.Bg, th.Selected); got != showing {
						t.Errorf("%d wide, on %s: cell %d of %q has background %v", w, on, x, r.Title, c.Style.Bg)
					}
					if bold := c.Style.Attrs&uv.AttrBold != 0; strings.TrimSpace(c.Content) != "" && bold != showing {
						t.Errorf("%d wide, on %s: %q of %q is bold %v", w, on, c.Content, r.Title, bold)
					}
				}
				if r.Mark != "" {
					if got := sameColour(buf.CellAt(3, y).Style.Fg, th.NeedsYou); got != r.Waiting {
						t.Errorf("%d wide, on %s: the mark of %q is purple %v", w, on, r.Title, got)
					}
				}
			}
		}
	}
}

// With more tabs than fit, floatTop scrolls no more than it takes to have the
// showing one in view, and + New shell stays on the last row.
func TestFloatRowsScroll(t *testing.T) {
	m := start(t, testSettings(t), 120, 32, threeTabs).m
	rows := manyRows(30)
	const h = 10
	for _, c := range []struct {
		on       string
		top, now int
	}{
		{"s0", 0, 0}, {"s8", 0, 0}, {"s9", 0, 1}, {"s29", 0, 21}, {"s5", 12, 5}, {"s15", 12, 12}, {"gone", 12, 12}, {"gone", 99, 21}, {"gone", -4, 0},
	} {
		top := floatTop(rows, c.on, c.top, h)
		if top != c.now {
			t.Errorf("on %s from %d: the first row is %d, want %d", c.on, c.top, top, c.now)
		}
		got := plainRows(m.drawFloatRows(rows, c.on, top, floatColW, h))
		if len(got) != h || strings.TrimSpace(got[h-1]) != "+ New shell" {
			t.Errorf("on %s: the last of %d rows is %q", c.on, len(got), got[len(got)-1])
		}
		if name := "shell " + strings.TrimPrefix(c.on, "s"); c.on != "gone" && !strings.Contains(strings.Join(got, "\n"), name+" ") {
			t.Errorf("%s isn't in view:\n%s", name, strings.Join(got, "\n"))
		}
	}
	// The wheel can scroll the showing one away: drawing doesn't bring it back.
	if got := plainRows(m.drawFloatRows(rows, "s0", 12, floatColW, h)); !strings.Contains(got[0], "shell 12 ") {
		t.Errorf("from row 12 the first drawn is %q", got[0])
	}
	// Just enough room for all of them, and one row less.
	for h, want := range map[int]int{31: 0, 30: 1} {
		if top := floatTop(rows, "s29", 0, h); top != want {
			t.Errorf("%d rows high the first row is %d, want %d", h, top, want)
		}
	}
	for h := range 3 { // no room to speak of
		if got := m.drawFloatRows(rows, "s29", floatTop(rows, "s29", 0, h), floatColW, h); len(got) != h {
			t.Errorf("%d rows high it draws %d", h, len(got))
		}
	}
}

// The prefix reaches 9 tabs, so a later one has no number, and its mark stays
// under the others'.
func TestDrawFloatRowsPastNine(t *testing.T) {
	m := start(t, testSettings(t), 120, 32, threeTabs).m
	rows := []floatRow{{Key: "i", N: 9, Mark: "⌗", Title: "ninth"}, {Key: "j", N: 10, Mark: "📌", Title: "tenth"}, {Key: "k", N: 123, Mark: "●", Title: "later", Waiting: true}}
	for w, want := range map[int][]string{
		floatColW:      {" 9 ⌗ ninth", "   📌 tenth", "   ● later"},
		floatColNarrow: {" 9 ⌗", "   📌", "   ●"},
	} {
		for i, r := range plainRows(m.drawFloatRows(rows, "j", 0, w, 3)) {
			if strings.TrimRight(r, " ") != want[i] {
				t.Errorf("%d wide: %q, want %q", w, r, want[i])
			}
		}
	}
}

// A name a program gave its tab can't add a row or colour the column.
func TestDrawFloatRowsCleansTitles(t *testing.T) {
	m := start(t, testSettings(t), 120, 32, threeTabs).m
	row := func(title string) []floatRow {
		return []floatRow{{Key: "a", N: 1, Mark: "⌗", Title: title, Hint: "^⇧s"}}
	}
	want := m.drawFloatRows(row("npm run dev"), "a", 0, floatColW, 1)[0]
	for _, title := range []string{"npm\nrun dev", "npm\trun\r\ndev", "\x1b[31mnpm run\x1b[0m dev", "npm run dev\x07"} {
		if got := m.drawFloatRows(row(title), "a", 0, floatColW, 1)[0]; got != want {
			t.Errorf("%q is drawn %q, want %q", title, got, want)
		}
	}
	if got := m.drawFloatRows(row("npm\x1b]0;SECRET\x07"), "a", 0, floatColW, 1)[0]; strings.Contains(got, "SECRET") || strings.Contains(got, "\x07") {
		t.Errorf("words in a code are drawn: %q", got)
	}
}

// A click is on the row drawn there, at both widths and however far the
// column is scrolled. Each tab's mark is its own here, to tell them apart.
func TestFloatRowAt(t *testing.T) {
	m := start(t, testSettings(t), 120, 32, threeTabs).m
	marked := func(rows []floatRow) []floatRow {
		for i := range rows {
			if rows[i].Key != "" {
				rows[i].Mark = string(rune('A' + i))
			}
		}
		return rows
	}
	project, many := marked(projectRows()), marked(manyRows(30))
	for _, c := range []struct {
		rows         []floatRow
		top, h, tabs int // tabs is how many of them are drawn
	}{
		{project, 0, 14, 7}, {project, 3, 14, 7}, {project, 2, 6, 3},
		{project, 0, 3, 2}, {project, 6, 3, 2}, {project, 99, 3, 2}, // less than the permanent tabs need
		{many, 0, 10, 9}, {many, 12, 10, 9}, {many, 99, 10, 9}, {many, 12, 2, 1},
	} {
		for _, w := range []int{floatColW, floatColNarrow} {
			tabs, news := 0, 0
			for y, line := range plainRows(m.drawFloatRows(c.rows, "", c.top, w, c.h)) {
				r, ok := floatRowAt(c.rows, c.top, y, c.h)
				switch text := strings.TrimSpace(line); {
				case text == "" || text == "SHELLS":
					if ok {
						t.Errorf("%d wide, from %d: %q at row %d is a click on %+v", w, c.top, text, y, r)
					}
				case text[0] == '+':
					news++
					if !ok || !r.New {
						t.Errorf("%d wide, from %d: + New shell at row %d is %+v, %v", w, c.top, y, r, ok)
					}
				default:
					tabs++
					if mark := ansi.Cut(line, 3, 4); !ok || r.Mark != mark {
						t.Errorf("%d wide, from %d: the tab marked %s at row %d is %+v, %v", w, c.top, mark, y, r, ok)
					}
				}
			}
			if tabs != c.tabs || news != 1 {
				t.Errorf("%d wide, from %d, %d high: %d tabs and %d + New shell, want %d and 1", w, c.top, c.h, tabs, news, c.tabs)
			}
		}
		for _, y := range []int{-1, c.h} {
			if r, ok := floatRowAt(c.rows, c.top, y, c.h); ok {
				t.Errorf("row %d of %d is %+v", y, c.h, r)
			}
		}
	}
}
