package settings

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWhichOfAPluginsValuesShow(t *testing.T) {
	d := PluginSettings{
		"plugins.tally.on":    {Type: "bool"},
		"plugins.tally.step":  {Type: "number", Min: 1, Max: 9},
		"plugins.tally.model": {Type: "choice", Choices: []string{"small", "large"}},
		"plugins.tally.note":  {Type: "text"},
	}
	for _, c := range []struct {
		name, value string
		want        bool
	}{
		{"plugins.tally.on", "true", true},
		{"plugins.tally.on", `"made-up"`, false},
		{"plugins.tally.step", "3", true},
		{"plugins.tally.step", "4821", false},
		{"plugins.tally.step", "3.5", false},
		{"plugins.tally.model", `"small"`, true},
		{"plugins.tally.model", `"made-up"`, false},
		{"plugins.tally.note", `"hello"`, false},
		{"plugins.tally.other", "3", false},
		{"plugins.tally.other", `{"deep": "made-up"}`, false},
		{"plugins.tally.other", `{"k": "made-up", "k": null}`, false},
		{"plugins.tally", `{"step": "made-up", "step": 2}`, false},
		{"plugins.tally.other", `{"made-up": {}}`, false}, // names are text too
		{"plugins.tally", `{"other": {"made-up": null}}`, false},
		{"plugins.tally.other", `{}`, false},
		{"plugins.tally", `{}`, true},
		{"plugins.elsewhere.on", "true", false},
		{"plugins.tally.note", "null", true},
		{"plugins.tally.note", "", true},
		{"plugins.tally", `{"on": true, "step": 2}`, true},
		{"plugins.tally", `{"on": true, "note": "hello"}`, false},
		{"plugins", `{"tally": {"step": 2}}`, true},
		{"plugins", `{"tally": {"step": 2}, "elsewhere": {"n": 1}}`, false},
	} {
		if got := d.Shows(c.name, json.RawMessage(c.value)); got != c.want {
			t.Errorf("%s as %s: %v", c.name, c.value, got)
		}
	}
	if (PluginSettings)(nil).Shows("plugins.tally.on", json.RawMessage("true")) {
		t.Error("with nothing declared it shows")
	}
}

func TestAPluginsValueIsReadAsWhatItDeclares(t *testing.T) {
	d := PluginSettings{
		"plugins.tally.loud":  {Type: "bool"},
		"plugins.tally.lid":   {Type: "bool", Choices: []string{"open", "shut"}},
		"plugins.tally.limit": {Type: "number", Min: 1, Max: 9},
		"plugins.tally.mode":  {Type: "choice", Choices: []string{"calm", "Brisk"}},
		"plugins.tally.note":  {Type: "text"},
	}
	for _, tc := range []struct{ name, text, want string }{
		{"plugins.tally.loud", "on", "true"},
		{"plugins.tally.loud", " Off ", "false"},
		{"plugins.tally.loud", "true", "true"},
		{"plugins.tally.lid", "shut", "true"},
		{"plugins.tally.lid", "open", "false"},
		{"plugins.tally.limit", " 4", "4"},
		{"plugins.tally.mode", "calm", `"calm"`},
		{"plugins.tally.mode", "brisk", `"Brisk"`},
		{"plugins.tally.note", "on", `"on"`}, // text stays text, whatever it looks like
		{"plugins.tally.note", "5", `"5"`},
		{"plugins.tally.note", " a b ", `" a b "`},
		{"plugins.tally.other", "5", "5"}, // not declared, so nothing says what it is
		{"plugins.tally.other", "on", `"on"`},
		{"plugins.tally", `{"loud":true,"note":"x","other":[1]}`, `{"loud":true,"note":"x","other":[1]}`},
		{"plugins.tally", `{"loud":null}`, `{"loud":null}`},
	} {
		if _, raw, err := Parse(tc.name, tc.text, d); err != nil || string(raw) != tc.want {
			t.Errorf("%s %q gave %s, %v, want %s", tc.name, tc.text, raw, err, tc.want)
		}
	}
	for _, tc := range []struct{ name, text, want string }{
		{"plugins.tally.loud", "made-up-word", "true or false"},
		{"plugins.tally.loud", "1", "true or false"},
		{"plugins.tally.limit", "10", "from 1 to 9"},
		{"plugins.tally.limit", "made-up-word", "from 1 to 9"},
		{"plugins.tally.limit", "3.5", "from 1 to 9"},
		{"plugins.tally.mode", "made-up-word", "calm, Brisk"},
		{"plugins.tally", `{"loud":"made-up-word"}`, "plugins.tally.loud is a switch"},
		{"plugins", `{"tally":{"limit":"made-up-word"}}`, "plugins.tally.limit has to be"},
		{"plugins.tally", `{"note":["made-up-word"]}`, "plugins.tally.note has to be text"},
	} {
		_, raw, err := Parse(tc.name, tc.text, d)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "made-up-word") {
			t.Errorf("%s %q gave %s, %v, want %q", tc.name, tc.text, raw, err, tc.want)
		}
	}
}
