package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// harnessWindow is a window in SD-616 on 1B1, with a clock that only moves
// when the test moves it.
func harnessWindow(t *testing.T) (*harness, *time.Time) {
	t.Helper()
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	h.m.now = func() time.Time { return now }
	return h, &now
}

// dropHarness presses the prefix then S, which drops the top-level harness
// down in a project too, and has the server answer that it is tab h.
func dropHarness(t *testing.T, h *harness) {
	t.Helper()
	h.srv.take()
	h.press("ctrl+b", "S")
	ask := h.srv.last(t, protocol.TypeHarness)
	if ask.ID == "" {
		t.Fatalf("the harness message has no id: %+v", ask)
	}
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "h"})
}

func TestHarnessDropsDown(t *testing.T) {
	h, _ := harnessWindow(t)
	h.server(screenOf("1b1", 27, map[int]string{0: "under-top", 26: "under-bottom"}))
	h.srv.take()
	h.press("ctrl+b", "space")
	ask := h.srv.last(t, protocol.TypeHarness)
	// Nothing shows the harness until the server says which tab it is.
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeShow && len(m.Shown) > 1 {
			t.Fatalf("showed before the server answered: %+v", m)
		}
	}
	if !strings.Contains(h.plain(), "Starting the harness") {
		t.Fatalf("no line while the harness starts:\n%s", h.plain())
	}

	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "h"})
	tabW, tabH := h.m.tabArea()
	boxW, boxH := tabW*80/100, tabH*60/100
	show := h.srv.last(t, protocol.TypeShow)
	// Inside the border, less the title row.
	want := []protocol.ShownTab{{Tab: "1b1", Cols: tabW, Rows: tabH}, {Tab: "h", Cols: boxW - 2, Rows: boxH - 3}}
	if show.Focused != "h" || len(show.Shown) != 2 || show.Shown[0] != want[0] || show.Shown[1] != want[1] {
		t.Fatalf("show %+v, want %+v focused on h", show, want)
	}
	// Centred, from the top of the tab area.
	x, y, w, hh := h.m.harnessRect()
	ox, oy := h.m.tabOrigin()
	if x != ox+(tabW-boxW)/2 || y != oy || w != boxW || hh != boxH {
		t.Fatalf("box at %d,%d %dx%d", x, y, w, hh)
	}
	h.server(screenOf("h", boxH-3, map[int]string{0: "harness-first"}))
	rows := strings.Split(h.plain(), "\n")
	// The title row: the harness's name and the keys that put it away.
	if title := rows[y+1]; !strings.Contains(title, "Harness") || !strings.Contains(title, "^b S hide") || !strings.Contains(title, "esc esc hide") {
		t.Fatalf("title row %q", title)
	}
	if !strings.Contains(rows[y+2], "harness-first") {
		t.Fatalf("the harness isn't in the box:\n%s", strings.Join(rows, "\n"))
	}
	// Nothing is dimmed: the tab under it still shows below the box.
	if !strings.Contains(h.plain(), "under-bottom") || strings.Contains(h.m.View().Content, "\x1b[2m") {
		t.Fatalf("the tab under it:\n%s", h.plain())
	}
	// The bar keeps its highlight on the tab under the drop-down.
	if h.m.focused != "1b1" || h.m.focusedIndex() < 0 {
		t.Fatalf("focused %q at %d", h.m.focused, h.m.focusedIndex())
	}

	// Prefix then space again puts it away, and tells the server.
	h.press("ctrl+b", "space")
	show = h.srv.last(t, protocol.TypeShow)
	if show.Focused != "1b1" || len(show.Shown) != 1 || show.Shown[0] != want[0] {
		t.Fatalf("after hiding: show %+v", show)
	}
	if strings.Contains(h.plain(), "harness-first") {
		t.Fatal("the harness still shows")
	}
}

func TestHarnessKeysGoToHarness(t *testing.T) {
	h, _ := harnessWindow(t)
	dropHarness(t, h)
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "h" {
		t.Fatalf("a key went to %q, want the harness", k.Tab)
	}
	// The prefix then a direct key sends it to the harness, as with the float.
	h.press("ctrl+b", `ctrl+\`)
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "h" || k.Key.Code != '\\' {
		t.Fatalf("prefix then ctrl+\\ sent %+v", k)
	}
	// Column 2 lists the working 1B1 then the waiting 1C1 then the shell, so
	// next tab steps from the tab under it (the server steps from the
	// focused tab its last show named), puts it away, and keys go to the
	// tab it lands on.
	h.srv.take()
	h.press("ctrl+shift+n")
	if h.m.focused != "1c1" || h.m.harnessUp {
		t.Fatalf("on %q, harness up %v", h.m.focused, h.m.harnessUp)
	}
	h.press("y")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "1c1" {
		t.Fatalf("a key went to %q after moving on", k.Tab)
	}
	// Previous likewise, from the tab under it, not the bar's last.
	dropHarness(t, h)
	h.press("ctrl+b", "p")
	if h.m.focused != "1b1" || h.m.harnessUp {
		t.Fatalf("previous: on %q, harness up %v", h.m.focused, h.m.harnessUp)
	}
}

func TestDoubleEscHides(t *testing.T) {
	h, now := harnessWindow(t)
	dropHarness(t, h)
	h.srv.take()
	h.press("esc")
	*now = now.Add(300 * time.Millisecond)
	h.press("esc")
	if h.m.harnessUp {
		t.Fatal("esc esc left the harness up")
	}
	var escs int
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey && m.Tab == "h" {
			escs++
		}
		if m.Type == protocol.TypeShow && (m.Focused != "1b1" || len(m.Shown) != 1) {
			t.Fatalf("show %+v", m)
		}
	}
	if escs != 1 {
		t.Fatalf("%d escs went to the harness, want only the first", escs)
	}
	// Two escs further apart than 400 ms both go to the harness.
	dropHarness(t, h)
	h.press("esc")
	*now = now.Add(500 * time.Millisecond)
	h.press("esc")
	if !h.m.harnessUp {
		t.Fatal("escs 500 ms apart hid the harness")
	}
}

func TestSingleEscGoesToClaude(t *testing.T) {
	h, _ := harnessWindow(t)
	dropHarness(t, h)
	h.press("esc")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "h" || k.Key.Code != 0x1b {
		t.Fatalf("esc sent %+v", k)
	}
	if !h.m.harnessUp || h.m.termID() != "h" {
		t.Fatal("one esc hid the harness")
	}
}

func TestHarnessKeysTypedWhileItStartsAreHeld(t *testing.T) {
	h, _ := harnessWindow(t)
	h.srv.take()
	h.press("ctrl+b", "space", "h", "i")
	ask := h.srv.last(t, protocol.TypeHarness)
	h.srv.none(t, protocol.TypeKey)
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "h"})
	var typed string
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey {
			if m.Tab != "h" {
				t.Fatalf("a held key went to %q", m.Tab)
			}
			typed += string(rune(m.Key.Code))
		}
	}
	if typed != "hi" {
		t.Fatalf("sent %q once the harness came, want hi", typed)
	}
}

func TestHarnessAnswerAfterHidingIsIgnored(t *testing.T) {
	h, _ := harnessWindow(t)
	h.srv.take()
	h.press("ctrl+b", "space")
	ask := h.srv.last(t, protocol.TypeHarness)
	h.press("ctrl+b", "space") // put away before it came
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "h"})
	if h.m.harnessUp {
		t.Fatal("a late answer dropped the harness down")
	}
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeShow && len(m.Shown) > 1 {
			t.Fatalf("showed the harness: %+v", m)
		}
	}
}

func TestHarnessRefusedPutsItAway(t *testing.T) {
	h, _ := harnessWindow(t)
	h.srv.take()
	h.press("ctrl+b", "space")
	ask := h.srv.last(t, protocol.TypeHarness)
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "the harness couldn't be opened"})
	if h.m.harnessUp || !strings.Contains(h.plain(), "the harness couldn't be opened") {
		t.Fatalf("up %v:\n%s", h.m.harnessUp, h.plain())
	}
}

func TestHarnessGoneHidesIt(t *testing.T) {
	h, _ := harnessWindow(t)
	dropHarness(t, h)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs[1:], Projects: treeProjects, Project: "sd-616"})
	if h.m.harnessUp || h.m.termID() != "1b1" {
		t.Fatalf("up %v, keys to %q", h.m.harnessUp, h.m.termID())
	}
}

func TestHarnessOnTheHarnessDropsNothing(t *testing.T) {
	h := treeWindow(t, Options{}, "", "h", treeTabs)
	h.srv.take()
	h.press("ctrl+b", "space")
	h.srv.none(t, protocol.TypeHarness)
	if h.m.harnessUp {
		t.Fatal("dropped the harness over itself")
	}
}

func TestHarnessAndFloatTakeTurns(t *testing.T) {
	h, _ := harnessWindow(t)
	dropHarness(t, h)
	h.press(`ctrl+\`)
	if h.m.harnessUp || !h.m.floatShown {
		t.Fatalf("harness up %v, float %v", h.m.harnessUp, h.m.floatShown)
	}
	dropHarness(t, h)
	if !h.m.harnessUp || h.m.floatShown {
		t.Fatalf("harness up %v, float %v", h.m.harnessUp, h.m.floatShown)
	}
}

// workingHarness is treeTabs with the harness's Claude mid-turn.
func workingHarness() []protocol.TabInfo {
	tabs := append([]protocol.TabInfo{}, treeTabs...)
	tabs[0].State = "working"
	return tabs
}

func TestEscEscWhileTheHarnessWorksGoesToClaude(t *testing.T) {
	h, now := harnessWindow(t)
	dropHarness(t, h)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: workingHarness(), Projects: treeProjects, Project: "sd-616"})
	h.server(screenOf("h", 10, nil))
	_, y, _, _ := h.m.harnessRect()
	if title := strings.Split(h.plain(), "\n")[y+1]; !strings.Contains(title, "^b S hide") || strings.Contains(title, "esc esc") {
		t.Fatalf("title row while working %q", title)
	}
	h.srv.take()
	h.press("esc")
	*now = now.Add(100 * time.Millisecond)
	h.press("esc")
	if !h.m.harnessUp {
		t.Fatal("esc esc put a working harness away")
	}
	var escs int
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey && m.Tab == "h" && m.Key.Code == 0x1b {
			escs++
		}
	}
	if escs != 2 {
		t.Fatalf("%d escs went to the working harness, want both", escs)
	}
	// Prefix then S still puts it away.
	h.press("ctrl+b", "S")
	if h.m.harnessUp {
		t.Fatal("prefix then S left it up")
	}
	// Once it's done, esc esc puts it away again.
	dropHarness(t, h)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs, Projects: treeProjects, Project: "sd-616"})
	h.press("esc", "esc")
	if h.m.harnessUp {
		t.Fatal("esc esc left an idle harness up")
	}
}

func TestFloatTooSmallLeavesTheHarness(t *testing.T) {
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	h.update(tea.WindowSizeMsg{Width: 120, Height: 7})
	if _, tabH := h.m.tabArea(); !h.m.harnessFits() || h.m.floatFits() {
		t.Fatalf("a %d-row tab area: want room for the harness and not the float", tabH)
	}
	dropHarness(t, h)
	h.srv.take()
	h.press(`ctrl+\`)
	if !h.m.harnessUp || h.m.termID() != "h" {
		t.Fatalf("up %v, keys to %q", h.m.harnessUp, h.m.termID())
	}
	h.srv.none(t, protocol.TypeShow)
}

func TestHarnessGoneTellsTheServer(t *testing.T) {
	h, _ := harnessWindow(t)
	dropHarness(t, h)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: treeTabs[1:], Projects: treeProjects, Project: "sd-616"})
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "1b1" || len(show.Shown) != 1 {
		t.Fatalf("show %+v", show)
	}
}

func TestLateHarnessAnswerTellsTheServer(t *testing.T) {
	h, _ := harnessWindow(t)
	h.srv.take()
	h.press("ctrl+b", "space")
	ask := h.srv.last(t, protocol.TypeHarness)
	h.press("ctrl+b", "space")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "h"})
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "1b1" || len(show.Shown) != 1 {
		t.Fatalf("show %+v", show)
	}
}

// harnessIn is treeTabs with the harness's Claude in state.
func harnessIn(state string) []protocol.TabInfo {
	tabs := append([]protocol.TabInfo{}, treeTabs...)
	tabs[0].State = state
	return tabs
}

func TestEscEscWhileTheHarnessNeedsYouGoesToClaude(t *testing.T) {
	h, now := harnessWindow(t)
	dropHarness(t, h)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: harnessIn("needs_you"), Projects: treeProjects, Project: "sd-616"})
	h.server(screenOf("h", 10, nil))
	_, y, _, _ := h.m.harnessRect()
	if title := strings.Split(h.plain(), "\n")[y+1]; strings.Contains(title, "esc esc") {
		t.Fatalf("title row while it needs A %q", title)
	}
	h.srv.take()
	h.press("esc")
	// The esc declines what Claude asked, and it goes back to work.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: harnessIn("working"), Projects: treeProjects, Project: "sd-616"})
	*now = now.Add(100 * time.Millisecond)
	h.press("esc")
	if !h.m.harnessUp {
		t.Fatal("esc esc put a harness that needed A away")
	}
	var escs int
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey && m.Tab == "h" && m.Key.Code == 0x1b {
			escs++
		}
	}
	if escs != 2 {
		t.Fatalf("%d escs went to the harness, want both", escs)
	}
}

func TestEscEscOnADoneHarnessHidesWhateverTheSecondSees(t *testing.T) {
	h, now := harnessWindow(t)
	dropHarness(t, h)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: harnessIn("done"), Projects: treeProjects, Project: "sd-616"})
	h.srv.take()
	h.press("esc")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: harnessIn("working"), Projects: treeProjects, Project: "sd-616"})
	*now = now.Add(100 * time.Millisecond)
	h.press("esc")
	if h.m.harnessUp {
		t.Fatal("esc esc on a done harness left it up")
	}
	var escs int
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey && m.Tab == "h" {
			escs++
		}
	}
	if escs != 1 {
		t.Fatalf("%d escs went to the harness, want only the first", escs)
	}
}

// A new tab opened while the harness is dropped down names the tab under
// it, so the server opens it there rather than after the harness; with
// the harness away, the new tab names none.
func TestNewTabUnderTheHarnessNamesTheTabUnderIt(t *testing.T) {
	h, _ := harnessWindow(t)
	dropHarness(t, h)
	h.srv.take()
	h.press("ctrl+b", "t")
	if got := h.srv.last(t, protocol.TypeNew); got.Kind != "shell" || got.Tab != "1b1" {
		t.Fatalf("new tab with the harness down sent %+v, want tab 1b1", got)
	}
	h.press("ctrl+b", "S")
	h.srv.take()
	h.press("ctrl+b", "t")
	if got := h.srv.last(t, protocol.TypeNew); got.Tab != "" {
		t.Fatalf("new tab with the harness away sent %+v", got)
	}
}

// mainWindow is a window in SD-616 on the shell sh, whose main agent
// (tab main) is named planner.
func mainWindow(t *testing.T, project string) *harness {
	t.Helper()
	tabs := slices.Clone(treeTabs)
	for i := range tabs {
		if tabs[i].ID == "main" {
			tabs[i].Name = "planner"
		}
	}
	return treeWindow(t, Options{}, project, "sh", tabs)
}

// askedHarness presses keys and gives the harness message they sent.
func askedHarness(t *testing.T, h *harness, keys ...string) protocol.Message {
	t.Helper()
	h.srv.take()
	h.press(keys...)
	return h.srv.last(t, protocol.TypeHarness)
}

func titleRow(h *harness) string {
	_, y, _, _ := h.m.harnessRect()
	return strings.Split(h.plain(), "\n")[y+1]
}

func TestHarnessKeyInProjectAsksForMain(t *testing.T) {
	h := mainWindow(t, "sd-616")
	ask := askedHarness(t, h, "ctrl+b", "space")
	if ask.Project != "sd-616" {
		t.Fatalf("asked for project %q, want sd-616", ask.Project)
	}
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "main"})
	if title := titleRow(h); !strings.Contains(title, "planner") || strings.Contains(title, "Harness") {
		t.Fatalf("title row %q", title)
	}
	if h.m.termID() != "main" {
		t.Fatalf("keys go to %q, want main", h.m.termID())
	}
}

func TestTopHarnessKeyInProject(t *testing.T) {
	h := mainWindow(t, "sd-616")
	ask := askedHarness(t, h, "ctrl+b", "S")
	if ask.Project != "" {
		t.Fatalf("asked for project %q, want none", ask.Project)
	}
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "h"})
	if title := titleRow(h); !strings.Contains(title, "Harness") {
		t.Fatalf("title row %q", title)
	}
}

func TestHarnessDirectKeysDropDown(t *testing.T) {
	h := mainWindow(t, "sd-616")
	if ask := askedHarness(t, h, "ctrl+shift+h"); ask.Project != "sd-616" {
		t.Fatalf("ctrl+shift+h asked for project %q", ask.Project)
	}
	h = mainWindow(t, "sd-616")
	if ask := askedHarness(t, h, "ctrl+alt+shift+h"); ask.Project != "" {
		t.Fatalf("ctrl+alt+shift+h asked for project %q", ask.Project)
	}
	h = mainWindow(t, "sd-616")
	if ask := askedHarness(t, h, "ctrl+b", "S"); ask.Project != "" {
		t.Fatalf("prefix S asked for project %q", ask.Project)
	}
}

func TestHarnessKeyAtTopLevelAsksForHarness(t *testing.T) {
	h := mainWindow(t, "")
	h.m.focused = "loose"
	if ask := askedHarness(t, h, "ctrl+b", "space"); ask.Project != "" {
		t.Fatalf("asked for project %q, want none", ask.Project)
	}
}

func TestHarnessKeyInProjectWithoutMain(t *testing.T) {
	tabs := slices.DeleteFunc(slices.Clone(treeTabs), func(t protocol.TabInfo) bool { return t.ID == "main" })
	h := treeWindow(t, Options{}, "sd-616", "1b1", tabs)
	ask := askedHarness(t, h, "ctrl+b", "space")
	if ask.Project != "" {
		t.Fatalf("asked for project %q, want the top-level harness", ask.Project)
	}
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "h"})
	if title := titleRow(h); !strings.Contains(title, "Harness") {
		t.Fatalf("title row %q", title)
	}
}

func TestHarnessSwapAndHide(t *testing.T) {
	h := mainWindow(t, "sd-616")
	ask := askedHarness(t, h, "ctrl+b", "space")
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "main"})
	// The top-level harness is asked for while the main agent is down: a swap.
	ask = askedHarness(t, h, "ctrl+b", "S")
	if ask.Project != "" || !h.m.harnessUp {
		t.Fatalf("swap: asked for %q, up %v", ask.Project, h.m.harnessUp)
	}
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "h"})
	if h.m.shownHarness() != "h" {
		t.Fatalf("down is %q, want h", h.m.shownHarness())
	}
	h.srv.take()
	h.press("ctrl+b", "S")
	h.srv.none(t, protocol.TypeHarness)
	if h.m.harnessUp {
		t.Fatal("the same key didn't hide it")
	}
	// And the other way: the harness down, then the key for where A is.
	ask = askedHarness(t, h, "ctrl+b", "S")
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "h"})
	if ask = askedHarness(t, h, "ctrl+b", "space"); ask.Project != "sd-616" {
		t.Fatalf("swap back: asked for %q", ask.Project)
	}
}

func TestHarnessKeyOnMainSaysSo(t *testing.T) {
	h := mainWindow(t, "sd-616")
	h.m.focused = "main"
	h.srv.take()
	h.press("ctrl+b", "space")
	h.srv.none(t, protocol.TypeHarness)
	if h.m.harnessUp || !strings.Contains(h.plain(), "You're on planner") {
		t.Fatalf("up %v:\n%s", h.m.harnessUp, h.plain())
	}
}

func TestMainDropDownGoesWhenItCloses(t *testing.T) {
	h := mainWindow(t, "sd-616")
	ask := askedHarness(t, h, "ctrl+b", "space")
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "main"})
	tabs := slices.DeleteFunc(slices.Clone(h.m.allTabs), func(t protocol.TabInfo) bool { return t.ID == "main" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: treeProjects, Project: "sd-616"})
	if h.m.harnessUp || h.m.termID() != "sh" {
		t.Fatalf("up %v, keys to %q", h.m.harnessUp, h.m.termID())
	}
}
