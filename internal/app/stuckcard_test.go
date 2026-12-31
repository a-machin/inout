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

// It's drawn over the overview and a page.
func TestTheCardIsOverEveryView(t *testing.T) {
	for _, keys := range [][]string{{"ctrl+b", "w"}, {"ctrl+b", "y"}, {"ctrl+b", "?"}} {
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

// A session that flags its tab and ends its reply with the question has its
// card alone. A permission question is another thing, and is still told.
func TestAFlaggedSessionsQuestionIsToldOnce(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	ask := func(inChat bool, asked int64) *toast {
		t.Helper()
		h.m.clearToast()
		tabs := stuckTabs()
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
		tabs = stuckTabs()
		tabs[1].State, tabs[1].NeedsYou, tabs[1].InChat, tabs[1].AskedAt = "needs_you", "Which shop?", inChat, asked
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
		return h.m.shownToast()
	}
	if got := ask(true, 203_000); got != nil { // flagged at 200 s
		t.Errorf("the card's question shows twice: %+v", got)
	}
	if got := ask(true, 900_000); got == nil || got.line != "Which shop?" {
		t.Errorf("a question from a later turn, which the card doesn't have, gave %+v", got)
	}
	if got := ask(false, 203_000); got == nil || got.line != "Which shop?" {
		t.Errorf("a permission question gave %+v", got)
	}
}

// The palette's list and the loose ends can be read with a card there: it goes
// to a corner clear of them, or isn't drawn.
func TestTheCardIsNeverOverABoxOfInOuts(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}, {170, 45}} {
		for name, open := range map[string]func(h *harness){
			"palette":    func(h *harness) { h.m.openPalette(false) },
			"loose ends": func(h *harness) { h.m.OpenFloat(&looseFloat{tab: "e"}) },
			"tour":       func(h *harness) { h.m.OpenFloat(&tourFloat{tab: "e", stops: tourViews()}) },
		} {
			tabs := append(stuckTabs(), protocol.TabInfo{ID: "e", Name: "Bell", Kind: "claude", Order: 4, State: "done",
				LooseEnds: &protocol.LooseEnds{Ends: []string{"one", "two", "three", "four", "five", "six", "seven", "eight"}}})
			h := cardHarness(t, size[0], size[1], tabs)
			open(h)
			box, card := h.m.slotRect(h.m.shell.float), cardRect(h)
			if over := clip(box, card); box.W == 0 || over.W > 0 && over.H > 0 {
				t.Errorf("%s at %v is at %+v, the card at %+v", name, size, box, card)
			}
			h.m.CloseFloat()
			if cardText(h) == "" {
				t.Errorf("%s at %v: it isn't back once that has closed", name, size)
			}
		}
	}
}

// Giving the card the keys doesn't move it, over a page that's typed in too.
func TestTheCardStaysPutAsItTakesTheKeys(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.press("ctrl+shift+,")
	before := cardRect(h)
	if h.m.shell.float == nil || before.W == 0 || before.Y < 5 {
		t.Fatalf("over settings it's at %+v", before)
	}
	h.press("ctrl+b", "j")
	if h.m.mode != modeCard {
		t.Fatalf("in mode %v", h.m.mode)
	}
	// Its keys go to the bottom bar meanwhile, so it's a line shorter.
	if now := cardRect(h); now.Y+now.H != before.Y+before.H {
		t.Errorf("it went from %+v to %+v", before, now)
	}
}

// The card names the key that goes to it whenever that's where the key goes, and
// neither it nor a corner message does while the key is held by something else.
func TestTheCardAndMessageNameOnlyAKeyThatWorks(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	h.m.goTo("b") // the last of them, so the key goes round again
	if said := cardText(h); !strings.Contains(said, "^⇧g") {
		t.Errorf("from the last card it says\n%s", said)
	}
	h.m.startToast(&toast{tab: "b", kind: toastNote, line: "Sign in to the shop", until: h.m.now().Add(noteFor)})
	if said := cardText(h); !strings.Contains(said, "^⇧g") {
		t.Errorf("beside what this session flagged, which the key passes over, it says\n%s", said)
	}
	h.m.clearToast()
	h.press("ctrl+shift+g")
	if h.m.Selection().Tab != "a" {
		t.Fatalf("the key went to %q", h.m.Selection().Tab)
	}
	h.m.goTo("d")
	h.m.startToast(&toast{tab: "c", kind: toastDone, until: h.m.now().Add(toastFor)})
	if !strings.Contains(ansi.Strip(h.m.toastView(h.m.toast, 48)), "^⇧g") {
		t.Error("the message doesn't say the key")
	}
	h.press("ctrl+b", "o")
	if h.m.mode != modeProjectPicker {
		t.Fatalf("in mode %v", h.m.mode)
	}
	if strings.Contains(ansi.Strip(h.m.toastView(h.m.toast, 48)), "^⇧g") || strings.Contains(cardText(h), "^") {
		t.Errorf("under the list of projects they say a key that does nothing there:\n%s\n%s", ansi.Strip(h.m.toastView(h.m.toast, 48)), cardText(h))
	}
}

// A question from a Claude in a plugin's space is its own, whatever the session
// it belongs to has flagged.
func TestASpacesQuestionIsToldBesideItsOwnersCard(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	tabs := func(state string) []protocol.TabInfo {
		out := stuckTabs()
		out[1].InChat, out[1].AskedAt = true, 203_000
		return append(out, protocol.TabInfo{ID: "s", Name: "Helper", Kind: "claude", Order: 5, FloatOf: "b", Space: "helper", State: state, NeedsYou: "Run it?"})
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs("working"), Projects: stuckProjects()})
	h.m.clearToast()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs("needs_you"), Projects: stuckProjects()})
	if got := h.m.shownToast(); got == nil || got.line != "Run it?" {
		t.Errorf("it gave %+v", got)
	}
}

// While it has the keys the card is always there to see, a taller one too: x would
// otherwise dismiss one nobody has read.
func TestTheCardIsDrawnWhileItHasTheKeys(t *testing.T) {
	for n := 1; n <= 8; n++ {
		tabs := stuckTabs()
		tabs[0], tabs[1] = tabs[1], tabs[0]
		tabs[0].Stuck.At, tabs[1].Stuck.Flag = 50, "Sign in to the kiln"
		ends := []string{"one", "two", "three", "four", "five", "six", "seven", "eight"}[:n]
		tabs = append(tabs, protocol.TabInfo{ID: "e", Name: "Bell", Kind: "claude", Order: 4, State: "done", LooseEnds: &protocol.LooseEnds{Ends: ends}})
		h := cardHarness(t, 80, 24, tabs)
		h.m.OpenFloat(&looseFloat{tab: "e"})
		h.press("ctrl+b", "j")
		if h.m.mode != modeCard {
			continue // there was no room for it, which the bar says
		}
		h.press("n")
		if r := cardRect(h); r.H == 0 {
			t.Errorf("with %d loose ends the next card isn't there", n)
		}
	}
}

// The palette grows as it opens, and the card doesn't show beside it meanwhile.
func TestTheCardGoesAsThePaletteStartsToOpen(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs()[1:]) // a small card
	h.m.set.Motion = "on"
	h.m.openPalette(false)
	h.m.easeStart = h.m.now() // its first moment
	h.m.palette.eased = h.m.easeStart
	if box := h.m.slotRect(h.m.shell.float); box.Y < 5 {
		t.Fatalf("it isn't growing: %+v", box)
	}
	if r := cardRect(h); r.H != 0 {
		t.Errorf("it's at %+v", r)
	}
}

// Catch me up and the overview start with who needs the user, so the card isn't
// over them, and they say what it would have.
func TestThePagesThatListWhoNeedsYouSayItInPlaceOfTheCard(t *testing.T) {
	tabs := stuckTabs()
	tabs[0].Attention = []protocol.Attention{{Source: "decisions", Text: "blocked on a decision", Mark: "◆"}}
	tabs[1].Attention, tabs[1].Look = []protocol.Attention{{Source: "agent", Text: "Sign in to the shop", Mark: "✦"}}, "Sign in to the shop"
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		for _, page := range []string{"y", "w"} {
			h := cardHarness(t, size[0], size[1], tabs)
			h.press("ctrl+b", page)
			if said := cardText(h); said != "" {
				t.Errorf("ctrl+b %s at %v has the card:\n%s", page, size, said)
			}
			says := []string{"Kiln timer", "Which colour", "Glaze list", "Sign in to the shop"}
			if page == "w" && size[0] == 80 {
				says = says[:2] // the overview has the other on its next page
			}
			for _, want := range says {
				if !strings.Contains(h.plain(), want) {
					t.Errorf("ctrl+b %s at %v doesn't say %q:\n%s", page, size, want, h.plain())
				}
			}
			h.press("ctrl+b", "j")
			if h.m.mode == modeCard || h.m.notice != cardsOnPage {
				t.Errorf("its key says %q", h.m.notice)
			}
			// One the page lists as finished has its card there.
			seen := slices.Clone(tabs)
			seen[1].Attention, seen[1].Look = nil, ""
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: seen, Projects: stuckProjects()})
			if said := cardText(h); !strings.Contains(said, "Glaze list") || strings.Contains(said, "more ›") {
				t.Errorf("ctrl+b %s at %v: one it doesn't list has\n%s", page, size, said)
			}
		}
	}
}

func TestWhatASessionWaitsForHasAllItIsStuckOn(t *testing.T) {
	stuck := func(s protocol.Stuck, change func(*protocol.TabInfo)) string {
		tab := protocol.TabInfo{State: "done", Stuck: &s, Attention: []protocol.Attention{{Source: "decisions", Text: "blocked on a decision"}}}
		if change != nil {
			change(&tab)
		}
		return waitingFor(tab)
	}
	for _, c := range []struct{ got, want string }{
		{stuck(protocol.Stuck{Decision: "Which colour"}, nil), "Which colour"},
		{stuck(protocol.Stuck{Decision: "Which colour", More: 2, Flag: "Sign in"}, nil), "Which colour, and 2 more decisions · Sign in"},
		{stuck(protocol.Stuck{Waits: "blocked on a decision"}, nil), "blocked on a decision"},
		{stuck(protocol.Stuck{Flag: "Sign in", At: 200}, func(t *protocol.TabInfo) {
			t.State, t.NeedsYou, t.InChat, t.AskedAt = "needs_you", "Could you sign in?", true, 203_000
		}), "Sign in"},
		{stuck(protocol.Stuck{Flag: "Sign in", At: 200}, func(t *protocol.TabInfo) { t.State, t.NeedsYou = "needs_you", "Run the tests?" }), "Run the tests? · Sign in"},
		{stuck(protocol.Stuck{Flag: "Sign in"}, func(t *protocol.TabInfo) {
			t.Attention = []protocol.Attention{{Source: "asks", Text: "InOut asks: close it?"}}
		}), "InOut asks: close it? · Sign in"},
		{waitingFor(protocol.TabInfo{State: "done", Look: "Sign in"}), "Sign in"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
}

// With no card over the page, the corner still says when one gets stuck there, as
// its row can be out of sight. A float over the page brings the card back.
func TestAPageWithNoCardStillHearsOfOneThatGetsStuck(t *testing.T) {
	for _, page := range []string{"y", "w"} {
		tabs := stuckTabs()
		stuck := tabs[1].Stuck
		tabs[1].Stuck = nil
		h := cardHarness(t, 160, 45, slices.Clone(tabs[1:]))
		h.press("ctrl+b", page)
		tabs[1].Stuck = stuck
		tabs[1].Attention, tabs[1].Look = []protocol.Attention{{Source: "agent", Text: "Sign in to the shop", Mark: "✦"}}, "Sign in to the shop"
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs[1:], Projects: stuckProjects()})
		if said := cardText(h); said != "" {
			t.Errorf("ctrl+b %s has the card:\n%s", page, said)
		}
		if !strings.Contains(h.plain(), "Glaze list · flagged") {
			t.Errorf("ctrl+b %s: the corner says nothing of it", page)
		}
		h.press("ctrl+b", "?")
		if said := cardText(h); !strings.Contains(said, "Glaze list") {
			t.Errorf("ctrl+b %s with the help over it has no card:\n%s", page, h.plain())
		}
	}
}

// A session that stops as it gets stuck isn't also said to have finished beside
// its own card. One that's only counted on another's card is, and so is one that
// finishes something later.
func TestAStuckSessionIsntSaidToHaveFinished(t *testing.T) {
	for _, c := range []struct {
		tab   string
		since int64
		said  bool
	}{{"a", 105, false}, {"a", 100 + 3600, true}, {"b", 205, true}} {
		tabs := stuckTabs()
		tabs[0].Since, tabs[1].Since = c.since, c.since
		h := cardHarness(t, 160, 45, tabs)
		h.m.startToast(&toast{tab: c.tab, kind: toastDone, line: "Claude has finished", until: h.m.now().Add(toastFor)})
		if got := strings.Contains(h.plain(), "Claude has finished"); got != c.said {
			t.Errorf("%s, finished at %d: said %v\n%s", c.tab, c.since, got, h.plain())
		}
	}
}

// Nor does what isn't said take the place of another session's message.
func TestAMessageTheCardSaysLeavesTheOneShowing(t *testing.T) {
	tabs := stuckTabs()
	tabs[0].State = "working"
	h := cardHarness(t, 160, 45, tabs)
	h.m.startToast(&toast{tab: "c", kind: toastNeedsYou, line: "Run the tests?", until: h.m.now().Add(toastFor)})
	tabs = stuckTabs()
	tabs[0].Since = 105
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	if !strings.Contains(h.plain(), "Run the tests?") {
		t.Errorf("c's message has gone:\n%s", h.plain())
	}
	h.server(protocol.Message{Type: protocol.TypeToast, Tab: "a", Name: "Decisions", Text: "Which colour the bell should be"})
	if !strings.Contains(h.plain(), "Run the tests?") {
		t.Errorf("a plugin's word on a's decision took its place:\n%s", h.plain())
	}
}

// With no other message up, it doesn't come up late either, as a menu takes the
// card's place.
func TestFinishedDoesntComeLate(t *testing.T) {
	tabs := stuckTabs()
	tabs[0].State = "working"
	h := cardHarness(t, 160, 45, tabs)
	tabs = stuckTabs()
	tabs[0].Since = 105
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	if h.m.toast != nil {
		t.Errorf("%q is kept for later", h.m.toast.line)
	}
}
