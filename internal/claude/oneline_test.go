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

// A cut always keeps OneLineLength characters, "…" last, even when it lands
// after a space.
func TestOneLineCutsToTheLength(t *testing.T) {
	in := strings.Repeat("x", OneLineLength-2) + " yz"
	got := OneLine(in)
	n := 0
	for rest := got; rest != ""; n++ {
		c, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		rest = rest[len(c):]
	}
	if n != OneLineLength || !strings.HasSuffix(got, " …") {
		t.Fatalf("cut to %d characters: %q", n, got)
	}
}
