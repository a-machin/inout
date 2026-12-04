package claude

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestOneLineDropsWhatWouldUpsetTheRow(t *testing.T) {
	for in, want := range map[string]string{
		"one\u2028two\u2029 three":                  "one two three",
		"\u202eevil\u202c and \u2066isolated\u2069": "evil and isolated",
		"zero\u200bwidth\u2060joins\ufeff":          "zerowidthjoins",
		"left\u200eright\u200f":                     "leftright",
		"family 👨\u200d👩\u200d👧 keeps its joiners":  "family 👨\u200d👩\u200d👧 keeps its joiners",
	} {
		if got := OneLine(in); got != want {
			t.Errorf("OneLine(%q) = %q, want %q", in, got, want)
		}
	}
}

// A cut keeps OneLineLength characters, "…" last; one that lands after a
// space drops the space, so the line never ends " …".
func TestOneLineCutsToTheLength(t *testing.T) {
	count := func(s string) int {
		n := 0
		for rest := s; rest != ""; n++ {
			c, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
			rest = rest[len(c):]
		}
		return n
	}
	got := OneLine(strings.Repeat("x", OneLineLength+5))
	if n := count(got); n != OneLineLength || !strings.HasSuffix(got, "x…") {
		t.Fatalf("cut to %d characters: %q", n, got)
	}
	got = OneLine(strings.Repeat("x", OneLineLength-2) + " yz")
	if want := strings.Repeat("x", OneLineLength-2) + "…"; got != want {
		t.Fatalf("a cut after a space gave %q, want %q", got, want)
	}
}

func TestShorten(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"short", 80, "short"},
		{"abcdef", 4, "abc…"},
		{"ab def", 4, "ab…"},
		{"abcd", 4, "abcd"},
		{"日本語です", 3, "日本…"},
	} {
		if got := Shorten(c.in, c.n); got != c.want {
			t.Errorf("Shorten(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

func TestLines(t *testing.T) {
	got := Lines("  one\r\ntwo\x1b\x00\tthree four​\rfive  ", 100)
	if want := "one\ntwo three\nfour five"; got != want {
		t.Errorf("Lines = %q, want %q", got, want)
	}
	if got := Lines(strings.Repeat("b", 3000), 2000); len([]rune(got)) != 2000 || !strings.HasSuffix(got, "…") {
		t.Errorf("Lines kept %d characters, want 2000 ending …", len([]rune(got)))
	}
}
