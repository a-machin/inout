package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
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
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "other" {
		t.Fatalf("enter on SD-700 sent %+v", s)
	}
	if h.m.mode != modeTab || h.m.picker != nil {
		t.Fatalf("mode %v, picker %v after enter", h.m.mode, h.m.picker)
	}

	h.press("ctrl+b", "o", "g", "g", "enter")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "loose" {
		t.Fatalf("enter on the top level sent %+v", s)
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

// pick opens the picker and picks project.
func pick(h *harness, project string) {
	h.t.Helper()
	h.press("ctrl+b", "o")
	h.m.picker.list.sel = slices.IndexFunc(h.m.picker.rows, func(r pickRow) bool { return r.project == project })
	h.press("enter")
}

// What's typed before the server answers is for the project picked, not the
// session A left.
func TestTypingAfterPickingAProject(t *testing.T) {
	for _, everything := range []bool{false, true} {
		h := stepWindow(t, "a1")
		if everything {
			h.m.SelectEverything()
		}
		h.m.Focus(BlockTerminal)
		h.srv.take()
		pick(h, "pb")
		h.press("x")
		h.update(tea.PasteMsg{Content: "pasted"})
		var to []string
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
				to = append(to, m.Tab)
			}
		}
		if !slices.Equal(to, []string{"b3", "b3"}) {
			t.Errorf("what was typed went to %q, want Beta's first session", to)
		}
		h.tabs(stepProjects, placeTabs(), "b3")
		wantPlace(t, h, "picking Beta", ScopeProject, "pb", "b3", BlockTerminal)
	}
}

// Picking the project A is in leaves them on the tab they're on.
func TestPickingTheProjectYoureIn(t *testing.T) {
	for _, on := range []string{"h", "am", "a1"} {
		h := stepWindow(t, on)
		was := h.m.Selection()
		pick(h, was.Project)
		h.answerAll()
		wantPlace(t, h, "picking it", ScopeProject, was.Project, on, BlockTerminal)
	}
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
