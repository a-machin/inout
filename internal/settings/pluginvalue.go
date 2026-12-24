package settings

import (
	"encoding/json"
	"slices"
	"strings"
)

// PluginSetting is what a plugin's manifest says one of its settings can be.
type PluginSetting struct {
	Type     string // bool, choice, number or text
	Choices  []string
	Min, Max int
	Shown    bool // a text that may be shown
	Runs     bool // a text that is a program the plugin runs
}

// looksSecret is whether a text looks like a password, key or token.
var looksSecret func(name string, value json.RawMessage) bool

// SetLooksSecret gives this package that, which is in one that it can't
// import. Until then no text is shown.
func SetLooksSecret(f func(name string, value json.RawMessage) bool) { looksSecret = f }

// PluginSettings is what the plugins here declare, by the setting's name in
// the main settings: plugins.<id>.<key>.
type PluginSettings map[string]PluginSetting

// Shows reports whether value, as JSON, may be shown, printed, kept in the
// list of changes or saved in a setup, as what the setting called name under
// plugins has. Only what's known to be safe is: a switch, a number or a choice
// that the plugin declares and value fits, or a text it says may be, unless that
// looks like a password all the same. Any other text could be one. For
// plugins or plugins.<id> it's whether all that's in it may.
func (d PluginSettings) Shows(name string, value json.RawMessage) bool {
	if len(value) == 0 || string(value) == "null" {
		return true // nothing's there
	}
	set, ok := d[name]
	if !ok {
		if strings.Count(name, ".") > 1 {
			return false // not a plugin's table but something in it, whose names are text too
		}
		in, err := parseObject(value) // with both of a name that's there twice
		if err != nil {
			return false
		}
		for _, e := range in {
			if !d.Shows(name+"."+e.key, e.value) {
				return false
			}
		}
		return true
	}
	switch set.Type {
	case "bool":
		var on bool
		return json.Unmarshal(value, &on) == nil
	case "number":
		var n float64
		return json.Unmarshal(value, &n) == nil && n == float64(int(n)) && int(n) >= set.Min && int(n) <= set.Max
	case "choice":
		var word string
		return json.Unmarshal(value, &word) == nil && slices.Contains(set.Choices, word)
	case "text":
		var text string
		return set.Shown && looksSecret != nil && json.Unmarshal(value, &text) == nil && !looksSecret(name, value)
	}
	return false
}
