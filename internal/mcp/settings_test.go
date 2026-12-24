package mcp

import "testing"

// settings tells an empty value, which is one, from none given.
func TestSettingsToolSendsWhatIsGiven(t *testing.T) {
	f := startFake(t)
	f.answers["settings"] = "ok"
	cs := connect(t, "tab1")
	for _, tc := range []struct {
		args map[string]any
		sent string
	}{
		{nil, `{}`},
		{map[string]any{"name": "colour", "value": "#88c0d0"}, `{"name":"colour","value":"#88c0d0"}`},
		{map[string]any{"name": "model", "value": ""}, `{"name":"model","value":""}`},
		{map[string]any{"project": "one", "name": "agent", "clear": true}, `{"project":"one","name":"agent","clear":true}`},
		{map[string]any{"undo": "ab12"}, `{"undo":"ab12"}`},
		// Taken as JSON, as refusing one would say the value back.
		{map[string]any{"name": "edit", "value": []string{"vi", "<f>"}}, `{"name":"edit","value":"[\"vi\",\"\u003cf\u003e\"]"}`},
		{map[string]any{"name": "vim", "value": true}, `{"name":"vim","value":"true"}`},
		{map[string]any{"name": "wheelLines", "value": 5}, `{"name":"wheelLines","value":"5"}`},
		{map[string]any{"changes": true}, `{"changes":true}`},
		{map[string]any{"name": "about", "value": "Rings.", "ifEmpty": true}, `{"name":"about","value":"Rings.","ifEmpty":true}`},
	} {
		before := len(f.got())
		if _, isErr := callTool(t, cs, "settings", tc.args); isErr {
			t.Errorf("%v failed", tc.args)
			continue
		}
		if calls := f.got(); len(calls) != before+1 || calls[before].Op != "settings" || string(calls[before].Args) != tc.sent {
			t.Errorf("%v: the server got %+v, want %s", tc.args, calls[before:], tc.sent)
		}
	}
}
