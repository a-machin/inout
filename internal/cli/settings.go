package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// settingsFlags are the flags of inout settings.
var settingsFlags = []flagDoc{
	{"--project", "<project>", "Whose settings, by id or name, or this for the project this tab is in. Without it, InOut's own"},
	{"--clear", "", "Take the setting out, so its default counts, or for a project your main settings"},
	{"--if-empty", "", "Set it only when the project has none of its own, and leave one that's there"},
	{"--changes", "", "List the last changes, by you and by agents, with their ids"},
	{"--undo", "<id>", "Put back what that change changed"},
}

var settingsUsage = usage{
	what:  "Lists InOut's settings or a project's, says more of the one you name, or changes it and gives the change's id, which undoes it. A few settings, such as the programs InOut starts, ask in InOut's window first. Main agents can change any project's, and other sessions their own project's. It prints JSON.",
	forms: []string{"inout settings [--project <project>] [<name> [[--] <value>]] [--clear] [--if-empty]", "inout settings --changes", "inout settings --undo <id>"},
	flags: settingsFlags,
	examples: []string{
		"inout settings",
		"inout settings theme nord",
		`inout settings notifications.quiet 22:00-07:00`,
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
	Undo    string  `json:"undo,omitempty"`
	Changes bool    `json:"changes,omitempty"`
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
		case args[i] == "--changes":
			a.Changes = true
		case args[i] == "--undo":
			if i++; i == len(args) || args[i] == "" {
				return a, "--undo needs a change's id, which --changes lists"
			}
			a.Undo = args[i]
		case args[i] == "--project":
			if i++; i == len(args) {
				return a, "--project needs a project"
			}
			a.Project = args[i]
		case args[i] == "--":
			words, i = append(words, args[i+1:]...), len(args)
		case strings.HasPrefix(args[i], "--") && len(words) > 0: // it isn't said back, as it could be a password
			return a, "a value that starts with -- goes after a -- by itself"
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
	case a.IfEmpty && (a.Value == nil || a.Project == ""):
		return a, "--if-empty goes with a value and a --project"
	case (a.Undo != "" || a.Changes) && (a.Name != "" || a.Project != "" || a.Clear || a.Undo != "" && a.Changes):
		return a, "--undo and --changes go by themselves"
	}
	return a, ""
}

// Settings is `inout settings`, which an agent runs to read InOut's
// settings or a project's, or change one, as its own tab. It never starts a server; outside an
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
	wait := commandWait
	if a.Value != nil || a.Clear || a.Undo != "" {
		wait = answerWait // it may ask in InOut's window first
	}
	if err := askWithin(wait, "settings", tab, a, &answer); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, string(answer))
	return 0
}
