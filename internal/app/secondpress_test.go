package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/paths"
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
	x, y = wordCell(t, h, text)
	h.clicked(x, y)
	for range 3 {
		pass(doubleClick - time.Millisecond)
		h.clicked(x, y)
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
		h.clicked(x, y)
		if fileValue(t, path, "motion") != "" {
			t.Fatal("the second of a double click loaded it")
		}
		pass(doubleClick)
		h.clicked(x, y)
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
			h.clicked(x, y)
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
	h.clicked(x, y)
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
		h.press("esc", "esc")
	}
	h.paletteType("motion")
	quickly(t, h, pass, "motion")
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
	h.clicked(x, y)
	if h.m.themes.edit != nil {
		t.Error("a click later didn't drop them")
	}
}

// Enter that's pressed twice or held down only lists a setting's choices.
func TestEnterTwiceOnlyListsASettingsChoices(t *testing.T) {
	h, _ := themeHarness(t, `{"motion":"off"}`)
	pass := slowClock(h)
	res := h.paletteType("motion")
	h.m.palette.sel = slices.IndexFunc(res, func(it palItem) bool { return it.kind == palSetting })
	h.press("enter")
	for range 5 {
		pass(doubleClick - time.Millisecond)
		h.press("enter")
	}
	if h.m.palette == nil || h.m.palette.choosing == nil {
		t.Fatal("a held enter picked one")
	}
	h.press("down", "enter") // as quick, but somebody moved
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
		h.clicked(x, y)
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
