package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

var tallyInfo = &protocol.PluginsInfo{Panels: []protocol.PluginPanel{
	{ID: "tally", Title: "Tally", Width: "40%", Plugin: "tally", PluginName: "Tally"},
}}

var tallyTab = protocol.TabInfo{ID: "p", Name: "tally", Kind: "shell", PanelOf: "tally/tally", Order: 9}

// Focus the panel is a docked panel's action, and nothing docks any more.
func TestPaletteHasNoFocusThePanel(t *testing.T) {
	h := panelWindow(t)
	h.press("ctrl+b", ":", "f", "o", "c", "u", "s")
	if strings.Contains(h.plain(), "Focus the panel") {
		t.Fatalf("the palette lists Focus the panel:\n%s", h.plain())
	}
}
