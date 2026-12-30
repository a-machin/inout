package shellcmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Run is a program a command would start.
type Run struct {
	// Words are the program and its arguments, past what only starts it, such
	// as nohup or timeout.
	Words []string
	// Set are the variables set for it, as NAME=value.
	Set []string
	// Dir is the folder it starts in, "" when that can't be told.
	Dir string
}

// Runs is the programs that command, typed in the folder dir, would start, in
// order. It leaves out those in $(...) and here-documents, which say nothing
// of a program that goes on running.
func Runs(command, dir string) []Run { return runsIn(command, dir, nil, 0) }

// RunsWords is Runs for a program started without a shell, by its words.
func RunsWords(words []string, dir string) []Run {
	return runsOf(words, dir, nil, 0)
}

func runsIn(src, dir string, set []string, depth int) []Run {
	if depth > maxDepth {
		return nil
	}
	l := lexer{src: src}
	l.read()
	// What a ( ) changes ends with it, so each has the folder and variables it
	// began with to go back to.
	type place struct {
		dir string
		set []string
	}
	at := []place{{dir, set}}
	var out []Run
	for _, c := range l.commands {
		in := max(c.brackets, 0)
		for len(at) <= in {
			at = append(at, at[len(at)-1])
		}
		at = at[:in+1]
		here := &at[in]
		name, args, _ := program(c.words)
		switch name {
		case "cd", "pushd":
			here.dir = moved(here.dir, args)
		case "popd":
			here.dir = ""
		case "export":
			for _, arg := range args {
				if assignment.MatchString(arg) {
					here.set = append(slices.Clone(here.set), arg)
				}
			}
		default:
			out = append(out, runsOf(c.words, here.dir, here.set, depth)...)
		}
	}
	return out
}

func runsOf(words []string, dir string, set []string, depth int) []Run {
	words, own, _ := past(words)
	if len(words) == 0 {
		return nil
	}
	set = append(slices.Clone(set), own...)
	out := []Run{{Words: words, Set: set, Dir: dir}}
	switch name, args := filepath.Base(words[0]), words[1:]; {
	case slices.Contains(shells, name):
		out = append(out, runsIn(script(args), dir, set, depth+1)...)
	case name == "eval":
		out = append(out, runsIn(strings.Join(args, " "), dir, set, depth+1)...)
	}
	return out
}

// moved is where cd with args goes from dir, "" when that can't be told.
func moved(dir string, args []string) string {
	if len(args) > 0 && args[0] == "-" {
		return "" // where it was before
	}
	args = afterOptions(args, "")
	home, _ := os.UserHomeDir()
	if len(args) == 0 {
		return home
	}
	to := args[0]
	if to == "~" || strings.HasPrefix(to, "~/") {
		to = home + to[1:]
	}
	switch {
	case len(args) > 1 || to == "" || strings.ContainsAny(to, "$*?[{~"+byName):
		return ""
	case filepath.IsAbs(to):
		return filepath.Clean(to)
	case dir == "":
		return ""
	}
	return filepath.Join(dir, to)
}
