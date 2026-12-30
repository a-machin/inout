package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// Restart is `inout restart`.
func Restart(stdout, stderr io.Writer, getenv func(string) string) int {
	return restart(stdout, stderr, getenv("INOUT_TAB_ID"), client.Restart)
}

// restart has the server do again what do does, once it's agreed to. do says
// whether one was running.
func restart(stdout, stderr io.Writer, tab string, do func(context.Context) (bool, error)) int {
	fail := failer("restart", stderr)
	own, yes, err := agreedUnlessOwn(context.Background(), tab, question{Title: protocol.AskRestart, Yes: "restart it",
		Body: "InOut's server stops and starts again as the build that is installed now. Tabs carry on."}, paths.ConfigDir()) // where its socket is
	switch {
	case errors.Is(err, errNobodyToAsk) && !answers(paths.Socket()):
		// No server is running, which do says.
	case err != nil && strings.Contains(err.Error(), "doesn't know the call"):
		// A server from before questions: restarting it is how it gets them.
	case err != nil:
		return fail(err.Error())
	case !own && !yes:
		fmt.Fprintln(stdout, "Not restarted. The build that is installed takes over the next time InOut restarts.")
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	running, err := do(ctx)
	if err != nil {
		return fail(err.Error())
	}
	if !running {
		fmt.Fprintln(stdout, "No server is running, so there is nothing to restart.")
	}
	return 0
}

// answers is whether a server is listening on socket.
func answers(socket string) bool {
	c, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}
