package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// settingsPageHarness is a window on a settings file holding text, with
// the settings open.
func settingsPageHarness(t *testing.T, text string) (*harness, string) {
	t.Helper()
	h, path := settingsHarness(t, text)
	if err := h.m.reloadSettings(false); err != nil { // as the window's start does
		t.Fatal(err)
	}
	h.press("ctrl+b", ",")
	if !h.m.placeShowing() {
		t.Fatal("prefix , didn't open the settings")
	}
	h.srv.take()
	return h, path
}

// pageLines is the settings as plain text, a line each.
func pageLines(t *testing.T, h *harness) []string {
	t.Helper()
	if !h.m.placeShowing() {
		t.Fatalf("the settings aren't open in\n%s", h.plain())
	}
	in := h.m.openScope().Inner(h.m)
	return strings.Split(ansi.Strip(settingsPlace{}.View(h.m, in.W, in.H)), "\n")
}

// pageRow is the line in the middle for the setting labelled label.
func pageRow(t *testing.T, h *harness, label string) string {
	t.Helper()
	for _, shortcut := range []bool{false, true} { // one may be called the same as a setting
		for i, r := range h.m.settingsPage.rows {
			if r.label == label && (r.item != "") == shortcut {
				return ansi.Strip(h.m.placeListLine(placeLine{row: i}, 50))
			}
		}
	}
	t.Fatalf("no setting %q", label)
	return ""
}

// foot is what's said of the selected setting, as one line.
func foot(t *testing.T, h *harness) string {
	t.Helper()
	var b strings.Builder
	for _, l := range h.m.placeDetail(h.m.placeLayout()).lines {
		b.WriteString(ansi.Strip(l.text) + " ")
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// goToRow finds the setting labelled label by typing that, as A does. The
// project's is the one it finds when the project's settings show.
func goToRow(t *testing.T, h *harness, label string) {
	t.Helper()
	p := h.m.settingsPage
	project := ""
	if r, ok := p.row(); p.group == groupProject || ok && r.project != "" {
		project = p.here
	}
	for range 8 {
		if p.find.Value() == "" && !p.inside && !p.typing() {
			break
		}
		h.press("esc")
	}
	if p.moving {
		h.press("i")
	}
	typeText(h, label)
	h.press("home")
	for range p.list {
		if r, ok := p.row(); ok && r.label == label && r.project == project {
			return
		}
		h.press("down")
	}
	t.Fatalf("typing %q doesn't find it", label)
}

// fileValue is key's value in the settings file, as JSON, "" when it has
// none. A dot goes into an object.
func fileValue(t *testing.T, path, key string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range strings.Split(key, ".") {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("%v in %s", err, data)
		}
		if data = m[k]; data == nil {
			return ""
		}
	}
	return strings.Join(strings.Fields(string(data)), "")
}

func TestSettingsChangeWritesFile(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false, "tabBarWidth": 40}`)
	wide(h)
	goToRow(t, h, "Wait before the shortcut list")
	h.press("right")
	if got := fileValue(t, path, "keyPopup.delayMs"); got != "400" {
		t.Fatalf("file has keyPopup.delayMs %q", got)
	}
	if got := h.m.set.KeyPopup.DelayMs; got != 400 {
		t.Errorf("the window has %d", got)
	}
	h.srv.last(t, protocol.TypeSettingsChanged)
	if r := pageRow(t, h, "Wait before the shortcut list"); !strings.Contains(r, "‹ 400 ms") {
		t.Errorf("row %q", r)
	}
	if fileValue(t, path, "topBar") != "false" || fileValue(t, path, "tabBarWidth") != "40" {
		t.Error("the other settings weren't kept")
	}

	h2, path2 := settingsPageHarness(t, `{"keyPopup": {"delayMs": 0}}`)
	goToRow(t, h2, "Wait before the shortcut list")
	before, _ := os.ReadFile(path2)
	h2.press("left")
	if after, _ := os.ReadFile(path2); string(after) != string(before) {
		t.Errorf("h at 0 wrote %s", after)
	}
	if h2.m.set.KeyPopup.DelayMs != 0 {
		t.Errorf("delay %d", h2.m.set.KeyPopup.DelayMs)
	}
}

func TestSettingsChoiceStopsAtEnds(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Icons in notifications and history")
	h.press("left")
	if v := fileValue(t, path, "tabIcons"); v != "" {
		t.Errorf("h at emoji wrote %s", v)
	}
	h.press("right")
	if v := fileValue(t, path, "tabIcons"); v != `"symbols"` {
		t.Fatalf("l wrote %s", v)
	}
	if h.m.set.TabIcons != "symbols" {
		t.Errorf("window has %q", h.m.set.TabIcons)
	}
	h.press("right", "right")
	if v := fileValue(t, path, "tabIcons"); v != `"off"` {
		t.Errorf("l l wrote %s", v)
	}
	h.press("right") // the arrows too
	if v := fileValue(t, path, "tabIcons"); v != `"off"` {
		t.Errorf("right at the end wrote %s", v)
	}
	h.press("left")
	if v := fileValue(t, path, "tabIcons"); v != `"symbols"` {
		t.Errorf("left wrote %s", v)
	}
}

// Another window saved: the open page steps from the file's new value.
func TestSettingsChangedElsewhereRereads(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	wide(h)
	goToRow(t, h, "Wait before the shortcut list")
	writeSettings(t, path, `{"keyPopup": {"delayMs": 500}}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if r := pageRow(t, h, "Wait before the shortcut list"); !strings.Contains(r, "‹ 500 ms") {
		t.Errorf("row %q", r)
	}
	h.press("right")
	if v := fileValue(t, path, "keyPopup.delayMs"); v != "600" {
		t.Fatalf("l wrote %s, want 600", v)
	}
}

func TestSettingsKeyHintsRowTurnsHintsOff(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	if r := pageRow(t, h, "Shortcuts along the bottom"); !strings.Contains(r, "shown") {
		t.Fatalf("row %q", r)
	}
	goToRow(t, h, "Shortcuts along the bottom")
	h.press("right")
	if got := fileValue(t, path, "keyHints"); got != "false" {
		t.Fatalf("file has keyHints %q", got)
	}
	if h.m.set.KeyHints {
		t.Error("the window still shows key hints")
	}
	if r := pageRow(t, h, "Shortcuts along the bottom"); !strings.Contains(r, "hidden") {
		t.Errorf("row %q", r)
	}
}

// notesSettings is a plugin's settings as the server sends them: each
// default as JSON gives it, a number's a float64.
var notesSettings = &protocol.PluginsInfo{Settings: []protocol.PluginSetting{
	{Plugin: "notes", Key: "record", Title: "Claude's record", About: "Keeps a short record of what each tab's Claude did.", Type: "bool", Default: true},
	{Plugin: "notes", Key: "recordModel", Title: "Claude's record model", About: "The model that writes the record.", Type: "choice", Choices: []string{"haiku", "sonnet"}, Default: "haiku"},
	{Plugin: "notes", Key: "askHours", Title: "Asks' hours", About: "How long an Ask stays before it closes.", Type: "number", Min: 1, Max: 24, Default: float64(4)},
	{Plugin: "notes", Key: "claude", Title: "Claude program", Type: "text", Default: "claude"},
	{Plugin: "notes", Key: "strip", Title: "Notes strip", Type: "bool", Choices: []string{"hidden", "shown"}},
}}

// The settings page covers the tab: the show says so while it's open, and
// stops saying so when it closes.
func TestShowSaysCoveredUnderSettings(t *testing.T) {
	h := pickerWindow(t, "1b1")
	h.press("ctrl+b", ",")
	if s := h.srv.last(t, protocol.TypeShow); !s.Covered {
		t.Fatalf("under settings: %+v", s)
	}
	h.press("esc", "esc")
	if s := h.srv.last(t, protocol.TypeShow); s.Covered {
		t.Fatalf("settings closed: %+v", s)
	}
}

// While finding, the groups with nothing found are dimmed.
func TestGroupsWithNothingFoundAreDimmed(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	draw := func(name string) string { return h.m.placeGroupRow(placeGroupLine{group: name}, 30) }
	was, keysWas := draw("Notifications"), draw("Keys")
	h.press("/")
	typeText(h, "wheel")
	if draw("Notifications") == was {
		t.Error("a group with nothing found looks as it did")
	}
	if draw("Keys") != keysWas {
		t.Error("the group it's in is dimmed")
	}
}

// Settings are found by how people say it, and the first key by its sign.
func TestFindingByWhatPeopleSay(t *testing.T) {
	for typed, want := range map[string]string{"told less": "notifications.", "too many messages": "notifications.", "^b": "prefix", "ctrl+b": "prefix"} {
		h, _ := settingsPageHarness(t, `{"vim": false}`)
		typeText(h, typed)
		if r := h.m.rowNow(); !strings.HasPrefix(r.key, want) {
			t.Errorf("%q finds %s first of %q", typed, r.key, h.m.settingsPage.find.Value())
		}
	}
}
