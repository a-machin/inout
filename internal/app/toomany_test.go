package app

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// runaways is catchupTabs with n programs in session id.
func runaways(id string, n int) []protocol.TabInfo {
	tabs := catchupTabs()
	for i := range tabs {
		if tabs[i].ID == id {
			tabs[i].Runaway = &protocol.Runaway{Programs: n, Command: "sh loop.sh", Stop: "1.2.3.4"}
		}
	}
	return tabs
}

func bottomRow(h *harness) string {
	rows := strings.Split(strings.TrimRight(h.plain(), "\n"), "\n")
	return rows[len(rows)-1]
}

func TestTheRedLineNamesTheTabAndItsKeys(t *testing.T) {
	h := col1Window(t, overviewProjects, runaways("g", 612), "o")
	g, _ := h.m.tabInfo("g")
	row := bottomRow(h)
	if want := "✗ 612 programs running in " + cleanWhole(sessionName(h.m.projects, g)); !strings.Contains(row, want) {
		t.Fatalf("no %q in\n%s", want, row)
	}
	if !strings.Contains(row, "^⇧g go there") || !strings.Contains(row, "^b k stop them") {
		t.Errorf("its keys aren't in\n%s", row)
	}
	red := strings.TrimSuffix(lipgloss.NewStyle().Foreground(h.m.theme.Red).Bold(true).Render("✗"), "\x1b[m")
	if !strings.Contains(h.m.stripRow(), red) {
		t.Errorf("it isn't red: %q", h.m.stripRow())
	}
	// Whatever else is on screen: scrolled back, a float, with no key hints.
	h.m.set.KeyHints = false
	if row := bottomRow(h); !strings.Contains(row, "612 programs") || !strings.Contains(row, "stop them") {
		t.Errorf("with key hints off:\n%s", row)
	}
	h.m.set.KeyHints = true
	h.press("ctrl+|")
	if row := bottomRow(h); !strings.Contains(row, "612 programs") {
		t.Errorf("over a float:\n%s", row)
	}
	h.press("ctrl+|")
	// The key goes there, before anything else that waits.
	h.press("ctrl+shift+g")
	if h.m.here() != "g" {
		t.Errorf("went to %q", h.m.here())
	}
	if row := bottomRow(h); strings.Contains(row, "go there") || !strings.Contains(row, "stop them") {
		t.Errorf("once there:\n%s", row)
	}
	h.tabs(overviewProjects, catchupTabs(), "g")
	if row := bottomRow(h); strings.Contains(row, "programs") || strings.Contains(row, "stop them") {
		t.Errorf("still there once they've gone:\n%s", row)
	}
}

// Short of room everything else goes before the count and the two keys.
func TestTheRedLineKeepsItsKeysInANarrowWindow(t *testing.T) {
	tabs := []protocol.TabInfo{{ID: "a", Name: "one", Kind: "shell", Running: true},
		{ID: "b", Name: "a session with rather a long name", Kind: "shell", Running: true, Runaway: &protocol.Runaway{Programs: 5120, Stop: "1.2.3.4"}},
		{ID: "c", Name: "three", Kind: "claude", Running: true, State: "needs_you", NeedsYou: "Push?"}}
	for _, w := range []int{70, 80, 100, 160} {
		h := start(t, testSettings(t), w, 24, tabs)
		row := bottomRow(h)
		if !strings.Contains(row, "✗ 5120 programs running") || !strings.Contains(row, "^⇧g go there") || !strings.Contains(row, "^b k stop them") {
			t.Errorf("%d columns:\n%s", w, row)
		}
	}
}

func TestStoppingARunawayAsksFirst(t *testing.T) {
	h := col1Window(t, overviewProjects, runaways("g", 612), "o")
	clock := h.clocked()
	h.press("ctrl+b", "k")
	if out := h.plain(); !strings.Contains(out, "Stop what") || !strings.Contains(out, "612 programs") || !strings.Contains(out, `"sh loop.sh" ends`) || !strings.Contains(out, "carries on") {
		t.Fatalf("it asks:\n%s", out)
	}
	h.srv.none(t, protocol.TypeStopPrograms)
	*clock = clock.Add(offerArm * 2)
	h.press("y")
	if m := h.srv.last(t, protocol.TypeStopPrograms); m.Tab != "g" || m.Text != "1.2.3.4" {
		t.Errorf("stopped %q in %q", m.Text, m.Tab)
	}
}

func TestStopProgramsWithNothingToStop(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.press("ctrl+b", "k")
	if !strings.Contains(bottomRow(h), "No session has too many programs running") {
		t.Errorf("it says\n%s", bottomRow(h))
	}
	found := func(h *harness) bool {
		h.press("ctrl+alt+p")
		typeText(h, "stop what")
		for _, it := range h.m.paletteResults() {
			if it.action == keys.StopPrograms {
				return true
			}
		}
		return false
	}
	if found(h) {
		t.Error("the palette offers it")
	}
	if !found(col1Window(t, overviewProjects, runaways("g", 612), "o")) {
		t.Error("the palette doesn't offer it")
	}
}

// When it could be either of two sessions both are named, with the folder, and
// there's no key to stop them.
func TestARunawayThatCouldBeEither(t *testing.T) {
	tabs := catchupTabs()
	for i := range tabs {
		if tabs[i].ID == "g" || tabs[i].ID == "d" {
			tabs[i].Runaway = &protocol.Runaway{Programs: 612, Folder: "/made/up/till"}
		}
	}
	h := col1Window(t, overviewProjects, tabs, "o")
	row := bottomRow(h)
	if !strings.Contains(row, "✗ 612 programs running in till, maybe from history or palette") || !strings.Contains(row, "go there") || strings.Contains(row, "stop them") {
		t.Errorf("it says\n%s", row)
	}
	// The key goes to one, then the other.
	h.press("ctrl+shift+g")
	first := h.m.here()
	h.press("ctrl+shift+g")
	if second := h.m.here(); first == second || first != "d" && first != "g" || second != "d" && second != "g" {
		t.Errorf("went to %q then %q", first, second)
	}
	h.press("ctrl+b", "k")
	if !strings.Contains(bottomRow(h), "can't tell which session") {
		t.Errorf("it says\n%s", bottomRow(h))
	}
	h.srv.none(t, protocol.TypeStopPrograms)
}

// The terminal is asked for the notification when the server may not be able
// to start the program that shows one, and the text can't be a command to it.
func TestTheTerminalShowsTheNotification(t *testing.T) {
	if got := terminalNotice("Till has 5400 programs\x07\x1b]52;c;aGk=\x07 running"); got != "\x1b]9;Till has 5400 programs running (12 hidden characters taken out)\x07" {
		t.Errorf("%q", got)
	}
}

// One that no session can be named for is said by its folder and program.
func TestARunawayWithNoSession(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.m.stray = &protocol.Runaway{Programs: 612, Command: "sh loop.sh", Folder: "/made/up/till"}
	row := bottomRow(h)
	if !strings.Contains(row, "✗ 612 programs running in till: sh loop.sh") || strings.Contains(row, "go there") || strings.Contains(row, "stop them") {
		t.Errorf("it says\n%s", row)
	}
	h.press("ctrl+b", "k")
	if !strings.Contains(bottomRow(h), "can't tell which session") {
		t.Errorf("it says\n%s", bottomRow(h))
	}
	h.srv.none(t, protocol.TypeStopPrograms)
}

// One that can be stopped comes before a bigger one that can't.
func TestARunawayInASessionComesFirst(t *testing.T) {
	tabs := catchupTabs()
	tabs[0].Runaway = &protocol.Runaway{Programs: 600, Command: "sh loop.sh", Stop: "1.2.3.4"}
	h := col1Window(t, overviewProjects, tabs, "o")
	h.m.stray = &protocol.Runaway{Programs: 900, Folder: "/made/up/till"}
	if row := bottomRow(h); !strings.Contains(row, "✗ 600 programs") || !strings.Contains(row, "stop them") {
		t.Errorf("it says\n%s", row)
	}
}
