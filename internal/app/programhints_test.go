package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// boardHints is what the board sends for its list.
var boardHints = []protocol.TabHint{{Key: "a", Label: "add", Press: "a"}, {Key: "/", Label: "search", Press: "/"},
	{Key: "H/L", Label: "move"}, {Key: "esc", Label: "clear search", Press: "esc"}}

const (
	boardBar    = "a add · / search · H/L move · esc clear search"
	terminalBar = "^b more keys · ^⌥p palette · ^⇧? help"
)

// hinting is threeTabs, then extra, with tab id's program sending hints.
func hinting(id string, hints []protocol.TabHint, extra ...protocol.TabInfo) []protocol.TabInfo {
	tabs := append(slices.Clone(threeTabs), extra...)
	tabs[tabIndex(tabs, id)].Hints = hints
	return tabs
}

// hintedWindow is a window w wide on tab a, whose program sends hints.
func hintedWindow(t *testing.T, w int, hints ...protocol.TabHint) *harness {
	t.Helper()
	h := start(t, testSettings(t), w, 30, hinting("a", hints))
	h.focusTab("a")
	h.srv.take()
	return h
}

// barNow is the hints the bottom bar draws.
func barNow(h *harness) string { return strings.TrimSpace(barText(h)) }

// keysSent is the keys sent to programs since the last take, each with its
// tab: "a:esc".
func keysSent(h *harness) []string {
	var out []string
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey {
			out = append(out, m.Tab+":"+m.Key.UV().String())
		}
	}
	return out
}

func TestProgramHintsBeforeTheTerminals(t *testing.T) {
	h := hintedWindow(t, 120, boardHints...)
	if got, want := barNow(h), boardBar+" · "+terminalBar; got != want {
		t.Errorf("the bar %q, want %q", got, want)
	}
	for hint, want := range map[string][]string{
		"a add": {"a:a"}, "/ search": {"a:/"}, "esc clear search": {"a:esc"}, "H/L move": nil,
	} {
		if clickHint(t, h, hint); !slices.Equal(keysSent(h), want) {
			t.Errorf("a click on %q didn't send %q", hint, want)
		}
	}
	clickHint(t, h, "^⌥p palette")
	if !h.m.paletteUp() {
		t.Fatal("a click on the palette's hint didn't open it")
	}
	if strings.Contains(barNow(h), "add") {
		t.Errorf("the board's hints show under the palette: %q", barNow(h))
	}

	// Another tab's program, and one that sends none (an older build).
	h.press("esc", "esc")
	h.focusTab("c")
	if got := barNow(h); got != terminalBar {
		t.Errorf("on another tab the bar is %q", got)
	}
}

// With focus in a block the program hasn't the keys, so its hints go.
func TestProgramHintsOnlyWithTheKeys(t *testing.T) {
	h := shellWindow(t)
	tabs := slices.Clone(h.m.allTabs)
	tabs[tabIndex(tabs, "b2")].Hints = boardHints
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: h.m.project})
	h.m.Focus(BlockTerminal)
	if got := barNow(h); !strings.HasPrefix(got, boardBar) {
		t.Fatalf("the bar %q", got)
	}
	h.m.Focus(BlockList)
	if got := barNow(h); strings.Contains(got, "a add") {
		t.Errorf("with the list focused the bar is %q", got)
	}
	// Nor does a click get to it late, or to a tab that isn't the one.
	h.srv.take()
	add := Hint{Key: "a", Label: "add", Press: "a", Tab: "b2"}
	h.m.runHint(add)
	h.m.Focus(BlockTerminal)
	add.Tab = "b1"
	h.m.runHint(add)
	if got := keysSent(h); len(got) != 0 {
		t.Errorf("sent %q for a tab without the keys", got)
	}
}

// In a float that shows a tab the hints are that tab's, and the key goes to
// it. A popover still says how it closes.
func TestProgramHintsInAFloat(t *testing.T) {
	h := showPeek(t)
	peek := peekOf("pp", "a", 3)
	peek.Hints = boardHints[:2]
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: hinting("a", boardHints[2:], peek)})
	if got, want := barNow(h), "a add · / search · "+terminalBar+" · esc close"; got != want {
		t.Errorf("the bar %q, want %q", got, want)
	}
	h.srv.take()
	if clickHint(t, h, "a add"); !slices.Equal(keysSent(h), []string{"pp:a"}) {
		t.Error("a click didn't send a to the float's tab")
	}
	h.m.set.KeyHints = false
	if got, want := barNow(h), "a add · / search · esc close"; got != want {
		t.Errorf("keyHints off: the bar %q, want %q", got, want)
	}
}

// Short of room the terminal's hints go first, then the program's from the
// right, but for its main key and its last.
func TestProgramHintsShortOfRoom(t *testing.T) {
	w := ansi.StringWidth(boardBar)
	for _, c := range []struct {
		width int
		want  string
	}{
		{w + 3 + ansi.StringWidth(terminalBar), boardBar + " · " + terminalBar},
		{w + 3 + ansi.StringWidth("^b more keys"), boardBar + " · ^b more keys"},
		{w, boardBar},
		{w - 1, "a add · / search · esc clear search"},
		{30, "a add · esc clear search"},
	} {
		h := hintedWindow(t, 120, boardHints...)
		h.m.notice = strings.Repeat("n", 120-2-c.width)
		if got := barNow(h); got != c.want {
			t.Errorf("%d columns: %q, want %q", c.width, got, c.want)
		}
	}
	// A long notice is cut for those two.
	h := hintedWindow(t, 120, boardHints...)
	h.m.notice = strings.Repeat("n", 300)
	if got := strings.TrimRight(shellBarRow(h), " "); !strings.HasSuffix(got, "n…  a add · esc clear search") {
		t.Errorf("a long notice left %q", got)
	}
}

// keyHints off takes away the terminal's, and not the program's, which says
// them nowhere else.
func TestProgramHintsWithKeyHintsOff(t *testing.T) {
	h := hintedWindow(t, 120, boardHints...)
	h.m.set.KeyHints = false
	if got := barNow(h); got != boardBar {
		t.Errorf("the bar %q, want %q", got, boardBar)
	}
	if clickHint(t, h, "a add"); !slices.Equal(keysSent(h), []string{"a:a"}) {
		t.Error("a click didn't send a")
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs})
	if got := barNow(h); got != "" {
		t.Errorf("with no program's hints the bar has %q", got)
	}
}

// What a program sends is drawn as plain text, whatever server passed it on,
// and only a key there is can be pressed.
func TestProgramHintsArePlain(t *testing.T) {
	h := hintedWindow(t, 120,
		protocol.TabHint{Key: "\x1b[31mx\x1b[0m", Label: "red\n\x07line", Press: "x"},
		protocol.TabHint{Key: "\x1b]0;title\x07", Label: "nothing", Press: "a"},
		protocol.TabHint{Key: "q", Label: "\x1b[2J", Press: "q"},
		protocol.TabHint{Key: "any", Label: "thing", Press: "any key"},
		protocol.TabHint{Key: "g", Label: "go", Press: "shift+ctrl+g"},
		protocol.TabHint{Key: "r", Label: "raw", Press: "\x1b"},
	)
	if got, want := barNow(h), "x red line · any thing · g go · r raw · "+terminalBar; got != want {
		t.Errorf("the bar %q, want %q", got, want)
	}
	if raw := drawnHints(h); strings.Contains(raw, "\x1b[31m") || strings.Contains(raw, "\x1b[2J") || strings.ContainsAny(raw, "\x07\n") {
		t.Errorf("escape codes reached the bar: %q", raw)
	}
	for hint, want := range map[string][]string{"any thing": nil, "r raw": nil, "g go": {"a:ctrl+shift+g"}} {
		clickHint(t, h, hint)
		if got := keysSent(h); !slices.Equal(got, want) {
			t.Errorf("a click on %q sent %q, want %q", hint, got, want)
		}
	}
}

// The program's new hints come a moment after a click on an old one, under
// the mouse: the second press of a double-click isn't for them.
func TestProgramHintsDoubleClick(t *testing.T) {
	h := hintedWindow(t, 200, protocol.TabHint{Key: "d", Label: "delete", Press: "d"})
	step := h.clock()
	x, y := barHintX(t, h, "d delete")
	question := hinting("a", []protocol.TabHint{{Key: "y", Label: "delete", Press: "y"}})
	h.clicked(x, y)
	step(50 * time.Millisecond)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: question})
	step(100 * time.Millisecond)
	h.clicked(x, y)
	if got := keysSent(h); !slices.Equal(got, []string{"a:d"}) {
		t.Errorf("a double-click sent %q, want d alone", got)
	}
	step(doubleClick)
	h.clicked(x, y)
	if got := keysSent(h); !slices.Equal(got, []string{"a:y"}) {
		t.Errorf("a click later sent %q, want y", got)
	}
	// Hints that change with no click just before them take one at once.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: hinting("a", []protocol.TabHint{{Key: "e", Label: "edit", Press: "e"}})})
	step(doubleClick)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: question})
	h.clicked(x, y)
	if got := keysSent(h); !slices.Equal(got, []string{"a:y"}) {
		t.Errorf("a click sent %q, want y", got)
	}
}

// The second press of a double-click on a hint does nothing, though the
// hints are as they were: "s send to main" sends the card once.
func TestProgramHintDoubleClickPressesOnce(t *testing.T) {
	h := hintedWindow(t, 120, protocol.TabHint{Key: "s", Label: "send to main", Press: "s"})
	step := h.clock()
	x, y := barHintX(t, h, "s send to main")
	h.clicked(x, y)
	step(100 * time.Millisecond)
	h.clicked(x, y)
	if got := keysSent(h); !slices.Equal(got, []string{"a:s"}) {
		t.Errorf("a double-click sent %q, want s once", got)
	}
	step(doubleClick)
	h.clicked(x, y)
	if got := keysSent(h); !slices.Equal(got, []string{"a:s"}) {
		t.Errorf("a click later sent %q, want s", got)
	}
}

// A hint that opens a float leaves the float's own hint under the mouse,
// which the second press of a double-click isn't for.
func TestProgramHintDoubleClickThatOpensAFloat(t *testing.T) {
	h := hintedWindow(t, 120, protocol.TabHint{Key: "⏎", Label: "open d201", Press: "enter"})
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: peekInfo})
	peek := peekOf("pp", "a", 3)
	for range 6 {
		peek.Hints = append(peek.Hints, protocol.TabHint{Key: "y", Label: "agree with it", Press: "y"})
	}
	// Its program is running already, so no list comes as it opens.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: hinting("a", h.m.allTabs[0].Hints, peek)})
	h.srv.take()
	step := h.clock()
	x, y := barHintX(t, h, "⏎ open d201")
	h.clicked(x, y)
	step(50 * time.Millisecond)
	h.m.spaceFromServer("pp")
	if under, ok := h.m.hintAt(x); spaceUp(h) != "pp" || !ok || under.Tab != "pp" {
		t.Fatalf("the float's hint isn't under the mouse: %+v in %q", under, barNow(h))
	}
	step(50 * time.Millisecond)
	h.clicked(x, y)
	if got := keysSent(h); !slices.Equal(got, []string{"a:enter"}) {
		t.Errorf("a double-click sent %q, want enter alone", got)
	}
}
