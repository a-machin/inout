package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// decidesServer is a server with the Decisions plugin, which has said its steps:
// project's sessions take the easy ones and the default is nothing.
func decidesServer(t *testing.T) (srv *Server, ts *Tabs, project, one, msgs string) {
	t.Helper()
	dir := setup(t)
	msgs = installFake(t, decisionsPlugin, []string{"ui.notify", "tabs.read"}, []string{"startup"},
		map[string]any{"subscribe": []string{"tab/changed", "tab/opened"}})
	ts = newTabs(t)
	srv = newServer(ts, "test")
	t.Cleanup(srv.close)
	// Before the events are read, as they list the projects.
	ws, err := work.Open(paths.ProjectsFile())
	must(t, err)
	srv.work = ws
	go srv.readEvents()
	srv.loadPlugins()
	waitPlugin(t, srv, decisionsPlugin, plugin.StateRunning)
	p, err := srv.work.Create("Recipe app", "", time.Now())
	must(t, err)
	one, _ = sessionTab(t, ts, dir, "1B1", claude.Working)
	inThe(ts, one, p.ID)
	saySteps(t, srv, map[string]any{"projects": map[string]int{p.ID: 2}, "tabs": map[string]int{}, "default": 1, "kept": map[string]string{}})
	return srv, ts, p.ID, one, msgs
}

func saySteps(t *testing.T, srv *Server, steps map[string]any) {
	t.Helper()
	if _, err := callAs(t, srv, decisionsPlugin, "decides/steps", steps); err != nil {
		t.Fatal(err)
	}
}

func isDecides(want func(*protocol.Decides) bool) func(protocol.Message) bool {
	return func(m protocol.Message) bool { return m.Type == protocol.TypeDecides && want(m.Decides) }
}

// Windows have the steps the plugin last said, one that opens later too, and
// none once the plugin has gone.
func TestWindowsAreToldTheSteps(t *testing.T) {
	srv, _, project, one, _ := decidesServer(t)
	w := windowOn(t, srv, one)
	w.next("the steps", isDecides(func(d *protocol.Decides) bool { return d != nil && d.Projects[project] == 2 && d.Default == 1 }))
	saySteps(t, srv, map[string]any{"projects": map[string]int{project: 9}, "tabs": map[string]int{one: 4}, "default": 1, "kept": map[string]string{one: "moved"}})
	w.next("the new steps, without the one that isn't a step", isDecides(func(d *protocol.Decides) bool {
		_, bad := d.Projects[project]
		return !bad && d.Tabs[one] == 4 && d.Kept[one] == "moved"
	}))
	srv.pluginGone(decisionsPlugin)
	w.next("no steps", isDecides(func(d *protocol.Decides) bool { return d == nil }))
}

// Only the Decisions plugin says them, and only whole.
func TestWhoSaysTheSteps(t *testing.T) {
	srv, _, _, _, _ := decidesServer(t)
	_, err := callAs(t, srv, "fake", "decides/steps", map[string]any{"default": 4})
	wantCode(t, err, plugin.CodeRefused, "")
	_, err = callAs(t, srv, decisionsPlugin, "decides/steps", map[string]any{"default": 5})
	wantCode(t, err, plugin.CodeBadParams, "")
	if srv.decides.Default != 1 {
		t.Errorf("the default is %d", srv.decides.Default)
	}
}

// The user's slider asks the plugin, which alone changes anything.
func TestTheUsersSliderAsksThePlugin(t *testing.T) {
	srv, _, project, one, msgs := decidesServer(t)
	w := windowOn(t, srv, one)
	w.send(protocol.Message{Type: protocol.TypeDecides, Tab: one, Index: 4})
	w.send(protocol.Message{Type: protocol.TypeDecides, Project: project, Index: 0})
	w.send(protocol.Message{Type: protocol.TypeDecides, Project: project, Index: 7})
	w.send(protocol.Message{Type: protocol.TypeDecides, Tab: "nope", Index: 2})
	w.send(protocol.Message{Type: protocol.TypeDecides, Project: project, Index: 3})
	eventually(t, 5*time.Second, "decides/set", func() bool { return len(heard(msgs, "decides/set")) >= 3 })
	got, _ := json.Marshal(heard(msgs, "decides/set"))
	want := `[{"step":4,"tab":"` + one + `"},{"project":"` + project + `","step":0},{"project":"` + project + `","step":3}]`
	if string(got) != want {
		t.Errorf("the plugin heard %s, want %s", got, want)
	}
	if srv.decides.Projects[project] != 2 {
		t.Error("InOut changed the step itself")
	}
	srv.pluginGone(decisionsPlugin)
	if err := srv.askSteps(one, "", 2); err != errNoSteps {
		t.Errorf("with no plugin it said %v", err)
	}
}

// An agent is asked about every change to what sessions decide, up or down, and
// a no leaves it.
func TestAnAgentChangingWhatSessionsDecide(t *testing.T) {
	srv, _, project, one, msgs := decidesServer(t)
	call := func(args, answer string) (out any, asked []questionArgs, err error) {
		out, err = srv.settingsCall(one, json.RawMessage(args), func(q questionArgs) (string, error) {
			asked = append(asked, q)
			return answer, nil
		})
		return out, asked, err
	}
	out, asked, err := call(`{"project":"this","name":"decides"}`, askNo)
	if a, _ := out.(decidesAnswer); err != nil || len(asked) != 0 || a.Decides != 2 || !a.Own {
		t.Errorf("reading gave %+v, asked %+v, %v", out, asked, err)
	}
	for _, args := range []string{`"value":"4"`, `"value":"1"`, `"clear":true`} {
		if _, asked, err := call(`{"project":"this","name":"decides",`+args+`}`, askNo); err == nil || len(asked) != 1 {
			t.Errorf("%s asked %+v, %v", args, asked, err)
		}
	}
	for _, args := range []string{`{"project":"this","name":"decides","value":"5"}`, `{"name":"decides","value":"4"}`} {
		if _, asked, err := call(args, askYes); err == nil || len(asked) != 0 {
			t.Errorf("%s asked %+v, %v", args, asked, err)
		}
	}
	if n := len(heard(msgs, "decides/set")); n != 0 {
		t.Fatalf("after only nos the plugin heard %d changes", n)
	}
	_, asked, err = call(`{"project":"this","name":"decides","value":"4"}`, askYes)
	if err != nil || len(asked) != 1 || !strings.Contains(asked[0].Body, "still asks before a push") {
		t.Fatalf("asked %+v, %v", asked, err)
	}
	eventually(t, 5*time.Second, "decides/set", func() bool { return len(heard(msgs, "decides/set")) == 1 })
	if got := heard(msgs, "decides/set")[0]; got["project"] != project || got["step"] != 4.0 {
		t.Errorf("the plugin heard %v", got)
	}
}

// How a project's sessions say they're stuck is the user's too.
func TestAnAgentChangingHowAProjectSaysItsStuck(t *testing.T) {
	srv, _, project, one, _ := decidesServer(t)
	for _, c := range []struct {
		answer, want string
	}{{askNo, ""}, {askYes, "notification"}} {
		asked := 0
		_, err := srv.settingsCall(one, json.RawMessage(`{"project":"this","name":"whenStuck","value":"notification"}`), func(questionArgs) (string, error) {
			asked++
			return c.answer, nil
		})
		got, _ := srv.projectSettings(project).OwnText(whenStuckName)
		if asked != 1 || got != c.want || (err == nil) != (c.answer == askYes) {
			t.Errorf("%s: asked %d, it's %q, %v", c.answer, asked, got, err)
		}
	}
}

// A session can have its own way of saying it's stuck, and lose it again.
func TestASessionsOwnWayOfSayingItsStuck(t *testing.T) {
	srv, ts, _, one, _ := decidesServer(t)
	w := windowOn(t, srv, one)
	own := func(how string) func(protocol.Message) bool {
		return func(m protocol.Message) bool {
			return slices.ContainsFunc(m.Tabs, func(tab protocol.TabInfo) bool { return tab.ID == one && tab.WhenStuck == how })
		}
	}
	w.send(protocol.Message{Type: protocol.TypeWhenStuck, Tab: one, Text: "box"})
	w.next("its own", own("box"))
	if err := srv.setWhenStuck(one, "shout"); err == nil || ts.Get(one).Record.WhenStuck != "box" {
		t.Errorf("a made-up one gave %v, it's %q", err, ts.Get(one).Record.WhenStuck)
	}
	w.send(protocol.Message{Type: protocol.TypeWhenStuck, Tab: one})
	w.next("none of its own", own(""))
}

// The plugin can tell a session an agent moved from one the user did, in the
// same change as its new project.
func TestThePluginHearsWhoMovedASession(t *testing.T) {
	srv, ts, project, one, msgs := decidesServer(t)
	other, err := srv.work.Create("Till", "", time.Now())
	must(t, err)
	latest := func(in string) map[string]any {
		var got map[string]any
		eventually(t, 5*time.Second, "tab/changed", func() bool {
			for _, p := range heard(msgs, "tab/changed") {
				if r, _ := p["tab"].(map[string]any); tabOf(p) == one && r["projectId"] == in {
					got = r
				}
			}
			return got != nil && ts.Get(one).Record.ProjectID == in
		})
		return got
	}
	ts.MoveToProject(one, other.ID, "main-agent")
	placed, _ := latest(other.ID)["placed"].(map[string]any)
	if placed["how"] != store.PlacedMoved || placed["by"] != "main-agent" || placed["was"] != project {
		t.Errorf("placed is %v", placed)
	}
	first := ts.Get(one).Record.Placed.At
	ts.MoveToProject(one, project, "main-agent")
	if at := ts.Get(one).Record.Placed.At; at <= first {
		t.Errorf("moved at %d, then at %d", first, at)
	}
	ts.MoveToProject(one, other.ID, "")
	if p := ts.Get(one).Record.Placed; !p.ByUser() || p.At <= first {
		t.Errorf("the user moved it, and placed is %+v", p)
	}
}

// One brought back says which tab it was.
func TestABroughtBackTabSaysWhichItWas(t *testing.T) {
	for _, by := range []string{"", "main-agent"} {
		_, ts, dir := forumServer(t)
		ts.closedTabs.push(closedTab{Record: store.TabRecord{ID: "was", Name: "zsh", Kind: "shell", Cwd: dir, WhenStuck: "box"}, At: time.Now().Unix()})
		got, err := ts.reopen("was", 0, "", false, whereItWas, by)
		if err != nil {
			t.Fatal(err)
		}
		r := got.Tab.Record
		if r.Reopened != "was" || r.WhenStuck != "box" || r.Placed.ByUser() != (by == "") || r.Placed.By != by {
			t.Errorf("by %q it's %+v, placed %+v", by, r, r.Placed)
		}
	}
}

// The Decisions plugin asks tab/get before it takes a step for a tab, so panels
// and spaces have to stay refused there (TestPluginTabMethods has panels).
func TestThePluginIsRefusedSpaceTabs(t *testing.T) {
	srv, ts, _, one, _ := decidesServer(t)
	space, err := ts.add(store.TabRecord{ID: newID(), Kind: "shell", Cwd: ts.Get(one).Record.Cwd, Argv: ts.shellArgv(), FloatOf: one, Space: "fake.here"}, "", false)
	must(t, err)
	_, err = callAs(t, srv, decisionsPlugin, "tab/get", map[string]any{"tab": space.Record.ID})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
}

// A session can't start another as the user by doing it from a shell: one it
// opened, or one somebody other than the user typed in.
func TestWhoseANewSessionIs(t *testing.T) {
	srv, ts, _, one, _ := decidesServer(t)
	users, err := ts.New("command", ts.Get(one).Record.Cwd, "", []string{"sleep", "60"})
	must(t, err)
	its, err := ts.Open(one, Opening{Kind: "command", Argv: []string{"sleep", "60"}})
	must(t, err)
	typedIn, err := ts.New("command", ts.Get(one).Record.Cwd, "", []string{"sleep", "60"})
	must(t, err)
	ts.update(typedIn.Record.ID, func(r *store.TabRecord) bool { r.Sent = true; return true })
	usersNext, err := ts.Open(users.Record.ID, Opening{Kind: "command", Argv: []string{"sleep", "60"}})
	must(t, err)
	itsNext, err := ts.Open(its.Record.ID, Opening{Kind: "command", Argv: []string{"sleep", "60"}})
	must(t, err)
	for _, c := range []struct{ what, from, by string }{
		{"the user's shell", users.Record.ID, ""},
		{"a shell the user opened from that one", usersNext.Record.ID, ""},
		{"a shell opened from the session's shell", itsNext.Record.ID, one},
		{"the session", one, one},
		{"a shell the session opened", its.Record.ID, one},
		{"a shell somebody else typed in", typedIn.Record.ID, typedIn.Record.ID},
	} {
		id, fail := opCall(t, srv, "new-tab", c.from, map[string]any{"kind": "command", "argv": []string{"sleep", "60"}})
		tab := ts.Get(id)
		if tab == nil {
			t.Fatalf("from %s: %q, %q", c.what, id, fail)
		}
		by := ""
		if p := tab.Record.Placed; p != nil {
			by = p.By
		}
		if told := placedAs(t, srv, id); (told == nil) != (c.from == typedIn.Record.ID) {
			t.Errorf("of one opened from %s a plugin is told %+v", c.what, told)
		}
		if by != c.by {
			t.Errorf("one opened from %s is by %q, want %q", c.what, by, c.by)
		}
	}
}

// One it brings back is its doing as well.
func TestWhoseABroughtBackSessionIs(t *testing.T) {
	srv, ts, _, one, _ := decidesServer(t)
	its, err := ts.Open(one, Opening{Kind: "command", Argv: []string{"sleep", "60"}})
	must(t, err)
	if by := srv.agentTab(its.Record, 0); by != one {
		t.Errorf("a call from the shell it opened is by %q", by)
	}
	ts.closedTabs.push(closedTab{Record: store.TabRecord{ID: "was", Name: "zsh", Kind: "shell", Cwd: its.Record.Cwd, OpenedBy: its.Record.OpenedBy}, At: time.Now().Unix()})
	got, err := srv.reopenFor(ts.Get(one).Record, 0, reopenArgs{ID: "was"})
	must(t, err)
	r := ts.Get(got["id"].(string)).Record
	if r.Placed == nil || r.Placed.By != one || r.Reopened != "was" {
		t.Errorf("it was %q, placed %+v", r.Reopened, r.Placed)
	}
}

// A move through the call says who made it.
func TestWhoseAMoveIs(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	other, err := srv.work.Create("Till", "", time.Now())
	must(t, err)
	main, err := ts.New("command", ts.Get(one).Record.Cwd, "", []string{"sleep", "60"})
	must(t, err)
	id := main.Record.ID
	ts.update(id, func(r *store.TabRecord) bool { r.Kind, r.Role = "claude", roles.Harness; return true })
	if _, fail := opCall(t, srv, "move-tab", id, map[string]any{"id": one, "project": other.ID}); fail != "" {
		t.Fatal(fail)
	}
	if p := ts.Get(one).Record.Placed; p == nil || p.By != id || p.Was != project {
		t.Errorf("placed is %+v", p)
	}
}

// One question for one change, from a session outside the project too, and to put
// it back.
func TestAnotherProjectsWayIsAskedAboutOnce(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	other, err := srv.work.Create("Till", "", time.Now())
	must(t, err)
	inThe(ts, one, other.ID)
	call := func(args map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(args)
		asked := 0
		if _, err := srv.settingsCall(one, raw, func(questionArgs) (string, error) { asked++; return askYes, nil }); err != nil || asked != 1 {
			t.Errorf("%s asked %d times, %v", raw, asked, err)
		}
	}
	call(map[string]any{"project": project, "name": "whenStuck", "value": "notification"})
	all, err := settingslog.Changes(paths.SettingChanges(), 0)
	must(t, err)
	call(map[string]any{"undo": all[0].ID})
	inThe(ts, one, project)
	call(map[string]any{"project": "this", "name": "whenStuck", "value": "box"})
}

// A yes is to what the question said, so one that has changed since does nothing.
func TestAYesToAStepThatHasChanged(t *testing.T) {
	srv, _, project, one, msgs := decidesServer(t)
	_, err := srv.settingsCall(one, json.RawMessage(`{"project":"this","name":"decides","value":"3"}`), func(questionArgs) (string, error) {
		saySteps(t, srv, map[string]any{"projects": map[string]int{project: 1}, "default": 1})
		return askYes, nil
	})
	if err != errChangedMeanwhile || len(heard(msgs, "decides/set")) != 0 {
		t.Errorf("it gave %v, and the plugin heard %v", err, heard(msgs, "decides/set"))
	}
}

// An agent in the user's own shell that InOut has had no word from is known by
// its process, whichever way it starts one.
func TestASessionStartedByAnAgentThatHasSaidNothing(t *testing.T) {
	srv, ts, _, one, _ := decidesServer(t)
	tab, err := ts.Open("", Opening{Kind: "shell", Cwd: ts.Get(one).Record.Cwd})
	must(t, err)
	dir := t.TempDir()
	codex, at := filepath.Join(dir, "codex"), filepath.Join(dir, "pid")
	must(t, os.WriteFile(codex, []byte("#!/bin/sh\nsleep 60 &\necho $! > "+at+"\nwait\n"), 0o700))
	id := tab.Record.ID
	srv.typeInto(id, codex, true)
	ts.sent(id, false) // as if the user had typed it
	pid := 0
	eventually(t, busy, "it's running", func() bool {
		data, _ := os.ReadFile(at)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		return pid > 0
	})
	writeRole(t, "digger", "", "Dig.")
	before := map[string]bool{}
	for _, r := range ts.allRecords() {
		before[r.ID] = true
	}
	for op, args := range map[string]string{
		"new-tab":       `{"kind":"command","argv":["sleep","60"]}`,
		"start-session": `{"role":"digger","prompt":"Dig"}`,
	} {
		if m := srv.call(protocol.Message{Type: protocol.TypeCall, Op: op, Caller: id, PID: pid, Args: json.RawMessage(args)}); m.Error != "" {
			t.Fatalf("%s: %s", op, m.Error)
		}
		for _, r := range ts.allRecords() {
			if before[r.ID] {
				continue
			}
			before[r.ID] = true
			if r.Placed == nil || r.Placed.By != id {
				t.Errorf("%s: placed is %+v", op, r.Placed)
			}
		}
	}
}

// Undoing a change that has been overtaken is refused before the user is asked.
func TestAnOvertakenWayIsntAskedAbout(t *testing.T) {
	srv, _, project, one, _ := decidesServer(t)
	c, err := srv.setForProjectAs(project, whenStuckName, "box", false, by{"Sam", ""})
	must(t, err)
	_, err = srv.setForProjectAs(project, whenStuckName, "notification", false, by{"Sam", ""})
	must(t, err)
	asked := 0
	_, err = srv.settingsCall(one, json.RawMessage(`{"undo":"`+c.ID+`"}`), func(questionArgs) (string, error) { asked++; return askYes, nil })
	if err == nil || asked != 0 {
		t.Errorf("it asked %d times, %v", asked, err)
	}
}

// A session can still work in the tabs it opened: whose doing that was is kept
// beside who opened them.
func TestASessionStillHasTheTabsItOpened(t *testing.T) {
	srv, ts, _, one, _ := decidesServer(t)
	id, fail := opCall(t, srv, "new-tab", one, map[string]any{"kind": "command", "argv": []string{"sleep", "60"}})
	if r := ts.Get(id); fail != "" || r == nil || r.Record.OpenedFor != one || !openedBy(ts.Get(one).Record, r.Record) {
		t.Fatalf("%q, %q", id, fail)
	}
	if _, fail := opCall(t, srv, "send-tab", one, map[string]any{"id": id, "text": "x"}); fail != "" {
		t.Error(fail)
	}
}
