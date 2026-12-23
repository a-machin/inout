package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// A mistake is said with its line when the window starts and when one is made
// while it's open, once each, and beside the setting on the page. The other
// settings go on applying and can be changed.
func TestAMistakeInSettingsIsSaid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	writeSettings(t, path, "{\n\"motion\": \"fsat\",\n\"notify\": false}")
	set, err := settings.Load(path) // as main does
	if err != nil {
		t.Fatal(err)
	}
	h := startWith(t, Options{Settings: set, SettingsFile: path}, 120, 30, slices.Clone(threeTabs))
	if want := `settings.json line 2: motion has to be "auto", "on" or "off"`; h.m.notice != want {
		t.Fatalf("at the start the notice is %q, want %q", h.m.notice, want)
	}
	h.m.notice = ""
	writeSettings(t, path, "{\n\"notify\": true,\n\"motion\": \"fsat\",\n\"keys\": {\"zoom\": \"ctrl+n\",\n\"palette\": \"ctrl+n\"}}")
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if !strings.HasPrefix(h.m.notice, "settings.json line ") || !strings.Contains(h.m.notice, "can't have ctrl+n") || strings.Contains(h.m.notice, "more)") {
		t.Fatalf("the new one alone should be said: %q", h.m.notice)
	}
	if !h.m.set.Notify {
		t.Error("the good one didn't apply")
	}
	h.press("ctrl+b", ",")
	goToRow(t, h, "Motion")
	if text := strings.Join(pageLines(t, h), "\n"); !strings.Contains(text, "settings.json line 3: motion has to be") {
		t.Errorf("not beside the setting:\n%s", text)
	}
	goToRow(t, h, "Top bar")
	h.press("enter")
	if v := fileValue(t, path, "topBar"); v == "" {
		t.Error("another setting couldn't be changed")
	}
	if v := fileValue(t, path, "motion"); v != `"fsat"` {
		t.Errorf("the bad one is now %s", v)
	}
	writeSettings(t, path, "{}")
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if len(h.m.settingsWrong) != 0 || strings.Contains(h.m.notice, "line") {
		t.Errorf("put right, but it still says %q", h.m.notice)
	}
}

// Text half typed on the page stays when settings.json changes under it.
func TestAHandEditLeavesTheTextBoxAlone(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Improvements time")
	h.press("enter", "ctrl+u")
	typeText(h, "17:")
	writeSettings(t, path, `{"notify": false}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if p := h.m.settingsPage; p.input == nil || p.input.Value() != "17:" {
		t.Fatal("the box lost what was typed")
	}
	h.press("enter")
	if h.m.notice != `Improvements time has to be a 24-hour time, such as "09:00"` {
		t.Errorf("notice %q", h.m.notice)
	}
	typeText(h, "30")
	h.press("enter")
	if v := fileValue(t, path, "improvements.time"); v != `"17:30"` || fileValue(t, path, "notify") != "false" {
		t.Errorf("time %s", v)
	}
}

// The page keeps two lines for a sentence, so none is cut short.
func TestSettingsSentencesFit(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	inner, _ := h.m.settingsInner()
	for i, r := range h.m.settingsRows() {
		h.m.settingsPage.sel = i
		if lines, _ := h.m.settingsAbout(inner); strings.HasSuffix(lines[len(lines)-1], "…") {
			t.Errorf("%s: %q", r.label, lines)
		}
	}
}

func TestNumbersSayWhatTheyCount(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"harness": {"freshAfterMinutes": 0}, "sleepAfterHours": 0}`)
	for label, want := range map[string]string{"Harness fresh after": "0, every time", "Sleep after": "0, never", "Scrollback": "10000 lines"} {
		goToRow(t, h, label)
		if r := pageRow(t, h, label); !strings.Contains(r, want) {
			t.Errorf("%s row %q, want %q", label, r, want)
		}
	}
}

// A plugin's own settings are checked against what it says it takes, once the
// window knows its plugins.
func TestAPluginsBadValueIsSaid(t *testing.T) {
	h, path := settingsHarness(t, `{}`)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	writeSettings(t, path, "{\"plugins\": {\n\"notes\": {\n\"recordModel\": \"gpt\",\n\"other\": 3}}}")
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	want := `settings.json line 3: Claude's record model can't be that, so haiku is shown`
	if h.m.notice != want {
		t.Fatalf("notice %q, want %q", h.m.notice, want)
	}
	h.press("ctrl+b", ",")
	goToRow(t, h, "Claude's record model")
	if text := strings.Join(strings.Fields(strings.ReplaceAll(strings.Join(pageLines(t, h), " "), "│", " ")), " "); !strings.Contains(text, want) {
		t.Errorf("not beside the setting:\n%s", text)
	}
	h.press("esc")

	// Known only once the plugins are: at a start the settings come first.
	h, path = settingsHarness(t, `{}`)
	writeSettings(t, path, `{"plugins": {"notes": {"askHours": 900}}}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if h.m.notice != "" {
		t.Fatalf("before the plugins are known it says %q", h.m.notice)
	}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	if !strings.Contains(h.m.notice, "line 1: Asks' hours can't be that, so 24 is shown") {
		t.Errorf("notice %q", h.m.notice)
	}
}

// Started on a file that won't read, the window says the defaults are in use,
// and goes on saying so when its plugins arrive.
func TestABrokenFileAtTheStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	writeSettings(t, path, "{\n\"vim\" true}")
	set, err := settings.Load(path)
	if err == nil {
		t.Fatal("it read")
	}
	h := startWith(t, Options{Settings: set, SettingsFile: path}, 120, 30, slices.Clone(threeTabs))
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	if n := h.m.notice; !strings.Contains(n, "line 2") || !strings.Contains(n, "defaults are in use") {
		t.Errorf("notice %q", n)
	}
	writeSettings(t, path, "{}")
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if h.m.notice != "" {
		t.Errorf("put right, but it still says %q", h.m.notice)
	}
}

// Opening the page says what no row can: a name that isn't a setting. Lines
// are the file's as it is now, and an object that isn't one is said beside
// each setting it would hold.
func TestThePageFindsMistakesAgain(t *testing.T) {
	h, path := settingsHarness(t, `{}`)
	writeSettings(t, path, "{\n\"harness\": 5,\n\"tabIcon\": 1,\n\"keys\": {\"zoom\": \"ctrl+n\", \"palette\": \"ctrl+n\"}}")
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	h.m.notice = ""
	writeSettings(t, path, "{\n\n\"harness\": 5,\n\"tabIcon\": 1,\n\"keys\": {\"zoom\": \"ctrl+n\", \"palette\": \"ctrl+n\"}}")
	h.press("ctrl+b", ",")
	if !strings.HasPrefix(h.m.notice, "settings.json line 4: tabIcon isn't a setting") {
		t.Errorf("notice %q", h.m.notice)
	}
	for label, want := range map[string]string{"Your own keys": "settings.json line 5: ", "Harness fresh after": "settings.json line 3: harness has to be"} {
		goToRow(t, h, label)
		if text := strings.Join(pageLines(t, h), "\n"); !strings.Contains(text, want) {
			t.Errorf("%s doesn't say %q:\n%s", label, want, text)
		}
		h.press("g", "g")
	}
}

// A theme that isn't there is said with its line, as any other mistake is.
func TestAThemeThatIsNotThere(t *testing.T) {
	h, path := settingsHarness(t, `{}`)
	writeSettings(t, path, "{\n\"theme\": \"nrod\"}")
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if !strings.HasPrefix(h.m.notice, "settings.json line 2: ") || !strings.Contains(h.m.notice, "nrod") {
		t.Errorf("notice %q", h.m.notice)
	}
}

func TestShellSaysOpenTabsKeepTheirs(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	for _, r := range h.m.settingsRows() {
		if restart := strings.Contains(r.about, "restarts"); restart != (r.key == "scrollback") {
			t.Errorf("%s: %q", r.key, r.about)
		}
	}
}
