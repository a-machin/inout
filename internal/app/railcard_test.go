package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// onRail puts the pointer on the rail's row called id.
func onRail(t *testing.T, h *harness, id string) (y int) {
	t.Helper()
	i := slices.IndexFunc(h.m.railRows(), func(r col1Row) bool { return r.ID == id })
	if i < 0 {
		t.Fatalf("no row %q in the rail", id)
	}
	y = 1 + i
	h.point(2, y)
	return y
}

func TestTheRailSaysWhatARowIs(t *testing.T) {
	h := narrowWindow(t, 100)
	if strings.Contains(h.plain(), "Decisions revamp ") && h.m.railCard() != "" {
		t.Fatal("a card with the pointer nowhere")
	}
	for id, want := range map[string][]string{
		"dec":       {"Decisions revamp", "● 1 needs you · ◌ 3 working", "● 5J1 Esc back to Claude  2m"},
		"book":      {"book-clue-dev catch-up", "✦ 1 flagged", "✦ R1 release.sh  9m"},
		"ab616":     {"AB-616 Session policy", "◌ 1 working"},
		"gen":       {"General", "✓ 1 done"},
		harnessRow:  {mainHarnessName, "✓ 1 done"},
		topLevelRow: {"Top level", "◌ 1 working"},
		repoRow(""): {"No repo", "4 projects"},
	} {
		y := onRail(t, h, id)
		card := h.m.railCard()
		for _, w := range want {
			if !strings.Contains(ansi.Strip(card), w) {
				t.Errorf("%s: no %q in\n%s", id, w, ansi.Strip(card))
			}
		}
		if row := strings.Split(h.plain(), "\n")[y]; y+strings.Count(card, "\n") < h.m.shellLayout().Rail.H && !strings.Contains(row, want[0]) {
			t.Errorf("%s: its name isn't beside it: %q", id, row)
		}
	}
}

// Only the pointer on a row brings it, and it's gone with that.
func TestTheRailsCardGoesWithThePointer(t *testing.T) {
	h := narrowWindow(t, 100)
	y := onRail(t, h, "dec")
	if h.point(1, y) {
		t.Error("a move along the same row reached the window")
	}
	h.point(50, y)
	if h.m.railCard() != "" {
		t.Error("it stayed once the pointer had left")
	}
	onRail(t, h, "dec")
	h.press("x")
	if h.m.railCard() != "" {
		t.Error("it stayed over what's being typed")
	}
	onRail(t, h, "dec")
	h.press("ctrl+shift+b")
	h.point(2, y)
	if h.m.railCard() != "" {
		t.Error("it's up with the projects list out")
	}
}

// However many wait, it stays small and inside the window.
func TestTheRailsCardStaysSmall(t *testing.T) {
	h := narrowWindow(t, 100)
	tabs, projects := s01Tabs(), s01Projects()
	for _, n := range []string{"Oven timer", "Bread list", "Flour order", "A very long name for a session about the kitchen door"} {
		tabs = append(tabs, protocol.TabInfo{ID: n, Name: n, Kind: "claude", ProjectID: "tick", State: "needs_you", Since: time.Now().Unix()})
	}
	for i := range projects {
		if projects[i].ID == "tick" {
			projects[i].NeedsYou = 4
		}
	}
	h.tabs(projects, tabs, "1a1")
	h.resize(86, 24)
	onRail(t, h, "tick")
	if h.m.railCard() == "" { // behind the arrow
		h.point(2, h.m.shellLayout().Rail.H-2)
	}
	h.resize(100, 50)
	onRail(t, h, "tick")
	card := ansi.Strip(h.m.railCard())
	if n := strings.Count(card, "\n") + 1; n > 7 || !strings.Contains(card, "and 1 more") {
		t.Errorf("%d rows:\n%s", n, card)
	}
}

func TestTheRailsArrowSaysHowManyMore(t *testing.T) {
	h := narrowWindow(t, 100)
	h.resize(100, 12)
	h.point(2, h.m.shellLayout().Rail.H-2)
	if card := ansi.Strip(h.m.railCard()); !strings.Contains(card, "more below") || !strings.Contains(card, "✦ 1 flagged") {
		t.Errorf("the arrow says\n%s", card)
	}
}

func TestTheRailsCardLook(t *testing.T) {
	h := narrowWindow(t, 100)
	onRail(t, h, "dec")
	golden(t, h, "narrow-rail-card")
}

// A shell in a session's float counts for that session's project, so it's
// named there too, and the cursor doesn't blink through the card.
func TestTheRailsCardNamesAFloatsShell(t *testing.T) {
	h := narrowWindow(t, 100)
	h.m.floats = append(h.m.floats, protocol.TabInfo{ID: "f1", Name: "Loaf shell", Kind: "claude", FloatOf: "1a1", State: "needs_you", Since: col1Now.Unix() - 60})
	for id, want := range map[string]bool{"dec": true, topLevelRow: false} {
		i := slices.IndexFunc(h.m.railRows(), func(r col1Row) bool { return r.ID == id })
		if got := h.m.inRailRow(h.m.railRows()[i], h.m.floats[len(h.m.floats)-1]); got != want {
			t.Errorf("%s: %v, want %v", id, got, want)
		}
	}
	onRail(t, h, "dec")
	_, r := h.m.railCardAt()
	ox, oy := h.m.termOrigin()
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "1a1", Rows: 40, Full: true, Lines: map[int]string{}, Cursor: &protocol.Cursor{X: r.X + 2 - ox, Y: r.Y + 1 - oy}})
	if h.m.cursor() != nil {
		t.Error("the cursor shows on the card")
	}
	h.point(60, 30)
	if h.m.cursor() == nil {
		t.Error("the cursor doesn't come back")
	}
}
