package settings

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// PluginSetting is what a plugin's manifest says one of its settings can be.
type PluginSetting struct {
	Type     string // bool, choice, number or text
	Choices  []string
	Min, Max int
	Shown    bool // a text that may be shown
	Runs     bool // a text that is a program the plugin runs
	Default  any  // nil when the plugin says none, or it isn't known here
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

// parse is text, as an agent gives it, as the kind of value s is. The error
// never has the text in it, as it could be a password given for another setting.
func (s PluginSetting) parse(name, text string) (any, error) {
	word := strings.TrimSpace(text)
	switch s.Type {
	case "bool":
		off, on := []string{"false", "off", "no"}, []string{"true", "on", "yes"}
		if len(s.Choices) == 2 { // its own words
			off, on = append(off, s.Choices[0]), append(on, s.Choices[1])
		}
		is := func(w string) bool { return strings.EqualFold(w, word) }
		switch isOff, isOn := slices.ContainsFunc(off, is), slices.ContainsFunc(on, is); {
		case isOn && !isOff:
			return true, nil
		case isOff && !isOn:
			return false, nil
		}
	case "number":
		if n, err := strconv.Atoi(word); err == nil {
			return n, nil // misfit says when it's out of range
		}
	case "choice":
		if slices.Contains(s.Choices, word) {
			return word, nil
		}
		if at := slices.IndexFunc(s.Choices, func(c string) bool { return strings.EqualFold(c, word) }); at >= 0 {
			return s.Choices[at], nil
		}
	default:
		return text, nil
	}
	return nil, s.wants(name)
}

// wants is what s takes, for a value that isn't one.
func (s PluginSetting) wants(name string) error {
	switch s.Type {
	case "bool":
		return fmt.Errorf("%s is a switch: true or false", name)
	case "number":
		return fmt.Errorf("%s has to be a whole number from %d to %d", name, s.Min, s.Max)
	case "choice":
		return fmt.Errorf("%s has to be one of %s", name, strings.Join(s.Choices, ", "))
	}
	return fmt.Errorf("%s has to be text", name)
}

// misfit is why value, for the setting called name under plugins, isn't what's
// declared, for it or for one in its table. One that isn't declared can be
// anything.
func (d PluginSettings) misfit(name string, value json.RawMessage) error {
	if string(value) == "null" {
		return nil // nothing's there
	}
	if set, ok := d[name]; ok {
		var text string
		if set.Type == "text" && json.Unmarshal(value, &text) == nil || set.Type != "text" && d.Shows(name, value) {
			return nil
		}
		return set.wants(name)
	}
	in, err := parseObject(value)
	if err != nil {
		return nil // not a table, which the reader has its own words for
	}
	last := map[string]int{} // only the last of a name that's there twice counts
	for i, e := range in {
		last[e.key] = i
	}
	for i, e := range in {
		if last[e.key] != i {
			continue
		}
		if err := d.misfit(name+"."+e.key, e.value); err != nil {
			return err
		}
	}
	return nil
}
