package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	_ "github.com/AaronMachin/inout/internal/builtin/improvements"
	_ "github.com/AaronMachin/inout/internal/builtin/links"
	_ "github.com/AaronMachin/inout/internal/builtin/notes"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// builtinsOn is the plugins message with every built-in on, from their
// manifests.
func builtinsOn(t *testing.T) *protocol.PluginsInfo {
	t.Helper()
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	info := &protocol.PluginsInfo{}
	for _, b := range plugin.Builtins() {
		m, err := plugin.BuiltinManifest(b)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range m.Commands {
			info.Commands = append(info.Commands, protocol.PluginCommand{ID: c.ID, Title: c.Title, When: c.When,
				Space: c.Space, List: c.List, Plugin: m.ID, PluginName: m.Name, Builtin: true})
		}
		for _, k := range m.Keys {
			info.Keys = append(info.Keys, protocol.PluginKey{Key: k.Key, Command: k.Command, When: k.When, Group: k.Group, Label: k.Label})
		}
	}
	if len(info.Keys) < 5 {
		t.Fatalf("the built-ins have only %d keys", len(info.Keys))
	}
	return info
}

// menuWindow is a w by h window with info's plugins and the prefix pressed.
func menuWindow(t *testing.T, w, h int, corner string, info *protocol.PluginsInfo) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	if corner != "" {
		s.KeyPopup.Corner = corner
	}
	win := start(t, s, w, h, lookTabs)
	win.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	win.press("ctrl+b")
	return win
}

// popupLines is the text inside the popup's border, as it is on screen.
func popupLines(t *testing.T, h *harness) []string {
	t.Helper()
	x, y, w, ht := h.m.popupRect()
	if bar := h.m.shellLayout().Bar.Y; x < 0 || y < 0 || x+w > h.m.w || y+ht > bar {
		t.Fatalf("the popup is outside the window above the bar: x=%d y=%d w=%d h=%d, bar %d", x, y, w, ht, bar)
	}
	var out []string
	for _, l := range strings.Split(h.plain(), "\n")[y+1 : y+ht-1] {
		out = append(out, strings.TrimSpace(ansi.Cut(l, x+1, x+w-1)))
	}
	return out
}

// hasItem reports whether a line of the popup has its keys then its label.
func hasItem(lines []string, it keys.MenuItem) bool {
	return slices.ContainsFunc(lines, func(l string) bool {
		_, rest, ok := strings.Cut(" "+l, " "+it.Shown+" ")
		for ok && !strings.HasPrefix(strings.TrimLeft(rest, " "), it.Label) {
			_, rest, ok = strings.Cut(rest, " "+it.Shown+" ")
		}
		return ok
	})
}

// Every line of Menu, with every built-in on and with a plugin beside them, at
// the two sizes A uses and the smallest a terminal opens at.
func TestPopupShowsTheWholeMenu(t *testing.T) {
	tally := builtinsOn(t)
	tally.Commands = append(tally.Commands, protocol.PluginCommand{ID: "tally.reset", Title: "Tally: Reset the count", Plugin: "tally", PluginName: "Tally"})
	tally.Keys = append(tally.Keys, protocol.PluginKey{Key: "prefix T", Command: "tally.reset"})
	decisions := builtinsOn(t)
	decisions.Commands = append(decisions.Commands, protocol.PluginCommand{ID: "decisions.all", Title: "Decisions: Show all", Plugin: "decisions", PluginName: "Decisions"})
	decisions.Keys = append(decisions.Keys, protocol.PluginKey{Key: "prefix D", Command: "decisions.all", Group: "Global", Label: "decisions"})
	for name, info := range map[string]*protocol.PluginsInfo{"built-ins": builtinsOn(t), "and another": tally, "and decisions": decisions} {
		for _, size := range [][2]int{{80, 24}, {100, 30}, {200, 50}} {
			for _, corner := range []string{"", "top-right"} {
				if corner != "" && size[0] < 200 {
					continue // its corners are inside the tab, which has less room
				}
				h := menuWindow(t, size[0], size[1], corner, info)
				lines := popupLines(t, h)
				inMenu := map[string]bool{h.m.keymap.Prefix(): true} // the last line has it
				for _, g := range h.m.keymap.Menu() {
					for _, it := range g.Items {
						for _, k := range it.Keys {
							inMenu[k] = true
						}
					}
				}
				for _, k := range h.m.keymap.PrefixKeys() {
					if !inMenu[k] {
						t.Errorf("%s: prefix %s works but isn't in the menu", name, k)
					}
				}
				for _, g := range h.m.keymap.Menu() {
					if !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, strings.ToUpper(string(g.Title))) }) {
						t.Errorf("%s %v %s: no %s heading", name, size, corner, g.Title)
					}
					for _, it := range g.Items {
						if !hasItem(lines, it) {
							t.Errorf("%s %v %s: %q %q isn't in the popup", name, size, corner, it.Shown, it.Label)
						}
					}
				}
				text := strings.Join(lines, "\n")
				if strings.Contains(text, "esc cancel") || strings.Contains(text, "has every key") {
					t.Errorf("%s %v %s:\n%s", name, size, corner, text)
				}
			}
		}
	}
}

// pressNames is every printable character and named key, with each mix of
// shift, ctrl and alt. Shift with a character is another character.
func pressNames() []string {
	var out []string
	mods := []string{"", "ctrl+", "alt+", "shift+", "ctrl+alt+", "ctrl+shift+", "alt+shift+", "ctrl+alt+shift+"}
	for c := '!'; c <= '~'; c++ {
		for _, mod := range mods {
			if mod != "shift+" && (mod == "" || c < 'A' || c > 'Z') {
				out = append(out, mod+string(c))
			}
		}
	}
	named := []string{}
	for k := range pressCodes {
		named = append(named, k)
	}
	for n := 1; n <= 12; n++ {
		named = append(named, "f"+strconv.Itoa(n))
	}
	slices.Sort(named)
	for _, k := range named {
		for _, mod := range mods {
			out = append(out, mod+k)
		}
	}
	return out
}

// A key that works after the prefix and isn't in the menu is a fault, wherever
// it's handled: so each key is pressed in a window, not looked up. One that's
// a direct key goes to the program, as the menu's last line says.
func TestNoKeyAfterThePrefixIsMissingFromTheMenu(t *testing.T) {
	var h *harness
	var clean string // the window before any key
	fresh := func() {
		h = menuWindow(t, 140, 40, "", builtinsOn(t)) // wide enough for the columns, which some keys change
		h.press("esc")
		h.srv.take()
		clean = h.m.View().Content
	}
	fresh()
	skip := map[string]bool{"esc": true} // the bar says it cancels
	for _, g := range h.m.keymap.Menu() {
		for _, it := range g.Items {
			for _, k := range it.Keys {
				skip[k] = true
			}
		}
	}
	skip["ctrl+space"] = true // the menu's space, with the prefix's ctrl still held
	// did is what k after the prefix did that shows without drawing.
	did := func(k string) string {
		h.press("ctrl+b")
		cmd := h.update(keyPress(k))
		if strings.Contains(h.m.notice, " does nothing. ") {
			h.m.notice = "" // saying so isn't doing something
		}
		_, direct := h.m.keymap.Direct(k)
		toProgram := direct || keys.CanonKey(k) == h.m.keymap.Prefix()
		for _, msg := range h.srv.take() {
			if !toProgram || msg.Type != protocol.TypeKey {
				return "sent " + string(msg.Type)
			}
		}
		switch {
		case cmd != nil:
			return "gave a command"
		case h.m.mode != modeTab || h.m.shell.float != nil || h.m.notice != "":
			return fmt.Sprintf("left mode %v, float %v, notice %q", h.m.mode, h.m.shell.float, h.m.notice)
		}
		return ""
	}
	drew := func() bool { return h.m.View().Content != clean }
	var pressed []string // since the window was last looked at: drawing it is slow
	look := func() {
		if drew() {
			for _, k := range pressed {
				fresh()
				if did(k); drew() {
					t.Errorf("prefix %s changes the window but isn't in the menu", k)
				}
			}
			fresh()
		}
		pressed = nil
	}
	for _, k := range pressNames() {
		if skip[k] {
			continue
		}
		if what := did(k); what != "" {
			t.Errorf("prefix %s %s but isn't in the menu", k, what)
			fresh()
			continue
		}
		if pressed = append(pressed, k); len(pressed) == 50 {
			look()
		}
	}
	look()
}

// The program's cursor doesn't show through the menu. It stays where the menu
// isn't over it, and until the menu is up.
func TestPopupHidesTheCursorUnderIt(t *testing.T) {
	for _, c := range []struct {
		delay, x, y int
		shows       bool
	}{{0, 2, 20, false}, {0, 60, 0, true}, {300, 2, 20, true}} {
		s := testSettings(t)
		s.KeyPopup.DelayMs = c.delay
		h := start(t, s, 120, 30, threeTabs)
		h.focusTab("a")
		h.fill(numbered(50), protocol.Cursor{X: c.x, Y: c.y})
		if h.m.cursor() == nil {
			t.Fatal("no cursor before the prefix")
		}
		h.press("ctrl+b")
		if got := h.m.View().Cursor != nil; got != c.shows {
			t.Errorf("the cursor at %d,%d with the menu %d ms away: shown %v, want %v", c.x, c.y, c.delay, got, c.shows)
		}
		h.press("esc")
		if h.m.cursor() == nil {
			t.Error("esc didn't bring the cursor back")
		}
	}
}

// The menu is as short as the width allows: side by side at 200x50, no taller
// than the tallest group, and sharing columns at 100x30.
func TestPopupIsAsShortAsTheWidthAllows(t *testing.T) {
	info := builtinsOn(t)
	h := menuWindow(t, 200, 50, "", info)
	tallest := 0
	for _, g := range h.m.keymap.Menu() {
		tallest = max(tallest, 1+len(g.Items)) // its title too
	}
	const frame = 2 + 2 // the borders, and the last line with the empty one over it
	if _, _, _, ht := h.m.popupRect(); ht > tallest+frame {
		t.Errorf("at 200x50 the popup is %d rows, want at most %d:\n%s", ht, tallest+frame, strings.Join(popupLines(t, h), "\n"))
	}
	h = menuWindow(t, 100, 30, "", info)
	lines := popupLines(t, h) // it's above the bar
	if last := lines[len(lines)-1]; strings.Contains(last, "has every key") {
		t.Errorf("at 100x30 the menu is cut:\n%s", strings.Join(lines, "\n"))
	}
}

// Only a group taller than the window goes on into the next column.
func TestPopupSplitsAGroupTallerThanTheWindow(t *testing.T) {
	h := menuWindow(t, 200, 18, "", builtinsOn(t))
	lines := popupLines(t, h)
	for _, g := range h.m.keymap.Menu() {
		for _, it := range g.Items {
			if !hasItem(lines, it) {
				t.Errorf("%q %q isn't in the popup:\n%s", it.Shown, it.Label, strings.Join(lines, "\n"))
			}
		}
	}
}

func TestPopupTooSmallSaysWhereTheRestIs(t *testing.T) {
	info := builtinsOn(t)
	for _, size := range [][2]int{{70, 24}, {80, 18}, {30, 30}, {24, 12}, {20, 6}} {
		h := menuWindow(t, size[0], size[1], "", info)
		lines := popupLines(t, h)
		if last := lines[len(lines)-1]; last != "? has every key" {
			t.Errorf("%v: the last line is %q", size, last)
		}
		if size[1] >= 12 && !hasItem(lines, keys.MenuItem{Shown: "space", Label: "main harness"}) {
			t.Errorf("%v: the menu's first line was cut:\n%s", size, strings.Join(lines, "\n"))
		}
	}
	// What's cut comes off the end: at 73x25 the first two columns are whole.
	lines := popupLines(t, menuWindow(t, 73, 25, "", info))
	for _, it := range []keys.MenuItem{{Shown: "I", Label: "improvements"}, {Shown: "S", Label: "project harness"}, {Shown: `\`, Label: "project float"}} {
		if !hasItem(lines, it) {
			t.Errorf("%q isn't in the popup:\n%s", it.Label, strings.Join(lines, "\n"))
		}
	}
}

func TestPopupSaysWhatGoesThrough(t *testing.T) {
	lines := popupLines(t, menuWindow(t, 100, 30, "", builtinsOn(t)))
	if last := lines[len(lines)-1]; last != "ctrl+b again sends ctrl+b to the program" {
		t.Errorf("the last line is %q", last)
	}
	s := testSettings(t)
	s.Prefix, s.KeyPopup.DelayMs = "ctrl+a", 0
	h := start(t, s, 100, 30, lookTabs)
	h.press("ctrl+a")
	if lines := popupLines(t, h); !strings.HasPrefix(lines[len(lines)-1], "ctrl+a again") {
		t.Errorf("with another prefix the last line is %q", lines[len(lines)-1])
	}
}

// When every key fits but that line doesn't, a shorter one says it: "? has
// every key" is only for a menu with rows cut.
func TestPopupShortensTheLastLineWhenNothingIsCut(t *testing.T) {
	h := menuWindow(t, 50, 60, "", builtinsOn(t))
	lines := popupLines(t, h)
	for _, g := range h.m.keymap.Menu() {
		for _, it := range g.Items {
			if !hasItem(lines, it) {
				t.Fatalf("%q was cut, so this isn't the case to test:\n%s", it.Label, strings.Join(lines, "\n"))
			}
		}
	}
	if last := lines[len(lines)-1]; last != "ctrl+b again sends ctrl+b to the program" {
		t.Errorf("the last line is %q", last)
	}
}

// A plugin's key goes in the group its manifest names, else Session for a
// built-in and Plugins for anyone else's, under its short label if it has one.
func TestPluginKeyGroups(t *testing.T) {
	info := &protocol.PluginsInfo{}
	for _, c := range []struct {
		key, group, label string
		builtin           bool
	}{
		{"1", "Global", "named", false}, {"2", "Tabs", "old name", false}, {"3", "", "", false},
		{"4", "Claude", "built-in", true}, {"5", "Project", "", true}, {"6", "", "", true},
	} {
		id := "p.c" + c.key
		info.Commands = append(info.Commands, protocol.PluginCommand{ID: id, Title: "P: Title " + c.key, Plugin: "p", PluginName: "P", Builtin: c.builtin})
		info.Keys = append(info.Keys, protocol.PluginKey{Key: "prefix f" + c.key, Command: id, Group: c.group, Label: c.label})
	}
	h := menuWindow(t, 100, 30, "", info)
	got := map[string]string{}
	for _, g := range h.m.keymap.Menu() {
		for _, it := range g.Items {
			got[it.Shown] = string(g.Title) + ": " + it.Label
		}
	}
	for k, want := range map[string]string{"f1": "Global: named", "f2": "Plugins: old name", "f3": "Plugins: Title 3",
		"f4": "Session: built-in", "f5": "Project: Title 5", "f6": "Session: Title 6"} {
		if got[k] != want {
			t.Errorf("%s is %q, want %q", k, got[k], want)
		}
	}
}

func TestLookPrefixMenu(t *testing.T) {
	for name, size := range map[string][2]int{"prefix-menu-80x24": {80, 24}, "prefix-menu-100x30": {100, 30}, "prefix-menu-200x50": {200, 50}} {
		h := menuWindow(t, size[0], size[1], "", builtinsOn(t))
		golden(t, h, name)
		x, y, _, ht := h.m.popupRect()
		wantCell(t, screenOfView(h), "the popup's corner", x, y, focusBorder, nil)
		if bar := h.m.shellLayout().Bar.Y; x != 0 || y+ht != bar {
			t.Errorf("the popup's bottom border is on row %d, want %d (x=%d)", y+ht-1, bar-1, x)
		}
		rows := strings.Split(h.plain(), "\n")
		if got := strings.TrimSpace(rows[len(rows)-1]); !strings.HasPrefix(got, "prefix › waiting for a key · esc cancel") {
			t.Errorf("the bottom bar reads %q", got)
		}
	}
}
