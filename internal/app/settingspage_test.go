package app

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// settingsPageHarness is a window on a settings file holding text, with
// the settings page open.
func settingsPageHarness(t *testing.T, text string) (*harness, string) {
	t.Helper()
	h, path := settingsHarness(t, text)
	if err := h.m.reloadSettings(false); err != nil { // as the window's start does
		t.Fatal(err)
	}
	h.press("ctrl+b", ",")
	if h.m.mode != modeSettings || h.m.settingsPage == nil {
		t.Fatalf("prefix , left the window in mode %v", h.m.mode)
	}
	h.srv.take()
	return h, path
}

// pageLines is the settings box as plain text, a line each.
func pageLines(t *testing.T, h *harness) []string {
	t.Helper()
	box, _, _ := h.m.settingsBox()
	if box == "" {
		t.Fatalf("no settings box in\n%s", h.plain())
	}
	return strings.Split(ansi.Strip(box), "\n")
}

// pageRow is the box's line for the row labelled label.
func pageRow(t *testing.T, h *harness, label string) string {
	t.Helper()
	for _, l := range pageLines(t, h) {
		if strings.HasPrefix(strings.TrimPrefix(l, "│ "), label+" ") {
			return l
		}
	}
	t.Fatalf("no row %q in\n%s", label, strings.Join(pageLines(t, h), "\n"))
	return ""
}

// goToRow moves the selection to the row labelled label with j.
func goToRow(t *testing.T, h *harness, label string) {
	t.Helper()
	h.press("g", "g")
	for i, r := range h.m.settingsRows() {
		if r.label == label {
			for range i {
				h.press("j")
			}
			return
		}
	}
	t.Fatalf("no row %q", label)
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

func TestSettingsPageRows(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	var want []string
	for _, set := range settings.List() {
		want = append(want, set.Label)
	}
	var got []string
	for _, r := range h.m.settingsRows() {
		got = append(got, r.label)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rows %q", got)
	}
	lines := pageLines(t, h)
	if !strings.Contains(lines[0], "Settings") {
		t.Errorf("title %q", lines[0])
	}
	// About half the window shows, as in the other lists; G scrolls to the rest.
	shown := h.m.dropShown(len(h.m.settingsRows()))
	if shown >= len(h.m.settingsRows()) {
		t.Fatalf("all %d rows show in a 30-row window", shown)
	}
	text := strings.Join(lines, "\n")
	inOrder := func(text string, want []string) {
		t.Helper()
		at := 0
		for _, w := range want {
			i := strings.Index(text[at:], w)
			if i < 0 {
				t.Fatalf("%q missing or out of order in\n%s", w, text)
			}
			at += i
		}
	}
	inOrder(text, want[:shown])
	if strings.Contains(text, want[len(want)-1]) {
		t.Errorf("the last row shows before scrolling:\n%s", text)
	}
	h.press("G")
	inOrder(strings.Join(pageLines(t, h), "\n"), want[len(want)-shown:])
	if r := pageRow(t, h, "Extra plugin settings"); !strings.Contains(r, "nothing extra set") {
		t.Errorf("plugins row %q", r)
	}
	h.press("g", "g")
	if r := pageRow(t, h, "Vim keys"); !strings.Contains(r, "‹ on ›  off") {
		t.Errorf("vim row %q", r)
	}
	if r := pageRow(t, h, "Width of the sessions column"); strings.Contains(r, "‹") || !strings.Contains(r, "37") {
		t.Errorf("an unselected number row %q", r)
	}
	goToRow(t, h, "Wait before the shortcut list")
	if r := pageRow(t, h, "Wait before the shortcut list"); !strings.Contains(r, "‹ 300 milliseconds ›") {
		t.Errorf("selected key popup delay %q", r)
	}
	// The selected row's sentence, under a rule.
	text = strings.Join(pageLines(t, h), "\n")
	if !strings.Contains(text, "How long after the first key of a shortcut") || !strings.Contains(text, "──────") {
		t.Errorf("description in\n%s", text)
	}
}

func TestSettingsPageAt100x30(t *testing.T) {
	h, _ := settingsHarness(t, `{}`)
	h.update(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.press("ctrl+b", ",")
	goToRow(t, h, "Width of the projects column")
	box, _, _ := h.m.settingsBox()
	tabW, _ := h.m.tabArea()
	lines := strings.Split(ansi.Strip(box), "\n")
	if w := ansi.StringWidth(lines[0]); w != min(80, tabW-4) {
		t.Errorf("box %d wide in a tab area %d wide", w, tabW)
	}
	if !strings.HasPrefix(lines[0], "╭ Settings ─") {
		t.Errorf("title %q", lines[0])
	}
	if want := "│ Theme                               ‹ Dark ›"; !strings.HasPrefix(lines[1], want) {
		t.Errorf("first row %q, want it to start %q", lines[1], want)
	}
	if want := "│ Width of the projects column        ‹ 32 characters ›"; !strings.HasPrefix(lines[10], want) {
		t.Errorf("selected row %q, want it to start %q", lines[10], want)
	}
	if testing.Verbose() {
		t.Log("\n" + h.plain())
	}
}

// A page too short for its rows says how many are past each end.
func TestSettingsPageSaysThereAreMore(t *testing.T) {
	h, _ := settingsHarness(t, `{}`)
	h.update(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.press("ctrl+b", ",")
	foot := func() string { lines := pageLines(t, h); return strings.Trim(lines[len(lines)-1], "╰─╯ ") }
	past := len(h.m.settingsRows()) - h.m.settingsShown()
	if want := fmt.Sprintf("%d more below", past); foot() != want {
		t.Errorf("at the top it says %q, want %q", foot(), want)
	}
	for range h.m.settingsShown() {
		h.press("j")
	}
	if want := fmt.Sprintf("1 more above · %d more below", past-1); foot() != want {
		t.Errorf("a row down it says %q, want %q", foot(), want)
	}
	h.press("G")
	if want := fmt.Sprintf("%d more above", past); foot() != want {
		t.Errorf("at the end it says %q, want %q", foot(), want)
	}
	// The page takes at most half the window, less two rows (dropShown).
	h.update(tea.WindowSizeMsg{Width: 200, Height: 2 * (len(h.m.settingsRows()) + 2)})
	if foot() != "" {
		t.Errorf("with room for them all it says %q", foot())
	}
}

func TestSettingsChangeWritesFile(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false, "tabBarWidth": 40}`)
	goToRow(t, h, "Wait before the shortcut list")
	h.press("l")
	if got := fileValue(t, path, "keyPopup.delayMs"); got != "400" {
		t.Fatalf("file has keyPopup.delayMs %q", got)
	}
	if got := h.m.set.KeyPopup.DelayMs; got != 400 {
		t.Errorf("the window has %d", got)
	}
	h.srv.last(t, protocol.TypeSettingsChanged)
	if r := pageRow(t, h, "Wait before the shortcut list"); !strings.Contains(r, "‹ 400 milliseconds ›") {
		t.Errorf("row %q", r)
	}
	if fileValue(t, path, "topBar") != "false" || fileValue(t, path, "tabBarWidth") != "40" {
		t.Error("the other settings weren't kept")
	}

	h2, path2 := settingsPageHarness(t, `{"keyPopup": {"delayMs": 0}}`)
	goToRow(t, h2, "Wait before the shortcut list")
	before, _ := os.ReadFile(path2)
	h2.press("h")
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
	h.press("h")
	if v := fileValue(t, path, "tabIcons"); v != "" {
		t.Errorf("h at emoji wrote %s", v)
	}
	h.press("l")
	if v := fileValue(t, path, "tabIcons"); v != `"symbols"` {
		t.Fatalf("l wrote %s", v)
	}
	if h.m.set.TabIcons != "symbols" {
		t.Errorf("window has %q", h.m.set.TabIcons)
	}
	h.press("l", "l")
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

func TestSettingsEnterCyclesChoice(t *testing.T) {
	h, path := settingsPageHarness(t, `{"tabIcons": "off"}`)
	goToRow(t, h, "Icons in notifications and history")
	h.press("enter")
	if v := fileValue(t, path, "tabIcons"); v != `"emoji"` {
		t.Fatalf("enter at off wrote %s", v)
	}
	h.press("enter")
	if v := fileValue(t, path, "tabIcons"); v != `"symbols"` {
		t.Fatalf("enter wrote %s", v)
	}
	goToRow(t, h, "Vim keys")
	h.press("enter")
	if v := fileValue(t, path, "vim"); v != "false" || h.m.set.Vim {
		t.Fatalf("enter on vim wrote %s", v)
	}
}

func TestSettingsTypedNumberOutOfRange(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Wait before the shortcut list")
	h.press("enter")
	if p := h.m.settingsPage; p.input == nil || p.input.Value() != "300" {
		t.Fatalf("the box isn't open on 300: %+v", p.input)
	}
	before, _ := os.ReadFile(path)
	h.press("ctrl+u")
	typeText(h, "2001")
	h.press("enter")
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("2001 wrote %s", after)
	}
	if !strings.Contains(h.plain(), "\"Wait before the shortcut list\" must be 0 to 2000") {
		t.Errorf("strip in\n%s", h.plain())
	}
	h.press("ctrl+u")
	typeText(h, "wide")
	h.press("enter")
	if !strings.Contains(h.plain(), "\"Wait before the shortcut list\" must be a number") {
		t.Errorf("strip in\n%s", h.plain())
	}
	h.press("ctrl+u")
	typeText(h, "40")
	h.press("enter")
	if v := fileValue(t, path, "keyPopup.delayMs"); v != "40" {
		t.Fatalf("40 wrote %s", v)
	}
	if h.m.settingsPage.input != nil {
		t.Error("the box is still open")
	}
}

func TestSettingsPrefixCapture(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "First key of a shortcut")
	h.press("enter")
	if r := pageRow(t, h, "First key of a shortcut"); !strings.Contains(r, "Press the new key") {
		t.Fatalf("row %q", r)
	}
	h.press("x")
	if v := fileValue(t, path, "prefix"); v != "" {
		t.Fatalf("x wrote %s", v)
	}
	if !strings.Contains(h.plain(), "ctrl or alt") {
		t.Errorf("strip in\n%s", h.plain())
	}
	if h.m.mode != modeSettings {
		t.Fatalf("x left mode %v", h.m.mode)
	}
	h.press("enter", "ctrl+a")
	if v := fileValue(t, path, "prefix"); v != `"ctrl+a"` {
		t.Fatalf("ctrl+a wrote %s", v)
	}
	if h.m.keymap.Prefix() != "ctrl+a" {
		t.Errorf("keymap prefix %q", h.m.keymap.Prefix())
	}
	if h.m.mode != modeSettings {
		t.Fatalf("ctrl+a left mode %v", h.m.mode)
	}
	h.press("ctrl+a", ",")
	if h.m.mode != modeTab {
		t.Errorf("the new prefix then , left mode %v", h.m.mode)
	}
}

func TestSettingsTextRow(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Open files to edit with")
	h.press("enter")
	if p := h.m.settingsPage; p.input == nil || p.input.Value() != "nvim" {
		t.Fatalf("box %+v", p.input)
	}
	h.press("ctrl+u")
	typeText(h, "code -w")
	h.press("enter")
	if v := fileValue(t, path, "edit"); v != `["code","-w"]` {
		t.Fatalf("wrote %s", v)
	}
	h.press("enter", "ctrl+u", "enter")
	if v := fileValue(t, path, "edit"); v != `["code","-w"]` {
		t.Fatalf("empty wrote %s", v)
	}
	if !strings.Contains(h.plain(), "\"Open files to edit with\" can't be empty") {
		t.Errorf("strip in\n%s", h.plain())
	}
	// Esc leaves the box (vim: to normal, then out).
	h.press("esc", "esc")
	if h.m.settingsPage.input != nil || h.m.mode != modeSettings {
		t.Errorf("esc esc left the box %v, mode %v", h.m.settingsPage.input, h.m.mode)
	}
	goToRow(t, h, "Program for a shell tab")
	h.press("enter", "ctrl+u")
	typeText(h, "/bin/bash")
	h.press("enter")
	if v := fileValue(t, path, "shell"); v != `"/bin/bash"` {
		t.Fatalf("shell wrote %s", v)
	}
}

func TestSettingsShownRowDoesNothing(t *testing.T) {
	h, path := settingsPageHarness(t, `{"keys": {"copy-mode": "ctrl+s", "zoom": "ctrl+z"}}`)
	goToRow(t, h, "Your own shortcuts")
	if r := pageRow(t, h, "Your own shortcuts"); !strings.Contains(r, "2 changed") {
		t.Fatalf("row %q", r)
	}
	before, _ := os.ReadFile(path)
	h.press("l", "h", "enter", "right")
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("wrote %s", after)
	}
	if h.m.settingsPage.input != nil || h.m.mode != modeSettings {
		t.Errorf("enter opened something: mode %v", h.m.mode)
	}
}

func TestSettingsBrokenFile(t *testing.T) {
	h, path := settingsHarness(t, `{"scrollback": 2000`)
	h.press("ctrl+b", ",")
	if r := pageRow(t, h, "Width of the sessions column"); !strings.Contains(r, "37") {
		t.Errorf("not the default: %q", r)
	}
	text := strings.Join(pageLines(t, h), "\n")
	if !strings.Contains(text, "can't be read") {
		t.Errorf("description in\n%s", text)
	}
	before, _ := os.ReadFile(path)
	goToRow(t, h, "Wait before the shortcut list")
	h.press("l")
	goToRow(t, h, "Vim keys")
	h.press("enter")
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("the broken file changed to %s", after)
	}
	if !strings.Contains(h.plain(), "can't be read") {
		t.Errorf("strip in\n%s", h.plain())
	}
}

func TestSettingsEOpensFile(t *testing.T) {
	h, path := settingsPageHarness(t, `{"edit": ["hx"]}`)
	h.press("e")
	got := h.srv.last(t, protocol.TypeNew)
	if got.Kind != "command" || !slices.Equal(got.Argv, []string{"hx", path}) {
		t.Fatalf("sent %+v", got)
	}
	if h.m.mode != modeTab || h.m.settingsPage != nil {
		t.Errorf("the page is still open: mode %v", h.m.mode)
	}
}

func TestSettingsPrefixCommaToggles(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	h.press("ctrl+b", ",")
	if h.m.mode != modeTab || h.m.settingsPage != nil {
		t.Fatalf("prefix , left mode %v", h.m.mode)
	}
	h.press("ctrl+b", ",", "esc")
	if h.m.mode != modeTab || h.m.settingsPage != nil {
		t.Fatalf("esc left mode %v", h.m.mode)
	}
	// The prefix then another key does nothing and leaves it open.
	h.press("ctrl+b", ",", "ctrl+b", "z")
	if h.m.mode != modeSettings {
		t.Fatalf("prefix z left mode %v", h.m.mode)
	}
}

func TestSettingsIsInThePalette(t *testing.T) {
	h, _ := settingsHarness(t, `{}`)
	h.press("ctrl+alt+p")
	h.m.palette.input.Insert("settings")
	found := false
	for _, it := range h.m.paletteResults() {
		found = found || it.action == keys.Settings && it.label == "Settings"
	}
	if !found {
		t.Fatal("the palette has no Settings")
	}
	h.press("enter")
	if h.m.mode != modeSettings {
		t.Fatalf("mode %v", h.m.mode)
	}
}

func TestSettingsVimOff(t *testing.T) {
	h, path := settingsPageHarness(t, `{"vim": false}`)
	h.press("j")
	if h.m.settingsPage.sel != 0 {
		t.Fatalf("j moved to %d with vim off", h.m.settingsPage.sel)
	}
	h.press("down")
	if h.m.settingsPage.sel != 1 {
		t.Fatalf("down left row %d", h.m.settingsPage.sel)
	}
	for h.m.settingsRows()[h.m.settingsPage.sel].key != "keyPopup.delayMs" {
		h.press("down")
	}
	h.press("l")
	if v := fileValue(t, path, "keyPopup.delayMs"); v != "" {
		t.Errorf("l changed it with vim off: %s", v)
	}
	h.press("right")
	if v := fileValue(t, path, "keyPopup.delayMs"); v != "400" {
		t.Errorf("right wrote %s", v)
	}
	if got := barText(h); !strings.Contains(got, "←/→ change") || !strings.Contains(got, "↑/↓ move") {
		t.Errorf("the hints are %q", got)
	}
}

func TestSettingsClickPicksChoice(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	box, bx, by := h.m.settingsBox()
	lines := strings.Split(ansi.Strip(box), "\n")
	row := slices.IndexFunc(h.m.settingsRows(), func(r settingRow) bool { return r.label == "Icons in notifications and history" })
	line := lines[1+row]
	col := ansi.StringWidth(line[:strings.Index(line, "shapes")])
	h.clicked(bx+col+2, by+1+row)
	if v := fileValue(t, path, "tabIcons"); v != `"symbols"` {
		t.Fatalf("the click wrote %s", v)
	}
	if h.m.settingsPage.sel != row {
		t.Errorf("selected %d", h.m.settingsPage.sel)
	}
	// A click on another row's label selects it.
	h.clicked(bx+3, by+1+2)
	if h.m.settingsPage.sel != 2 {
		t.Errorf("selected %d", h.m.settingsPage.sel)
	}
	w := ansi.StringWidth(lines[0])
	h.clicked(bx+w+2, by+1)
	if h.m.mode != modeTab || h.m.settingsPage != nil {
		t.Fatalf("a click outside left mode %v", h.m.mode)
	}
}

// ctrl+d and ctrl+u page by half the rows the page shows.
func TestSettingsHalfPage(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	half := h.m.settingsShown() / 2
	h.press("ctrl+d")
	if h.m.settingsPage.sel != half {
		t.Fatalf("ctrl+d went to %d, want %d", h.m.settingsPage.sel, half)
	}
	h.press("ctrl+u")
	if h.m.settingsPage.sel != 0 {
		t.Fatalf("ctrl+u went to %d", h.m.settingsPage.sel)
	}
}

// Another window saved: the open page steps from the file's new value.
func TestSettingsChangedElsewhereRereads(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Wait before the shortcut list")
	writeSettings(t, path, `{"keyPopup": {"delayMs": 500}}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if r := pageRow(t, h, "Wait before the shortcut list"); !strings.Contains(r, "‹ 500 milliseconds ›") {
		t.Errorf("row %q", r)
	}
	h.press("l")
	if v := fileValue(t, path, "keyPopup.delayMs"); v != "600" {
		t.Fatalf("l wrote %s, want 600", v)
	}
}

// A prefix that is already an action's direct key is refused, naming it.
func TestSettingsPrefixTaken(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "First key of a shortcut")
	h.press("enter", "ctrl+t")
	if v := fileValue(t, path, "prefix"); v != "" {
		t.Fatalf("ctrl+t wrote %s", v)
	}
	if !strings.Contains(h.plain(), "ctrl+t is New shell tab's key") {
		t.Errorf("strip in\n%s", h.plain())
	}
}

func TestSettingsKeyHintsRowTurnsHintsOff(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	if r := pageRow(t, h, "Shortcuts along the bottom"); !strings.Contains(r, "shown") {
		t.Fatalf("row %q", r)
	}
	goToRow(t, h, "Shortcuts along the bottom")
	h.press("l")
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

// A plugin's settings are rows after Edit program and Harness fresh after,
// before Keys, drawn as InOut's own rows of the same kind, each showing its
// default until set.
func TestSettingsPageShowsPluginRows(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"plugins": {"notes": {"recordModel": "sonnet"}}}`)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	var got []string
	for _, r := range h.m.settingsRows() {
		got = append(got, r.label)
	}
	want := []string{"Projects that are always there", "Claude's record", "Claude's record model", "Asks' hours", "Claude program", "Notes strip", "Extra plugin settings"}
	at := slices.Index(got, "Projects that are always there")
	if at < 0 || !slices.Equal(got[at:at+len(want)], want) {
		t.Fatalf("rows %q", got)
	}
	rows := map[string]string{
		"Claude's record":       "‹ on ›  off",
		"Claude's record model": "haiku  ‹ sonnet ›",
		"Claude program":        "claude",
		"Notes strip":           "shown  ‹ hidden ›", // a bool's choices are its off and on words
	}
	for label, value := range rows {
		goToRow(t, h, label)
		if r := pageRow(t, h, label); !strings.Contains(r, value) {
			t.Errorf("%s row %q, want %q", label, r, value)
		}
	}
	goToRow(t, h, "Asks' hours")
	if r := pageRow(t, h, "Asks' hours"); !strings.Contains(r, "‹ 4 ›") {
		t.Errorf("number row %q", r)
	}
	text := strings.Join(pageLines(t, h), "\n")
	if !strings.Contains(text, "How long an Ask stays before it closes.") {
		t.Errorf("about in\n%s", text)
	}
	goToRow(t, h, "Claude program")
	if text := strings.Join(pageLines(t, h), "\n"); strings.Contains(text, "Applies") {
		t.Errorf("a row without an about in\n%s", text)
	}
	goToRow(t, h, "Extra plugin settings")
	text = strings.Join(pageLines(t, h), "\n")
	if !strings.Contains(text, "A plugin is an add-on to InOut") {
		t.Errorf("plugins' settings about in\n%s", text)
	}
	if r := pageRow(t, h, "Extra plugin settings"); !strings.Contains(r, "nothing extra set") {
		t.Errorf("plugins' settings row %q", r)
	}
}

// A plugin's row saves under plugins.<id>.<key>, keeping the file's other
// keys and the plugin's other settings, and the window tells the server.
func TestSettingsPagePluginRowSaves(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false, "plugins": {"notes": {"record": false}, "other": {"x": 1}}}`)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	goToRow(t, h, "Asks' hours")
	h.press("l", "l")
	if v := fileValue(t, path, "plugins"); v != `{"notes":{"record":false,"askHours":6},"other":{"x":1}}` {
		t.Fatalf("plugins %s", v)
	}
	if fileValue(t, path, "topBar") != "false" {
		t.Error("another key changed")
	}
	h.srv.last(t, protocol.TypeSettingsChanged)
	if r := pageRow(t, h, "Asks' hours"); !strings.Contains(r, "‹ 6 ›") {
		t.Errorf("row %q", r)
	}
	// Typed, and refused out of its range as InOut's own numbers are.
	h.press("enter", "ctrl+u")
	typeText(h, "30")
	h.press("enter")
	if !strings.Contains(h.plain(), "\"Asks' hours\" must be 1 to 24") {
		t.Errorf("strip in\n%s", h.plain())
	}
	h.press("ctrl+u")
	typeText(h, "12")
	h.press("enter")
	if v := fileValue(t, path, "plugins"); !strings.Contains(v, `"askHours":12`) {
		t.Fatalf("typed plugins %s", v)
	}
	goToRow(t, h, "Claude's record")
	h.press("enter")
	if v := fileValue(t, path, "plugins"); !strings.Contains(v, `"record":true`) {
		t.Fatalf("enter on a bool wrote %s", v)
	}
	goToRow(t, h, "Claude's record model")
	h.press("l")
	if v := fileValue(t, path, "plugins"); !strings.Contains(v, `"recordModel":"sonnet"`) {
		t.Fatalf("l on a choice wrote %s", v)
	}
	goToRow(t, h, "Claude program")
	h.press("enter", "ctrl+u")
	typeText(h, "/tmp/fake-claude")
	h.press("enter")
	if v := fileValue(t, path, "plugins"); !strings.Contains(v, `"claude":"/tmp/fake-claude"`) {
		t.Fatalf("text wrote %s", v)
	}
}

// The settings page covers the tab: the show says so while it's open, and
// stops saying so when it closes.
func TestShowSaysCoveredUnderSettings(t *testing.T) {
	h := pickerWindow(t, "1b1")
	h.press("ctrl+b", ",")
	if s := h.srv.last(t, protocol.TypeShow); !s.Covered {
		t.Fatalf("under settings: %+v", s)
	}
	h.press("esc")
	if s := h.srv.last(t, protocol.TypeShow); s.Covered {
		t.Fatalf("settings closed: %+v", s)
	}
}

// Moving past either end of the settings stays on the end row: the sentence
// under the rows is read for the selection before it's clamped.
func TestSettingsMovesPastTheEnds(t *testing.T) {
	for _, keys := range [][]string{{"k"}, {"up"}, {"ctrl+u"}, {"G", "j"}, {"G", "down"}, {"G", "ctrl+d"}} {
		h := start(t, testSettings(t), 120, 40, threeTabs)
		h.press("ctrl+shift+,")
		h.press(keys...)
		h.plain()
		if sel, n := h.m.settingsPage.sel, len(h.m.settingsRows()); sel < 0 || sel >= n {
			t.Errorf("%v: row %d of %d", keys, sel, n)
		}
	}
}

// A click on the box being typed in leaves what's typed.
func TestSettingsClickOnTheBoxKeepsItsText(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.m.openSettings()
	rows := h.m.settingsRows()
	h.m.settingsPage.sel = slices.IndexFunc(rows, func(r settingRow) bool { return r.key == "shell" })
	h.m.settingsPage.clamp(len(rows), h.m.settingsShown())
	h.press("enter")
	typeText(h, "XYZ")
	want := h.m.settingsPage.input.Value()
	_, bx, by := h.m.settingsBox()
	h.clicked(bx+30, by+1+h.m.settingsPage.sel-h.m.settingsPage.top)
	if h.m.settingsPage == nil || h.m.settingsPage.input == nil || h.m.settingsPage.input.Value() != want {
		t.Fatal("the box and its text went")
	}
}

func TestSettingsKeyClosesSettings(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+shift+,")
	h.press("ctrl+shift+,")
	if h.m.mode != modeTab || h.m.settingsPage != nil {
		t.Fatalf("mode %v", h.m.mode)
	}
}
