package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestOverviewFiltersSayHowMany(t *testing.T) {
	h := topWindow(t, 160, 50)
	h.press("ctrl+b", "w")
	row := ansi.Strip(h.view()[2])
	for _, want := range []string{" All 6 ", " Needs you 1 ", " Working 1 ", " Done 1 "} {
		if !strings.Contains(row, want) {
			t.Errorf("no %q in %q", want, row)
		}
	}
	x := columnOf(row, "Needs you 1")
	h.clicked(x, 2)
	if got := overview(h).cards(h.m); len(got) != 1 || got[0] != "s4" {
		t.Errorf("cards %v", got)
	}
}

func TestOverviewPeekButton(t *testing.T) {
	h := topWindow(t, 160, 50)
	h.press("ctrl+b", "w")
	r := overview(h).peekRect(h.m, 1)
	if got := ansi.Cut(ansi.Strip(h.view()[r.Y+1]), r.X, r.X+r.W); got != peekButton {
		t.Fatalf("the button's place says %q", got)
	}
	h.point(r.X+1, r.Y+1)
	if h.lit() != "Peek" {
		t.Errorf("lit %q", h.lit())
	}
	was := h.m.focused
	h.clicked(r.X+1, r.Y+1)
	if _, still := h.m.shell.float.(*overviewPage); still || h.m.shell.float == nil || h.m.focused != was {
		t.Fatalf("float %T, on %q", h.m.shell.float, h.m.focused)
	}
}

func TestPagesCloseByTheirButton(t *testing.T) {
	for _, key := range []string{"w", "y"} {
		h := topWindow(t, 160, 50)
		h.press("ctrl+b", key)
		x := columnOf(ansi.Strip(h.view()[1]), pageClose)
		h.point(x+1, 1)
		if h.lit() != pageClose {
			t.Errorf("%s: lit %q", key, h.lit())
		}
		h.clicked(x+1, 1)
		if h.m.shell.float != nil {
			t.Errorf("%s: still open", key)
		}
	}
}

func TestCatchUpHasTwoLinesWhileTheyFit(t *testing.T) {
	h := topWindow(t, 160, 50)
	h.press("ctrl+b", "y")
	x, y := h.pointAt("session 4 ·")
	page := h.view()
	if !strings.Contains(ansi.Strip(page[y+1]), "Push to main?") || !strings.Contains(ansi.Strip(page[y+1]), "Answer →") {
		t.Fatalf("under it: %q", ansi.Strip(page[y+1]))
	}
	if s := h.m.hover.spot; s.H != 2 || s.Y != y {
		t.Errorf("lit %+v", s)
	}
	h.point(x, y+1)
	if s := h.m.hover.spot; s.H != 2 || s.Y != y {
		t.Errorf("on its second line, lit %+v", s)
	}
	h.clicked(x, y+1)
	if h.m.shell.float != nil {
		t.Error("a click on the second line didn't open it")
	}

	h.update(windowSize(160, 29))
	h.press("ctrl+b", "y")
	p := h.m.shell.float.(*catchupPage)
	if rows := p.lines(h.m); len(rows) > p.room(h.m) {
		t.Errorf("%d lines in %d", len(rows), p.room(h.m))
	}
}
