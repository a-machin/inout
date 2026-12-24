package setupfile

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/settings"
)

// A program a loaded setup would have a plugin run is shown whole before
// anyone says yes, and any other text of a plugin's still isn't.
func TestAPluginsProgramIsShownBeforeYes(t *testing.T) {
	c := computer(t, "darwin")
	c.Declared = func() settings.PluginSettings {
		return settings.PluginSettings{"plugins.notes.exporter": {Type: "text", Runs: true}, "plugins.notes.token": {Type: "text"}}
	}
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "settings": {"plugins": {"notes": {"exporter": "made-up --all /x", "token": "made-up-token"}}}}`))
	var runs, changes string
	for _, r := range p.Runs {
		runs += r.What + ": " + r.Does + "\n"
	}
	for _, s := range p.Settings {
		changes += s.What + ": " + s.Now + "\n"
	}
	if !strings.Contains(runs, `the plugin runs "made-up --all /x"`) {
		t.Errorf("the program isn't shown:\n%s", runs)
	}
	if strings.Contains(runs+changes, "made-up-token") {
		t.Errorf("a text is shown:\n%s%s", runs, changes)
	}
}

// Undoing a setup says which program a plugin runs again, and doesn't name one
// that it stops running.
func TestAnUndoSaysWhichPluginProgramComesBack(t *testing.T) {
	setup := []byte(`{"inoutSetup": 1, "settings": {"plugins": {"notes": {"exporter": "made-up-new"}}}}`)
	for _, c := range []struct{ before, comesBack string }{
		{`{"plugins": {"notes": {"exporter": "made-up-old"}}}`, `the plugin runs "made-up-old"`},
		{`{}`, ""},
	} {
		pc := computer(t, "darwin")
		pc.Declared = func() settings.PluginSettings {
			return settings.PluginSettings{"plugins.notes.exporter": {Type: "text", Runs: true}}
		}
		pc.has(t, "settings.json", c.before)
		load(t, pc, setup)
		back, err := pc.Back()
		if err != nil {
			t.Fatal(err)
		}
		runs := ""
		for _, r := range back.Runs {
			runs += r.What + ": " + r.Does + "\n"
		}
		if strings.Contains(runs, "made-up-new") || c.comesBack != "" && !strings.Contains(runs, c.comesBack) || !strings.Contains(runs, "can include starting a program") {
			t.Errorf("before it was %s:\n%s", c.before, runs)
		}
	}
}
