package settings

import (
	"encoding/json"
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
