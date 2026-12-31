package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/savedcommands"
)

var commandsFlags = []flagDoc{
	{"--name", "<name>", "What it does, in a few words: Release an episode"},
	{"--replace", "", "Change the command that has that name. The user is shown what it was and can put it back"},
}

var commandsUsage = usage{
	what: "Lists this project's saved commands, or saves one. The user has the same list in the palette, where they fill in the blanks. " +
		"A blank is a word in curly brackets where a part changes each time, such as {number}. " +
		"Save one when the user asks for it. What you save is marked as yours until they've used it, and only they can remove one. " +
		"One that has a password or key in it is refused: put a blank there.",
	forms: []string{
		`inout commands list`,
		`inout commands save --name <name> [--replace] "<command>"`,
	},
	flags: commandsFlags,
	examples: []string{
		`inout commands save --name "Release an episode" "npm run publish -- --episode {number} --at {time}"`,
	},
}

// commandsArgs is what the commands op is sent, as the server has it.
type commandsArgs struct {
	Do      string `json:"do"`
	Name    string `json:"name,omitempty"`
	Text    string `json:"text,omitempty"`
	Replace bool   `json:"replace,omitempty"`
}

// Commands is `inout commands`: the project's saved commands. It returns 2 for
// arguments that make no sense, and 1 outside an InOut tab or when the server
// says no.
func Commands(args []string, stdout, stderr io.Writer, env func(string) string) int {
	if len(args) > 0 && isHelp(args[0]) {
		return showHelp(stdout, commandsUsage)
	}
	a, err := parseCommands(args)
	if err != nil {
		return refuse(stderr, "commands", err.Error(), commandsUsage)
	}
	fail := func(why string) int {
		fmt.Fprintln(stderr, "inout commands: "+why)
		return 1
	}
	tab := env("INOUT_TAB_ID")
	if tab == "" {
		return fail("not running in an InOut tab")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var answer string
	if err := call(ctx, "commands", tab, a, &answer); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, answer)
	return 0
}

// parseCommands is args as the server is sent them.
func parseCommands(args []string) (commandsArgs, error) {
	var a commandsArgs
	if len(args) == 0 {
		return a, errors.New("say list or save")
	}
	a.Do = args[0]
	var words []string
	for i := 1; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		switch {
		case args[i] == "--replace":
			a.Replace = true
		case name == "--name" && joined:
			a.Name = value
		case name == "--name" && i+1 < len(args):
			i++
			a.Name = args[i]
		case name == "--name":
			return a, errors.New("--name needs something after it")
		case strings.HasPrefix(args[i], "--"):
			return a, fmt.Errorf("don't know %s", name)
		default:
			words = append(words, args[i])
		}
	}
	switch a.Do {
	case "list":
		if len(args) > 1 {
			return a, errors.New("list takes nothing after it")
		}
		return a, nil
	case "save":
	default:
		return a, fmt.Errorf("don't know %s: it's list or save", a.Do)
	}
	switch {
	case len(words) == 0:
		return a, errors.New("it needs the command to save")
	case len(words) > 1:
		return a, errors.New("put the whole command in quotes, as one")
	case a.Name == "":
		return a, errors.New("it needs a --name")
	}
	tidy, err := savedcommands.Ask{Name: a.Name, Text: words[0]}.Tidy()
	if err != nil {
		return a, err
	}
	a.Name, a.Text = tidy.Name, tidy.Text
	return a, nil
}
