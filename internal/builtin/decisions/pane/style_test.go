package pane

import "testing"

func themeOf(env map[string]string) Theme {
	return ThemeFrom(func(k string) string { return env[k] })
}

// error is red, so purple stays for what needs you.
func TestErrorIsRed(t *testing.T) {
	th := themeOf(map[string]string{"INOUT_COLOUR_RED": "#f7768e", "INOUT_COLOUR_NEEDS_YOU": "#c79bff"})
	if got := th.modColour("error"); got != "#f7768e" {
		t.Errorf("error = %q, want #f7768e", got)
	}
}

// A theme with no red draws error in the needs_you colour.
func TestErrorFallsBackWithoutRed(t *testing.T) {
	th := themeOf(map[string]string{"INOUT_COLOUR_NEEDS_YOU": "#c79bff"})
	if got := th.modColour("error"); got != "#c79bff" {
		t.Errorf("error = %q, want the needs_you value #c79bff", got)
	}
}

func TestYouIsNeedsYou(t *testing.T) {
	th := themeOf(map[string]string{"INOUT_COLOUR_RED": "#f7768e", "INOUT_COLOUR_NEEDS_YOU": "#c79bff"})
	if got := th.modColour("you"); got != "#c79bff" {
		t.Errorf("you = %q, want #c79bff", got)
	}
}
