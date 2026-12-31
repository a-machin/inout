package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/protocol"
)

var devFlags = []flagDoc{
	{"--port", "<number>", "For add: the port it answers on, which is how InOut tells it's up"},
	{"--folder", "<path>", "For add: where it runs, in the checkout, or a full path"},
	{"--url", "<address>", "For add: its address, when that isn't http://localhost:<port>"},
	{"--per-worktree", "", "For add: each worktree has one of its own, on a port InOut picks from --port up, which goes in place of {port} in the command and address, and in PORT"},
}

var devUsage = usage{
	what: "A project's dev servers, such as its site. InOut runs each one once, and the project's sessions share it. " +
		"start gives you the one that's running, with its address and which folder and commit it runs from, and only starts one when there is none: from the checkout you're in, waiting up to a minute for it to answer. " +
		"restart runs it from the checkout you're in. The user is asked before one that other sessions are using is stopped or restarted. " +
		"add puts one on the project's list, once the user has said yes to its command.",
	forms: []string{
		`inout dev [list]`,
		`inout dev start <name>`,
		`inout dev restart <name>`,
		`inout dev stop <name>`,
		`inout dev add <name> [--port <number>] [--folder <path>] [--url <address>] [--per-worktree] -- <command>`,
		`inout dev remove <name>`,
	},
	flags: devFlags,
	examples: []string{
		`inout dev add web --port 5173 -- npm run dev`,
		`inout dev add web --per-worktree --port 5173 -- npm run dev -- --port {port}`,
		`inout dev start web`,
	},
}

// Vars so tests can shorten them.
var (
	devPollEvery = 500 * time.Millisecond
	devUpWait    = time.Minute
)

const (
	devCallWait = 30 * time.Second
	// devAskWait is for a call the user may be asked about.
	devAskWait = protocol.AskCallWait
)

// devArgs and devReply are what the dev calls are sent and answer, as the
// server has them.
type devArgs struct {
	Name  string            `json:"name,omitempty"`
	Cwd   string            `json:"cwd,omitempty"`
	Entry *devservers.Entry `json:"entry,omitempty"`
	Root  string            `json:"root,omitempty"`
}

type devReply struct {
	State string `json:"state,omitempty"`
	Text  string `json:"text"`
}

// Dev is `inout dev`. It returns 2 for arguments that make no sense, and 1
// outside an InOut tab, when the server refuses, or when what was started
// isn't up.
func Dev(args []string, stdout, stderr io.Writer, env func(string) string) int {
	if len(args) > 0 && isHelp(args[0]) {
		return showHelp(stdout, devUsage)
	}
	do, a, err := parseDev(args)
	if err != nil {
		return refuse(stderr, "dev", err.Error(), devUsage)
	}
	fail := func(why string) int {
		fmt.Fprintln(stderr, "inout dev: "+why)
		return 1
	}
	tab := env("INOUT_TAB_ID")
	if tab == "" {
		return fail("not running in an InOut tab, so there's no project to look in")
	}
	if a.Cwd, err = os.Getwd(); err != nil {
		return fail(err.Error())
	}
	ask := func(op string, limit time.Duration) (devReply, error) {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		var r devReply
		err := call(ctx, "dev-"+op, tab, a, &r)
		return r, err
	}
	limit := devAskWait
	if do == "list" || do == "remove" {
		limit = devCallWait
	}
	r, err := ask(do, limit)
	if err != nil {
		return fail(err.Error())
	}
	if do == "start" || do == "restart" {
		waited := false
		for late := time.Now().Add(devUpWait); r.State == "starting" && time.Now().Before(late); waited = true {
			time.Sleep(devPollEvery)
			if r, err = ask("get", devCallWait); err != nil {
				return fail(err.Error())
			}
		}
		if r.State != "up" {
			fmt.Fprintln(stderr, r.Text)
			if waited && r.State == "starting" {
				fmt.Fprintf(stderr, "It hasn't answered in %v. \"inout dev\" says how it is.\n", devUpWait)
			}
			return 1
		}
	}
	fmt.Fprintln(stdout, r.Text)
	return 0
}

// parseDev is what args ask for, and what the server is sent.
func parseDev(args []string) (do string, a devArgs, err error) {
	if len(args) == 0 {
		return "list", a, nil
	}
	do, args = args[0], args[1:]
	switch do {
	case "list":
		if len(args) > 0 {
			return do, a, fmt.Errorf("list takes nothing after it")
		}
		return do, a, nil
	case "start", "restart", "stop", "remove":
		if len(args) != 1 || strings.HasPrefix(args[0], "-") {
			return do, a, fmt.Errorf("say which one: inout dev %s <name>", do)
		}
		a.Name = args[0]
		return do, a, nil
	case "add":
	default:
		return do, a, fmt.Errorf("can't %q: it's list, start, restart, stop, add or remove", do)
	}
	var e devservers.Entry
	port := ""
	texts := map[string]*string{"--port": &port, "--folder": &e.Folder, "--url": &e.URL}
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		to := texts[name]
		switch {
		case args[i] == "--":
			e.Command = args[i+1:]
			i = len(args)
		case args[i] == "--per-worktree":
			e.PerWorktree = true
		case to != nil && joined:
			*to = value
		case to != nil && i+1 < len(args) && args[i+1] != "--":
			i++
			*to = args[i]
		case to != nil:
			return do, a, fmt.Errorf("%s needs something after it", name)
		case strings.HasPrefix(args[i], "-"):
			return do, a, fmt.Errorf("don't know %s", args[i])
		case e.Name != "":
			return do, a, fmt.Errorf("the command goes after --, such as: inout dev add web --port 5173 -- npm run dev")
		default:
			e.Name = args[i]
		}
	}
	if port != "" {
		if e.Port, err = strconv.Atoi(port); err != nil || e.Port < 1 {
			return do, a, fmt.Errorf("--port is a number from 1 to 65535, not %q", port)
		}
	}
	if err := e.CheckNew(); err != nil {
		return do, a, err
	}
	a.Name, a.Entry = e.Name, &e
	return do, a, nil
}
