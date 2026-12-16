package app

// These tests are about coming back from an empty project to the session
// that was showing: the server, which was told the window had left it, has
// to be told again, or A types into a session they can't see.

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/protocol"
)

// serverSide is where the server has the window after what it sent: the
// session shown full size, and the project.
type serverSide struct{ tab, project string }

// hear is the server taking what the window has sent since the last look,
// as client.show and switchProject do. Only projects with no tabs are asked
// for here.
func (s *serverSide) hear(h *harness) {
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeProject:
			s.tab, s.project = "", m.Project
		case protocol.TypeShow:
			s.tab = ""
			if len(m.Shown) > 0 && m.Shown[0].Tab != "" {
				s.tab = m.Shown[0].Tab
				s.project = h.m.projectOf(s.tab)
			}
		}
	}
}

// answer is the server's list.
func (s *serverSide) answer(h *harness) {
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: s.project})
}

func TestWaysBackFromAnEmptyProject(t *testing.T) {
	everything := func(h *harness, _ func()) { h.m.SelectEverything() }
	for name, c := range map[string]struct {
		on   string                           // where A starts ("b1" unless set)
		back func(h *harness, settled func()) // settled has the server answer
		want string                           // the session open at the end, "" for none
	}{
		"Everything": {back: everything, want: "b1"},
		"Everything, then resized": {back: func(h *harness, _ func()) {
			h.m.SelectEverything()
			h.update(tea.WindowSizeMsg{Width: 190, Height: 48})
		}, want: "b1"},
		"Everything, then its row": {back: func(h *harness, settled func()) {
			h.m.SelectEverything()
			settled()
			h.m.SelectTab("b1")
		}, want: "b1"},
		"Everything, then the empty project and back": {back: func(h *harness, settled func()) {
			h.m.SelectEverything()
			settled()
			h.m.SelectProject("pc")
			settled()
			h.m.SelectEverything()
		}, want: "b1"},
		"Everything, with the harness opened and closed": {back: func(h *harness, settled func()) {
			h.m.OpenHarness("")
			settled()
			h.m.SelectEverything()
			h.m.CloseFloat()
		}, want: "b1"},
		"Everything, then a float opened and closed": {back: func(h *harness, settled func()) {
			h.m.SelectEverything()
			h.m.OpenHarness("")
			settled()
			h.m.CloseFloat()
		}, want: "b1"},
		"Top level, from a session there": {on: "l1", back: func(h *harness, _ func()) { h.m.SelectProject("") }, want: "l1"},
		"Top level":                       {back: func(h *harness, _ func()) { h.m.SelectProject("") }, want: "l1"},
		"its row":                         {back: func(h *harness, _ func()) { h.m.goToRow(barorder.Row{Tab: "b1"}) }, want: "b1"},
		"its project":                     {back: func(h *harness, _ func()) { h.m.SelectProject("pb") }, want: "b1"},
		"a float closed":                  {back: func(h *harness, settled func()) { h.m.OpenHarness(""); settled(); h.m.CloseFloat() }},
		"esc in the project picker":       {back: func(h *harness, _ func()) { h.m.openProjectPicker(""); h.press("esc") }},
		"esc in search": {back: func(h *harness, settled func()) {
			h.m.Focus(BlockProjects)
			h.press("/")
			typeText(h, "beta one")
			settled()
			h.press("esc")
		}},
		"Everything, then esc in search on the empty project": {back: func(h *harness, settled func()) {
			h.m.SelectEverything()
			settled()
			h.m.Focus(BlockProjects)
			h.press("/")
			typeText(h, "gamma")
			settled()
			h.press("esc")
		}, want: "b1"},
	} {
		for _, wait := range []bool{true, false} {
			when := "at once"
			if wait {
				when = "once the server has answered"
			}
			t.Run(name+"/"+when, func(t *testing.T) {
				on := c.on
				if on == "" {
					on = "b1"
				}
				h := listWindow(t, on)
				s := serverSide{on, projectIn(on)}
				settled := func() {
					if wait {
						s.hear(h)
						s.answer(h)
					}
				}
				h.m.SelectProject("pc")
				settled()
				c.back(h, settled)
				for range 3 { // the list may bring another show
					s.hear(h)
					s.answer(h)
				}
				s.hear(h)
				open := h.m.focused
				if h.m.nothingOpen() {
					open = ""
				}
				if open != c.want || s.tab != c.want {
					t.Fatalf("the window has %q open and the server %q, want %q", open, s.tab, c.want)
				}
			})
		}
	}
}
