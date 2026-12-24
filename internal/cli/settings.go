package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// settingsFlags are the flags of inout settings.
var settingsFlags = []flagDoc{
	{"--project", "<project>", "Whose settings, by id or name, or this for the project this tab is in"},
	{"--clear", "", "Take the setting out, so your main settings count again"},
	{"--if-empty", "", "Set it only when the project has none of its own, and leave one that's there"},
}

var settingsUsage = usage{
	what:  "Lists a project's settings, with what each is for and where its value came from, or changes one and says how to undo it. Main agents can change any project's, and the other sessions in a project can read them. It prints JSON.",
	forms: []string{"inout settings --project <project> [<name> [<value>]] [--clear] [--if-empty]"},
	flags: settingsFlags,
	examples: []string{
		"inout settings --project this",
		`inout settings --project this about "Rings when the eggs are done."`,
		`inout settings --project "Kitchen timer" notify off`,
		"inout settings --project this model --clear",
	},
}

// settingsArgs is what the settings op is sent.
type settingsArgs struct {
	Project string  `json:"project,omitempty"`
	Name    string  `json:"name,omitempty"`
	Value   *string `json:"value,omitempty"`
	Clear   bool    `json:"clear,omitempty"`
	IfEmpty bool    `json:"ifEmpty,omitempty"`
}

// readSettingsArgs is args as the settings op takes them, or why they make no
// sense. The value may be several words, or "" for an empty one.
func readSettingsArgs(args []string) (a settingsArgs, why string) {
	var words []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--clear":
			a.Clear = true
		case args[i] == "--if-empty":
			a.IfEmpty = true
		case args[i] == "--project":
			if i++; i == len(args) {
				return a, "--project needs a project"
			}
			a.Project = args[i]
		case strings.HasPrefix(args[i], "--"):
			return a, "don't know " + args[i]
		default:
			words = append(words, args[i])
		}
	}
	if len(words) > 0 {
		a.Name = words[0]
	}
	if len(words) > 1 {
		value := strings.Join(words[1:], " ")
		a.Value = &value
	}
	switch {
	case a.Clear && a.Name == "":
		return a, "say which setting to clear"
	case a.Clear && a.Value != nil:
		return a, "give a value or --clear, not both"
	case a.IfEmpty && a.Value == nil:
		return a, "--if-empty goes with a value"
	}
	return a, ""
}

// Settings is `inout settings`, which an agent runs to read a project's
// settings or change one, as its own tab. It never starts a server; outside an
// InOut tab, or when nothing was changed, it says why on stderr and returns 1.
func Settings(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("settings", stderr)
	if hasHelp(args) {
		return showHelp(stdout, settingsUsage)
	}
	a, why := readSettingsArgs(args)
	if why != "" {
		return refuse(stderr, "settings", why, settingsUsage)
	}
	tab, ok := callerTab(env)
	if !ok {
		return fail("not running in an InOut tab")
	}
	var answer json.RawMessage
	if err := ask("settings", tab, a, &answer); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, string(answer))
	return 0
}
