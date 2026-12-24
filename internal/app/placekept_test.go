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
)

// Going straight to a setting asks before it drops what's typed in another, in
// the same group too, and asked again it goes.
func TestGoingToASettingAsksAboutWhatsTyped(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"vim": false}`)
	goToRow(t, h, "Quiet hours")
	h.press("enter")
	typeText(h, "22")
	p := h.m.settingsPage
	was, typed := p.sel, p.typed()
	h.m.openNotifySettings()
	if !p.typing() || p.typed() != typed || p.sel != was || !strings.Contains(p.said, "isn't saved") {
		t.Fatalf("typed %q on %s, and it says %q", p.typed(), p.sel, p.said)
	}
	h.m.openNotifySettings()
	if p.sel != "/notify/" {
		t.Errorf("asked again it's on %s", p.sel)
	}
}

func TestGoingToAProjectsColourAsksAboutWhatsTyped(t *testing.T) {
	for _, closed := range []bool{false, true} {
		h := projectPage(t, own("about", "Panes."))
		goToRow(t, h, "What it's for")
		h.press("enter")
		typeText(h, "More")
		p := h.m.settingsPage
		typed := p.typed()
		if closed {
			h.m.CloseFloat()
			h.update(themeSettledMsg{-1})
		}
		h.m.openColourOf("p")
		if !h.m.placeShowing() || p.typed() != typed || typed == "" || p.sel != "p/about/" {
			t.Errorf("closed %v: typed %q, now %q on %s", closed, typed, p.typed(), p.sel)
		}
		h.m.openColourOf("p")
		if p.sel != "p/colour/" {
			t.Errorf("closed %v: asked again it's on %s", closed, p.sel)
		}
	}
}

// A project's setting changed in the palette is no answer for what's typed in
// another's box.
func TestThePaletteLeavesWhatsTypedInAProjectsBox(t *testing.T) {
	h := projectPage(t, own("about", "Panes."), ofMain("notify", true))
	goToRow(t, h, "What it's for")
	h.press("enter")
	typeText(h, "More")
	p := h.m.settingsPage
	typed := p.typed()
	i := slices.IndexFunc(p.rows, func(r settingRow) bool { return r.id() == "p/notify/" })
	r := p.rows[i]
	h.m.paletteChose(r, 1-max(choiceAt(r, p.now(r)), 0))
	if h.m.unsaved() == "" {
		t.Error("what's typed counts as saved")
	}
	h.server(protocol.Message{Type: protocol.TypeProjectSet, ID: sentSet(t, h).ID})
	if !p.typing() || p.typed() != typed {
		t.Errorf("%q became %q", typed, p.typed())
	}
}

// Jumping to the end of a setup isn't reading it: the keys that read on go back
// to what was jumped over.
func TestJumpingToTheEndOfASetupIsntReadingIt(t *testing.T) {
	for _, jump := range []string{"end", "r"} {
		h, path, home := setupHarness(t, `{}`)
		h.resize(80, 20)
		putFile(t, filepath.Join(home, "s.json"), longSetup())
		h.palettePick("load a setup")
		typeText(h, "~/s.json")
		h.press("enter")
		if h.m.setupUp().seen {
			t.Fatal("it all fits, so there's nothing to jump over")
		}
		h.press(jump, "down", "end", "y")
		if fileValue(t, path, "motion") != "" {
			t.Fatalf("%s then y loaded it", jump)
		}
		seen := ""
		for range 60 {
			if h.m.setupUp().seen {
				break
			}
			h.press("pgdown")
			seen += h.setupRoom()
		}
		if !strings.Contains(seen, "code --wait") {
			t.Errorf("%s: reading on didn't show the program:\n%s", jump, seen)
		}
		if h.press("y"); fileValue(t, path, "motion") != `"off"` {
			t.Errorf("%s: read to the end, y didn't load it", jump)
		}
	}
}

// The first click on the themes picks what was under the mouse, though going in
// moves the list.
func TestTheFirstClickOnTheThemesPicksWhatWasThere(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 30}, {Width: 160, Height: 34}, {Width: 160, Height: 45}} {
		h, _ := settingsPageHarness(t, `{"theme": "solarized-light"}`)
		h.update(size)
		goToRow(t, h, "Theme")
		l, in := h.m.placeLayout(), h.m.openScope().Inner(h.m)
		room := l.editor(h.m)
		e := h.m.editorNow().(*themesEditor)
		clicked := 0
		lines := e.room(h.m, room.W, room.H).lines
		for y, line := range lines {
			if len(line.hits) == 0 || y >= room.H {
				continue
			}
			for _, one := range e.idle.all {
				if strings.HasPrefix(strings.TrimLeft(ansi.Strip(line.text), " ✓▎"), one.Name+" ") && clicked == 0 {
					clicked++
					h.clicked(in.X+room.X+4, in.Y+room.Y+y)
					if got := h.m.themes.all[h.m.themes.sel].Name; got != one.Name {
						t.Errorf("%dx%d: a click on %s picked %s", size.Width, size.Height, one.Name, got)
					}
				}
			}
		}
		if clicked == 0 {
			t.Errorf("%dx%d: no theme to click", size.Width, size.Height)
		}
	}
	// One line that says there are others only opens them.
	h, _ := settingsPageHarness(t, `{"theme": "solarized-light"}`)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	goToRow(t, h, "Theme")
	clickOn(t, h, "others, ⏎", 1)
	if h.m.themes == nil || h.m.themes.all[h.m.themes.sel].ID != "solarized-light" {
		t.Error("the click that opens the list picked another theme")
	}
}

// Every way out of a line that's typed in says how many escs it takes, and a
// click on it, in the bar or the room, is enough.
func TestEveryBoxSaysHowManyEscs(t *testing.T) {
	bar := func(h *harness) string {
		_, hints, _ := h.m.barParts()
		last := hints[len(hints)-1]
		return last.Key + " " + last.Label
	}
	h, _, _ := setupHarness(t, `{"vim": true}`)
	h.palettePick("load a setup")
	if got := bar(h); got != "esc esc back" {
		t.Errorf("a setup's file: %q", got)
	}
	hint := lastPlaceHint(h)
	if h.m.runHint(hint); h.m.settingsPage.inside {
		t.Error("a click on it doesn't leave the file's box")
	}

	h, _ = settingsPageHarness(t, `{"vim": true}`)
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	goToRow(t, h, "Theme")
	h.press("enter", "c", "enter")
	if got := bar(h); got != "esc esc cancel" {
		t.Errorf("a colour that's typed: %q", got)
	}
	clickOn(t, h, " Back ", 2)
	if h.m.themesField() != nil {
		t.Error("one click on Back doesn't close the colour's box")
	}

	h, _ = settingsHarness(t, `{"vim": true}`)
	at := slices.IndexFunc(h.paletteType("motion"), func(it palItem) bool { return it.kind == palSetting })
	h.m.palette.sel = at
	h.press("enter")
	if got := bar(h); got != "esc back" {
		t.Errorf("a setting's choices: %q", got)
	}
	typeText(h, "o")
	if got := bar(h); got != "esc esc back" {
		t.Errorf("a setting's choices with something typed: %q", got)
	}
}

func TestThePaletteFindsShortAndSetupWords(t *testing.T) {
	for typed, want := range map[string]string{"ai": "Agent for new sessions · Agents", "vi": "Vim keys · Keys",
		"export": "Save this setup to a file · Setup", "import": "Load a setup from a file · Setup", "backup": "Save this setup to a file · Setup"} {
		h, _ := themeHarness(t, `{}`)
		if got := settingsFound(h.paletteType(typed)); !slices.Contains(got, want) {
			t.Errorf("%q finds %v, not %q", typed, got, want)
		}
	}
	h, _ := themeHarness(t, `{}`)
	if got := settingsFound(h.paletteType("in")); len(got) > 0 {
		t.Errorf("two letters of any word find %v", got)
	}
	h, _ = themeHarness(t, `{}`)
	n := 0
	for _, it := range h.paletteType("setup to a file") {
		if strings.HasPrefix(it.label, "Save this setup") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("saving a setup is listed %d times", n)
	}
	h, _, _ = setupHarness(t, `{}`)
	h.palettePick("export")
	if e := h.m.setupUp(); e == nil || e.key != saveSetupKey {
		t.Error("export doesn't open saving a setup")
	}
}

// A window too short for the top bar says Settings along the bottom.
func TestSettingsCanBeClickedInASmallWindow(t *testing.T) {
	h, _ := settingsHarness(t, `{}`)
	h.m.set.TopBar, h.m.zoomed = true, false
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	clickHint(t, h, "settings")
	if !h.m.placeShowing() {
		t.Error("the click didn't open Settings")
	}
}

func TestAProjectsSettingsOpenFromThePalette(t *testing.T) {
	h := projectPage(t, []settings.Value{own("about", "Panes.")}...)
	h.m.CloseFloat()
	h.update(themeSettledMsg{-1})
	res := h.paletteType("project settings")
	at := slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSettings && it.project == "p" })
	if at < 0 {
		t.Fatal("it isn't listed")
	}
	h.m.palette.sel = at
	h.press("enter")
	if !h.m.placeShowing() || h.m.settingsPage.here != "p" || h.m.settingsPage.group != groupProject {
		t.Error("it didn't open the project's own settings")
	}
	h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
	goToRow(t, h, "Colour")
	wantSaid(t, "a project's", pageText(t, h), "Right-click a project's name to get here.")
}

func longSetup() string {
	roles := ""
	for i := range 30 {
		roles += fmt.Sprintf(`"critic%d": ["---", "name: critic%d", "description: Says what is weak.", "---", "Say it."], `, i, i)
	}
	return strings.Replace(aSetup, `"roles": {`, `"roles": {`+roles, 1)
}

// Too narrow to read a setup in, the keys still scroll it and y says why not.
// Wider or narrower part way through, it's read again from its top.
func TestASetupInANarrowWindowAndOneThatChanges(t *testing.T) {
	h, path, home := setupHarness(t, `{}`)
	h.resize(80, 24)
	putFile(t, filepath.Join(home, "s.json"), longSetup())
	h.palettePick("load a setup")
	typeText(h, "~/s.json")
	h.press("enter", "pgdown")
	e := h.m.setupUp()
	if e.top == 0 {
		t.Fatal("pgdown didn't scroll")
	}
	h.resize(100, 24)
	if e.top != 0 {
		t.Errorf("at another width it's still %d down", e.top)
	}
	for w := 78; w > 30 && !e.small; w-- {
		h.resize(w, 24)
	}
	if !e.small {
		t.Fatal("no width is too narrow")
	}
	if h.press("pgdown"); e.top == 0 {
		t.Error("too narrow, pgdown doesn't scroll")
	}
	h.press("y")
	if e.said != "Make the window bigger to read it." || fileValue(t, path, "motion") != "" {
		t.Errorf("y said %q", e.said)
	}
}

// A click on Put it back from outside goes in, and works out again what would
// come back.
func TestUndoFromOutsideWorksItOutAgain(t *testing.T) {
	h, path, home := setupHarness(t, `{"motion":"on"}`)
	putFile(t, filepath.Join(home, "s.json"), aSetup)
	h.palettePick("load a setup")
	typeText(h, "~/s.json")
	h.press("enter", "end", "y")
	if fileValue(t, path, "motion") != `"off"` {
		t.Fatal("it didn't load")
	}
	h.palettePick("undo the last setup")
	h.press("esc")
	if h.m.setupUp() != nil {
		t.Fatal("still in it")
	}
	clickOn(t, h, "Put it back", 2)
	if fileValue(t, path, "motion") != `"off"` || !h.m.setupUp().asks() {
		t.Fatalf("the click from outside: motion %s\n%s", fileValue(t, path, "motion"), h.setupRoom())
	}
	clickOn(t, h, "Put it back", 2)
	if fileValue(t, path, "motion") != `"on"` || !h.m.setupUp().done {
		t.Errorf("the next: motion %s\n%s", fileValue(t, path, "motion"), h.setupRoom())
	}
}

// A click on esc cancel warns before it drops what's typed, as the key does.
func TestAClickOnCancelWarnsFirst(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"vim": false}`)
	goToRow(t, h, "Quiet hours")
	h.press("enter")
	typeText(h, "22")
	clickHint(t, h, "cancel")
	if p := h.m.settingsPage; !p.typing() || !strings.Contains(p.said, "isn't saved") {
		t.Fatalf("one click dropped it, saying %q", p.said)
	}
	clickHint(t, h, "cancel")
	if h.m.settingsPage.typing() {
		t.Error("the second didn't leave")
	}
}

// Only the same again leaves without what's typed: another way out asks too,
// after the place has been closed and opened as well.
func TestADifferentWayOutAsksAgain(t *testing.T) {
	h := projectPage(t, own("about", "Panes."))
	goToRow(t, h, "What it's for")
	h.press("enter")
	typeText(h, "More")
	p := h.m.settingsPage
	typed := p.typed()
	kept := func(what string) {
		t.Helper()
		if !p.typing() || p.typed() != typed || !strings.Contains(p.said, " for "+h.m.projectName("p")+" isn't saved") {
			t.Fatalf("%s: typed %q, and it says %q", what, p.typed(), p.said)
		}
	}
	h.m.placeGroup("Notifications")
	kept("a group")
	h.m.placeSelect("p/name/")
	kept("then a row")
	h.m.openNotifySettings()
	kept("then a right click on the bell")
	h.m.CloseFloat()
	if !strings.Contains(h.m.notice, "is kept") {
		t.Errorf("closing said %q", h.m.notice)
	}
	h.update(themeSettledMsg{-1})
	h.m.openColourOf("p")
	kept("then its colour, once closed")
	h.m.placeGroup("Look")
	kept("then another group")
	if h.m.placeGroup("Look"); p.typing() || p.group != "Look" {
		t.Error("the same again didn't leave")
	}
}

// The line under a list says how much more there is, and a click on it shows it.
func TestAClickOnMoreShowsTheRest(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 30}} {
		h, _ := settingsPageHarness(t, `{}`)
		h.resize(size[0], size[1])
		h.m.placeGroup("Keys")
		h.update(themeSettledMsg{-1})
		if !strings.Contains(pageText(t, h), " more ") {
			t.Fatalf("%v doesn't say there's more:\n%s", size, pageText(t, h))
		}
		p := h.m.settingsPage
		was, sel := p.top, p.sel
		l := h.m.placeLayout()
		hit, ok := h.m.placeHitAt(l, l.list.X+2, l.list.Y+l.list.H)
		if !ok {
			t.Fatalf("%v: nothing to click", size)
		}
		if hit.do(h.m); p.top <= was || p.sel == sel {
			t.Errorf("%v: it's still %d down, on %s", size, p.top, p.sel)
		}
	}
}

// With vim keys, and esc pressed in the list, a word typed there changes and
// goes into nothing: not a theme, a setup, a project's setting, nor one with
// choices or a number. The arrows still change those.
func TestNoWordTypedInTheListChangesASetting(t *testing.T) {
	for _, label := range []string{"Theme", "Switch with light and dark mode", "Animation", "Time format", "Save this setup to a file", "Load a setup from a file", "Undo the last setup loaded"} {
		h, path := settingsPageHarness(t, `{"vim": true, "motion": "on"}`)
		goToRow(t, h, label)
		h.press("esc")
		before, _ := os.ReadFile(path)
		for _, typed := range []string{"close3lh", "use a sentence here"} {
			for _, k := range strings.Split(typed, "") {
				if h.press(k); h.m.settingsPage.inside {
					t.Fatalf("on %s, %s went into it", label, k)
				}
			}
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) {
			t.Errorf("on %s, the file is %s", label, after)
		}
	}
	for _, label := range []string{"Colour", "What it's for", "Put sessions to sleep"} {
		h := projectPage(t, own("about", "Panes."), own("sleepAfterHours", float64(6)), own("colour", "#7dcfff"))
		h.m.set.Vim = true
		goToRow(t, h, label)
		h.srv.take()
		h.press("esc")
		for _, k := range strings.Split("close3lhuse a sentence here", "") {
			h.press(k)
		}
		if sent := h.srv.take(); len(sent) != 0 || h.m.settingsPage.inside {
			t.Errorf("on %s, it sent %+v, inside %v", label, sent, h.m.settingsPage.inside)
		}
	}
	h, path := settingsPageHarness(t, `{"vim": true, "motion": "on"}`)
	goToRow(t, h, "Animation")
	h.press("esc")
	for _, hint := range h.m.barHints() {
		if hint.Key == "u" {
			t.Error("the bar offers u in the list")
		}
	}
	if h.press("right"); fileValue(t, path, "motion") == `"on"` {
		t.Error("the right arrow doesn't change it")
	}
}
