package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// putBack undoes what a window's settings change for the whole program.
func putBack(t *testing.T) {
	t.Cleanup(func() {
		timetext.Use("24h")
		wheelstep.Use(nil)
	})
}

// A key after the prefix that the settings change works while the window is
// open, and the menu, help, the palette and the hints show it.
func TestAChangedPrefixKeyShowsEverywhere(t *testing.T) {
	putBack(t)
	h := menuWindow(t, 200, 50, "", builtinsOn(t))
	if menu := strings.Join(popupLines(t, h), "\n"); !strings.Contains(menu, "?  ") && !strings.Contains(menu, "? ,") {
		t.Fatalf("the menu to start with:\n%s", menu)
	}
	h.press("esc")
	s := h.m.set
	s.Keys = map[string]string{"forum": "prefix F", "go-to-needs-you": "prefix M", "help": "prefix h", "improvements.show": "prefix E"}
	h.m.applySettings(s)
	h.press("ctrl+b")
	menu := strings.Join(popupLines(t, h), "\n")
	for _, want := range []string{"F  ", "M G", "h ,", "E  "} {
		if !strings.Contains(menu, want) {
			t.Errorf("the menu hasn't %q:\n%s", want, menu)
		}
	}
	h.press("esc")

	help := map[string]string{}
	for _, r := range helpKeyLines(h.m.keymap, h.m.plugins.Commands, true) {
		if !r.Heading {
			help[r.What] = r.Keys
		}
	}
	if help["forum"] != "F" || help["its forum (again: back)"] != "ctrl+b F" {
		t.Errorf("help has %q and %q", help["forum"], help["its forum (again: back)"])
	}
	if got := h.m.rowKey(keys.Forum); got != "^b F" {
		t.Errorf("a row's hint is %q", got)
	}
	if got := h.m.keymap.PluginKeys("improvements.show"); !slices.Contains(got, "ctrl+b E") || slices.Contains(got, "ctrl+b I") {
		t.Errorf("Improvements has %v", got)
	}
	h.press("ctrl+b", "f")
	if !strings.Contains(h.m.notice, "does nothing") {
		t.Errorf("prefix f still does something: %q", h.m.notice)
	}
	h.press("ctrl+b", "h")
	if !h.m.helpUp() {
		t.Error("prefix h didn't open help")
	}
	s.Keys["board"] = "prefix D"
	h.m.applySettings(s)
	if page := strings.Join(h.m.helpLines().lines, "\n"); !strings.Contains(ansi.Strip(page), "ctrl+b D") {
		t.Error("help left open has the old keys")
	}
	h.press("ctrl+b", "h")
	if h.m.helpUp() {
		t.Error("prefix h again didn't close it")
	}
}

func TestAnEmptyWindowNamesTheKeysSet(t *testing.T) {
	putBack(t)
	h := start(t, testSettings(t), 120, 30, nil)
	if got := h.m.noTabsText(); got != "No tabs. Ctrl+t for a new tab, ctrl+b c for Claude, or ctrl+b C for another agent." {
		t.Errorf("%q", got)
	}
	s := h.m.set
	s.Keys = map[string]string{"new-tab": "ctrl+n", "new-claude-tab": "prefix C"}
	h.m.applySettings(s)
	if got := h.m.noTabsText(); got != "No tabs. Ctrl+n for a new tab, ctrl+b C for Claude, or the palette for another agent." {
		t.Errorf("%q", got)
	}
}

func TestTheClockSettingChangesTheTimes(t *testing.T) {
	putBack(t)
	h := start(t, testSettings(t), 120, 30, lookTabs)
	now := time.Date(2026, 1, 14, 15, 30, 0, 0, time.UTC)
	h.m.now = func() time.Time { return now }
	at := time.Date(2026, 1, 14, 15, 4, 0, 0, time.UTC)
	check := func(want, before string) {
		t.Helper()
		if got := h.m.noteWhen(at.UnixMilli()); got != want {
			t.Errorf("%q, want %q", got, want)
		}
		if got := clockTime(at.AddDate(0, 0, -12).Unix(), now); got != before {
			t.Errorf("%q, want %q", got, before)
		}
	}
	check("15:04", "2 Jan 15:04")
	s := h.m.set
	s.Clock = "12h"
	h.m.applySettings(s)
	check("3:04pm", "2 Jan 3:04pm")
	s.Clock = "24h"
	h.m.applySettings(s)
	check("15:04", "2 Jan 15:04")
}

func TestTheWheelScrollsAsFarAsSet(t *testing.T) {
	putBack(t)
	h := start(t, testSettings(t), 200, 20, lookTabs)
	h.press("ctrl+alt+p")
	turn := func() int {
		was := h.m.palette.top
		h.update(tea.MouseWheelMsg{X: 100, Y: 10, Button: tea.MouseWheelDown})
		return h.m.palette.top - was
	}
	if got := turn(); got != 3 {
		t.Fatalf("it scrolled %d to start with", got)
	}
	s := h.m.set
	s.WheelLines = 5
	h.m.applySettings(s)
	if got := turn(); got != 5 {
		t.Errorf("it scrolled %d with 5 set", got)
	}
}

// The columns take their new width at once, the session is told its new
// size, and every row fits, at any width of the window.
func TestColumnsAsWideAsSet(t *testing.T) {
	putBack(t)
	h := start(t, testSettings(t), 250, 40, nil)
	h.tabs(s01Projects(), s01Tabs(), "l1")
	s := h.m.set
	s.Column1Width, s.Column2Width = layout.Col1Most, layout.Col2Most
	h.m.applySettings(s)
	if a, _ := h.m.blockRect(BlockProjects); a.W != 60 {
		t.Errorf("column 1 is %d", a.W)
	}
	if b, _ := h.m.blockRect(BlockList); b.W != 80 {
		t.Errorf("column 2 is %d", b.W)
	}
	h.m.zoomed = false
	for _, w := range []int{layout.FullFrom, layout.FullFrom - 1, layout.StripFrom, layout.RailFrom, 60, 200} {
		h.update(tea.WindowSizeMsg{Width: w, Height: 24})
		if tabW, _ := h.m.tabArea(); tabW < min(80, w-2) {
			t.Errorf("%d wide: the session has %d", w, tabW)
		}
		for i, l := range strings.Split(h.m.View().Content, "\n") {
			if got := ansi.StringWidth(l); got > w {
				t.Errorf("%d wide: line %d is %d", w, i, got)
			}
		}
	}
}

// Column 2's folds are there in the next window, and those of a project that
// has gone aren't kept.
func TestCol2FoldsAreKept(t *testing.T) {
	state := filepath.Join(t.TempDir(), "app.json")
	s := testSettings(t)
	h := startWith(t, Options{Settings: s, AppState: state}, 200, 50, nil)
	h.tabs(s01Projects(), s01Tabs(), "l1")
	h.m.shell.list.fold(h.m, "sessions")
	key := foldKey(h.m, "sessions")
	if st := loadAppState(state); !slices.Equal(st.Col2Folded, []string{key}) {
		t.Fatalf("app.json folds %v, want %s", st.Col2Folded, key)
	}
	again := startWith(t, Options{Settings: s, AppState: state}, 200, 50, nil)
	again.tabs(s01Projects(), s01Tabs(), "l1")
	if !again.m.shell.list.folded[key] {
		t.Error("a new window doesn't remember the fold")
	}
	again.m.shell.list.folded["project:gone/sessions"] = true
	again.m.shell.list.fold(again.m, "sessions")
	if st := loadAppState(state); len(st.Col2Folded) != 0 {
		t.Errorf("app.json still folds %v", st.Col2Folded)
	}
}

// With no key for help the hints leave it out, rather than show it blank.
func TestHintsLeaveOutWhatHasNoKey(t *testing.T) {
	putBack(t)
	h := start(t, testSettings(t), 200, 40, lookTabs)
	s := h.m.set
	s.Keys = map[string]string{"help": "", "zoom": "prefix ?"}
	h.m.applySettings(s)
	for _, x := range h.m.terminalHints() {
		if x.Key == "" {
			t.Errorf("a blank key for %q", x.Label)
		}
	}
	if got := ansi.Strip(h.m.footRow(40)); strings.Contains(got, "help") {
		t.Errorf("column 1's foot is %q", got)
	}
}

// Two plugins after one key is said in the window.
func TestAPluginsKeyAnotherPluginHasIsSaid(t *testing.T) {
	putBack(t)
	s := testSettings(t)
	s.Keys = map[string]string{"notes.line": "prefix I"}
	h := start(t, s, 200, 40, lookTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: builtinsOn(t)})
	if !strings.Contains(h.m.notice, "notes.line can't have prefix I: improvements.show has it") {
		t.Errorf("the notice is %q", h.m.notice)
	}
}

// Two windows' folds in column 2 are both kept.
func TestTwoWindowsFoldColumn2(t *testing.T) {
	state := filepath.Join(t.TempDir(), "app.json")
	open := func() *harness {
		h := startWith(t, Options{Settings: testSettings(t), AppState: state}, 200, 50, nil)
		h.tabs(s01Projects(), s01Tabs(), "l1")
		return h
	}
	one, two := open(), open()
	one.m.shell.list.fold(one.m, "sessions")
	two.m.shell.list.fold(two.m, "elsewhere")
	if st := loadAppState(state); len(st.Col2Folded) != 2 {
		t.Errorf("app.json folds %v", st.Col2Folded)
	}
}

// Every pane of a split scrolls as far as is set, whichever has the keys, and
// a program that takes the wheel itself is still sent each notch.
func TestTheWheelScrollsEachPaneAsFarAsSet(t *testing.T) {
	putBack(t)
	r := readTwo(t, "off")
	s := r.m.set
	s.WheelLines = 7
	r.m.applySettings(s)
	for _, keysIn := range []string{"a", "b"} {
		r.m.SelectTab(keysIn)
		r.settle()
		for _, over := range []string{"a", "b"} {
			r.wheelOver(over, true, 2)
			r.wantTop("wheeled back with the keys in "+keysIn, over, liveTop-14)
			r.wheelOver(over, false, 1)
			r.wantTop("and forward", over, liveTop-7)
			r.wheelOver(over, false, 1)
			r.wantTop("and to the end", over, liveTop)
		}
	}
	r.takes["a"] = true
	r.print("a", 1)
	r.srv.take()
	r.wheelOver("a", true, 2)
	r.wantSent("two notches over a, whose program takes them", "wheel:a", "wheel:a")
}

// Each thing wrong with a command's keys is said, and by who has them here.
func TestEveryProblemOfAPluginsKeysIsSaid(t *testing.T) {
	putBack(t)
	h := start(t, testSettings(t), 200, 40, lookTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: builtinsOn(t)})
	s := h.m.set
	s.Keys = map[string]string{"notes.line": "alt+1 prefix I", "new-tab": "alt+1", "improvements.show": "prefix @", "links.show": "prefix @"}
	h.m.applySettings(s)
	var said []string
	for _, p := range h.m.problemsIn(h.m.set) {
		said = append(said, p.Text)
	}
	all := strings.Join(said, "\n")
	if !strings.Contains(all, "notes.line can't have alt+1: new-tab has it") {
		t.Errorf("problems:\n%s", all)
	}
	if n := strings.Count(all, "prefix @"); n != 1 {
		t.Errorf("prefix @ is spoken of %d times:\n%s", n, all)
	}
	s.Keys = map[string]string{"notes.line": "alt+1 prefix f", "new-tab": "alt+1"}
	h.m.applySettings(s)
	if n := len(h.m.problemsIn(h.m.set)); n != 2 {
		t.Errorf("%d problems for two keys that can't be had", n)
	}
}
