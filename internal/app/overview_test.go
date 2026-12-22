package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

var overviewProjects = []protocol.ProjectInfo{{ID: "p", Name: "Plugins"}, {ID: "q", Name: "Release"}}

// overviewTabs is n sessions over two projects and the top level, the third
// working, the fourth done and the fifth waiting.
func overviewTabs(n int) []protocol.TabInfo {
	var out []protocol.TabInfo
	for i := range n {
		t := protocol.TabInfo{ID: "s" + strconv.Itoa(i), Name: "session " + strconv.Itoa(i), Kind: "claude", Running: true, Order: i,
			ProjectID: []string{"p", "q", ""}[i%3], Branch: "feat/x" + strconv.Itoa(i)}
		switch i {
		case 2:
			t.State = "working"
		case 3:
			t.State = "done"
		case 4:
			t.State, t.NeedsYou = "needs_you", "Push to main?"
		}
		out = append(out, t)
	}
	return out
}

func overviewWindow(t *testing.T, w, h, n int) *harness {
	t.Helper()
	hs := col1Window(t, overviewProjects, overviewTabs(n), "s0")
	hs.update(windowSize(w, h))
	hs.press("ctrl+b", "w")
	return hs
}

func overview(h *harness) *overviewPage {
	h.t.Helper()
	p, ok := h.m.shell.float.(*overviewPage)
	if !ok {
		h.t.Fatalf("the overview isn't up:\n%s", h.plain())
	}
	return p
}

func TestOverviewShowsEverySession(t *testing.T) {
	h := overviewWindow(t, 160, 50, 6)
	o := overview(h)
	// The open one, the waiting one, the visited, then the rest.
	if got := o.cards(h.m); got[0] != "s0" || got[1] != "s4" || len(got) != 6 {
		t.Fatalf("order %v", got)
	}
	out := h.plain()
	for _, want := range []string{"Global › Overview", "Plugins · session 0", "Top level · session 2", "needs you", "Push to main?", "feat/x4", " All 6 "} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
	for i, l := range strings.Split(out, "\n") {
		if ansi.StringWidth(l) > 160 {
			t.Fatalf("line %d is too wide", i)
		}
	}
	h.press("ctrl+b", "w")
	if h.m.shell.float != nil {
		t.Fatal("the same key should close it")
	}
}

func TestOverviewColumnsAndPages(t *testing.T) {
	for w, cols := range map[int]int{59: 1, 100: 2, 160: 3} {
		h := overviewWindow(t, w, 40, 12)
		if got := overview(h).columns(h.m); got != cols {
			t.Errorf("at %d columns, %d cards across, want %d", w, got, cols)
		}
	}
	h := overviewWindow(t, 100, 30, 12)
	o := overview(h)
	first := o.visible(h.m)
	if len(first) >= 12 {
		t.Fatalf("all %d shown at once", len(first))
	}
	asked := snapAsks(h.srv.take())
	if len(asked) != len(first) {
		t.Fatalf("asked for %d screens with %d cards in view", len(asked), len(first))
	}
	h.press("pgdown")
	if slices.Equal(o.visible(h.m), first) {
		t.Fatal("pgdown did not page")
	}
	h.press("pgup")
	if !slices.Equal(o.visible(h.m), first) {
		t.Fatal("pgup did not page back")
	}
}

func TestOverviewFilters(t *testing.T) {
	h := overviewWindow(t, 160, 50, 6)
	o := overview(h)
	for _, want := range [][]string{{"s4"}, {"s2"}, {"s3"}} {
		h.press("f")
		if got := o.cards(h.m); !slices.Equal(got, want) {
			t.Fatalf("filtered to %v, want %v", got, want)
		}
	}
	h.press("f")
	if len(o.cards(h.m)) != 6 {
		t.Fatal("f should come round to All")
	}
}

func TestOverviewOrderStaysWhileOpen(t *testing.T) {
	h := overviewWindow(t, 160, 50, 6)
	o := overview(h)
	before := slices.Clone(o.cards(h.m))
	tabs := overviewTabs(6)
	tabs[5].State, tabs[5].NeedsYou = "needs_you", "Now me"
	h.tabs(overviewProjects, tabs, "s0")
	if !slices.Equal(o.cards(h.m), before) {
		t.Fatalf("cards moved: %v then %v", before, o.cards(h.m))
	}
}

func TestOverviewMovesOpensAndPeeks(t *testing.T) {
	h := overviewWindow(t, 160, 50, 6)
	o := overview(h)
	h.press("l")
	h.srv.take()
	h.press("space")
	if p, ok := h.m.shell.float.(*peekFloat); !ok || p.tab() != "s4" {
		t.Fatalf("space did not peek the card")
	}
	h.press("esc")
	if h.m.shell.float != o {
		t.Fatal("esc on the peek should go back to the overview")
	}
	h.press("enter")
	if h.m.shell.float != nil || h.m.focused != "s4" || h.m.shell.focus != BlockTerminal {
		t.Fatalf("enter: focused %q, float %v", h.m.focused, h.m.shell.float)
	}
}

func TestOverviewClicks(t *testing.T) {
	h := overviewWindow(t, 160, 50, 6)
	o := overview(h)
	x, y := cellOf(t, h, "Plugins · session 3")
	h.clicked(x, y+1)
	if h.m.shell.float != o || o.selected(h.m) != "s3" {
		t.Fatalf("a click should select the card, got %q", o.selected(h.m))
	}
	h.clicked(x, y+1)
	if h.m.focused != "s3" {
		t.Fatalf("a second click should open it, on %q", h.m.focused)
	}
}

func TestOverviewIsARowOfEverything(t *testing.T) {
	h := overviewWindow(t, 160, 50, 6)
	h.press("esc")
	h.m.SelectEverything()
	h.press("ctrl+shift+b")
	x, y := cellOf(t, h, "Overview")
	h.clicked(x, y)
	overview(h)
	h.press("ctrl+shift+n", "ctrl+shift+n")
	if h.m.shell.float != nil {
		t.Fatalf("next leaves the page, got %v", h.m.shell.float.Name())
	}
	h.press("ctrl+shift+p")
	if h.m.shell.float != nil {
		t.Fatalf("a step from a session opened %v", h.m.shell.float.Name())
	}
}

// cellOf is where text is first drawn.
func cellOf(t *testing.T, h *harness, text string) (x, y int) {
	t.Helper()
	for y, l := range strings.Split(h.plain(), "\n") {
		if at := strings.Index(l, text); at >= 0 {
			return ansi.StringWidth(l[:at]), y
		}
	}
	t.Fatalf("no %q:\n%s", text, h.plain())
	return 0, 0
}

func windowSize(w, h int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: h} }
