package app

import (
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"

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

// The prefix then o from the home page leaves it, as every action after
// the prefix does, and drops the picker over the tab.
func TestPickerSwitchesFromHome(t *testing.T) {
	offScreen(t, "Home")
	h := homeWindow(t, "1b1")
	h.press("ctrl+b", "o")
	if h.m.mode != modeProjectPicker || h.m.homeShown() {
		t.Fatalf("mode %v, home shown %v", h.m.mode, h.m.homeShown())
	}
	h.press("j", "enter")
	if p := h.srv.last(t, protocol.TypeProject); p.Project != "sd-700" {
		t.Fatalf("sent %+v", p)
	}
	if h.m.mode != modeTab {
		t.Fatalf("mode %v: the home page should be down", h.m.mode)
	}
}

func TestMoveTabSendsMoveMessage(t *testing.T) {
	offScreen(t, "the tab bar")
	// From the tab bar: 1b1 has a tab under it (sh), which the server
	// moves with it, so the window asks for 1b1 only.
	h := treeWindow(t, Options{}, "sd-616", "1b1", homeTabs)
	h.m.projects = homeProjects
	h.srv.take()
	h.press("ctrl+b", "b", "m")
	if h.m.mode != modeProjectPicker || h.m.picker.move != "1b1" {
		t.Fatalf("m in the tab bar: mode %v, picker %+v", h.m.mode, h.m.picker)
	}
	h.press("j", "enter")
	got := h.srv.take()
	if len(got) != 1 || got[0].Type != protocol.TypeMoveTab || got[0].Tab != "1b1" || got[0].Project != "sd-700" {
		t.Fatalf("sent %+v, want one move-tab of 1b1 to sd-700", got)
	}
	if h.m.mode != modeTabBar {
		t.Fatalf("mode %v: the bar should be back", h.m.mode)
	}

	// To the top level.
	h.press("m", "g", "g", "enter")
	if mv := h.srv.last(t, protocol.TypeMoveTab); mv.Tab != "1b1" || mv.Project != "" {
		t.Fatalf("sent %+v, want 1b1 to the top level", mv)
	}

	// Into the project it is in already sends nothing.
	h.press("m", "enter")
	h.srv.none(t, protocol.TypeMoveTab)

	// The server refusing shows in the notice line.
	h.server(protocol.Message{Type: protocol.TypeError, Text: "SD-700 already has a main agent"})
	if h.m.notice != "SD-700 already has a main agent" {
		t.Fatalf("notice %q", h.m.notice)
	}
}

func TestMoveTabOnHome(t *testing.T) {
	offScreen(t, "Home")
	h := homeWindow(t, "1b1") // the highlight starts on 1b1's row
	h.srv.take()
	h.press("m")
	if h.m.mode != modeProjectPicker || h.m.picker.move != "1b1" || !h.m.homeShown() {
		t.Fatalf("m on home: mode %v, picker %+v", h.m.mode, h.m.picker)
	}
	h.press("j", "enter")
	if mv := h.srv.last(t, protocol.TypeMoveTab); mv.Tab != "1b1" || mv.Project != "sd-700" {
		t.Fatalf("sent %+v", mv)
	}
	if h.m.mode != modeHome {
		t.Fatalf("mode %v: home should be back", h.m.mode)
	}
	// On a project's row, m does nothing.
	h.press("g", "g", "m")
	if h.m.mode != modeHome {
		t.Fatalf("m on the top level row opened %v", h.m.mode)
	}
}

// homeRowXY is where home row id is drawn, in window cells.
func homeRowXY(t *testing.T, h *harness, id string) (x, y int) {
	t.Helper()
	ox, oy := h.m.tabOrigin()
	for n, i := range h.m.homeShownRows() {
		if h.m.homePage.rows[i].id() == id {
			return ox + 5, oy + n - h.m.homePage.top
		}
	}
	t.Fatalf("no home row %q", id)
	return 0, 0
}

func TestDragTabOntoProjectOnHome(t *testing.T) {
	offScreen(t, "Home")
	h := homeWindow(t, "1b1")
	h.srv.take()
	fx, fy := homeRowXY(t, h, "1c1")
	tx, ty := homeRowXY(t, h, "project:sd-700")
	h.update(click(fx, fy))
	h.update(drag(tx, ty))
	h.update(release(tx, ty))
	got := h.srv.take()
	if len(got) != 1 || got[0].Type != protocol.TypeMoveTab || got[0].Tab != "1c1" || got[0].Project != "sd-700" {
		t.Fatalf("sent %+v, want one move-tab of 1c1 to sd-700", got)
	}

	// Onto the top level.
	x0, y0 := homeRowXY(t, h, "top")
	h.update(click(fx, fy))
	h.update(release(x0, y0))
	if mv := h.srv.last(t, protocol.TypeMoveTab); mv.Tab != "1c1" || mv.Project != "" {
		t.Fatalf("sent %+v, want 1c1 to the top level", mv)
	}

	// Onto its own project, onto a session, and from a project's row
	// send nothing.
	px, py := homeRowXY(t, h, "project:sd-616")
	sx, sy := homeRowXY(t, h, "other")
	h.update(click(fx, fy))
	h.update(release(px, py))
	h.update(click(fx, fy))
	h.update(release(sx, sy))
	h.update(click(tx, ty))
	h.update(release(x0, y0))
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
