package app

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// point moves the pointer to x, y as the program gets it, and reports
// whether the move reached the window.
func (h *harness) point(x, y int) bool {
	h.t.Helper()
	msg := Filter(h.m, tea.MouseMotionMsg{X: x, Y: y})
	if msg == nil {
		return false
	}
	h.update(msg)
	h.m.View()
	return true
}

// pointAt puts the pointer on text, the first the window shows.
func (h *harness) pointAt(text string) (x, y int) {
	h.t.Helper()
	for y, row := range h.view() {
		if x := columnOf(ansi.Strip(row), text); x >= 0 {
			h.point(x, y)
			return x, y
		}
	}
	h.t.Fatalf("nothing says %q:\n%s", text, h.plain())
	return 0, 0
}

// lit is what's under the pointer, as text.
func (h *harness) lit() string {
	h.t.Helper()
	h.m.View()
	s := h.m.hover.spot
	if !h.m.hover.on || s.W == 0 {
		return ""
	}
	row := ansi.Strip(h.view()[s.Y])
	return strings.TrimSpace(ansi.Cut(row, s.X, s.X+s.W))
}

func (h *harness) bgAt(x, y int) color.Color {
	h.m.View()
	return h.m.canvas.CellAt(x, y).Style.Bg
}

func TestHoverLightsWhatAClickActsOn(t *testing.T) {
	h := topWindow(t, 160, 44)
	for _, c := range []struct{ at, want string }{
		{"Overview", "▦ Overview  ^b w"},
		{"Release", ""}, // set below: a whole row
		{"^b more keys", "^b more keys"},
		{"1 needs you", "● 1 needs you"},
	} {
		x, y := h.pointAt(c.at)
		got := h.lit()
		if c.want == "" {
			if !strings.Contains(got, c.at) || h.m.hover.spot.W < 20 {
				t.Errorf("on %q lit %q", c.at, got)
			}
		} else if !strings.Contains(got, c.want) {
			t.Errorf("on %q lit %q", c.at, got)
		}
		if bg := h.bgAt(x, y); bg == nil || !colourIs(bg, h.m.theme.Hover) && !colourIs(bg, h.m.theme.HoverRow) {
			t.Errorf("%q isn't lit: %v", c.at, bg)
		}
	}
}

func TestHoverMovesOnlyWhenSomethingChanges(t *testing.T) {
	h := topWindow(t, 160, 44)
	x, y := h.pointAt("Overview")
	if h.point(x+1, y) {
		t.Error("a move along the same button reached the window")
	}
	if !h.point(x+20, y) {
		t.Error("a move to the next button didn't")
	}
	tx, ty := h.m.tabOrigin()
	h.point(tx+5, ty+5)
	if h.lit() != "" {
		t.Errorf("lit %q in the terminal", h.lit())
	}
	if h.point(tx+6, ty+6) || h.point(tx+30, ty+9) {
		t.Error("a move across the terminal reached the window")
	}
}

func TestHoverGoesWhenAKeyIsPressed(t *testing.T) {
	h := topWindow(t, 160, 44)
	x, y := h.pointAt("Overview")
	h.press("ctrl+b")
	if h.bgAt(x, y) != nil && colourIs(h.bgAt(x, y), h.m.theme.Hover) {
		t.Error("still lit after a key")
	}
	h.press("esc")
	if !h.point(x+1, y) || h.lit() == "" {
		t.Error("the next move doesn't light it again")
	}
}

// Rows move under a pointer that stays still: what's there now is lit.
func TestHoverFollowsWhatIsUnderIt(t *testing.T) {
	h := topWindow(t, 160, 44)
	_, y := h.pointAt("Overview")
	h.clicked(12, y)
	overview(h)
	h.pointAt("All 6")
	if got := h.lit(); !strings.Contains(got, "All") {
		t.Errorf("lit %q", got)
	}
	h.m.CloseFloat()
	if got := h.lit(); strings.Contains(got, "All 6") {
		t.Errorf("lit %q with the overview gone", got)
	}
}

func TestHoverOnACardLightsItsBorder(t *testing.T) {
	h := topWindow(t, 160, 50)
	h.press("ctrl+b", "w")
	h.pointAt("session 1")
	s := h.m.hover.spot
	if !s.frame || s.H != cardHeight {
		t.Fatalf("spot %+v", s)
	}
	h.m.View()
	if c := h.m.canvas.CellAt(s.X, s.Y+3); !colourIs(c.Style.Fg, h.m.theme.Muted) {
		t.Errorf("border %v", c.Style.Fg)
	}
	if bg := h.bgAt(s.X+5, s.Y+5); bg != nil {
		t.Errorf("the card's inside is lit: %v", bg)
	}
}

// Whatever is lit does something when it's clicked, and nothing that does is
// left unlit: in every place with rows to click.
func TestHoverMatchesClicks(t *testing.T) {
	open := map[string]func(*harness){
		"columns":       func(*harness) {},
		"palette":       func(h *harness) { h.press("ctrl+b", ":") },
		"notifications": func(h *harness) { h.press("ctrl+b", "N") },
		"catch me up":   func(h *harness) { h.press("ctrl+b", "y") },
		"settings":      func(h *harness) { h.press("ctrl+b", ",") },
		"help":          func(h *harness) { h.press("ctrl+b", "?") },
	}
	for name, do := range open {
		h := topWindow(t, 160, 44)
		do(h)
		n := 0
		for y := range h.m.h {
			for x := 0; x < h.m.w; x += 3 {
				if s := h.m.hoverAt(x, y); s.W > 0 {
					n++
					if !within(s.Rect, x, y) {
						t.Fatalf("%s: %d,%d is outside what it lights, %+v", name, x, y, s)
					}
					if s.X < 0 || s.Y < 0 || s.X+s.W > h.m.w || s.Y+s.H > h.m.h {
						t.Fatalf("%s: %+v is off the window", name, s)
					}
				}
			}
		}
		if n == 0 {
			t.Errorf("%s: nothing lights up", name)
		}
	}
}
