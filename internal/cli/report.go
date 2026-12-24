package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

var reportFlags = []flagDoc{
	{"--session", "<id>", "The agent's own id for the conversation, which InOut keeps to resume it. Only for an agent InOut started"},
}

var reportUsage = usage{
	what: "Says what the agent in this tab is doing, so InOut can show it. It's for agents other than Claude, run from the agent's own hooks or a script. A Claude's tab refuses it, as InOut knows already. " +
		"The message is shown for needs_you (what you're asking) and error (why it stopped). paused is for a turn the user stopped, and idle for an agent waiting at its prompt with nothing to say. " +
		"An agent that prints OSC 7501 itself doesn't need this. It never starts a server.",
	forms: []string{
		`inout report ` + strings.Join(reportStates, "|") + ` ["<message>"] [--session <id>]`,
		`inout report --session <id>`,
	},
	flags: reportFlags,
	examples: []string{
		`inout report working`,
		`inout report needs_you "Approve the migration?"`,
		`make; inout report done`,
	},
}

// reportStates are the states inout report takes, as the server has them.
var reportStates = []string{"working", "needs_you", "done", "error", "paused", "idle"}

// reportWait is all the time inout report gives the server.
const reportWait = 3 * time.Second

// reportArgs is what the report op is sent.
type reportArgs struct {
	State   string `json:"state"`
	Message string `json:"message"`
	Session string `json:"session"`
}

// Report is `inout report`, which says what the agent in its tab is doing. It
// prints the server's answer. It returns 2 for arguments that make no sense,
// and 1 outside an InOut tab or when the server refuses or doesn't answer.
func Report(args []string, stdout, stderr io.Writer, env func(string) string) int {
	if len(args) > 0 && isHelp(args[0]) {
		return showHelp(stdout, reportUsage)
	}
	var a reportArgs
	var words []string
	given := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value, joined := strings.CutPrefix(arg, "--session=")
		switch {
		case arg == "--":
			words = append(words, args[i+1:]...)
			i = len(args)
		case arg == "--session" && i+1 < len(args):
			i++
			a.Session, given = args[i], true
		case joined:
			a.Session, given = value, true
		case strings.HasPrefix(arg, "--"):
			if arg == "--session" {
				return refuse(stderr, "report", "--session needs an id", reportUsage)
			}
			return refuse(stderr, "report", "don't know "+arg, reportUsage)
		default:
			words = append(words, arg)
		}
	}
	if given && a.Session == "" {
		return refuse(stderr, "report", "--session needs an id", reportUsage)
	}
	if len(words) > 0 {
		a.State, a.Message = words[0], strings.Join(words[1:], " ")
	}
	if !slices.Contains(reportStates, a.State) && (len(words) > 0 || !given) {
		return refuse(stderr, "report", "say what it's doing: "+strings.Join(reportStates, ", "), reportUsage)
	}
	fail := func(why string) int {
		fmt.Fprintln(stderr, "inout report: "+why)
		return 1
	}
	tab := env("INOUT_TAB_ID")
	if tab == "" {
		return fail("not running in an InOut tab, so there's no tab to report on")
	}
	ctx, cancel := context.WithTimeout(context.Background(), reportWait)
	defer cancel()
	var answer string
	if err := call(ctx, "report", tab, a, &answer); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, answer)
	return 0
}
