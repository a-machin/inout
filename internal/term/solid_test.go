package term

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

// SolidLines reads every row into the same cells, so nothing of one may show
// in the next. Each screen is compared with the rows read into cells of their
// own, and with what it should say.
func TestSolidLinesKeepRowsApart(t *testing.T) {
	const faint, plain = "\x1b[2m", "\x1b[0m"
	for name, c := range map[string]struct {
		printed string
		want    []string
	}{
		"long, short, empty": {strings.Repeat("abcdefghij", 2) + "\r\nxy\r\n\r\nz", []string{"abcdefghijabcdefghij", "xy", "", "z", ""}},
		"wide and emoji":     {"漢字漢字漢字漢字漢字\r\na漢b\r\n👩‍💻 ok 👍\r\nq", []string{"漢字漢字漢字漢字漢字", "a漢b", "👩‍💻 ok 👍", "q", ""}},
		"faint by solid": {"solid text to the end\r" + "\r\n❯ " + faint + "Try a question" + plain + " x\r\n" + faint + "all of it faint" + plain + "\r\n" + faint + "漢" + plain + "k",
			[]string{"solid text to the en", "d", "❯                x", "", " k"}},
		"hidden and styled": {"\x1b[1;31;4mred all the way over\x1b[0m\r\n\x1b[8mhid\x1b[0m on\r\n\x1b[7m r \x1b[0m", nil},
		"rubbed out":        {strings.Repeat("w", 20) + "\r\x1b[5C\x1b[4X\r\n" + strings.Repeat("v", 20) + "\r\x1b[2Kn", nil},
	} {
		tm := quietTerm(20, 5)
		tm.output([]byte(c.printed))
		var apart []string
		for y := range 5 {
			line := tm.screenLine(y)
			for x := range line {
				if line[x].Style.Attrs&uv.AttrFaint != 0 {
					line[x] = uv.Cell{Content: " ", Width: 1}
				}
			}
			apart = append(apart, line.String())
		}
		got := tm.SolidLines()
		if !slices.Equal(got, apart) {
			t.Errorf("%s: %q, with cells of their own %q", name, got, apart)
		}
		trimmed := make([]string, len(got))
		for i := range got {
			trimmed[i] = strings.TrimRight(got[i], " ")
		}
		if c.want != nil && !slices.Equal(trimmed, c.want) {
			t.Errorf("%s: %q, want %q", name, trimmed, c.want)
		}
		tm.closeEmulator()
	}
}

// A look at a screen makes one row of cells, not one for every row: the server
// takes one of each tab whose Claude it can't tell is at rest.
func TestSolidLinesMakeLittleMemory(t *testing.T) {
	tm := quietTerm(150, 57)
	defer tm.closeEmulator()
	tm.output([]byte(strings.Repeat(strings.Repeat("some words ", 13)+"\r\n", 56)))
	const times = 20
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range times {
		tm.SolidLines()
	}
	runtime.ReadMemStats(&after)
	made := (after.TotalAlloc - before.TotalAlloc) / times
	t.Logf("a look at 150x57 makes %d KB", made>>10)
	if limit := uint64(150 << 10); made > limit {
		t.Errorf("a look makes %d KB, want %d or less", made>>10, limit>>10)
	}
}

// A row the screen doesn't have leaves none of the one read before it.
func TestReadLineEmptiesTheLineFirst(t *testing.T) {
	tm := quietTerm(4, 2)
	defer tm.closeEmulator()
	tm.output([]byte("word"))
	line := tm.screenLine(0)
	tm.readLine(line, 2)
	for x := range line {
		if !line[x].IsZero() {
			t.Errorf("cell %d still has %q", x, line[x].Content)
		}
	}
}
