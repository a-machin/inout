package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
)

var lookUsage = usage{
	what:  "Lights this tab up purple in the user's list of tabs with a line. Use it only when you are stuck on the user (a question, something held for their OK, something only they can do), as your last step, never for progress. It never starts a server.",
	forms: []string{`inout look "<one short line on what it is>"`},
	examples: []string{
		`inout look "Need your OK to delete the old migrations"`,
	},
}

// lookWait is all the time inout look gives the server.
var lookWait = 3 * time.Second

// lookArgs is what the look op is sent.
type lookArgs struct {
	Text string `json:"text"`
}

// Look is `inout look <text...>`, which Claude runs when it's stuck on A:
// it lights the tab up purple with the text (its arguments, joined with
// spaces) and prints the server's answer, "flagged", or "shown" when a
// window is on the tab already. It never starts a server. Without a line,
// outside an InOut tab, or with no server taking it in lookWait, it says so
// on stderr and returns 1.
func Look(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := func(why string) int {
		fmt.Fprintln(stderr, "inout look: "+why)
		return 1
	}
	if len(args) > 0 && isHelp(args[0]) {
		return showHelp(stdout, lookUsage)
	}
	text := strings.Join(args, " ")
	if claude.OneLine(text) == "" { // as the server cleans it
		return refuse(stderr, "look", `give a line: inout look "<what it is>"`, lookUsage)
	}
	tab := env("INOUT_TAB_ID")
	if tab == "" || env("FLOATTERM_TAB_ID") != "" {
		return fail("not running in an InOut tab, so there's no tab to light up: say it in your reply")
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookWait)
	defer cancel()
	var answer string
	if err := call(ctx, "look", tab, lookArgs{Text: text}, &answer); err != nil || answer == "" {
		return fail("InOut didn't take it: say it in your reply")
	}
	fmt.Fprintln(stdout, answer)
	return 0
}
