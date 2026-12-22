package app

import (
	"fmt"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A waiting harness opens the same way from the notifications list
// (enter and a click), its toast (a click and ctrl+shift+g), and ctrl+shift+g
// with no toast: the main one as its float, a project's in the main area.
func TestAWaitingHarnessOpensTheSameFromEverywhere(t *testing.T) {
	ways := map[string]func(t *testing.T, h *harness, id string){
		"list, enter": func(t *testing.T, h *harness, id string) {
			h.m.toast = nil
			h.press("ctrl+b", "N", "enter")
		},
		"list, click": func(t *testing.T, h *harness, id string) {
			h.m.toast = nil
			h.press("ctrl+b", "N")
			h.clicked(noteListAt(h).X+4, noteListRowAt(t, h, "which branch?"))
		},
		"toast, click": func(t *testing.T, h *harness, id string) {
			r := h.m.overlayRect(toastOverlay{})
			if r.W == 0 {
				t.Fatal("no toast")
			}
			h.clicked(r.X+4, r.Y+1)
		},
		"toast, ctrl+shift+g": func(t *testing.T, h *harness, id string) { h.press("ctrl+shift+g") },
		"no toast, ctrl+shift+g": func(t *testing.T, h *harness, id string) {
			h.m.toast = nil
			h.press("ctrl+shift+g")
		},
	}
	for _, on := range []string{"a1", "b1"} {
		for _, id := range []string{"h", "am"} {
			for name, way := range ways {
				t.Run(fmt.Sprintf("%s from %s by %s", id, on, name), func(t *testing.T) {
					h := listWindow(t, on)
					list := func(asks bool) {
						tabs := quietTabs()
						if i := tabIndex(tabs, id); asks {
							tabs[i] = needsYou(tabs[i], h.m.now().Unix()-60)
						}
						h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: projectIn(on)})
					}
					list(false)
					list(true)
					way(t, h, id)
					if h.m.notesShowing() {
						t.Error("the list is still up")
					}
					if id == "h" {
						if harnessUp(h) == nil || h.m.Selection().Tab != on {
							t.Errorf("float %v over %q, want the main harness's float over %s", h.m.OpenFloatNow(), h.m.Selection().Tab, on)
						}
						return
					}
					if h.m.OpenFloatNow() != nil || h.m.focused != "am" {
						t.Errorf("float %v over %q, want am in the main area", h.m.OpenFloatNow(), h.m.focused)
					}
				})
			}
		}
	}
}

// With the main harness already in the main area, its row in the list goes to
// it there, not to a float of it over itself.
func TestMainHarnessInTheMainAreaStaysThere(t *testing.T) {
	h := listWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: waiting("h"), Projects: listProjects, Project: "pa"})
	h.m.toast = nil
	h.m.GoToFixed("", "harness")
	answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
	h.press("ctrl+b", "N", "enter")
	if h.m.OpenFloatNow() != nil || h.m.Selection().Tab != "h" || h.m.shell.focus != BlockTerminal || h.m.notesShowing() {
		t.Errorf("on %q with float %v, keys on %v", h.m.Selection().Tab, h.m.OpenFloatNow(), h.m.shell.focus)
	}
}
