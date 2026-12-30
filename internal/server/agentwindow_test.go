package server

// These tests are a window asking which agents there are, and for a new
// session on one.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// onlyPath has nothing on PATH but what a shell and a stand-in need, so no
// agent on this computer counts as installed.
func onlyPath(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	old := claudewire.DefaultSystemDirs
	claudewire.DefaultSystemDirs = nil
	t.Cleanup(func() { claudewire.DefaultSystemDirs = old })
}

func agentsFor(c *testClient, project string) []protocol.AgentChoice {
	c.t.Helper()
	c.send(protocol.Message{Type: protocol.TypeAgents, ID: "agents-1", Project: project})
	return c.next("the agents", func(m protocol.Message) bool { return m.Type == protocol.TypeAgents && m.ID == "agents-1" }).Agents
}

func idsOf(list []protocol.AgentChoice) []string {
	var out []string
	for _, a := range list {
		id := a.ID
		if a.Default {
			id += "*"
		}
		if a.Why != "" {
			id += "!"
		}
		out = append(out, id)
	}
	return out
}

func TestWindowAsksForTheAgents(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	onlyPath(t) // after it, as that puts a claude there
	c.show(ids["b1"], 80, 24, ids["b1"])

	got := agentsFor(c, "")
	if want := []string{"claude*!", "codex!"}; !slices.Equal(idsOf(got), want) {
		t.Fatalf("with nothing installed: %q, want %q", idsOf(got), want)
	}
	if len(got[0].Models) == 0 || got[0].Models[0].ID == "" || got[0].Models[0].Name == "" {
		t.Errorf("Claude's models: %+v", got[0].Models)
	}
	if got[0].Why != "not installed" {
		t.Errorf("Claude: %q", got[0].Why)
	}
	if got[1].Name != "Codex" || got[1].Why != "not installed" {
		t.Errorf("Codex: %+v", got[1])
	}

	// A file just added, a program just installed and a mistake all show at once.
	dir := t.TempDir()
	standIn(t, dir, "codex", false)
	standIn(t, dir, "goose", false)
	writeAgent(t, "goose", `{"name": "Goose", "command": ["goose"]}`)
	writeAgent(t, "broken", "{\n  \"name\": \"Broken\",\n  \"command\": 3\n}")
	if got := idsOf(agentsFor(c, "")); !slices.Equal(got, []string{"codex", "goose", "claude*!", "broken!"}) {
		t.Errorf("Claude the default and not there: %q", got)
	}
	standIn(t, dir, "claude", false)
	if got := idsOf(agentsFor(c, "")); !slices.Equal(got, []string{"claude*", "codex", "goose", "broken!"}) {
		t.Errorf("with Claude: %q", got)
	}
	useDefaults(ts, "goose", "")
	got = agentsFor(c, "")
	if want := []string{"goose*", "claude", "codex", "broken!"}; !slices.Equal(idsOf(got), want) {
		t.Fatalf("with some installed: %q, want %q", idsOf(got), want)
	}
	if why := got[3].Why; !strings.Contains(why, "broken.json line 3") {
		t.Errorf("a file with a mistake says %q", why)
	}

	// A default that can't be used marks none, and Claude isn't said to be it.
	useDefaults(ts, "nosuch", "")
	if got := idsOf(agentsFor(c, "")); slices.ContainsFunc(got, func(id string) bool { return strings.Contains(id, "*") }) {
		t.Errorf("with a wrong default: %q", got)
	}
}

// The prefix then c. A tab finds claude on PATH and nowhere else, so one
// that inout setup knows of in another folder can't start either.
func TestWindowAsksForAClaudeThatIsntThere(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	onlyPath(t) // after it, as that puts a claude there
	c.show(ids["b1"], 80, 24, ids["b1"])
	tabs := len(ts.List())
	refused := func(want string) {
		t.Helper()
		c.took()
		c.send(protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "claude"})
		m := c.next("why not", func(m protocol.Message) bool { return m.Type == protocol.TypeError && m.ID == "new-1" })
		if m.Text != want {
			t.Errorf("it says %q, want %q", m.Text, want)
		}
		if got := len(ts.List()); got != tabs {
			t.Errorf("%d tabs, want %d", got, tabs)
		}
	}
	const another = `. "New session, pick the agent" in the palette starts another.`
	refused("Claude isn't installed" + another)

	// The same for one a session or inout tab new asks for, without the key.
	if id, fail := opCall(t, srv, "new-tab", ids["b1"], map[string]any{"kind": "claude", "prompt": "Go"}); fail != "Claude isn't installed" || len(ts.List()) != tabs {
		t.Errorf("new-tab gave %q and said %q, with %d tabs", id, fail, len(ts.List()))
	}
	if _, fail := opCall(t, srv, "new-tab", ids["b1"], map[string]any{"kind": "shell"}); fail != "" {
		t.Errorf("a shell: %q", fail)
	}
	tabs++

	writeAgent(t, "claude", `{"extends": "claude", "command": ["my-wrap"]}`)
	refused("Claude runs my-wrap, which isn't installed" + another)
	writeAgent(t, "claude", `{"extends": "claude", "command": 3}`)
	c.send(protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "claude"})
	if m := c.next("why not", func(m protocol.Message) bool { return m.Type == protocol.TypeError }); !strings.Contains(m.Text, "claude.json line 1") {
		t.Errorf("with a mistake in claude.json it says %q", m.Text)
	}
	must(t, os.Remove(filepath.Join(paths.Agents(), "claude.json")))

	bin := filepath.Join(os.Getenv("HOME"), ".local", "bin")
	must(t, os.MkdirAll(bin, 0o700))
	must(t, os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nsleep 60\n"), 0o700))
	off := "Claude is in ~/.local/bin, not on InOut's PATH"
	refused(off + another)
	if got := agentsFor(c, ""); !slices.ContainsFunc(got, func(a protocol.AgentChoice) bool { return a.ID == "claude" && a.Why == off }) {
		t.Errorf("the list has %+v", got)
	}

	t.Setenv("PATH", bin+":/usr/bin:/bin")
	windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "claude"})

	// A path from the tab's folder is only known there.
	t.Setenv("PATH", "/usr/bin:/bin")
	must(t, os.Rename(filepath.Join(bin, "claude"), filepath.Join(bin, "wrap")))
	writeAgent(t, "claude", `{"extends": "claude", "command": ["./wrap"]}`)
	windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "claude", Cwd: bin})
}

func TestWindowStartsAnAgent(t *testing.T) {
	onlyPath(t)
	_, ts, ids, c := projectWindow(t)
	dir := t.TempDir()
	standIn(t, dir, "codex", false)
	standIn(t, dir, "goose", false)
	writeAgent(t, "goose", `{"name": "Goose", "command": ["goose"]}`)
	where := filepath.Join(dir, "work")
	must(t, os.MkdirAll(where, 0o700))

	for on, want := range map[string][2]string{"b1": {"ab-700", ids["b1"]}, "top": {"", ""}} {
		for id, name := range map[string]string{"codex": "Codex", "goose": "Goose"} {
			c.show(ids[on], 80, 24, ids[on])
			c.took()
			added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: agentKind, Agent: id, Cwd: where})
			c.next("which tab it is", func(m protocol.Message) bool { return m.Type == protocol.TypeNew && m.Tab == added })
			r := ts.Get(added).Record
			if r.Kind != agentKind || r.Name != name || agentIn(r).ID() != id {
				t.Errorf("%s from %s: a %q tab called %q", id, on, r.Kind, r.Name)
			}
			if r.ProjectID != want[0] || r.Parent != want[1] || r.OpenedBy != nil {
				t.Errorf("%s from %s is in %q under %q opened by %v, want %q", id, on, r.ProjectID, r.Parent, r.OpenedBy, want)
			}
			if got := startsOf(t, dir, added, 1)[0][0]; got != realPath(t, where) {
				t.Errorf("%s started in %s, want %s", id, got, where)
			}
		}
	}
}

// Claude can be picked when another agent is the default.
func TestWindowStartsClaudeByName(t *testing.T) {
	onlyPath(t)
	_, ts, ids, c := projectWindow(t)
	standIn(t, t.TempDir(), "claude", false)
	useDefaults(ts, "codex", "")
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.took()
	added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: agentKind, Agent: "claude"})
	if r := ts.Get(added).Record; r.Kind != "claude" || r.ClaudeSession == "" || r.ProjectID != "ab-700" {
		t.Errorf("it made %+v", r)
	}
}

// In a project with nothing open, it goes at that project's top, in its folder.
func TestWindowStartsAnAgentInAnEmptyProject(t *testing.T) {
	onlyPath(t)
	_, ts, _, c, folder := emptyProject(t, true)
	dir := t.TempDir()
	standIn(t, dir, "codex", false)
	added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: agentKind, Agent: "codex"})
	if r := ts.Get(added).Record; r.Kind != agentKind || r.ProjectID != "ab-800" || r.Parent != "" || realDir(r.Cwd) != realDir(folder) {
		t.Errorf("it made a %q tab in %q under %q, in folder %s", r.Kind, r.ProjectID, r.Parent, r.Cwd)
	}
}

// One that can't start makes no tab, and says why.
func TestWindowsAgentThatCantStart(t *testing.T) {
	onlyPath(t)
	_, ts, ids, c := projectWindow(t)
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.took()
	before := len(ts.List())
	for id, want := range map[string]string{"codex": "Codex can't be started", "nosuch": "there are claude, codex"} {
		c.send(protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: agentKind, Agent: id})
		if m := c.next("why not", isType(protocol.TypeError)); m.ID != "new-1" || !strings.Contains(m.Text, want) {
			t.Errorf("%s: %q for %q", id, m.Text, m.ID)
		}
	}
	if n := len(ts.List()); n != before {
		t.Errorf("there are %d tabs, want %d", n, before)
	}
	if _, err := os.Stat(paths.Agents()); err == nil {
		t.Error("asking made the agents' folder")
	}
}

// The default agent, picked from the list, starts on the default model, as it
// does when nothing is picked. Another one doesn't get that agent's model.
func TestPickingTheDefaultAgentKeepsItsModel(t *testing.T) {
	onlyPath(t)
	_, ts, ids, c := projectWindow(t)
	dir := t.TempDir()
	standIn(t, dir, "codex", false)
	standIn(t, dir, "claude", false)
	for _, x := range []struct{ def, pick, model string }{
		{"codex", "codex", "some-model"}, {"", "claude", "some-model"}, {"claude", "claude", "some-model"}, {"codex", "claude", ""}, {"", "codex", ""},
	} {
		useDefaults(ts, x.def, "some-model")
		c.show(ids["b1"], 80, 24, ids["b1"])
		c.took()
		added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: agentKind, Agent: x.pick})
		r := ts.Get(added).Record
		if r.Agent == nil || r.Agent.Model != x.model || (x.model != "") != slices.Contains(r.Argv, "some-model") {
			t.Errorf("default %q, picked %q: %+v with %q", x.def, x.pick, r.Agent, r.Argv)
		}
	}
}

// A project's own agent and model are what the list marks as the default, and
// what picking it there starts.
func TestAProjectsAgentIsTheListsDefault(t *testing.T) {
	onlyPath(t)
	srv, ts, ids, c := projectWindow(t)
	dir := t.TempDir()
	standIn(t, dir, "codex", false)
	must(t, srv.setProjectAgent("ab-700", "codex", "some-model"))
	c.show(ids["b1"], 80, 24, ids["b1"])
	c.took()
	if got, want := idsOf(agentsFor(c, "ab-700")), []string{"codex*", "claude"}; !slices.Equal(got, want) {
		t.Errorf("in the project: %q, want %q", got, want)
	}
	if got, want := idsOf(agentsFor(c, "ab-800")), []string{"claude*", "codex"}; !slices.Equal(got, want) {
		t.Errorf("in another: %q, want %q", got, want)
	}
	// The settings page asks from inside a project, for what they all share.
	eventually(t, 5*time.Second, "the window's project", func() bool { return window(srv).projectNow() == "ab-700" })
	c.send(protocol.Message{Type: protocol.TypeAgents, ID: "agents-2", Global: true})
	all := c.next("the agents", func(m protocol.Message) bool { return m.Type == protocol.TypeAgents && m.ID == "agents-2" }).Agents
	if want := []string{"claude*", "codex"}; !slices.Equal(idsOf(all), want) {
		t.Errorf("for every project: %q, want %q", idsOf(all), want)
	}
	added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: agentKind, Agent: "codex"})
	if r := ts.Get(added).Record; r.Agent == nil || r.Agent.Model != "some-model" {
		t.Errorf("it started on %+v", r.Agent)
	}
}

// A model cleared on a project's page is its agent's own choice there, not the
// main settings' model. One the project says nothing of is still the main's.
func TestAProjectsClearedModelIsTheAgentsOwn(t *testing.T) {
	onlyPath(t)
	srv, ts, ids, c := projectWindow(t)
	dir := t.TempDir()
	standIn(t, dir, "codex", false)
	srv.settingsFile = filepath.Join(dir, "settings.json")
	must(t, os.WriteFile(srv.settingsFile, []byte(`{"agent": "codex", "model": "fast"}`), 0o600))
	srv.checkSettings()
	c.show(ids["b1"], 80, 24, ids["b1"])
	eventually(t, 5*time.Second, "the window's project", func() bool { return window(srv).projectNow() == "ab-700" })
	model := func(id string) string {
		t.Helper()
		added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: id, Kind: agentKind, Agent: "codex"})
		r := ts.Get(added).Record
		if r.Agent == nil {
			t.Fatalf("%s started on no agent", id)
		}
		return r.Agent.Model
	}
	if got := model("new-1"); got != "fast" {
		t.Errorf("with no model of its own it started on %q, want the main settings' fast", got)
	}
	c.send(protocol.Message{Type: protocol.TypeProjectSet, ID: "set-1", Project: "ab-700", Name: "model", Text: ""})
	eventually(t, 5*time.Second, "the project's file has an empty model", func() bool {
		data, _ := os.ReadFile(paths.ProjectSettings("ab-700"))
		return strings.Contains(string(data), `"model": ""`)
	})
	if got := model("new-2"); got != "" {
		t.Errorf("with its model cleared it started on %q, want the agent's own", got)
	}
}

// "New Claude" in a project starts on the model the project's sessions get,
// when they run Claude. A model chosen for another agent isn't given to it.
func TestNewClaudeUsesTheProjectsModel(t *testing.T) {
	onlyPath(t)
	srv, ts, ids, c := projectWindow(t)
	dir := t.TempDir()
	standIn(t, dir, "codex", false)
	standIn(t, dir, "claude", false)
	for i, x := range []struct{ mainAgent, agent, model, want string }{
		{"", "", "", "main-model"},
		{"", "claude", "own-model", "own-model"},
		{"codex", "claude", "own-model", "own-model"},
		{"", "codex", "own-model", "main-model"},
		{"codex", "codex", "own-model", ""},
	} {
		useDefaults(ts, x.mainAgent, "main-model")
		must(t, srv.setProjectAgent("ab-700", x.agent, x.model))
		c.show(ids["b1"], 80, 24, ids["b1"])
		c.took()
		added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: fmt.Sprintf("new-%d", i), Kind: "claude"})
		r := ts.Get(added).Record
		if r.Kind != "claude" || r.ProjectID != "ab-700" || slices.Contains(r.Argv, "own-model") != (x.want == "own-model") || slices.Contains(r.Argv, "main-model") != (x.want == "main-model") {
			t.Errorf("%+v: a %q tab in %q ran %q", x, r.Kind, r.ProjectID, r.Argv)
		}
	}
}

// So does one opened in a project with nothing open.
func TestNewClaudeInAnEmptyProjectUsesItsModel(t *testing.T) {
	onlyPath(t)
	srv, ts, _, c, _ := emptyProject(t, true)
	standIn(t, t.TempDir(), "claude", false)
	must(t, srv.setProjectAgent("ab-800", "claude", "own-model"))
	added := windowNewTab(t, c, ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: "claude"})
	if r := ts.Get(added).Record; r.ProjectID != "ab-800" || !slices.Contains(r.Argv, "own-model") {
		t.Errorf("a tab in %q ran %q", r.ProjectID, r.Argv)
	}
}
