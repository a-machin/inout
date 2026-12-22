package server

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/plugin"
)

// joinPopover is a window on a2 with the plugin fake, which has a popover,
// running.
func joinPopover(t *testing.T) *joined {
	t.Helper()
	j := join(t, false)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, popoverManifest)
	j.srv.loadPlugins()
	waitPlugin(t, j.srv, "fake", plugin.StateRunning)
	j.put(false)
	return j
}

// searchPreviews has A press / in column 2 and type what finds b1, and waits
// for both sides to be on it.
func (j *joined) searchPreviews() {
	j.t.Helper()
	j.do(func() tea.Cmd { j.m.Focus(app.BlockList); return nil })
	j.typed("/b1")
	b1 := standing{tab: j.ids["b1"], project: "pb"}
	eventually(j.t, 10*time.Second, "both to be on the session found", func() bool { return j.window() == b1 && j.server() == b1 })
}

// searchLeft is esc esc: both sides are back on a2.
func (j *joined) searchLeft() {
	j.t.Helper()
	j.give(tea.KeyPressMsg{Code: tea.KeyEscape})
	j.give(tea.KeyPressMsg{Code: tea.KeyEscape})
	eventually(j.t, 10*time.Second, "both to be back on a2", func() bool {
		w, s := j.window(), j.server()
		return w.tab == j.ids["a2"] && s.tab == j.ids["a2"]
	})
}

// wantPopover waits longer than A typing holds a plugin's float back.
func (j *joined) wantPopover() {
	j.t.Helper()
	pop := spaceTabOf(j.ts, j.ids["a2"], "fake/fake.pop")
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if pop == nil {
			pop = spaceTabOf(j.ts, j.ids["a2"], "fake/fake.pop")
		}
		if pop != nil && j.window().float == pop.Record.ID {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	j.t.Errorf("back on a2 the window is at %+v, the server at %+v, want the popover up (its tab: %v)", j.window(), j.server(), pop != nil)
}

func TestPopoverOpensWithNoSearch(t *testing.T) {
	j := joinPopover(t)
	defer j.notePrograms()
	if _, err := callAs(t, j.srv, "fake", "space/open", map[string]any{"tab": j.ids["a2"], "space": "fake.pop"}); err != nil {
		t.Fatal(err)
	}
	j.wantPopover()
}

// A plugin opens its popover for the session A was on while search previews
// another: it shows once A is back.
func TestPopoverAskedForDuringASearchPreview(t *testing.T) {
	j := joinPopover(t)
	defer j.notePrograms()
	j.searchPreviews()
	if _, err := callAs(t, j.srv, "fake", "space/open", map[string]any{"tab": j.ids["a2"], "space": "fake.pop"}); err != nil {
		t.Fatal(err)
	}
	j.settle(100 * time.Millisecond)
	j.searchLeft()
	j.wantPopover()
}

// The same asked for by a program in the tab, with the space-open call.
func TestSpaceOpenDuringASearchPreview(t *testing.T) {
	j := joinPopover(t)
	defer j.notePrograms()
	j.searchPreviews()
	if _, errText := opCall(t, j.srv, "space-open", j.ids["a2"], map[string]any{"plugin": "fake", "space": "fake.pop"}); errText != "" {
		t.Errorf("space-open: %s", errText)
	}
	j.searchLeft()
	j.wantPopover()
}

// Enter on the session found leaves the one search was opened from: its popover
// doesn't open over the other, and a program asking there is told so.
func TestPopoverOfASessionLeftBySearch(t *testing.T) {
	j := joinPopover(t)
	defer j.notePrograms()
	j.searchPreviews()
	if _, err := callAs(t, j.srv, "fake", "space/open", map[string]any{"tab": j.ids["a2"], "space": "fake.pop"}); err != nil {
		t.Fatal(err)
	}
	j.typed("\r")
	time.Sleep(7 * time.Second) // longer than typing holds a float back
	if w, s := j.agree(); w != s || w != (standing{tab: j.ids["b1"], project: "pb"}) {
		t.Errorf("the window is at %+v, the server at %+v, want b1 with nothing over it", w, s)
	}
	if _, errText := opCall(t, j.srv, "space-open", j.ids["a2"], map[string]any{"plugin": "fake", "space": "fake.pop"}); errText == "" {
		t.Error("space-open says it opened on a session no window is on")
	}
}
