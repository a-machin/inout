package digest

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// A pattern isn't compiled until it's used, so one that doesn't compile would
// only be found then. These are all of them, by the text of the package.
func TestEveryPatternCompiles(t *testing.T) {
	for _, re := range []func() *regexp.Regexp{notPushback, pushback, address, saidSecret, safeChars, riskyName, datePart, namePiece, assignment, subcommand, number, heredoc} {
		re()
	}
	for _, topic := range topics {
		topic.re()
	}
	for _, e := range toolErrors {
		e.re()
	}
	made := 0
	for _, file := range []string{"signals.go", "redact.go", "commands.go", "said.go", "scan.go", "digest.go", "render.go", "similar.go"} {
		b, err := os.ReadFile(file)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		made += strings.Count(string(b), "onUse(")
	}
	if want := 12 + len(topics) + len(toolErrors); made != want {
		t.Errorf("the package makes %d patterns, and this compiles %d", made, want)
	}
}
