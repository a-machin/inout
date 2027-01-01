package app

import (
	"strings"
	"testing"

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
	h.clicked(box.X+ansi.StringWidth(foot[:at]), box.Y+box.H-1)
}

// Each session's line in a project is the project's, in fewer words as the room
// goes and never more than it has, with the way into its settings kept long.
func TestDecidesLineFits(t *testing.T) {
	h := ledWindow(t, 200, eggSteps())
	h.m.shell.scope, h.m.project = ScopeProject, "p1"
	for _, c := range []struct {
		tab  string
		w    int
		want []string
		not  string
	}{
		{"a", 190, []string{"Project decides: ", "○ " + decideStops[0].name, "● " + decideStops[1].name, "Tells you: card", "Change", "Project settings "}, "this session"},
		{"b", 210, []string{"Project decides: ", "● " + decideStops[1].name, "this session: everything it can"}, "has its own"},
		{"m", 190, []string{"Project decides: ", "1 has its own"}, "this session"},
		{"a", 100, []string{"Project decides:  ○─●─○─○ " + decideStops[1].name, "Tells you: card", "Project settings"}, decideStops[3].name},
		{"b", 94, []string{"○─●─○─○ easy", "this session: all", "Tells you: card", "Project settings"}, ""},
		{"a", 62, []string{"Project decides:  ○─●─○─○ " + decideStops[1].name, "Project settings"}, "Tells"},
		{"a", 52, []string{"Project decides:  ○─●─○─○ easy"}, "Tells"},
		{"a", 9, []string{" ○─●─○─○ "}, "decides"},
		{"c", 190, []string{"Decides: ", "● " + decideStops[0].name, "the default", "Tells you: card"}, "roject"},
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
	for w := range 200 {
		for _, tab := range []string{"a", "b", "m", "c"} {
			if got := ansi.StringWidth(h.m.decidesLine(protocol.TabAbout{Tab: tab}, w, w%2 == 0).text()); got > w {
				t.Errorf("%s in %d: it's %d wide", tab, w, got)
			}
		}
	}
	if l := h.m.decidesLine(protocol.TabAbout{Tab: "d"}, 150, false); l != nil {
		t.Errorf("a shell in no project has %q", l.text())
	}
	said(h, nil)
	if l := h.m.decidesLine(protocol.TabAbout{Tab: "a"}, 150, false); l != nil {
		t.Errorf("before the plugin says anything: %q", l.text())
	}
}

// On low token use no model checks a decision, so the line says none is settled.
func TestDecidesLineOnLowTokenUse(t *testing.T) {
	h := ledWindow(t, 200, eggSteps())
	h.m.set.TokenUse = "low"
	got := h.m.decidesLine(protocol.TabAbout{Tab: "b"}, 150, false).text()
	if !strings.Contains(got, settlesNothing) || strings.Contains(got, "●") || strings.Contains(got, "this session") {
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
	if !strings.HasPrefix(foot, "╰─ Project decides: ") || !strings.HasSuffix(foot, "─╯") || ansi.StringWidth(foot) != box.W {
		t.Fatalf("the border is %q, %d wide in %d", foot, ansi.StringWidth(foot), box.W)
	}
	h.srv.take()
	clickFoot(h, "○", 2) // the last, as the first stop is lit
	if d := h.srv.last(t, protocol.TypeDecides); d.Tab != "" || d.Project != fromList("a1").ProjectID || d.Index != 4 {
		t.Errorf("sent %+v, want its project on 4", d)
	}
	if h.m.dock.in {
		t.Error("the click stepped into the strip")
	}
	clickFoot(h, "Tells", 0)
	if f := h.m.OpenFloatNow(); f == nil || f.Name() != "decides" {
		t.Error("a click on the button didn't open the sliders")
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

// ledWindow is a window on m, a main agent in the project of stuckTabs.
func ledWindow(t *testing.T, w int, d *protocol.Decides) *harness {
	t.Helper()
	tabs := append(stuckTabs(), protocol.TabInfo{ID: "m", Name: "main", Kind: "claude", Key: "main", Order: 4, ProjectID: "p1", State: "done"})
	for i := range tabs {
		tabs[i].Stuck = nil // no card over the lists
	}
	h := cardHarness(t, w, 45, tabs)
	h.m.projectSettings = []protocol.ProjectSettings{{ID: "p1"}}
	said(h, d)
	h.m.goTo("m")
	h.update(nil)
	h.srv.take()
	return h
}

// The count under the main agent is of the project's open sessions.
func TestTheMainAgentSaysHowManyHaveTheirOwn(t *testing.T) {
	for _, c := range []struct {
		tabs map[string]int
		want string
	}{
		{nil, ""}, {map[string]int{"b": 4}, "1 has its own"}, {map[string]int{"b": 4, "m": 3}, "2 have their own"},
		{map[string]int{"c": 4, "closed": 3}, ""}, // another project's, and one that isn't open
	} {
		h := ledWindow(t, 200, &protocol.Decides{Projects: map[string]int{"p1": 2}, Tabs: c.tabs, Default: 1})
		got := h.m.decidesLine(protocol.TabAbout{Tab: "m"}, 190, false).text()
		if has := strings.Contains(got, " own"); has != (c.want != "") || !strings.Contains(got, c.want) {
			t.Errorf("with %v: %q, want %q", c.tabs, got, c.want)
		}
	}
}

// Each button of the line does what it says: a stop moves the project's, and the
// others open the project's sliders, just the session's, or the settings.
func TestEachButtonOfTheLine(t *testing.T) {
	about := protocol.TabAbout{Tab: "b"}
	press := func(words string) *harness {
		h := ledWindow(t, 200, eggSteps())
		l := h.m.decidesLine(about, 190, false)
		at := strings.Index(l.text(), words)
		if at < 0 {
			t.Fatalf("no %q in %q", words, l.text())
		}
		h.m.pressDecides(about, l.actAt(ansi.StringWidth(l.text()[:at])))
		return h
	}
	h := press(decideStops[2].name)
	if d := h.srv.last(t, protocol.TypeDecides); d.Project != "p1" || d.Tab != "" || d.Index != 3 {
		t.Errorf("a stop sent %+v, want p1 on 3", d)
	}
	for words, want := range map[string]decidesFloat{
		"Change":       {tab: "b", project: "p1", ofProject: true},
		"Tells you":    {tab: "b", project: "p1", ofProject: true, row: 1},
		"this session": {tab: "b", project: "p1"},
	} {
		h := press(words)
		if f, ok := h.m.OpenFloatNow().(*decidesFloat); !ok || *f != want {
			t.Errorf("%q opened %+v, want %+v", words, h.m.OpenFloatNow(), want)
		}
	}
	h = press("Project settings")
	if p := h.m.settingsPage; !h.m.placeShowing() || p.here != "p1" || p.group != groupProject {
		t.Error("the settings button didn't open the project's settings")
	}
}

// The key opens the sliders on the project, with tab for just this session, and
// on the session when it's in no project.
func TestTheSlidersKeyOpensOnTheProject(t *testing.T) {
	h := ledWindow(t, 200, eggSteps())
	h.m.openDecidesHere()
	f, ok := h.m.OpenFloatNow().(*decidesFloat)
	if !ok || !f.ofProject || f.project != "p1" {
		t.Fatalf("it opened %+v", h.m.OpenFloatNow())
	}
	h.press("tab")
	if f.ofProject || f.tab != "m" {
		t.Errorf("tab went to %+v", f)
	}
	h.m.pressDecides(protocol.TabAbout{Tab: "c"}, actDecides)
	if f, ok := h.m.OpenFloatNow().(*decidesFloat); !ok || f.ofProject || f.tab != "c" {
		t.Errorf("in no project it opened %+v", h.m.OpenFloatNow())
	}
}

// The pointer lights each button of the line by itself, and nothing between.
func TestTheLinesButtonsLight(t *testing.T) {
	h := ledWindow(t, 200, eggSteps())
	l := h.m.decidesLine(protocol.TabAbout{Tab: "b"}, 190, false)
	at := func(words string) int { return ansi.StringWidth(l.text()[:strings.Index(l.text(), words)]) }
	if s := l.hoverAt(at("Tells"), 0, 0); s.X != at("Tells")-1 || s.W != len(" Tells you: card ") {
		t.Errorf("over Tells you: %+v", s)
	}
	for _, x := range []int{0, at("Project settings") - 3} { // the words, and the border
		if s := l.hoverAt(x, 0, 0); s.W != 0 {
			t.Errorf("over cell %d: %+v", x, s)
		}
	}
}
