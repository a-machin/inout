package app

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A click outside an open box only closes it. What's behind, here the project's
// slider in the decisions strip, takes the next one.
func TestAClickOutsideABoxOnlyClosesIt(t *testing.T) {
	boxes := map[string]func(h *harness) func() bool{
		"a float": func(h *harness) func() bool {
			h.m.OpenFloat(&testFloat{name: "f"})
			return func() bool { return h.m.OpenFloatNow() != nil }
		},
		"the sliders": func(h *harness) func() bool {
			h.m.openDecidesHere()
			return func() bool { return h.m.OpenFloatNow() != nil }
		},
		"help": func(h *harness) func() bool {
			h.press("ctrl+shift+?")
			return func() bool { return h.m.OpenFloatNow() != nil }
		},
		"the palette": func(h *harness) func() bool {
			h.press("ctrl+alt+p")
			return func() bool { return h.m.OpenFloatNow() != nil }
		},
		"the global float": func(h *harness) func() bool {
			h.m.OpenScope(GlobalFloat, notesTab)
			return func() bool { return h.m.OpenFloatNow() != nil }
		},
		"the prefix menu": func(h *harness) func() bool {
			h.press("ctrl+b")
			h.m.popupShown = true
			return func() bool { return h.m.mode == modePrefix }
		},
	}
	for name, open := range boxes {
		t.Run(name, func(t *testing.T) {
			h := dockWindow(t)
			h.m.allTabs[tabIndex(h.m.allTabs, "a1")].Kind = "claude"
			said(h, &protocol.Decides{Default: 2})
			// Two places behind it: the last stop of the slider, and a session.
			spots := [][2]int{{40, 12}}
			box := dockBox(h)
			l, _ := h.m.dockDecides(box)
			for x := range box.W {
				if l.actAt(x-footAt) == actStops+3 {
					spots = append(spots, [2]int{box.X + x, box.Y + box.H - 1})
					break
				}
			}
			if len(spots) != 2 {
				t.Fatalf("no slider in the strip's border: %q", l.text())
			}
			tried := 0
			for _, at := range spots {
				isUp := open(h)
				h.update(nil)
				if !isUp() {
					t.Fatal("it didn't open")
				}
				f := h.m.OpenFloatNow()
				if f != nil && within(h.m.slotRect(f), at[0], at[1]) || h.m.overPrefixMenu(at[0], at[1]) {
					for range 2 { // it covers this one
						h.press("esc")
					}
					h.m.closeFloats()
					continue
				}
				tried++
				if s := h.m.hoverAt(at[0], at[1]); s.W > 0 {
					t.Errorf("the pointer at %v lights %+v", at, s)
				}
				h.srv.take()
				was := h.m.focused
				h.clicked(at[0], at[1])
				if isUp() {
					t.Errorf("a click at %v left it open", at)
				}
				if h.m.focused != was {
					t.Errorf("a click at %v went to %q", at, h.m.focused)
				}
				h.srv.none(t, protocol.TypeDecides)
			}
			if tried == 0 {
				t.Error("it covers both places, so nothing was tried")
			}
			h.srv.take()
			h.clicked(spots[1][0], spots[1][1])
			if d := h.srv.last(t, protocol.TypeDecides); d.Index != 4 {
				t.Errorf("with it closed a click on the slider sent %+v", d)
			}
		})
	}
}

// The Changes page isn't a box: a click on a session beside it goes there.
func TestAClickBesideChangesStillGoesThere(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.OpenFloat(&changesFloat{})
	h.clicked(40, 12)
	h.follow(listTabs)
	wantOn(t, h, "pa", "a2", "a click on alpha two beside Changes")
}
