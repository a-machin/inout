package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/AaronMachin/inout/internal/acts"
)

// actFlags are the flags of inout act.
var actFlags = []flagDoc{
	{"--beside", "<tab>", "The other tab, for split-pane and swap-panes (this one without it)"},
	{"--side", "<side>", "Where split-pane puts it: right, left, up or down. For resize-pane: wider, narrower, taller or shorter"},
	{"--name", "<name>", "The new name, for rename-tab"},
	{"--project", "<project>", "Where to, for move-tab (the top level without it)"},
	{"--confirmed", "<words>", "What the user said to allow it, when close-tab asks for that"},
}

var actUsage = usage{
	what:  "Runs one of InOut's own actions, or a plugin's command, in the window the user last typed in, and says how to undo it. With no action it lists them, with those that take the user somewhere apart: only run one of those when they asked to go. A tab is its id, its number in this project or its name.",
	forms: []string{"inout act", "inout act <action> [<tab, project or heading>] " + synopsis(actFlags)},
	flags: actFlags,
	examples: []string{
		"inout act split-pane 4 --beside 2",
		"inout act fold kitchen-timer",
		"inout act board",
		"inout act reopen-tab",
	},
}

// actArgs is what the act op is sent.
type actArgs struct {
	Action    string `json:"action,omitempty"`
	On        string `json:"on,omitempty"`
	Beside    string `json:"beside,omitempty"`
	Side      string `json:"side,omitempty"`
	Name      string `json:"name,omitempty"`
	Project   string `json:"project,omitempty"`
	Confirmed string `json:"confirmed,omitempty"`
}

// readAct is args as the act op takes them, or why they make no sense. What
// the action is about may be several words, such as a heading.
func readAct(args []string) (a actArgs, why string) {
	set := map[string]*string{"--beside": &a.Beside, "--side": &a.Side, "--name": &a.Name, "--project": &a.Project, "--confirmed": &a.Confirmed}
	var words []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "--") {
			words = append(words, args[i])
			continue
		}
		to := set[args[i]]
		if to == nil {
			return a, "don't know " + args[i]
		}
		if i+1 == len(args) {
			return a, args[i] + " needs a value"
		}
		i++
		*to = args[i]
	}
	if len(words) == 0 {
		if len(args) > 0 {
			return a, "say which action"
		}
		return a, ""
	}
	a.Action, a.On = words[0], strings.Join(words[1:], " ")
	return a, ""
}

// Act is `inout act [<action> [<tab, project or heading>] [flags]]`, which any
// agent runs to do one of InOut's actions, as its own tab. It prints what was
// done, or the list of actions. It never starts a server; outside an InOut
// tab, or when nothing was done, it says why on stderr and returns 1.
func Act(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("act", stderr)
	if hasHelp(args) {
		return showHelp(stdout, actUsage)
	}
	a, why := readAct(args)
	if why != "" {
		return refuse(stderr, "act", why, actUsage)
	}
	tab, ok := callerTab(env)
	if !ok {
		return fail("not running in an InOut tab")
	}
	var answer string
	wait := commandWait
	if _, own := acts.Find(a.Action); !own && a.Action != "" {
		wait = answerWait // a plugin's command may ask in InOut's window first
	}
	if err := askWithin(wait, "act", tab, a, &answer); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, answer)
	return 0
}
