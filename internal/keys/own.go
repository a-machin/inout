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
// here, so only its keys are looked at. Taking a key from an action's default
// isn't one: that is what the setting is for. A plugin's command can't, so
// that is said.
func OwnProblems(s settings.Settings) []OwnProblem {
	km := Resolve(s)
	own := renamed(s.Keys)
	var known []string
	for _, a := range All() {
		known = append(known, string(a))
	}
	var out []OwnProblem
	refuse := func(name, key, why string) {
		out = append(out, OwnProblem{name, fmt.Sprintf("%s can't have %s: %s", name, key, why)})
	}
	plugins := map[string]string{} // the keys plugins' commands are given
	for _, name := range slices.Sorted(maps.Keys(own)) {
		given := ownKey(own[name])
		if !slices.Contains(known, name) {
			if !strings.Contains(name, ".") {
				text := name + " isn't an action"
				if near := settings.Nearest(name, known); near != "" {
					text += ": did you mean " + near + "?"
				}
				out = append(out, OwnProblem{name, text})
				continue
			}
			for _, key := range []string{given.Direct, "prefix " + given.After} {
				k, after := strings.CutPrefix(key, "prefix ")
				holder, held := km.direct[k], false
				if after {
					holder, held = km.after[k]
				} else if _, held = km.direct[k]; km.added[k] == holder {
					held = false // the settings may give it to a command
				}
				switch other, twice := plugins[key]; {
				case k == "":
				case k == km.prefix:
					refuse(name, key, "it's the prefix")
				case held:
					refuse(name, key, string(holder)+" has it")
				case twice:
					refuse(name, key, other+" has it too")
				default:
					plugins[key] = name
				}
			}
			continue
		}
		if key := given.Direct; key == km.prefix && key != "" {
			refuse(name, key, "it's the prefix")
		} else if key != "" && km.direct[key] != Action(name) {
			refuse(name, key, string(km.direct[key])+" has it")
		}
		if why := km.refused[Action(name)]; why != "" {
			refuse(name, "prefix "+given.After, why)
		}
	}
	return out
}

// CommandKey is the key after the prefix that runs a plugin's command id, as
// the palette writes it ("ctrl+b I"), for a notice that names it: usual, its
// manifest's, unless s gives it another. It's "" when something else has it.
func CommandKey(s settings.Settings, id, usual string) string {
	km, k := Resolve(s), usual
	if given, ok := km.override(id); ok && given.HasAfter {
		k = given.After
	}
	if _, taken := km.after[k]; taken {
		return ""
	}
	return km.prefix + " " + k
}
