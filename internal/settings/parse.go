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
// but for whether there is such a theme. One inside plugins is what declared
// says it is, and one it doesn't have is JSON, or else text.
func Parse(name, text string, declared PluginSettings) (string, json.RawMessage, error) {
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
	if set, there := declared[name]; there {
		var err error
		if v, err = set.parse(name, text); err != nil {
			return name, nil, err
		}
	}
	raw, err := marshal(v)
	if err != nil {
		return name, nil, err
	}
	if name == "plugins" || strings.HasPrefix(name, "plugins.") {
		if err := declared.misfit(name, raw); err != nil {
			return name, nil, err
		}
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

// atOnce are the settings an agent changes without the user being asked first:
// how InOut looks and moves, what it tells them, and what it tidies up. One that
// stops agents doing something, says what programs run, lets an agent do more,
// sends more to a model, could leave the user without their keys or could hide
// that a session is stuck on them isn't here.
var atOnce = map[string]bool{
	"theme": true, "layout": true, "frames": true, "topBar": true, "keyHints": true, "motion": true, "tabIcons": true,
	"lineNumbers": true, "clock": true, "column1Width": true, "column2Width": true,
	"vim": true, "keyPopup.corner": true, "keyPopup.delayMs": true, "wheelLines": true,
	"notify": true, "notifications.needsYou": true, "notifications.finished": true, "notifications.stopped": true,
	"notifications.sound": true, "notifications.quiet": true, "memoryNotice": true, "goodMoments": true,
	"model": true, "reopenTabs": true, "scrollback": true, "sleepAfterHours": true, "archiveAfterHours": true,
	"harness.freshAfterMinutes": true, "contextWindows": true,
	"improvements.day": true, "improvements.time": true, // they count only once improvements are on
}

// AsksFirst is whether an agent's change to InOut's own setting called name is
// put to the user first, to being what it would be and nil when it's taken out.
// Every one is that isn't in atOnce, so a new one is until someone says it
// needn't be. Token use asks for anything but low, as that spends the user's
// plan.
func AsksFirst(name string, to json.RawMessage) bool {
	if s, ok := Named(name); ok {
		name = s.Name
	}
	if name == "tokenUse" {
		var level string
		return json.Unmarshal(to, &level) != nil || !strings.EqualFold(strings.TrimSpace(level), "low")
	}
	return !atOnce[name]
}
