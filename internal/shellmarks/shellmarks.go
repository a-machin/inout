// Package shellmarks is how a shell says when each command starts and ends:
// the lines InOut adds to a zsh it starts, and reading the marks they print.
package shellmarks

import (
	_ "embed"
	"strconv"
	"strings"
)

// Zshenv is the .zshenv of the folder a zsh is started with as its ZDOTDIR.
//
//go:embed zshenv
var Zshenv []byte

// Was is the variable Zshenv puts ZDOTDIR back from, when it was set.
const Was = "INOUT_ZDOTDIR"

// Run is a command in the shell. The zero Run is none.
type Run struct {
	// Words are up to four words of the command as it was typed, "" when the
	// shell didn't know its name. They may hold a secret, so they're to be cut
	// down before they're shown or saved.
	Words   string
	Started int64 // unix milliseconds
	Ended   bool
	Exit    int
	Took    int64 // milliseconds, once ended
}

// Marks reports whether data, an OSC 133 mark given whole, is Zshenv saying at
// the first prompt that this shell marks its commands.
func Marks(data []byte) bool { return string(data) == "133;D;;inout=marks" }

// Parse reads an OSC 133 mark, given whole ("133;C;…"): a command that starts,
// one that ends (which has no Words), or the zero Run when another program
// takes the shell's place. ok is false for a mark that isn't from Zshenv: a
// shell over SSH prints its own, about commands that aren't this shell's.
func Parse(data []byte) (r Run, ok bool) {
	const own = "inout="
	parts := strings.SplitN(string(data), ";", 5)
	if len(parts) < 4 || parts[0] != "133" {
		return Run{}, false
	}
	switch parts[1] {
	case "C":
		at, mine := strings.CutPrefix(parts[2], own)
		started, err := strconv.ParseInt(at, 10, 64)
		if !mine || err != nil || started <= 0 {
			return Run{}, false
		}
		return Run{Words: strings.Join(parts[3:], ";"), Started: started}, true
	case "D":
		at, mine := strings.CutPrefix(parts[3], own)
		if !mine {
			return Run{}, false
		}
		if at == "0" {
			return Run{}, true
		}
		started, err := strconv.ParseInt(at, 10, 64)
		if err != nil || started <= 0 || len(parts) < 5 {
			return Run{}, false
		}
		exit, err := strconv.Atoi(parts[2])
		if err != nil {
			return Run{}, false
		}
		took, err := strconv.ParseInt(parts[4], 10, 64)
		if err != nil {
			return Run{}, false
		}
		return Run{Started: started, Ended: true, Exit: exit, Took: max(took, 0)}, true
	}
	return Run{}, false
}

// Then is what r, the shell's last command, is once it has printed next. The
// end of a command keeps the words its start gave.
func (r Run) Then(next Run) Run {
	if next.Ended && next.Started == r.Started {
		next.Words = r.Words
	}
	return next
}
