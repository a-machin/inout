package cli

import (
	"fmt"
	"io"
	"strings"
)

// flagDoc is one flag of a command: its name with the dashes, the value it
// takes ("" for none) and what it does. A command's parser reads its flags
// from a table of these, and its usage is printed from the same table, so
// the two can't drift.
type flagDoc struct {
	name, value, what string
}

// usage is one command's help: what it does, the forms it is run in, its
// flags and examples.
type usage struct {
	what     string
	forms    []string
	flags    []flagDoc
	examples []string
}

// String is the usage as printed by --help.
func (u usage) String() string {
	var b strings.Builder
	for i, form := range u.forms {
		if i == 0 {
			b.WriteString("usage: ")
		} else {
			b.WriteString("       ")
		}
		b.WriteString(form + "\n")
	}
	b.WriteString("\n" + u.what + "\n")
	if len(u.flags) > 0 {
		b.WriteString("\nFlags:\n")
		width := 0
		for _, f := range u.flags {
			width = max(width, len(f.label()))
		}
		for _, f := range u.flags {
			fmt.Fprintf(&b, "  %-*s  %s\n", width, f.label(), f.what)
		}
	}
	if len(u.examples) > 0 {
		b.WriteString("\nExamples:\n")
		for _, e := range u.examples {
			b.WriteString("  " + e + "\n")
		}
	}
	return b.String()
}

// label is the flag as it is written: --label <name>.
func (f flagDoc) label() string {
	if f.value == "" {
		return f.name
	}
	return f.name + " " + f.value
}

// synopsis is a command's flags as one line of optional parts:
// [--under] [--label <name>].
func synopsis(flags []flagDoc) string {
	var parts []string
	for _, f := range flags {
		parts = append(parts, "["+f.label()+"]")
	}
	return strings.Join(parts, " ")
}

// findFlag is the flag in flags called name.
func findFlag(flags []flagDoc, name string) (flagDoc, bool) {
	for _, f := range flags {
		if f.name == name {
			return f, true
		}
	}
	return flagDoc{}, false
}

// flagNames are the names of flags.
func flagNames(flags []flagDoc) []string {
	var names []string
	for _, f := range flags {
		names = append(names, f.name)
	}
	return names
}

// isHelp is whether arg asks for help.
func isHelp(arg string) bool { return arg == "-h" || arg == "--help" }

// hasHelp is whether any of args asks for help.
func hasHelp(args []string) bool {
	for _, a := range args {
		if isHelp(a) {
			return true
		}
	}
	return false
}

// hint closes every usage mistake.
const hint = `Run "inout help" to list every command.`

// refuse is what a usage mistake prints on stderr: why (when there is
// something to say), the usage of the command it was for, and where to
// find the rest. It returns 2.
func refuse(stderr io.Writer, name, why string, u usage) int {
	if why != "" {
		fmt.Fprintln(stderr, "inout "+name+": "+why)
	}
	fmt.Fprint(stderr, u.String()+"\n"+hint+"\n")
	return 2
}

// showHelp prints u on stdout and returns 0.
func showHelp(stdout io.Writer, u usage) int {
	fmt.Fprint(stdout, u.String())
	return 0
}

// command is one line of inout help.
type command struct {
	name, what string
}

// commands are what inout help lists, in the order main's switch has them.
var commands = []command{
	{"inout", "Open the InOut window (the default with no command)"},
	{"keys", "Show what InOut receives for each key you press, for checking a rebind"},
	{"version", "Print this build's version"},
	{"restart", "Swap a running server for the installed build; tabs carry on"},
	{"look", `Flag this tab as needing the user, with one line saying why, or clear the flag`},
	{"report", "Say what the agent in this tab is doing, for one that isn't Claude"},
	{"wait", "Have InOut wake this session when something happens, in place of sleeping or looking"},
	{"dev", "A project's dev servers: list them, or start, restart or stop one its sessions share"},
	{"commands", "List this project's saved commands, or save one with blanks for the parts that change"},
	{"goes", "Start several sessions on one job, each going about it differently, once the user has said yes"},
	{"tour", "Give the user a tour of the change this session made, when they've asked for one"},
	{"offer", "Show the user a file in a pop-up and print what they picked"},
	{"tab", "Open a tab (a shell, or a Claude session with a first prompt), or reopen one that closed"},
	{"act", "Run one of InOut's own actions by name: split tabs, fold, open the board, or list them all"},
	{"settings", "List InOut's settings or a project's, change one, or undo a change"},
	{"goto", "Take the window the user last typed in to a tab"},
	{"notes-path", "Print the full path of this tab's notes file"},
	{"plugin", "Install, list, remove or check plugins, or turn one off or on"},
	{"setup", "Check InOut's setup and fix what's wrong, saying what changed"},
	{"config", "Save your settings, themes, agents and roles as one file, or load one from another computer"},
	{"project", "Write a project to a plain folder you can read without InOut"},
	{"improve", "Keep the history of your instruction files, and apply what a weekly run proposes"},
	{"update", "Build and install the newest release from InOut's own clone"},
	{"perf", "Say when InOut was slow, and why"},
	{"install-claude", "Another name for setup"},
	{"help", "Show this list, or the usage of one command"},
}

// internalCommands are run by InOut or Claude Code rather than by hand.
var internalCommands = []command{
	{"server", "The InOut server"},
	{"hold", "Holds one tab's program (the server starts it)"},
	{"hook", "Claude Code's hook handler"},
	{"usage", "Passes on the week's usage from a status line script, for budgets"},
	{"plugin-hook", "Runs the Claude Code hooks plugins declare"},
	{"edit-draft", "Claude Code's editor in a Claude tab: improves a prompt for InOut, or opens your own"},
	{"mcp", "The MCP server Claude Code starts"},
	{"shared-tools", "Runs every session's InOut tools (the server starts it)"},
	{"forum", "A project's forum, where you read and post (the server starts it in the forum tab)"},
	{"board", "A project's board of cards (the server starts it in the board tab)"},
	{"builtin", "Runs a plugin built into InOut"},
	{"notification-clicked", "Goes to the session a desktop notification was about"},
	{"deliveries", "Hands deliveries to the Claude session in a tab (run by the mod in each tab)"},
}

// helpList is what inout help prints.
func helpList() string {
	var b strings.Builder
	b.WriteString("InOut keeps your tabs (shells, Claude Code, nvim) running when its window closes.\n\n")
	b.WriteString("usage: inout [<command>]\n\n")
	b.WriteString("Commands:\n")
	writeCommands(&b, commands)
	b.WriteString("\nRun by InOut or Claude Code, not by hand:\n")
	writeCommands(&b, internalCommands)
	b.WriteString("\nRun \"inout help <command>\" for a command's flags and an example.\n")
	return b.String()
}

func writeCommands(b *strings.Builder, list []command) {
	width := 0
	for _, c := range list {
		width = max(width, len(c.name))
	}
	for _, c := range list {
		fmt.Fprintf(b, "  %-*s  %s\n", width, c.name, c.what)
	}
}

// usages is the usage of each command that takes arguments, by the words
// that name it. Each lives beside the code that parses its arguments.
var usages = map[string]usage{
	"project":          projectUsage,
	"project export":   projectExportUsage,
	"tab":              tabUsage,
	"tab new":          tabNewUsage,
	"tab closed":       tabClosedUsage,
	"tab reopen":       tabReopenUsage,
	"look":             lookUsage,
	"report":           reportUsage,
	"wait":             waitUsage,
	"dev":              devUsage,
	"commands":         commandsUsage,
	"goes":             goesUsage,
	"tour":             tourUsage,
	"deliveries":       deliveriesUsage,
	"deliveries watch": deliveriesWatchUsage,
	"deliveries ack":   deliveriesAckUsage,
	"deliveries claim": deliveriesClaimUsage,
	"offer":            offerUsage,
	"goto":             gotoUsage,
	"act":              actUsage,
	"settings":         settingsUsage,
	"notes-path":       notesPathUsage,
	"plugin":           pluginUsage,
	"plugin install":   pluginInstallUsage,
	"plugin list":      pluginListUsage,
	"plugin remove":    pluginRemoveUsage,
	"plugin off":       pluginOffUsage,
	"plugin on":        pluginOnUsage,
	"plugin doctor":    pluginDoctorUsage,
	"install-claude":   setupUsage,
	"setup":            setupUsage,
	"config":           configUsage,
	"config save":      configSaveUsage,
	"config load":      configLoadUsage,
	"config undo":      configUndoUsage,
	"update":           updateUsage,
	"perf":             perfUsage,
	"restart":          restartUsage,
	"keys":             keysUsage,
	"version":          versionUsage,
	"help":             helpUsage,
}

var (
	restartUsage = usage{
		what:     "Asks a running server to restart, so it is replaced by the build now installed. Tabs carry on. With no server running there is nothing to do.",
		forms:    []string{"inout restart"},
		examples: []string{"inout restart"},
	}
	keysUsage = usage{
		what:     "Shows each key you press as InOut receives it. Useful for finding the name to use in the keys setting.",
		forms:    []string{"inout keys"},
		examples: []string{"inout keys"},
	}
	versionUsage = usage{
		what:     "Prints this build's version. With --holders it lists each tab's holder, the process that keeps the tab's program running, and whether it's the small one made for that or inout itself.",
		forms:    []string{"inout version [--holders]"},
		examples: []string{"inout version", "inout version --holders"},
	}
	helpUsage = usage{
		what:     "Lists every command, or shows the usage of one.",
		forms:    []string{"inout help [<command> [<subcommand>]]"},
		examples: []string{"inout help", "inout help tab new"},
	}
)

// Help is `inout help [<command> [<subcommand>]]`, also `inout --help` and
// `inout -h`: the list of every command, or the usage of the one named. It
// returns 0; a command that doesn't exist gets the list on stderr and 2.
func Help(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, helpList())
		return 0
	}
	if u, ok := lookupUsage(args); ok {
		return showHelp(stdout, u)
	}
	if what, ok := internalHelp[args[0]]; ok {
		fmt.Fprintf(stdout, "inout %s: %s\n", args[0], what)
		return 0
	}
	if args[0] == "inout" {
		fmt.Fprintln(stdout, "inout: Opens the InOut window. Run it with no command.")
		return 0
	}
	for _, c := range append(append([]command{}, commands...), internalCommands...) {
		if c.name == args[0] {
			fmt.Fprintf(stdout, "inout %s: %s.\nIt is run by InOut rather than by hand.\n", c.name, strings.TrimSuffix(c.what, "."))
			return 0
		}
	}
	return UnknownCommand(args[0], stderr)
}

// internalHelp is what inout help says about the commands Claude Code runs.
var internalHelp = map[string]string{
	"hook":        "Run by Claude Code in every InOut tab; reads the hook event on stdin.",
	"usage":       "Run by a status line script with Claude Code's status line input on stdin. It gives InOut how much of the week's usage is gone, for a project's budget, and prints nothing.",
	"plugin-hook": "Run by Claude Code in every InOut tab for PreToolUse, Stop and SessionStart; runs the hooks plugins declare and reads the event on stdin.",
	"mcp":         "Run by Claude Code as the inout MCP server.",
}

// lookupUsage finds the usage for the longest run of words in args that
// has one: "tab new" before "tab".
func lookupUsage(args []string) (usage, bool) {
	for n := min(len(args), 2); n >= 1; n-- {
		if u, ok := usages[strings.Join(args[:n], " ")]; ok {
			return u, true
		}
	}
	return usage{}, false
}

// UnknownCommand is what inout prints for a command it doesn't have: that,
// then the list of commands, all on stderr. It returns 2.
func UnknownCommand(name string, stderr io.Writer) int {
	fmt.Fprintf(stderr, "inout: unknown command %q\n\n%s", name, helpList())
	return 2
}

// NoArguments handles help and stray arguments for a command that takes
// none (keys, version, restart). done is whether it has dealt with args:
// code is then what to exit with.
func NoArguments(name string, args []string, stdout, stderr io.Writer) (code int, done bool) {
	switch {
	case hasHelp(args):
		return showHelp(stdout, usages[name]), true
	case len(args) > 0:
		return refuse(stderr, name, "takes no arguments, not "+args[0], usages[name]), true
	}
	return 0, false
}
