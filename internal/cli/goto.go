package cli

import (
	"fmt"
	"io"
)

// Goto is `inout goto <id>`: the InOut window last typed in goes to tab id.
// It prints "ok". It never starts a server; outside an InOut tab, with no
// such tab or window, or with no server answering, it says so on stderr and
// returns 1.
func Goto(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("goto", stderr)
	if len(args) != 1 || args[0] == "" {
		return fail("give a tab id: inout goto <id>")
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
