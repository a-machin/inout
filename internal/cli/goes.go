package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/goes"
)

var goesFlags = []flagDoc{
	{"--name", "<name>", "What to call it, in a word or two: Recipe filter"},
	{"--way", "<way>", "One way to go about it, in a sentence. Give it two to four times"},
	{"--size", "<small|large>", "How big one go is"},
	{"--direction", "<words>", "For a large job: what the user said about where it should go, in their words. They're shown it"},
}

var goesUsage = usage{
	what: "Starts two to four sessions on one job, each going about it differently in a folder and branch of its own, for the user to compare side by side and pick from. " +
		"It costs as many times one session as there are goes, so the user is asked first, every time. " +
		"Use it when they asked for it, or when the job could really go several ways and they'd know the right one by seeing them: a small thing, where several goes are still cheap, or a larger one they've given a clear direction on. " +
		"Don't when one way is plainly right, when a question to them would settle it, or to be thorough. " +
		"Run it in the background or let it take 15 minutes, as the question goes away if the command is stopped. " +
		"The goes start from the last commit where you are, so commit first. Nothing is merged. list says how they're getting on and which the user picked.",
	forms: []string{
		`inout goes start --name <name> --way <way> --way <way> [--way <way>] --size small|large [--direction <words>] "<the job>"`,
		`inout goes list`,
	},
	flags: goesFlags,
	examples: []string{
		`inout goes start --name "Recipe filter" --size small --way "A float over the list" --way "A row above the list" --way "A page of its own" "Let people filter the recipe list by time and type. docs/filter.md has the details."`,
	},
}

// goesCallWait is all the time inout goes start gives the server: the user's
// answer, which is waited for as long as any, and a worktree for each go.
const goesCallWait = 15 * time.Minute

// goesArgs is what the goes op is sent, as the server has it.
type goesArgs struct {
	Do string `json:"do"`
	goes.Ask
	Cwd string `json:"cwd,omitempty"`
}

// Goes is `inout goes`: several sessions on one job, once the user has said
// yes. It returns 2 for arguments that make no sense, and 1 outside an InOut tab
// or when the user or the server says no.
func Goes(args []string, stdout, stderr io.Writer, env func(string) string) int {
	if len(args) > 0 && isHelp(args[0]) {
		return showHelp(stdout, goesUsage)
	}
	a, err := parseGoes(args)
	if err != nil {
		return refuse(stderr, "goes", err.Error(), goesUsage)
	}
	fail := func(why string) int {
		fmt.Fprintln(stderr, "inout goes: "+why)
		return 1
	}
	tab := env("INOUT_TAB_ID")
	if tab == "" {
		return fail("not running in an InOut tab")
	}
	if a.Cwd, err = os.Getwd(); err != nil {
		return fail(err.Error())
	}
	ctx, cancel := context.WithTimeout(context.Background(), goesCallWait)
	defer cancel()
	var answer string
	if err := call(ctx, "goes", tab, a, &answer); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, answer)
	return 0
}

// parseGoes is args as the server is sent them.
func parseGoes(args []string) (goesArgs, error) {
	var a goesArgs
	var words []string
	way := ""
	texts := map[string]*string{"--name": &a.Name, "--way": &way, "--size": &a.Size, "--direction": &a.Direction}
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		to := texts[name]
		switch {
		case to != nil && joined:
			*to = value
		case to != nil && i+1 < len(args):
			i++
			*to = args[i]
		case to != nil:
			return a, fmt.Errorf("%s needs something after it", name)
		case strings.HasPrefix(args[i], "--"):
			return a, fmt.Errorf("don't know %s", args[i])
		default:
			words = append(words, args[i])
		}
		if name == "--way" {
			a.Ways, way = append(a.Ways, way), ""
		}
	}
	if len(words) == 0 {
		return a, errors.New("say start or list")
	}
	a.Do, words = words[0], words[1:]
	switch a.Do {
	case "list":
		if len(words) > 0 || a.Name != "" || len(a.Ways) > 0 {
			return a, errors.New("list takes nothing after it")
		}
		return a, nil
	case "start":
	default:
		return a, fmt.Errorf("don't know %s: it's start or list", a.Do)
	}
	a.Job = strings.Join(words, " ")
	tidy, err := a.Tidy()
	if err != nil {
		return a, err
	}
	a.Ask = tidy
	return a, a.WorthIt()
}
