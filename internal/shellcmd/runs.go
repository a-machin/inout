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
	// Set are the variables set for it, as NAME=value, with Unknown among them
	// when something else changes them, such as a file that's read in.
	Set []string
	// Dir is the folder it starts in, "" when that can't be told.
	Dir string
}

// Unknown stands in Run.Set for changes to the variables that can't be told.
const Unknown = "?"

// Runs is the programs that command, typed in the folder dir, would start, in
// order. It leaves out those in $(...) and here-documents, which say nothing
// of a program that goes on running, and gives none for a command that defines a
// function, as that needn't be run.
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
	if l.defines || slices.ContainsFunc(l.commands, func(c command) bool { return len(c.words) > 0 && c.words[0] == "function" }) {
		return nil
	}
	// What a ( ) changes ends with it, so each has the folder and variables it
	// began with to go back to.
	type place struct {
		dir string
		set []string
		own []string // set in the shell and not passed on
	}
	at := []place{{dir: dir, set: set}}
	var out []Run
	for _, c := range l.commands {
		in := max(c.brackets, 0)
		for len(at) <= in {
			at = append(at, at[len(at)-1])
		}
		at = at[:in+1]
		here := &at[in]
		words, own, _ := past(c.words)
		if len(words) == 0 {
			here.own = append(slices.Clone(here.own), own...)
			continue
		}
		pass := func(set ...string) { here.set = append(slices.Clone(here.set), set...) }
		name, args := filepath.Base(words[0]), words[1:]
		switch name {
		case "cd", "pushd":
			here.dir = moved(here.dir, args)
			pass(own...) // meant for the line, as written
		case "popd":
			here.dir = ""
		case "export":
			for _, arg := range args {
				if assignment.MatchString(arg) {
					pass(arg)
				}
				for _, v := range here.own {
					if strings.HasPrefix(v, arg+"=") {
						pass(v)
					}
				}
			}
		case ".", "source":
			if len(args) == 0 || !leavesSite(args[0]) {
				pass(Unknown)
			}
		case "unset", "declare", "typeset", "read":
			pass(Unknown)
		case "set":
			if slices.ContainsFunc(args, func(arg string) bool {
				return arg == "allexport" || strings.HasPrefix(arg, "-") && strings.Contains(arg, "a")
			}) {
				pass(Unknown)
			}
		default:
			out = append(out, runsOf(c.words, here.dir, here.set, depth)...)
		}
	}
	return out
}

func runsOf(words []string, dir string, set []string, depth int) []Run {
	all := words
	words, own, _ := past(all)
	if len(words) == 0 {
		return nil
	}
	set = append(slices.Clone(set), own...)
	for i, w := range all[:len(all)-len(words)] {
		switch opt, _, _ := strings.Cut(w, "="); {
		case w == "watch" || w == "xargs": // which run it again and again
			return []Run{{Words: all[i:], Set: set, Dir: dir}}
		case opt == "--chdir" || opt == "-C" || opt == "-D": // env's and sudo's
			dir = ""
		case w == "-i" || w == "-" || opt == "-u" || opt == "--unset" || opt == "--ignore-environment":
			set = append(set, Unknown)
		}
	}
	out := []Run{{Words: words, Set: set, Dir: dir}}
	switch name, args := filepath.Base(words[0]), words[1:]; {
	case slices.Contains(shells, name):
		out = append(out, runsIn(script(args), dir, set, depth+1)...)
	case name == "eval":
		out = append(out, runsIn(strings.Join(args, " "), dir, set, depth+1)...)
	}
	return out
}

// leavesSite is whether reading file into a shell is known to set up only the
// tools, and nothing of the site itself.
func leavesSite(file string) bool {
	switch name := filepath.Base(file); name {
	case "nvm.sh", "asdf.sh", ".zshrc", ".zprofile", ".bashrc", ".bash_profile", ".profile":
		return true
	default:
		return strings.HasPrefix(name, "activate")
	}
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
