package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// Left and right don't change the theme from the list, as a press would save
// one that hasn't been seen. Enter lists them.
func TestThemeIsChosenFromItsList(t *testing.T) {
	h, path := settingsPageHarness(t, `{}`)
	goToRow(t, h, "Theme")
	if r := pageRow(t, h, "Theme"); !strings.Contains(r, "Dark ›") || strings.Contains(r, "‹") {
		t.Errorf("row %q", r)
	}
	for _, hint := range (settingsPlace{}).Hints(h.m) {
		if hint.Label == "change" {
			t.Error("the bar says left and right change it")
		}
	}
	h.press("right", "left")
	if v := fileValue(t, path, "theme"); v != "" {
		t.Errorf("left and right wrote %s", v)
	}
	h.press("enter")
	if h.m.themes == nil {
		t.Error("enter didn't list them")
	}
}

// The switch makes one theme a pair, each side has its own row, and off is the
// theme that shows.
func TestSwitchingWithLightAndDark(t *testing.T) {
	h, path := settingsPageHarness(t, `{"theme": "nord"}`)
	goToRow(t, h, "Switch with light and dark mode")
	h.press("left")
	if v := fileValue(t, path, "theme"); v != `{"light":"light","dark":"nord"}` {
		t.Fatalf("on wrote %s", v)
	}
	if r := h.m.rowNow(); r.key != pairKey || !r.changed {
		t.Errorf("then on %q", r.label)
	}
	pageRow(t, h, "Theme in light mode")
	goToRow(t, h, "Theme in dark mode")
	h.press("enter")
	p := h.m.themes
	if p == nil || p.all[p.sel].ID != "nord" {
		t.Fatal("it isn't on the dark side's")
	}
	for i, r := range p.all {
		if r.ID == "dark" {
			p.sel = i
		}
	}
	h.press("enter")
	if v := fileValue(t, path, "theme"); v != `{"light":"light","dark":"dark"}` {
		t.Fatalf("choosing the dark side's wrote %s", v)
	}
	h.press("esc")
	if h.m.themes != nil || !h.m.placeShowing() {
		t.Error("it should be back in the settings")
	}
	shows := h.m.look.id
	goToRow(t, h, "Switch with light and dark mode")
	h.press("right")
	if v := fileValue(t, path, "theme"); v != `"`+shows+`"` {
		t.Errorf("off wrote %s with %s showing", v, shows)
	}
}

// One esc too many as Settings closes doesn't reach the session.
func TestOneEscTooManyIsDropped(t *testing.T) {
	esc := func(h *harness) int {
		n := 0
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeKey && m.Key != nil && m.Key.Code == 27 {
				n++
			}
		}
		return n
	}
	for _, c := range []struct {
		name  string
		wait  int // ms after closing
		keys  []string
		sent  bool
		close []string
	}{
		{"at once", 0, []string{"esc"}, false, []string{"esc", "esc"}},
		{"two at once", 100, []string{"esc", "esc"}, false, []string{"esc", "esc"}},
		{"later", 500, []string{"esc"}, true, []string{"esc", "esc"}},
		{"after another key", 0, []string{"x", "esc"}, true, []string{"esc", "esc"}},
		{"closed by its key", 0, []string{"esc"}, true, []string{"ctrl+shift+,"}},
	} {
		h, _ := settingsPageHarness(t, `{}`)
		now := clocked(h)
		h.press(c.close...)
		if h.m.placeShowing() {
			t.Fatalf("%s: still open", c.name)
		}
		if esc(h) != 0 {
			t.Errorf("%s: closing it sent an esc", c.name)
		}
		*now = now.Add(time.Duration(c.wait) * time.Millisecond)
		h.press(c.keys...)
		if got := esc(h) > 0; got != c.sent {
			t.Errorf("%s: an esc sent is %v", c.name, got)
		}
	}
	h, _ := settingsPageHarness(t, `{}`)
	clocked(h)
	h.press("esc", "esc")
	h.srv.take()
	h.press("x")
	if got := h.srv.take(); len(got) == 0 {
		t.Error("another key just after was held")
	}
}

// Each way out of a box with something typed keeps it, or asks first.
func TestEachWayOutKeepsWhatsTyped(t *testing.T) {
	const typed = " and more"
	for _, box := range []string{"What it's for", "Model for new sessions"} {
		for _, c := range []struct {
			way  string
			do   func(h *harness)
			back func(h *harness)
		}{
			{"a click on another row", func(h *harness) { clickOn(t, h, "Desktop notifications", 2) }, nil},
			{"a click on a group", func(h *harness) { clickOn(t, h, "Look", 1) }, nil},
			{"a click on the finding line", func(h *harness) { clickOn(t, h, "⌕", 3) }, nil},
			{"a click outside", func(h *harness) { h.clicked(0, h.m.h-3) }, func(h *harness) { h.press("ctrl+b", ".") }},
			{"its key", func(h *harness) { h.press("ctrl+shift+,") }, func(h *harness) { h.press("ctrl+shift+,") }},
			{"the main settings' key and back", func(h *harness) { h.press("ctrl+b", ",") }, func(h *harness) { h.press("ctrl+b", ",") }},
			{"another tab of the float", func(h *harness) { h.m.openScope().show(h.m, h.m.openScope().tabs(h.m)[0].Name) }, func(h *harness) { h.m.openScope().show(h.m, settingsTab) }},
			{"the float closing", func(h *harness) { h.m.CloseFloat() }, func(h *harness) { h.press("ctrl+b", ".") }},
			{"closing and opening the main settings", func(h *harness) { h.m.CloseFloat() }, func(h *harness) { h.press("ctrl+b", ",") }},
			{"the wheel", func(h *harness) {
				in := h.m.openScope().Inner(h.m)
				h.update(tea.MouseWheelMsg{X: in.X + 30, Y: in.Y + 6, Button: tea.MouseWheelDown})
			}, nil},
		} {
			h := projectPage(t, own("about", "Panes"), own("model", "fast"))
			h.update(tea.WindowSizeMsg{Width: 160, Height: 45})
			for _, r := range h.m.settingsPage.rows { // in its group, with other rows to click
				if r.label == box && r.project != "" {
					h.m.placeSelect(r.id())
				}
			}
			h.press("enter", "enter")
			h.typed(typed)
			c.do(h)
			if c.back != nil && !h.m.placeShowing() || c.back != nil && strings.Contains(c.way, "another tab") {
				c.back(h)
			}
			if p := h.m.settingsPage; !h.m.placeShowing() || !p.typing() || !strings.HasSuffix(p.typed(), typed) {
				t.Errorf("%s: %s lost it", box, c.way)
			}
			h.srv.take()
		}
	}
}
