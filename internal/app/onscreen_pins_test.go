package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pinnedTabs is listTabs with a pin on a1, the main harness h and pa's harness am.
func pinnedTabs(extra ...protocol.TabInfo) []protocol.TabInfo {
	tabs := slices.Clone(listTabs)
	for i, t := range tabs {
		if p := map[string]string{"a1": "session pin", "h": "main harness pin", "am": "project harness pin"}[t.ID]; p != "" {
			tabs[i].Pins = []protocol.PinInfo{{ID: "p-" + t.ID, First: p, Lines: 1}}
		}
	}
	return append(tabs, extra...)
}

type pinPlace struct {
	owner string // whose pins A would expect
	area  bool   // shown in the main area, not a float
	open  func(t *testing.T, h *harness)
}

var pinPlaces = map[string]pinPlace{
	"main harness in the global float":     {owner: "h", open: func(t *testing.T, h *harness) { openHarness(t, h, "h", "ctrl+|") }},
	"project harness in the project float": {owner: "am", open: func(t *testing.T, h *harness) { h.press(`ctrl+\`) }},
	"project harness in the main area":     {owner: "am", area: true, open: func(t *testing.T, h *harness) { h.m.GoToFixed("pa", "harness"); h.follow(pinnedTabs()) }},
	"main harness in the main area": {owner: "h", area: true, open: func(t *testing.T, h *harness) {
		h.m.GoToFixed("", "harness")
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeHarness {
				answerHarness(h, m, "h")
			}
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pinnedTabs(), Projects: listProjects, Project: ""})
	}},
}

func pinWindow(t *testing.T, p pinPlace) *harness {
	t.Helper()
	h := listWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pinnedTabs(), Projects: listProjects, Project: "pa"})
	h.srv.take()
	p.open(t, h)
	if got := h.m.termID(); got != p.owner {
		t.Fatalf("the terminal in front is %q, want %q", got, p.owner)
	}
	if up := h.m.openScope() != nil; up == p.area {
		t.Fatalf("a float is up: %v", up)
	}
	h.srv.take()
	return h
}

// The pins list over a harness is the harness's, wherever it shows.
func TestPinsListOverAHarness(t *testing.T) {
	for name, p := range pinPlaces {
		t.Run(name, func(t *testing.T) {
			h := pinWindow(t, p)
			h.press("ctrl+b", "P")
			if h.m.pins == nil {
				t.Fatalf("no pins list opened (mode %v, notice %q)", h.m.mode, h.m.notice)
			}
			if rows := h.m.pinRows(); len(rows) != 1 || rows[0].pin.ID != "p-"+p.owner {
				t.Fatalf("the list has %+v, want p-%s", rows, p.owner)
			}
			h.press("d")
			if u := h.srv.last(t, protocol.TypeUnpin); u.Tab != p.owner || u.Pin != "p-"+p.owner {
				t.Fatalf("d sent %+v", u)
			}
		})
	}
}

// Enter on one opens that harness's pin.
func TestPinsListOverAHarnessOpensItsPin(t *testing.T) {
	for name, p := range pinPlaces {
		t.Run(name, func(t *testing.T) {
			h := pinWindow(t, p)
			h.press("ctrl+b", "P", "enter")
			if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != p.owner || n.Pin != "p-"+p.owner {
				t.Fatalf("enter sent %+v", n)
			}
		})
	}
}

// p in copy mode over a harness pins to the harness.
func TestCopyModeOverAHarnessPinsToIt(t *testing.T) {
	for name, p := range pinPlaces {
		t.Run(name, func(t *testing.T) {
			h := pinWindow(t, p)
			h.server(screenOf(p.owner, 40, map[int]string{0: "harness-line"}))
			h.press("ctrl+x")
			h.srv.take()
			h.press("p", "p")
			h.wantPin(p.owner, "harness-line")
		})
	}
}

// dragFloat drags over the first cells of the float's terminal.
func dragFloat(h *harness) {
	in := h.m.openTabFloat().Inner(h.m)
	g := h.m.gutter
	h.update(tea.MouseClickMsg{X: in.X + g, Y: in.Y, Button: tea.MouseLeft})
	h.pump()
	h.update(tea.MouseMotionMsg{X: in.X + g + 6, Y: in.Y, Button: tea.MouseLeft})
	h.update(tea.MouseReleaseMsg{X: in.X + g + 6, Y: in.Y, Button: tea.MouseLeft})
	h.pump()
}

// A drag over a harness float: the bottom bar offers a key, the key works,
// and the text goes to the harness.
func TestMouseCopyOverAHarnessPinsToIt(t *testing.T) {
	for name, p := range pinPlaces {
		if p.area {
			continue
		}
		t.Run(name, func(t *testing.T) {
			h := pinWindow(t, p)
			h.server(screenOf(p.owner, 40, map[int]string{0: "harness-line"}))
			dragFloat(h)
			if h.m.lastCopy == nil {
				t.Fatalf("nothing copied, notice %q", h.m.notice)
			}
			offered := strings.Contains(h.m.notice, "to pin")
			if h.m.lastCopy.tab != p.owner {
				t.Errorf("the copy is %s's to pin, want %s's", h.m.lastCopy.tab, p.owner)
			}
			h.srv.take()
			h.press("ctrl+b", "P")
			if offered && h.m.pins == nil {
				t.Error("the bar offers ^b P to pin, and it opens nothing")
			}
			h.m.do(keys.PinCopied) // the palette's Pin copied text
			if got := h.srv.last(t, protocol.TypePin).Tab; got != p.owner {
				t.Errorf("Pin copied text pinned to %s, want %s", got, p.owner)
			}
		})
	}
}

// Over a project float's shell there are no pins: nothing opens, a drag offers
// no key, and nothing goes to the session behind.
func TestPinsOverAFloatsShell(t *testing.T) {
	h := listWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pinnedTabs(ownShell("s1", "pa", "zsh", 20)), Projects: listProjects, Project: "pa"})
	h.m.OpenScope(ProjectFloat, "s1")
	h.server(screenOf("s1", 40, map[int]string{0: "shell-line"}))
	dragFloat(h)
	if h.m.lastCopy != nil || strings.Contains(h.m.notice, "to pin") {
		t.Errorf("a drag offers to pin: %+v, %q", h.m.lastCopy, h.m.notice)
	}
	h.press("ctrl+b", "P")
	if h.m.pins != nil || h.m.notice != noPinsHere {
		t.Errorf("list open %v, notice %q", h.m.pins != nil, h.m.notice)
	}
	h.srv.none(t, protocol.TypePin)
}

// With nothing open there are no pins to list: not those of the session left.
func TestNoPinsWithNothingOpen(t *testing.T) {
	h := listWindow(t, "a1")
	for _, p := range []string{"pa", "pc"} {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: pinnedTabs(), Projects: listProjects, Project: p})
	}
	h.press("ctrl+b", "P")
	if !h.m.nothingOpen() || h.m.pins != nil {
		t.Errorf("nothing open is %v, and the pins listed are %+v", h.m.nothingOpen(), h.m.pins)
	}
}
