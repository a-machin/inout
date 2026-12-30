package term

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/store"
)

// redraws is made-up output like that of a Claude at work: twelve times a
// second it goes up over its last rows and draws them again with the spinner
// and the clock moved on, a row of answer comes at every fourth, and every ten
// seconds it clears the screen and draws it all.
type redraws struct {
	cols, rows, n, lines int
}

const redrawsASecond = 12

func (r *redraws) row(i int) string {
	words := strings.Fields("the recipe page now sorts by season and keeps the filter when Sam goes back to the list of saved recipes with a test for each")
	b := strings.Builder{}
	fmt.Fprintf(&b, "\x1b[38;5;%dm⏺\x1b[m %d ", 100+i%50, i)
	for w := 0; b.Len() < r.cols-20; w++ {
		word := words[(i*7+w*(1+i%5))%len(words)]
		if w%6 == 5 {
			word = "\x1b[1m" + word + "\x1b[m"
		}
		b.WriteString(word + " ")
	}
	return b.String()
}

func (r *redraws) foot() string {
	line := "\x1b[38;5;244m" + strings.Repeat("─", r.cols) + "\x1b[m"
	return fmt.Sprintf("\x1b[38;5;%dm%c Baking… (%ds · %d tokens)\x1b[m\r\n\r\n%s\r\n> \r\n%s\r\n  \x1b[2m? for shortcuts\x1b[m",
		170+r.n%6, []rune("·✢✳✶✻✽")[r.n%6], r.n/redrawsASecond, r.n*3, line, line)
}

const footRows = 6

func (r *redraws) next() []byte {
	b := strings.Builder{}
	r.n++
	switch {
	case r.n == 1 || r.n%(10*redrawsASecond) == 0:
		b.WriteString("\x1b[2J\x1b[H")
		for i := max(r.lines-(r.rows-footRows), 0); i < r.lines; i++ {
			b.WriteString(r.row(i) + "\r\n")
		}
	default:
		fmt.Fprintf(&b, "\r\x1b[%dA\x1b[J", footRows-1)
		if r.n%4 == 0 {
			b.WriteString(r.row(r.lines) + "\r\n")
			r.lines++
		}
	}
	b.WriteString(r.foot())
	return []byte(b.String())
}

// minute is a minute of redraws, one after the other.
func (r *redraws) minute() [][]byte {
	var out [][]byte
	for range 60 * redrawsASecond {
		out = append(out, r.next())
	}
	return out
}

func quietTerm(cols, rows int) *Term {
	return newTerm(cols, rows, 10000, store.Modes{}, func([]byte) {})
}

// BenchmarkOutput is one redraw reaching a tab: on its own, as for a tab that
// isn't on screen, and with the screen read for a window after it.
func BenchmarkOutput(b *testing.B) {
	for _, shown := range []bool{false, true} {
		b.Run(fmt.Sprintf("shown=%v", shown), func(b *testing.B) {
			t := quietTerm(160, 50)
			defer t.closeEmulator()
			frames := (&redraws{cols: 160, rows: 50}).minute()
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				t.output(frames[i%len(frames)])
				if shown {
					t.View()
				}
			}
		})
	}
}

// BenchmarkView is reading the whole screen, which is what a kept screen costs
// when no window has read it.
func BenchmarkView(b *testing.B) {
	t := quietTerm(160, 50)
	defer t.closeEmulator()
	for _, f := range (&redraws{cols: 160, rows: 50}).minute() {
		t.output(f)
	}
	b.ReportAllocs()
	for b.Loop() {
		t.View()
	}
}

// How much such a program writes in a minute, for the spec.
func TestRedrawsAMinute(t *testing.T) {
	n := 0
	for _, f := range (&redraws{cols: 160, rows: 50}).minute() {
		n += len(f)
	}
	t.Logf("%d KB a minute", n>>10)
}
