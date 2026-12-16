package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// pickerText is the picker's rows as drawn, edges and trailing space cut.
func pickerText(t *testing.T, h *harness) []string {
	t.Helper()
	box, _, _ := h.m.pickerBox()
	if box == "" {
		t.Fatalf("no picker in\n%s", h.plain())
	}
	var rows []string
	for _, l := range strings.Split(ansi.Strip(box), "\n") {
		rows = append(rows, strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│")))
	}
	return rows
}

func TestPickerListsProjectsAndTopLevel(t *testing.T) {
	h := pickerWindow(t, "1b1")
	h.press("ctrl+b", "o")
	if h.m.mode != modeProjectPicker {
		t.Fatalf("prefix then o left the window in mode %v", h.m.mode)
	}
	rows := pickerText(t, h)
	// Border, "Top level", the two live projects with the waiting count,
	// then the border and footer: the archived project is left out.
	want := []string{"Top level", "SD-616 ● 1  here", "SD-700"}
	if len(rows) < 1+len(want) {
		t.Fatalf("picker rows %q", rows)
	}
	for i, w := range want {
		if rows[1+i] != w {
			t.Fatalf("row %d is %q, want %q (all %q)", i, rows[1+i], w, rows)
		}
	}
	if strings.Contains(strings.Join(rows, "\n"), "Old work") {
		t.Fatalf("the archived project is listed: %q", rows)
	}
	if h.m.picker.list.sel != 1 {
		t.Fatalf("the highlight starts on row %d, want the window's project (1)", h.m.picker.list.sel)
	}
}

func TestPickerSwitches(t *testing.T) {
	h := pickerWindow(t, "1b1")
	h.srv.take()
	h.press("ctrl+b", "o", "j", "enter") // SD-616 -> SD-700
	if p := h.srv.last(t, protocol.TypeProject); p.Project != "sd-700" {
		t.Fatalf("enter on SD-700 sent %+v", p)
	}
	if h.m.mode != modeTab || h.m.picker != nil {
		t.Fatalf("mode %v, picker %v after enter", h.m.mode, h.m.picker)
	}

	h.press("ctrl+b", "o", "g", "g", "enter")
	if p := h.srv.last(t, protocol.TypeProject); p.Project != "" {
		t.Fatalf("enter on the top level sent %+v", p)
	}

	// Esc, and the prefix then o again, close it and send nothing.
	h.press("ctrl+b", "o", "esc")
	h.press("ctrl+b", "o", "ctrl+b", "o")
	if h.m.mode != modeTab {
		t.Fatalf("mode %v after closing", h.m.mode)
	}
	h.srv.none(t, protocol.TypeProject)
	h.srv.none(t, protocol.TypeMoveTab)
}

// pickerWindow is a 120×30 window on tab on with homeTabs and homeProjects.
func pickerWindow(t *testing.T, on string) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := startWith(t, Options{Settings: s}, 120, 30, nil)
	h.m.openOn = on // as the window opening on a tab that needs A does
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: homeTabs, Projects: homeProjects, Project: projectOf(on)})
	h.srv.take()
	return h
}

// homeTabs is treeTabs with their Claudes running, as they are once started.
var homeTabs = func() []protocol.TabInfo {
	out := slices.Clone(treeTabs)
	for i := range out {
		out[i].Running = out[i].Kind == "claude"
	}
	return out
}()

// homeProjects is treeProjects with an archived project after them.
var homeProjects = append(slices.Clone(treeProjects), protocol.ProjectInfo{ID: "old", Name: "SD-500 Old work", Archived: true})

// projectOf is the project of treeTabs' tab id.
func projectOf(id string) string {
	for _, t := range treeTabs {
		if t.ID == id {
			return t.ProjectID
		}
	}
	return ""
}
