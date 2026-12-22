package theme

import (
	"slices"
	"testing"
)

// The fifteen colours a plugin is told, by the spec's names, as #rrggbb.
func TestThemeEnv(t *testing.T) {
	env := Env(Default())
	if len(env) != 19 {
		t.Fatalf("%d variables, want 19: %v", len(env), env)
	}
	for _, want := range []string{"INOUT_COLOUR_ACCENT=#a98bff", "INOUT_COLOUR_NEEDS_YOU=#c79bff", "INOUT_COLOUR_BACKGROUND=#101118", "INOUT_COLOUR_RED=#f7768e"} {
		if !slices.Contains(env, want) {
			t.Errorf("no %s in %v", want, env)
		}
	}
	names := Names(Default())
	want := []string{"background", "surface", "raised", "border", "muted", "text", "accent", "selected",
		"highlight", "running", "needs_you", "working", "done", "look", "red", "button", "key_cap", "hover", "hover_row"}
	if len(names) != len(want) {
		t.Fatalf("names %v", names)
	}
	for _, n := range want {
		if names[n] == "" {
			t.Errorf("no %s in %v", n, names)
		}
	}
	if names["needs_you"] != "#c79bff" || names["look"] != "#c79bff" {
		t.Errorf("names %v", names)
	}
}

// Purple means you and nothing else: needs-you and flagged share it, and no
// repo is ever given a colour near it.
func TestNeedsYouIsPurple(t *testing.T) {
	th := Default()
	if hex(th.NeedsYou) != "#c79bff" || hex(th.Look) != "#c79bff" {
		t.Errorf("needs you %s, flagged %s, want both #c79bff", hex(th.NeedsYou), hex(th.Look))
	}
	for _, c := range RepoColours {
		if c == "#bb9af7" || c == "#c79bff" || c == hex(th.Working) {
			t.Errorf("repos can be given %s, a colour a state uses", c)
		}
	}
}
