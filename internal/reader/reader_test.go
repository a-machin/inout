package reader

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/side"
)

func shown(v *View, w, h int) string { return ansi.Strip(strings.Join(v.Rows(w, h), "\n")) }

func lines(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "line %d\n", i+1)
	}
	return b.String()
}

// A page is its title, its facts and its text, in the size given.
func TestPage(t *testing.T) {
	v := New(nil)
	v.Open(Page{ID: "b1", Tag: "b1", Title: "Retry the\nsocket", Facts: []string{"added by main"}, Text: "WHAT\nIt fails.\n\n- one\n- two"})
	want := []string{
		" b1  Retry the socket             esc ×",
		" added by main",
		strings.Repeat("─", 40),
		" WHAT",
		" It fails.",
	}
	got := strings.Split(shown(v, 40, 12), "\n")
	if len(got) != 12 {
		t.Fatalf("%d rows, want 12", len(got))
	}
	for i, w := range want {
		if strings.TrimRight(got[i], " ") != w {
			t.Errorf("row %d is %q, want %q", i, got[i], w)
		}
	}
	if !strings.Contains(strings.Join(got, "\n"), "• one") && !strings.Contains(strings.Join(got, "\n"), "- one") {
		t.Errorf("no list in\n%s", strings.Join(got, "\n"))
	}
}

// Every row fits, whatever the size and the text.
func TestFits(t *testing.T) {
	text := "```\n" + strings.Repeat("wide code ", 30) + "END\n```\n\n| a | b |\n|---|---|\n| " + strings.Repeat("cell ", 40) + "| x |\n\n漢字" + strings.Repeat("漢", 90)
	for _, w := range []int{1, 2, 7, 20, 80, 200} {
		for _, h := range []int{1, 2, 5, 24, 50} {
			v := New(map[string]string{"text": "#ffffff", "raised": "#222222"})
			v.Open(Page{ID: "x", Tag: "b1", Title: strings.Repeat("long title ", 18), Facts: []string{strings.Repeat("fact ", 60)}, Text: text})
			rows := v.Rows(w, h)
			if len(rows) != h {
				t.Fatalf("%dx%d gave %d rows", w, h, len(rows))
			}
			for i, r := range rows {
				if ansi.StringWidth(r) > w {
					t.Errorf("%dx%d row %d is %d wide", w, h, i, ansi.StringWidth(r))
				}
			}
		}
	}
	// Code wider than the page goes on under itself.
	v := New(nil)
	v.Open(Page{ID: "x", Title: "t", Text: text})
	if !strings.Contains(shown(v, 80, 50), "END") {
		t.Error("the end of a wide line of code is out of sight")
	}
}

// The text scrolls under the heading, says how much is left, and keeps its
// place when the same page is opened again with other text.
func TestScroll(t *testing.T) {
	v := New(nil)
	v.Open(Page{ID: "a", Title: "Title", Text: lines(40)})
	if got := shown(v, 60, 12); !strings.Contains(got, "↓ 31 more lines") {
		t.Fatalf("what's left isn't said:\n%s", got)
	}
	v.Key("j", true)
	v.Wheel(tea.MouseWheelDown)
	got := shown(v, 60, 12)
	if !strings.Contains(got, "Title") || strings.Contains(got, "line 4\n") || !strings.Contains(got, " line 5\n") {
		t.Fatalf("scrolled 4 lines:\n%s", got)
	}
	v.Open(Page{ID: "a", Title: "Title", Text: lines(41)})
	if got := shown(v, 60, 12); !strings.Contains(got, " line 5\n") || strings.Contains(got, "line 4\n") {
		t.Errorf("a change to the text lost the place:\n%s", got)
	}
	v.Key("G", true)
	if got := shown(v, 60, 12); !strings.Contains(got, "line 41") || strings.Contains(got, "more") {
		t.Errorf("not at the end:\n%s", got)
	}
	v.Open(Page{ID: "b", Title: "Other", Text: lines(40)})
	if got := shown(v, 60, 12); !strings.Contains(got, " line 1\n") {
		t.Errorf("another page doesn't start at its top:\n%s", got)
	}
	if v.Key("j", false) || v.Key("x", true) || !v.Key("down", false) {
		t.Error("it takes the wrong keys")
	}
}

// In a window too short for the heading and some text, the heading scrolls.
func TestShort(t *testing.T) {
	v := New(nil)
	v.Open(Page{ID: "a", Title: "Title", Facts: []string{"one", "two"}, Text: lines(20)})
	if got := shown(v, 60, 7); !strings.Contains(got, "Title") {
		t.Fatalf("no title:\n%s", got)
	}
	v.Key("end", false)
	if got := shown(v, 60, 7); strings.Contains(got, "Title") || !strings.Contains(got, "line 20") {
		t.Errorf("the heading stays:\n%s", got)
	}
}

func TestPointer(t *testing.T) {
	v := New(nil)
	v.Open(Page{ID: "a", Title: "Title", Facts: []string{"one", "two"}, Text: "x"})
	v.Rows(60, 20)
	if !v.OnClose(55, 0) || v.OnClose(10, 0) || v.OnClose(55, 1) || v.OnClose(59, 0) {
		t.Error("the way back isn't where it's drawn")
	}
	if !v.Point(55, 0) || v.Point(56, 0) || !v.Point(60, 20) {
		t.Error("the way back isn't lit only while the pointer is on it")
	}
	if f, c, ok := v.FactAt(3, 2); !ok || f != 1 || c != 2 {
		t.Errorf("FactAt gave %d, %d, %v", f, c, ok)
	}
	if _, _, ok := v.FactAt(3, 3); ok {
		t.Error("the line under the facts is one")
	}
}

// What anyone writes can only be drawn.
func TestSafe(t *testing.T) {
	v := New(nil)
	v.Open(Page{ID: "a", Tag: "b\x1b[2J1", Title: "T\x1b]0;x\x07i", Text: "a\x1b[2Jb\x9b2Jc"})
	if got := strings.Join(v.Rows(60, 10), "\n"); strings.Contains(got, "\x1b[2J") || strings.Contains(got, "\x1b]") || strings.Contains(got, "\x9b") {
		t.Errorf("an escape got through: %q", got)
	}
}

// Nothing is made again while nothing changes.
func TestCheapWhenStill(t *testing.T) {
	v := New(nil)
	p := Page{ID: "a", Title: "Title", Facts: []string{"f"}, Text: lines(300)}
	v.Open(p)
	v.Rows(100, 40)
	if n := testing.AllocsPerRun(20, func() { v.Open(p); v.Rows(100, 40) }); n > 0 {
		t.Errorf("%v allocations for a page that is as it was", n)
	}
}

// Text just short enough, whose line breaks make it too long as markdown,
// still shows.
func TestManyShortLines(t *testing.T) {
	v := New(nil)
	v.Open(Page{ID: "1", Text: strings.Repeat("a\n", side.MaxText/2-1)})
	if got := shown(v, 40, 10); !strings.Contains(got, "a") {
		t.Fatalf("nothing shown:\n%s", got)
	}
}
