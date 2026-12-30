package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

func (h *harness) paletteType(query string) []palItem {
	h.t.Helper()
	h.press("ctrl+alt+p")
	typeText(h, query)
	return h.m.paletteResults()
}

func settingsFound(res []palItem) (out []string) {
	for _, it := range res {
		if it.kind == palSetting {
			out = append(out, it.label)
		}
	}
	return out
}

func TestThePaletteFindsSettings(t *testing.T) {
	for typed, want := range map[string]string{"sound": "Sound", "dark": "Theme", "ping": "sound", "colour": "", "color": "", "bigger": ""} {
		h, _ := themeHarness(t, `{}`)
		found := settingsFound(h.paletteType(typed))
		if typed != "bigger" && len(found) == 0 {
			t.Errorf("%s finds nothing", typed)
		}
		if want != "" && !slices.ContainsFunc(found, func(l string) bool { return strings.Contains(strings.ToLower(l), strings.ToLower(want)) }) {
			t.Errorf("%s finds %q", typed, found)
		}
	}
}

// Every setting is found by each of its own words.
func TestThePaletteFindsEverySettingByItsWords(t *testing.T) {
	h, _ := themeHarness(t, `{}`)
	h.press("ctrl+alt+p")
	k := h.m.settingsListed()
	for i, r := range k.rows {
		for _, w := range strings.Fields(r.entry.Find) {
			if len(w) < 3 || k.finder.Whole(w) == nil {
				continue // an idle one
			}
			if !slices.Contains(k.finder.Whole(w), i) {
				t.Errorf("%q doesn't find %s", w, r.label)
			}
		}
	}
}

// What the palette found before is where it was, with the highlight on it, and
// settings come after.
func TestSettingsComeAfterEverythingElse(t *testing.T) {
	for _, typed := range []string{"theme", "settings", "notif", "side", "help", "new", "note"} {
		h, _ := themeHarness(t, `{}`)
		res := h.paletteType(typed)
		at := slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSetting })
		if at < 0 {
			continue
		}
		for _, it := range res[at:] {
			if it.kind != palSetting {
				t.Errorf("%s: %q is under a setting", typed, it.label)
			}
		}
		if sel := h.m.palette.sel; at > 0 && sel >= at {
			t.Errorf("%s: the highlight is on %q", typed, res[sel].label)
		}
	}
}

func TestChangingASettingInThePalette(t *testing.T) {
	h, path := themeHarness(t, `{"motion":"off"}`)
	res := h.paletteType("motion")
	at := slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSetting })
	if at < 0 {
		t.Fatalf("not found in %v", res)
	}
	if res[at].right != "off" {
		t.Errorf("it says it's %q", res[at].right)
	}
	h.m.palette.sel = at
	h.press("enter")
	rows := h.m.paletteResults()
	if h.m.palette == nil || len(rows) == 0 || rows[h.m.palette.sel].right != "now" || !strings.HasPrefix(rows[h.m.palette.sel].label, "◉") {
		t.Fatalf("its choices aren't listed on the one it has:\n%s", h.plain())
	}
	if fileValue(t, path, "motion") != `"off"` {
		t.Fatal("the first enter changed it")
	}
	h.press("esc")
	if h.m.palette == nil || h.m.palette.input.Value() != "motion" || h.m.palette.sel != at {
		t.Fatal("esc didn't go back to what was typed")
	}
	h.press("enter")
	to := slices.IndexFunc(h.m.paletteResults(), func(it palItem) bool { return it.label == "○ on" })
	if to < 0 {
		t.Fatalf("no on in\n%s", h.plain())
	}
	h.m.palette.sel = to
	h.press("enter")
	if h.m.palette != nil || fileValue(t, path, "motion") != `"on"` || !strings.HasSuffix(h.m.notice, ": on") {
		t.Errorf("the file has %s and the bar says %q", fileValue(t, path, "motion"), h.m.notice)
	}
}

// One with an editor of its own is there once, and opens on the first of it.
func TestThePaletteListsAnEditorsSettingOnce(t *testing.T) {
	h, _ := themeHarness(t, `{}`)
	h.paletteType("rebind")
	res := h.m.paletteResults()
	at := slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSetting })
	if n := len(settingsFound(res)); at < 0 || n != 1 {
		t.Fatalf("%d rows", n)
	}
	h.m.palette.sel = at
	h.press("enter")
	if !h.m.placeShowing() || h.m.rowNow().key != "keys" {
		t.Errorf("opened\n%s", h.plain())
	}
}

// One that's typed, or has a list of its own, opens Settings on it.
func TestAnyOtherSettingOpensSettings(t *testing.T) {
	for typed, label := range map[string]string{"wheel": "Lines the wheel scrolls", "follow system": "Switch with light and dark mode"} {
		h, _ := themeHarness(t, `{}`)
		res := h.paletteType(typed)
		at := slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSetting })
		if at < 0 {
			t.Errorf("%s finds nothing", typed)
			continue
		}
		id := res[at].setting
		h.m.palette.sel = at
		h.press("enter")
		if h.m.palette != nil && h.m.palette.choosing != nil {
			continue // a switch
		}
		if !h.m.placeShowing() || h.m.settingsPage.sel != id || !h.m.settingsPage.inside {
			t.Errorf("%s (%s) opened\n%s", typed, label, h.plain())
		}
	}
}

// A project called InOut isn't taken for the app.
func TestAProjectsSettingsSaySo(t *testing.T) {
	h := pickerWindow(t, "1b1")
	for _, it := range h.paletteType("settings") {
		if it.kind == palSettings && !strings.HasSuffix(it.label, " project settings") {
			t.Errorf("%q", it.label)
		}
	}
}

// The value of a plugin's setting that could be a password isn't in the list.
func TestThePaletteHidesPluginsText(t *testing.T) {
	h, _ := themeHarness(t, `{"plugins":{"tally":{"token":"Qwerty-made-up-1"}}}`)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{Settings: []protocol.PluginSetting{{Plugin: "tally", Key: "token", Title: "Tally token", Type: "text"}}}})
	res := h.paletteType("tally")
	if len(settingsFound(res)) == 0 {
		t.Fatal("not found")
	}
	if strings.Contains(h.plain(), "Qwerty") || !strings.Contains(h.plain(), hiddenText) {
		t.Errorf("\n%s", h.plain())
	}
}

func TestDrawingThePaletteDoesntListTheSettings(t *testing.T) {
	h, _ := themeHarness(t, `{}`)
	h.paletteType("sound")
	was := h.m.settingsListed().finder
	h.view()
	h.press("s")
	if h.m.settingsListed().finder != was {
		t.Error("a key listed them again")
	}
	writeSettings(t, h.m.settingsFile, `{"notifications":{"sound":"Frog"}}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	h.press("backspace")
	if !strings.Contains(h.plain(), "Frog") {
		t.Errorf("a change made elsewhere doesn't show:\n%s", h.plain())
	}

}

// Any word for them finds the shortcuts, before anything else.
func TestThePaletteFindsYourShortcuts(t *testing.T) {
	for _, typed := range []string{"key", "keys", "keyboard", "shortcut", "shortcuts", "hotkey", "keybinding", "key bindings"} {
		h, _ := themeHarness(t, `{}`)
		h.paletteType(typed)
		h.press("enter")
		if !h.m.placeShowing() || h.m.settingsPage.group != "Keys" || h.m.rowNow().key != "keys" {
			t.Errorf("%s opened\n%s", typed, h.plain())
		}
	}
	h, _ := themeHarness(t, `{}`)
	if res := h.paletteType("monkey"); slices.ContainsFunc(res, func(it palItem) bool { return it.kind == palShortcuts }) {
		t.Error("monkey finds the shortcuts")
	}
}

// One that spends the user's plan is only turned on where what it costs is said
// whole, so the palette opens Settings on it.
func TestASettingThatCostsOpensSettings(t *testing.T) {
	h, path := themeHarness(t, `{"askClosingQuestions":false}`)
	res := h.paletteType("closing questions by itself")
	at := slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSetting })
	if at < 0 {
		t.Fatalf("not found in %v", res)
	}
	h.m.palette.sel = at
	if !strings.Contains(h.plain(), settingCosts) {
		t.Errorf("the palette doesn't say it costs anything:\n%s", h.plain())
	}
	h.press("enter")
	if h.m.palette != nil || !h.m.placeShowing() || h.m.settingsPage.sel != res[at].setting || !h.m.settingsPage.inside {
		t.Fatalf("it opened\n%s", h.plain())
	}
	if got := fileValue(t, path, "askClosingQuestions"); got != "false" {
		t.Errorf("the file has %s", got)
	}
	if said := strings.Join(strings.Fields(h.plain()), " "); !strings.Contains(said, "60,000") {
		t.Errorf("Settings doesn't say what it costs:\n%s", h.plain())
	}
}

// Nor is it turned on in a window too small to say all of it.
func TestASettingThatCostsIsReadFirst(t *testing.T) {
	for _, c := range []struct {
		w, h int
		on   string
	}{{60, 16, "false"}, {80, 24, "true"}} {
		h, path := themeHarness(t, `{"askClosingQuestions":false}`)
		h.update(tea.WindowSizeMsg{Width: c.w, Height: c.h})
		h.m.openPlaceOn(settingRow{key: "askClosingQuestions"}.id(), true)
		h.m.settingsPage.on = 0
		h.press("enter")
		if got := fileValue(t, path, "askClosingQuestions"); got != c.on {
			t.Errorf("%dx%d: the file has %s, want %s, and the bar says %q:\n%s", c.w, c.h, got, c.on, h.m.notice, h.plain())
		}
	}
}

// A click on its value in the list goes into it, and turns it over only once it shows.
func TestAClickOnASettingThatCostsShowsItFirst(t *testing.T) {
	h, path := themeHarness(t, `{"askClosingQuestions":false}`)
	h.m.openPlaceOn(settingRow{key: "tokenUse"}.id(), false)
	id := settingRow{key: "askClosingQuestions"}.id()
	h.m.placeValueClick(id)
	if got := fileValue(t, path, "askClosingQuestions"); got != "false" || h.m.settingsPage.sel != id || !h.m.settingsPage.inside {
		t.Fatalf("the first click left %s in the file, on %q", got, h.m.settingsPage.sel)
	}
	h.m.placeValueClick(id)
	h.update(nil)
	if got := fileValue(t, path, "askClosingQuestions"); got != "true" {
		t.Errorf("the second left %s", got)
	}
}
