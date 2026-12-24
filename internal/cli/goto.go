package cli

import (
	"fmt"
	"io"
	"strings"
)

var gotoUsage = usage{
	what:     "Takes the window the user last typed in to the tab with that id, which has to be the whole id (inout tab new prints ids). It prints ok, and never starts a server. Only switch the user's window when they asked to be taken somewhere.",
	forms:    []string{"inout goto <id>"},
	examples: []string{"inout goto 53da8ac9b83397df"},
}

// Goto is `inout goto <id>`: the InOut window last typed in goes to tab id.
// It prints "ok". It never starts a server; outside an InOut tab, with no
// such tab or window, or with no server answering, it says so on stderr and
// returns 1.
func Goto(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("goto", stderr)
	if hasHelp(args) {
		return showHelp(stdout, gotoUsage)
	}
	if len(args) == 1 && strings.HasPrefix(args[0], "-") {
		return refuse(stderr, "goto", "don't know "+args[0], gotoUsage)
	}
	if len(args) != 1 || args[0] == "" {
		return refuse(stderr, "goto", "give a tab id: inout goto <id>", gotoUsage)
	}
	tab, ok := callerTab(env)
	if !ok {
		return fail("not running in an InOut tab, so there's no window to switch")
	}
	var answer string
	if err := ask("goto", tab, struct {
		ID string `json:"id"`
	}{args[0]}, &answer); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, answer)
	return 0
}
