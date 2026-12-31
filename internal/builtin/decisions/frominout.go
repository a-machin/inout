package decisions

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
)

// fromInOut is whether a pane that connected was opened by InOut as this
// plugin's own, so what it sends is the user's keys. It asks InOut, so not from the read
// loop or under a lock. A variable for the tests, which start panes themselves.
var fromInOut = realFromInOut

func realFromInOut(c net.Conn, host deliver.Host) bool {
	u, ok := c.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := u.SyscallConn()
	if err != nil {
		return false
	}
	pid := 0
	raw.Control(func(fd uintptr) { pid = peerPID(int(fd)) })
	tab, ok := heldByInOut(pid, os.Getpid(), procOf)
	return ok && notInTheBar(host, tab)
}

// notInTheBar is whether InOut says tab isn't one of its tabs. A session can open
// a tab that runs this program, and type into it. InOut has the panes and the
// decisions tab it opens itself in no list, and lets nobody type into those.
func notInTheBar(host deliver.Host, tab string) bool {
	var refused *rpcError
	return errors.As(host.Call("tab/get", map[string]any{"tab": tab}, nil), &refused) && refused.Code == codeNoSuchThing
}

// process is a running program: the file it was started from, its arguments
// and its parent.
type process struct {
	file   string
	args   []string
	parent int
}

// heldByInOut is the tab of pid when it is this InOut, serve being its own, run as the
// decisions pane or tab by an InOut holder. InOut keeps each program it opens
// under a holder of its own ("inout hold --id ... -- inout builtin decisions pane"),
// itself under InOut, or under nothing once InOut has restarted. One that
// a session runs has its shell, or that session's Claude, between.
//
// It keeps a session from changing a step by the way that is easiest to hand.
// It can't keep out a program set on it, as everything here runs as one user.
func heldByInOut(pid, serve int, look func(pid int) (process, bool)) (tab string, ok bool) {
	p, ok := look(pid)
	own, mine := look(serve)
	if !ok || !mine || p.file == "" || startedFrom(p) != startedFrom(own) || !isPane(p.args) {
		return "", false
	}
	holder, ok := look(p.parent)
	if !ok || len(holder.args) < 2 || holder.args[1] != "hold" || !strings.HasPrefix(filepath.Base(holder.args[0]), "inout") {
		return "", false
	}
	at, id := slices.Index(holder.args, "--"), slices.Index(holder.args, "--id")
	if at < 0 || id < 0 || id+1 >= at || !slices.Equal(holder.args[at+1:], p.args) {
		return "", false
	}
	if holder.parent != own.parent && holder.parent != 1 {
		// Under a desktop on Linux, systemd takes in what has lost its parent.
		if up, ok := look(holder.parent); !ok || filepath.Base(up.file) != "systemd" {
			return "", false
		}
	}
	return holder.args[id+1], true
}

// startedFrom is the path p was started from. Linux adds " (deleted)" once an
// update has put another file there, which a pane that was open then still runs.
func startedFrom(p process) string { return strings.TrimSuffix(p.file, " (deleted)") }

// isPane is whether args are a pane's or the decisions tab's, as InOut runs them.
func isPane(args []string) bool {
	return len(args) > 3 && args[1] == "builtin" && args[2] == "decisions" && (args[3] == "pane" || args[3] == "tab")
}
