package theme

import (
	"slices"
	"testing"
)

// The fifteen colours a plugin is told, by the spec's names, as #rrggbb.
func TestThemeEnv(t *testing.T) {
	env := Env(Default())
	if len(env) != 15 {
		t.Fatalf("%d variables, want 15: %v", len(env), env)
	}
	for _, want := range []string{"INOUT_COLOUR_ACCENT=#a98bff", "INOUT_COLOUR_NEEDS_YOU=#ff9e64", "INOUT_COLOUR_BACKGROUND=#101118", "INOUT_COLOUR_RED=#f7768e"} {
		if !slices.Contains(env, want) {
			t.Errorf("no %s in %v", want, env)
		}
	}
	names := Names(Default())
	want := []string{"background", "surface", "raised", "border", "muted", "text", "accent", "selected",
		"highlight", "running", "needs_you", "working", "done", "look", "red"}
	if len(names) != len(want) {
		t.Fatalf("names %v", names)
	}
	for _, n := range want {
		if names[n] == "" {
			t.Errorf("no %s in %v", n, names)
		}
	}
	if names["needs_you"] != "#ff9e64" || names["look"] != "#a98bff" {
		t.Errorf("names %v", names)
	}
}
