package cli

import (
	"fmt"
	"io"
)

// NotesPath is `inout notes-path`: it prints the full path of this tab's
// notes file (the floatterm's, <project>/.nvim/fterm/notes/<note id>.md),
// which the server makes, headed with the tab's name, if it isn't there. It
// never starts a server; outside an InOut tab, or with no server answering,
// it says so on stderr and returns 1.
func NotesPath(_ []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("notes-path", stderr)
	tab, ok := callerTab(env)
	if !ok {
		return fail("not running in an InOut tab, so there are no notes")
	}
	var path string
	if err := ask("notes-path", tab, nil, &path); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, path)
	return 0
}
