package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/acts"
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
	if !strings.Contains(h.plain(), "Focus mode: Recipe app · 1 needs you elsewhere") {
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
	if got := h.plain(); strings.Contains(got, "Sign-in form") || strings.Contains(got, "◆") || !strings.Contains(got, "1 needs you elsewhere") {
		t.Errorf("the bar should only count it:\n%s", got)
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
	h.m.notice = "" // as the next key does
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

func TestFocusModeAlwaysCountsWhoWaitsElsewhere(t *testing.T) {
	h, _ := focusHarness(t)
	h.focusOn(&protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}, focusTabsList()...)
	if got := ansi.Strip(h.m.focusBar(200)); strings.Contains(got, "elsewhere") {
		t.Errorf("%q counts nobody", got)
	}
	tabs := nowAsks(nowAsks(focusTabsList(), "l1", "push it?", h.m.now()), "l2", "which address?", h.m.now())
	h.focusOn(h.m.focusOn, tabs...)
	for room, want := range map[int]string{200: "2 need you elsewhere", 48: "2 need you elsewhere", 34: "2 need you elsewhere", 20: "2 need you elsewhere", 5: "+2"} {
		if got := ansi.Strip(h.m.focusBar(room)); !strings.Contains(got, want) || ansi.StringWidth(got) > room {
			t.Errorf("in %d columns it's %q, want %q in it", room, got, want)
		}
	}
	// The focused project's own waits too, with a long name.
	busy := nowAsks(append(slices.Clone(tabs), protocol.TabInfo{ID: "r2", Name: "A shopping list with a very long name to fit in the bar", Kind: "claude", Order: 3, ProjectID: "recipe"}), "r2", "which unit?", h.m.now())
	busy[3].Attention = []protocol.Attention{{Source: decisionsPlugin, Text: "Pick a unit"}}
	h.focusOn(h.m.focusOn, busy...)
	for _, w := range []int{160, 110, 90, 80} {
		h.update(tea.WindowSizeMsg{Width: w, Height: 30})
		if got := shellBarText(h); !strings.Contains(got, "2 need you elsewhere") && !strings.Contains(got, "+2") {
			t.Errorf("%d wide the bar has no count: %q", w, got)
		}
	}
	h.focusOn(h.m.focusOn, tabs...)
	h.m.focused = "l1"
	if n := h.m.waitingOutside().n; n != 1 {
		t.Errorf("on l1 it counts %d, want only the one they aren't on", n)
	}
	h.m.focused = "r1"
	h.m.openPalette(false)
	if !slices.ContainsFunc(h.m.paletteResults(), func(it palItem) bool {
		return it.action == keys.LeaveFocus && strings.Contains(it.label, "2 need you elsewhere")
	}) {
		t.Error("the palette's way to leave doesn't count them")
	}
}

func TestAnAgentTurnsFocusModeOnAndOff(t *testing.T) {
	h, _ := focusHarness(t)
	ask := func(name, project string) protocol.Act {
		h.srv.take()
		h.server(protocol.Message{Type: protocol.TypeAct, ID: "1", Act: &protocol.Act{Name: name, Project: project, By: "Photo prototype"}})
		return *h.srv.last(t, protocol.TypeAct).Act
	}
	if got := ask(acts.FocusProject, "login"); got.Why != "" || got.Busy || got.Undo != acts.LeaveFocus || !strings.Contains(got.Said, "Login page") {
		t.Fatalf("answered %+v", got)
	}
	if got := ask(acts.FocusProject, ""); got.Why == "" {
		t.Errorf("the top level: answered %+v, want why not", got)
	}
	h.focusOn(&protocol.Focus{Project: "login", Since: h.m.now().Unix()}, nowAsks(focusTabsList(), "r1", "which unit?", h.m.now())...)
	if got := ask(acts.FocusProject, "login"); got.Undo != "" || !strings.Contains(got.Said, "already") {
		t.Errorf("on it already: answered %+v", got)
	}
	if got := ask(acts.LeaveFocus, ""); got.Undo != acts.FocusProject+" login" || h.m.focusOn != nil || h.m.mode != modeOpened {
		t.Errorf("leaving: answered %+v, focus %v, mode %v, want it off with the list up", got, h.m.focusOn, h.m.mode)
	}
	if want := "Photo prototype: focus mode is off"; h.m.notice != want {
		t.Errorf("the bar says %q, want %q", h.m.notice, want)
	}
	h.m.closeOpened()
	h.focusOn(nil, focusTabsList()...)
	h.focusOn(&protocol.Focus{Project: "recipe", Since: h.m.now().Unix() + 9}, focusTabsList()...)
	h.m.notice = "something older"
	if got := ask(acts.LeaveFocus, ""); !strings.HasPrefix(h.m.notice, "Photo prototype: focus mode is off and nothing") {
		t.Errorf("answered %+v, the bar says %q", got, h.m.notice)
	}
}

func TestFocusModeNarrowsAllProjectsAndWhatWasJustOpened(t *testing.T) {
	h, _ := focusHarness(t)
	tabs := focusTabsList()
	h.m.opened.tabs, h.m.opened.until = []string{"l1"}, h.m.now().Add(time.Minute)
	h.m.focused = "r1"
	if len(h.m.openedNow()) != 1 {
		t.Fatal("l1 should be just opened with focus mode off")
	}
	h.focusOn(&protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}, tabs...)
	if got := h.m.openedNow(); len(got) != 0 {
		t.Errorf("still says %v was just opened", got)
	}
	var ids []string
	for _, r := range h.m.shell.list.everythingRows(h.m, 40) {
		if r.Tab != "" {
			ids = append(ids, r.Tab)
		}
	}
	if !slices.Equal(ids, []string{"r1"}) {
		t.Errorf("All projects lists %v, want only r1", ids)
	}
}

func TestFocusModeUnderAnotherProjectsFoldedHeading(t *testing.T) {
	h, _ := focusHarness(t)
	h.m.projects = []protocol.ProjectInfo{{ID: "login", Name: "Login page", Repo: "/r", Working: 2}, {ID: "recipe", Name: "Recipe app", Repo: "/r", NeedsYou: 1}, {ID: "third", Name: "Shopping list", Repo: "/r", NeedsYou: 1}}
	h.m.focusOn = &protocol.Focus{Project: "recipe"}
	row := col1Row{Kind: col1Repo, ID: repoRow("/r"), Repo: "/r", Project: "login", Open: true, Folded: true, Counts: col1Counts{Working: 2, NeedsYou: 2}}
	got := h.m.focusRows([]col1Row{row})
	if len(got) != 1 || got[0].Counts != (col1Counts{Working: 2, NeedsYou: 1}) {
		t.Fatalf("rows %+v, want the open project's counts and the focused one's", got)
	}
}

func TestFocusModeCountsWhileScrolledBack(t *testing.T) {
	tabs := focusTabsList()
	tabs[0].ID = "a" // the tab fill and pump are about
	h := start(t, testSettings(t), 160, testWinH, tabs)
	h.clock()
	h.focusOn(&protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}, nowAsks(tabs, "l1", "push it?", h.m.now())...)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	h.update(wheel(true, 90, 6))
	if h.pump() == 0 {
		t.Fatal("no history asked for")
	}
	if got := shellBarText(h); !strings.Contains(got, "lines back · 1 needs you elsewhere") {
		t.Errorf("scrolled back the bar says %q", got)
	}
}

// focusWindow is a 200×50 window on its first tabs with focus mode on the
// Recipe app, told that needsYou has waited longest.
func focusWindow(t *testing.T, needsYou string, tabs []protocol.TabInfo, projects []protocol.ProjectInfo) *harness {
	t.Helper()
	h := newWindow(t, needsYou)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, FocusMode: &protocol.Focus{Project: "recipe", Since: 1}})
	return h
}

// flagged has tab id flagged at.
func flagged(tabs []protocol.TabInfo, id string, at int64) []protocol.TabInfo {
	tabs = slices.Clone(tabs)
	i := tabIndex(tabs, id)
	tabs[i].State, tabs[i].Look, tabs[i].LookAt = "done", "which form?", at
	return tabs
}

// A new window opens in the project focus mode is on. Opening on a session
// puts its flag out, so one elsewhere is never shown, not even under a float.
func TestANewWindowOpensInTheFocusedProject(t *testing.T) {
	harnessToo := append(focusTabsList(), protocol.TabInfo{ID: "h", Name: "main", Kind: "claude", Order: 3, Role: "harness", State: "done"},
		protocol.TabInfo{ID: "z", Name: "zsh", Kind: "shell", Order: 4})
	two := append(slices.Clone(harnessToo), protocol.TabInfo{ID: "r2", Name: "Till refund", Kind: "claude", Order: 5, ProjectID: "recipe", State: "done"})
	last := []protocol.ProjectInfo{{ID: "recipe", Name: "Recipe app", LastTab: "r2"}, {ID: "login", Name: "Login page"}}
	shell := append(slices.Clone(harnessToo), protocol.TabInfo{ID: "s", Name: "zsh", Kind: "shell", ProjectID: "recipe", FloatShell: true, Look: "done here", LookAt: 5})
	for _, c := range []struct {
		name, needsYou string
		tabs           []protocol.TabInfo
		projects       []protocol.ProjectInfo
		want           string
	}{
		{"the server names one elsewhere", "l1", flagged(harnessToo, "l1", 5), openedProjects, "r1"},
		{"it names none, and one elsewhere waits", "", flagged(harnessToo, "l1", 5), openedProjects, "r1"},
		{"the main harness waits", "h", flagged(harnessToo, "h", 5), openedProjects, "r1"},
		{"one of its own waits, for less long", "l1", flagged(flagged(two, "l1", 5), "r2", 9), openedProjects, "r2"},
		{"the one the user was last on", "", harnessToo, openedProjects, "r1"},
		{"the one the user was last on, not the first", "l1", flagged(two, "l1", 5), last, "r2"},
		{"its float's shell waits", "s", flagged(shell, "z", 3), openedProjects, "r1"},
	} {
		h := focusWindow(t, c.needsYou, c.tabs, c.projects)
		if h.m.focused != c.want {
			t.Errorf("%s: it opens on %q, want %q", c.name, h.m.focused, c.want)
		}
		h.srv.none(t, protocol.TypeHarness)
		for _, m := range h.srv.take() {
			for _, s := range m.Shown {
				if i := tabIndex(c.tabs, s.Tab); m.Type == protocol.TypeShow && i >= 0 && c.tabs[i].ProjectID != "recipe" {
					t.Errorf("%s: the server is told it shows %q", c.name, s.Tab)
				}
			}
		}
	}
}

// With no session in it the window is in the project with nothing open.
func TestANewWindowOpensInAnEmptyFocusedProject(t *testing.T) {
	tabs := flagged(append(focusTabsList()[1:], protocol.TabInfo{ID: "z", Name: "zsh", Kind: "shell", Order: 4}), "l1", 5)
	h := focusWindow(t, "l1", tabs, openedProjects)
	if got := h.srv.last(t, protocol.TypeProject); got.Project != "recipe" {
		t.Errorf("it asks for project %q", got.Project)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: openedProjects, Project: "recipe", FocusMode: &protocol.Focus{Project: "recipe", Since: 1}})
	if h.m.focused != "" || h.m.project != "recipe" || h.m.waitingOutside().n != 1 {
		t.Errorf("it's on %q in %q, with %d elsewhere", h.m.focused, h.m.project, h.m.waitingOutside().n)
	}
}

// Nor does a session that closes leave the window on one elsewhere that waits.
func TestAClosedTabDoesntOpenAHiddenOneThatWaits(t *testing.T) {
	on := &protocol.Focus{Project: "recipe", Since: 1}
	without := func(tabs []protocol.TabInfo, id string) []protocol.TabInfo {
		return slices.DeleteFunc(slices.Clone(tabs), func(t protocol.TabInfo) bool { return t.ID == id })
	}
	send := func(h *harness, project string, tabs []protocol.TabInfo) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: openedProjects, Project: project, FocusMode: on})
	}
	three := append(focusTabsList(), protocol.TabInfo{ID: "l3", Name: "Sign out", Kind: "claude", Order: 3, ProjectID: "login", State: "done"})
	for _, c := range []struct {
		name, project, from string
		tabs                []protocol.TabInfo
		want                string
	}{
		{"the focused project's last one", "recipe", "r1", flagged(three, "l1", 5), ""},
		{"beside one that waits", "login", "l1", flagged(three, "l2", 5), "l3"},
		{"with every other there waiting", "login", "l1", flagged(flagged(three, "l2", 5), "l3", 6), "r1"},
		{"with none waiting", "login", "l1", three, "l2"},
	} {
		h := start(t, testSettings(t), 160, 40, focusTabsList())
		send(h, c.project, c.tabs)
		h.m.SelectTab(c.from)
		send(h, c.project, c.tabs)
		if h.m.focused != c.from {
			t.Fatalf("%s: it starts on %q", c.name, h.m.focused)
		}
		send(h, c.project, without(c.tabs, c.from))
		if h.m.focused != c.want {
			t.Errorf("%s: it goes to %q, want %q", c.name, h.m.focused, c.want)
		}
	}
}

// Focus mode put on from another window takes a toast about a hidden session
// down, as the key for what needs the user goes to whatever a toast is about.
func TestFocusModeTakesDownAHiddenSessionsToast(t *testing.T) {
	h, _ := focusHarness(t)
	h.focusOn(nil, nowAsks(focusTabsList(), "l1", "Which form?", h.m.now())...)
	if h.m.shownToast() == nil {
		t.Fatal("no toast to take down")
	}
	h.focusOn(&protocol.Focus{Project: "recipe", Since: 1}, h.m.allTabs...)
	h.m.goToNeedsYou()
	if h.m.shownToast() != nil || h.m.focused != "r1" {
		t.Errorf("the key goes to %q", h.m.focused)
	}
}

// Focus mode going off with nothing open leaves it so, and once the user has gone
// somewhere closing a tab goes where it always did, as the server has it.
func TestFocusModeGoingOffWithNothingOpen(t *testing.T) {
	h, _ := focusHarness(t)
	send := func(project string, on *protocol.Focus, tabs []protocol.TabInfo) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: openedProjects, Project: project, FocusMode: on})
	}
	three := append(focusTabsList(), protocol.TabInfo{ID: "l3", Name: "Sign out", Kind: "claude", Order: 3, ProjectID: "login", State: "done"})
	tabs := flagged(three, "l2", 5)
	on := &protocol.Focus{Project: "recipe", Since: 1}
	send("recipe", on, tabs)
	send("recipe", on, tabs[1:])
	send("recipe", nil, tabs[1:])
	if h.m.focused != "" {
		t.Fatalf("leaving it opens %q", h.m.focused)
	}
	h.m.SelectTab("l1")
	send("login", nil, tabs[1:])
	send("login", nil, tabs[2:])
	if h.m.focused != "l2" {
		t.Errorf("with it off, closing one goes to %q, want the next, l2", h.m.focused)
	}
}

// budgetStops is those projects with the budgets of ids stopping them.
func budgetStops(ids ...string) []protocol.ProjectInfo {
	out := slices.Clone(openedProjects)
	for i := range out {
		if slices.Contains(ids, out[i].ID) {
			out[i].BudgetStops, out[i].Budget = true, "The week is at 85%. Stopped by your budget."
		}
	}
	return out
}

// A project elsewhere that its budget stopped counts once, however many
// sessions it has, and the words say that's what it is.
func TestFocusModeCountsAProjectItsBudgetStopped(t *testing.T) {
	h, _ := focusHarness(t)
	on := &protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}
	tell := func(on *protocol.Focus, projects []protocol.ProjectInfo, tabs ...protocol.TabInfo) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "recipe", FocusMode: on})
	}
	bar := func(room int) string { return ansi.Strip(h.m.focusBar(room)) }

	tell(on, budgetStops("recipe"), focusTabsList()...)
	if got := bar(200); strings.Contains(got, "elsewhere") {
		t.Errorf("the project it's on counts as elsewhere: %q", got)
	}
	tell(on, budgetStops("login"), focusTabsList()[0])
	if got := bar(200); strings.Contains(got, "elsewhere") {
		t.Errorf("one with no session counts: %q", got)
	}
	tell(on, budgetStops("login"), focusTabsList()...)
	if got := bar(200); !strings.Contains(got, "1 needs you elsewhere (1 budget stop)") {
		t.Errorf("the bar says %q", got)
	}
	if got := h.plain(); !strings.Contains(got, "1 needs you elsewhere (1 budget stop)") {
		t.Errorf("the window doesn't say:\n%s", got)
	}
	if h.m.waiting() != 0 {
		t.Errorf("%d waiting in the focused project", h.m.waiting())
	}
	asks := nowAsks(focusTabsList(), "l1", "push it?", h.m.now())
	tell(on, budgetStops("login"), asks...)
	for room, want := range map[int]string{200: "2 need you elsewhere (1 budget stop)", 36: "2 need you elsewhere (1 budget stop)", 20: "2 need you elsewhere", 5: "+2"} {
		if got := bar(room); !strings.Contains(got, want) || ansi.StringWidth(got) > room {
			t.Errorf("in %d columns it's %q, want %q in it", room, got, want)
		}
	}
	h.m.focused = "l2" // they're in that project
	if got := bar(200); !strings.Contains(got, "1 needs you elsewhere") || strings.Contains(got, "budget") {
		t.Errorf("in the stopped project it's %q", got)
	}
}

func TestLeavingFocusModeListsAProjectItsBudgetStopped(t *testing.T) {
	for name, c := range map[string]struct {
		asking []string
		rows   []string
		on     string // the row that says it
	}{
		"none asks":  {nil, []string{"l1"}, "l1"},
		"one asks":   {[]string{"l1"}, []string{"l1", "l2"}, "l2"},
		"every asks": {[]string{"l1", "l2"}, []string{"l1", "l2"}, "l1"},
	} {
		h, _ := focusHarness(t)
		tabs := focusTabsList()
		for _, id := range c.asking {
			tabs = nowAsks(tabs, id, "push it?", h.m.now())
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: budgetStops("login"), Project: "recipe", FocusMode: &protocol.Focus{Project: "recipe", Since: h.m.now().Unix()}})
		h.m.do(keys.LeaveFocus)
		if h.m.mode != modeOpened || !slices.Equal(h.m.opened.rows, c.rows) {
			t.Fatalf("%s: mode %v, rows %v, notice %q", name, h.m.mode, h.m.opened.rows, h.m.notice)
		}
		if got := h.m.opened.says[c.on]; !strings.Contains(got, "stopped by its budget") {
			t.Errorf("%s: %s says %q", name, c.on, got)
		}
	}
}
