package cli

import (
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"text/tabwriter"

	"github.com/AaronMachin/inout/internal/paths"
)

var holdArgs = regexp.MustCompile(`^\s*(\d+)\s+(.+?) hold --id (\S+) .*?--server-socket (.+?) -- `)

// Holders is `inout version --holders`: each tab's holder, and which of the
// two programs that can be one it is (see internal/holderbin).
func Holders(stdout, stderr io.Writer) int {
	out, err := exec.Command("ps", "-axww", "-o", "pid=,command=").Output()
	if err != nil {
		fmt.Fprintln(stderr, "inout version: can't list what's running:", err)
		return 1
	}
	printHolders(stdout, string(out), paths.Socket())
	return 0
}

// printHolders prints the holders in ps that belong to the InOut at socket.
func printHolders(w io.Writer, ps, socket string) {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	n := 0
	for _, line := range strings.Split(ps, "\n") {
		m := holdArgs.FindStringSubmatch(line)
		if m == nil || m[4] != socket {
			continue
		}
		if n++; n == 1 {
			fmt.Fprintln(t, "TAB\tPROCESS\tHELD BY")
		}
		kind := "inout itself"
		if name := filepath.Base(m[2]); strings.HasPrefix(name, "inout-hold-") {
			kind = "the small holder, " + name
		}
		fmt.Fprintf(t, "%s\t%s\t%s\n", m[3], m[1], kind)
	}
	if n == 0 {
		fmt.Fprintln(t, "No tab has a holder.")
	}
	t.Flush()
}
