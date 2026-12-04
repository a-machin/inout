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

// tabNewFlags are the flags of inout tab new. Tab reads them from here, and
// tabNewUsage prints them, so what is parsed and what is documented are one
// list.
var tabNewFlags = []flagDoc{
	{"--under", "", "Open the tab under this one instead of after it"},
	{"--claude", "<prompt>", "Start Claude in the tab with this first prompt (a shell without it)"},
	{"--label", "<name>", "Name the tab"},
	{"--cwd", "<dir>", "Start in this folder (this tab's folder without it)"},
	{"--group", "<name>", "Put the tab in the group with this name, making it if needed"},
}

// tabNewSetters is what each flag in tabNewFlags does to a. A flag in the
// table with no setter, or the reverse, fails the tests.
func tabNewSetters(a *newTabArgs) map[string]func(string) {
	return map[string]func(string){
		"--under":  func(string) { a.Under = true },
		"--claude": func(v string) { a.Kind, a.Prompt = "claude", v },
		"--label":  func(v string) { a.Name = v },
		"--cwd":    func(v string) { a.Cwd = v },
		"--group":  func(v string) { a.Group = v },
	}
}

var tabNewUsage = usage{
	what:  "Opens a tab beside this one without moving the user's focus, and prints its new id. It needs an InOut tab to run in, and never starts a server.",
	forms: []string{"inout tab new " + synopsis(tabNewFlags)},
	flags: tabNewFlags,
	examples: []string{
		`inout tab new --under --claude "Review the plan in docs/plan.md" --label "Plan review"`,
		`inout tab new --cwd ~/project --label "Logs"`,
		`inout tab new --group deploy`,
	},
}

var tabUsage = usage{
	what:     "Opens a tab. new is the only subcommand; run inout tab new --help for its flags.",
	forms:    []string{"inout tab new " + synopsis(tabNewFlags)},
	examples: tabNewUsage.examples,
}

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
	switch {
	case len(args) == 0:
		return refuse(stderr, "tab", "", tabUsage)
	case isHelp(args[0]):
		return showHelp(stdout, tabUsage)
	case args[0] != "new":
		return refuse(stderr, "tab", "don't know "+args[0], tabUsage)
	}
	a := newTabArgs{Kind: "shell"}
	rest := args[1:]
	setters := tabNewSetters(&a)
	for i := 0; i < len(rest); i++ {
		flag := rest[i]
		if isHelp(flag) {
			return showHelp(stdout, tabNewUsage)
		}
		f, ok := findFlag(tabNewFlags, flag)
		set := setters[flag]
		if !ok || set == nil {
			return refuse(stderr, "tab new", "don't know "+flag, tabNewUsage)
		}
		if f.value == "" {
			set("")
			continue
		}
		// The value is taken whole, whatever it starts with: a prompt may
		// well start with a dash.
		if i+1 >= len(rest) {
			return refuse(stderr, "tab new", flag+" needs a value", tabNewUsage)
		}
		i++
		set(rest[i])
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
