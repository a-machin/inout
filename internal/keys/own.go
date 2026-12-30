package keys

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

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
		out = append(out, OwnProblem{name, fmt.Sprintf("%s can't have %s: %s", settings.Shown(name), key, why)})
	}
	plugins := map[string]string{} // the keys plugins' commands are given
	for _, name := range slices.Sorted(maps.Keys(own)) {
		given := ownKey(own[name])
		if !slices.Contains(known, name) {
			if !strings.Contains(name, ".") {
				text := settings.Shown(name) + " isn't an action"
				if near := settings.Nearest(name, known); near != "" {
					text += ": did you mean " + near + "?"
				}
				out = append(out, OwnProblem{name, text})
				continue
			}
			if k := given.Direct; k != "" {
				holder, held := km.direct[k]
				switch {
				case k == km.prefix:
					refuse(name, k, WhyPrefix)
				case held && km.added[k] != holder: // an added one the settings may give to a command
					refuse(name, k, string(holder)+" has it")
				case plugins[k] != "":
					refuse(name, k, settings.Shown(plugins[k])+" has it too")
				default:
					plugins[k] = name
				}
			}
			if key := "prefix " + given.After; given.After != "" {
				switch why := km.noAfter(given.After); {
				case why != "":
					refuse(name, key, why)
				case plugins[key] != "":
					refuse(name, key, settings.Shown(plugins[key])+" has it too")
				default:
					plugins[key] = name
				}
			}
			continue
		}
		if key := given.Direct; key == km.prefix && key != "" {
			refuse(name, key, WhyPrefix)
		} else if key != "" && km.direct[key] != Action(name) {
			refuse(name, key, string(km.direct[key])+" has it")
		} else if text := costs(name, key); text != "" {
			out = append(out, OwnProblem{name, text})
		}
		if why := km.refused[Action(name)]; why != "" {
			refuse(name, "prefix "+given.After, why)
		}
	}
	return out
}

// costs is what name having k as its direct key takes from sessions, "" when
// that's nothing. The key works all the same.
func costs(name, k string) string {
	switch {
	case neverDirect(k) == "":
		return ""
	case k == "ctrl+c":
		return name + " has ctrl+c, so ctrl+c no longer stops what runs in a session: give it another key"
	case utf8.RuneCountInString(k) == 1:
		return fmt.Sprintf("%s has %s, so you can't type %s in a session any more: add ctrl, alt or cmd to it", name, k, k)
	}
	return fmt.Sprintf("%s has %s, so %s no longer reaches your sessions: add ctrl, alt or cmd to it", name, k, k)
}

// CommandKey is the key after the prefix that runs a plugin's command id, as
// the palette writes it ("ctrl+b I"), for a notice that names it: the one s
// gives it, or usual, its manifest's. It's "" when it can have neither.
func CommandKey(s settings.Settings, id, usual string) string {
	km := Resolve(s)
	if given, ok := km.override(id); ok && given.HasAfter && (given.After == "" || km.noAfter(given.After) == "") {
		if given.After == "" {
			return ""
		}
		return km.prefix + " " + given.After
	}
	if km.noAfter(usual) == "" {
		return km.prefix + " " + usual
	}
	return ""
}
