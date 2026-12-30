package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// soundsPlayed is the sounds the tests would have played.
var soundsPlayed []string

func init() { playSound = func(name string) { soundsPlayed = append(soundsPlayed, name) } }

func TestChoosingASoundPlaysIt(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Notification sound")
	soundsPlayed = nil
	h.press("right", "left")
	if len(soundsPlayed) != 1 || soundsPlayed[0] != "Basso" {
		t.Errorf("it played %q", soundsPlayed)
	}
}

// Every setting there is can be found by its label and by its name in the file,
// and is in a group.
func TestEverySettingIsInThePlace(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	p := h.m.settingsPage
	for _, set := range settings.List() {
		for _, typed := range []string{set.Label, set.Name} {
			if set.Name == "keys" { // it has a row for each shortcut
				typed = set.Label
			}
			if len(h.m.editorItems(set.Name)) == 0 { // one with an editor has rows of its own
				goToRow(t, h, set.Label)
			}
			p.find = NewInput("", false)
			typeText(h, typed)
			if r := h.m.rowNow(); r.key != set.Name && !(set.Name == "plugins" && r.plugin != "") {
				t.Errorf("typing %q is on %q", typed, r.label)
			}
		}
		h.press("tab") // to its group
		if r := h.m.rowNow(); r.key != set.Name || p.group != groupOf(r) || p.finding() {
			t.Errorf("tab from %s went to %q in %s", set.Name, r.label, p.group)
		}
	}
	for _, r := range p.rows {
		if v := strings.TrimSpace(h.m.placeValue(r)); v == "" || v == "none" {
			t.Errorf("%s reads %q", r.label, v)
		}
	}
}

func TestTypingFindsAndEscGoesBack(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	typeText(h, "animatoin")
	if r := h.m.rowNow(); r.label != "Animation" {
		t.Errorf("a slip finds %q", r.label)
	}
	h.press("ctrl+u")
	typeText(h, "zzqqzz")
	if text := pageText(t, h); !strings.Contains(text, "No setting is like that.") {
		t.Errorf("nothing found:\n%s", text)
	}
	h.press("enter", "right", "down", "u") // nothing to act on
	if h.m.settingsPage.moving {
		t.Fatal("moving before esc")
	}
	h.press("esc") // vim: which stops the typing
	h.press("esc")
	if !h.m.placeShowing() || h.m.settingsPage.finding() {
		t.Fatal("esc should clear what's typed")
	}
	h.press("esc")
	if h.m.placeShowing() {
		t.Error("then close it")
	}
}

// What isn't at its default has a mark, is counted by its group and is listed
// in Changed, and u takes it out of the file.
func TestWhatIsChangedAndPuttingItBack(t *testing.T) {
	h, path := settingsPageHarness(t, `{"motion": "off", "notify": false}`)
	if r := pageRow(t, h, "Animation"); !strings.Contains(r, "* Animation") {
		t.Errorf("no mark on %q", r)
	}
	if r := pageRow(t, h, "Buttons along the top"); strings.Contains(r, "*") {
		t.Errorf("a mark on %q", r)
	}
	wantSaid(t, "the groups", pageText(t, h), "Changed", "*2", "*1")
	h.press("shift+tab")
	if p := h.m.settingsPage; p.group != groupChanged {
		t.Fatalf("in %s", p.group)
	}
	h.m.placeSelect("/notify/")
	h.press("enter")
	r := h.m.rowNow()
	wantSaid(t, "beside it", foot(t, h), "changed", "Default", "Use default")
	h.press("u")
	if v := fileValue(t, path, r.key); v != "" {
		t.Errorf("the file still has %s", v)
	}
	goToRow(t, h, "Animation")
	clickOn(t, h, "Use default", 2)
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "motion") {
		t.Errorf("a click left %s", data)
	}
	h.m.placeGroup(groupChanged)
	wantSaid(t, "with nothing changed", pageText(t, h), "MAIN SETTINGS AS INOUT COMES", "WHAT CHANGED, LATEST FIRST")
}

// Going into a setting makes letters keys, and esc comes back out.
func TestGoingIntoASetting(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Icons in notifications and history")
	h.press("enter", "j", "enter")
	if v := fileValue(t, path, "tabIcons"); v != `"symbols"` {
		t.Fatalf("j enter wrote %s", v)
	}
	h.press("esc", "i")
	typeText(h, "u")
	if v := fileValue(t, path, "tabIcons"); v != `"symbols"` {
		t.Error("u in the list put it back")
	}
	if !h.m.placeShowing() || h.m.settingsPage.inside {
		t.Error("esc should come back to the list")
	}
}

func TestTypingANumber(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Wait before the shortcut list")
	h.press("enter")
	if p := h.m.settingsPage; p.input == nil || p.input.Value() != "300" {
		t.Fatalf("the box isn't open on 300: %+v", p.input)
	}
	for typed, want := range map[string]string{"2001": `"Wait before the shortcut list" must be 0 to 2000`, "wide": `"Wait before the shortcut list" must be a number`, "": "can't be empty"} {
		h.press("ctrl+u")
		typeText(h, typed)
		h.press("enter")
		if typed != "" {
			wantSaid(t, typed, foot(t, h), want)
		}
		if v := fileValue(t, path, "keyPopup.delayMs"); v != "" {
			t.Errorf("%q wrote %s", typed, v)
		}
	}
	h.press("ctrl+u")
	typeText(h, "40")
	h.press("enter")
	if v := fileValue(t, path, "keyPopup.delayMs"); v != "40" || h.m.settingsPage.input != nil {
		t.Fatalf("40 wrote %s, box open %v", v, h.m.settingsPage.input != nil)
	}
}

func TestTypingText(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Program for editing files")
	h.press("enter", "ctrl+u")
	typeText(h, "code -w")
	h.press("enter")
	if v := fileValue(t, path, "edit"); v != `["code","-w"]` {
		t.Fatalf("wrote %s", v)
	}
	h.press("enter", "ctrl+u", "enter")
	if v := fileValue(t, path, "edit"); v != "" {
		t.Fatalf("emptied, it should go back, not to %s", v)
	}
	h.press("enter", "ctrl+u", "enter")
	if v := fileValue(t, path, "edit"); v != "" {
		t.Fatalf("empty wrote %s", v)
	}
	wantSaid(t, "empty", foot(t, h), `"Program for editing files" can't be empty`)
	h.press("esc", "esc", "esc") // vim: to normal, then asked, then out
	if h.m.settingsPage.input != nil || !h.m.placeShowing() {
		t.Error("esc should only leave the box")
	}
}

// Choosing the prefix takes the window's own keys too.
func TestAFileThatWontReadIsLeftAlone(t *testing.T) {
	h, path := settingsHarness(t, "{\n\"scrollback\": 2000")
	h.press("ctrl+b", ",")
	if r := h.m.rowNow(); r.key != brokenKey {
		t.Errorf("it opened on %s", r.key)
	}
	goToRow(t, h, "Wait before the shortcut list")
	wantSaid(t, "beside it", foot(t, h), "can't be read", "it stops before its end", "Choose \"Open settings.json\"")
	if v := h.m.placeListValue(h.m.rowNow()); strings.Contains(v, "‹") || strings.Contains(foot(t, h), "Type it") {
		t.Errorf("%q still looks as if it can change", v)
	}
	h.press("right")
	goToRow(t, h, "Vim keys")
	h.press("enter", "right", "enter", "u")
	if after, _ := os.ReadFile(path); string(after) != "{\n\"scrollback\": 2000" {
		t.Fatalf("the broken file changed to %s", after)
	}
	h.press("e")
	h.srv.none(t, protocol.TypeNew)
	h.m.placeSelect(settingRow{key: brokenKey}.id())
	h.press("esc", "esc", "enter")
	if got := h.srv.last(t, protocol.TypeNew); got.Argv[len(got.Argv)-1] != path {
		t.Errorf("it opened %+v", got)
	}
	if h.m.placeShowing() {
		t.Error("it's still open over the file")
	}
}

// A change that would put a mistake in the file isn't made.
func TestAChangeThatIsAMistakeIsRefused(t *testing.T) {
	h, path := settingsPageHarness(t, `{"motion": "off"}`)
	before, _ := os.ReadFile(path)
	for _, c := range []placeChange{{Name: "motion", To: "fsat"}, {Name: "keys", To: map[string]string{"zoom": "ctrl+n", "palette": "ctrl+n"}}} {
		if err := h.m.changeInPlace(c); err == nil {
			t.Errorf("%+v was taken", c)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("the file is now %s", after)
	}
	if got := string(h.m.asWritten("motion")); got != `"off"` {
		t.Errorf("as written: %s", got)
	}
}

// Its keys close it, and go between the main settings and the project's.
func TestThePlacesOwnKeys(t *testing.T) {
	tabs, projects := planned()
	h := colWindow(t, tabs, projects, "p")
	projectSays(t, h, "p")
	in := func(when string, open bool, project bool) {
		t.Helper()
		if h.m.placeShowing() != open || open && (h.m.settingsPage.group == groupProject) != project {
			t.Fatalf("%s: open %v, in %s", when, h.m.placeShowing(), h.m.settingsPage.group)
		}
	}
	h.press("ctrl+b", ",")
	in("prefix ,", true, false)
	h.press("ctrl+b", ".")
	in("then prefix .", true, true)
	h.press("ctrl+b", ",")
	in("then prefix , again", true, false)
	h.press("ctrl+b", ",")
	in("and again", false, false)
	h.press("ctrl+shift+,")
	in("the direct key", true, false)
	h.press("ctrl+shift+,")
	in("and again", false, false)
}

// Settings came after the tabs that were there, so it took none's number.
func TestSettingsIsTheLastPermanentTab(t *testing.T) {
	h := start(t, testSettings(t), 160, 45, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{Spaces: []protocol.PluginSpace{{Plugin: "decisions", ID: "decisions", Title: "Decisions", Kind: "tab", Scope: "global"}}}})
	h.press("ctrl+b", ",")
	var names []string
	for _, tab := range h.m.openScope().tabs(h.m) {
		names = append(names, tab.Name)
	}
	if n := len(names); names[n-1] != settingsTab || n < 4 {
		t.Errorf("the tabs are %q", names)
	}
}

// Leaving with something typed is said first, and the second time leaves.
func TestWhatIsTypedIsntLostUnsaid(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Program for a shell tab")
	h.press("enter")
	typeText(h, "XYZ")
	clickOn(t, h, "XYZ", 1)
	if in := h.m.settingsPage.input; in == nil || !strings.HasSuffix(in.Value(), "XYZ") {
		t.Fatal("a click on the box lost its text")
	}
	clickOn(t, h, "Look", 1)
	if h.m.settingsPage.input == nil {
		t.Fatal("a click on a group lost it")
	}
	wantSaid(t, "it", foot(t, h), "isn't saved")
	clickOn(t, h, "Look", 1)
	if p := h.m.settingsPage; p.input != nil || p.group != "Look" {
		t.Error("the second click should go")
	}
	// Closed and opened again, it's where it was.
	goToRow(t, h, "Program for a shell tab")
	h.press("enter")
	typeText(h, "XYZ")
	h.press("ctrl+b", ",")
	h.press("ctrl+b", ",")
	if in := h.m.settingsPage.input; in == nil || !strings.HasSuffix(in.Value(), "XYZ") {
		t.Error("closing it lost what was typed")
	}
}

// By mouse alone: a group, a setting, one of its choices, the dials.
func TestThePlaceByMouse(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	clickOn(t, h, "Notifications", 2)
	if g := h.m.settingsPage.group; g != "Notifications" {
		t.Fatalf("in %s", g)
	}
	clickOn(t, h, "Look", 1)
	h.m.placeSelect("/tabIcons/")
	clickOn(t, h, "○ shapes", 0)
	if v := fileValue(t, path, "tabIcons"); v != `"symbols"` {
		t.Fatalf("the click wrote %s", v)
	}
	h.press("esc")
	h.m.placeGroup("Look")
	typeText(h, "scrollback")
	clickOn(t, h, "clear", 1)
	if h.m.settingsPage.finding() {
		t.Error("× clear didn't")
	}

	h = projectPage(t)
	goToRow(t, h, "Colour")
	clickOn(t, h, "■ blue", 0)
	wantSet(t, h, "colour", theme.RepoColours[0], false)
}

// A click on a value in the list changes it when there are two, and otherwise
// shows them all. One on a name only selects.
func TestClickingAValueInTheList(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Desktop notifications")
	in, l := h.m.openScope().Inner(h.m), h.m.placeLayout()
	click := func(x int) {
		t.Helper()
		p := h.m.settingsPage
		h.clicked(in.X+l.list.X+x, in.Y+l.list.Y+p.at(p.sel)-p.top)
	}
	click(5)
	if v := fileValue(t, path, "notify"); v != "" || h.m.settingsPage.inside {
		t.Errorf("a click on the name wrote %q", v)
	}
	click(l.list.W - 3)
	if v := fileValue(t, path, "notify"); v != "false" {
		t.Errorf("a click on its value wrote %q", v)
	}
	goToRow(t, h, "Icons in notifications and history")
	value := h.m.placeListValue(h.m.rowNow())
	click(l.list.W - 1 - ansi.StringWidth(value)/2) // not on its arrows, which change it
	if v := fileValue(t, path, "tabIcons"); v != "" || !h.m.settingsPage.inside {
		t.Errorf("one of three wrote %q, inside %v", v, h.m.settingsPage.inside)
	}
}

// The list moves the same with vim keys on and off, and the letters type.
func TestMovingInTheListWithAndWithoutVim(t *testing.T) {
	for _, vim := range []string{"true", "false"} {
		h, _ := settingsPageHarness(t, `{"vim": `+vim+`}`)
		p := h.m.settingsPage
		first := p.sel
		h.press("ctrl+j")
		second := p.sel
		h.press("down", "ctrl+k")
		if second == first || p.sel != second {
			t.Errorf("vim %s: from %s to %s, then %s", vim, first, second, p.sel)
		}
		h.press("j")
		if p.find.Value() != "j" {
			t.Errorf("vim %s: j didn't type", vim)
		}
		h.press("esc")
		if vim == "false" {
			if p.find.Value() != "" || !h.m.placeShowing() {
				t.Error("vim off: one esc should clear it")
			}
			continue
		}
		h.press("esc")
		last := len(p.list) - 1
		h.press("G")
		if at := p.at(p.sel); at != last || p.find.Value() != "" {
			t.Errorf("G went to %d of %d", at, last)
		}
		h.press("g", "g", "j")
		if p.sel != second {
			t.Errorf("gg j went to %s", p.sel)
		}
		h.press("i", "j")
		if p.find.Value() != "j" {
			t.Error("i should type again")
		}
	}
}

// The global float's own key goes back to what it was on before the settings.
func TestTheFloatDoesntReopenOnSettings(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	h.press("ctrl+b", ",")
	h.m.OpenScope(GlobalFloat, notesTab)
	h.m.openSettings()
	h.m.CloseFloat()
	h.m.OpenScope(GlobalFloat, "")
	if f := h.m.openScope(); f == nil || f.on != notesTab {
		t.Errorf("it opened on %+v", f)
	}
}

// The wheel and the paging keys go to the end and stop there.
func TestThePlaceScrolls(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	typeText(h, "e") // most of them
	p := h.m.settingsPage
	in := h.m.openScope().Inner(h.m)
	l := h.m.placeLayout()
	for range 80 {
		h.update(tea.MouseWheelMsg{X: in.X + l.list.X + 2, Y: in.Y + l.list.Y + 2, Button: tea.MouseWheelDown})
	}
	if want := len(p.list) - l.list.H; p.top != want {
		t.Errorf("the wheel stopped at %d, want %d", p.top, want)
	}
	if at := p.at(p.sel); at < p.top || at >= p.top+l.list.H {
		t.Errorf("the selection is on line %d, out of sight", at)
	}
	h.press("end", "down", "pgdown")
	if at := p.at(p.sel); at != len(p.list)-1 {
		t.Errorf("the end is line %d of %d", at, len(p.list))
	}
	h.press("home", "up", "pgup")
	if at := p.at(p.sel); at != 1 || p.top != 0 {
		t.Errorf("the start is line %d, from %d", at, p.top)
	}
}

// A plugin's settings are in Plugins, under its name, and save under
// plugins.<id>.<key> with the rest of the file kept.
func TestAPluginsSettingsAreInThePlace(t *testing.T) {
	h, path := settingsPageHarness(t, `{"topBar": false, "plugins": {"notes": {"recordModel": "sonnet"}, "other": {"x": 1}}}`)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	for label, want := range map[string]string{"Claude's record model": "sonnet", "Asks' hours": "4", "Claude program": "claude", "Notes strip": "hidden"} {
		wantSaid(t, label, pageRow(t, h, label), want)
	}
	goToRow(t, h, "Asks' hours")
	h.press("right", "right")
	if v := fileValue(t, path, "plugins"); v != `{"notes":{"recordModel":"sonnet","askHours":6},"other":{"x":1}}` {
		t.Fatalf("plugins %s", v)
	}
	h.press("enter", "ctrl+u")
	typeText(h, "30")
	h.press("enter")
	wantSaid(t, "30", foot(t, h), "\"Asks' hours\" must be 1 to 24")
	h.press("esc", "esc", "esc")                  // with vim keys the first only stops the typing, and the next asks
	h.m.placeGoToItem("plugins.notes.record", "") // InOut has an action by its name
	wantSaid(t, "its record", h.m.placeValue(h.m.rowNow()), "on")
	h.press("right")
	if v := fileValue(t, path, "plugins"); !strings.Contains(v, `"record":false`) {
		t.Fatalf("right on a switch wrote %s", v)
	}
	wantSaid(t, "the group", pageText(t, h), "NOTES")
}

// A value that isn't one of a switch's is put right by an arrow, though the
// default it shows is the last that way.
func TestAnArrowPutsAPluginsBadValueRight(t *testing.T) {
	h, path := settingsPageHarness(t, `{"plugins": {"notes": {"record": "maybe"}}}`)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	h.m.placeGoToItem("plugins.notes.record", "")
	h.press("left")
	if v := fileValue(t, path, "plugins"); strings.Contains(v, "maybe") {
		t.Errorf("left on it leaves %s", v)
	}
}

// itemsEditor is an editor with two rows, which notes what it's told.
type itemsEditor struct {
	on    string
	lost  string
	keys  []string
	mouse string
}

func (e *itemsEditor) Took(*Model) {}
func (e *itemsEditor) Items() []placeItem {
	return []placeItem{
		{Entry: settings.Entry{Name: "new", Label: "New tab"}, Heading: "Tabs", Value: "^t"},
		{Entry: settings.Entry{Name: "close", Label: "Close tab", About: "Shuts it."}, Heading: "Tabs", Value: "no key", Changed: true},
	}
}
func (e *itemsEditor) Goto(_ *Model, name string) { e.on = name }
func (e *itemsEditor) View(_ *Model, w, h int) string {
	return fmt.Sprintf("room %dx%d for %s", w, h, e.on)
}
func (e *itemsEditor) Hints(*Model) []Hint { return nil }
func (e *itemsEditor) Key(_ *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if k.String() == "esc" {
		return false, nil
	}
	e.keys = append(e.keys, k.String())
	return true, nil
}
func (e *itemsEditor) Mouse(_ *Model, b BlockMouse) tea.Cmd {
	e.mouse = fmt.Sprint(b.X, ",", b.Y)
	return nil
}
func (e *itemsEditor) Wheel(*Model, int)              {}
func (e *itemsEditor) Paste(*Model, string)           {}
func (e *itemsEditor) Cursor(*Model) (int, int, bool) { return 0, 0, false }
func (e *itemsEditor) Unsaved() string                { return e.lost }

// An editor's items are rows like any other, and it has the room at the right
// and, once gone into, every key.
func TestAnEditorsItemsAreRows(t *testing.T) {
	e := &itemsEditor{}
	was := placeEditors["keys"]
	placeEditors["keys"] = func(*Model, string) placeEditor { return e }
	defer func() { placeEditors["keys"] = was }()
	h, _ := settingsPageHarness(t, `{}`)
	typeText(h, "close tab")
	if r := h.m.rowNow(); r.item != "close" || e.on != "close" {
		t.Fatalf("on %+v, and the editor on %q", r, e.on)
	}
	wantSaid(t, "its row", pageRow(t, h, "Close tab"), "* Close tab", "no key")
	text := pageText(t, h)
	wantSaid(t, "the room", text, "Shuts it.", "for close")
	h.press("enter", "ctrl+b", "ctrl+t", "u")
	if want := []string{"ctrl+b", "ctrl+t", "u"}; !slices.Equal(e.keys, want) || h.m.mode != modeTab {
		t.Errorf("it got %q", e.keys)
	}
	clickOn(t, h, "room", 3)
	if e.mouse != "3,0" {
		t.Errorf("a click came at %s", e.mouse)
	}
	e.lost = "The new key"
	h.press("esc")
	wantSaid(t, "leaving", pageText(t, h), "The new key isn't saved")
	h.press("esc")
	if h.m.settingsPage.inside {
		t.Error("the second esc should leave")
	}
	e.lost = ""
	h.press("esc")
	if !h.m.placeShowing() {
		h.press("ctrl+b", ",")
	}
	h.m.placeGroup("Keys")
	wantSaid(t, "the group", pageText(t, h), "TABS", "New tab")
}

// Every line is as wide as the room, whatever that is, and what's selected is
// in sight.
func TestThePlaceFitsWhateverTheRoom(t *testing.T) {
	h := projectPage(t, own("colour", "#123456"), own("about", strings.Repeat("words ", 60)))
	for i := range 160 {
		w, high := []int{250, 160, 100, 80, 60, 44}[i%6], []int{45, 30, 24, 14, 11, 9, 40}[i%7]
		h.update(tea.WindowSizeMsg{Width: w, Height: high})
		if !h.m.placeShowing() {
			h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
			h.press("ctrl+b", ".")
			continue
		}
		p := h.m.settingsPage
		h.press([]string{"down", "tab", "enter", "enter", "esc", "esc", "down", "right", "shift+tab"}[i%9])
		if !h.m.placeShowing() { // an esc from the list closes it
			h.press("ctrl+b", ".")
		}
		in := h.m.openScope().Inner(h.m)
		lines := strings.Split(settingsPlace{}.View(h.m, in.W, in.H), "\n")
		if len(lines) != in.H {
			t.Fatalf("at %dx%d it's %d lines in %d", w, high, len(lines), in.H)
		}
		for _, l := range lines {
			if got := ansi.StringWidth(l); got != in.W {
				t.Fatalf("at %dx%d a line is %d wide in %d: %q", w, high, got, in.W, ansi.Strip(l))
			}
		}
		l := h.m.placeLayout()
		if at, top := p.at(p.sel), h.m.placeTop(l.list.H); at >= 0 && l.list.H > 0 && (at < top || at >= top+l.list.H) {
			t.Fatalf("at %dx%d the selection is on %d, showing %d from %d", w, high, at, l.list.H, top)
		}
	}
}

// Space inside a setting shows the window over a strip, where it still changes.
func TestSpaceShowsTheWindow(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Icons in notifications and history")
	h.press("enter", "space")
	f := h.m.openScope()
	if r := h.m.slotRect(f); r.H != placeStripH || r.Y+r.H != h.m.h-1 {
		t.Fatalf("the strip is at %+v in a window %d high", r, h.m.h)
	}
	if h.m.covered() {
		t.Error("the session is in view, so it isn't covered")
	}
	in := f.Inner(h.m)
	strip := ansi.Strip(settingsPlace{}.View(h.m, in.W, in.H))
	wantSaid(t, "the strip", strip, "Icons in notifications", " of ", "◉ emoji", "○ shapes")
	h.press("right")
	if v := fileValue(t, path, "tabIcons"); v != `"symbols"` {
		t.Errorf("right wrote %s", v)
	}
	lines := strings.Split(ansi.Strip(settingsPlace{}.View(h.m, in.W, in.H)), "\n")
	h.clicked(in.X+ansi.StringWidth(lines[1][:strings.Index(lines[1], "○ no icons")])+1, in.Y+1)
	if v := fileValue(t, path, "tabIcons"); v != `"off"` {
		t.Errorf("a click wrote %s", v)
	}
	h.press("space")
	if p := h.m.settingsPage; p.aside || !p.inside {
		t.Error("space should bring the settings back")
	}
	h.press("esc", "ctrl+u")
	typeText(h, "wheel faster")
	if got := h.m.settingsPage.find.Value(); got != "wheel faster" {
		t.Errorf("in the list a space types: %q", got)
	}
}

// The picture is of the choice the keys are on, before it's chosen, and fits.
func TestWhatYoullSee(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	for name := range placePreviews {
		h.m.placeGroup("Look")
		h.m.placeSelect("/" + name + "/")
		h.m.placeInto()
		seen := map[string]bool{}
		for i := range h.m.rowNow().choices {
			h.m.settingsPage.on = i
			l := h.m.placeLayout()
			text := ""
			for _, line := range h.m.placeDetail(l).lines {
				if w := ansi.StringWidth(line.text); w > l.detail.W {
					t.Errorf("%s: a line is %d wide in %d", name, w, l.detail.W)
				}
				text += line.text + "\n"
			}
			wantSaid(t, name, ansi.Strip(text), "WHAT YOU'LL SEE")
			seen[text] = true
		}
		if len(seen) < 2 {
			t.Errorf("%s looks the same whatever is chosen", name)
		}
	}
}

// Under Projects is the way to the project's own, and with a file that won't
// read the way to it is first.
func TestTheRowsThatOpenSomething(t *testing.T) {
	h := projectPage(t)
	h.m.placeGroup("Projects")
	h.press("enter")
	if g := h.m.settingsPage.group; g != groupProject {
		t.Errorf("enter went to %s", g)
	}
	h2, path := settingsHarness(t, "{\n\"vim\" 1")
	h2.press("ctrl+b", ",")
	wantSaid(t, "the list", pageText(t, h2), "Open settings.json", "line 2")
	h2.press("enter")
	if got := h2.srv.last(t, protocol.TypeNew); got.Argv[len(got.Argv)-1] != path {
		t.Errorf("enter opened %+v", got)
	}
}

// Any text of a plugin's could be a password, so none is on screen or in the
// list of changes, whatever it's called.
func TestAPluginsTextIsNotShown(t *testing.T) {
	h, path := settingsPageHarness(t, `{"plugins": {"tally": {"note": "Qwerty-1", "model": "large"}}}`)
	h.m.settingsLog = filepath.Join(t.TempDir(), "changes.jsonl")
	wide(h)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{Settings: []protocol.PluginSetting{
		{Plugin: "tally", Key: "note", Title: "Note", Type: "text"}, {Plugin: "tally", Key: "model", Title: "Model", Type: "choice", Choices: []string{"small", "large"}}}}})
	never := func(when string) {
		t.Helper()
		list, _ := os.ReadFile(h.m.settingsLog)
		if seen := h.plain() + h.m.notice + string(list); strings.Contains(seen, "Qwerty") {
			t.Errorf("%s it's in %s", when, seen)
		}
	}
	wantSaid(t, "a choice", pageRow(t, h, "Model"), "large")
	wantSaid(t, "the text", pageRow(t, h, "Note"), hiddenText)
	goToRow(t, h, "Note")
	wantSaid(t, "before it's changed", strings.Join(strings.Fields(pageText(t, h)), " "), "can't be undone")
	never("at first")
	h.press("enter")
	if p := h.m.settingsPage; p.input == nil || p.input.Value() != "" {
		t.Fatalf("the box has %+v", p.input)
	}
	never("typing")
	h.press("enter")
	if v := fileValue(t, path, "plugins"); !strings.Contains(v, "Qwerty-1") || h.m.settingsPage.input != nil {
		t.Errorf("enter on nothing left %s", v)
	}
	h.press("enter")
	typeText(h, "Qwerty-2")
	h.press("enter")
	if v := fileValue(t, path, "plugins"); !strings.Contains(v, "Qwerty-2") {
		t.Fatalf("saved %s", v)
	}
	never("changed")
	h.m.placeGroup(groupChanged)
	never("in Changed")
	i := slices.IndexFunc(h.m.settingsPage.rows, func(r settingRow) bool { return r.kind == rowReset })
	if i < 0 || !strings.Contains(h.m.settingsPage.rows[i].about, "Not tally.note: undo") {
		t.Error("it doesn't say what stays")
	}
	h.m.placeReset()
	h.m.startWork()
	if v := fileValue(t, path, "plugins"); !strings.Contains(v, "Qwerty-2") {
		t.Errorf("putting everything back lost it: %s", v)
	}
	never("put back")
}

// What the file has isn't what the plugin takes, so it's not shown as if it
// were, and nothing offers an undo that can't bring it back.
func TestAPluginsValueThatDoesntFit(t *testing.T) {
	h, path := settingsPageHarness(t, `{"wheelLines": 5, "plugins": {"notes": {"askHours": 900, "record": "Qwerty"}}}`)
	h.m.settingsLog = filepath.Join(t.TempDir(), "changes.jsonl")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSettings})
	h.m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	// By name in the file, as the shortcut for Claude's record is called that too.
	of := func(key string) int {
		return slices.IndexFunc(h.m.settingsPage.rows, func(r settingRow) bool { return r.key == key })
	}
	for _, key := range []string{"plugins.notes.askHours", "plugins.notes.record"} {
		wantSaid(t, key, ansi.Strip(h.m.placeListLine(placeLine{row: of(key)}, 50)), hiddenText)
	}
	h.m.placeReset()
	h.m.startWork()
	if v := fileValue(t, path, "plugins"); !strings.Contains(v, "900") || !strings.Contains(v, "Qwerty") || fileValue(t, path, "wheelLines") != "" {
		t.Errorf("putting everything back left %s", v)
	}
	if c, ok := h.m.settingsPage.toUndo(); !ok || c.Hidden {
		t.Error("it can't be undone")
	}
	goToRow(t, h, "Asks' hours")
	h.press("left")
	if v := fileValue(t, path, "plugins"); !strings.Contains(v, `"askHours":23`) {
		t.Errorf("a step down gave %s", v)
	}
	if lead, _, _ := h.m.barParts(); strings.Contains(lead, "undo") {
		t.Errorf("the bar says %q", lead)
	}
	h.m.placeGroup(groupOf(h.m.settingsPage.rows[of("plugins.notes.record")]))
	h.m.placeSelect(h.m.settingsPage.rows[of("plugins.notes.record")].id())
	h.press("left") // on, which is what InOut would have shown
	if v := fileValue(t, path, "plugins"); strings.Contains(v, "Qwerty") {
		t.Errorf("choosing on left %s", v)
	}
}
