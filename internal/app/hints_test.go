package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// barText is what the bottom bar shows of its hints, plain.
func barText(h *harness) string { return ansi.Strip(h.m.hintsText()) }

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

// clickHint clicks hint "<key> <label>" where the bottom bar draws it.
func clickHint(t *testing.T, h *harness, hint string) {
	t.Helper()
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
		{"question", asked, "y reload · n/esc keep it"},
		{"rename", func(t *testing.T) *harness {
			h := start(t, testSettings(t), 120, 30, threeTabs)
			h.press("ctrl+b", "r")
			return h
		}, "⏎ rename · esc cancel"},
		{"copy", func(t *testing.T) *harness {
			h := copyHarness(t, testSettings(t), screenRows("one"), protocol.Cursor{})
			return h
		}, "hjkl w b e f {} move · v V ctrl+v select · y copy · p pin · / n N search · q leave"},
		{"copy, vim off", func(t *testing.T) *harness {
			s := testSettings(t)
			s.Vim = false
			return copyHarness(t, s, screenRows("one"), protocol.Cursor{})
		}, "arrows move · shift+arrows select · ⏎ copy · p pin · / search · esc leave"},
		{"copy, searching", func(t *testing.T) *harness {
			h := copyHarness(t, testSettings(t), screenRows("one"), protocol.Cursor{})
			h.press("/")
			return h
		}, "⏎ find · esc cancel"},
		{"offer", offerUp, "v view · e edit · y copy path · n/esc don't open"},
		{"plugin popup", popupUp, "⏎ pick · ↑/↓ move · esc close"},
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
		}, "⏎ ok · esc cancel"},
		{"settings, a choice", settingsOn("Tab icons"), "h/l change · ⏎ next · e settings.json · j/k move · esc close"},
		{"settings, a number", settingsOn("Scrollback lines"), "h/l change · ⏎ edit · e settings.json · j/k move · esc close"},
		{"settings, text", settingsOn("Shell"), "⏎ edit · e settings.json · j/k move · esc close"},
		{"settings, the file's own", settingsOn("Keys"), "e settings.json · j/k move · esc close"},
		{"settings, typing", settingsOn("Shell", "enter"), "⏎ save · esc cancel"},
		{"settings, a new prefix", settingsOn("Prefix", "enter"), "esc cancel"},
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
// then the hints from the right, and never the last hint, for which even a
// notice is cut.
func TestBarGivesWayInOrder(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs,
		Topbar: []protocol.Decoration{{Plugin: "weather", Slot: "topbar", Text: "rain 3pm", Style: "accent"}}})
	h.press("ctrl+alt+p")
	const hints = "^j/k move · tab next group · ⏎ go · esc close"
	w := ansi.StringWidth(hints)
	for _, c := range []struct {
		room int // what the notice and its two spaces leave
		want string
	}{
		{w + 2 + 8 + 2 + 10, hints + "  rain 3pm  InOut Term"},
		{w + 2 + 10, hints + "  InOut Term"},
		{w, hints},
		{w - 1, "^j/k move · tab next group · esc close"},
		{20, "esc close"},
	} {
		h.m.notice = strings.Repeat("n", 120-2-c.room)
		got := strings.TrimRight(strings.TrimLeft(shellBarRow(h), "n"), " ")
		if got != "  "+c.want {
			t.Errorf("room %d: the bar is %q, want %q", c.room, got, "  "+c.want)
		}
	}
	h.m.notice = strings.Repeat("n", 300)
	if got := strings.TrimRight(shellBarRow(h), " "); !strings.HasSuffix(got, "n…  esc close") || ansi.StringWidth(got) != 120 {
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
		goToRow(t, h, "Tab icons")
		clickHint(t, h, "⏎ next")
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
		clickHint(t, h, "^b prefix")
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
		clickHint(t, h, "⏎ move")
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
	clickHint(t, h, "y reload")
	if h.m.mode != modeConfirm {
		t.Fatal("a click in the dead time answered")
	}
	h.arm()
	x, y := barHintX(t, h, "y reload")
	for _, at := range []int{x + len("y reload") + 1, h.m.w - 1, h.m.w / 2} {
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
	clickHint(t, h, "n/esc keep it")
	if h.m.mode == modeConfirm {
		t.Fatal("a click on n/esc didn't answer")
	}
	h.srv.none(t, protocol.TypeReload)
	h = asked(t)
	clickHint(t, h, "y reload")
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
	if row := shellBarRow(h); !strings.Contains(row, "● 2 waiting") || strings.Contains(row, "next") {
		t.Errorf("the bar is %q", row)
	}
	h.press("esc")
	if row := shellBarRow(h); !strings.Contains(row, "● 2 waiting ^⇧g next") {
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
		{[]string{"ctrl+alt+p"}, "^j/k move · tab next group · ⏎ go · esc close"},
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
	if !strings.HasPrefix(row, "Rename ") || !strings.Contains(row, "xend") || !strings.Contains(row, "esc cancel") {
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
	if got := barText(h); got != "j/k switch · ⏎ into list · n new · esc back to terminal" {
		t.Errorf("the hints are %q", got)
	}
	clickHint(t, h, "n new")
	if e := h.m.shell.projects.edit; e == nil || e.kind != editNew {
		t.Fatal("a click on n new didn't start a project")
	}
	if got := barText(h); got != "⏎ create · esc cancel" {
		t.Errorf("while its name is typed the hints are %q", got)
	}
}

func TestSessionHintsHaveClose(t *testing.T) {
	t.Skip("the Session block is 4S's, and its Hints has no close yet")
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
	if got := barText(h); got != "j/k switch · ⏎ open · x close · r rename · m move · esc back" {
		t.Errorf("the hints are %q", got)
	}
	h = narrowWindow(t, 120)
	h.m.Focus(BlockList)
	if got := barText(h); got != "j/k switch · ⏎ open · esc back" {
		t.Errorf("at 120 columns the hints are %q", got)
	}
}

// A popover's box has only what its program draws, so the bar says esc closes
// it, after its own key.
func TestPopoverHintsEndWithEsc(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	got := barText(h)
	if !strings.HasPrefix(got, "^⇧d close · ") || !strings.HasSuffix(got, " · esc close") {
		t.Fatalf("the hints are %q", got)
	}
	clickHint(t, h, "esc close")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "ov" {
		t.Errorf("esc went to %q, want the popover's program first", k.Tab)
	}
}
