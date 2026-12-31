package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// barText is what the bottom bar shows of its hints, plain.
func barText(h *harness) string { return ansi.Strip(drawnHints(h)) }

// drawnHints is the bottom bar's hints as it draws them.
func drawnHints(h *harness) string {
	_, hints, _ := h.m.barParts()
	return h.m.drawHints(hints)
}

// barHintX is where hint "<key> <label>" starts in the bottom bar as drawn,
// and the bar's row.
func barHintX(t *testing.T, h *harness, hint string) (x, y int) {
	t.Helper()
	row, y := shellBarRow(h), h.m.shellLayout().Bar.Y
	at := strings.Index(row, hint)
	if at < 0 {
		t.Fatalf("the bottom bar has no %q: %q", hint, row)
	}
	return ansi.StringWidth(row[:at]), y
}

// With y already pressed one more takes the line, so the bar says y, and a
// click never types into the program.
func TestCopyLineHintNeverTypes(t *testing.T) {
	for _, first := range []string{"", "y"} {
		h := copyHarness(t, testSettings(t), screenRows("one"), protocol.Cursor{})
		hint := "yy copy line"
		if first != "" {
			h.press(first)
			hint = "y copy line"
		}
		h.srv.take()
		clickHint(t, h, hint)
		if h.m.mode == modeCopy {
			t.Errorf("after %q, %s didn't copy", first, hint)
		}
		for _, msg := range h.srv.take() {
			if msg.Type == protocol.TypeKey {
				t.Errorf("after %q, %s typed %+v", first, hint, msg)
			}
		}
	}
	h := copyHarness(t, testSettings(t), screenRows("one"), protocol.Cursor{})
	h.press("y")
	h.srv.take()
	h.m.pressHint("yy") // the button as it was before the bar was drawn again
	for _, msg := range h.srv.take() {
		if msg.Type == protocol.TypeKey {
			t.Errorf("a late click typed %+v", msg)
		}
	}
}

// clickHint clicks hint "<key> <label>" where the bottom bar draws it, long
// enough after any click before it.
func clickHint(t *testing.T, h *harness, hint string) {
	t.Helper()
	h.m.barChanged = time.Time{}
	x, y := barHintX(t, h, hint)
	h.clicked(x, y)
}

// pinsOpen is a window on tab a with its two pins listed.
func pinsOpen(t *testing.T) *harness {
	t.Helper()
	h := start(t, testSettings(t), 120, 30, pinTabs(
		protocol.PinInfo{ID: "p1", First: "older", Lines: 1}, protocol.PinInfo{ID: "p2", First: "newer", Lines: 1}))
	h.press("ctrl+b", "P")
	if h.m.mode != modePins {
		t.Fatalf("prefix P left the window in mode %v", h.m.mode)
	}
	h.srv.take()
	return h
}

// asked is a window asking whether to reload tab 2, its keys working.
func asked(t *testing.T) *harness {
	t.Helper()
	h := askFor(t, confirmCases[3])
	h.arm()
	return h
}

// popupUp is a window with a plugin's popup up, its keys working.
func popupUp(t *testing.T) *harness {
	t.Helper()
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypePopup, Tab: "a", ID: "q1", Name: "Pick", Open: true,
		Choices: []protocol.Choice{{Key: "r", Label: "Red"}, {Key: "g", Label: "Green"}}})
	if h.m.mode != modePluginPopup {
		t.Fatalf("mode %v, want the plugin's popup", h.m.mode)
	}
	h.m.pluginPop.shown = h.m.pluginPop.shown.Add(-offerArm)
	h.srv.take()
	return h
}

// offerUp is a window with an offered file's pop-up up, its keys working.
func offerUp(t *testing.T) *harness {
	t.Helper()
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.focusTab("b")
	h.server(offerMsg("o1"))
	if h.m.mode != modeOffer {
		t.Fatalf("mode %v, want the offer", h.m.mode)
	}
	h.m.offer.shown = h.m.offer.shown.Add(-offerArm)
	h.srv.take()
	return h
}

// settingsOn is the settings page on row label, after keys.
func settingsOn(label string, keys ...string) func(*testing.T) *harness {
	return func(t *testing.T) *harness {
		h, _ := settingsPageHarness(t, `{}`)
		goToRow(t, h, label)
		h.press(keys...)
		return h
	}
}

// hintState is a state of the window and the hints the bottom bar has in it.
type hintState struct {
	name string
	open func(*testing.T) *harness
	want string
}

// modeStates is every mode with hints of its own.
func modeStates() []hintState {
	return []hintState{
		{"prefix", func(t *testing.T) *harness {
			h := start(t, testSettings(t), 120, 30, threeTabs)
			h.press("ctrl+b")
			return h
		}, "esc cancel"},
		{"question", asked, "y update it · n/esc not now"},
		{"rename", func(t *testing.T) *harness {
			h := start(t, testSettings(t), 120, 30, threeTabs)
			h.press("ctrl+b", "r")
			return h
		}, "⏎ save · esc esc cancel"},
		{"copy", func(t *testing.T) *harness {
			h := copyHarness(t, testSettings(t), screenRows("one"), protocol.Cursor{})
			return h
		}, "yy copy line · v V ^v select · pp pin line · / n N search · hjkl w b e f {} move · q leave"},
		{"copy, vim off", func(t *testing.T) *harness {
			s := testSettings(t)
			s.Vim = false
			return copyHarness(t, s, screenRows("one"), protocol.Cursor{})
		}, "yy copy line · shift+arrows select · pp pin line · / n N search · arrows move · esc leave"},
		{"copy, searching", func(t *testing.T) *harness {
			h := copyHarness(t, testSettings(t), screenRows("one"), protocol.Cursor{})
			h.press("/")
			return h
		}, "⏎ find · esc esc cancel"},
		{"offer", offerUp, "v view · e edit · y copy path · n/esc don't open"},
		{"plugin popup", popupUp, "⏎ pick · ↑/↓ move · esc close"},
		{"copy menu", func(t *testing.T) *harness {
			h := copyMenuHarness(t, 120, 30)
			h.toCopy("Hot.", "https://example.com/loaf")
			return h
		}, "⏎ copy · ↑/↓ move · esc close"},
		{"pins", pinsOpen, "⏎ open · d delete · j/k move · esc close"},
		{"no pins", func(t *testing.T) *harness {
			h := start(t, testSettings(t), 120, 30, threeTabs)
			h.press("ctrl+b", "P")
			return h
		}, "esc close"},
		{"pins, on the last copy", func(t *testing.T) *harness {
			h := start(t, testSettings(t), 120, 30, threeTabs)
			h.m.lastCopy = &copied{tab: h.m.focused, text: "words"}
			h.press("ctrl+b", "P")
			return h
		}, "⏎ pin · j/k move · esc close"},
		{"tab history", historyHarness, "⏎ reopen · j/k move · esc close"},
		{"project picker", func(t *testing.T) *harness {
			h := pickerWindow(t, "1b1")
			h.press("ctrl+b", "o")
			return h
		}, "⏎ switch · j/k move · esc close"},
		{"the list of agents", func(t *testing.T) *harness {
			h := pickerWindow(t, "1b1")
			h.press("ctrl+b", "C")
			h.server(protocol.Message{Type: protocol.TypeAgents, ID: h.m.agents.ask, Agents: someAgents})
			return h
		}, "⏎ start · j/k move · esc close"},
		{"plugin list", func(t *testing.T) *harness {
			h := listHarness(t, pickerRows(3))
			openPicker(t, h)
			return h
		}, "⏎ open · d delete · a keep · j/k move · esc close"},
		{"plugin list, empty", func(t *testing.T) *harness {
			h := listHarness(t, nil)
			openPicker(t, h)
			return h
		}, "esc close"},
		{"plugin input", func(t *testing.T) *harness {
			h := inputHarness(t, true)
			h.server(inputMessage("a", "i1", ""))
			return h
		}, "⏎ ok · esc esc cancel"},
	}
}

// placeStates are the settings', which are a page of the global float and not a
// mode.
func placeStates() []hintState {
	return []hintState{
		{"settings, a choice", settingsOn("Icons in notifications and history"), "type to find · ↑/↓ move · ←/→ change · ⏎ go into it · ⇥ next group"},
		{"settings, a text", settingsOn("Program for a shell tab"), "type to find · ↑/↓ move · ⏎ type it · ⇥ next group"},
		{"settings, in a choice", settingsOn("Icons in notifications and history", "enter"), "⏎ "},
		{"settings, a text saved", settingsOn("Program for a shell tab", "enter", "enter"), "⏎ type it"},
		{"settings, typing", settingsOn("Program for a shell tab", "enter"), "⏎ save"},
		{"settings, a new prefix", settingsOn("First key of a shortcut", "enter", "esc"), "⏎ press a new key"},
		{"settings, a new prefix, waiting", settingsOn("First key of a shortcut", "enter"), "press the new key"},
	}
}

// Each mode shows its own hints, whatever had focus before it, and the last
// is the way out.
func TestEveryModeHasItsOwnHints(t *testing.T) {
	for _, c := range modeStates() {
		t.Run(c.name, func(t *testing.T) {
			h := c.open(t)
			if _, ok := h.m.modeHints(); !ok {
				t.Fatalf("mode %v has no hints of its own", h.m.mode)
			}
			if got := hintLine(h.m.barHints()); got != c.want {
				t.Errorf("the hints are\n%q, want\n%q", got, c.want)
			}
			// And that's what is drawn, less what there's no room for, never
			// the last.
			hints := h.m.barHints()
			if row := shellBarRow(h); !strings.Contains(row, hintLine(hints[len(hints)-1:])) {
				t.Errorf("the bar doesn't show the way out: %q", row)
			}
		})
	}
}

// hintLine is hs as the bottom bar writes them.
func hintLine(hs []Hint) string {
	var out []string
	for _, h := range hs {
		out = append(out, h.Key+" "+h.Label)
	}
	return strings.Join(out, hintSep)
}

func TestHintsDropFromTheRightButKeepEsc(t *testing.T) {
	hs := []Hint{{Key: "a", Label: "one"}, {Key: "b", Label: "two"}, {Key: "c", Label: "three"}, {Key: "d", Label: "four"}, {Key: "esc", Label: "back"}}
	all := "a one · b two · c three · d four · esc back"
	for _, c := range []struct {
		room int
		want string
	}{
		{ansi.StringWidth(all) + 5, all},
		{ansi.StringWidth(all), all},
		{ansi.StringWidth(all) - 1, "a one · b two · c three · esc back"},
		{33, "a one · b two · esc back"},
		{23, "a one · esc back"},
		{15, "esc back"},
		{8, "esc back"},
		{0, "esc back"},
		{-3, "esc back"},
	} {
		if got := hintLine(fitHints(hs, c.room)); got != c.want {
			t.Errorf("room %d: %q, want %q", c.room, got, c.want)
		}
	}
	if got := hintLine(hs); got != all {
		t.Errorf("the block's own list was changed: %q", got)
	}
	if got := fitHints(nil, 10); len(got) != 0 {
		t.Errorf("no hints became %v", got)
	}
}

// What gives way in a bar short of room: the badges, then the app's name,
// then the hints from the right, and never the first and last, for which even
// a notice is cut.
func TestBarGivesWayInOrder(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs,
		Topbar: []protocol.Decoration{{Plugin: "weather", Slot: "topbar", Text: "rain 3pm", Style: "accent"}}})
	h.press("ctrl+alt+p")
	const hints = "⏎ go · tab next group · ^j/k move · ⌥t open only · ⌥s closed only · esc esc close"
	w := ansi.StringWidth(hints)
	for _, c := range []struct {
		room int // what the notice and its two spaces leave
		want string
	}{
		{w + 2 + 8 + 2 + 10, hints + "  rain 3pm  InOut Term"},
		{w + 2 + 10, hints + "  InOut Term"},
		{w, hints},
		{w - 1, "⏎ go · tab next group · ^j/k move · ⌥t open only · esc esc close"},
		{20, "⏎ go · esc esc close"},
	} {
		h.m.notice = strings.Repeat("n", 120-2-c.room)
		got := strings.TrimRight(strings.TrimLeft(shellBarRow(h), "n"), " ")
		if got != "  "+c.want {
			t.Errorf("room %d: the bar is %q, want %q", c.room, got, "  "+c.want)
		}
	}
	h.m.notice = strings.Repeat("n", 300)
	if got := strings.TrimRight(shellBarRow(h), " "); !strings.HasSuffix(got, "n…  ⏎ go · esc esc close") || ansi.StringWidth(got) != 120 {
		t.Errorf("a long notice left %q", got)
	}
	// The click is on what's drawn.
	clickHint(t, h, "esc close")
	if h.m.paletteUp() {
		t.Error("a click on esc close after a long notice left the palette up")
	}
}

func TestHintClickPressesItsKey(t *testing.T) {
	t.Run("d delete in the pins", func(t *testing.T) {
		h := pinsOpen(t)
		clickHint(t, h, "d delete")
		if got := h.srv.last(t, protocol.TypeUnpin); got.Pin != "p2" {
			t.Errorf("sent %+v, want p2 deleted", got)
		}
		if h.m.mode != modePins {
			t.Errorf("the list closed: mode %v", h.m.mode)
		}
		clickHint(t, h, "esc close")
		if h.m.mode != modeTab {
			t.Errorf("esc close left mode %v", h.m.mode)
		}
	})
	t.Run("the palette", func(t *testing.T) {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		h.press("ctrl+alt+p")
		typeIn(h, "help")
		clickHint(t, h, "⏎ go")
		if !h.m.helpUp() {
			t.Fatalf("a click on ⏎ go opened %v", h.m.OpenFloatNow())
		}
		clickHint(t, h, "/ search")
		if h.m.help == nil || h.m.help.search == nil {
			t.Fatal("a click on / search in help didn't start one")
		}
		// With vim on, one esc only leaves the field's insert mode: the
		// click does what its hint says.
		clickHint(t, h, "esc cancel")
		if !h.m.helpUp() || h.m.help.search != nil {
			t.Error("a click on esc cancel didn't end help's search alone")
		}
		clickHint(t, h, "esc close")
		if h.m.helpUp() {
			t.Error("a click on esc close left help up")
		}
	})
	t.Run("the tab history", func(t *testing.T) {
		h := historyHarness(t)
		h.srv.take()
		clickHint(t, h, "⏎ reopen")
		if got := h.srv.last(t, protocol.TypeReopen); got.Tab != "x1" {
			t.Errorf("sent %+v", got)
		}
	})
	t.Run("a plugin's list", func(t *testing.T) {
		h := listHarness(t, pickerRows(3))
		openPicker(t, h)
		clickHint(t, h, "a keep")
		if got := h.srv.last(t, protocol.TypeListChosen); got.Row != "r1" || got.ListKey != "a" {
			t.Errorf("sent %+v", got)
		}
	})
	t.Run("a plugin's input", func(t *testing.T) {
		h := inputHarness(t, true)
		h.server(inputMessage("a", "i1", "half a thought"))
		h.srv.take()
		clickHint(t, h, "esc cancel")
		if got := inputAnswers(h); len(got) != 1 || !got[0].Cancelled {
			t.Errorf("sent %+v", got)
		}
	})
	t.Run("a plugin's popup", func(t *testing.T) {
		h := popupUp(t)
		clickHint(t, h, "⏎ pick")
		if got := h.srv.last(t, protocol.TypePopupAnswer); got.Choice != "r" {
			t.Errorf("sent %+v", got)
		}
	})
	t.Run("an offer", func(t *testing.T) {
		h := offerUp(t)
		clickHint(t, h, "n/esc don't open")
		if got := picked(t, h); got.Choice != "no" {
			t.Errorf("sent %+v", got)
		}
	})
	t.Run("the settings page", func(t *testing.T) {
		h, path := settingsPageHarness(t, `{}`)
		goToRow(t, h, "Icons in notifications and history")
		clickHint(t, h, "⏎ go into it")
		h.press("right")
		clickHint(t, h, "⏎ use it")
		if got := fileValue(t, path, "tabIcons"); got != `"symbols"` {
			t.Errorf("the file has tabIcons %s", got)
		}
	})
	t.Run("copy mode", func(t *testing.T) {
		h := copyHarness(t, testSettings(t), screenRows("one"), protocol.Cursor{})
		clickHint(t, h, "q leave")
		if h.m.mode != modeTab {
			t.Errorf("q leave left mode %v", h.m.mode)
		}
	})
	t.Run("the prefix", func(t *testing.T) {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		clickHint(t, h, "^b more keys")
		if h.m.mode != modePrefix {
			t.Fatalf("a click on the prefix hint left mode %v", h.m.mode)
		}
		clickHint(t, h, "esc cancel")
		if h.m.mode != modeTab {
			t.Errorf("esc cancel left mode %v", h.m.mode)
		}
	})
	t.Run("the move picker", func(t *testing.T) {
		h := listWindow(t, "b2")
		h.m.Focus(BlockList)
		h.press("m")
		clickHint(t, h, "⏎ move here")
		if got := h.srv.last(t, protocol.TypeMoveTab); got.Tab != "b2" {
			t.Errorf("sent %+v", got)
		}
	})
}

// pressFloat is a float with keys of its own, noting those it got.
type pressFloat struct {
	testFloat
	got []string
}

func (f *pressFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	f.got = append(f.got, k.String())
	return k.String() != "esc", nil
}

// A hint with Press goes to the open float as its key would, and one with an
// Action is the window's.
func TestHintClickPressesAFloatsOwnKey(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	f := &pressFloat{testFloat: testFloat{name: "f", hints: []Hint{
		{Key: "c", Label: "copy", Press: "c"}, {Key: "⇧tab", Label: "last link", Press: "shift+tab"},
		{Key: "^d", Label: "half", Press: "ctrl+d"}, {Key: "j/k", Label: "scroll"},
		{Key: "^⇧?", Label: "help", Action: keys.Help}, {Key: "esc", Label: "close", Press: "esc"}}}}
	h.m.OpenFloat(f)
	for _, hint := range []string{"c copy", "⇧tab last link", "^d half", "j/k scroll"} {
		clickHint(t, h, hint)
	}
	if want := []string{"c", "shift+tab", "ctrl+d"}; !slices.Equal(f.got, want) {
		t.Errorf("the float got %q, want %q", f.got, want)
	}
	clickHint(t, h, "esc close")
	if h.m.OpenFloatNow() != nil {
		t.Error("a click on esc close left the float up")
	}
	h.m.OpenFloat(f)
	clickHint(t, h, "^⇧? help")
	if !h.m.helpUp() {
		t.Error("a click on a hint with an action didn't run it")
	}
}

// A y/n question is answered from the bar only by a click on an answer, and
// not in its dead time.
func TestQuestionIsAnsweredOnlyOnItsHints(t *testing.T) {
	h := askFor(t, confirmCases[3])
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: staleTabs,
		Topbar: []protocol.Decoration{{Plugin: "weather", Slot: "topbar", Text: "rain 3pm", Style: "accent", Command: "weather.open"}}})
	h.srv.take()
	clickHint(t, h, "y update it")
	if h.m.mode != modeConfirm {
		t.Fatal("a click in the dead time answered")
	}
	h.arm()
	x, y := barHintX(t, h, "y update it")
	for _, at := range []int{x + len("y update it") + 1, h.m.w - 1, h.m.w / 2} {
		h.clicked(at, y)
		if h.m.mode != modeConfirm {
			t.Fatalf("a click at %d, on no answer, answered", at)
		}
	}
	clickHint(t, h, "rain 3pm")
	if cmds := commands(h); h.m.mode != modeConfirm || len(cmds) != 0 {
		t.Fatalf("a click on a badge: mode %v, sent %+v", h.m.mode, cmds)
	}
	h.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
	if h.m.mode != modeConfirm {
		t.Fatal("a right click answered")
	}
	clickHint(t, h, "n/esc not now")
	if h.m.mode == modeConfirm {
		t.Fatal("a click on n/esc didn't answer")
	}
	h.srv.none(t, protocol.TypeReload)
	h = asked(t)
	clickHint(t, h, "y update it")
	h.srv.last(t, protocol.TypeReload)
}

// A press on the bar beside a pop-up's hints isn't one outside the pop-up.
func TestBarClickBesideAHintKeepsThePopup(t *testing.T) {
	h := pinsOpen(t)
	x, y := barHintX(t, h, "d delete")
	h.clicked(x-2, y) // the separator
	if h.m.mode != modePins {
		t.Error("a click between two hints closed the list")
	}
	h.srv.none(t, protocol.TypeUnpin)
}

// The waiting counts' keys don't work in a pop-up, so they go while it's up;
// the counts stay.
func TestCountsLoseTheirKeysInAPopup(t *testing.T) {
	h := historyHarness(t)
	if row := shellBarRow(h); !strings.Contains(row, "● 2 need you") || strings.Contains(row, "go to") {
		t.Errorf("the bar is %q", row)
	}
	h.press("esc")
	if row := shellBarRow(h); !strings.Contains(row, "● 2 need you ^⇧g go to next") {
		t.Errorf("the bar is %q", row)
	}
}

// With the key hints off, what has keys of its own still shows them: nothing
// else says them.
func TestKeyHintsOffKeepsAModesOwn(t *testing.T) {
	s := testSettings(t)
	s.KeyHints = false
	h := start(t, s, 120, 30, threeTabs)
	if got := barText(h); got != "" {
		t.Errorf("the terminal's hints show: %q", got)
	}
	for _, c := range []struct {
		press []string
		want  string
	}{
		{[]string{"ctrl+b", "P"}, "esc close"},
		{[]string{"ctrl+alt+p"}, "⏎ go · tab next group · ^j/k move · ⌥t open only · ⌥s closed only · esc esc close"},
	} {
		h.press(c.press...)
		if got := barText(h); got != c.want {
			t.Errorf("%v: the hints are %q, want %q", c.press, got, c.want)
		}
		h.press("esc")
	}
}

// A long name being typed stays in sight beside its keys, with the cursor in it.
func TestRenameKeepsItsTextAndItsWayOut(t *testing.T) {
	h := start(t, testSettings(t), 60, 20, threeTabs)
	h.press("ctrl+b", "r")
	typeIn(h, strings.Repeat("x", 80)+"end")
	row := shellBarRow(h)
	if !strings.HasPrefix(row, "Rename ") || !strings.Contains(row, "xend") || !strings.Contains(row, "esc esc cancel") {
		t.Errorf("the bar is %q", row)
	}
	c := h.m.cursor()
	if want := ansi.StringWidth(row[:strings.Index(row, "end")+3]); c == nil || c.X != want {
		t.Errorf("the cursor is at %+v, want column %d", c, want)
	}
}

func TestProjectsHintsHaveNew(t *testing.T) {
	h := shellWindow(t)
	h.m.Focus(BlockProjects)
	if got := barText(h); got != "⏎ sessions · n new project · r rename · a archive · . settings · j/k move · esc back" {
		t.Errorf("the hints are %q", got)
	}
	// Short of room archive goes, then rename, before any of the rest.
	all := h.m.shell.projects.Hints(h.m)
	for _, c := range []struct {
		room int
		want string
	}{
		{65, "⏎ sessions · n new project · r rename · j/k move · esc back"},
		{53, "⏎ sessions · n new project · j/k move · esc back"},
		{42, "⏎ sessions · n new project · esc back"},
	} {
		if got := hintLine(fitHints(all, c.room)); got != c.want {
			t.Errorf("in %d columns %q, want %q", c.room, got, c.want)
		}
	}
	h.press("g", "g")
	if got := barText(h); strings.Contains(got, "rename") || strings.Contains(got, "archive") {
		t.Errorf("on %s the hints are %q", cursorLabel(h), got)
	}
	h.press("G")
	clickHint(t, h, "n new project")
	if e := h.m.shell.projects.edit; e == nil || e.kind != editNew {
		t.Fatal("a click on n new project didn't start a project")
	}
	if got := barText(h); got != "⏎ create · esc cancel" {
		t.Errorf("while its name is typed the hints are %q", got)
	}
}

func TestSessionHintsHaveClose(t *testing.T) {
	h := shellWindow(t)
	h.m.Focus(BlockSession)
	if got := barText(h); !strings.Contains(got, "x close") {
		t.Errorf("the hints are %q", got)
	}
}

// The list's hints are one list, cut to the bar: open and the way out stay
// in the narrowest.
func TestListHintsAreCutToTheBar(t *testing.T) {
	h := shellWindow(t)
	h.m.Focus(BlockList)
	if got := barText(h); got != "⏎ open · o record · space peek · x close · r rename · m to project · j/k move · esc back" {
		t.Errorf("the hints are %q", got)
	}
	h = narrowWindow(t, 120)
	h.m.Focus(BlockList)
	if got := barText(h); got != "⏎ open · o record · space peek · x close · r rename · m to project · h projects · esc back" {
		t.Errorf("at 120 columns the hints are %q", got)
	}
}

// A popover's box has only what its program draws, so the bar says how it
// closes, once: its own key, or esc when it has none.
func TestPopoverHintsHaveOneClose(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	if got := barText(h); !strings.HasPrefix(got, "^⇧d close · ") || strings.Count(got, "close") != 1 {
		t.Errorf("with a key of its own the hints are %q", got)
	}
	h.m.openSpaceFloat().closeKey = ""
	if got := barText(h); !strings.HasSuffix(got, " · esc close") || strings.Count(got, "close") != 1 {
		t.Errorf("with none the hints are %q", got)
	}
	clickHint(t, h, "esc close")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "ov" {
		t.Errorf("esc went to %q, want the popover's program first", k.Tab)
	}
}

// In the narrowest window that shows the columns, 120, every mode, float and
// block still shows what its main key does, first, and its way out.
func TestNarrowBarKeepsTheMainKeyAndTheWayOut(t *testing.T) {
	focused := func(id BlockID, press ...string) func(*testing.T) *harness {
		return func(t *testing.T) *harness {
			h := narrowWindow(t, 120)
			h.m.Focus(id)
			h.press(press...)
			return h
		}
	}
	states := append(append(modeStates(), placeStates()...),
		hintState{"the terminal", focused(BlockTerminal), "^b more keys"},
		hintState{"Everything", focused(BlockEverything), "⏎ open"},
		hintState{"Projects", focused(BlockProjects), "⏎ "},
		hintState{"a project to archive", focused(BlockProjects, "a"), "y archive"},
		hintState{"column 2", focused(BlockList), "⏎ open"},
		hintState{"the Session block", focused(BlockSession), ""},
		hintState{"search", focused(BlockList, "/"), "⏎ go to it"},
		hintState{"the palette", focused(BlockTerminal, "ctrl+alt+p"), "⏎ go"},
		hintState{"help", focused(BlockTerminal, "ctrl+shift+?"), "/ search"},
		hintState{"help, searching", focused(BlockTerminal, "ctrl+shift+?", "/"), "⏎ find"},
		hintState{"the move picker", focused(BlockList, "m"), "⏎ move here"},
	)
	for _, c := range states {
		t.Run(c.name, func(t *testing.T) {
			h := c.open(t)
			h.m.zoomed, h.m.w, h.m.h = false, 120, 50
			if w := h.m.shellLayout().Bar.W; w != 120 && h.m.shellLayout().Columns() {
				t.Fatalf("the bar is %d wide, want 120", w)
			}
			hs, row := h.m.barHints(), shellBarText(h)
			if first := hintLine(hs[:1]); c.want != "" && !strings.HasPrefix(c.want, first) && !strings.HasPrefix(first, c.want) {
				t.Errorf("the first hint is %q, want %q", first, c.want)
			}
			if hs[0].Press == "" && hs[0].Action == "" && hs[0].Key != "type" && hs[0].Key != "press" {
				t.Errorf("the first hint, %q, only moves", hintLine(hs[:1]))
			}
			for _, hint := range []Hint{hs[0], hs[len(hs)-1]} {
				if !strings.Contains(row, hintLine([]Hint{hint})) {
					t.Errorf("no %q in the bar %q", hintLine([]Hint{hint}), row)
				}
			}
		})
	}
}

// The second click of a double-click on a hint that changes the bar isn't for
// the hint that takes its place; one later is.
func TestDoubleClickOnAHintIsOneClick(t *testing.T) {
	for _, c := range []struct {
		name, hint string
		open       func(*testing.T) *harness
	}{
		{"a pop-up", "⏎ reopen", historyHarness},
		{"a float", "⏎ go", func(t *testing.T) *harness {
			h := start(t, testSettings(t), 120, 30, threeTabs)
			h.press("ctrl+alt+p")
			return h
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := c.open(t)
			now := time.Now()
			h.m.now = func() time.Time { return now }
			x, y := barHintX(t, h, c.hint)
			h.clicked(x, y)
			if got := hintLine(h.m.barHints()); !strings.HasPrefix(got, "^b more keys") {
				t.Fatalf("after the click the hints are %q", got)
			}
			now = now.Add(200 * time.Millisecond)
			h.clicked(x, y)
			if h.m.mode != modeTab {
				t.Fatalf("the second click left mode %v", h.m.mode)
			}
			now = now.Add(time.Second)
			h.clicked(x, y)
			if h.m.mode != modePrefix {
				t.Errorf("a later click on ^b more keys left mode %v", h.m.mode)
			}
		})
	}
	// One that leaves the bar as it was can be clicked as fast as A likes.
	h := pinsOpen(t)
	x, y := barHintX(t, h, "d delete")
	h.clicked(x, y)
	h.clicked(x, y)
	if h.m.mode != modePins || len(h.m.pinRows()) != 0 {
		t.Errorf("two quick clicks on d delete left %d pins, mode %v", len(h.m.pinRows()), h.m.mode)
	}
}

// withHistory gives the tab or float id a screen with 100 lines of history.
func withHistory(h *harness, id string) {
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: id, Rows: 48, Full: true, History: 100, Lines: map[int]string{0: "x"}})
}

// Scrolled back with the wheel, the bar says so in place of the terminal's
// hints while it has the keys, and before a block's, where it fits.
func TestScrolledBackLeavesABlocksHints(t *testing.T) {
	back := "↑ " + strconv.Itoa(wheelstep.Lines()) + " lines back"
	for _, c := range []struct {
		focus BlockID
		hints string
	}{
		{BlockEverything, "⏎ open · "}, {BlockProjects, "⏎ sessions · "}, {BlockList, "⏎ open · "},
	} {
		h := shellWindow(t)
		withHistory(h, "b2")
		h.update(wheelUp())
		if row := shellBarText(h); !strings.HasPrefix(row, back+" · any key goes back down") {
			t.Errorf("with the terminal focused the bar is %q", row)
		}
		h = shellWindow(t)
		withHistory(h, "b2")
		h.m.Focus(c.focus)
		h.update(wheelUp())
		if !h.m.scrolledBack() {
			t.Fatal("not scrolled back")
		}
		if row := shellBarText(h); !strings.HasPrefix(row, back+"  "+c.hints) {
			t.Errorf("with block %d focused the bar is %q", c.focus, row)
		}
		clickHint(t, h, strings.TrimSuffix(c.hints, " · ")) // where it's drawn
		// Where it doesn't fit beside the main key and the way out, it goes.
		h = shellWindow(t)
		withHistory(h, "b2")
		h.resize(120, 50)
		h.m.Focus(c.focus)
		h.update(wheelUp())
		hs := h.m.barHints()
		keep := hintsWidth([]Hint{hs[0], hs[len(hs)-1]})
		fits := ansi.StringWidth(back)+2+keep <= h.m.shellLayout().Bar.W
		row := shellBarText(h)
		if got := strings.HasPrefix(row, back); got != fits || strings.Contains(row, "↑") != fits {
			t.Errorf("at 120 columns with block %d focused the bar is %q, want the lines back %v", c.focus, row, fits)
		}
		if !strings.Contains(row, hintLine(hs[:1])) || !strings.Contains(row, hintLine(hs[len(hs)-1:])) {
			t.Errorf("at 120 columns with block %d focused the bar is %q", c.focus, row)
		}
	}
}

// A popover scrolled back still says how it closes.
func TestScrolledBackPopoverKeepsItsHints(t *testing.T) {
	h := spaceWindow(t, "a1")
	r := h.m.slotRect(openOverlay(t, h))
	withHistory(h, "ov")
	h.update(tea.MouseWheelMsg{X: r.X + 3, Y: r.Y + 1, Button: tea.MouseWheelUp})
	if !h.m.scrolledBack() {
		t.Fatal("not scrolled back")
	}
	if row := shellBarText(h); !strings.HasPrefix(row, "↑ "+strconv.Itoa(wheelstep.Lines())+" lines back  ^⇧d close") {
		t.Errorf("the bar is %q", row)
	}
}

// With the key hints off a popover still says how it closes, and no more.
func TestKeyHintsOffKeepsAPopoversClose(t *testing.T) {
	h := spaceWindow(t, "a1")
	h.m.set.KeyHints = false
	openOverlay(t, h)
	if got := barText(h); got != "^⇧d close" {
		t.Errorf("with a key of its own the hints are %q", got)
	}
	h.m.openSpaceFloat().closeKey = ""
	if got := barText(h); got != "esc close" {
		t.Errorf("with none the hints are %q", got)
	}
}

// A long notice is cut for the main key and the way out; a short one is whole.
func TestNoticeLeavesTheMainKey(t *testing.T) {
	seen := []string{"/src/" + strings.Repeat("a", 90), "/src/" + strings.Repeat("b", 90)}
	projects := s01Projects()
	projects[7].RepoUnsure, projects[7].RepoSeen = true, seen
	h := col1Window(t, projects, s01Tabs(), "5j1")
	h.m.Focus(BlockProjects)
	h.press("8")
	h.answer()
	for _, w := range []int{200, 120} {
		h.resize(w, 50)
		if !strings.HasPrefix(h.m.notice, "? InOut isn't sure of this project's repo. Tell the harness: ") {
			t.Fatalf("the notice is %q", h.m.notice)
		}
		row := shellBarText(h)
		if !strings.Contains(row, "…  ⏎ sessions · ") || !strings.Contains(row, " · esc back") {
			t.Errorf("at %d columns the bar is %q", w, row)
		}
	}
	for _, w := range []int{200, 120} {
		h.resize(w, 50)
		h.m.notice = "Copied 3 lines"
		if row := strings.TrimRight(shellBarText(h), " "); !strings.HasPrefix(row, "Copied 3 lines  ⏎ sessions · ") || !strings.Contains(row, " · esc back") {
			t.Errorf("at %d columns the bar is %q", w, row)
		}
	}
}

// A click that only clears the notice moves the hints left, so the second
// click of a double-click would be on another.
func TestDoubleClickUnderANoticeIsOneClick(t *testing.T) {
	h := pinsOpen(t)
	now := time.Now()
	h.m.now = func() time.Time { return now }
	h.m.notice = "Pinned 1 line"
	x, y := barHintX(t, h, "d delete")
	h.clicked(x, y)
	if h.m.notice != "" || len(h.m.pinRows()) != 1 {
		t.Fatalf("after the click the notice is %q, with %d pins", h.m.notice, len(h.m.pinRows()))
	}
	for at := x; at < x+len("d delete"); at++ {
		h.clicked(at, y)
	}
	if h.m.mode != modePins || len(h.m.pinRows()) != 1 {
		t.Fatalf("the second click left mode %v and %d pins", h.m.mode, len(h.m.pinRows()))
	}
	now = now.Add(time.Second)
	clickHint(t, h, "esc close")
	if h.m.mode != modeTab {
		t.Errorf("a later click on esc close left mode %v", h.m.mode)
	}
}

func TestHelpHintsHaveNextOnceSearched(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	if got := hintLine(h.m.barHints()); got != "/ search · j/k scroll · ^d/u half · esc close" {
		t.Errorf("the hints are %q", got)
	}
	h.press("/")
	typeIn(h, "tab")
	h.press("enter")
	if got := hintLine(h.m.barHints()); got != "/ search · n/N next · j/k scroll · ^d/u half · esc close" {
		t.Errorf("after a search the hints are %q", got)
	}
}

// Column 2's hints are what the keys do on the row the cursor is on.
func TestListHintsFollowTheRow(t *testing.T) {
	h := keysWindow(t, "b")
	const open = "⏎ open · j/k move · esc back"
	for _, c := range []struct {
		kind listRowKind
		want string
	}{
		{lrHarness, open}, {lrForum, open}, {lrBoard, open}, {lrNotes, open},
		{lrSession, "⏎ open · o record · space peek · x close · r rename · m to project · j/k move · esc back"},
		{lrHeading, "⏎ fold · j/k move · esc back"},
	} {
		rows := colRows(h)
		i := slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == c.kind })
		h.m.shell.list.put(rows, i)
		if got := hintLine(h.m.barHints()); got != c.want {
			t.Errorf("on %q the hints are %q, want %q", rows[i].Left, got, c.want)
		}
	}
	clickHint(t, h, "⏎ fold")
	if got := hintLine(h.m.barHints()); got != "⏎ unfold · j/k move · esc back" {
		t.Errorf("on a folded heading the hints are %q", got)
	}
}

// Wide characters in the notice take two columns each, and the hints after
// them are clicked where they're drawn.
func TestHintClickAfterAWideNotice(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.m.notice = "日本語 🎉 done"
	x, _ := barHintX(t, h, "^b more keys")
	if want := 6 + 1 + 2 + 5 + 2; x != want {
		t.Fatalf("the hints start at %d, want %d", x, want)
	}
	if got, ok := h.m.hintAt(x - 1); ok {
		t.Errorf("the gap before the hints is %+v", got)
	}
	for at, label := range map[int]string{x: "more keys", x + len("^b more keys") - 1: "more keys"} {
		if got, ok := h.m.hintAt(at); !ok || got.Label != label {
			t.Errorf("column %d is %+v, want %q", at, got, label)
		}
	}
	clickHint(t, h, "^⇧? help")
	if !h.m.helpUp() {
		t.Error("a click on help after a wide notice didn't open it")
	}
}

// With vim off a plugin's pop-up is walked with the arrows alone.
func TestPluginPopupLettersDoNothingWithVimOff(t *testing.T) {
	h := popupUp(t)
	h.m.set.Vim = false
	for _, c := range []struct {
		key  string
		want int
	}{{"j", 0}, {"down", 1}, {"k", 1}, {"up", 0}} {
		h.press(c.key)
		if got := h.m.pluginPop.sel; got != c.want {
			t.Errorf("after %s the choice is %d, want %d", c.key, got, c.want)
		}
	}
}

// A click on "esc esc" closes the field with half a vim command typed too: the
// first esc only drops that.
func TestEscEscWithACommandHalfTyped(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "r")
	h.press("esc", "d")
	if bar := shellBarRow(h); !strings.Contains(bar, "esc esc cancel") {
		t.Fatalf("the bar says %q", bar)
	}
	h.m.pressHint("esc")
	if h.m.mode == modeRename {
		t.Error("it's still open")
	}
}

// How many need the user stays beside a notice: the help key goes for it, then
// its own key, then the end of the notice.
func TestANoticeLeavesWhatNeedsYou(t *testing.T) {
	tabs := stuckTabs()
	tabs[2].State, tabs[2].NeedsYou = "needs_you", "Run the tests?"
	for w := 60; w <= 130; w++ {
		for _, notice := range []string{"Copied", "Focus mode is off. What asked meanwhile is in Notifications", strings.Repeat("a long notice ", 12)} {
			h := cardHarness(t, w, 24, tabs)
			h.m.notice = notice
			bar := h.bar()
			if !strings.Contains(bar, "● 1 needs you") || !strings.HasPrefix(bar, notice[:6]) {
				t.Fatalf("at %d columns the bar is %q", w, bar)
			}
			if len(notice) < 60 && w >= 80 && !strings.Contains(bar, notice) {
				t.Fatalf("at %d columns the notice is cut: %q", w, bar)
			}
		}
	}
}

// A program's own keys, its way out among them, stay beside a notice whoever
// needs the user.
func TestANoticeLeavesAProgramsKeysWhenSomethingNeedsYou(t *testing.T) {
	tabs := stuckTabs()
	tabs[2].State, tabs[2].NeedsYou = "needs_you", "Run the tests?"
	for i := range tabs {
		tabs[i].Hints = []protocol.TabHint{{Key: "enter", Label: "save"}, {Key: "esc", Label: "back"}}
	}
	h := cardHarness(t, 80, 24, tabs)
	h.m.notice = "Focus mode is off. What asked meanwhile is in Notifications"
	if bar := h.bar(); !strings.Contains(bar, "esc back") {
		t.Errorf("the bar is %q", bar)
	}
}
