package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
)

// withFacts has the settings offer these, not what's on this computer.
func withFacts(t *testing.T, f placeFacts) {
	was := readFacts
	readFacts = func() placeFacts { return f }
	t.Cleanup(func() { readFacts = was })
}

func seenModels(t *testing.T) {
	withFacts(t, placeFacts{models: []modelRow{{id: "model-a.5", now: 200_000}}, roles: []string{"builder", "standing"}})
}

func TestAModelsSizeIsPicked(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"contextWindows": {"model-b": 300000}}`)
	wide(h)
	goToRow(t, h, "model-a.5")
	wantSaid(t, "its row", pageRow(t, h, "model-a.5"), "200,000 tokens")
	wantSaid(t, "the room", pageText(t, h), "let InOut work it out (200,000 tokens now)", "1,000,000 tokens")
	h.press("enter", "down", "down", "enter")
	if got := fileValue(t, path, "contextWindows"); !strings.Contains(got, `"model-a.5":1000000`) || !strings.Contains(got, `"model-b":300000`) {
		t.Fatalf("saved %s", got)
	}
	wantSaid(t, "its row", pageRow(t, h, "model-a.5"), "* model-a.5", "1,000,000 tokens")
	h.press("ctrl+z")
	if got := fileValue(t, path, "contextWindows"); strings.Contains(got, "model-a.5") {
		t.Errorf("undone, it's %s", got)
	}
	h.press("esc")
	goToRow(t, h, "model-b")
	h.press("enter", "up", "up", "up", "enter")
	if got := fileValue(t, path, "contextWindows"); got != "" {
		t.Errorf("put back, it's %s", got)
	}
}

func TestAModelsSizeIsTyped(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{}`)
	wide(h)
	goToRow(t, h, "+ Another model")
	h.press("enter")
	typeText(h, "model-c")
	h.press("tab")
	typeText(h, "200")
	h.press("enter")
	wantSaid(t, "a slip", foot(t, h), "Did you mean 200k?")
	if got := fileValue(t, path, "contextWindows"); got != "" {
		t.Fatalf("saved %s", got)
	}
	typeText(h, "k")
	h.press("enter")
	if got := fileValue(t, path, "contextWindows.model-c"); got != "200000" {
		t.Fatalf("saved %q; %s", got, foot(t, h))
	}
	if r := h.m.rowNow(); r.item != "model-c" {
		t.Errorf("then on %q", r.label)
	}
}

func TestParseSize(t *testing.T) {
	for typed, want := range map[string]int{"200k": 200_000, "1M": 1_000_000, "1.5m": 1_500_000, "200,000": 200_000,
		"400 000 tokens": 400_000, "": 0, "0": 0, "-5k": 0, "lots": 0, "inf": 0, "nan": 0, "0x10k": 0, "1e9k": 0, "9999999m": 0, "200": 0, "1000.5": 0} {
		if got, err := parseSize(typed); got != want || (err == nil) != (want > 0) {
			t.Errorf("%q is %d, %v", typed, got, err)
		}
	}
}

func TestAStandingProjectIsAddedChangedAndRemoved(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"standingProjects": [{"name": "Ops", "home": false, "odd": 1}]}`)
	wide(h)
	goToRow(t, h, "+ Add a project")
	wantSaid(t, "before saving", foot(t, h)+pageText(t, h), "Each time InOut starts", "uses some")
	h.press("enter", "enter")
	wantSaid(t, "no name", foot(t, h), "It needs a name.")
	typeText(h, "ops")
	h.press("enter")
	wantSaid(t, "one that's there", foot(t, h), "Ops is in the list already.")
	h.press("ctrl+u")
	typeText(h, "Garden")
	h.press("tab")
	typeText(h, "/no/such/folder")
	h.press("enter")
	wantSaid(t, "no folder", foot(t, h), "There's no folder /no/such/folder.")
	h.press("ctrl+u", "tab", "tab")
	typeText(h, "Say hello")
	h.press("shift+enter")
	typeText(h, "twice")
	h.press("enter")
	if got := fileValue(t, path, "standingProjects"); !strings.Contains(got, `"Garden"`) || !strings.Contains(got, `Sayhello\ntwice`) {
		t.Fatalf("saved %s; %s", got, foot(t, h))
	}
	wantSaid(t, "saved", foot(t, h), "It takes effect when InOut next starts.")
	if r := h.m.rowNow(); r.label != "Garden" {
		t.Errorf("then on %q", r.label)
	}

	goToRow(t, h, "Ops")
	h.press("enter", "ctrl+u")
	typeText(h, "Office")
	h.press("enter")
	got := strings.Join(strings.Fields(fileValue(t, path, "standingProjects")), "")
	if !strings.Contains(got, `{"name":"Office","home":false,"odd":1}`) {
		t.Fatalf("changed, it's %s", got)
	}
	h.press("esc")
	goToRow(t, h, "Garden")
	h.press("enter", "tab", "tab", "tab", "tab", "tab", "tab", "enter")
	if got := fileValue(t, path, "standingProjects"); strings.Contains(got, "Garden") {
		t.Fatalf("removed, it's %s", got)
	}
	h.press("ctrl+z", "ctrl+z", "ctrl+z") // one or more is nothing to undo, as quick changes can be one
	if got := strings.Join(strings.Fields(fileValue(t, path, "standingProjects")), ""); got != `[{"name":"Ops","home":false,"odd":1}]` {
		t.Errorf("all undone, it's %s", got)
	}
}

// InOut doesn't keep a list with what could be a password in it, so a change
// to it can't be undone. That's said first, and removing one asks twice.
func TestAStandingProjectThatCantBeBroughtBack(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"standingProjects": [{"name": "Ops", "prompt": "the password: made-up-1"}, {"name": "Lab"}]}`)
	wide(h)
	goToRow(t, h, "Lab")
	wantSaid(t, "beforehand", strings.Join(strings.Fields(pageText(t, h)), " "), "undone")
	h.press("enter", "tab", "tab", "tab", "tab", "tab", "tab", "enter")
	wantSaid(t, "the first press", foot(t, h), "This can't be undone. Press Remove it again")
	if got := fileValue(t, path, "standingProjects"); !strings.Contains(got, "Lab") {
		t.Fatalf("one press took it out: %s", got)
	}
	h.press("enter")
	if got := fileValue(t, path, "standingProjects"); strings.Contains(got, "Lab") || !strings.Contains(got, "Ops") {
		t.Fatalf("removed, it's %s", got)
	}
	if said := foot(t, h) + h.m.settingsPage.said; !strings.Contains(said, "can't be undone") || strings.Contains(said, "brings it back") {
		t.Errorf("it says %q", said)
	}
}

func TestAMistakeIsOnItsOwnRow(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{
"contextWindows": {"model-a.5": "big", "model-b": 5000},
"standingProjects": [{"name": "Ops"}, {"cwd": "~"}]}`)
	wide(h)
	for _, r := range h.m.settingsPage.rows {
		bad := r.label == "model-a.5" || r.label == "One with no name"
		if r.key == "contextWindows" || r.key == "standingProjects" {
			if (r.wrong != "") != bad {
				t.Errorf("%s says %q", r.label, r.wrong)
			}
		}
	}
	goToRow(t, h, "One with no name")
	wantSaid(t, "the mistake", foot(t, h), "line 3")
	h.press("enter")
	typeText(h, "Home")
	h.press("enter")
	if got := fileValue(t, path, "standingProjects"); !strings.Contains(got, `"Home"`) {
		t.Fatalf("put right, it's %s; %s", got, foot(t, h))
	}
	if r := h.m.rowNow(); r.label != "Home" { // it was found by the name it had
		t.Errorf("then on %q", r.label)
	}
	goToRow(t, h, "model-a.5")
	h.press("enter", "up", "up", "up", "enter")
	if got := fileValue(t, path, "contextWindows"); strings.Contains(got, "model-a.5") || !strings.Contains(got, "5000") {
		t.Errorf("put right, it's %s; %s", got, foot(t, h))
	}
}

func havePlugins(h *harness) {
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{
		Installed: []protocol.PluginName{{ID: "tally", Name: "Tally"}, {ID: "quiet", Name: "Quiet"}},
		Settings: []protocol.PluginSetting{
			{Plugin: "tally", Key: "folder", Title: "Export folder", Type: "text", Shown: true},
			{Plugin: "tally", Key: "note", Title: "A note", Type: "text"}}}})
}

func TestAPluginsOtherSettings(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"plugins": {"tally": {"folder": "~/made-up", "deep.er": "made-up-2", "n": 4}, "gone": {"x": "made-up-3"}}}`)
	havePlugins(h)
	wide(h)
	wantSaid(t, "a shown text", pageRow(t, h, "Export folder"), "~/made-up")
	wantSaid(t, "one it doesn't declare", pageRow(t, h, "deep.er"), hiddenText)
	wantSaid(t, "one with nothing", pageRow(t, h, "Quiet"), "nothing to set")
	h.m.placeGroup("Plugins")
	text := pageText(t, h)
	if strings.Contains(text, "made-up-") {
		t.Errorf("a value is shown:\n%s", text)
	}
	wantSaid(t, "the group", strings.ToLower(text), "tally", "gone, not installed")

	goToRow(t, h, "n")
	h.press("enter")
	typeText(h, "lots")
	h.press("enter")
	wantSaid(t, "the wrong kind", foot(t, h), "It has to be a number.")
	h.press("ctrl+u")
	typeText(h, "7")
	h.press("enter")
	if got := fileValue(t, path, "plugins.tally.n"); got != "7" {
		t.Fatalf("saved %q; %s", got, foot(t, h))
	}
	wantSaid(t, "saved", foot(t, h), "Saved.")
	h.press("esc")
	goToRow(t, h, "deep.er")
	h.press("enter", "enter")
	wantSaid(t, "nothing typed", foot(t, h), "Type a new one")
	h.press("tab", "tab", "tab", "enter")
	if got := fileValue(t, path, "plugins.tally"); strings.Contains(got, "deep.er") || !strings.Contains(got, "folder") {
		t.Errorf("taken out, it's %s", got)
	}

	goToRow(t, h, "+ Set something not listed")
	h.press("enter")
	typeText(h, "quiet")
	for range 4 { // with vim keys the first stops the typing
		if h.m.settingsPage.inside {
			h.press("esc")
		}
	}
	h.press("enter")
	if text := pageText(t, h); !strings.Contains(text, "its id, such as tally") {
		t.Errorf("what wasn't saved is still there:\n%s", text)
	}
	typeText(h, "Tally")
	h.press("tab")
	typeText(h, "folder")
	h.press("tab")
	typeText(h, "true")
	h.press("enter")
	wantSaid(t, "a declared one", foot(t, h), `as "Export folder"`)
	h.press("ctrl+u")
	typeText(h, "extra")
	h.press("enter")
	if got := fileValue(t, path, "plugins.tally.extra"); got != "true" {
		t.Errorf("added %q; %s", got, foot(t, h))
	}
}

func TestAShownTextIsUndone(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"plugins": {"tally": {"folder": "~/one"}}}`)
	havePlugins(h)
	wide(h)
	goToRow(t, h, "Export folder")
	if strings.Contains(foot(t, h), "can't be undone") {
		t.Error("it can be undone")
	}
	h.press("enter", "ctrl+u")
	typeText(h, "~/two")
	h.press("enter")
	if got := fileValue(t, path, "plugins.tally.folder"); got != `"~/two"` {
		t.Fatalf("saved %s", got)
	}
	h.press("ctrl+z")
	if got := fileValue(t, path, "plugins.tally.folder"); got != `"~/one"` {
		t.Errorf("undone, it's %s", got)
	}
}

func TestNoPluginsInstalled(t *testing.T) {
	seenModels(t)
	h, _ := settingsPageHarness(t, `{}`)
	wide(h)
	goToRow(t, h, "Plugins")
	wantSaid(t, "with none", foot(t, h)+pageText(t, h), "none installed", "Ask Claude in any tab")
}

func TestABrokenFileCantBeChangedInAnEditor(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"contextWindows": {"model-b": 5000}}`)
	wide(h)
	h.press("ctrl+b", ",")
	if err := os.WriteFile(path, []byte(`{"contextWindows": {`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.press("ctrl+b", ",")
	goToRow(t, h, "model-b")
	h.press("enter", "up", "up", "up", "enter")
	wantSaid(t, "a change", foot(t, h), "until settings.json is put right")
	if data, _ := os.ReadFile(path); string(data) != `{"contextWindows": {` {
		t.Errorf("the file is %s", data)
	}
}

func TestTheEditorsByMouseAndInASmallWindow(t *testing.T) {
	seenModels(t)
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	if err := roles.InstallBuiltins(paths.Roles()); err != nil {
		t.Fatal(err)
	}
	for _, size := range [][2]int{{160, 45}, {80, 24}} {
		h, path := settingsPageHarness(t, `{"standingProjects": [{"name": "Ops"}]}`)
		h.update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		goToRow(t, h, "model-a.5")
		h.press("enter")
		clickOn(t, h, "1,000,000 tokens", 1)
		if got := fileValue(t, path, "contextWindows"); !strings.Contains(got, "1000000") {
			t.Errorf("%v: a click saved %q in\n%s", size, got, pageText(t, h))
		}
		h.press("esc")
		goToRow(t, h, "Ops")
		h.press("enter", "tab", "tab")
		clickOn(t, h, "builder", 1)
		h.press("tab", "tab", "tab")
		wantSaid(t, "the last button", pageText(t, h), "Remove it")
		clickOn(t, h, " Save ", 2)
		if got := fileValue(t, path, "standingProjects"); !strings.Contains(got, `"builder"`) {
			t.Errorf("%v: saved %s; %s", size, got, foot(t, h))
		}
	}
}

func TestFolderWrong(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]string{"": "", dir: "", "~": "", file: "is a file", "code": "whole folder", dir + "/no": "no folder"} {
		err := folderWrong(folder)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v", folder, err)
		}
	}
}

// editorItems is the rows that name's editor has, none without one.
func (m *Model) editorItems(name string) []placeItem {
	if e := m.editor("", name); e != nil {
		return e.Items()
	}
	return nil
}

// byHand is an edit of the file outside InOut that the window has read.
func byHand(t *testing.T, h *harness, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.m.reloadSettings(false); err != nil {
		t.Fatal(err)
	}
	h.m.settingsRead()
}

// Keys change the model whose row is selected, however it came to be.
func TestAModelThatHasGoneIsntChanged(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"contextWindows": {"model-b": 300000}}`)
	wide(h)
	h.m.placeGroup(groupChanged)
	h.press("enter", "down", "enter")
	if got := fileValue(t, path, "contextWindows"); strings.Contains(got, `""`) {
		t.Errorf("one with no name is saved: %s", got)
	}
	goToRow(t, h, "model-b")
	h.press("enter", "up", "up", "up", "enter") // which takes its row away
	h.press("enter", "down", "enter")
	if got := fileValue(t, path, "contextWindows"); strings.Contains(got, "model-b") {
		t.Errorf("the one that went is back: %s", got)
	}
}

// A project stays itself, with what's typed for it, when the list changes.
func TestAnEditOfOneProjectOutlivesTheListChanging(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"standingProjects": [{"name": "Ops"}, {"name": "Lab"}]}`)
	wide(h)
	goToRow(t, h, "Lab")
	h.press("enter", "tab", "tab", "tab")
	typeText(h, "Hello")
	byHand(t, h, path, `{"standingProjects": [{"name": "New"}, {"name": "Lab"}, {"name": "Ops"}]}`)
	byHand(t, h, path, `{"standingProjects": [{"name": "Lab"}]}`)
	if r := h.m.rowNow(); r.label != "Lab" || !h.m.settingsPage.inside {
		t.Fatalf("on %q, inside %v", r.label, h.m.settingsPage.inside)
	}
	h.press("enter")
	if got := fileValue(t, path, "standingProjects"); got != `[{"name":"Lab","prompt":"Hello"}]` {
		t.Errorf("saved %s; %s", got, foot(t, h))
	}
}

// What was put in the file by hand a moment before a save isn't written over.
func TestAHandEditJustBeforeASaveStays(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"contextWindows": {"model-b": 300000}, "plugins": {"tally": {"a": 1, "b": 2}}}`)
	havePlugins(h)
	wide(h)
	goToRow(t, h, "b")
	h.press("enter")
	const edited = `{"contextWindows": {"model-b": 500000}, "plugins": {"tally": {"a": 7, "b": 2}}}`
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	h.m.settingsPage.inside = true
	typeText(h, "3")
	h.press("enter")
	if got := fileValue(t, path, "plugins.tally"); got != `{"a":7,"b":3}` {
		t.Errorf("a plugin's: %s", got)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(edited, "500000", "600000", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if !h.m.editorSave(tableChange("contextWindows", []byte(`{"model-b": 1000}`))) {
		t.Fatal(h.m.settingsPage.said)
	}
	h.press("down") // the save is made after a key
	if got := fileValue(t, path, "contextWindows.model-b"); got != "600000" {
		t.Errorf("a model's: %s", got)
	}
}

func TestAPluginWithADotInItsName(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"plugins": {"made.up": {"x": 1, "y": 2}}}`)
	wide(h)
	goToRow(t, h, "x")
	h.press("enter")
	typeText(h, "5")
	h.press("enter")
	if got := fileValue(t, path, "plugins"); got != `{"made.up":{"x":5,"y":2}}` {
		t.Errorf("changed, it's %s; %s", got, foot(t, h))
	}
	h.press("tab", "tab", "tab", "enter")
	if got := fileValue(t, path, "plugins"); got != `{"made.up":{"y":2}}` {
		t.Errorf("taken out, it's %s; %s", got, foot(t, h))
	}
}

func TestAMistakeIsntOnAModelWithALongerName(t *testing.T) {
	seenModels(t)
	h, _ := settingsPageHarness(t, `{"contextWindows": {"model-4": 5000, "model-4.5": "x"}}`)
	for _, r := range h.m.settingsPage.rows {
		if r.key == "contextWindows" && (r.wrong != "") != (r.item == "model-4.5") {
			t.Errorf("%s says %q", r.label, r.wrong)
		}
	}
}

// A click lands on what was on screen, though going in draws it again, and
// there's something to click for each way in and out.
func TestTheFormByMouseFromOutside(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"standingProjects": [{"name": "Ops"}]}`)
	wide(h)
	goToRow(t, h, "Ops")
	clickOn(t, h, "Role ", 1)
	e := h.m.editorNow().(*standingEditor)
	if !h.m.settingsPage.inside || e.form.on != standRole {
		t.Errorf("a click on Role is on field %d", e.form.on)
	}
	typeText(h, "zz")
	clickOn(t, h, " Cancel ", 1)
	if h.m.settingsPage.inside || h.m.editorNow().(*standingEditor).form.changed() {
		t.Error("Cancel should leave without it")
	}
	goToRow(t, h, "Ops")
	h.press("ctrl+u")
	typeText(h, "always there")
	clickOn(t, h, "+ Add a project", 2)
	if r := h.m.rowNow(); r.item != addItem || !h.m.settingsPage.inside {
		t.Errorf("a click on the row that adds one is on %q, inside %v", r.label, h.m.settingsPage.inside)
	}
	if got := fileValue(t, path, "standingProjects"); got != `[{"name":"Ops"}]` {
		t.Errorf("nothing was saved, and it's %s", got)
	}
}

// A save that's refused, as the file has just been changed by hand, leaves
// what was typed to save again.
func TestARefusedSaveKeepsWhatWasTyped(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"standingProjects": [{"name": "Ops"}]}`)
	wide(h)
	goToRow(t, h, "+ Add a project")
	h.press("enter")
	typeText(h, "Garden")
	if err := os.WriteFile(path, []byte(`{"standingProjects": [{"name": "Ops"}, {"name": "By hand"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.press("enter")
	if got := fileValue(t, path, "standingProjects"); got != `[{"name":"Ops"},{"name":"Byhand"}]` {
		t.Fatalf("the file is %s", got)
	}
	wantSaid(t, "refused", foot(t, h), "Not saved")
	if form := h.m.editorNow().(*standingEditor).form; !h.m.settingsPage.inside || form.fields[standName].value() != "Garden" {
		t.Errorf("inside %v, with %q", h.m.settingsPage.inside, form.fields[standName].value())
	}
	h.press("enter")
	if got := fileValue(t, path, "standingProjects"); got != `[{"name":"Ops"},{"name":"Byhand"},{"name":"Garden"}]` {
		t.Errorf("saved again, it's %s; %s", got, foot(t, h))
	}
}

func TestABrokenFileIsntAMistakeOnEachRow(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"standingProjects": [{"name": "Ops"}]}`)
	byHand := []byte(`{"standingProjects": [`)
	if err := os.WriteFile(path, byHand, 0o600); err != nil {
		t.Fatal(err)
	}
	h.m.reloadSettings(false) // which says it can't be read
	h.m.settingsRead()
	for _, r := range h.m.settingsPage.rows {
		if r.item != "" && r.key != "keys" && r.wrong != "" {
			t.Errorf("%s says %q", r.label, r.wrong)
		}
	}
}

func TestAMistakeOnALongName(t *testing.T) {
	seenModels(t)
	h, _ := settingsPageHarness(t, `{"contextWindows": {"made-up-model-4-5-20250929-and-more": "x"}}`)
	if r := pageRow(t, h, "made-up-model-4-5-20250929-and-more"); !strings.Contains(r, "!") {
		t.Errorf("no mark on %q", r)
	}
	if r := pageRow(t, h, "+ Another model"); strings.Contains(r, "!") {
		t.Errorf("a mark on %q", r)
	}
}

func TestARenameUndoneStaysOnItsProject(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{"standingProjects": [{"name": "Lab"}, {"name": "Ops"}, {"name": "ops", "cwd": "~"}]}`)
	wide(h)
	goToRow(t, h, "Ops")
	h.press("enter", "ctrl+u")
	typeText(h, "Office")
	h.press("enter", "ctrl+z")
	if r := h.m.rowNow(); r.label != "Ops" {
		t.Errorf("undone, it's on %q", r.label)
	}
	h.press("tab", "tab", "tab") // two have one name, and the rest can still be changed
	typeText(h, "Hi")
	h.press("enter")
	if got := fileValue(t, path, "standingProjects"); !strings.Contains(got, `"prompt":"Hi"`) {
		t.Errorf("saved %s; %s", got, foot(t, h))
	}
}

// Someone who goes into a row and types a sentence changes nothing and opens
// nothing: it's in a box, or nowhere.
func TestASentenceTypedOnAnEditorsRowDoesNothing(t *testing.T) {
	seenModels(t)
	const file = `{"contextWindows": {"model-b": 300000}, "standingProjects": [{"name": "Ops"}], "plugins": {"tally": {"folder": "~/x", "n": 4}, "gone": {"x": "y"}, "odd": 3}}`
	for _, vim := range []bool{true, false} {
		h, path := settingsPageHarness(t, file)
		havePlugins(h)
		h.m.set.Vim = vim
		wide(h)
		rows := 0
		for _, r := range slices.Clone(h.m.settingsPage.rows) {
			if r.item == "" || r.key == "keys" {
				continue
			}
			rows++
			h.m.placeGroup(groupOf(r))
			h.m.placeSelect(r.id())
			h.srv.take()
			h.press("enter")
			typeText(h, "use a sentence here, please")
			if data, _ := os.ReadFile(path); string(data) != file {
				t.Fatalf("on %s, vim keys %v, the file is now %s", r.label, vim, data)
			}
			if now := h.m.rowNow(); !h.m.placeShowing() || now.id() != r.id() || !h.m.settingsPage.inside {
				t.Fatalf("on %s, vim keys %v, it's on %q", r.label, vim, now.label)
			}
			for _, sent := range h.srv.take() {
				t.Errorf("on %s it asked the server for %s", r.label, sent.Type)
			}
			h.m.editorNow().Goto(h.m, r.item) // without what was typed
			h.m.settingsPage.inside = false
		}
		if rows < 7 {
			t.Fatalf("only %d rows", rows)
		}
	}
}

// A number typed on a model is its new size.
func TestANumberTypedOnAModelIsItsSize(t *testing.T) {
	seenModels(t)
	h, path := settingsPageHarness(t, `{}`)
	wide(h)
	goToRow(t, h, "model-a.5")
	h.press("enter")
	typeText(h, "400k")
	h.press("enter")
	if got := fileValue(t, path, "contextWindows"); got != `{"model-a.5":400000}` {
		t.Errorf("it's %s; %s", got, foot(t, h))
	}
}

// In a small window the whole of a mistake is seen before its row is gone into.
func TestAMistakeIsWholeInASmallWindow(t *testing.T) {
	seenModels(t)
	h, _ := settingsPageHarness(t, `{"contextWindows": {"model-b": "lots"}}`)
	h.m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	goToRow(t, h, "model-b")
	l := h.m.placeLayout()
	lines := h.m.placeDetail(l).lines
	var seen strings.Builder
	for _, one := range lines[:min(len(lines), l.detail.H)] {
		seen.WriteString(ansi.Strip(one.text))
	}
	squash := strings.NewReplacer(" ", "", "\n", "")
	if wrong := h.m.rowNow().wrong; wrong == "" || !strings.Contains(squash.Replace(seen.String()), squash.Replace(wrong)) {
		t.Errorf("%q isn't whole in:\n%s", wrong, seen.String())
	}
}

// A plugin's table that it doesn't declare is never shown, nor the names in
// it. That a change to it can't be undone is said beforehand, and it stays when
// everything is put back.
func TestAPluginsTableItDoesntDeclare(t *testing.T) {
	seenModels(t)
	for _, table := range []string{`{}`, `{"made-up-1":{}}`} {
		h, path := settingsPageHarness(t, `{"motion": "off", "plugins": {"tally": {"accounts": `+table+`}}}`)
		havePlugins(h)
		wide(h)
		wantSaid(t, table, pageRow(t, h, "accounts"), hiddenText)
		goToRow(t, h, "accounts")
		h.press("enter")
		text := pageText(t, h)
		h.m.Update(tea.WindowSizeMsg{Width: 80, Height: 24}) // where the form has the whole width
		small := pageText(t, h)
		wantSaid(t, table, strings.Join(strings.Fields(small), " "), "InOut doesn't keep the old one")
		text += small
		h.press("esc", "esc")
		h.m.placeGroup(groupChanged)
		if text += pageText(t, h); strings.Contains(text, "made-up-1") {
			t.Errorf("a name in it is shown:\n%s", text)
		}
		h.m.placeReset()
		h.m.startWork()
		if got := fileValue(t, path, "motion"); got != "" {
			t.Errorf("motion is still %s", got)
		}
		if got := fileValue(t, path, "plugins.tally.accounts"); got != table {
			t.Errorf("%s became %q", table, got)
		}
	}
}

// Save on a project is kept though the window goes while its folder is being
// looked for, whether that has been done by then or not. One that can't be
// saved says so.
func TestAProjectSavedAsTheWindowGoes(t *testing.T) {
	for _, looked := range []bool{false, true} {
		for _, c := range []struct{ folder, want string }{
			{"", `[{"name":"Ops"},{"name":"Garden"}]`},
			{"/made/up/folder", `[{"name":"Ops"}]`},
		} {
			seenModels(t)
			w := realHarness(t, `{"standingProjects": [{"name": "Ops"}]}`)
			w.does(keys.Settings)
			w.settle()
			goToRow(t, w.harness, "+ Add a project")
			w.keys("enter")
			typeText(w.harness, "Garden")
			w.keys("tab")
			typeText(w.harness, c.folder)
			w.settle()
			w.keys("enter")
			if looked {
				w.held() // and the window never hears of it
			}
			var said strings.Builder
			w.m.finishWork(&said)
			if got := fileValue(t, w.path, "standingProjects"); got != c.want {
				t.Errorf("looked %v, in %q: the file has %s", looked, c.folder, got)
			}
			if refused := c.folder != ""; strings.Contains(said.String(), "There's no folder /made/up/folder") != refused {
				t.Errorf("looked %v, in %q: it said %q", looked, c.folder, said.String())
			}
		}
	}
}

// Save, then Cancel or more typing before the folder has been looked for: the
// window going then doesn't save what was left.
func TestAProjectLeftIsntSavedAsTheWindowGoes(t *testing.T) {
	for name, leave := range map[string]func(w *realWindow){
		"Cancel":      func(w *realWindow) { w.keys("tab", "tab", "tab", "tab", "tab", "enter") },
		"typing more": func(w *realWindow) { w.keys("x") },
	} {
		seenModels(t)
		w := realHarness(t, `{"standingProjects": [{"name": "Ops"}]}`)
		w.does(keys.Settings)
		w.settle()
		goToRow(t, w.harness, "+ Add a project")
		w.keys("enter")
		typeText(w.harness, "Garden")
		w.settle()
		w.keys("enter")
		leave(w)
		w.m.finishWork(&strings.Builder{})
		if got := fileValue(t, w.path, "standingProjects"); got != `[{"name":"Ops"}]` {
			t.Errorf("%s: the file has %s", name, got)
		}
	}
}

// A form whose change is refused comes back at once when nothing has been
// pressed since. Otherwise it waits until nothing is being typed, looked for or
// gone into.
func TestARefusalDoesntTakeTheKeys(t *testing.T) {
	setUp := func() (*harness, *int) {
		seenModels(t)
		h, _ := settingsPageHarness(t, `{"standingProjects": [{"name": "Ops"}]}`)
		wide(h)
		return h, new(int)
	}
	refuse := func(h *harness, came *int) {
		h.m.settingsPage.formsBack = append(h.m.settingsPage.formsBack, refusedForm{presses: h.m.settingsPage.presses - 1, back: func(*Model) { *came++ }})
	}
	h, came := setUp()
	typeText(h, "the")
	refuse(h, came)
	refuse(h, came)
	typeText(h, "me")
	h.press("ctrl+u")
	typeText(h, "font")
	if v := h.m.settingsPage.find.Value(); v != "font" || *came != 0 {
		t.Errorf("finding %q, with %d back", v, *came)
	}
	h.press("enter")
	if *came != 0 {
		t.Error("it came as another setting was gone into")
	}
	h.press("esc", "esc", "esc")
	if h.m.settingsPage == nil || *came == 0 {
		t.Errorf("%d back once nothing was being done", *came)
	}

	// In another form, with what was typed there taken out again.
	h, came = setUp()
	goToRow(t, h, "+ Add a project")
	h.press("enter")
	refuse(h, came)
	typeText(h, "x")
	h.press("backspace")
	if *came != 0 {
		t.Error("it came in the middle of another form")
	}
}

// Saved, typed more and saved again while the folder is being looked for: the
// second is what's kept.
func TestAProjectSavedTwiceAsTheWindowGoes(t *testing.T) {
	seenModels(t)
	w := realHarness(t, `{"standingProjects": [{"name": "Ops"}]}`)
	w.does(keys.Settings)
	w.settle()
	goToRow(t, w.harness, "+ Add a project")
	w.keys("enter")
	typeText(w.harness, "Garden")
	w.settle()
	w.keys("enter", "s", "enter")
	w.m.finishWork(&strings.Builder{})
	if got := fileValue(t, w.path, "standingProjects"); got != `[{"name":"Ops"},{"name":"Gardens"}]` {
		t.Errorf("the file has %s", got)
	}
}

// With vim keys, j and k go down a form and back up it: a field gone to that
// way is moved in, not typed in, until i.
func TestVimKeysGoDownAFormAndBack(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"vim": true, "standingProjects": [{"name": "Ops"}]}`)
	wide(h)
	h.press("i")
	goToRow(t, h, "+ Add a project")
	h.press("enter")
	form := h.m.editorNow().(*standingEditor).form
	typeText(h, "Shed")
	h.press("esc", "j", "j", "k", "k")
	if v := form.values(); form.on != standName || v[standName] != "Shed" || v[standFolder] != "" || v[standRole] != "" {
		t.Errorf("on field %d, with %q", form.on, v)
	}
	h.press("j", "i", "k")
	if v := form.values(); v[standFolder] != "k" {
		t.Errorf("after i, k typed %q", v[standFolder])
	}
	h.press("tab")
	typeText(h, "x")
	if v := form.values(); v[standRole] != "x" {
		t.Errorf("after tab, x typed %q", v[standRole])
	}
}

// First message has no vim keys of its own, so j and k go over it until i. Half
// a command left in a field is let go of by tab, and a move that goes nowhere
// changes nothing.
func TestVimKeysOverFirstMessage(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"vim": true, "standingProjects": [{"name": "Ops"}]}`)
	wide(h)
	h.press("i")
	goToRow(t, h, "+ Add a project")
	h.press("enter")
	form := h.m.editorNow().(*standingEditor).form
	typeText(h, "Shed")
	h.press("esc", "k")
	if !form.field().in.Normal() {
		t.Error("k at the top went to typing")
	}
	h.press("j", "j", "j", "j", "k")
	if v := form.values(); form.on != 3 || v[3] != "" {
		t.Errorf("on %d, with %q", form.on, v)
	}
	h.press("x", "i", "j")
	if v := form.values(); v[3] != "j" {
		t.Errorf("after i it has %q", v[3])
	}
	h.press("shift+tab", "esc", "d", "tab", "shift+tab", "x")
	if v := form.values(); v[standRole] != "x" {
		t.Errorf("the role is %q", v[standRole])
	}
}

// With vim keys, and esc pressed in the list, letters only move there. None of
// them goes into an editor or changes what it has: the right arrow and enter
// go in.
func TestNoLetterGoesIntoAnEditorFromTheList(t *testing.T) {
	for _, label := range []string{"First key of a shortcut", "Hide or show the columns", "made-up-large", "+ Another model", "Ops", "+ Add a project", "extra", "+ Set something not listed"} {
		on := func() (*harness, string) {
			seenModels(t)
			h, path := settingsPageHarness(t, `{"vim": true, "keys": {"zoom": ["ctrl+b f"]}, "contextWindows": {"made-up-large": 400000}, "standingProjects": [{"name": "Ops"}], "plugins": {"notes": {"extra": 5}}}`)
			wide(h)
			goToRow(t, h, label)
			h.press("esc")
			return h, path
		}
		for _, typed := range []string{"close", "use a sentence here", "l", "3l", "h", "5h"} {
			h, path := on()
			before, _ := os.ReadFile(path)
			for _, r := range typed {
				if h.press(string(r)); h.m.settingsPage.inside {
					t.Fatalf("on %s, %q of %q went into it", label, r, typed)
				}
			}
			if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
				t.Errorf("on %s, %q made the file %s (%v)", label, typed, after, err)
			}
		}
		for _, k := range []string{"right", "enter", "3 right"} {
			h, _ := on()
			if h.press(strings.Fields(k)...); !h.m.settingsPage.inside {
				t.Errorf("on %s, %s doesn't go into it", label, k)
			}
		}
	}
}

// A size or a value that's refused, for a row that has gone from the file by
// then, comes back as one to add, with its name.
func TestARefusedSaveOfWhatHasGone(t *testing.T) {
	for _, c := range []struct{ setting, row, typed, left, want string }{
		{"contextWindows", "made-up-large", "400k", `{"contextWindows": {"made-up-small": 100000}}`, `{"made-up-small":100000,"made-up-large":400000}`},
		{"plugins", "ex.tra", "7", `{"plugins": {"notes": {"askHours": 6}}}`, `{"notes":{"askHours":6,"ex.tra":7}}`},
	} {
		seenModels(t)
		h, path := settingsPageHarness(t, `{"contextWindows": {"made-up-large": 300000, "made-up-small": 100000}, "plugins": {"notes": {"askHours": 6, "ex.tra": 5}}}`)
		wide(h)
		goToRow(t, h, c.row)
		h.press("enter")
		if e, ok := h.m.editorNow().(*modelsEditor); ok {
			e.pick(h.m, len(e.sizes()))
		}
		typeText(h, c.typed)
		if err := os.WriteFile(path, []byte(c.left), 0o600); err != nil {
			t.Fatal(err)
		}
		h.press("enter")
		wantSaid(t, c.row, foot(t, h), "Not saved")
		h.press("enter")
		if got := fileValue(t, path, c.setting); got != c.want {
			t.Errorf("%s: saved again, it's %s; %s", c.row, got, foot(t, h))
		}
	}
}

// Esc on First message, or its form made again, leaves j and k moving.
func TestFirstMessageStaysMovedOver(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"vim": true, "standingProjects": [{"name": "Ops"}]}`)
	wide(h)
	h.press("i")
	goToRow(t, h, "Ops")
	h.press("enter")
	e := h.m.editorNow().(*standingEditor)
	h.press("esc", "j", "j", "j")
	was := e.form
	e.Goto(h.m, e.name)
	e.form.again(was)
	if h.press("k"); e.form.values()[3] != "" || e.form.on != standRole {
		t.Errorf("made again, k went to %d, with %q", e.form.on, e.form.values())
	}
	h.press("i")
	typeText(h, "x")
	h.press("esc", "j", "esc", "k")
	if v := e.form.values(); v[3] != "" {
		t.Errorf("after esc, k typed %q", v[3])
	}
}

// A newer save of the same thing takes the place of a refused form that waits.
func TestANewerSaveDropsTheRefusedForm(t *testing.T) {
	seenModels(t)
	h, _ := settingsPageHarness(t, `{"standingProjects": [{"name": "Ops"}]}`)
	wide(h)
	p := h.m.settingsPage
	p.presses = 5
	for _, item := range []string{"=ops", "=other", addItem} {
		p.formsBack = append(p.formsBack, refusedForm{name: "standingProjects", item: item})
	}
	h.m.formBack("standingProjects", "=ops", nil, nil)
	h.m.formBack("standingProjects", addItem, nil, nil)
	if len(p.formsBack) != 2 || p.formsBack[0].item != "=other" {
		t.Errorf("waiting: %+v", len(p.formsBack))
	}
}

// A form gone into while the file is broken can be saved once it's put right,
// however the file writes the project.
func TestAProjectTypedWhileTheFileIsBrokenIsSavedAfter(t *testing.T) {
	const good = "{\"vim\": false, \"standingProjects\": [\n  {\n    \"name\": \"Ops\",\n    \"prompt\": \"a & b\"\n  }\n]}"
	h, path := settingsPageHarness(t, good)
	wide(h)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = h.m.reloadSettings(false)
		h.update(themeSettledMsg{-1})
	}
	write(good + ",")
	if h.m.settingsPage.broken == nil {
		t.Fatal("the file isn't broken")
	}
	goToRow(t, h, "Ops")
	h.press("enter")
	typeText(h, "2")
	h.press("enter")
	wantSaid(t, "while it's broken", foot(t, h), "put right")
	write(good)
	h.press("enter")
	if got, want := fileValue(t, path, "standingProjects"), `"Ops2"`; !strings.Contains(got, want) {
		t.Errorf("saved after, it's %s; %s", got, foot(t, h))
	}
}
