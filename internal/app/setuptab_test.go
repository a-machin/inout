package app

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// The palette's three entries for a setup each open a tab that runs inout
// config and stays until enter.
func TestSetupsFromThePalette(t *testing.T) {
	for typed, sub := range map[string]string{"save this setup": "save", "load a setup": "load", "undo the last setup": "undo"} {
		h, _ := settingsHarness(t, `{}`)
		h.press("ctrl+alt+p")
		typeText(h, typed)
		h.srv.take()
		h.press("enter")
		got := h.srv.last(t, protocol.TypeNew)
		if got.Kind != "command" || len(got.Argv) != 4 || !slices.Equal(got.Argv[1:], []string{"config", sub, "--wait"}) {
			t.Errorf("%s: sent %+v", typed, got)
		}
	}
}
