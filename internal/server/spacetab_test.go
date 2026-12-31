package server

import (
	"github.com/AaronMachin/inout/internal/work"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// tabsManifest declares fake's two permanent tabs, one in each float, beside
// a plain space.
const tabsManifest = spacesManifest + `
[[spaces]]
id = "fake.all"
title = "All"
kind = "tab"
scope = "global"
icon = "◆"
command = ["sh", "-c", "env > \"$INOUT_PLUGIN_DATA/env-all\"; exec sleep 60"]

[[spaces]]
id = "fake.here"
title = "Here"
kind = "tab"
scope = "project"
icon = "◇"
command = ["sh", "-c", "env > \"$INOUT_PLUGIN_DATA/env-here\"; exec sleep 60"]
`

// spaceTabs is every permanent tab of a plugin's.
func spaceTabs(ts *Tabs) (out []*Tab) {
	for _, tab := range ts.List() {
		if tab.Record.SpaceTab() {
			out = append(out, tab)
		}
	}
	return out
}

// askTab asks for the tab of space in project's float as a window does, and
// gives the answer: the tab, or why there's none.
func (c *testClient) askTab(id, project, space string) (tab, why string) {
	c.t.Helper()
	c.send(protocol.Message{Type: protocol.TypeSpaceTab, ID: id, Project: project, Space: space})
	m := c.next("the answer to "+id, func(m protocol.Message) bool {
		return m.ID == id && (m.Type == protocol.TypeSpaceTab || m.Type == protocol.TypeError)
	})
	return m.Tab, m.Text
}

func TestSpaceTabOnePerFloat(t *testing.T) {
	installFakeTabs := func() string {
		return installFakeWith(t, "fake", []string{"tabs.read"}, []string{"startup"},
			map[string]any{"subscribe": []string{"tab/opened", "tab/closed", "window/focus", "space/shown"}}, tabsManifest)
	}
	srv, ts, ids, c := projectWindow(t)
	msgs := installFakeTabs()
	srv.loadPlugins()
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	c.show(ids["main"], 80, 24, ids["main"])
	eventually(t, 5*time.Second, "window/focus", func() bool { return len(heard(msgs, "window/focus")) == 1 })

	all, why := c.askTab("q1", "", "fake.all")
	if all == "" {
		t.Fatal(why)
	}
	// Whichever project A asks from, the global float has the one.
	if again, why := c.askTab("q2", "ab-642", "fake.all"); again != all {
		t.Fatalf("asked again: %q %q, want %q", again, why, all)
	}
	here, why := c.askTab("q3", "ab-642", "fake.here")
	other, _ := c.askTab("q4", "ab-700", "fake.here")
	if here == "" || other == "" || here == other || here == all {
		t.Fatalf("the projects' tabs are %q and %q (%s)", here, other, why)
	}
	if n := len(spaceTabs(ts)); n != 3 {
		t.Fatalf("%d tabs, want 3", n)
	}
	r := ts.Get(here).Record
	if r.Space != "fake/fake.here" || r.ProjectID != "ab-642" || r.FloatOf != "" || r.Name != "Here" || r.InBar() || !r.InFloat() {
		t.Fatalf("the project's tab: %+v", r)
	}
	for _, bad := range [][2]string{{"", "fake.here"}, {"nope", "fake.here"}, {"", "fake.notes"}, {"", "fake.none"}} {
		if tab, why := c.askTab("bad", bad[0], bad[1]); tab != "" || why == "" {
			t.Errorf("asking for %v gave %q %q, want a reason", bad, tab, why)
		}
	}

	env := readSoon(t, filepath.Join(paths.PluginData("fake"), "env-all"))
	if !strings.Contains(env, "INOUT_SPACE_SCOPE=global\n") || !strings.Contains(env, "INOUT_SPACE_ID=fake.all\n") ||
		!strings.Contains(env, "INOUT_SPACE_DIR="+paths.PluginDir("fake")+"\n") ||
		strings.Contains(env, "INOUT_SPACE_PROJECT") || strings.Contains(env, "INOUT_SPACE_OWNER") {
		t.Errorf("the global tab's environment:\n%s", env)
	}
	if env := readSoon(t, filepath.Join(paths.PluginData("fake"), "env-here")); !strings.Contains(env, "INOUT_SPACE_SCOPE=project\n") ||
		!strings.Contains(env, "INOUT_SPACE_PROJECT=ab-") || !strings.Contains(env, "INOUT_SPACE_DIR="+paths.ProjectDir("ab-")) {
		t.Errorf("the project tab's environment:\n%s", env)
	}

	// The plugin hears of each showing, with the session under the float, and
	// nothing else: A hasn't moved to another session.
	shownAt := func(n int, want map[string]any) {
		t.Helper()
		eventually(t, 5*time.Second, "space/shown", func() bool { return len(heard(msgs, "space/shown")) == n })
		got := heard(msgs, "space/shown")[n-1]
		for k, v := range want {
			if got[k] != v {
				t.Errorf("space/shown %v, want %s %v", got, k, v)
			}
		}
	}
	c.show(all, 80, 24, ids["main"], all)
	shownAt(1, map[string]any{"space": "fake.all", "tab": ids["main"], "window": "client-1"})
	c.show(ids["main"], 80, 24, ids["main"])
	c.show(all, 80, 24, ids["main"], all)
	shownAt(2, map[string]any{"space": "fake.all", "tab": ids["main"]})
	c.show(all, 100, 24, ids["main"], all) // a new size is no new showing
	c.show(here, 80, 24, ids["main"], here)
	shownAt(3, map[string]any{"space": "fake.here", "tab": ids["main"], "projectId": "ab-642"})
	if n := len(heard(msgs, "window/focus")); n != 1 {
		t.Errorf("%d window/focus, want 1", n)
	}
	for _, id := range []string{all, here, other} {
		if slices.ContainsFunc(heard(msgs, "tab/opened"), func(p map[string]any) bool { return tabOf(p) == id }) {
			t.Errorf("the plugin was told that %s opened", id)
		}
	}
	for _, l := range srv.listed(ts.Get(ids["main"]).Record, time.Now()) {
		if l.ID == all || l.ID == here {
			t.Errorf("list has %s", l.Name)
		}
	}

	// Started afresh, it's told again what the window shows, whose program
	// is the new one's.
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed", Args: []byte(`{"restart":["fake"]}`)}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	eventually(t, 10*time.Second, "its tabs to close", func() bool { return len(spaceTabs(ts)) == 0 })

	// A project's tab goes as the project is archived; the global one stays.
	all, _ = c.askTab("q5", "", "fake.all")
	here, _ = c.askTab("q6", "ab-700", "fake.here")
	if err := srv.archiveProject("ab-700", nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the archived project's tab to close", func() bool { return ts.Get(here) == nil })
	if ts.Get(all) == nil {
		t.Error("the global tab closed too")
	}
	if tab, why := c.askTab("q7", "ab-700", "fake.here"); tab != "" || !strings.Contains(why, "archived") {
		t.Errorf("in an archived project: %q %q", tab, why)
	}
}

func TestSpaceShownAsPluginStarts(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", []string{"tabs.read"}, []string{"startup"},
		map[string]any{"subscribe": []string{"space/shown"}}, tabsManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	c := windowOn(t, srv, x)
	all, _ := c.askTab("q", "", "fake.all")
	c.show(all, 80, 24, x, all)
	eventually(t, 5*time.Second, "space/shown", func() bool { return len(heard(msgs, "space/shown")) == 1 })
	// Anything else of a plugin's changing says nothing.
	srv.pluginsChanged()
	time.Sleep(100 * time.Millisecond)
	if n := len(heard(msgs, "space/shown")); n != 1 {
		t.Fatalf("%d space/shown after a change, want 1", n)
	}
	// As it would be had the plugin stopped and started.
	srv.mu.Lock()
	srv.ranPlugins = nil
	srv.mu.Unlock()
	srv.pluginsChanged()
	eventually(t, 5*time.Second, "space/shown again", func() bool { return len(heard(msgs, "space/shown")) == 2 })
}

// What a program asked a space tab to be opened at comes with the
// space/shown that follows, once.
func TestSpaceShownCarriesWhatWasAsked(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", []string{"tabs.read"}, []string{"startup"},
		map[string]any{"subscribe": []string{"space/shown"}}, tabsManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	c := windowOn(t, srv, x)
	all, _ := c.askTab("q", "", "fake.all")
	if _, errText := opCall(t, srv, "space-open", x, map[string]any{"plugin": "fake", "space": "fake.all", "arg": "d3"}); errText != "" {
		t.Fatal(errText)
	}
	c.show(all, 80, 24, x, all)
	eventually(t, 5*time.Second, "space/shown", func() bool { return len(heard(msgs, "space/shown")) == 1 })
	if got := heard(msgs, "space/shown")[0]; got["arg"] != "d3" {
		t.Fatalf("space/shown %v, want arg d3", got)
	}
	c.show(x, 80, 24, x)
	c.show(all, 80, 24, x, all)
	eventually(t, 5*time.Second, "space/shown again", func() bool { return len(heard(msgs, "space/shown")) == 2 })
	if got := heard(msgs, "space/shown")[1]; got["arg"] != nil {
		t.Fatalf("the arg came again: %v", got)
	}
}

// An ask carries where the caller is: its project's name and repo, so a bare
// decision id is looked for there and nowhere else. With no project it's the
// caller's own repo.
func TestSpaceShownSaysWhereTheAskCameFrom(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", []string{"tabs.read"}, []string{"startup"},
		map[string]any{"subscribe": []string{"space/shown"}}, tabsManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	repo := t.TempDir()
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	srv.work = ws
	if _, err := srv.work.Create("AB-800", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := srv.work.SetRepo("ab-800", repo); err != nil {
		t.Fatal(err)
	}
	x, y, _ := threeTabs(t, ts, dir) // after srv.work, which the event loop reads
	ts.MoveToProject(y, "ab-800", "")
	c := windowOn(t, srv, x)
	all, _ := c.askTab("q", "", "fake.all")
	ask := func(from string, n int) map[string]any {
		t.Helper()
		c.show(from, 80, 24, from)
		eventually(t, 5*time.Second, "the window on the caller", func() bool { return len(srv.windowsOn(from)) == 1 })
		if _, errText := opCall(t, srv, "space-open", from, map[string]any{"plugin": "fake", "space": "fake.all", "arg": "d3"}); errText != "" {
			t.Fatal(errText)
		}
		c.show(all, 80, 24, from, all)
		eventually(t, 5*time.Second, "space/shown", func() bool { return len(heard(msgs, "space/shown")) == n })
		return heard(msgs, "space/shown")[n-1]
	}
	if got := ask(y, 1); got["argProject"] != "AB-800" || got["argRepo"] != repo {
		t.Fatalf("from a project: %v, want AB-800 and %s", got, repo)
	}
	r, _ := ts.listedRecord(x)
	if got := ask(x, 2); got["argProject"] != nil || got["argRepo"] != r.Repo || r.Repo == "" {
		t.Fatalf("from no project: %v, want repo %q", got, r.Repo)
	}
}

// A plugin's calls about a tab's spaces don't reach its permanent tabs.
func TestSpaceCallsRefuseATab(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, tabsManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	for _, m := range []string{"space/open", "space/close", "space/hide"} {
		if _, err := callAs(t, srv, "fake", m, map[string]any{"tab": x, "space": "fake.all"}); err == nil || !strings.Contains(err.Error(), "tab of a float") {
			t.Errorf("%s: %v", m, err)
		}
	}
	if n := len(floatsOf(ts)) + len(spaceTabs(ts)); n != 0 {
		t.Errorf("%d were opened", n)
	}
}

func TestSpaceTabAfterRestartAndReboot(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, tabsManifest)
	data := t.TempDir()
	sp := plugin.Space{ID: "fake.all", Title: "All", Kind: "tab", Scope: "global", Command: []string{"sleep", "60"}}
	first := newTabs(t)
	f, err := first.OpenSpaceTab("", "fake", dir, sp, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	first.DetachAll()
	second := newTabs(t)
	Start(second, saved(t))
	if again, err := second.OpenSpaceTab("", "fake", dir, sp, spaceEnv(data)); err != nil || again.Record.ID != f.Record.ID {
		t.Fatalf("after the server restarted: %v, %v; want the same tab", again, err)
	}

	third := newTabs(t)
	Start(third, []store.TabRecord{
		{ID: "s1", Kind: "command", Cwd: dir, Argv: []string{"sleep", "60"}, Name: "All", Space: "fake/fake.all"},
		{ID: "s2", Kind: "command", Cwd: dir, Argv: []string{"sleep", "60"}, Name: "Gone", Space: "nobody/nobody.all"},
	})
	if third.Get("s1") == nil || third.Get("s2") != nil {
		t.Errorf("after the machine restarted: %v and %v, want only the first", third.Get("s1"), third.Get("s2"))
	}
}

// An update that turns a space into a tab of a float, or back, closes what
// the old kind left open.
func TestSpaceTabStrays(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, tabsManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	sp := plugin.Space{Title: "T", Kind: "tab", Scope: "global", Command: []string{"sh", "-c", `env > "$INOUT_PLUGIN_DATA/env-all"; exec sleep 60`}}
	open := func(owned bool, id string) string {
		t.Helper()
		sp := sp
		sp.ID = id
		var tab *Tab
		var err error
		if owned {
			tab, err = ts.OpenSpace(x, "fake", dir, sp, os.Environ())
		} else {
			tab, err = ts.OpenSpaceTab("", "fake", dir, sp, os.Environ())
		}
		if err != nil {
			t.Fatal(err)
		}
		return tab.Record.ID
	}
	stay := []string{open(true, "fake.notes"), open(false, "fake.all")}
	stray := []string{open(true, "fake.all"), open(false, "fake.notes"), open(false, "fake.here")}
	srv.closeStraySpaces()
	for _, id := range stray {
		eventually(t, 5*time.Second, "the stray to close", func() bool { return ts.Get(id) == nil })
	}
	for _, id := range stay {
		if ts.Get(id) == nil {
			t.Errorf("%s closed too", id)
		}
	}
}

// A plugin that has become a built-in, or moved, runs another program for the
// same tab: one still running the old is closed, so the next is the new. A tab's
// own space is left, as an editor may be open in it.
func TestASpaceTabRunningAnotherProgramCloses(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, tabsManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	old := []string{"sleep", "60"}
	tab, err := ts.OpenSpaceTab("", "fake", dir, plugin.Space{ID: "fake.all", Title: "All", Kind: "tab", Scope: "global", Command: old}, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	own, err := ts.OpenSpace(x, "fake", dir, plugin.Space{ID: "fake.notes", Title: "Notes", Command: old}, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	srv.closeStraySpaces()
	eventually(t, 5*time.Second, "the tab running the old program to close", func() bool { return ts.Get(tab.Record.ID) == nil })
	if ts.Get(own.Record.ID) == nil {
		t.Error("the tab's own space closed too")
	}
	now, err := srv.openSpaceTab("", "fake.all")
	if err != nil {
		t.Fatal(err)
	}
	srv.closeStraySpaces()
	time.Sleep(300 * time.Millisecond)
	if ts.Get(now.Record.ID) == nil {
		t.Error("the one running the plugin's own program closed")
	}
}

// A program in a float's tab that takes A to a session closes the float over
// it. A goto from a session's own tab doesn't.
func TestGotoFromASpaceTab(t *testing.T) {
	srv, _, ids, c := projectWindow(t)
	installFakeWith(t, "fake", []string{"tabs.read"}, []string{"startup"}, map[string]any{"subscribe": []string{"tab/opened"}}, tabsManifest)
	srv.loadPlugins()
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	all, why := c.askTab("q1", "", "fake.all")
	if all == "" {
		t.Fatal(why)
	}
	c.show(all, 80, 24, ids["main"], all)
	isHide := func(m protocol.Message) bool { return m.Type == protocol.TypeSpaceHide }
	moved := func(id string) func(protocol.Message) bool {
		return func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Focused == id }
	}
	if _, errText := opCall(t, srv, "goto", ids["main"], map[string]string{"id": ids["a2"]}); errText != "" {
		t.Fatal(errText)
	}
	c.next("the window on a2", moved(ids["a2"]))
	c.none("a session's goto closing the float", 200*time.Millisecond, isHide)

	c.show(all, 80, 24, ids["a2"], all)
	if _, errText := opCall(t, srv, "goto", all, map[string]string{"id": ids["main"]}); errText != "" {
		t.Fatal(errText)
	}
	if m := c.next("the float closing", isHide); m.Tab != all || m.Focused != ids["main"] {
		t.Fatalf("told to close %q going to %q, want %q going to %q", m.Tab, m.Focused, all, ids["main"])
	}
}
