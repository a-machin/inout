package keys

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/settings"
)

// OwnProblem is something wrong with an entry of the keys setting: its name
// there, and what is wrong.
type OwnProblem struct{ Name, Text string }

// OwnProblems is what is wrong with the person's own keys in s, by name: a
// name that is no action, and a key that is the prefix or that two of them
// have. A name with a dot may be a command of a plugin that isn't installed
// here, so it's left alone. Taking a key from an action's default isn't one:
// that is what the setting is for.
func OwnProblems(s settings.Settings) []OwnProblem {
	km := Resolve(s)
	own := renamed(s.Keys)
	var known []string
	for _, a := range All() {
		known = append(known, string(a))
	}
	var out []OwnProblem
	for _, name := range slices.Sorted(maps.Keys(own)) {
		key := CanonKey(own[name])
		switch {
		case !slices.Contains(known, name):
			if strings.Contains(name, ".") {
				continue
			}
			text := name + " isn't an action"
			if near := settings.Nearest(name, known); near != "" {
				text += ": did you mean " + near + "?"
			}
			out = append(out, OwnProblem{name, text})
		case key == "" || BarKey(key):
		case key == km.prefix:
			out = append(out, OwnProblem{name, fmt.Sprintf("%s can't have %s: it's the prefix", name, key)})
		case km.direct[key] != Action(name):
			out = append(out, OwnProblem{name, fmt.Sprintf("%s can't have %s: %s has it", name, key, km.direct[key])})
		}
	}
	return out
}
