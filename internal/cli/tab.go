package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/timetext"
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
	{"--agent", "<id>", "Start this agent in the tab (codex, or one with a file in ~/.config/inout/agents)"},
	{"--model", "<name>", "Start the agent, or Claude, on this model"},
	{"--prompt", "<text>", "Start the agent with this first prompt (the default agent without --agent)"},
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
		"--agent":  func(v string) { a.Agent = v; a.runsAgent() },
		"--model":  func(v string) { a.Model = v; a.runsAgent() },
		"--prompt": func(v string) { a.Prompt = v; a.runsAgent() },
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
		`inout tab new --under --agent codex --prompt "Review the plan in docs/plan.md"`,
		`inout tab new --cwd ~/project --label "Logs"`,
		`inout tab new --group deploy`,
	},
}

var tabUsage = usage{
	what:     "Opens a tab, lists the tabs that closed recently, or reopens one. Run inout tab <subcommand> --help for each one's usage.",
	forms:    []string{"inout tab new " + synopsis(tabNewFlags), "inout tab closed [--all]", "inout tab reopen [<n>|<id>]"},
	examples: append(slices.Clone(tabNewUsage.examples), tabReopenUsage.examples...),
}

// newTabArgs is what the new-tab op is sent.
type newTabArgs struct {
	Kind   string `json:"kind"`
	Cwd    string `json:"cwd,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Name   string `json:"name,omitempty"`
	Group  string `json:"group,omitempty"`
	Under  bool   `json:"under,omitempty"`
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
}

// runsAgent makes the tab an agent's, unless --claude already said which.
func (a *newTabArgs) runsAgent() {
	if a.Kind != "claude" {
		a.Kind = "agent"
	}
}

// Tab is `inout tab new [--under] [--claude <prompt>] [--agent <id>]
// [--model <name>] [--prompt <text>] [--label <name>] [--cwd <dir>]
// [--group <name>]` (the floatterm's floatterm-tab flags, and
// --group), which Claude runs to open a tab beside its own, or under it with
// --under, without moving anyone's focus. --claude starts Claude in it with
// that first prompt (a shell without), --label names it, --cwd starts it in
// another folder (this tab's by default) and --group puts it in that group.
// --agent, --model and --prompt start any agent the same way. It prints the new
// tab's id, and on stderr what its agent couldn't be given. It never starts a
// server; outside an InOut
// tab, or with no server answering, it says so on stderr and returns 1.
func Tab(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("tab", stderr)
	switch {
	case len(args) == 0:
		return refuse(stderr, "tab", "", tabUsage)
	case isHelp(args[0]):
		return showHelp(stdout, tabUsage)
	case args[0] == "closed":
		return tabClosed(args[1:], stdout, stderr, env)
	case args[0] == "reopen":
		return tabReopen(args[1:], stdout, stderr, env)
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
		return fail("not running in an InOut tab, so there's no window to open it in")
	}
	var id string
	if err := ask("new-tab", tab, a, &id); err != nil {
		return fail(err.Error())
	}
	id, missing, _ := strings.Cut(id, "\n")
	fmt.Fprintln(stdout, id)
	if missing != "" {
		fmt.Fprintln(stderr, "inout tab: "+missing)
	}
	return 0
}

// helpFlag is the one flag tab reopen takes.
var helpFlag = []flagDoc{{"--help", "", "Show this usage"}}

// tabClosedFlags are tab closed's.
var tabClosedFlags = append([]flagDoc{{"--all", "", "List every tab closed in the last 90 days, each with its id instead of a number"}}, helpFlag...)

var tabClosedUsage = usage{
	what:     "Lists the tabs that closed recently, newest first, each with its number for inout tab reopen (0 is the newest), when it closed, its name, its folder and why it closed. With --all, those that have dropped off that list too, each with its id. It needs an InOut tab to run in, and never starts a server.",
	forms:    []string{"inout tab closed [--all]"},
	flags:    tabClosedFlags,
	examples: []string{"inout tab closed", "inout tab closed --all | grep deploy"},
}

var tabReopenUsage = usage{
	what:     "Reopens a tab that closed recently: the newest, or number n from inout tab closed (0 is the newest), or the one with that id from inout tab closed --all. A Claude tab carries on its conversation, and so does another agent's when InOut knows which it was. Any other tab comes back as a fresh shell in its folder. It goes back where it was, without moving the user's focus, and prints its new id. It needs an InOut tab to run in, and never starts a server.",
	forms:    []string{"inout tab reopen [<n>|<id>]"},
	flags:    helpFlag,
	examples: []string{"inout tab reopen", "inout tab reopen 2", "inout tab reopen 53da8ac9b83397df"},
}

// tabUsages is the usage of tab closed and tab reopen, by subcommand.
var tabUsages = map[string]usage{"closed": tabClosedUsage, "reopen": tabReopenUsage}

// closedTab is one entry of the closed-tabs op's answer.
type closedTab struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Emoji  string `json:"emoji"`
	Cwd    string `json:"cwd"`
	At     int64  `json:"at"`
	Reason string `json:"reason"`
}

// tabClosed is `inout tab closed`: the closed tabs, one per line, as
// "<n>  <when>  <emoji> <name>  <folder>  <why>", or "No closed tabs". With
// --all it has those only the permanent record still has too, and each
// starts with its id.
func tabClosed(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("tab closed", stderr)
	if hasHelp(args) {
		return showHelp(stdout, tabClosedUsage)
	}
	all := false
	for _, a := range args {
		if a != "--all" {
			return refuse(stderr, "tab closed", "don't know "+a, tabClosedUsage)
		}
		all = true
	}
	tab, ok := callerTab(env)
	if !ok {
		return fail("not running in an InOut tab, so there's no InOut to ask")
	}
	var list []closedTab
	if err := ask("closed-tabs", tab, struct {
		All bool `json:"all,omitempty"`
	}{all}, &list); err != nil {
		return fail(err.Error())
	}
	if len(list) == 0 {
		fmt.Fprintln(stdout, "No closed tabs")
		return 0
	}
	home, _ := os.UserHomeDir()
	set, _ := settings.Load(paths.Settings()) // the defaults when it can't be read
	timetext.Use(set.Clock)
	now := time.Now()
	for i, c := range list {
		name := c.Name
		if c.Emoji != "" {
			name = c.Emoji + " " + name
		}
		which := strconv.Itoa(i)
		if all {
			which = c.ID
		}
		line := fmt.Sprintf("%s  %s  %s  %s", which, closedWhen(time.UnixMilli(c.At), now), name, tilde(c.Cwd, home))
		if c.Reason != "" {
			line += "  " + c.Reason
		}
		fmt.Fprintln(stdout, line)
	}
	return 0
}

// closedWhen is when t was: the time, after "yesterday" or the day and month
// when it wasn't today.
func closedWhen(t, now time.Time) string {
	t = t.In(now.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case !t.Before(today):
		return timetext.Time(t)
	case !t.Before(today.AddDate(0, 0, -1)):
		return "yesterday " + timetext.Time(t)
	}
	return timetext.DayTime(t)
}

// tabID is a tab's id: 16 hex digits. It may be all numbers, and no list of
// closed tabs is long enough for a number like it.
var tabID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// tabReopen is `inout tab reopen [<n>|<id>]`: it reopens closed tab n (0, the
// newest, by default), or the one whose old id is id, and prints the id of the tab now open. A
// conversation already open elsewhere, or a folder that has gone, is said
// on stderr.
func tabReopen(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("tab reopen", stderr)
	if hasHelp(args) {
		return showHelp(stdout, tabReopenUsage)
	}
	n, id := 0, ""
	switch {
	case len(args) > 1:
		return refuse(stderr, "tab reopen", "give one number or id at most", tabReopenUsage)
	case len(args) == 1 && tabID.MatchString(args[0]):
		id = args[0]
	case len(args) == 1:
		v, err := strconv.Atoi(args[0])
		if err != nil || v < 0 {
			return refuse(stderr, "tab reopen", args[0]+" isn't a number or an id from inout tab closed", tabReopenUsage)
		}
		n = v
	}
	tab, ok := callerTab(env)
	if !ok {
		return fail("not running in an InOut tab, so there's no window to open it in")
	}
	var got struct {
		ID       string `json:"id"`
		Existing bool   `json:"existing"`
		Moved    string `json:"moved"`
		Folder   string `json:"folder"`
	}
	if id != "" {
		n = -1 // for a server from before ids, which must refuse and not reopen the newest
	}
	if err := ask("reopen-tab", tab, struct {
		Index int    `json:"index"`
		ID    string `json:"id,omitempty"`
	}{n, id}, &got); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, got.ID)
	switch {
	case got.Existing:
		fmt.Fprintln(stderr, "inout tab reopen: it is already open in another tab (its id is above), so nothing was reopened")
	case got.Moved != "":
		fmt.Fprintln(stderr, "inout tab reopen: "+got.Moved+" has gone, so it opened in "+cmp.Or(got.Folder, "the home folder"))
	}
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
func ask(op, tab string, args, out any) error { return askWithin(commandWait, op, tab, args, out) }

// askWithin is ask giving the server up to wait.
func askWithin(wait time.Duration, op, tab string, args, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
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
