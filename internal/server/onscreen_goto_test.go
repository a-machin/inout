package server

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/plugin"
)

// inout goto to the tab the window is already on, with a float over it: the
// float closes, as it does for a goto to any other tab.
func TestGotoTheTabUnderAFloat(t *testing.T) {
	for _, c := range []struct {
		name string
		open func(j *joined)
	}{
		{"the main harness", func(j *joined) { j.ctrl(tea.KeySpace) }},
		{"a shell in the global float", func(j *joined) { j.shells() }},
		{"the project float's forum", func(j *joined) {
			j.do(func() tea.Cmd { return j.m.OpenScope(app.ProjectFloat, "forum") })
		}},
		{"a plugin's popover", func(j *joined) {
			installFakeWith(j.t, "fake", nil, []string{"startup"}, map[string]any{}, popoverManifest)
			j.srv.loadPlugins()
			waitPlugin(j.t, j.srv, "fake", plugin.StateRunning)
			if _, err := callAs(j.t, j.srv, "fake", "space/open", map[string]any{"tab": j.ids["a2"], "space": "fake.pop"}); err != nil {
				j.t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			j := joinPrograms(t)
			defer j.notePrograms()
			c.open(j)
			j.opened()
			time.Sleep(6 * time.Second) // else A may be typing in the float, which keeps it up
			j.goTo(j.ids["a2"])
			if w, s := j.agree(); w != s || w != (standing{tab: j.ids["a2"], project: "pa"}) {
				t.Errorf("after the goto the window is at %+v, the server at %+v, want both on a2 with nothing over it", w, s)
			}
		})
	}
}

// One Ash is typing in stays up, and the server still has it in front.
func TestGotoTheTabUnderAFloatBeingTypedIn(t *testing.T) {
	j := joinPrograms(t)
	defer j.notePrograms()
	j.shells()
	float := j.opened()
	j.typed("ls")
	j.goTo(j.ids["a2"])
	want := standing{tab: j.ids["a2"], project: "pa", float: float}
	if w, s := j.agree(); w != want || s != want {
		t.Errorf("the window is at %+v, the server at %+v, want both at %+v", w, s, want)
	}
}

// A goto to the session a page hides takes the page away, as one to any other
// session does. No float's tab is in front then, so only the page says A can't
// see it.
func TestGotoTheTabUnderAPage(t *testing.T) {
	for name, key := range map[string]string{"the overview": "w", "catch me up": "y", "changes": "V"} {
		t.Run(name, func(t *testing.T) {
			j := joinPrograms(t)
			defer j.notePrograms()
			page := func() (up bool) {
				j.do(func() tea.Cmd { up = j.m.OpenFloatNow() != nil; return nil })
				return up
			}
			j.ctrl('b')
			j.typed(key)
			eventually(t, 5*time.Second, "the page", page)
			on := standing{tab: j.ids["a2"], project: "pa"}
			j.still(on)
			time.Sleep(6 * time.Second) // else A may be typing in it
			j.goTo(j.ids["a2"])
			eventually(t, 5*time.Second, "the page to go", func() bool { return !page() })
			j.still(on)
		})
	}
}
