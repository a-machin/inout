package app

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// marked is lines as text with [changed] and {asking} words.
func marked(lines [][]markedWord) string {
	var out []string
	for _, l := range lines {
		row := ""
		for _, w := range l {
			switch {
			case w.asks:
				row += w.space + "{" + w.text + "}"
			case w.changed:
				row += w.space + "[" + w.text + "]"
			default:
				row += w.space + w.text
			}
		}
		out = append(out, row)
	}
	return strings.Join(out, "\n")
}

func TestMarkChanges(t *testing.T) {
	for _, c := range []struct{ draft, brief, was, now string }{
		{"fix the flaky login test", "Fix the flaky login test. (Question: which one?)",
			"fix the flaky login test", "Fix the flaky login test. {(Question:} {which} {one?)}"},
		{"do it pls\n\n  - a", "Do it now.\n\n  - a", "do it [pls]\n\n  - a", "Do it [now.]\n\n  - a"},
		{"", "x", "", "[x]"},
		{"a\tb \x1b[31mc", "a    b c", "a    b c", "a    b c"},
	} {
		was, now := markChanges(c.draft, c.brief)
		if marked(was) != c.was || marked(now) != c.now {
			t.Errorf("%q:\n was %q\nwant %q\n now %q\nwant %q", c.draft, marked(was), c.was, marked(now), c.now)
		}
	}
	long := strings.Repeat("w ", 2500) + "\nsame"
	was, now := markChanges(long, strings.Repeat("v ", 2500)+"\nsame")
	if !was[0][0].changed || was[1][0].changed || !now[0][0].changed || now[1][0].changed {
		t.Error("long texts aren't marked by line")
	}
}

func TestWrapMarked(t *testing.T) {
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	s := markStyles{plain: lipgloss.NewStyle(), changed: red, asks: red}
	was, _ := markChanges("  one two three abcdefghijklmnop end\n\n🍉🍉🍉🍉🍉🍉", "two")
	var got []string
	for _, l := range wrapMarked(was, 10, s) {
		if ansi.StringWidth(l) > 10 {
			t.Errorf("%q is too wide", l)
		}
		got = append(got, ansi.Strip(l))
	}
	want := []string{"  one two", "three", "abcdefghij", "klmnop end", "", "🍉🍉🍉🍉🍉", "🍉"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
