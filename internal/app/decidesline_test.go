package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// stripFoot is the bottom border of the strip as drawn, and its row.
func stripFoot(h *harness) (string, Rect) {
	box := dockBox(h)
	row := strings.Split(h.plain(), "\n")[box.Y+box.H-1]
	return ansi.Cut(row, box.X, box.X+box.W), box
}

// clickFoot clicks the nth cell in the strip's border that reads mark.
func clickFoot(h *harness, mark string, nth int) {
	foot, box := stripFoot(h)
	at := 0
	for range nth {
		at += strings.Index(foot[at:], mark) + len(mark)
	}
	at += strings.Index(foot[at:], mark)
	h.step(tea.MouseClickMsg{X: box.X + ansi.StringWidth(foot[:at]), Y: box.Y + box.H - 1, Button: tea.MouseLeft})
}

// The line for a session says its step and whose that is, in fewer words as the
// room goes, and never more than it has.
func TestDecidesLineFits(t *testing.T) {
	h := cardHarness(t, 160, 45, stuckTabs())
	a := protocol.TabAbout{Tab: "a"}
	if l := h.m.decidesLine(a, 150, false); l != nil {
		t.Errorf("before the plugin says anything: %q", l.text())
	}
	said(h, eggSteps())
	for _, c := range []struct {
		tab  string
		w    int
		want []string
		not  string
	}{
		{"a", 150, []string{"Decides: ", "○ " + decideStops[0].name, "● " + decideStops[1].name, "the project's", "change"}, ""},
		{"a", 74, []string{"Decides: ○─●─○─○ " + decideStops[1].name, "the project's", "change"}, decideStops[3].name},
		{"b", 74, []string{"Decides: ○─○─○─● " + decideStops[3].name}, "the project's"},
		{"a", 30, []string{"○─●─○─○"}, "change"},
		{"a", 7, []string{"○─●─○─○"}, "Decides"},
	} {
		got := h.m.decidesLine(protocol.TabAbout{Tab: c.tab}, c.w, false).text()
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s in %d: %q, without %q", c.tab, c.w, got, w)
			}
		}
		if c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("%s in %d: %q has %q", c.tab, c.w, got, c.not)
		}
	}
	for w := range 160 {
		for _, named := range []bool{false, true} {
			if got := ansi.StringWidth(h.m.decidesLine(a, w, named).text()); got > w {
				t.Errorf("in %d it's %d wide", w, got)
			}
		}
	}
	if l := h.m.decidesLine(protocol.TabAbout{Tab: "d"}, 150, false); l != nil {
		t.Errorf("a shell has %q", l.text())
	}
}

// On low token use no model checks a decision, so the line says none is settled.
func TestDecidesLineOnLowTokenUse(t *testing.T) {
	h := cardHarness(t, 160, 45, stuckTabs())
	said(h, eggSteps())
	h.m.set.TokenUse = "low"
	got := h.m.decidesLine(protocol.TabAbout{Tab: "a"}, 74, false).text()
	if !strings.Contains(got, "Decides: "+settlesNothing) || strings.Contains(got, "●") {
		t.Errorf("the line is %q", got)
	}
}

// The strip has the line in its border with nothing waiting too. A click on a
// stop moves the slider, and one on the words opens both.
func TestStripHasTheDecidesLine(t *testing.T) {
	h := dockWindow(t)
	h.m.allTabs[tabIndex(h.m.allTabs, "a1")].Kind = "claude"
	said(h, &protocol.Decides{Tabs: map[string]int{"a1": 2}, Default: 1})
	foot, box := stripFoot(h)
	if !strings.HasPrefix(foot, "╰─ Decides: ") || !strings.HasSuffix(foot, "─╯") || ansi.StringWidth(foot) != box.W {
		t.Fatalf("the border is %q, %d wide in %d", foot, ansi.StringWidth(foot), box.W)
	}
	h.srv.take()
	clickFoot(h, "○", 2)
	if d := h.srv.last(t, protocol.TypeDecides); d.Tab != "a1" || d.Index != 4 {
		t.Errorf("sent %+v, want a1 on 4", d)
	}
	if h.m.dock.in {
		t.Error("the click stepped into the strip")
	}
	clickFoot(h, "Decides", 0)
	if f := h.m.OpenFloatNow(); f == nil || f.Name() != "decides" {
		t.Error("a click on the words didn't open the sliders")
	}
	h.srv.none(t, protocol.TypeDecides)
}

// The Decisions tab's border has it for the session or project its program says
// it's showing, and the key opens the sliders for that one.
func TestDecisionsTabHasTheDecidesLine(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	openDecisionsTab(t, h)
	id := h.m.projects[0].ID
	h.m.projectSettings = []protocol.ProjectSettings{{ID: id}}
	said(h, &protocol.Decides{Projects: map[string]int{id: 3}, Default: 1})
	tab := pluginTabOf("d", "decisions/decisions.overlay", "")
	tab.Crumb = "Global › Decisions"
	bring(h, tab)
	if v := h.plain(); strings.Contains(v, " decides: ") {
		t.Errorf("with nothing said to be showing:\n%s", v)
	}
	tab.About = &protocol.TabAbout{Tab: "closed", Project: id}
	bring(h, tab)
	if v := h.plain(); !strings.Contains(v, " decides: ") || !strings.Contains(v, decideStops[2].name) {
		t.Errorf("for a project:\n%s", v)
	}
	h.m.openDecidesHere()
	if f, ok := h.m.OpenFloatNow().(*decidesFloat); !ok || !f.ofProject || f.project != id {
		t.Errorf("the key opened %+v", h.m.OpenFloatNow())
	}
}
