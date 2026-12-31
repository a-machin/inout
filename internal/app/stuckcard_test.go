package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// stuckTabs are two sessions that are stuck, one that works and a shell. The
// kiln timer has been stuck longest.
func stuckTabs() []protocol.TabInfo {
	return []protocol.TabInfo{
		{ID: "a", Name: "Kiln timer", Kind: "claude", Order: 0, ProjectID: "p1", State: "done",
			Record: &protocol.SessionRecord{Summary: "Building the timer page"},
			Stuck:  &protocol.Stuck{ID: "one", At: 100, Decision: "Which colour the bell should be"}},
		{ID: "b", Name: "Glaze list", Kind: "claude", Order: 1, ProjectID: "p1", State: "done",
			Stuck: &protocol.Stuck{ID: "two", At: 200, Flag: "Sign in to the shop"}},
		{ID: "c", Name: "Ring buffer", Kind: "claude", Order: 2, State: "working"},
		{ID: "d", Name: "zsh", Kind: "shell", Order: 3},
	}
}

func stuckProjects() []protocol.ProjectInfo {
	return []protocol.ProjectInfo{{ID: "p1", Name: "Egg timer"}, {ID: "p2", Name: "Till"}}
}

// cardHarness is a window on tab d with tabs.
func cardHarness(t *testing.T, w, rows int, tabs []protocol.TabInfo) *harness {
	t.Helper()
	h := start(t, testSettings(t), w, rows, tabs)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	h.m.goTo("d")
	h.update(nil)
	if h.m.Selection().Tab != "d" {
		t.Fatalf("on %q", h.m.Selection().Tab)
	}
	h.srv.take()
	return h
}

func cardRect(h *harness) Rect { return h.m.overlayRect(cardOverlay{}) }

// cardText is what the card says, "" for none.
func cardText(h *harness) string {
	r := cardRect(h)
	if r.W == 0 {
		return ""
	}
	var out []string
	for _, row := range strings.Split(h.plain(), "\n")[r.Y : r.Y+r.H] {
		out = append(out, strings.TrimSpace(ansi.Cut(row, r.X+1, r.X+r.W-1)))
	}
	return strings.Join(out, "\n")
}

func TestTheCardSaysWhoIsStuckAndOnWhat(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		h := cardHarness(t, size[0], size[1], stuckTabs())
		said := cardText(h)
		for _, want := range []string{"Kiln timer · Egg timer", "+1 more ›", "×", "Building the timer page", "Has a decision it can't make: Which", "bell should be", "go to the session", "x dismiss"} {
			if !strings.Contains(said, want) {
				t.Errorf("at %v there's no %q in\n%s", size, want, said)
			}
		}
		if r := cardRect(h); r.X != 0 || r.Y != h.m.shellLayout().Top.H || r.H > 8 {
			t.Errorf("at %v it's at %+v", size, r)
		}
	}
}

// What's typed goes on to the session, and the card stays.
func TestTheCardNeverTakesTheKeys(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.press("x", "g", "enter", "esc")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeStuckDismiss {
			t.Fatal("a key dismissed it")
		}
		if m.Type == protocol.TypeKey && m.Tab != "d" {
			t.Fatalf("a key went to %q", m.Tab)
		}
	}
	if cardText(h) == "" || h.m.Selection().Tab != "d" {
		t.Fatal("a key took it away, or went to it")
	}
}

// It moves off the line being typed on, and is left out when it can't.
func TestTheCardIsNeverOverTheLineBeingTypedOn(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "d", Focused: "d", Rows: 40, Full: true, Lines: map[int]string{0: "% "}})
	bar := h.m.shellLayout().Bar.Y
	for y := range h.m.termShownRows() {
		s := h.m.screens["d"]
		if s == nil {
			t.Fatal("no screen")
		}
		s.cursor.X, s.cursor.Y, s.cursor.Hidden = 1, y, y%2 == 1
		row, ok := h.m.typingRow()
		r := cardRect(h)
		if !ok || r.H == 0 || row >= r.Y && row < r.Y+r.H || r.Y+r.H > bar {
			t.Fatalf("typing on row %d (%v), and the card is at %+v", row, ok, r)
		}
	}
	h.resize(80, 9)
	if r := cardRect(h); r.H != 0 {
		row, _ := h.m.typingRow()
		if row >= r.Y && row < r.Y+r.H {
			t.Fatalf("in a small window it's at %+v over row %d", r, row)
		}
	}
}

func TestTheCardsOwnKeys(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.press("ctrl+b", "j", "n")
	if said := cardText(h); !strings.Contains(said, "Glaze list") || !strings.Contains(said, "Can't go on without you: Sign in to the shop") {
		t.Fatalf("n shows\n%s", said)
	}
	h.press("x")
	if m := h.srv.last(t, protocol.TypeStuckDismiss); m.Tab != "b" || m.Name != "two" {
		t.Fatalf("x sent %+v", m)
	}
	h.press("n", "esc", "z")
	if m := h.srv.last(t, protocol.TypeKey); m.Tab != "d" {
		t.Fatalf("after esc a key went to %+v", m)
	}
	h.press("ctrl+b", "j", "g")
	if h.m.Selection().Tab != "a" || h.m.mode != modeTab {
		t.Fatalf("g went to %q in mode %v", h.m.Selection().Tab, h.m.mode)
	}
}

// Once the card has gone, a key meant for it goes nowhere until esc.
func TestACardGoneUnderItsKeysLeavesThemHeld(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.press("ctrl+b", "j")
	tabs := stuckTabs()
	tabs[0].Stuck, tabs[1].Stuck = nil, nil
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	h.srv.take()
	h.press("x")
	h.srv.none(t, protocol.TypeKey)
	h.press("esc", "x")
	h.srv.last(t, protocol.TypeKey)
}

// The key for what needs the user goes to each card in turn, then to the rest.
func TestTheNeedsYouKeyGoesToTheCards(t *testing.T) {
	tabs := stuckTabs()
	tabs[2].State, tabs[2].NeedsYou = "needs_you", "Run the tests?"
	h := cardHarness(t, 120, 30, tabs)
	for _, want := range []string{"a", "b", "c", "a"} {
		h.press("ctrl+shift+g")
		if got := h.m.Selection().Tab; got != want {
			t.Fatalf("went to %q, want %q", got, want)
		}
	}
}

func TestTheCardWithTheMouse(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	press := func(what string) {
		t.Helper()
		r := cardRect(h)
		row := strings.Split(h.plain(), "\n")[r.Y+1]
		h.clicked(ansi.StringWidth(row[:strings.Index(row, what)]), r.Y+1)
	}
	press("+1 more")
	if !strings.Contains(cardText(h), "Glaze list") {
		t.Fatalf("+1 more shows\n%s", cardText(h))
	}
	press("×")
	if m := h.srv.last(t, protocol.TypeStuckDismiss); m.Tab != "b" {
		t.Fatalf("× sent %+v", m)
	}
	if h.m.Selection().Tab != "d" || h.m.mode != modeTab {
		t.Fatal("a click on a button moved the user")
	}
	press("Glaze")
	if h.m.Selection().Tab != "b" {
		t.Fatalf("a click went to %q", h.m.Selection().Tab)
	}
}

func TestWhenThereIsNoCard(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.m.goTo("a")
	if said := cardText(h); !strings.Contains(said, "Glaze list") || strings.Contains(said, "more") {
		t.Errorf("on the kiln timer it says\n%s", said)
	}
	h.m.goTo("d")
	if !strings.Contains(cardText(h), "Kiln timer") {
		t.Error("leaving with nothing answered didn't bring it back")
	}
	h.m.ask("Close it?", "It ends.", "close it", "keep it", nil)
	if cardText(h) != "" {
		t.Error("it shows behind a question box")
	}
	h.press("n")
	h.m.focusOn = &protocol.Focus{Project: "p2"}
	if cardText(h) != "" {
		t.Error("another project's shows in focus mode")
	}
	if n := h.m.findWaitingOutside().n; n != 2 {
		t.Errorf("needs you elsewhere counts %d", n)
	}
	h.m.focusOn = nil
	h.m.set.WhenStuck = settings.StuckNotification
	if cardText(h) != "" {
		t.Error("it shows with the setting on notification")
	}
}

// A corner message that says what the card does isn't shown too, and another
// goes clear of it.
func TestACornerMessageGoesBesideTheCard(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.m.startToast(&toast{tab: "b", kind: toastFlagged, line: "Sign in to the shop", until: h.m.now().Add(toastFor)})
	if h.m.shownToast() != nil {
		t.Error("the flag shows twice")
	}
	h.m.startToast(&toast{tab: "c", kind: toastDone, until: h.m.now().Add(toastFor)})
	toast, card := toastAt(h), cardRect(h)
	if over := clip(toast, card); toast.W == 0 || over.W > 0 && over.H > 0 {
		t.Errorf("the message is at %+v, the card at %+v", toast, card)
	}
}

// It's drawn over the overview and a float.
func TestTheCardIsOverEveryView(t *testing.T) {
	for _, keys := range [][]string{{"ctrl+b", "w"}, {"ctrl+b", "y"}, {"ctrl+b", "?"}, {"ctrl+b", ":"}} {
		h := cardHarness(t, 120, 40, stuckTabs())
		h.press(keys...)
		if !strings.Contains(cardText(h), "Kiln timer") {
			t.Errorf("after %v it isn't there", keys)
		}
	}
}

func TestStuckReasons(t *testing.T) {
	for want, s := range map[string]protocol.Stuck{
		"Has a decision it can't make: Where":              {Decision: "Where"},
		"Has 3 decisions it can't make. First: Where":      {Decision: "Where", More: 2, Flag: "stuck"},
		"Is blocked on a decision":                         {Waits: "blocked on a decision"},
		"Can't go on without you: Your OK to use the bell": {Flag: "Your OK to use the bell"},
	} {
		if got := stuckReason(&s); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The palette has the card's action only while there's a card.
func TestThePaletteHasTheCardOnlyWithOne(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	has := func() bool {
		h.m.openPalette(false)
		defer h.m.CloseFloat()
		return slices.ContainsFunc(h.m.paletteResults(), func(it palItem) bool {
			return it.kind == palAction && it.action == keys.StuckCard
		})
	}
	if !has() {
		t.Error("with a card it isn't there")
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: stuckTabs()[2:], Projects: stuckProjects()})
	if has() {
		t.Error("with no card it's there")
	}
}

// In focus mode the project's own session is gone to from its card, and
// focus mode stays on.
func TestGoingFromTheCardInFocusMode(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.m.focusOn = &protocol.Focus{Project: "p1"}
	h.press("ctrl+b", "j", "g")
	if h.m.Selection().Tab != "a" || h.m.focusOn == nil {
		t.Errorf("g went to %q, focus %+v", h.m.Selection().Tab, h.m.focusOn)
	}
}

// The session under the overview or the main harness's float isn't being
// looked at, so its card shows.
func TestASessionUnderSomethingElseHasItsCard(t *testing.T) {
	for _, keys := range [][]string{{"ctrl+b", "w"}, {"ctrl+b", "|"}} {
		h := cardHarness(t, 120, 40, stuckTabs())
		h.m.goTo("a")
		if strings.Contains(cardText(h), "Kiln timer") {
			t.Fatal("it shows for the session being looked at")
		}
		h.press(keys...)
		if h.m.shell.float == nil {
			t.Fatalf("%v opened nothing", keys)
		}
		if !strings.Contains(cardText(h)+cardAfterNext(h), "Kiln timer") {
			t.Errorf("after %v there's no card for it:\n%s", keys, cardText(h))
		}
	}
}

// cardAfterNext is what the card after the one showing says.
func cardAfterNext(h *harness) string {
	h.m.stepCard(1)
	return cardText(h)
}

// Dismissing the last card gives the keys back.
func TestTypingGoesOnAfterTheLastDismissal(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs()[1:])
	h.press("ctrl+b", "j", "x")
	h.srv.last(t, protocol.TypeStuckDismiss)
	h.press("z")
	if m := h.srv.last(t, protocol.TypeKey); m.Tab != "d" {
		t.Fatalf("the next key went to %+v", m)
	}
}

// A decision doesn't hide what the session flagged as well, as dismissing takes both.
func TestTheCardSaysBothThings(t *testing.T) {
	tabs := stuckTabs()
	tabs[0].Stuck.Flag = "Sign in to the shop"
	said := cardText(cardHarness(t, 80, 24, tabs))
	if !strings.Contains(said, "Which colour") || !strings.Contains(said, "Also: Sign in to the shop") {
		t.Errorf("it says\n%s", said)
	}
}

// The mouse works on the card while it has the keys, and off it gives them back.
func TestTheMouseWhileTheCardHasTheKeys(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.press("ctrl+b", "j")
	r := cardRect(h)
	h.clicked(r.X+r.W-3, r.Y+1)
	if m := h.srv.last(t, protocol.TypeStuckDismiss); m.Tab != "a" {
		t.Fatalf("× sent %+v", m)
	}
	h.clicked(r.X+r.W+5, r.Y+r.H+5)
	if h.m.mode != modeTab {
		t.Fatalf("a click off it left mode %v", h.m.mode)
	}
}

// A corner message moved from beside the card isn't put over the typed line.
func TestAMovedCornerMessageIsOffTheTypedLine(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.m.startToast(&toast{tab: "c", kind: toastDone, until: h.m.now().Add(toastFor)})
	for row := range 20 {
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "d", Focused: "d", Rows: 40, Full: true, Lines: map[int]string{0: "% "},
			Cursor: &protocol.Cursor{X: 2, Y: row}})
		c, at := h.m.cursorAt(), toastAt(h)
		if c == nil || at.W == 0 {
			t.Fatalf("at row %d the cursor is %+v and the message %+v", row, c, at)
		}
		if card := cardRect(h); card.Y > 2 {
			continue // the card has moved, and the message is where it always is
		}
		if c.Y >= at.Y && c.Y < at.Y+at.H {
			t.Errorf("typing at row %d, the message is at %+v", c.Y, at)
		}
	}
}
