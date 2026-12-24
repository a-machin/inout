package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestSettingsArguments(t *testing.T) {
	for _, tc := range []struct {
		args []string
		sent string
	}{
		{nil, `{}`},
		{[]string{"--project", "this"}, `{"project":"this"}`},
		{[]string{"about", "Rings", "when", "done", "--project", "Kitchen timer"}, `{"project":"Kitchen timer","name":"about","value":"Rings when done"}`},
		{[]string{"model", "", "--project", "p"}, `{"project":"p","name":"model","value":""}`},
		{[]string{"agent", "--clear", "--project", "p"}, `{"project":"p","name":"agent","clear":true}`},
		{[]string{"theme", "nord"}, `{"name":"theme","value":"nord"}`},
		{[]string{"--changes"}, `{"changes":true}`},
		{[]string{"--undo", "ab12"}, `{"undo":"ab12"}`},
		{[]string{"about", "Rings", "--if-empty", "--project", "p"}, `{"project":"p","name":"about","value":"Rings","ifEmpty":true}`},
		{[]string{"shell", "--", "--made-up", "--clear"}, `{"name":"shell","value":"--made-up --clear"}`},
	} {
		a, why := readSettingsArgs(tc.args)
		if got, _ := json.Marshal(a); why != "" || string(got) != tc.sent {
			t.Errorf("%q: %s, %q; want %s", tc.args, got, why, tc.sent)
		}
	}
	for _, args := range [][]string{{"--loud"}, {"--project"}, {"--clear"}, {"agent", "codex", "--clear"}, {"about", "Rings", "--if-empty"}, {"--undo"}, {"--undo", "a", "--changes"}, {"--undo", "a", "theme"}, {"--changes", "--project", "p"}} {
		if a, why := readSettingsArgs(args); why == "" {
			t.Errorf("%q was taken: %+v", args, a)
		}
	}
}

// A value taken for a flag isn't said back, as it could be a password.
func TestSettingsDoesntRepeatAValue(t *testing.T) {
	if _, why := readSettingsArgs([]string{"plugins.tally.note", "--made-up-word"}); why == "" || strings.Contains(why, "made-up-word") {
		t.Errorf("it says %q", why)
	}
}

func TestSettingsOutsideInOut(t *testing.T) {
	var out, errs bytes.Buffer
	if code := Settings(nil, &out, &errs, func(string) string { return "" }); code != 1 || errs.Len() == 0 || out.Len() != 0 {
		t.Errorf("code %d, said %q and %q", code, out.String(), errs.String())
	}
	if code := Settings([]string{"--help"}, &out, &errs, func(string) string { return "" }); code != 0 || !strings.Contains(out.String(), "inout settings") {
		t.Errorf("help: code %d, %q", code, out.String())
	}
}
