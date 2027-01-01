package server

import (
	"regexp"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/machine"
	"github.com/AaronMachin/inout/internal/proc"
)

// keyProgram is a program a session's keys may go to.
type keyProgram struct {
	name string // as the refusal says it
	// files is what its real file can be called, past any link, in small letters
	// and with no version at the end.
	files []string
	// ownText is that a question on its screen is only something in a file, unless
	// editorAsks.
	ownText bool
	// with is the only arguments it may have, for one that's a prompt without a
	// script and runs anything at all with one. nil is any.
	with []string
}

// keyPrograms is every program a session's keys other than ctrl+c go to. To add one,
// put a line here. It has to be one where no key answers something that's the user's:
// not one that asks before it changes something outside itself (lazygit), or that has
// other programs in it (tmux).
var keyPrograms = []keyProgram{
	{name: "vi", files: []string{"vi", "nvi"}, ownText: true},
	{name: "vim", files: []string{"vim", "vim.basic", "vim.tiny", "vim.nox", "vim.gtk"}, ownText: true},
	{name: "nvim", files: []string{"nvim"}, ownText: true},
	{name: "nano", files: []string{"nano", "pico"}, ownText: true},
	{name: "less", files: []string{"less", "more"}, ownText: true},
	{name: "man", files: []string{"man"}, ownText: true},
	{name: "a python prompt", files: []string{"python"}, with: []string{"-i", "-q", "-B", "-E", "-I", "-s", "-u"}},
	{name: "a node prompt", files: []string{"node"}, with: []string{"-i"}},
}

// besideThem are programs that wait, asking nothing, while one of keyPrograms has the
// screen: git for its pager or editor, and what makes a man page.
var besideThem = []string{"git", "man", "mandoc", "groff", "troff", "grotty", "tbl"}

// keyProgramsSaid is the names of keyPrograms, for a refusal.
func keyProgramsSaid() string {
	var names []string
	for _, k := range keyPrograms {
		names = append(names, k.name)
	}
	return strings.Join(names, ", ")
}

// versionEnd is a version at the end of a program's file, as python3.13 has.
var versionEnd = regexp.MustCompile(`[-.]?[0-9][0-9.]*$`)

// keyProgramOf is which of keyPrograms has file as its real file's name, run with args.
func keyProgramOf(file string, args []string) (keyProgram, bool) {
	file = versionEnd.ReplaceAllString(strings.ToLower(file), "")
	i := slices.IndexFunc(keyPrograms, func(k keyProgram) bool { return slices.Contains(k.files, file) })
	if i < 0 || len(args) == 0 {
		return keyProgram{}, false
	}
	k := keyPrograms[i]
	for _, a := range args[1:] {
		// nvim --server and vim --remote show or change an editor that's elsewhere.
		if k.with != nil && !slices.Contains(k.with, a) || strings.HasPrefix(a, "--server") || strings.HasPrefix(a, "--remote") {
			return keyProgram{}, false
		}
	}
	return k, true
}

// keyProgramIn is which of keyPrograms has the terminal of program top, of list, those
// programsUnder it. Everything else in front with it has to be one of besideThem.
func keyProgramIn(top int, list []machine.Process) (found keyProgram, ok bool) {
	front := proc.Front(top)
	for _, p := range list {
		if p.Group != front || !proc.Alive(p.PID) {
			continue
		}
		file, args := p.File(), processArgs(p.PID)
		if k, is := keyProgramOf(file, args); is {
			if !ok || !k.ownText { // the more careful of two
				found = k
			}
			ok = true
			continue
		}
		// man is a script on a Mac.
		script := slices.Contains(shells, file) && len(args) > 1 && programCalled(args[1]) == "man"
		if !script && !slices.Contains(besideThem, strings.ToLower(file)) {
			return keyProgram{}, false
		}
	}
	return found, ok
}

// innerTerminal is whether the program in front, or one it has started, has another
// terminal than program top's, as under script or in nvim's :terminal. What that waits
// for can't be told from top's. A shell's own helpers can have one too.
func innerTerminal(top int, list []machine.Process) bool {
	own, front := proc.Terminal(top), proc.Front(top)
	in := map[int]machine.Process{}
	for _, p := range list {
		in[p.PID] = p
	}
	inFront := func(p machine.Process) bool {
		for range len(list) {
			if p.Group == front {
				return true
			}
			var ok bool
			if p, ok = in[p.Parent]; !ok {
				return false
			}
		}
		return false
	}
	return slices.ContainsFunc(list, func(p machine.Process) bool {
		its := proc.Terminal(p.PID)
		return its != "" && its != own && inFront(p)
	})
}
