package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

const offerPath = "/home/me/inout/docs/plan.md"

func offerMsg(id string) protocol.Message {
	return protocol.Message{Type: protocol.TypeOffer, Tab: "b", ID: id, Path: offerPath, Line: 12}
}

// pick is the pick the window sent last.
func picked(t *testing.T, h *harness) protocol.Message {
	t.Helper()
	return h.srv.last(t, protocol.TypePick)
}

func TestOfferShowsThePopup(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(offerMsg("o1"))
	p := h.plain()
	for _, want := range []string{"Claude wants you to look at", offerPath, "v  View", "e  Edit", "y  Copy full path", "n  Don't open"} {
		if !strings.Contains(p, want) {
			t.Fatalf("the pop-up has no %q:\n%s", want, p)
		}
	}
	// Centred over the tab area.
	x, y := at(t, h, offerPath)
	ox, oy := h.m.tabOrigin()
	tabW, tabH := h.m.tabArea()
	if x < ox+tabW/2-40 || x > ox+tabW/2 || y < oy+tabH/2-5 || y > oy+tabH/2+2 {
		t.Fatalf("the path is at %d,%d: want it near the middle of the tab area (%d,%d %dx%d)", x, y, ox, oy, tabW, tabH)
	}
}

// Text from Claude is shown on one line, control characters gone.
func TestOfferPathIsOneLine(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(protocol.Message{Type: protocol.TypeOffer, Tab: "b", ID: "o1", Path: "/tmp/a\nb\x1b[31m.md"})
	if p := h.plain(); !strings.Contains(p, "/tmp/a b[31m.md") {
		t.Fatalf("the path isn't shown on one line:\n%s", p)
	}
}

// Keys in the first 400 ms do nothing, so typing in the tab doesn't pick one.
func TestOfferKeysWaitFor400ms(t *testing.T) {
	h, now := noteHarness(t)
	h.server(offerMsg("o1"))
	h.srv.take()
	*now = now.Add(399 * time.Millisecond)
	h.press("v", "n", "esc")
	h.srv.none(t, protocol.TypePick)
	h.srv.none(t, protocol.TypeKey)
	if !strings.Contains(h.plain(), "Don't open") {
		t.Fatal("a key in the first 400 ms closed the pop-up")
	}
	*now = now.Add(time.Millisecond)
	h.press("v")
	if p := picked(t, h); p.Tab != "b" || p.ID != "o1" || p.Choice != "view" || p.Text != "" {
		t.Fatalf("pick %+v", p)
	}
	if strings.Contains(h.plain(), "Don't open") {
		t.Fatal("the pop-up is still up after a pick")
	}
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "j" {
		t.Fatal("after a pick keys go to the tab again")
	}
}

func TestOfferCopyWritesThePath(t *testing.T) {
	h, now := noteHarness(t)
	h.server(offerMsg("o1"))
	*now = now.Add(time.Second)
	h.press("y")
	if p := picked(t, h); p.Choice != "copy" {
		t.Fatalf("pick %+v", p)
	}
	if !slices.Equal(h.copied, []string{offerPath}) {
		t.Fatalf("copied %q", h.copied)
	}
}

func TestOfferEscIsDontOpen(t *testing.T) {
	h, now := noteHarness(t)
	h.server(offerMsg("o1"))
	*now = now.Add(time.Second)
	h.press("esc")
	if p := picked(t, h); p.Choice != "no" {
		t.Fatalf("pick %+v", p)
	}
}

// Another window's pick closes the pop-up here.
func TestOfferClosedByAnotherWindowsPick(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(offerMsg("o1"))
	h.server(offerMsg("o2"))
	h.server(protocol.Message{Type: protocol.TypePick, Tab: "b", ID: "o1", Choice: "copy"})
	if p := h.plain(); !strings.Contains(p, "Don't open") {
		t.Fatalf("the second offer should show now:\n%s", p)
	}
	h.server(protocol.Message{Type: protocol.TypePick, Tab: "b", ID: "o2", Choice: "no"})
	if p := h.plain(); strings.Contains(p, "Don't open") {
		t.Fatalf("another window's picks left a pop-up up:\n%s", p)
	}
	h.srv.none(t, protocol.TypePick)
}

// The same offer sent again (the window came back to the tab) shows once.
func TestOfferSentTwiceShowsOnce(t *testing.T) {
	h, now := noteHarness(t)
	h.server(offerMsg("o1"))
	h.server(offerMsg("o1"))
	*now = now.Add(time.Second)
	h.press("n")
	if strings.Contains(h.plain(), "Don't open") {
		t.Fatal("the offer showed twice")
	}
}

// An offer for another tab waits: the server offers it again on arrival.
func TestOfferForAnotherTabDoesntShow(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(protocol.Message{Type: protocol.TypeOffer, Tab: "a", ID: "o1", Path: offerPath})
	if strings.Contains(h.plain(), "Don't open") {
		t.Fatal("an offer from tab a shows over tab b")
	}
}

// The screen behind the pop-up is dimmed; the strip isn't.
func TestOfferDimsTheScreenBehind(t *testing.T) {
	h, _ := noteHarness(t)
	before := screenOfView(h)
	h.server(offerMsg("o1"))
	after := screenOfView(h)
	ox, oy := h.m.tabOrigin()
	for _, c := range []struct {
		what string
		x, y int
	}{{"the bar", 3, 1}, {"the tab's first row", ox, oy}, {"the green mark", ox, oy + 4}} {
		was := before.CellAt(c.x, c.y)
		now := after.CellAt(c.x, c.y)
		if was.Content != now.Content {
			t.Fatalf("%s changed from %q to %q", c.what, was.Content, now.Content)
		}
		if sameColour(was.Style.Fg, now.Style.Fg) {
			t.Errorf("%s at %d,%d isn't dimmed: %v", c.what, c.x, c.y, now.Style.Fg)
		}
	}
	x, y := at(t, h, "Don't open")
	wantCell(t, after, "the pop-up's label", x, y, theme.Default().Text, nil)
}

// The tab bar marks a tab offering a file with 📄, and one with found files
// A hasn't acted on with ↗, but only once none of its offers is waiting: a
// tab with an offer waiting shows 📄 alone.
func TestFoundMarksInTheTabBar(t *testing.T) {
	offScreen(t, "the tab bar")
	tabs := slices.Clone(lookTabs)
	tabs[0].Offering, tabs[0].Found = true, 1
	tabs[2].Found = 2
	h := start(t, testSettings(t), 120, 30, tabs)
	p := h.plain()
	if !strings.Contains(p, "📄 zsh") || strings.Contains(p, "📄 make") {
		t.Fatalf("no 📄 before the offering tab's name:\n%s", p)
	}
	rows := strings.Split(p, "\n")
	if !strings.Contains(rows[5], "↗ 日本語") || strings.Contains(rows[3], "↗") || strings.Contains(rows[7], "↗") {
		t.Fatalf("↗ isn't before the name of just the tab with found files:\n%s", p)
	}
	if strings.Contains(rows[1], "↗") {
		t.Fatalf("↗ shows beside 📄 while the offer waits:\n%s", p)
	}
}

func foundTabs() []protocol.TabInfo {
	tabs := slices.Clone(lookTabs)
	tabs[1].Found = 1
	tabs[1].FoundItems = []protocol.FoundItem{
		{ID: "o1", Path: "/home/me/inout/README.md", Picked: "viewed"},
		{ID: "o2", Path: "/home/me/inout/docs/plan.md", Line: 4, Picked: "not opened"},
	}
	return tabs
}

// f in the tab bar on a tab with two found files lists them, newest first;
// a number brings back that one's pop-up, at once, and picking from it
// updates that item.
func TestFoundListsTwo(t *testing.T) {
	offScreen(t, "the tab bar's found list")
	h := start(t, testSettings(t), 120, 30, foundTabs())
	h.srv.take()
	h.press("ctrl+shift+b", "j", "f")
	p := h.plain()
	one, two := strings.Index(p, "1  /home/me/inout/docs/plan.md"), strings.Index(p, "2  /home/me/inout/README.md")
	if one < 0 || two < 0 || two < one {
		t.Fatalf("the found list:\n%s", p)
	}
	h.press("2")
	if p := h.plain(); !strings.Contains(p, "Don't open") || !strings.Contains(p, "README.md") {
		t.Fatalf("2 should bring back README.md's pop-up:\n%s", p)
	}
	h.press("e")
	if p := picked(t, h); p.Tab != "b" || p.ID != "o1" || p.Choice != "edit" || p.Text != "viewed" {
		t.Fatalf("pick %+v", p)
	}
}

// Esc in the list goes back to the bar; with one found file f shows its
// pop-up straight away.
func TestFoundEscAndOne(t *testing.T) {
	offScreen(t, "the tab bar's found list")
	tabs := foundTabs()
	h := start(t, testSettings(t), 120, 30, tabs)
	h.press("ctrl+shift+b", "j", "f", "esc")
	if p := h.plain(); !strings.Contains(p, "Tab bar") || strings.Contains(p, "README.md") {
		t.Fatalf("esc should go back to the bar:\n%s", p)
	}
	tabs[1].FoundItems = tabs[1].FoundItems[:1]
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	h.press("f")
	if p := h.plain(); !strings.Contains(p, "Don't open") || !strings.Contains(p, "README.md") {
		t.Fatalf("f with one found file should show its pop-up:\n%s", p)
	}
	h.press("esc")
	h.srv.none(t, protocol.TypePick)
	if p := h.plain(); !strings.Contains(p, "Tab bar") {
		t.Fatalf("esc in a pop-up from f goes back to the bar:\n%s", p)
	}
	h.press("f", "n")
	if p := picked(t, h); p.ID != "o1" || p.Choice != "no" {
		t.Fatalf("pick %+v", p)
	}
}

// A close confirmation draws over a dimmed screen, its box undimmed.
func TestConfirmDrawsOverADimmedScreen(t *testing.T) {
	h, _ := noteHarness(t)
	before := screenOfView(h)
	h.press("ctrl+b", "x")
	if !strings.Contains(h.plain(), "Close stage 1 plan?") {
		t.Fatalf("no confirmation:\n%s", h.plain())
	}
	after := screenOfView(h)
	ox, oy := h.m.tabOrigin()
	for _, c := range []struct {
		what string
		x, y int
	}{{"the bar", 3, 1}, {"the tab's first row", ox, oy}} {
		if sameColour(before.CellAt(c.x, c.y).Style.Fg, after.CellAt(c.x, c.y).Style.Fg) {
			t.Errorf("%s isn't dimmed", c.what)
		}
	}
	x, y := at(t, h, "Close stage 1 plan?")
	wantCell(t, after, "the title", x, y, theme.Default().Accent, nil)
}

// The key popup never dims what's under it.
func TestKeyPopupDoesntDim(t *testing.T) {
	h, _ := noteHarness(t)
	before := screenOfView(h)
	h.press("ctrl+b")
	after := screenOfView(h)
	ox, oy := h.m.tabOrigin()
	if !sameColour(before.CellAt(ox, oy).Style.Fg, after.CellAt(ox, oy).Style.Fg) {
		t.Error("the key popup dimmed the tab")
	}
}

// A tab keeps ten found files: 0 picks the tenth.
func TestFoundZeroIsTheTenth(t *testing.T) {
	offScreen(t, "the tab bar's found list")
	tabs := slices.Clone(lookTabs)
	for i := range 10 {
		tabs[1].FoundItems = append(tabs[1].FoundItems, protocol.FoundItem{ID: "o" + string(rune('a'+i)), Path: "/home/me/f" + string(rune('a'+i)) + ".md", Picked: "copied"})
	}
	h := start(t, testSettings(t), 120, 30, tabs)
	h.press("ctrl+shift+b", "j", "f")
	if p := h.plain(); !strings.Contains(p, "0  /home/me/fa.md") || !strings.Contains(p, "1-9, 0 pick") {
		t.Fatalf("the found list:\n%s", p)
	}
	h.press("0", "n")
	if p := picked(t, h); p.ID != "oa" {
		t.Fatalf("pick %+v", p)
	}
}

// Picking a waiting offer from the found list deals with it: its own
// pop-up doesn't show after.
func TestFoundPickOfAWaitingOffer(t *testing.T) {
	offScreen(t, "the tab bar's found list")
	h, now := noteHarness(t)
	tabs := slices.Clone(lookTabs)
	tabs[1].Offering, tabs[1].Found = true, 1
	tabs[1].FoundItems = []protocol.FoundItem{{ID: "o1", Path: offerPath}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	h.press("ctrl+shift+b")
	h.server(offerMsg("o1"))
	h.press("f", "y")
	if p := picked(t, h); p.ID != "o1" || p.Text != "" {
		t.Fatalf("pick %+v", p)
	}
	*now = now.Add(time.Second)
	h.press("esc")
	if strings.Contains(h.plain(), "Don't open") {
		t.Fatalf("the offer showed after it was picked from the list:\n%s", h.plain())
	}
}
