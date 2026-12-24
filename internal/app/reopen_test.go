package app

import (
	"strings"
	"testing"
)

// Opened again, the settings are on the one they were on, in its group, with
// nothing typed.
func TestSettingsOpenWithNothingTyped(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Time format")
	typeText(h, "sound")
	was := h.m.settingsPage.sel
	h.m.CloseFloat()
	h.press("ctrl+b", ",")
	p := h.m.settingsPage
	if r, _ := p.row(); p.finding() || p.sel != was || p.group != groupOf(r) {
		t.Errorf("typed %q, on %s (was %s) in %s", p.find.Value(), p.sel, was, p.group)
	}
	typeText(h, "wheel")
	if p.find.Value() != "wheel" {
		t.Errorf("typed %q", p.find.Value())
	}
	h.m.CloseFloat()
	h.palettePick("load a setup")
	if h.m.setupUp() == nil {
		t.Errorf("the last search was in the way:\n%s", h.plain())
	}
}

// Changing one side of a pair of themes doesn't write over the other, changed
// by hand just before.
func TestAPairChangedByHandMeanwhile(t *testing.T) {
	h, path := themeHarness(t, `{"theme":{"light":"light","dark":"nord"}}`)
	h.resize(160, 45)
	h.press("ctrl+b", ",")
	goToRow(t, h, "Theme in light mode")
	h.press("enter")
	if r := h.m.rowNow(); r.key != lightKey || h.m.themes == nil {
		t.Fatalf("it's on %s", r.key)
	}
	h.toTheme("solarized-light")
	const byHand = `{"theme":{"light":"light","dark":"dracula"}}`
	writeSettings(t, path, byHand)
	h.press("enter")
	if got := strings.Join(strings.Fields(fileValue(t, path, "theme")), ""); got != `{"light":"light","dark":"dracula"}` {
		t.Errorf("the file has %s", got)
	}
	wantSaid(t, "beside it", foot(t, h), "it was changed in the file just before")
}
