package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Parse is text, as an agent gives it, as the main setting called name holds
// it: off for a switch, 24 for a number, and JSON for a list, a table or a
// theme for each side. name comes back as the list has it. It's checked by
// reading a file with only that in it, so by just what reading yours does,
// but for whether there is such a theme.
func Parse(name, text string) (string, json.RawMessage, error) {
	s, ok := Named(name)
	if ok {
		name = s.Name
	} else if id, inside := strings.CutPrefix(name, "plugins."); !inside || id == "" {
		return name, nil, unknownSetting(name)
	}
	var v any = text
	word := strings.TrimSpace(text)
	switch s.Kind {
	case Switch:
		switch strings.ToLower(word) {
		case "true", "on", "yes":
			v = true
		case "false", "off", "no":
			v = false
		}
	case Number:
		if n, err := strconv.Atoi(word); err == nil {
			v = n
		}
	default:
		// Text stays text, whatever it looks like.
		if s.Kind == Words || s.Kind == Table || !ok || s.Name == "theme" && strings.HasPrefix(word, "{") {
			if raw := json.RawMessage(word); json.Valid(raw) {
				v = raw
			}
		}
	}
	if n, isNumber := v.(int); isNumber {
		if err := s.Check(n); err != nil { // the reader's words are for one it has replaced
			return name, nil, err
		}
	}
	raw, err := marshal(v)
	if err != nil {
		return name, nil, err
	}
	if string(raw) == "null" {
		return name, nil, errors.New("clear it to take it out")
	}
	f, err := File{data: []byte("{}")}.With(name, v)
	if err != nil {
		return name, nil, err
	}
	set, err := f.Settings(Settings{})
	if err != nil {
		return name, nil, err
	}
	if len(set.Problems) > 0 {
		return name, nil, errors.New(set.Problems[0].Text)
	}
	return name, raw, nil
}

func unknownSetting(name string) error {
	var names []string
	for _, s := range List() {
		if s.Kind == Table && strings.HasPrefix(strings.ToLower(name), strings.ToLower(s.Name)+".") {
			return fmt.Errorf("%s is changed as a whole: give all of it", s.Name)
		}
		names = append(names, s.Name)
	}
	if near := Nearest(name, names); near != "" {
		return fmt.Errorf("there is no setting called %s: did you mean %s?", shown(name), near)
	}
	return fmt.Errorf("there is no setting called %s", shown(name))
}

// AsksFirst is whether only the person may change the setting called name, so
// an agent's change to it is put to them first: one that says what programs
// run or hands agents more, sends more to a model, or could leave them without
// their keys.
func AsksFirst(name string) bool {
	if s, ok := Named(name); ok {
		name = s.Name
		if s.Runs {
			return true
		}
	}
	whole, _, _ := strings.Cut(name, ".")
	switch whole {
	case "plugins", "standingProjects", "keys", "prefix", "agent", "autoUpdate":
		return true
	}
	return name == "improvements.excerpts"
}
