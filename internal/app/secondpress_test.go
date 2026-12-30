package app

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/setupfile"
)

// slowClock gives the window a clock that only moves when it's told to.
func slowClock(h *harness) (pass func(time.Duration)) {
	now := time.Date(2026, 12, 24, 14, 5, 0, 0, time.UTC)
	h.m.now = func() time.Time { return now }
	return func(d time.Duration) { now = now.Add(d) }
}

// wordCell is a window cell on the last text drawn that says it.
func wordCell(t *testing.T, h *harness, text string) (x, y int) {
	t.Helper()
	lines := strings.Split(h.plain(), "\n")
	for y := len(lines) - 2; y >= 0; y-- { // the bottom bar has a rule of its own too
		if i := strings.LastIndex(lines[y], text); i >= 0 {
			return ansi.StringWidth(lines[y][:i]) + 1, y
		}
	}
	t.Fatalf("no %q in\n%s", text, strings.Join(lines, "\n"))
	return 0, 0
}

// quickly clicks on text, and again in the same cell three times more, each
// just inside a double click of the one before.
func quickly(t *testing.T, h *harness, pass func(time.Duration), text string) (x, y int) {
	t.Helper()
	pass(time.Second)
	if strings.HasPrefix(text, "^") {
		x, y = barHintX(t, h, text)
	} else {
		x, y = wordCell(t, h, text)
	}
	h.clicked(x, y)
	for range 3 {
		pass(doubleClick - time.Millisecond)
		h.clickedAgain(x, y)
	}
	return x, y
}

// "Load it" comes up where "Read on" was, with nobody having read the end.
func TestADoubleClickDoesntLoadASetup(t *testing.T) {
	h, path, home := setupHarness(t, `{}`)
	h.resize(80, 20)
	pass := slowClock(h)
	putFile(t, filepath.Join(home, "s.json"), aSetup)
	h.palettePick("load a setup")
	typeText(h, "~/s.json")
	h.press("enter")
	e := h.m.setupUp()
	for range 20 {
		if e.seen {
			break
		}
		x, y := wordCell(t, h, "Read on")
		pass(time.Second)
		h.clicked(x, y)
		if !e.seen {
			continue
		}
		if says := h.m.saysAt(x, y); says != "Load it" {
			t.Fatalf("%q is where Read on was, so this tests nothing", says)
		}
		pass(doubleClick - time.Millisecond)
		h.clickedAgain(x, y)
		if fileValue(t, path, "motion") != "" {
			t.Fatal("the second of a double click loaded it")
		}
		pass(doubleClick)
		h.clickedAgain(x, y)
	}
	if fileValue(t, path, "motion") != `"off"` {
		t.Errorf("a click later didn't load it:\n%s", h.plain())
	}
}

func TestADoubleClickDoesntPutASetupBack(t *testing.T) {
	h, path, home := setupHarness(t, `{"motion":"on"}`)
	pass := slowClock(h)
	putFile(t, filepath.Join(home, "s.json"), aSetup)
	h.palettePick("load a setup")
	typeText(h, "~/s.json")
	h.press("enter", "end", "y")
	if fileValue(t, path, "motion") != `"off"` {
		t.Fatalf("not loaded:\n%s", h.plain())
	}
	h.resize(80, 20)
	h.palettePick("undo the last setup")
	e := h.m.setupUp()
	for range 20 {
		if e.seen {
			break
		}
		x, y := wordCell(t, h, "Read on")
		pass(time.Second)
		h.clicked(x, y)
		if e.seen {
			pass(doubleClick - time.Millisecond)
			h.clickedAgain(x, y)
			if fileValue(t, path, "motion") != `"off"` {
				t.Fatal("the second of a double click put it back")
			}
		}
	}
	pass(time.Second)
	x, y := wordCell(t, h, "Put it back")
	h.clicked(x, y)
	if fileValue(t, path, "motion") != `"on"` {
		t.Errorf("a click later didn't put it back:\n%s", h.plain())
	}
}

func TestADoubleClickDoesntDeleteABrokenTheme(t *testing.T) {
	h, path := themesHarness(t, `{}`, map[string]string{"bad": "{"})
	h.resize(160, 45)
	pass := slowClock(h)
	h.toTheme("bad")
	x, y := quickly(t, h, pass, " Delete ")
	if len(filesIn(t, path)) != 2 || !h.m.themes.deleting {
		t.Fatalf("a double click deleted it, or doesn't ask:\n%s", h.plain())
	}
	pass(doubleClick)
	h.clickedAgain(x, y)
	if len(filesIn(t, path)) != 1 {
		t.Error("a click later didn't delete it")
	}
}

func TestADoubleClickOnlyListsASettingsChoices(t *testing.T) {
	h, path := themeHarness(t, `{"motion":"off"}`)
	h.resize(120, 40)
	pass := slowClock(h)
	// Whichever choice comes up under the row, it isn't picked.
	for _, query := range []string{"motion", "token use", "vim"} {
		before, _ := os.ReadFile(path)
		res := h.paletteType(query)
		at := slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSetting })
		if at < 0 {
			t.Fatalf("no setting for %q", query)
		}
		quickly(t, h, pass, res[at].label)
		if after, _ := os.ReadFile(path); string(after) != string(before) {
			t.Errorf("%s: a double click changed it to %s", query, after)
		}
		if h.m.palette == nil || h.m.palette.choosing == nil {
			t.Fatalf("%s: its choices aren't listed:\n%s", query, h.plain())
		}
		for h.m.palette != nil {
			h.press("esc")
		}
	}
	res := h.paletteType("motion")
	quickly(t, h, pass, res[slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSetting })].label)
	pass(doubleClick)
	x, y := wordCell(t, h, "○ on")
	h.clicked(x, y)
	if fileValue(t, path, "motion") != `"on"` {
		t.Error("a click later didn't pick one")
	}
}

// The button says "Cancel" before it asks and after.
func TestADoubleClickOnCancelKeepsAThemesColours(t *testing.T) {
	h, _ := themesHarness(t, `{}`, nil)
	h.resize(160, 45)
	pass := slowClock(h)
	h.toTheme("nord")
	h.press("c", "down", "right")
	x, y := quickly(t, h, pass, " Cancel ")
	if h.m.themes == nil || h.m.themes.edit == nil || !h.m.themes.edit.leaving {
		t.Fatalf("a double click dropped them, or doesn't ask:\n%s", h.plain())
	}
	pass(doubleClick)
	h.clickedAgain(x, y)
	if h.m.themes.edit != nil {
		t.Error("a click later didn't drop them")
	}
}

// held is enter pressed, and coming again five times as a held key does.
func held(h *harness, pass func(time.Duration)) {
	h.t.Helper()
	h.press("enter")
	again := key("enter")
	for i := range 5 {
		if i == 0 {
			pass(660 * time.Millisecond) // the longest wait that's usual before a key repeats
		} else {
			pass(33 * time.Millisecond)
		}
		h.update(again)
	}
}

// Enter that's pressed twice or held down only lists a setting's choices.
func TestEnterTwiceOnlyListsASettingsChoices(t *testing.T) {
	h, _ := themeHarness(t, `{"motion":"off"}`)
	pass := slowClock(h)
	res := h.paletteType("motion")
	h.m.palette.sel = slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSetting })
	held(h, pass)
	if h.m.palette == nil || h.m.palette.choosing == nil {
		t.Fatal("a held enter picked one")
	}
	h.update(key("down")) // as quick, but somebody moved
	h.update(key("enter"))
	if h.m.palette != nil {
		t.Error("enter after moving didn't pick one")
	}
}

// What stays the same under the pointer still takes clicks as quick as they
// come: the arrow beside a number, though the number changes.
func TestQuickClicksOnAnArrowAllCount(t *testing.T) {
	h, path := settingsPageHarness(t, `{"wheelLines":2}`)
	h.resize(160, 45)
	slowClock(h)
	goToRow(t, h, "Mouse wheel speed")
	lines := strings.Split(h.plain(), "\n")
	y := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "Mouse wheel speed") && strings.Contains(l, "›") })
	if y < 0 {
		t.Fatalf("no arrow in\n%s", h.plain())
	}
	x := ansi.StringWidth(lines[y][:strings.LastIndex(lines[y], "›")])
	for range 3 {
		h.clickedAgain(x, y)
	}
	if got := fileValue(t, path, "wheelLines"); got != "5" {
		t.Errorf("three quick clicks left %s, want 5:\n%s", got, h.plain())
	}
}

// A window that closes while the count is being read, and can't be, doesn't
// say that a setting wasn't saved.
func TestACountThatCantBeReadIsntAFailedSave(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	h, _ := settingsHarness(t, `{}`)
	if err := os.MkdirAll(paths.TokenUse(), 0o700); err != nil { // a folder where its file goes
		t.Fatal(err)
	}
	h.m.readOwnUse()
	if _, err := h.m.worker.finish(); err != nil {
		t.Errorf("closing says %v", err)
	}
}

// In Settings a double click is one click, whatever it's on. Each of these does
// what one click does, and another click later counts.
func TestADoubleClickInSettingsIsOneClick(t *testing.T) {
	const three = `{"standingProjects":[{"name":"Ops"},{"name":"Lab"},{"name":"Den"}]}`
	for name, tc := range map[string]struct {
		text string
		to   func(t *testing.T, h *harness)
		on   string
		key  string // the setting that says what came of it
		want string
	}{
		"a key that's taken": {`{"vim":false}`, func(t *testing.T, h *harness) {
			toKeys(t, h, keys.Forum)
			h.press("right", "t")
		}, "Use it for", "keys", `{"forum":"prefixt"}`},
		"a swap of two keys": {`{"vim":false}`, func(t *testing.T, h *harness) {
			toKeys(t, h, keys.Forum)
			h.press("right", "t")
		}, "Swap them", "keys", `{"forum":"prefixt","new-tab":"prefixf"}`},
		"the usual key, which costs another its own": {`{"keys":{"new-tab":"ctrl+p","zoom":"ctrl+t"}}`, func(t *testing.T, h *harness) {
			toKeys(t, h, keys.NewTab)
			h.press("enter", "esc")
		}, "Use default", "keys", `{"new-tab":"ctrl+p","zoom":"ctrl+t"}`},
		"the usual key, which costs nothing": {`{"keys":{"new-tab":"ctrl+p"}}`, func(t *testing.T, h *harness) {
			toKeys(t, h, keys.NewTab)
			h.press("enter", "esc")
		}, "Use default", "keys", ""},
		"an always-there project": {three, func(t *testing.T, h *harness) {
			goToRow(t, h, "Den")
			h.press("enter")
		}, "Remove it", "standingProjects", `[{"name":"Ops"},{"name":"Lab"}]`},
		"one that can't be brought back": {`{"standingProjects":[{"name":"Ops","prompt":"the password: made-up-1"},{"name":"Lab"}]}`, func(t *testing.T, h *harness) {
			goToRow(t, h, "Lab")
			h.press("enter")
		}, "Remove it", "standingProjects", `[{"name":"Ops","prompt":"thepassword:made-up-1"},{"name":"Lab"}]`},
		"a plugin's value": {`{"plugins":{"gone":{"first":"x","second":"y","third":"z"}}}`, func(t *testing.T, h *harness) {
			goToRow(t, h, "second")
			h.press("enter")
		}, "Take it out", "plugins", `{"gone":{"first":"x","third":"z"}}`},
		"a setting of two": {`{"tokenUse":"high"}`, func(t *testing.T, h *harness) {
			goToRow(t, h, "InOut's token use")
		}, " high ›", "tokenUse", `"low"`},
		"use default": {`{"wheelLines":5}`, func(t *testing.T, h *harness) { goToRow(t, h, "Mouse wheel speed") }, "Use default", "wheelLines", ""},
		"undo in the last line": {`{"wheelLines":2,"motion":"off"}`, func(t *testing.T, h *harness) {
			goToRow(t, h, "Mouse wheel speed")
			h.press("right")
			goToRow(t, h, "Animation")
			h.press("left")
		}, " Undo ", "wheelLines", "3"},
		"undo in the bottom bar": {`{"wheelLines":2,"motion":"off"}`, func(t *testing.T, h *harness) {
			goToRow(t, h, "Mouse wheel speed")
			h.press("right")
			goToRow(t, h, "Animation")
			h.press("left")
		}, "^z undo", "wheelLines", "3"},
		"undo this one": {`{"wheelLines":2,"motion":"off"}`, func(t *testing.T, h *harness) {
			goToRow(t, h, "Mouse wheel speed")
			h.press("right")
			goToRow(t, h, "Animation")
			h.press("left")
			h.m.placeGroup(groupChanged)
			h.press("home")
		}, "Undo this one", "wheelLines", "3"},
		"put them all back": {`{"wheelLines":5,"motion":"off"}`, func(t *testing.T, h *harness) {
			h.m.placeGroup(groupChanged)
			h.m.placeSelect(settingRow{key: resetKey}.id())
		}, "Put them all back", "wheelLines", ""},
	} {
		t.Run(name, func(t *testing.T) {
			seenModels(t)
			h, path := settingsPageHarness(t, tc.text)
			wide(h)
			havePlugins(h)
			pass := slowClock(h)
			tc.to(t, h)
			quickly(t, h, pass, tc.on)
			if got := strings.Join(strings.Fields(fileValue(t, path, tc.key)), ""); got != tc.want {
				t.Errorf("%s is %s, want %s:\n%s", tc.key, got, tc.want, h.plain())
			}
		})
	}
}

// And by enter, held down or pressed twice.
func TestAHeldEnterAnswersNothingInSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		to   func(t *testing.T, h *harness)
		key  string
		want string
	}{
		"a key it costs another": {`{"keys":{"new-tab":"ctrl+p","zoom":"ctrl+t"}}`, func(t *testing.T, h *harness) {
			toKeys(t, h, keys.NewTab)
			h.press("enter", "esc")
			for e := editorOf(h); !strings.HasPrefix(e.choices(h.m)[e.at].label, "Use default"); {
				h.press("down")
			}
		}, "keys", `{"new-tab":"ctrl+p","zoom":"ctrl+t"}`},
		"a project that can't be brought back": {`{"standingProjects":[{"name":"Ops","prompt":"the password: made-up-1"},{"name":"Lab"}]}`, func(t *testing.T, h *harness) {
			goToRow(t, h, "Lab")
			h.press("enter", "tab", "tab", "tab", "tab", "tab", "tab")
		}, "standingProjects", `[{"name":"Ops","prompt":"thepassword:made-up-1"},{"name":"Lab"}]`},
		"a change": {`{"wheelLines":2,"motion":"off"}`, func(t *testing.T, h *harness) {
			goToRow(t, h, "Mouse wheel speed")
			h.press("right")
			goToRow(t, h, "Animation")
			h.press("left")
			h.m.placeGroup(groupChanged)
			h.press("home")
		}, "motion", `"on"`},
		"putting it all back": {`{"wheelLines":2,"motion":"off"}`, func(t *testing.T, h *harness) {
			h.m.placeGroup(groupChanged)
			h.m.placeSelect(settingRow{key: resetKey}.id())
		}, "wheelLines", "2"},
		"a new key, which enter could be": {`{"vim":false}`, func(t *testing.T, h *harness) {
			toKeys(t, h, keys.Forum)
			h.press("right", "esc")
		}, "keys", ""},
	} {
		t.Run(name, func(t *testing.T) {
			seenModels(t)
			h, path := settingsPageHarness(t, tc.text)
			wide(h)
			pass := slowClock(h)
			tc.to(t, h)
			held(h, pass)
			if got := strings.Join(strings.Fields(fileValue(t, path, tc.key)), ""); got != tc.want {
				t.Errorf("%s is %s, want %s:\n%s", tc.key, got, tc.want, h.plain())
			}
		})
	}
}

// A hand often moves a little between the two presses. That's still a double
// click, and the pointer having moved doesn't make a second enter count either.
func TestAPointerThatMovesALittleIsStillADoubleClick(t *testing.T) {
	for _, by := range [][2]int{{1, 0}, {-1, 0}, {2, 0}} {
		h, path, home := setupHarness(t, `{}`)
		h.resize(80, 20)
		pass := slowClock(h)
		putFile(t, filepath.Join(home, "s.json"), aSetup)
		h.palettePick("load a setup")
		typeText(h, "~/s.json")
		h.press("enter")
		x, y := 0, 0
		for e := h.m.setupUp(); !e.seen; {
			x, y = wordCell(t, h, "Read on")
			pass(time.Second)
			h.clicked(x+1, y)
		}
		x, y = x+1+by[0], y+by[1]
		if says := h.m.saysAt(x, y); says != "Load it" {
			t.Fatalf("%v is on %q, so this tests nothing", by, says)
		}
		pass(100 * time.Millisecond)
		h.update(tea.MouseMotionMsg{X: x, Y: y})
		h.clickedAgain(x, y)
		if fileValue(t, path, "motion") != "" {
			t.Errorf("moved by %v, the second press loaded it", by)
		}
	}
	h, _ := themeHarness(t, `{"motion":"off"}`)
	slowClock(h)
	res := h.paletteType("motion")
	h.m.palette.sel = slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSetting })
	h.update(key("enter"))
	h.update(tea.MouseMotionMsg{X: 5, Y: 5})
	if h.update(key("enter")); h.m.palette == nil || h.m.palette.choosing == nil {
		t.Error("enter twice with a move of the pointer between picked one")
	}
}

// The next line of the list is something else, however quickly it's clicked. A
// line off a button isn't.
func TestAQuickClickOnTheNextLine(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	wide(h)
	slowClock(h)
	h.m.placeGroup("Look")
	x, y := wordCell(t, h, "Projects column")
	h.clicked(x, y)
	first := h.m.settingsPage.sel
	if h.clickedAgain(x, y+1); h.m.settingsPage.sel == first {
		t.Error("the click on the next line of the list did nothing")
	}
	x, y = wordCell(t, h, "Agents")
	h.clicked(x, y)
	if h.clickedAgain(x, y+1); h.m.settingsPage.group != "Projects" {
		t.Errorf("the click on the next group left it on %s", h.m.settingsPage.group)
	}
	goToRow(t, h, "InOut's token use")
	h.press("enter")
	x, y = wordCell(t, h, "○ low")
	h.clicked(x, y)
	was := h.m.set.TokenUse
	next := y - 1
	if hx, hy := wordCell(t, h, " high"); hx > 0 && hy > y {
		next = y + 1
	}
	if h.clickedAgain(x, next); was != "low" || h.m.set.TokenUse != "high" {
		t.Errorf("the click on the next choice left it %q, after %q:\n%s", h.m.set.TokenUse, was, h.plain())
	}
	h, path := settingsPageHarness(t, `{"wheelLines":5}`)
	wide(h)
	slowClock(h)
	goToRow(t, h, "Mouse wheel speed")
	x, y = wordCell(t, h, "Use default")
	h.clicked(x, y-1)
	if h.clickedAgain(x, y); fileValue(t, path, "wheelLines") != "5" {
		t.Error("the second press, a line off the first, put it back")
	}
}

// What only counts, or shows what's folded, can change between two clicks: it's
// still the same thing.
func TestQuickClicksOnWhatOnlyCountsAllCount(t *testing.T) {
	h := keysWindow(t, "b")
	slowClock(h)
	x, y := 40, rowY(t, h, "SESSIONS")
	h.clicked(x, y)
	if !strings.Contains(col2Text(h), "▸ SESSIONS") {
		t.Fatalf("a click didn't fold it:\n%s", col2Text(h))
	}
	if h.clickedAgain(x, y); strings.Contains(col2Text(h), "▸ SESSIONS") {
		t.Errorf("a quick click after it didn't unfold it, on %q", h.m.saysAt(x, y))
	}
	h, _ = settingsPageHarness(t, `{}`)
	h.resize(100, 20)
	slowClock(h)
	h.m.placeGroup("Keys")
	x, y = wordCell(t, h, " more ")
	h.clicked(x+1, y)
	was := h.m.settingsPage.top
	if !strings.Contains(strings.Split(h.plain(), "\n")[y], " more ") {
		t.Fatalf("one click got to the end, so this tests nothing:\n%s", h.plain())
	}
	if h.clickedAgain(x+1, y); h.m.settingsPage.top == was {
		t.Error("a quick click for more did nothing")
	}
}

func TestACountOfWhatsFurtherOnIsntItsWords(t *testing.T) {
	for says, want := range map[string]string{"12 more": "more", "↓12": "↓", "↓9 ●": "↓", "↑ up": "↑ up", "Load 2 more": "Load 2 more", "Read on": "Read on"} {
		if got := withoutCount(says); got != want {
			t.Errorf("%q is %q, want %q", says, got, want)
		}
	}
}

// A press reads what's on screen, and the window is only drawn for it when
// something has come since.
func TestAPressDrawsOnlyWhatIsntDrawn(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	wide(h)
	h.m.placeGroup("Look")
	x, y := wordCell(t, h, "Projects column") // which draws it
	c := *h.m.canvas.CellAt(x, y)
	c.Content = "#"
	h.m.canvas.SetCell(x, y, &c)
	if says := h.m.saysAt(x, y); !strings.Contains(says, "#") {
		t.Errorf("it was drawn again, to say %q", says)
	}
	h.press("down")
	if says := h.m.saysAt(x, y); strings.Contains(says, "#") || !strings.Contains(says, "Projects column") {
		t.Errorf("after a key it's still what was on screen before: %q", says)
	}
}

// Undoing a shortcut's change takes Undo's own line away: enter again isn't for
// the line above, which would put the usual key back.
func TestEnterTwiceOnAShortcutsUndoIsOneUndo(t *testing.T) {
	h, path := settingsPageHarness(t, `{"vim":false,"keys":{"forum":"prefix u"}}`)
	wide(h)
	slowClock(h)
	toKeys(t, h, keys.Forum)
	h.press("right", "j")
	if got := fileValue(t, path, "keys"); !strings.Contains(got, "prefixj") {
		t.Fatalf("the change left keys %s", got)
	}
	h.press("down", "down", "down", "down")
	h.press("enter")
	h.update(key("enter"))
	if got := fileValue(t, path, "keys"); !strings.Contains(got, "prefixu") {
		t.Errorf("it left keys %s", got)
	}
}

// drawnWords is every button there could be: each run of words, and each arrow.
var drawnWords = regexp.MustCompile(`[‹›]|[^\s│·‹›]+(?: [^\s│·‹›]+)*`)

// Every button that Settings and the palette draw, with something half typed
// and without, pressed twice in the same place: the second drops, deletes,
// loads, starts and answers nothing. It goes by what's drawn, so a new button is
// in it by itself.
func TestTheSecondPressDoesNothingOnEveryButton(t *testing.T) {
	seenModels(t)
	opens := openTarget
	openTarget = func(string, bool) error { return nil }
	t.Cleanup(func() { openTarget = opens })
	const text = `{"vim":false,"wheelLines":5,"motion":"off","keys":{"forum":"prefix u"},
		"standingProjects":[{"name":"Ops","prompt":"the password: made-up-1"},{"name":"Lab"}],"plugins":{"gone":{"first":"x","second":"y"}}}`
	type state struct {
		name string
		to   func(h *harness, path string)
	}
	open := func(t *testing.T, s state) (*harness, string, func(time.Duration)) {
		h, path := settingsPageHarness(t, text)
		h.resize(120, 30)
		havePlugins(h)
		pass := slowClock(h)
		s.to(h, path)
		pass(time.Minute)
		return h, path, pass
	}
	h, _, _ := open(t, state{to: func(*harness, string) {}})
	var states []state
	for _, group := range h.m.settingsPage.groups() {
		h.m.placeGroup(group)
		kinds := map[string]bool{}
		for _, l := range slices.Clone(h.m.settingsPage.list) {
			if l.row < 0 {
				continue
			}
			r := h.m.settingsPage.rows[l.row]
			if group == "Keys" && kinds[fmt.Sprint(r.kind, r.key)] {
				continue // the shortcuts have the same buttons
			}
			kinds[fmt.Sprint(r.kind, r.key)] = true
			to := func(h *harness, _ string) { h.m.placeGroup(group); h.m.placeSelect(r.id()) }
			states = append(states, state{group + " " + r.id(), to}, state{group + " " + r.id() + ", typing", func(h *harness, path string) {
				if to(h, path); r.kind != rowChange && r.kind != rowReset { // enter there is the button itself
					h.press("enter")
				}
				if h.m.settingsPage.typing() {
					typeText(h, "zz")
				}
			}})
		}
	}
	setup := func(h *harness, path string) {
		home := t.TempDir()
		h.m.computer = setupfile.Computer{ConfigDir: filepath.Dir(path), StateDir: t.TempDir(), Home: home, OS: "linux", Version: "v1",
			Program: func(string) bool { return true }, Plugin: func(string) bool { return true }, Declared: h.m.declared, Now: time.Now}
		putFile(t, filepath.Join(home, "s.json"), aSetup)
		h.palettePick("load a setup")
		typeText(h, "~/s.json")
		h.press("enter")
	}
	states = append(states,
		state{"a setup", setup},
		state{"a setup read", func(h *harness, path string) { setup(h, path); h.press("end") }},
		state{"a setup to undo", func(h *harness, path string) {
			setup(h, path)
			h.press("end", "y")
			h.palettePick("undo the last setup")
		}},
		state{"a theme's colours", func(h *harness, _ string) { h.m.openThemes(); h.toTheme("nord"); h.press("c", "down", "right") }},
		state{"a broken theme", func(h *harness, path string) {
			writeTheme(t, path, "bad", "{")
			h.m.reloadSettings(false)
			h.m.openThemes()
			h.update(nil)
			h.toTheme("bad")
		}},
		state{"a taken key", func(h *harness, _ string) { h.m.placeGoToItem("keys", string(keys.Forum)); h.press("right", "t") }},
		state{"the palette", func(h *harness, _ string) { h.paletteType("motion") }},
		state{"the palette on token use", func(h *harness, _ string) { h.paletteType("token use") }},
	)
	// what is all that a press could change that matters, but for what's in the
	// files, which an arrow is there to.
	typed := func(h *harness) string {
		p, out := h.m.settingsPage, ""
		if p != nil && p.typing() {
			out = "typed " + p.typed()
		}
		if s := h.m.setupUp(); s != nil {
			out += fmt.Sprint(" setup done ", s.done)
		}
		if c := h.m.themes; c != nil {
			out += fmt.Sprint(" theme ", c.deleting, c.edit != nil)
		}
		return out
	}
	did := func(h *harness, path string) string {
		var asked []string
		for _, r := range h.srv.take() {
			if r.Type != protocol.TypeShow {
				asked = append(asked, string(r.Type))
			}
		}
		return fmt.Sprint(filesIn(t, path), " open ", h.m.placeShowing(), h.m.paletteUp(), " server ", asked)
	}
	seen, presses, on := map[string]bool{}, 0, ""
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("a press on %s: %v\n%s", on, r, debug.Stack())
		}
	}()
	for _, s := range states {
		h, path, pass := open(t, s)
		fresh := h.plain()
		type spot struct {
			word string
			x, y int
		}
		var spots []spot // all of them before any press, which can change what's there
		for y, line := range strings.Split(fresh, "\n") {
			for _, at := range drawnWords.FindAllStringIndex(line, -1) {
				word := line[at[0]:at[1]]
				x := ansi.StringWidth(line[:at[0]])
				if strings.Trim(word, "─╭╮╰╯━▎ ") == "" {
					continue
				}
				if ansi.StringWidth(word) > 1 {
					x++
				}
				about := word
				if h.m.settingAt(x, y) != "" {
					about = "a row of the list"
					if word == "‹" || word == "›" {
						about += word
					}
				}
				id := fmt.Sprint(about, " ", typed(h) != "", h.m.askedInSettings() != "")
				if h.m.placeShowing() {
					if in, room := h.m.openScope().Inner(h.m), h.m.placeLayout().editor(h.m); within(room, x-in.X, y-in.Y) {
						id += fmt.Sprintf(" %T %v", h.m.editorNow(), h.m.rowNow().kind) // each kind of setting's own buttons
					}
				}
				if !seen[id] {
					seen[id] = true
					spots = append(spots, spot{word, x, y})
				}
			}
		}
		for _, at := range spots {
			word, x, y := at.word, at.x, at.y
			presses++
			if h.plain() != fresh { // most of the words do nothing, and leave it as it was
				h, path, pass = open(t, s)
			}
			pass(time.Minute)
			h.srv.take()
			before := typed(h)
			on = fmt.Sprintf("%s: %q at %d, %d", s.name, word, x, y)
			h.clicked(x, y)
			did(h, path)
			was, wasTyped, asked := did(h, path), typed(h), h.m.askedInSettings()
			pass(time.Millisecond)
			h.clickedAgain(x, y)
			now, nowTyped := did(h, path), typed(h)
			if now == was && nowTyped == wasTyped && h.m.askedInSettings() == asked {
				continue
			}
			counts := (word == "‹" || word == "›" || strings.HasPrefix(word, "⚙")) && nowTyped == wasTyped && wasTyped == before
			reads := (word == "Read on" || word == "⇟ see the rest first" || strings.HasSuffix(word, " more")) && now == was && nowTyped == wasTyped
			if !counts && !reads {
				t.Errorf("%s: the second press on %q at %d, %d did something: %s, %s, asked %q, then %s, %s, asked %q",
					s.name, word, x, y, wasTyped, was, asked, nowTyped, now, h.m.askedInSettings())
			}
		}
	}
	if presses < 200 {
		t.Errorf("only %d buttons were pressed", presses)
	}
	t.Logf("%d buttons in %d places", presses, len(states))
}

// A drag isn't the first half of a double click: the same one again counts. A
// hand that slips with the button down still is.
func TestTwoQuickDragsBothCount(t *testing.T) {
	h, _ := settingsPageHarness(t, `{"wheelLines":5}`)
	wide(h)
	slowClock(h)
	goToRow(t, h, "Mouse wheel speed")
	x, y := wordCell(t, h, "Use default")
	for name, tc := range map[string]struct {
		dx, dy int
		still  bool
	}{"a drag along": {9, 0, false}, "a drag down": {0, 3, false}, "a slip": {2, 1, true}, "none": {0, 0, true}} {
		h.m.pressed = lastPress{}
		h.m.changedUnder(click(x, y))
		h.update(drag(x+tc.dx, y+tc.dy))
		if got := h.m.changedUnder(click(x, y)); got != tc.still {
			t.Errorf("after %s, the next press does nothing: %v", name, got)
		}
	}
	// And after a drag too, a press doesn't answer a question it brought up.
	h.m.pressed = lastPress{at: h.m.now(), x: x, y: y, drag: true}
	h.m.settingsPage.leaving, h.m.settingsPage.leavingFor = true, "find"
	if !h.m.changedUnder(click(x, y)) {
		t.Error("a press after a drag answered a question")
	}
}

// Enter twice on every row does nothing the second time, but on one where the
// first changed the setting itself.
func TestEnterTwiceOnEveryRow(t *testing.T) {
	seenModels(t)
	open := func() (*harness, string) {
		h, path := settingsPageHarness(t, `{"vim":false,"wheelLines":5,"motion":"off","keys":{"forum":"prefix u","no-such-action":"prefix j"},
			"standingProjects":[{"name":"Ops"},{"name":"Lab"}],"plugins":{"gone":{"first":"x","second":"y"},"odd":["made up"]}}`)
		wide(h)
		havePlugins(h)
		slowClock(h)
		return h, path
	}
	h, _ := open()
	rows := 0
	for _, group := range h.m.settingsPage.groups() {
		h.m.placeGroup(group)
		var ids []string
		for _, l := range h.m.settingsPage.list {
			if l.row >= 0 {
				ids = append(ids, h.m.settingsPage.rows[l.row].id())
			}
		}
		for _, id := range ids {
			h, path := open()
			h.m.placeGroup(group)
			h.m.placeSelect(id)
			before := filesIn(t, path)
			h.press("enter")
			if !maps.Equal(before, filesIn(t, path)) {
				continue
			}
			rows++
			if h.update(key("enter")); !maps.Equal(before, filesIn(t, path)) {
				t.Errorf("%s, %s: the second enter left\n%v", group, id, filesIn(t, path))
			}
		}
	}
	if rows < 50 {
		t.Errorf("only %d rows", rows)
	}
}

// The second press of a double click that goes on along the line, or after a
// smear, doesn't do to the next thing what the first did to this one.
func TestAQuickPressAlongTheLineIsntForTheNextThing(t *testing.T) {
	for name, tc := range map[string]struct {
		text, row, on, key, want string
	}{
		"a project":                   {`{"standingProjects":[{"name":"Ops"},{"name":"Lab"},{"name":"Den"}]}`, "Lab", "Remove it", "standingProjects", `[{"name":"Ops"},{"name":"Den"}]`},
		"one of two of the same name": {`{"standingProjects":[{"name":"Lab"},{"name":"Lab"}]}`, "Lab", "Remove it", "standingProjects", `[{"name":"Lab"}]`},
		"one of two with none":        {`{"standingProjects":[{"prompt":"a"},{"prompt":"b"}]}`, "One with no name", "Remove it", "standingProjects", `[{"prompt":"b"}]`},
		"a value":                     {`{"plugins":{"gone":{"first":"x","second":"y","third":"z"}}}`, "second", "Take it out", "plugins", `{"gone":{"first":"x","third":"z"}}`},
	} {
		h, path := settingsPageHarness(t, tc.text)
		wide(h)
		pass := slowClock(h)
		goToRow(t, h, tc.row)
		h.press("enter")
		pass(time.Second)
		x, y := wordCell(t, h, tc.on)
		h.clicked(x, y)
		h.clickedAgain(x+4, y)
		h.m.pressed.drag = true
		h.clickedAgain(x, y)
		if got := strings.Join(strings.Fields(fileValue(t, path, tc.key)), ""); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
	h, path := settingsPageHarness(t, `{"wheelLines":2,"motion":"off"}`)
	wide(h)
	pass := slowClock(h)
	goToRow(t, h, "Mouse wheel speed")
	h.press("right")
	goToRow(t, h, "Animation")
	h.press("left")
	pass(time.Second)
	x, y := wordCell(t, h, " Undo ")
	h.clicked(x, y)
	h.clickedAgain(x+3, y)
	for i := range 160 { // wherever its words are now
		h.clickedAgain(i, y)
	}
	if fileValue(t, path, "wheelLines") != "3" {
		t.Error("the change before was undone too")
	}

	h, path, home := setupHarness(t, `{}`)
	h.resize(80, 20)
	pass = slowClock(h)
	putFile(t, filepath.Join(home, "s.json"), aSetup)
	h.palettePick("load a setup")
	typeText(h, "~/s.json")
	h.press("enter")
	for e := h.m.setupUp(); !e.seen; {
		x, y = wordCell(t, h, "Read on")
		pass(time.Second)
		h.clicked(x, y)
	}
	h.m.pressed.drag = true
	if h.clickedAgain(x, y); fileValue(t, path, "motion") != "" {
		t.Error("the second press, after a smear, loaded the setup")
	}
}

// The palette can be up before Settings ever has been, with a row that says
// undo in its name.
func TestAPressOnUndoInThePaletteBeforeSettings(t *testing.T) {
	tabs := slices.Clone(threeTabs)
	tabs[2].Name = "Undo the import"
	h := start(t, testSettings(t), 120, 30, tabs)
	h.press("ctrl+alt+p")
	if h.m.settingsPage != nil || !h.m.paletteUp() {
		t.Fatal("Settings is there already, or the palette isn't up, so this tests nothing")
	}
	x, y := wordCell(t, h, "Undo the import")
	h.clicked(x, y)
}

// A click and then enter, or enter and then a click, is as quick as two of
// either: the second doesn't answer what the first brought up.
func TestAClickAndEnterDontAnswerEachOther(t *testing.T) {
	const text = `{"standingProjects":[{"name":"Ops","prompt":"the password: made-up-1"},{"name":"Lab"}]}`
	for name, second := range map[string]func(h *harness, x, y int){
		"click, enter": func(h *harness, x, y int) { h.clicked(x, y); h.update(key("enter")) },
		"click, enter held": func(h *harness, x, y int) {
			h.clicked(x, y)
			for range 5 {
				h.update(key("enter"))
			}
		},
		"enter, click": func(h *harness, x, y int) {
			h.press("tab", "tab", "tab", "tab", "tab", "tab", "enter")
			if !h.m.editorNow().(*standingEditor).sure {
				t.Fatalf("enter didn't bring the question up:\n%s", h.plain())
			}
			h.clickedAgain(x, y)
		},
	} {
		h, path := settingsPageHarness(t, text)
		wide(h)
		pass := slowClock(h)
		goToRow(t, h, "Lab")
		h.press("enter")
		pass(time.Second)
		x, y := wordCell(t, h, "Remove it")
		second(h, x, y)
		e, ok := h.m.editorNow().(*standingEditor)
		if !ok || !e.sure || !strings.Contains(fileValue(t, path, "standingProjects"), "Lab") {
			t.Errorf("%s: it's gone, or doesn't ask:\n%s", name, h.plain())
			continue
		}
		pass(time.Second)
		if h.update(key("enter")); strings.Contains(fileValue(t, path, "standingProjects"), "Lab") {
			t.Errorf("%s: a later enter didn't remove it", name)
		}
	}
}

// The palette closes as an action in it asks something, and the second press of
// a double click doesn't answer that either, wherever on it that lands.
func TestADoubleClickInThePaletteDoesntAnswerWhatItAsks(t *testing.T) {
	h, _ := settingsPageHarness(t, `{}`)
	wide(h)
	pass := slowClock(h)
	said := false
	h.clicked(1, 1)
	h.m.ask("Close Ops?", "It's working.", "close", "keep it", func() tea.Cmd { said = true; return nil })
	pass(doubleClick - time.Millisecond) // past when its keys work
	x, y := wordCell(t, h, "y close")
	h.clickedAgain(x, y)
	pass(doubleClick - time.Millisecond)
	if h.clickedAgain(x, y); said || h.m.mode != modeConfirm {
		t.Fatal("a quick press answered it")
	}
	pass(time.Second)
	if h.clicked(x, y); !said {
		t.Error("a later press didn't answer it")
	}
}
