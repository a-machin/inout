package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// emptyWindow is a window on b1 that has gone to the empty project pc. The
// server still has it on b1, as nothing has told it otherwise.
func emptyWindow(t *testing.T) *harness {
	t.Helper()
	h := spaceWindow(t, "b1")
	moveTo(h, "pc")
	wantShows(t, h, "going to pc")
	return h
}

// A show sent in an empty project for anything A didn't ask for names no
// tab: one naming b1 would take the window back to b1's project.
func TestEmptyProjectStaysEmpty(t *testing.T) {
	h := emptyWindow(t)
	h.update(tea.WindowSizeMsg{Width: 150, Height: 40})
	wantShows(t, h, "resized", ":")
	if !h.m.nothingOpen() {
		t.Fatal("a tab is open after a resize")
	}

	// The main harness asked for and closed again before the answer.
	h = emptyWindow(t)
	h.press("ctrl+space", "ctrl+space")
	wantNotPulledTo(t, h.srv.take())
	moveTo(h, "pc")
	wantNotPulledTo(t, h.srv.take())
	h.m.sendShow() // as its answer has the window do
	wantShows(t, h, "answered", ":")

	// A page over the terminal and off it again.
	h = emptyWindow(t)
	h.m.mode = modeSettings
	h.m.syncCovered()
	wantShows(t, h, "under the settings", ":")
}

// A tab picked from an empty project is named until the list for its
// project comes, whatever else the window sends before then.
func TestPickFromAnEmptyProjectSurvivesAResize(t *testing.T) {
	h := emptyWindow(t)
	h.m.focusAsInput("a1")
	wantShows(t, h, "picking a1", "a1:a1")
	h.update(tea.WindowSizeMsg{Width: 150, Height: 40})
	wantShows(t, h, "resized before the list", "a1:a1")
	moveTo(h, "pa")
	wantKeyTo(t, h, "there", "a1")
}

// The server takes the window from an empty project to one with tabs, and
// the window is resized between the list and the screen naming the tab.
func TestGotoFromAnEmptyProjectSurvivesAResize(t *testing.T) {
	h := emptyWindow(t)
	h.update(tea.WindowSizeMsg{Width: 150, Height: 40})
	h.srv.take()
	moveTo(h, "pa")
	h.update(tea.WindowSizeMsg{Width: 160, Height: 40})
	wantShows(t, h, "before the screen")
	land(h, "a1")
	wantShows(t, h, "at the screen", "a1:a1")
	wantKeyTo(t, h, "at the screen", "a1")
}

// The server's tab never comes, as a show crossed the move: with nothing
// open, the window asks for the project, and the server goes to its last tab.
func TestWaitOverNothingAsksForTheProject(t *testing.T) {
	h := spaceWindow(t, "b1")
	openFloatOverNothing(t, h)
	h.m.CloseFloat()
	moveTo(h, "pa")
	h.srv.take()
	h.update(awaitOverMsg{h.m.awaitSeq})
	sent := h.srv.take()
	if len(sent) != 1 || sent[0].Type != protocol.TypeProject || sent[0].Project != "pa" {
		t.Fatalf("time up: sent %+v, want only a request for pa", sent)
	}
	land(h, "a1")
	wantShows(t, h, "the server going there", "a1:a1")
	wantKeyTo(t, h, "the server going there", "a1")
}

// A window that has just connected is at the top level until its first show
// says otherwise. With no tabs there, that show still names a tab.
func TestFirstShowNamesATabWithNothingAtTheTop(t *testing.T) {
	h := &harness{t: t, srv: newFake()}
	h.m = New(h.srv, Options{Settings: testSettings(t), Home: "/home/me"})
	h.update(tea.WindowSizeMsg{Width: 200, Height: 48})
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Tabs: []protocol.TabInfo{{ID: "a1", Name: "one", Kind: "shell", ProjectID: "pa"}}})
	wantShows(t, h, "the first list", "a1:a1")
}
