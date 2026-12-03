package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/AaronMachin/inout/internal/client"
)

// commandWait is all the time inout tab new, goto and notes-path give the
// server: starting a tab's program can take a moment.
var commandWait = 10 * time.Second

// tabUsage is how inout tab is used.
const tabUsage = "usage: inout tab new [--under] [--claude <prompt>] [--label <name>] [--cwd <dir>] [--group <name>]"

// newTabArgs is what the new-tab op is sent.
type newTabArgs struct {
	Kind   string `json:"kind"`
	Cwd    string `json:"cwd,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Name   string `json:"name,omitempty"`
	Group  string `json:"group,omitempty"`
	Under  bool   `json:"under,omitempty"`
}

// Tab is `inout tab new [--under] [--claude <prompt>] [--label <name>]
// [--cwd <dir>] [--group <name>]` (the floatterm's floatterm-tab flags, and
// --group), which Claude runs to open a tab beside its own, or under it with
// --under, without moving anyone's focus. --claude starts Claude in it with
// that first prompt (a shell without), --label names it, --cwd starts it in
// another folder (this tab's by default) and --group puts it in that group.
// It prints the new tab's id. It never starts a server; outside an InOut
// tab, or with no server answering, it says so on stderr and returns 1.
func Tab(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("tab", stderr)
	if len(args) == 0 || args[0] != "new" {
		return fail(tabUsage)
	}
	a := newTabArgs{Kind: "shell"}
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		flag := rest[i]
		if flag == "--under" {
			a.Under = true
			continue
		}
		var into *string
		switch flag {
		case "--claude":
			a.Kind, into = "claude", &a.Prompt
		case "--label":
			into = &a.Name
		case "--cwd":
			into = &a.Cwd
		case "--group":
			into = &a.Group
		default:
			return fail("don't know " + flag)
		}
		// The value is taken whole, whatever it starts with: a prompt may
		// well start with a dash.
		if i+1 >= len(rest) {
			return fail(tabUsage)
		}
		i++
		*into = rest[i]
	}
	if a.Cwd != "" {
		dir, ok := folder(a.Cwd)
		if !ok {
			return fail("no folder at " + a.Cwd)
		}
		a.Cwd = dir
	}
	tab, ok := callerTab(env)
	if !ok {
		return fail("not running in an InOut tab, so there's no tab bar to open it in")
	}
	var id string
	if err := ask("new-tab", tab, a, &id); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, id)
	return 0
}

// folder is dir made absolute with symlinks resolved, and whether it is a folder.
func folder(dir string) (string, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(real)
	return real, err == nil && info.IsDir()
}

// failer is fail for inout <name>: it says why on stderr and returns 1.
func failer(name string, stderr io.Writer) func(string) int {
	return func(why string) int {
		fmt.Fprintln(stderr, "inout "+name+": "+why)
		return 1
	}
}

// callerTab is the InOut tab this runs in, and whether it runs in one. A
// floatterm tab is not one, even inside InOut.
func callerTab(env func(string) string) (string, bool) {
	tab := env("INOUT_TAB_ID")
	return tab, tab != "" && env("FLOATTERM_TAB_ID") == ""
}

// ask makes call op for tab within commandWait. A server that isn't there
// or doesn't answer in time gives "InOut didn't answer"; one that refuses
// gives its reason.
func ask(op, tab string, args, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	err := call(ctx, op, tab, args, out)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, client.ErrNoServer) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil:
		return errors.New("InOut didn't answer")
	}
	return err
}
