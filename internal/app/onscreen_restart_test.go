package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A project's harness that has exited is asked for again by its row (enter and
// a click) and by its key, once however fast they come.
func TestAnExitedHarnessIsAskedForAgain(t *testing.T) {
	onRow := func(h *harness) {
		h.m.Focus(BlockList)
		rows := colRows(h)
		h.m.shell.list.put(rows, slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrHarness }))
	}
	for how, do := range map[string]func(h *harness){
		"enter":       func(h *harness) { onRow(h); h.press("enter") },
		"enter twice": func(h *harness) { onRow(h); h.press("enter"); h.m.Focus(BlockList); h.press("enter") },
		"click": func(h *harness) {
			for y, l := range strings.Split(h.plain(), "\n") {
				if i := strings.Index(l, "✳ Project harness"); i >= 0 {
					h.clicked(len([]rune(l[:i]))+3, y)
					return
				}
			}
			h.t.Fatal("no Project harness row on screen")
		},
		"ctrl+shift+s": func(h *harness) { h.press("ctrl+shift+s") },
		"prefix S":     func(h *harness) { h.press("ctrl+b", "S") },
	} {
		t.Run(how, func(t *testing.T) {
			h := listWindow(t, "a1")
			without(h, "am")
			if r := rowWith(t, colRows(h), projectHarnessName); r.Tab != "" || !r.Selectable {
				t.Fatalf("the row is %+v", r)
			}
			h.srv.take()
			do(h)
			asks := 0
			for _, m := range h.srv.take() {
				if m.Type == protocol.TypeHarness && m.Project == "pa" {
					asks++
				}
			}
			if asks != 1 {
				t.Errorf("asked for Alpha's harness %d times, want once; the bottom bar says %q", asks, h.m.notice)
			}
		})
	}
}

// Moving onto its row and past it starts nothing, and says how to.
func TestAnExitedHarnessIsNotStartedInPassing(t *testing.T) {
	h := listWindow(t, "a1")
	without(h, "am")
	h.m.Focus(BlockList)
	h.srv.take()
	h.press("g", "g", "j") // past the PROJECT heading
	if want := "Alpha's harness isn't running. Enter starts it."; h.m.notice != want {
		t.Errorf("on its row the bar says %q, want %q", h.m.notice, want)
	}
	h.press("j", "k")
	h.srv.none(t, protocol.TypeHarness)
}

// Its key starts it from the project float too, whichever tab that's on: the
// float goes and it comes in the main area.
func TestAnExitedHarnessFromTheProjectFloat(t *testing.T) {
	for name, keys := range map[string][]string{"its own tab": nil, "another tab": {"ctrl+b", "3"}} {
		h := listWindow(t, "a1")
		without(h, "am")
		h.press(`ctrl+\`)
		h.press(keys...)
		h.srv.take()
		h.press("ctrl+shift+s")
		if m := h.srv.last(t, protocol.TypeHarness); m.Project != "pa" || h.m.openScope() != nil {
			t.Errorf("%s: asked %+v with the float up %v", name, m, h.m.openScope() != nil)
		}
	}
}

// An archived project's isn't started: the bar says there is none.
func TestAnArchivedProjectsHarnessIsNotStarted(t *testing.T) {
	h := listWindow(t, "a1")
	projects := slices.Clone(listProjects)
	for i := range projects {
		projects[i].Archived = projects[i].ID == "pa"
	}
	tabs := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "am" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "pa"})
	h.srv.take()
	h.press("ctrl+shift+s")
	h.srv.none(t, protocol.TypeHarness)
}
