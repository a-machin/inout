package app

// These tests are about the palette and help staying up, and the keys they
// take, as the window moves under them (staysUp). floatmove_test.go is the
// floats that close.

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A float closed after the server moved the window goes back to where the
// window is now, not the tab the float was opened over.
func TestFloatEscAfterServerGoto(t *testing.T) {
	for _, open := range []string{"ctrl+alt+p", "ctrl+shift+?"} {
		h := start(t, noVim(t), 200, 50, threeTabs)
		h.press(open)
		if h.m.OpenFloatNow() == nil {
			t.Fatalf("%s opened no float", open)
		}
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "c", Focused: "c"})
		h.press("esc")
		if h.m.OpenFloatNow() != nil || h.m.focused != "c" {
			t.Fatalf("%s: esc after the server's goto: float %v, on %q, want none on c", open, h.m.OpenFloatNow(), h.m.focused)
		}
	}
}

// A float up while a new tab arrives (ctrl+t, then a float before the tab
// comes) closes onto the new tab.
func TestFloatEscAfterNewTabArrives(t *testing.T) {
	h := start(t, noVim(t), 200, 50, threeTabs)
	h.press("ctrl+t", "ctrl+alt+p")
	if !h.m.paletteUp() || len(h.m.newAsks) != 1 {
		t.Fatalf("palette up %v, pending %d", h.m.paletteUp(), len(h.m.newAsks))
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(append([]protocol.TabInfo(nil), threeTabs...),
		protocol.TabInfo{ID: "n", Name: "new", Kind: "shell", Order: 3})})
	if h.m.focused != "n" {
		t.Fatalf("the new tab didn't take focus: %q", h.m.focused)
	}
	h.press("esc")
	if h.m.OpenFloatNow() != nil || h.m.focused != "n" {
		t.Fatalf("esc after the new tab: float %v, on %q, want none on n", h.m.OpenFloatNow(), h.m.focused)
	}
}

// A palette action runs on the tab the window is on now.
func TestPaletteActionAfterServerGoto(t *testing.T) {
	h := start(t, noVim(t), 200, 50, threeTabs)
	h.press("ctrl+alt+p")
	typeText(h, "close tab")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "c", Focused: "c"})
	h.press("enter", "y")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "c" {
		t.Fatalf("close sent for %q, want c", c.Tab)
	}
}

// A float closed with no move goes back to the tab it was opened over.
func TestFloatEscWithNoMoveGoesBack(t *testing.T) {
	h := start(t, noVim(t), 200, 50, threeTabs)
	h.press("ctrl+alt+p", "esc")
	if h.m.OpenFloatNow() != nil || h.m.focused != "a" {
		t.Fatalf("float %v, on %q, want none on a", h.m.OpenFloatNow(), h.m.focused)
	}
}

// Help's bar hints fit with esc's whole, with vim on or off, at the widths
// the window is used at.
func TestHelpBarHintsShowEsc(t *testing.T) {
	for _, vim := range []bool{true, false} {
		for _, w := range []int{160, 200, 240} {
			s := testSettings(t)
			s.Vim = vim
			h := start(t, s, w, 50, lookTabs)
			h.press("ctrl+shift+?")
			rows := strings.Split(h.plain(), "\n")
			if bar := rows[len(rows)-1]; !strings.Contains(bar, "esc close") {
				t.Errorf("vim %v, %d columns: the bar doesn't end esc's hint whole: %q", vim, w, bar[:min(len(bar), 90)])
			}
		}
	}
}

// closeFloatsWithEsc presses esc until no float is up.
func closeFloatsWithEsc(t *testing.T, h *harness) {
	t.Helper()
	for i := 0; h.m.OpenFloatNow() != nil; i++ {
		if i > 3 {
			t.Fatal("esc doesn't close the float")
		}
		h.press("esc")
	}
}

// A plugin's pop-up waits while the palette or help is up, as it would
// take the keys being typed, and comes up once it closes.
func TestPluginPopupWaitsForAFloat(t *testing.T) {
	for _, open := range []string{"ctrl+alt+p", "ctrl+shift+?"} {
		h, _ := popupHarness(t)
		h.press(open)
		h.server(popupMessage("d", "p1", true))
		if h.m.mode != modeTab {
			t.Fatalf("%s: the pop-up came up over the float: mode %v", open, h.m.mode)
		}
		closeFloatsWithEsc(t, h)
		if h.m.mode != modePluginPopup {
			t.Fatalf("%s: the pop-up didn't come up once the float closed: mode %v", open, h.m.mode)
		}
	}
}

// A plugin's input waits the same way.
func TestPluginInputWaitsForAFloat(t *testing.T) {
	for _, open := range []string{"ctrl+alt+p", "ctrl+shift+?"} {
		h := inputHarness(t, false)
		h.press(open)
		h.server(inputMessage("a", "i1", "x"))
		if h.m.mode != modeTab {
			t.Fatalf("%s: the input came up over the float: mode %v", open, h.m.mode)
		}
		closeFloatsWithEsc(t, h)
		if h.m.mode != modePluginInput {
			t.Fatalf("%s: the input didn't come up once the float closed: mode %v", open, h.m.mode)
		}
	}
}

// Keys in help leave a scrolled back tab where it is.
func TestHelpLeavesAScrolledBackTabAlone(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+shift+?")
	h.m.scroll.on = true
	h.press("down")
	if !h.m.scroll.on {
		t.Fatal("a key in help sent the tab under it back to live")
	}
}

// Over a scrolled back tab the bottom bar has help's hints, not the
// scrolled back tab's.
func TestHelpHintsOverAScrolledBackTab(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+?")
	h.m.scroll.on = true
	if bar := strings.Split(h.plain(), "\n")[49]; !strings.HasPrefix(bar, "/ search · j/k scroll") {
		t.Fatalf("bar %q", bar)
	}
}

// Only a left press picks a row in the palette.
func TestPaletteIgnoresARightClick(t *testing.T) {
	h := palWindow(t, "dr", "dr5k")
	h.press("ctrl+alt+p")
	x, y := inPalette(t, h, "Expired sign-in prompt 1B")
	h.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
	h.follow(palTabs)
	if !h.m.paletteUp() || h.m.Selection().Tab == "sd1b" {
		t.Fatalf("a right click on a row acted: float %v, selection %+v", h.m.OpenFloatNow(), h.m.Selection())
	}
}

// The palette's prompt is always a blue colon, and "normal" shows in its
// title row only while the query is in vim's normal mode.
func TestPalettePromptAndNormalTag(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+alt+p")
	x, y, _, _ := h.m.paletteRect()
	wantCell(t, screenOfView(h), "the prompt", x+2, y+1, focusBorder, nil)
	if got := strings.Split(h.plain(), "\n")[y+1]; !strings.Contains(got, ":") || strings.Contains(got, "normal") {
		t.Fatalf("insert mode's title row: %q", got)
	}
	h.press("esc")
	if got := strings.Split(h.plain(), "\n")[y+1]; !strings.Contains(got, "normal │") {
		t.Fatalf("normal mode's title row has no tag: %q", got)
	}
}

// windowFloats are the keys that open the floats that stay up (staysUp),
// and their names.
var windowFloats = map[string]string{"ctrl+alt+p": "palette", "ctrl+shift+?": "help"}

// wantFloat checks which float is open, by name.
func wantFloat(t *testing.T, h *harness, when, name string) {
	t.Helper()
	if f := h.m.OpenFloatNow(); f == nil || f.Name() != name {
		t.Fatalf("%s: float %v, want %s", when, f, name)
	}
}

// The server takes the window to another project with the palette or help
// up: it waits for the server's tab like any float, sending no show, then
// stays up over that tab and closes onto it.
func TestPaletteAndHelpStayAsTheServerChangesProject(t *testing.T) {
	for open, name := range windowFloats {
		h := spaceWindow(t, "a1")
		h.press(open)
		h.srv.take()
		moveTo(h, "pb")
		wantShows(t, h, name+" at the list")
		wantFloat(t, h, "at the list", name)
		land(h, "b3")
		wantShows(t, h, name+" at the screen", "b3:b3")
		wantFloat(t, h, "at the screen", name)
		wantKeyTo(t, h, name+" still up", "")
		closeFloatsWithEsc(t, h)
		if h.m.focused != "b3" {
			t.Fatalf("%s closed onto %q, want b3", name, h.m.focused)
		}
		wantKeyTo(t, h, name+" closed", "b3")
	}
}

// Moved to a project with nothing in it, they stay up too, and close onto
// nothing: never the session that was there before.
func TestPaletteAndHelpStayOverAnEmptyProject(t *testing.T) {
	for open, name := range windowFloats {
		h := spaceWindow(t, "b1")
		h.press(open)
		moveTo(h, "pc")
		wantFloat(t, h, "over the empty project", name)
		h.srv.take()
		closeFloatsWithEsc(t, h)
		if at := h.m.Selection(); at.Project != "pc" || at.Tab != "" {
			t.Fatalf("%s closed onto %+v, want nothing open in pc", name, at)
		}
		wantNotPulledTo(t, h.srv.take())
		wantKeyTo(t, h, name+" closed", "")
	}
}

// A click on a toast, say, goes to its tab with help up: help closes onto
// that tab.
func TestHelpClosesOntoTheTabAWentTo(t *testing.T) {
	h := spaceWindow(t, "a1")
	h.press("ctrl+shift+?")
	h.m.focusAsInput("a2")
	wantFloat(t, h, "on a2", "help")
	h.press("esc")
	if h.m.OpenFloatNow() != nil || h.m.focused != "a2" {
		t.Fatalf("float %v on %q, want none on a2", h.m.OpenFloatNow(), h.m.focused)
	}
}

// They stay up over a reconnect and when the session under them ends.
func TestPaletteAndHelpStayOverAReconnectAndATabEnding(t *testing.T) {
	for open, name := range windowFloats {
		h := spaceWindow(t, "a1")
		h.press(open)
		srv := newFake()
		h.srv = srv
		h.update(reconnectedMsg{srv: srv})
		moveTo(h, "")
		moveTo(h, "pa")
		wantFloat(t, h, "after the reconnect", name)
		without(h, "a1")
		wantFloat(t, h, "with a1 gone", name)
		closeFloatsWithEsc(t, h)
		if h.m.focused != "a2" {
			t.Fatalf("%s closed onto %q, want a2", name, h.m.focused)
		}
	}
}

// Help opened from a harness closes it. The palette goes over it, so what's
// picked there follows the float's rules. Closing goes back to the session
// under them either way.
func TestPaletteAndHelpFromAHarness(t *testing.T) {
	for open, name := range windowFloats {
		h := spaceWindow(t, "a1")
		openHarness(t, h, "h", "ctrl+space")
		h.press(open)
		wantFloat(t, h, "from the harness", name)
		want := 0
		if h.m.paletteUp() {
			want = 1
		}
		if n := len(h.m.shell.under); n != want {
			t.Fatalf("%s is over %d floats, want %d", name, n, want)
		}
		if want == 1 {
			for h.m.paletteUp() { // vim's first esc leaves insert mode
				h.press("esc")
			}
			wantFloat(t, h, "with the palette closed", "global-float")
			h.press("ctrl+space")
		} else {
			closeFloatsWithEsc(t, h)
		}
		if h.m.OpenFloatNow() != nil || h.m.focused != "a1" {
			t.Fatalf("%s closed onto %q under %v, want a1 alone", name, h.m.focused, h.m.OpenFloatNow())
		}
		wantKeyTo(t, h, name+" closed", "a1")
	}
}

// Enter on a project's harness in the palette goes to it in the main area,
// another project's too, whatever column 1 has picked.
func TestPaletteOpensAnyProjectsHarness(t *testing.T) {
	for _, c := range []struct{ query, project, tab string }{
		{"decisions revamp harness", "dr", "drm"},
		{"sd616 harness", "sd", "sdm"},
	} {
		for _, everything := range []bool{false, true} {
			h := palWindow(t, "sd", "sd1c")
			if everything {
				h.m.SelectEverything()
			}
			h.press("ctrl+alt+p")
			typeText(h, c.query)
			h.press("enter")
			h.follow(palTabs)
			if h.m.palette != nil || h.m.OpenFloatNow() != nil {
				t.Fatalf("%q: %v is up", c.query, h.m.OpenFloatNow())
			}
			if s := h.m.Selection(); s != (Selection{Scope: ScopeProject, Project: c.project, Tab: c.tab}) {
				t.Fatalf("%q went to %+v, want %s in %s", c.query, s, c.tab, c.project)
			}
			wantKeyTo(t, h, c.query, c.tab)
		}
	}
}

// With search up a harness opens over it and has the keys. Closing it goes
// back to search as it was.
func TestHarnessOverSearch(t *testing.T) {
	h := searchFrom(t, "5k1", BlockProjects)
	typeText(h, "dash")
	b := h.m.searching()
	ask := askedHarness(t, h, "ctrl+space")
	typeText(h, "x") // while it starts: held for it
	answerHarness(h, ask, "h")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"h"}) {
		t.Fatalf("the key typed as the harness started went to %q, want h", got)
	}
	if got := b.q.Value(); got != "dash" {
		t.Fatalf("search has %q, want what was typed before the harness", got)
	}
	h.m.CloseFloat()
	if h.m.searching() != b || h.m.FocusedBlock() != BlockProjects {
		t.Fatalf("search %v, focus %v: want search back with focus", h.m.searching(), h.m.FocusedBlock())
	}
	typeText(h, "b")
	if got := b.q.Value(); got != "dashb" {
		t.Fatalf("search has %q after the harness closed", got)
	}
}

// [ and ] type in search, but in a scrolled back float over it they jump
// between its prompts, as they do with no search under it.
func TestBracketsInAFloatOverSearch(t *testing.T) {
	h := findWindow(t, "5k1")
	tabs := findTabsNow()
	tabs[0].Prompts = []int{1, 5}
	h.tabs(findProjectsNow(), tabs, "5k1")
	h.m.Focus(BlockProjects)
	h.press("/")
	openHarness(t, h, "h", "ctrl+space")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "h", Rows: 46, Full: true, History: 100, Lines: map[int]string{0: "x"}})
	h.update(tea.MouseWheelMsg{X: 100, Y: 10, Button: tea.MouseWheelUp})
	if !h.m.scrolledBack() {
		t.Fatal("the harness isn't scrolled back")
	}
	h.srv.take()
	h.press("[")
	if got := keysTo(h.srv.take()); len(got) != 0 || !h.m.scrolledBack() {
		t.Fatalf("[ went to %q, scrolled back %v: want it to jump", got, h.m.scrolledBack())
	}
	if got := h.m.searching().q.Value(); got != "" {
		t.Fatalf("[ typed %q in the search under the harness", got)
	}
}
