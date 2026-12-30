package app

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

func lastPlaceHint(h *harness) Hint {
	hs := settingsPlace{}.Hints(h.m)
	return hs[len(hs)-1]
}

// The way out says how many escs it takes and what they do, and a click on it
// does that.
func TestSettingsSayWhatEscDoes(t *testing.T) {
	for _, c := range []struct {
		name string
		vim  bool
		get  func(t *testing.T, h *harness)
		says string
		then func(h *harness) bool
	}{
		{"the list, vim keys", true, func(*testing.T, *harness) {}, "esc esc close", func(h *harness) bool { return !h.m.placeShowing() }},
		{"the list", false, func(*testing.T, *harness) {}, "esc close", func(h *harness) bool { return !h.m.placeShowing() }},
		{"the list once typing's stopped", true, func(_ *testing.T, h *harness) { h.press("esc") }, "esc close", func(h *harness) bool { return !h.m.placeShowing() }},
		{"something found, vim keys", true, func(_ *testing.T, h *harness) { typeText(h, "wheel") }, "esc esc clear",
			func(h *harness) bool { return h.m.placeShowing() && !h.m.settingsPage.finding() }},
		{"something found", false, func(_ *testing.T, h *harness) { typeText(h, "wheel") }, "esc clear",
			func(h *harness) bool { return h.m.placeShowing() && !h.m.settingsPage.finding() }},
		{"in a choice", true, func(t *testing.T, h *harness) { goToRow(t, h, "Vim keys"); h.press("enter") }, "esc back",
			func(h *harness) bool { return h.m.placeShowing() && !h.m.settingsPage.inside }},
		{"in a box, vim keys", true, func(t *testing.T, h *harness) { goToRow(t, h, "Program for a shell tab"); h.press("enter") }, "esc esc cancel",
			func(h *harness) bool { return h.m.placeShowing() && !h.m.settingsPage.typing() }},
		{"in a box after one", true, func(t *testing.T, h *harness) { goToRow(t, h, "Program for a shell tab"); h.press("enter", "esc") }, "esc cancel",
			func(h *harness) bool { return h.m.placeShowing() && !h.m.settingsPage.typing() }},
		{"in a box", false, func(t *testing.T, h *harness) { goToRow(t, h, "Program for a shell tab"); h.press("enter") }, "esc cancel",
			func(h *harness) bool { return h.m.placeShowing() && !h.m.settingsPage.typing() }},
	} {
		for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 45}, {Width: 80, Height: 24}} {
			h, _ := settingsPageHarness(t, map[bool]string{true: `{"vim": true}`, false: `{"vim": false}`}[c.vim])
			h.update(size)
			c.get(t, h)
			hint := lastPlaceHint(h)
			if got := hint.Key + " " + hint.Label; got != c.says {
				t.Errorf("%s at %d wide: the bar says %q, want %q", c.name, size.Width, got, c.says)
			}
			h.m.runHint(hint)
			if !c.then(h) {
				t.Errorf("%s at %d wide: a click on %q did something else", c.name, size.Width, c.says)
			}
		}
	}
}

// The bar in a setting's picture has the keys as they're set.
func TestThePictureHasYourKeys(t *testing.T) {
	h, _ := settingsHarness(t, `{"prefix": "ctrl+a", "keys": {"new-tab": "ctrl+n"}}`)
	if err := h.m.reloadSettings(false); err != nil {
		t.Fatal(err)
	}
	h.press("ctrl+a", ",")
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	goToRow(t, h, "Shortcuts along the bottom")
	wantSaid(t, "the picture", pageText(t, h), "^a more keys · ^n new shell")
	h, _ = settingsPageHarness(t, `{"keys": {"new-tab": "none prefix t"}}`)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	goToRow(t, h, "Shortcuts along the bottom")
	if text := pageText(t, h); strings.Contains(text, "^t new shell") {
		t.Errorf("it has a key that was taken away:\n%s", text)
	}
}

// What a setting says of itself never names a shortcut as if it couldn't be
// changed.
func TestNoSettingNamesAKeyThatCanBeChanged(t *testing.T) {
	key := regexp.MustCompile(`(?i)\b(ctrl|alt|cmd|shift)\+\S|[\^⌥⇧⌘][a-z,.⇧⌥]|\bprefix then\b|\bpress \S for\b|\bsuch as \S for\b`)
	ok := func(s string) bool { return !key.MatchString(s) || strings.Contains(s, "unless you've changed it") }
	for _, set := range append(settings.List(), settings.ProjectList()...) {
		for _, s := range []string{set.Label, set.About, set.Own} {
			if !ok(s) {
				t.Errorf("%s names a key: %q", set.Name, s)
			}
		}
	}
	h := projectPage(t, own("about", "Panes."))
	for _, r := range h.m.settingsPage.rows {
		if r.item == "" && r.kind != rowChange && !(ok(r.label) && ok(r.about) && ok(r.source)) {
			t.Errorf("%s names a key: %q %q", r.id(), r.about, r.source)
		}
	}
	if ok("Press ctrl+b first.") || ok("^b opens it") {
		t.Error("it wouldn't see one")
	}
}

func TestAFormSaysWhatEscDoes(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"vim": true}`)
	f := &placeForm{fields: []*formField{newField(h.m, "Name", "", "", "Notes")}}
	says := func(want string) {
		t.Helper()
		hs := f.hints(h.m)
		if got := hs[len(hs)-1]; got.Key+" "+got.Label != want || got.Press != got.Key {
			t.Errorf("it says %q %q and presses %q, want %q", got.Key, got.Label, got.Press, want)
		}
	}
	says("esc esc back")
	f.fields[0].in.Feed("x", "x")
	says("esc esc cancel")
	f.fields[0].in.Feed("esc", "")
	says("esc cancel")
	f.on = 1
	says("esc cancel")
}

// What a project's setting is without its own is said whole: the button to go
// back to it moves to a line of its own when the two don't fit on one.
func TestWhatAProjectHasWithoutItsOwnIsSaidWhole(t *testing.T) {
	h := projectPage(t, own("sleepAfterHours", float64(6)))
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	goToRow(t, h, "Put sessions to sleep")
	if got := h.plain(); !strings.Contains(got, "Without it    never, the default") {
		t.Errorf("cut off:\n%s", got)
	}
	clickOn(t, h, "Use main settings", 2)
	if _, changes := sentFor(h); changes != 1 {
		t.Errorf("the button asked for %d changes", changes)
	}
}

// A plugin's setting nobody has filled in says what happens now.
func TestTheRecordsProgramSaysWhichRuns(t *testing.T) {
	r := pluginRow(protocol.PluginSetting{Plugin: "notes", Key: "claude", Type: "text"})
	if r.empty != "the claude you have" {
		t.Errorf("it says %q", r.empty)
	}
}
