package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// focusTabsList is a Recipe app session at work and two at work in Login page.
func focusTabsList() []protocol.TabInfo {
	return []protocol.TabInfo{
		{ID: "r1", Name: "Photo prototype", Kind: "claude", Order: 0, ProjectID: "recipe", State: "working"},
		{ID: "l1", Name: "Sign-in form", Kind: "claude", Order: 1, ProjectID: "login", State: "working"},
		{ID: "l2", Name: "Reset email", Kind: "claude", Order: 2, ProjectID: "login", State: "working"},
	}
}

// focusHarness is a 160×40 window on the Recipe app's session.
func focusHarness(t *testing.T) (h *harness, step func(time.Duration)) {
	t.Helper()
	h = start(t, testSettings(t), 160, 40, focusTabsList())
	step = h.clock()
	h.focusOn(nil, focusTabsList()...)
	return h, step
}

func (h *harness) focusOn(on *protocol.Focus, tabs ...protocol.TabInfo) {
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: openedProjects, Project: "recipe", FocusMode: on})
}

// nowAsks has tab id ask for the user.
func nowAsks(tabs []protocol.TabInfo, id, what string, at time.Time) []protocol.TabInfo {
	tabs = slices.Clone(tabs)
	i := tabIndex(tabs, id)
	tabs[i].State, tabs[i].NeedsYou, tabs[i].Since = "needs_you", what, at.Unix()
	return tabs
}

func TestFocusModeIsAPaletteAction(t *testing.T) {
	h, _ := focusHarness(t)
	has := func(a keys.Action) bool {
		h.m.openPalette(false)
		defer h.m.CloseFloat()
		return slices.ContainsFunc(h.m.paletteResults(), func(it palItem) bool { return it.kind == palAction && it.action == a })
	}
	if !has(keys.FocusProject) || has(keys.LeaveFocus) {
		t.Error("with it off the palette should have Focus on this project and no way to leave")
	}
	h.srv.take()
	h.m.do(keys.FocusProject)
	if got := h.srv.last(t, protocol.TypeFocusMode); got.Project != "recipe" {
		t.Fatalf("asked for focus on %q", got.Project)
	}
	h.focusOn(&protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}, focusTabsList()...)
	if has(keys.FocusProject) || !has(keys.LeaveFocus) {
		t.Error("with it on the palette should only have the way to leave")
	}
}

func TestFocusModeHidesTheOtherProjects(t *testing.T) {
	h, _ := focusHarness(t)
	golden(t, h, "focus-off-160x40")
	h.focusOn(&protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}, focusTabsList()...)
	h.focusOn(h.m.focusOn, nowAsks(focusTabsList(), "l1", "push it?", h.m.now())...)
	if got := h.plain(); strings.Contains(got, "Login page") || strings.Contains(got, "Sign-in form") {
		t.Errorf("the other project still shows:\n%s", got)
	}
	if h.m.toast != nil || h.m.waiting() != 0 || h.m.sessionsWorking() != 1 {
		t.Errorf("toast %v, %d waiting, %d working, want none, 0 and 1", h.m.toast, h.m.waiting(), h.m.sessionsWorking())
	}
	if !strings.Contains(h.plain(), "Focus mode: Recipe app") {
		t.Errorf("nothing says it's on:\n%s", h.plain())
	}
	golden(t, h, "focus-on-160x40")
}

func TestFocusModeStillShowsWhatItsProjectAsks(t *testing.T) {
	h, _ := focusHarness(t)
	h.press("ctrl+b", "1")
	tabs := append(focusTabsList(), protocol.TabInfo{ID: "r2", Name: "Shopping list", Kind: "claude", Order: 3, ProjectID: "recipe", State: "working"})
	on := &protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}
	h.focusOn(on, tabs...)
	h.focusOn(on, nowAsks(tabs, "r2", "which unit?", h.m.now())...)
	if h.m.toast == nil || h.m.toast.tab != "r2" || h.m.waiting() != 1 {
		t.Fatalf("toast %+v, %d waiting, want r2's", h.m.toast, h.m.waiting())
	}
}

func TestFocusModeHidesNotifications(t *testing.T) {
	h, step := focusHarness(t)
	h.m.focusOn = &protocol.Focus{Project: "recipe"}
	step(time.Second)
	at := h.m.now().UnixMilli()
	got := h.m.focusNotes([]protocol.Notification{
		{At: at, Kind: protocol.NotifyDone, Tab: "r1", Project: "recipe"},
		{At: at, Kind: protocol.NotifyNeedsYou, Tab: "l1", Project: "login"},
		{At: at, Kind: protocol.NotifyNeedsYou, Tab: "l2"},
		{At: at, Kind: protocol.NotifySignedOut},
	})
	if len(got) != 2 || got[0].Tab != "r1" || got[1].Kind != protocol.NotifySignedOut {
		t.Fatalf("kept %+v, want the project's own and the one about every session", got)
	}
}

func TestLeavingFocusModeListsWhatWaited(t *testing.T) {
	h, step := focusHarness(t)
	on := &protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}
	h.focusOn(on, focusTabsList()...)
	step(time.Minute)
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{
		{At: h.m.now().UnixMilli(), Kind: protocol.NotifyNeedsYou, Tab: "l2", Project: "login", Text: "which address?"}}})
	h.focusOn(on, nowAsks(focusTabsList(), "l1", "push it?", h.m.now())...)
	step(40 * time.Minute)
	h.srv.take()
	h.m.do(keys.LeaveFocus)
	if got := h.srv.last(t, protocol.TypeFocusMode); got.Project != "" {
		t.Fatalf("asked for focus on %q, want it off", got.Project)
	}
	if want := []string{"l1", "l2"}; h.m.mode != modeOpened || !slices.Equal(h.m.opened.rows, want) {
		t.Fatalf("mode %v, rows %v, want the list of %v", h.m.mode, h.m.opened.rows, want)
	}
	for id, want := range map[string]string{"l1": "waiting 40m · push it?", "l2": "no longer waiting"} {
		if got := h.m.opened.says[id]; !strings.Contains(got, want) {
			t.Errorf("%s says %q, want %q in it", id, got, want)
		}
	}
	h.press("enter")
	if h.m.focused != "l1" {
		t.Fatalf("enter went to %q, want l1", h.m.focused)
	}
}

func TestLeavingFocusModeWithNothingWaiting(t *testing.T) {
	h, _ := focusHarness(t)
	h.focusOn(&protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}, focusTabsList()...)
	h.m.do(keys.LeaveFocus)
	if h.m.mode != modeTab || h.m.notice != focusOff {
		t.Fatalf("mode %v, notice %q", h.m.mode, h.m.notice)
	}
}

func TestFocusModeKeepsAnotherProjectsBlockedSessionOffTheBar(t *testing.T) {
	h, _ := focusHarness(t)
	tabs := focusTabsList()
	tabs[1].Attention = []protocol.Attention{{Source: decisionsPlugin, Text: "Pick a colour"}}
	h.focusOn(nil, tabs...)
	if got := h.plain(); !strings.Contains(got, "needs you") {
		t.Fatalf("the bar should say so with focus mode off:\n%s", got)
	}
	h.focusOn(&protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}, tabs...)
	if got := h.plain(); strings.Contains(got, "Sign-in form") || strings.Contains(got, "need you") || strings.Contains(got, "needs you") {
		t.Errorf("the bar still has it:\n%s", got)
	}
}

func TestLeavingFocusModeListsAFloatsShell(t *testing.T) {
	h, step := focusHarness(t)
	on := &protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}
	shell := protocol.TabInfo{ID: "f1", Name: "Deploy", Kind: "claude", FloatShell: true, FloatOf: "l1", Running: true, State: "needs_you", NeedsYou: "push it?", Since: h.m.now().Unix()}
	h.focusOn(on, append(focusTabsList(), shell)...)
	if h.m.waiting() != 0 {
		t.Fatalf("%d waiting, want none in focus", h.m.waiting())
	}
	step(time.Minute)
	h.m.do(keys.LeaveFocus)
	if !slices.Equal(h.m.opened.rows, []string{"f1"}) || !strings.Contains(h.m.opened.says["f1"], "Login page · waiting") {
		t.Fatalf("rows %v say %v", h.m.opened.rows, h.m.opened.says)
	}
	if got := h.plain(); !strings.Contains(got, "Deploy") {
		t.Errorf("the list doesn't draw it:\n%s", got)
	}
}

// A list the server sent before it heard doesn't turn it back on, and one that
// says it went off by itself is said.
func TestFocusModeGoingOff(t *testing.T) {
	h, _ := focusHarness(t)
	on := func() *protocol.Focus { return &protocol.Focus{Project: "recipe", Since: 100} }
	h.focusOn(on(), focusTabsList()...)
	h.m.do(keys.LeaveFocus)
	h.focusOn(on(), focusTabsList()...)
	if h.m.focusOn != nil {
		t.Fatal("an old list turned it back on")
	}
	h.focusOn(nil, focusTabsList()...)
	if h.m.notice == focusEnded {
		t.Error("leaving it here isn't it ending by itself")
	}
	h.focusOn(on(), focusTabsList()...)
	if h.m.focusOn == nil {
		t.Fatal("it can't go on again")
	}
	h.focusOn(nil, focusTabsList()...)
	if h.m.focusOn != nil || h.m.notice != focusEnded {
		t.Errorf("notice %q, want %q", h.m.notice, focusEnded)
	}
	h.focusOn(on(), focusTabsList()...)
	h.m.link = linkReconnecting
	h.m.do(keys.LeaveFocus)
	if h.m.focusOn == nil || h.m.notice != focusNoServer {
		t.Errorf("left with no server to tell: notice %q", h.m.notice)
	}
}

func TestFocusModeFoldedHeadingCountsOnlyItsProject(t *testing.T) {
	h, _ := focusHarness(t)
	h.m.projects = []protocol.ProjectInfo{{ID: "recipe", Name: "Recipe app", Repo: "/r", Working: 1}, {ID: "login", Name: "Login page", Repo: "/r", NeedsYou: 1}}
	h.m.focusOn = &protocol.Focus{Project: "recipe"}
	row := col1Row{Kind: col1Repo, ID: repoRow("/r"), Repo: "/r", Project: "recipe", Folded: true, Counts: col1Counts{Working: 1, NeedsYou: 1}}
	got := h.m.focusRows([]col1Row{row})
	if len(got) != 1 || got[0].Counts != (col1Counts{Working: 1}) {
		t.Fatalf("rows %+v, want the heading with only its own project's counts", got)
	}
}
