package settings

import (
	"strings"
	"testing"
)

func TestParseTakesWhatAnAgentGives(t *testing.T) {
	for _, tc := range []struct{ name, text, as, want string }{
		{"vim", "on", "vim", "true"},
		{"VIM", "false", "vim", "false"},
		{"scrollback", " 5000 ", "scrollback", "5000"},
		{"theme", "nord", "theme", `"nord"`},
		{"theme", `{"light": "paper", "dark": "nord"}`, "theme", `{"light":"paper","dark":"nord"}`},
		{"edit", `["nvim", "-R"]`, "edit", `["nvim","-R"]`},
		{"keys", `{"new-tab": "ctrl+n"}`, "keys", `{"new-tab":"ctrl+n"}`},
		{"model", "5", "model", `"5"`},
		{"notifications.quiet", "22:00-07:00", "notifications.quiet", `"22:00-07:00"`},
		{"plugins.tally", `{"limit": 3}`, "plugins.tally", `{"limit":3}`},
		{"plugins.tally.limit", "3", "plugins.tally.limit", "3"},
		{"plugins.tally.word", "hello there", "plugins.tally.word", `"hello there"`},
	} {
		as, raw, err := Parse(tc.name, tc.text)
		if err != nil || as != tc.as || !SameValue(raw, []byte(tc.want)) {
			t.Errorf("%s %q: %s, %s, %v", tc.name, tc.text, as, raw, err)
		}
	}
	for _, tc := range []struct{ name, text, want string }{
		{"vim", "maybe", "true or false"},
		{"scrollback", "lots", "whole number"},
		{"scrollback", "1", "has to be"},
		{"layout", "sideways", "layout"},
		{"edit", "nvim", "list of words"},
		{"thme", "nord", "did you mean theme"},
		{"keys.new-tab", "ctrl+n", "changed as a whole"},
		{"plugins.", "1", "changed as a whole"},
		{"notifications.quiet", "late", "24-hour"},
	} {
		if _, raw, err := Parse(tc.name, tc.text); err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "is used") {
			t.Errorf("%s %q gave %s, %v, want %q", tc.name, tc.text, raw, err, tc.want)
		}
	}
}

// Every setting that names a program is one of them, now and later.
func TestWhatAsksFirst(t *testing.T) {
	for _, name := range []string{"shell", "view", "edit", "Edit", "plugins", "plugins.tally.n", "standingProjects", "keys", "prefix", "agent", "autoUpdate", "improvements.excerpts"} {
		if !AsksFirst(name) {
			t.Errorf("%s doesn't ask", name)
		}
	}
	for _, s := range List() {
		if s.Runs && !AsksFirst(s.Name) {
			t.Errorf("%s starts a program and doesn't ask", s.Name)
		}
	}
	for _, name := range []string{"theme", "vim", "notify", "improvements.enabled"} {
		if AsksFirst(name) {
			t.Errorf("%s asks", name)
		}
	}
}
