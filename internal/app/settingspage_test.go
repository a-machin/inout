package app

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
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
	for i, r := range settingsRows {
		if r.label == label {
			for range i {
				h.press("j")
			}
			return
		}
	}
	t.Fatalf("no row %q", label)
}

// fileValue is key's value in the settings file, as JSON.
func fileValue(t *testing.T, path, key string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("%v in %s", err, data)
	}
	return strings.Join(strings.Fields(string(m[key])), "")
}

func TestSettingsPageRows(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"topBar": false}`)
	want := []string{
		"Vim keys", "Prefix", "Tab bar width", "Reopen tabs on start", "Top bar", "Key hints", "Tab icons",
		"Line numbers", "Key popup corner", "Key popup delay (ms)", "Motion", "Desktop notifications",
		"Shell", "Scrollback lines", "View program", "Edit program", "Harness fresh after", "Keys", "Context windows", "Plugins' settings",
	}
	var got []string
	for _, r := range settingsRows {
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
	shown := h.m.dropShown(len(settingsRows))
	if shown >= len(settingsRows) {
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
	if r := pageRow(t, h, "Keys"); !strings.Contains(r, "none") {
		t.Errorf("keys row %q", r)
	}
	h.press("g", "g")
	if r := pageRow(t, h, "Vim keys"); !strings.Contains(r, "‹ on ›  off") {
		t.Errorf("vim row %q", r)
	}
	if r := pageRow(t, h, "Tab bar width"); strings.Contains(r, "‹") || !strings.Contains(r, "28") {
		t.Errorf("an unselected number row %q", r)
	}
	goToRow(t, h, "Tab bar width")
	if r := pageRow(t, h, "Tab bar width"); !strings.Contains(r, "‹ 28 ›") {
		t.Errorf("selected tab bar width %q", r)
	}
	if !strings.Contains(text, "h/l change   enter edit   e settings.json   j/k move   esc close") {
		t.Errorf("footer in\n%s", text)
	}
	// The selected row's sentence, under a rule.
	text = strings.Join(pageLines(t, h), "\n")
	if !strings.Contains(text, "The full tab bar's width in columns, 16 to 60.") || !strings.Contains(text, "──────") {
		t.Errorf("description in\n%s", text)
	}
}

func TestSettingsPageAt100x30(t *testing.T) {
	h, _ := settingsHarness(t, `{"topBar": false}`)
	h.update(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.press("ctrl+b", ",", "j", "j")
	box, _, _ := h.m.settingsBox()
	tabW, _ := h.m.tabArea()
	lines := strings.Split(ansi.Strip(box), "\n")
	if w := ansi.StringWidth(lines[0]); w != min(80, tabW-4) {
		t.Errorf("box %d wide in a tab area %d wide", w, tabW)
	}
	if !strings.HasPrefix(lines[0], "╭ Settings ─") {
		t.Errorf("title %q", lines[0])
	}
	if want := "│ Vim keys                ‹ on ›  off"; !strings.HasPrefix(lines[1], want) {
		t.Errorf("first row %q, want it to start %q", lines[1], want)
	}
	if want := "│ Tab bar width           ‹ 28 ›"; !strings.HasPrefix(lines[3], want) {
		t.Errorf("selected row %q, want it to start %q", lines[3], want)
	}
	if want := "╰ h/l change   enter edit   e settings.json   esc close ─"; !strings.HasPrefix(lines[len(lines)-1], want) {
		t.Errorf("footer %q, want it to start %q", lines[len(lines)-1], want)
	}
	if testing.Verbose() {
		t.Log("\n" + h.plain())
	}
}

func TestSettingsChangeWritesFile(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false}`)
	goToRow(t, h, "Tab bar width")
	h.press("l")
	if got := fileValue(t, path, "tabBarWidth"); got != "30" {
		t.Fatalf("file has tabBarWidth %q", got)
	}
	if got := h.m.fullBarWidth(); got != 30 {
		t.Errorf("the bar is %d wide", got)
	}
	h.srv.last(t, protocol.TypeSettingsChanged)
	if r := pageRow(t, h, "Tab bar width"); !strings.Contains(r, "‹ 30 ›") {
		t.Errorf("row %q", r)
	}
	if fileValue(t, path, "topBar") != "false" {
		t.Error("another key changed")
	}

	h2, path2 := settingsPageHarness(t, `{"topBar": false, "tabBarWidth": 16}`)
	goToRow(t, h2, "Tab bar width")
	before, _ := os.ReadFile(path2)
	h2.press("h")
	if after, _ := os.ReadFile(path2); string(after) != string(before) {
		t.Errorf("h at 16 wrote %s", after)
	}
	if h2.m.fullBarWidth() != 16 {
		t.Errorf("width %d", h2.m.fullBarWidth())
	}
}

func TestSettingsChoiceStopsAtEnds(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false}`)
	goToRow(t, h, "Tab icons")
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
	h, path := settingsPageHarness(t, `{"topBar": false, "tabIcons": "off"}`)
	goToRow(t, h, "Tab icons")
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
	h, path := settingsPageHarness(t, `{"topBar": false}`)
	goToRow(t, h, "Tab bar width")
	h.press("enter")
	if p := h.m.settingsPage; p.input == nil || p.input.Value() != "28" {
		t.Fatalf("the box isn't open on 28: %+v", p.input)
	}
	before, _ := os.ReadFile(path)
	h.press("ctrl+u")
	typeText(h, "99")
	h.press("enter")
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("99 wrote %s", after)
	}
	if !strings.Contains(h.plain(), "Tab bar width must be 16 to 60") {
		t.Errorf("strip in\n%s", h.plain())
	}
	h.press("ctrl+u")
	typeText(h, "wide")
	h.press("enter")
	if !strings.Contains(h.plain(), "Tab bar width must be a number") {
		t.Errorf("strip in\n%s", h.plain())
	}
	h.press("ctrl+u")
	typeText(h, "40")
	h.press("enter")
	if v := fileValue(t, path, "tabBarWidth"); v != "40" {
		t.Fatalf("40 wrote %s", v)
	}
	if h.m.settingsPage.input != nil {
		t.Error("the box is still open")
	}
}

func TestSettingsPrefixCapture(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false}`)
	goToRow(t, h, "Prefix")
	h.press("enter")
	if r := pageRow(t, h, "Prefix"); !strings.Contains(r, "Press the new prefix") {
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
	h, path := settingsPageHarness(t, `{"topBar": false}`)
	goToRow(t, h, "Edit program")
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
	if !strings.Contains(h.plain(), "Edit program can't be empty") {
		t.Errorf("strip in\n%s", h.plain())
	}
	// Esc leaves the box (vim: to normal, then out).
	h.press("esc", "esc")
	if h.m.settingsPage.input != nil || h.m.mode != modeSettings {
		t.Errorf("esc esc left the box %v, mode %v", h.m.settingsPage.input, h.m.mode)
	}
	goToRow(t, h, "Shell")
	h.press("enter", "ctrl+u")
	typeText(h, "/bin/bash")
	h.press("enter")
	if v := fileValue(t, path, "shell"); v != `"/bin/bash"` {
		t.Fatalf("shell wrote %s", v)
	}
}

func TestSettingsShownRowDoesNothing(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false, "keys": {"tab-bar": "ctrl+s", "zoom": "ctrl+z"}}`)
	goToRow(t, h, "Keys")
	if r := pageRow(t, h, "Keys"); !strings.Contains(r, "2 set") {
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
	h, path := settingsHarness(t, `{"topBar": false, "tabBarWidth": 40`)
	h.press("ctrl+b", ",")
	if r := pageRow(t, h, "Tab bar width"); !strings.Contains(r, "28") {
		t.Errorf("not the default: %q", r)
	}
	text := strings.Join(pageLines(t, h), "\n")
	if !strings.Contains(text, "can't be read") {
		t.Errorf("description in\n%s", text)
	}
	before, _ := os.ReadFile(path)
	goToRow(t, h, "Tab bar width")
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
	h, path := settingsPageHarness(t, `{"topBar": false, "edit": ["hx"]}`)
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
	h, _ := settingsPageHarness(t, `{"topBar": false}`)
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
	h, _ := settingsHarness(t, `{"topBar": false}`)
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
	h, path := settingsPageHarness(t, `{"topBar": false, "vim": false}`)
	h.press("j")
	if h.m.settingsPage.sel != 0 {
		t.Fatalf("j moved to %d with vim off", h.m.settingsPage.sel)
	}
	h.press("down")
	if h.m.settingsPage.sel != 1 {
		t.Fatalf("down left row %d", h.m.settingsPage.sel)
	}
	h.press("down")
	h.press("l")
	if v := fileValue(t, path, "tabBarWidth"); v != "" {
		t.Errorf("l changed it with vim off: %s", v)
	}
	h.press("right")
	if v := fileValue(t, path, "tabBarWidth"); v != "30" {
		t.Errorf("right wrote %s", v)
	}
	if text := strings.Join(pageLines(t, h), "\n"); !strings.Contains(text, "←/→ change") || !strings.Contains(text, "↑/↓ move") {
		t.Errorf("footer in\n%s", text)
	}
}

func TestSettingsClickPicksChoice(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false}`)
	box, bx, by := h.m.settingsBox()
	lines := strings.Split(ansi.Strip(box), "\n")
	row := slices.IndexFunc(settingsRows, func(r settingRow) bool { return r.label == "Tab icons" })
	line := lines[1+row]
	col := ansi.StringWidth(line[:strings.Index(line, "symbols")])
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
	h, _ := settingsPageHarness(t, `{"topBar": false}`)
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
	h, path := settingsPageHarness(t, `{"topBar": false}`)
	goToRow(t, h, "Tab bar width")
	writeSettings(t, path, `{"topBar": false, "tabBarWidth": 40}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	if r := pageRow(t, h, "Tab bar width"); !strings.Contains(r, "‹ 40 ›") {
		t.Errorf("row %q", r)
	}
	h.press("l")
	if v := fileValue(t, path, "tabBarWidth"); v != "42" {
		t.Fatalf("l wrote %s, want 42", v)
	}
}

// A prefix that is already an action's direct key is refused, naming it.
func TestSettingsPrefixTaken(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false}`)
	goToRow(t, h, "Prefix")
	h.press("enter", "ctrl+t")
	if v := fileValue(t, path, "prefix"); v != "" {
		t.Fatalf("ctrl+t wrote %s", v)
	}
	if !strings.Contains(h.plain(), "ctrl+t is New tab's key") {
		t.Errorf("strip in\n%s", h.plain())
	}
}

func TestSettingsKeyHintsRowTurnsHintsOff(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false}`)
	if r := pageRow(t, h, "Key hints"); !strings.Contains(r, "shown") {
		t.Fatalf("row %q", r)
	}
	goToRow(t, h, "Key hints")
	h.press("l")
	if got := fileValue(t, path, "keyHints"); got != "false" {
		t.Fatalf("file has keyHints %q", got)
	}
	if h.m.set.KeyHints {
		t.Error("the window still shows key hints")
	}
	if r := pageRow(t, h, "Key hints"); !strings.Contains(r, "hidden") {
		t.Errorf("row %q", r)
	}
}
