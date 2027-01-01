package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// fakePluginBin is the fake plugin, built by TestMain.
var fakePluginBin string

// installFake puts a fake plugin with this manifest in its folder and
// records it in plugins.json, granted what it declares. It returns the file
// the fake writes every message it receives to.
func installFake(t *testing.T, id string, perms, activation []string, script map[string]any) string {
	t.Helper()
	return installFakeWith(t, id, perms, activation, script, "")
}

// installFakeWith is installFake with extra TOML at the end of the manifest.
func installFakeWith(t *testing.T, id string, perms, activation []string, script map[string]any, extra string) string {
	t.Helper()
	dir := paths.PluginDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(script)
	if err != nil {
		t.Fatal(err)
	}
	msgs := filepath.Join(paths.StateDir(), id+"-messages.log")
	quote := func(list []string) string {
		var q []string
		for _, s := range list {
			q = append(q, fmt.Sprintf("%q", s))
		}
		return "[" + strings.Join(q, ", ") + "]"
	}
	manifest := fmt.Sprintf(`schema = 1
id = %q
name = %q
version = "0.1.0"
api = 1
activation = %s
permissions = %s

[run]
command = [%q]

[run.env]
FAKEPLUGIN = '%s'
FAKEPLUGIN_LOG = %q
%s`, id, strings.ToUpper(id[:1])+id[1:], quote(activation), quote(perms), fakePluginBin, body, msgs, extra)
	if err := os.WriteFile(filepath.Join(dir, plugin.ManifestFile), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		t.Fatal(err)
	}
	reg.Put(id, plugin.Installed{Source: dir, Granted: slices.Clone(perms), Enabled: true})
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		t.Fatal(err)
	}
	return msgs
}

// sidePanel is manifest text declaring the panel fake.side.
const sidePanel = `
[[panels]]
id = "fake.side"
title = "Side"
command = ["sleep", "60"]
`

// fakeMessages is every message the fake has received so far.
func fakeMessages(path string) []map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

// heard is the params of each message called method the fake received.
func heard(path, method string) []map[string]any {
	var out []map[string]any
	for _, m := range fakeMessages(path) {
		if m["method"] == method {
			p, _ := m["params"].(map[string]any)
			out = append(out, p)
		}
	}
	return out
}

// tabOf is the id in an event's tab record.
func tabOf(p map[string]any) string {
	if r, ok := p["tab"].(map[string]any); ok {
		id, _ := r["id"].(string)
		return id
	}
	return ""
}

// pluginServer is a server, not listening, over its own tabs, with the
// plugins in plugins.json loaded.
func pluginServer(t *testing.T) (*Server, *Tabs) {
	t.Helper()
	ts := newTabs(t)
	srv := newServer(ts, "test")
	t.Cleanup(srv.close)
	go srv.readEvents()
	srv.loadPlugins()
	return srv, ts
}

func waitPlugin(t *testing.T, srv *Server, id, want string) {
	t.Helper()
	eventually(t, 10*time.Second, id+" "+want, func() bool {
		st, _ := srv.host.State(id)
		return st == want
	})
}

func TestPluginHearsTabEvents(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"tabs.read"}, []string{"startup"},
		map[string]any{"subscribe": []string{"tab/opened", "tab/closed", "window/focus"}})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)

	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	float, err := ownedShell(ts, id, dir)
	if err != nil {
		t.Fatal(err)
	}
	other, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "tab/opened for both tabs", func() bool { return len(heard(msgs, "tab/opened")) == 2 })

	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	eventually(t, 5*time.Second, "window/focus", func() bool { return len(heard(msgs, "window/focus")) == 1 })
	// The float counts as its tab, so going to it is no move.
	c.show(float.Record.ID, 80, 24, float.Record.ID)
	c.show(other.Record.ID, 80, 24, other.Record.ID)
	eventually(t, 5*time.Second, "window/focus to the other tab", func() bool { return len(heard(msgs, "window/focus")) == 2 })
	focus := heard(msgs, "window/focus")
	if focus[0]["window"] != "client-1" || focus[0]["tab"] != id || focus[1]["tab"] != other.Record.ID {
		t.Fatalf("window/focus %v", focus)
	}

	ts.Close(id)
	eventually(t, 5*time.Second, "the tab and its float to go", func() bool {
		return ts.Get(id) == nil && ts.Get(float.Record.ID) == nil
	})
	eventually(t, 5*time.Second, "tab/closed", func() bool { return len(heard(msgs, "tab/closed")) == 1 })
	// One more tab, so everything before it has reached the plugin.
	last, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "tab/opened for the last tab", func() bool { return len(heard(msgs, "tab/opened")) == 3 })

	var opened []string
	for _, p := range heard(msgs, "tab/opened") {
		opened = append(opened, tabOf(p))
	}
	if want := []string{id, other.Record.ID, last.Record.ID}; !slices.Equal(opened, want) {
		t.Fatalf("tab/opened for %v, want %v (the float %s left out)", opened, want, float.Record.ID)
	}
	first := heard(msgs, "tab/opened")[0]["tab"].(map[string]any)
	if first["number"] != 1.0 || first["kind"] != "shell" || first["floatOf"] != "" || first["panelOf"] != "" {
		t.Fatalf("the tab record %v", first)
	}
	if closed := heard(msgs, "tab/closed"); len(closed) != 1 || closed[0]["id"] != id {
		t.Fatalf("tab/closed %v", closed)
	}
}

// hookVia sends a hook as inout hook does, through the hook call.
func hookVia(t *testing.T, srv *Server, tab string, pid int, e claude.Event) {
	t.Helper()
	args, err := json.Marshal(hookArgs{PID: pid, Event: e})
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "hook", Caller: tab, Args: args})
	if reply.Error != "" || !strings.Contains(string(reply.Data), `"taken":true`) {
		t.Fatalf("%s: %s %s", e.Name, reply.Error, reply.Data)
	}
}

// A turn that writes a tour isn't told to plugins: the notes plugin would have a
// model write the session's record again, from the tour.
func TestPluginsArentToldOfATour(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", []string{"tabs.read", "claude.events"}, []string{"startup"},
		map[string]any{"subscribe": []string{"claude/userPromptSubmit", "claude/stop"}}, sidePanel)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir})
	for _, prompt := range []string{"Add the refund", claude.TourAsk("inout"), "Now the tax"} {
		hookVia(t, srv, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: prompt})
		hookVia(t, srv, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	}
	eventually(t, 5*time.Second, "the last prompt", func() bool {
		p := heard(msgs, "claude/userPromptSubmit")
		return len(p) > 0 && p[len(p)-1]["prompt"] == "Now the tax"
	})
	eventually(t, 5*time.Second, "its stop", func() bool { return len(heard(msgs, "claude/stop")) >= 2 })
	if p, n := heard(msgs, "claude/userPromptSubmit"), len(heard(msgs, "claude/stop")); len(p) != 2 || n != 2 {
		t.Errorf("told of %d prompts and %d stops, and only two weren't the tour's", len(p), n)
	}
}

func TestPluginHearsClaude(t *testing.T) {
	dir := setup(t)
	subscribe := map[string]any{"subscribe": []string{"claude/sessionStart", "claude/stop", "claude/state"}}
	withEvents := installFakeWith(t, "fake", []string{"tabs.read", "claude.events"}, []string{"startup"}, subscribe, sidePanel)
	without := installFake(t, "other", []string{"tabs.read"}, []string{"startup"}, subscribe)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "other", plugin.StateRunning)

	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	transcript := filepath.Join(dir, "s1.jsonl")
	hookVia(t, srv, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir, TranscriptPath: transcript})
	hookVia(t, srv, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go"})
	hookVia(t, srv, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})

	eventually(t, 5*time.Second, "claude/stop", func() bool { return len(heard(withEvents, "claude/stop")) == 1 })
	stop := heard(withEvents, "claude/stop")[0]
	if stop["tab"] != id || stop["session"] != "s1" || stop["cwd"] != realPath(t, dir) || stop["transcriptPath"] != transcript {
		t.Fatalf("claude/stop %v", stop)
	}
	if start := heard(withEvents, "claude/sessionStart"); len(start) != 1 || start[0]["session"] != "s1" {
		t.Fatalf("claude/sessionStart %v", start)
	}
	for _, msgs := range []string{withEvents, without} {
		eventually(t, 5*time.Second, "claude/state done", func() bool {
			states := heard(msgs, "claude/state")
			return len(states) > 0 && states[len(states)-1]["state"] == "done"
		})
		var got []any
		for _, p := range heard(msgs, "claude/state") {
			if p["tab"] != id || p["session"] != "s1" || p["since"] == 0.0 {
				t.Fatalf("claude/state %v", p)
			}
			got = append(got, p["state"])
		}
		if want := []any{"working", "done"}; !slices.Equal(got, want) {
			t.Fatalf("states %v, want %v", got, want)
		}
	}
	if n := len(heard(without, "claude/stop")) + len(heard(without, "claude/sessionStart")); n != 0 {
		t.Fatalf("a plugin without claude.events heard %d hooks", n)
	}

	// A Claude in a panel isn't told of at all.
	panel, err := ts.add(store.TabRecord{ID: newID(), Kind: "command", Cwd: dir, Argv: []string{"sleep", "60"}, PanelOf: "fake/fake.side"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	hookVia(t, srv, panel.Record.ID, panel.Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "p1", Cwd: dir})
	hookVia(t, srv, panel.Record.ID, panel.Term.ProgramPID(), claude.Event{Name: "UserPromptSubmit", SessionID: "p1", Prompt: "go"})

	// A Claude in a float is its tab's, as plugins see only the bar.
	float, err := ownedShell(ts, id, dir)
	if err != nil {
		t.Fatal(err)
	}
	fpid := float.Term.ProgramPID()
	hookVia(t, srv, float.Record.ID, fpid, claude.Event{Name: "SessionStart", SessionID: "f1", Cwd: dir})
	hookVia(t, srv, float.Record.ID, fpid, claude.Event{Name: "Stop", SessionID: "f1"})
	eventually(t, 5*time.Second, "the float's claude/stop", func() bool { return len(heard(withEvents, "claude/stop")) == 2 })
	if p := heard(withEvents, "claude/stop")[1]; p["tab"] != id || p["session"] != "f1" {
		t.Fatalf("the float's claude/stop %v", p)
	}
	eventually(t, 5*time.Second, "the float's claude/state", func() bool {
		states := heard(without, "claude/state")
		return len(states) > 0 && states[len(states)-1]["session"] == "f1"
	})
	if p := heard(without, "claude/state"); p[len(p)-1]["tab"] != id {
		t.Fatalf("the float's claude/state %v", p[len(p)-1])
	}
	// Everything the panel's hooks could have sent came before the float's.
	for _, msgs := range []string{withEvents, without} {
		for _, m := range fakeMessages(msgs) {
			if p, _ := m["params"].(map[string]any); p != nil && (p["session"] == "p1" || p["tab"] == panel.Record.ID) {
				t.Fatalf("a panel's Claude reached a plugin: %v", m)
			}
		}
	}
}

// A tab with no Claude of its own shows its float's: on its record, and as
// tab/changed when that Claude's state changes.
func TestPluginSeesFloatsClaude(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"tabs.read"}, []string{"startup"},
		map[string]any{"subscribe": []string{"tab/changed"}})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)

	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	float, err := ownedShell(ts, id, dir)
	if err != nil {
		t.Fatal(err)
	}
	fpid := float.Term.ProgramPID()
	changedTo := func(state string) func() bool {
		return func() bool {
			for _, p := range heard(msgs, "tab/changed") {
				if r, _ := p["tab"].(map[string]any); r["id"] == id && r["state"] == state && r["session"] == "f1" {
					return true
				}
			}
			return false
		}
	}
	hookVia(t, srv, float.Record.ID, fpid, claude.Event{Name: "SessionStart", SessionID: "f1", Cwd: dir})
	hookVia(t, srv, float.Record.ID, fpid, claude.Event{Name: "UserPromptSubmit", SessionID: "f1", Prompt: "go"})
	eventually(t, 5*time.Second, "tab/changed saying working", changedTo("working"))
	out, err := callMethod(t, srv, "tabs/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	var list []pluginTab
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != id || list[0].State != "working" || list[0].Session != "f1" || list[0].Since == 0 {
		t.Fatalf("tabs/list %s", out)
	}
	hookVia(t, srv, float.Record.ID, fpid, claude.Event{Name: "Stop", SessionID: "f1"})
	eventually(t, 5*time.Second, "tab/changed saying done", changedTo("done"))
	for _, p := range heard(msgs, "tab/changed") {
		if tabOf(p) == float.Record.ID {
			t.Fatalf("a float was told of: %v", p)
		}
	}
}

// callMethod calls the server's method as plugin id would.
func callMethod(t *testing.T, srv *Server, method string, params any) (json.RawMessage, error) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	fn := srv.pluginMethods[method]
	if fn == nil {
		t.Fatalf("no method %s", method)
	}
	out, err := fn(plugin.Caller{Plugin: "fake", Granted: []string{"tabs.read", "tabs.write"}}, raw)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return b, nil
}

func wantCode(t *testing.T, err error, code int, text string) {
	t.Helper()
	var e *plugin.Error
	if !errors.As(err, &e) || e.Code != code || (text != "" && e.Message != text) {
		t.Fatalf("got %v, want %d %q", err, code, text)
	}
}

func TestPluginTabRecordHasProject(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"tabs.read"}, []string{"startup"}, nil)
	srv, ts := pluginServer(t)
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	srv.work = ws
	p, err := ws.Create("AB-642 Sign-in", "AB-642", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	in, err := ts.add(store.TabRecord{ID: newID(), Kind: "shell", Cwd: dir, Argv: ts.shellArgv(),
		ProjectID: p.ID, Role: "builder", Key: "0"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	top, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	repoKnown(t, ts, in.Record.ID)
	repoKnown(t, ts, top.Record.ID)

	out, err := callMethod(t, srv, "tabs/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	for _, m := range list {
		byID[m["id"].(string)] = m
	}
	rec := ts.Get(in.Record.ID).Record
	if rec.Repo == "" {
		t.Fatal("the tab's git root isn't known")
	}
	m := byID[in.Record.ID]
	for k, want := range map[string]string{"project": rec.Repo, "repo": rec.Repo, "projectId": p.ID,
		"projectName": p.Name, "role": "builder", "key": "0"} {
		if m[k] != want {
			t.Errorf("%s is %v, want %q (%s)", k, m[k], want, out)
		}
	}
	m = byID[top.Record.ID]
	for _, k := range []string{"projectId", "projectName", "role", "key"} {
		if m[k] != "" {
			t.Errorf("at the top level %s is %v, want empty", k, m[k])
		}
	}
	if m["project"] != ts.Get(top.Record.ID).Record.Repo {
		t.Errorf("project changed meaning: %v", m["project"])
	}
}

func TestPluginTabMethods(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", []string{"tabs.read", "tabs.read-screen", "tabs.write"}, []string{"startup"},
		map[string]any{"afterInit": []map[string]any{{"method": "tabs/list"}}}, sidePanel)
	srv, ts := pluginServer(t)

	a, err := ts.New("command", dir, "", []string{"sh", "-c", "echo first; echo hello-plugin; exec sleep 60"})
	if err != nil {
		t.Fatal(err)
	}
	float, err := ownedShell(ts, a.Record.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	panel, err := ts.add(store.TabRecord{ID: newID(), Kind: "shell", Cwd: dir, Argv: ts.shellArgv(), PanelOf: "fake/fake.side"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if panel.Record.Emoji != "" {
		t.Errorf("a panel took the emoji %s", panel.Record.Emoji)
	}

	out, err := callMethod(t, srv, "tabs/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	var list []pluginTab
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != a.Record.ID || list[0].Number != 1 || list[1].ID != b.Record.ID || list[1].Number != 2 {
		t.Fatalf("tabs/list %s", out)
	}

	_, err = callMethod(t, srv, "tab/get", map[string]any{"tab": float.Record.ID})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
	_, err = callMethod(t, srv, "tab/get", map[string]any{"tab": panel.Record.ID})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
	out, err = callMethod(t, srv, "tab/get", map[string]any{"tab": b.Record.ID})
	if err != nil || !strings.Contains(string(out), `"number":2`) {
		t.Fatalf("tab/get %s %v", out, err)
	}

	out, err = callMethod(t, srv, "tab/open", map[string]any{"kind": "shell", "cwd": dir, "name": "mine\nnow", "after": a.Record.ID})
	if err != nil {
		t.Fatal(err)
	}
	var opened struct {
		Tab string `json:"tab"`
	}
	if err := json.Unmarshal(out, &opened); err != nil || opened.Tab == "" {
		t.Fatalf("tab/open %s %v", out, err)
	}
	rec := ts.Get(opened.Tab).Record
	if rec.OpenedBy == nil || rec.OpenedBy.Plugin != "fake" || rec.Name != "mine now" {
		t.Fatalf("the opened tab %+v (opened by %+v)", rec, rec.OpenedBy)
	}
	// Windows are told which plugin opened it, for tab.mine.
	for _, info := range srv.tabsMessage(ts.List()).Tabs {
		want := map[string]string{opened.Tab: "fake"}[info.ID]
		if info.OpenedBy != want {
			t.Fatalf("tab %s sent as opened by %q, want %q", info.ID, info.OpenedBy, want)
		}
	}
	if got := ids(barTabs(ts.List())); !slices.Equal(got, []string{a.Record.ID, opened.Tab, b.Record.ID}) {
		t.Fatalf("bar %v", got)
	}
	if _, err := callMethod(t, srv, "tab/update", map[string]any{"tab": opened.Tab, "position": 3, "group": "g"}); err != nil {
		t.Fatal(err)
	}
	if got := ids(barTabs(ts.List())); !slices.Equal(got, []string{a.Record.ID, b.Record.ID, opened.Tab}) || ts.Get(opened.Tab).Record.Group != "g" {
		t.Fatalf("after tab/update %v", got)
	}
	if _, err := callMethod(t, srv, "tab/close", map[string]any{"tab": opened.Tab}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the plugin's tab to close", func() bool { return ts.Get(opened.Tab) == nil })

	_, err = callMethod(t, srv, "tab/close", map[string]any{"tab": a.Record.ID})
	wantCode(t, err, plugin.CodeRefused, "tab 1 wasn't opened by this plugin")
	_, err = callMethod(t, srv, "tab/open", map[string]any{"kind": "banana"})
	wantCode(t, err, plugin.CodeBadParams, "")

	eventually(t, 5*time.Second, "the shell's output", func() bool {
		out, err := callMethod(t, srv, "tab/read", map[string]any{"tab": a.Record.ID, "lines": 1})
		return err == nil && string(out) == `{"text":"hello-plugin"}`
	})

	// The fake's own tabs/list, through the host, answers too.
	eventually(t, 10*time.Second, "the fake's tabs/list answered", func() bool {
		for _, m := range fakeMessages(msgs) {
			if m["method"] == nil && m["id"] == 1.0 && m["error"] == nil {
				return true
			}
		}
		return false
	})
}

// pluginStatus is plugin-status's answer.
func pluginStatus(t *testing.T, srv *Server) []pluginState {
	t.Helper()
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugin-status"})
	if reply.Error != "" {
		t.Fatal(reply.Error)
	}
	var out []pluginState
	if err := json.Unmarshal(reply.Data, &out); err != nil {
		t.Fatalf("%s: %v", reply.Data, err)
	}
	return out
}

func TestPluginsChangedCall(t *testing.T) {
	setup(t)
	msgs := installFake(t, "fake", []string{"tabs.read"}, []string{"startup"}, map[string]any{})
	srv, _ := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	if got := pluginStatus(t, srv); len(got) != 1 || got[0].ID != "fake" || got[0].State != plugin.StateRunning {
		t.Fatalf("plugin-status before %+v", got)
	}

	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		t.Fatal(err)
	}
	reg.Remove("fake")
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		t.Fatal(err)
	}
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed"}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	eventually(t, 5*time.Second, "the plugin to be told to shut down", func() bool { return len(heard(msgs, "shutdown")) == 1 })
	if st, _ := srv.host.State("fake"); st != "" {
		t.Fatalf("the removed plugin is %q", st)
	}
	if got := pluginStatus(t, srv); len(got) != 0 {
		t.Fatalf("plugin-status after %+v", got)
	}
}

func TestPluginsChangedRestartsNamed(t *testing.T) {
	setup(t)
	msgs := installFake(t, "fake", []string{"tabs.read"}, []string{"startup"}, map[string]any{})
	srv, _ := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)

	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed"}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	if n := len(heard(msgs, "shutdown")); n != 0 {
		t.Fatalf("an unchanged plugin was shut down %d times by a plain plugins-changed", n)
	}
	args, _ := json.Marshal(map[string]any{"restart": []string{"fake"}})
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed", Args: args}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	eventually(t, 5*time.Second, "the named plugin to be restarted", func() bool { return len(heard(msgs, "shutdown")) == 1 })
}

func TestPluginsStopWithServer(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"tabs.read"}, []string{"startup"}, map[string]any{})
	r := runServer(t, dir)
	c := dial(t)
	c.hello()
	eventually(t, 10*time.Second, "the plugin to start", func() bool { return len(heard(msgs, "initialize")) == 1 })
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, r)
	if len(heard(msgs, "shutdown")) != 1 {
		t.Fatalf("Run returned before the plugin was told to shut down: %v", fakeMessages(msgs))
	}
}

// installToolFake installs a fake plugin with one Claude tool, fake_get,
// granted claude.tools and perms.
func installToolFake(t *testing.T, perms, activation []string, script map[string]any) string {
	t.Helper()
	dir := paths.PluginDir("fake")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "get.json"), []byte(`{"type":"object","properties":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return installFakeWith(t, "fake", append([]string{"claude.tools"}, perms...), activation, script, `
[[mcpTools]]
name = "fake_get"
description = "Gets it."
inputSchema = "get.json"
`)
}

// setWait sets *v to d for the test.
func setWait(t *testing.T, v *time.Duration, d time.Duration) {
	t.Helper()
	old := *v
	*v = d
	t.Cleanup(func() { *v = old })
}

// rawCall makes call op from tab caller with args, returning the raw answer
// or the error text.
func rawCall(t *testing.T, srv *Server, op, caller string, args any) (json.RawMessage, string) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: op, Caller: caller, Args: raw})
	return reply.Data, reply.Error
}

func TestPluginToolCall(t *testing.T) {
	dir := setup(t)
	result := `{"content":[{"type":"text","text":"4 turns"}]}`
	msgs := installToolFake(t, nil, nil, map[string]any{"toolResult": json.RawMessage(result)})
	srv, ts := pluginServer(t)
	c, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	withSession(ts, c.Record.ID, "sess-1")
	repoKnown(t, ts, c.Record.ID)

	data, fail := rawCall(t, srv, "plugin-tools", c.Record.ID, nil)
	if fail != "" {
		t.Fatalf("plugin-tools: %s", fail)
	}
	if want := `[{"name":"fake_get","description":"Gets it.","inputSchema":{"type":"object","properties":{}}}]`; string(data) != want {
		t.Errorf("plugin-tools gave %s, want %s", data, want)
	}

	data, fail = rawCall(t, srv, "plugin-tool", c.Record.ID, map[string]any{"tool": "fake_get", "args": map[string]any{"n": 2}})
	if fail != "" || string(data) != result {
		t.Fatalf("plugin-tool gave %s, %q", data, fail)
	}
	calls := heard(msgs, "mcp/call")
	rec := ts.Get(c.Record.ID).Record
	want := map[string]any{"tool": "fake_get", "args": map[string]any{"n": 2.0}, "tab": c.Record.ID,
		"session": "sess-1", "project": rec.Repo, "projectId": "", "cwd": rec.Cwd}
	if len(calls) != 1 || !reflect.DeepEqual(calls[0], want) {
		t.Errorf("the fake heard %v, want %v", calls, want)
	}

	if _, fail := rawCall(t, srv, "plugin-tool", "", map[string]any{"tool": "fake_get"}); fail != "plugin-tool has to come from an InOut tab" {
		t.Errorf("from no tab: %q", fail)
	}
}

func TestPluginToolTimeout(t *testing.T) {
	dir := setup(t)
	setWait(t, &plugin.MCPToolWait, 200*time.Millisecond)
	installToolFake(t, nil, []string{"startup"}, map[string]any{"answerDelayMs": 12000})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	c, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, fail := rawCall(t, srv, "plugin-tool", c.Record.ID, map[string]any{"tool": "fake_get"}); fail != "Fake didn't answer in time" {
		t.Errorf("slow tool: %q", fail)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v", took)
	}
}

// Review Focus 2: a plugin that dies with Claude's call open answers it at
// once with why, and starts again on its backoff.
func TestPluginDiesDuringToolCall(t *testing.T) {
	dir := setup(t)
	msgs := installToolFake(t, nil, []string{"startup"}, map[string]any{
		"on": []any{map[string]any{"event": "mcp/call", "method": "exit"}}})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	c, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, fail := rawCall(t, srv, "plugin-tool", c.Record.ID, map[string]any{"tool": "fake_get"})
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("the answer took %v", took)
	}
	if fail != "Fake stopped: it exited with status 0" {
		t.Errorf("died: %q", fail)
	}
	eventually(t, 10*time.Second, "the fake to start again", func() bool {
		return len(heard(msgs, "initialize")) == 2
	})
	waitPlugin(t, srv, "fake", plugin.StateRunning)
}

// tab/send types into a tab only inside a tool call, and only where
// mayTouch lets the calling tab's Claude.
func TestTabSendInsideCall(t *testing.T) {
	dir := setup(t)
	msgs := installToolFake(t, []string{"tabs.input", "tabs.read"}, []string{"startup"}, map[string]any{
		"subscribe": []string{"tab/opened"},
		"on": []any{
			map[string]any{"event": "mcp/call", "method": "tab/send", "params": map[string]any{"tab": "$args.tab", "text": "hi", "call": "$call"}},
			map[string]any{"event": "tab/opened", "method": "tab/send", "params": map[string]any{"tab": "$params.tab.id", "text": "nope"}},
		}})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	c, err := ts.New("command", dir, "c", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	withSession(ts, c.Record.ID, "sess-1")
	shell := openFrom(t, srv, c.Record.ID, "cat")
	other, err := ts.New("command", dir, "other", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}

	if _, fail := rawCall(t, srv, "plugin-tool", c.Record.ID, map[string]any{"tool": "fake_get", "args": map[string]any{"tab": shell}}); fail != "" {
		t.Fatalf("plugin-tool into its own tab: %q", fail)
	}
	eventually(t, 10*time.Second, "hi on the shell's screen", func() bool {
		return strings.Contains(lastLines(ts.Get(shell).Term, 10), "hi")
	})

	if _, fail := rawCall(t, srv, "plugin-tool", c.Record.ID, map[string]any{"tool": "fake_get", "args": map[string]any{"tab": other.Record.ID}}); fail != "" {
		t.Fatalf("plugin-tool into another tab: %q", fail)
	}
	if strings.Contains(lastLines(other.Term, 10), "hi") {
		t.Error("the plugin typed into a tab this session didn't open")
	}
	errs := func() []string {
		var out []string
		for _, m := range fakeMessages(msgs) {
			if e, ok := m["error"].(map[string]any); ok {
				out = append(out, fmt.Sprintf("%v %v", e["code"], e["message"]))
			}
		}
		return out
	}
	eventually(t, 10*time.Second, "the refusals", func() bool {
		got := errs()
		return slices.Contains(got, "-32003 tab 3 wasn't opened by this session") &&
			slices.Contains(got, "-32003 there's no open mcp/call with that id")
	})
}

// badgeSlot and stripSlot are manifest lines declaring each slot.
const (
	badgeSlot = "\n[[decorations]]\nslot = \"tab.badge\"\n"
	stripSlot = "\n[[decorations]]\nslot = \"strip\"\n"
)

// callAs is callMethod from plugin id.
func callAs(t *testing.T, srv *Server, id, method string, params any) (json.RawMessage, error) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	fn := srv.pluginMethods[method]
	if fn == nil {
		t.Fatalf("no method %s", method)
	}
	out, err := fn(plugin.Caller{Plugin: id}, raw)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return b, nil
}

// decorationsOf is tab id's decorations in a tabs message, and whether the
// message lists the tab.
func decorationsOf(m protocol.Message, id string) ([]protocol.Decoration, bool) {
	for _, tab := range m.Tabs {
		if tab.ID == id {
			return tab.Decorations, true
		}
	}
	return nil, false
}

// tabsWith waits for a tabs message whose decorations on tab id are want.
func (c *testClient) tabsWith(id string, want []protocol.Decoration) {
	c.t.Helper()
	c.next(fmt.Sprintf("tabs with %v on %s", want, id), func(m protocol.Message) bool {
		got, ok := decorationsOf(m, id)
		return m.Type == protocol.TypeTabs && ok && reflect.DeepEqual(got, want)
	})
}

func TestDecorate(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.read", "tabs.decorate"}, []string{"startup"}, map[string]any{}, badgeSlot)
	installFakeWith(t, "other", []string{"tabs.decorate"}, []string{"startup"}, map[string]any{}, stripSlot+badgeSlot)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "other", plugin.StateRunning)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	float, err := ownedShell(ts, id, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()

	decorate := func(plugin, slot, text, style string) error {
		t.Helper()
		_, err := callAs(t, srv, plugin, "tab/decorate", map[string]any{"tab": id, "slot": slot, "text": text, "style": style})
		return err
	}
	if err := decorate("fake", "tab.badge", "#4", "muted"); err != nil {
		t.Fatal(err)
	}
	c.tabsWith(id, []protocol.Decoration{{Plugin: "fake", Slot: "tab.badge", Text: "#4", Style: "muted"}})

	// One line, escape codes gone, cut to the slot's room on a character
	// boundary: 6 columns for a badge, 40 for strip text.
	cases := []struct{ slot, text, want string }{
		{"tab.badge", "a\nb\x1b[31mc", "a bc"},
		{"tab.badge", strings.Repeat("🎉", 5000), "🎉🎉🎉"},
		{"tab.badge", "abc🎉🎉", "abc🎉"},
		{"tab.badge", "\x1b]0;title\x07ok\r\n\t!", "ok !"},
		{"strip", strings.Repeat("x", 10<<10), strings.Repeat("x", 40)},
		{"strip", "é" + strings.Repeat("界", 30), "é" + strings.Repeat("界", 19)},
	}
	for _, tc := range cases {
		who := "fake"
		if tc.slot == "strip" {
			who = "other"
		}
		if err := decorate(who, tc.slot, tc.text, "accent"); err != nil {
			t.Fatalf("%q: %v", tc.text, err)
		}
		m := c.next("tabs with "+tc.want, func(m protocol.Message) bool {
			got, _ := decorationsOf(m, id)
			for _, d := range got {
				if d.Plugin == who && d.Slot == tc.slot && d.Text == tc.want {
					return true
				}
			}
			return false
		})
		if got, _ := decorationsOf(m, id); len(got) == 0 {
			t.Fatalf("%q: %v", tc.text, got)
		}
	}

	// Install order, whatever order they were set in: fake's, then
	// other's badge then strip text.
	if err := decorate("other", "tab.badge", "B", "done"); err != nil {
		t.Fatal(err)
	}
	if err := decorate("fake", "tab.badge", "A", "working"); err != nil {
		t.Fatal(err)
	}
	c.tabsWith(id, []protocol.Decoration{
		{Plugin: "fake", Slot: "tab.badge", Text: "A", Style: "working"},
		{Plugin: "other", Slot: "tab.badge", Text: "B", Style: "done"},
		{Plugin: "other", Slot: "strip", Text: "é" + strings.Repeat("界", 19), Style: "accent"},
	})

	wantCode(t, decorate("fake", "strip", "x", "muted"), plugin.CodeRefused, "")
	wantCode(t, decorate("fake", "tab.badge", "x", "loud"), plugin.CodeBadParams, "")
	_, err = callAs(t, srv, "fake", "tab/decorate", map[string]any{"tab": float.Record.ID, "slot": "tab.badge", "text": "x", "style": "muted"})
	wantCode(t, err, plugin.CodeRefused, "")
	_, err = callAs(t, srv, "fake", "tab/decorate", map[string]any{"tab": "nope", "slot": "tab.badge", "text": "x", "style": "muted"})
	wantCode(t, err, plugin.CodeNoSuchThing, "")

	// "" clears.
	for _, d := range [][2]string{{"fake", "tab.badge"}, {"other", "tab.badge"}, {"other", "strip"}} {
		if err := decorate(d[0], d[1], "", ""); err != nil {
			t.Fatal(err)
		}
	}
	c.tabsWith(id, nil)

	// A tab that closes takes its decorations with it.
	if err := decorate("fake", "tab.badge", "x", "muted"); err != nil {
		t.Fatal(err)
	}
	ts.Close(id)
	eventually(t, 5*time.Second, "the closed tab's decorations to go", func() bool {
		srv.plugMu.Lock()
		defer srv.plugMu.Unlock()
		return len(srv.decorations) == 0
	})
}

// Review Focus 1: a plugin floods the server with tab/decorate, and
// decorates on every tab/changed besides. Windows keep taking keys, a
// window that doesn't read never has more than one tabs message waiting,
// and decorating never makes a tab/changed.
func TestDecorateFlood(t *testing.T) {
	dir := setup(t)
	const flood = 5000
	decorate := func(text string) map[string]any {
		return map[string]any{"tab": "$params.tab", "slot": "tab.badge", "text": text, "style": "muted"}
	}
	msgs := installFakeWith(t, "fake", []string{"tabs.read", "tabs.decorate"}, []string{"startup"}, map[string]any{
		"subscribe": []string{"tab/opened", "tab/changed", "window/focus"},
		"on": []map[string]any{
			{"event": "window/focus", "method": "tab/decorate", "params": decorate("x"), "count": flood, "noWait": true},
			{"event": "window/focus", "method": "tab/decorate", "params": decorate("final")},
			{"event": "tab/changed", "method": "tab/decorate", "params": map[string]any{
				"tab": "$params.tab.id", "slot": "strip", "text": "seen", "style": "muted"}},
		},
	}, badgeSlot+stripSlot)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)

	// A window that says hello and then reads nothing more.
	ours, theirs := net.Pipe()
	t.Cleanup(func() { ours.Close() })
	if !srv.addClient(theirs) {
		t.Fatal("the server refused a client")
	}
	if err := protocol.NewEncoder(ours).Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version}); err != nil {
		t.Fatal(err)
	}
	dec := protocol.NewDecoder(ours)
	for _, want := range []string{protocol.TypeWelcome, protocol.TypeSplits, protocol.TypeTabs} {
		if m, err := dec.Next(); err != nil || m.Type != want {
			t.Fatalf("got %+v %v, want %s", m, err, want)
		}
	}
	var idle *client
	for _, c := range srv.clientsNow() {
		idle = c
	}

	tab, err := ts.New("command", dir, "", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "tab/opened", func() bool { return len(heard(msgs, "tab/opened")) == 1 })
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, busy, "the tab's program and folder to be looked up", func() bool {
		tab := ts.Get(id)
		return tab.Command != "" && tab.NotGit && tab.Record.Cwd == real && tab.Record.Repo == real
	})
	time.Sleep(500 * time.Millisecond) // the plugin hears of the tab's own changes
	changedBefore := len(heard(msgs, "tab/changed"))

	// Watch the idle window's queue all through the flood.
	stop := make(chan struct{})
	most := make(chan int, 1)
	go func() {
		n := 0
		for {
			idle.mu.Lock()
			waiting := 0
			for _, m := range idle.queue {
				if m.Type == protocol.TypeTabs {
					waiting++
				}
			}
			idle.mu.Unlock()
			n = max(n, waiting)
			select {
			case <-stop:
				most <- n
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()

	w := pipeClient(t, srv)
	w.hello()
	w.show(id, 80, 24, id) // window/focus starts the flood
	eventually(t, 5*time.Second, "the flood to start", func() bool {
		srv.plugMu.Lock()
		defer srv.plugMu.Unlock()
		return len(srv.decorations[id]) > 0
	})
	w.typeText(id, "still-typing\r")
	w.waitScreen(id, "keys typed during the flood", func(rows []string) bool { return hasRow(rows, "still-typing") })
	eventually(t, 60*time.Second, "the last decoration", func() bool {
		srv.plugMu.Lock()
		defer srv.plugMu.Unlock()
		return srv.decorations[id]["fake"]["tab.badge"].Text == "final"
	})
	close(stop)
	n := <-most
	t.Logf("at most %d tabs message waiting for the idle window; %d tab/changed before the flood", n, changedBefore)
	if n > 1 {
		t.Errorf("the idle window had %d tabs messages waiting at once", n)
	}
	if idle.closedNow() {
		t.Fatal("the idle window was dropped")
	}

	// It reads again: the last tabs it gets carries the final text.
	got := make(chan protocol.Message, 100)
	go func() {
		for {
			m, err := dec.Next()
			if err != nil {
				close(got)
				return
			}
			got <- m
		}
	}()
	var last protocol.Message
	for quiet := false; !quiet; {
		select {
		case m, ok := <-got:
			if !ok {
				t.Fatal("the idle window was closed")
			}
			if m.Type == protocol.TypeTabs {
				last = m
			}
		case <-time.After(500 * time.Millisecond):
			quiet = true
		}
	}
	decos, _ := decorationsOf(last, id)
	if len(decos) == 0 || decos[0].Text != "final" {
		t.Fatalf("the last tabs message has %+v", decos)
	}
	if n := len(heard(msgs, "tab/changed")); n != changedBefore {
		t.Fatalf("decorating made %d tab/changed", n-changedBefore)
	}
}

// closedNow says whether the client has been dropped.
func (c *client) closedNow() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func TestDecorationsClearWhenPluginStops(t *testing.T) {
	dir := setup(t)
	oldBackoff := plugin.Backoff
	plugin.Backoff = []time.Duration{50 * time.Millisecond, 50 * time.Millisecond}
	t.Cleanup(func() { plugin.Backoff = oldBackoff })
	installFakeWith(t, "fake", []string{"tabs.read", "tabs.decorate"}, []string{"startup"}, map[string]any{
		"subscribe": []string{"tab/opened"},
		"on":        []map[string]any{{"event": "tab/opened", "method": "exit"}},
		"exitCode":  4,
	}, badgeSlot)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	a, err := ts.New("shell", dir, "", nil) // its tab/opened is the first crash
	if err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()
	eventually(t, 10*time.Second, "the first restart", func() bool {
		// The crash first: the host marks the plugin starting before it
		// logs the crash, so running after the crash is logged can only be
		// the restarted process. Read the other way round, the running
		// could be the first process just before its crash was handled.
		if crashes(t, "fake") != 1 {
			return false
		}
		st, _ := srv.host.State("fake")
		return st == plugin.StateRunning
	})
	if _, err := callAs(t, srv, "fake", "tab/decorate", map[string]any{"tab": a.Record.ID, "slot": "tab.badge", "text": "#1", "style": "muted"}); err != nil {
		t.Fatal(err)
	}
	c.tabsWith(a.Record.ID, []protocol.Decoration{{Plugin: "fake", Slot: "tab.badge", Text: "#1", Style: "muted"}})
	for crashes(t, "fake") < 3 {
		if _, err := ts.New("shell", dir, "", nil); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	waitPlugin(t, srv, "fake", plugin.StateStopped)
	c.tabsWith(a.Record.ID, nil)
}

// crashes is how many times plugin id's log says it crashed.
func crashes(t *testing.T, id string) int {
	t.Helper()
	data, _ := os.ReadFile(paths.PluginLog(id))
	return strings.Count(string(data), "inout: crashed")
}

// threeTabs opens three shell tabs.
func threeTabs(t *testing.T, ts *Tabs, dir string) (x, y, z string) {
	t.Helper()
	var ids []string
	for range 3 {
		tab, err := ts.New("shell", dir, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tab.Record.ID)
	}
	return ids[0], ids[1], ids[2]
}

// windowOn is a window that has said hello and is on tab id.
func windowOn(t *testing.T, srv *Server, id string) *testClient {
	t.Helper()
	before := len(srv.windowsOn(id))
	w := pipeClient(t, srv)
	w.hello()
	w.show(id, 80, 24, id)
	eventually(t, 5*time.Second, "the window to be on its tab", func() bool { return len(srv.windowsOn(id)) > before })
	return w
}

func TestToastAndFlag(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"ui.notify"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, z := threeTabs(t, ts, dir)
	onX := windowOn(t, srv, x)
	onY := windowOn(t, srv, y)

	if _, err := callAs(t, srv, "fake", "toast/show", map[string]any{"tab": x, "text": "about\nx\x1b[1m!"}); err != nil {
		t.Fatal(err)
	}
	if _, err := callAs(t, srv, "fake", "toast/show", map[string]any{"text": "everyone"}); err != nil {
		t.Fatal(err)
	}
	m := onY.next("the toast about x", isType(protocol.TypeToast))
	if m.Tab != x || m.Name != "Fake" || m.Text != "about x!" {
		t.Fatalf("toast %+v", m)
	}
	if m := onY.next("the toast for everyone", isType(protocol.TypeToast)); m.Tab != "" || m.Text != "everyone" {
		t.Fatalf("toast %+v", m)
	}
	// The window on x gets only the one for everyone.
	if m := onX.next("a toast", isType(protocol.TypeToast)); m.Text != "everyone" {
		t.Fatalf("the window on x got %+v", m)
	}
	_, err := callAs(t, srv, "fake", "toast/show", map[string]any{"tab": "nope", "text": "x"})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
	_, err = callAs(t, srv, "fake", "toast/show", map[string]any{"text": "\x1b[1m\n"})
	wantCode(t, err, plugin.CodeBadParams, "")

	// tab/flag is inout look: shown to a window on the tab, kept on one
	// nobody is on.
	if _, err := callAs(t, srv, "fake", "tab/flag", map[string]any{"tab": x, "text": "look\nhere"}); err != nil {
		t.Fatal(err)
	}
	if m := onX.next("the note", isType(protocol.TypeNote)); m.Tab != x || m.Text != "look here" {
		t.Fatalf("note %+v", m)
	}
	if _, err := callAs(t, srv, "fake", "tab/flag", map[string]any{"tab": z, "text": "over here"}); err != nil {
		t.Fatal(err)
	}
	onY.next("z lit up", func(m protocol.Message) bool {
		for _, tab := range m.Tabs {
			if tab.ID == z && tab.Look == "over here" {
				return true
			}
		}
		return false
	})
	_, err = callAs(t, srv, "fake", "tab/flag", map[string]any{"tab": z, "text": "\x1b[1m\n"})
	wantCode(t, err, plugin.CodeBadParams, "")
	// A float's id lights its tab, as inout look does.
	float, err := ownedShell(ts, y, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := callAs(t, srv, "fake", "tab/flag", map[string]any{"tab": float.Record.ID, "text": "from the float"}); err != nil {
		t.Fatal(err)
	}
	if m := onY.next("the float's note", isType(protocol.TypeNote)); m.Tab != y || m.Text != "from the float" {
		t.Fatalf("note %+v", m)
	}
}

// showPopup has plugin id show a popup on tab and returns its id.
func showPopup(t *testing.T, srv *Server, id, tab string) string {
	t.Helper()
	out, err := callAs(t, srv, id, "popup/show", map[string]any{"tab": tab, "title": "Reset\x1b[1m?", "body": "Start\ncounting again",
		"choices": []map[string]string{{"key": "y", "label": "Yes"}, {"key": "n", "label": "No\n!"}}})
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Popup string `json:"popup"`
	}
	if err := json.Unmarshal(out, &p); err != nil || p.Popup == "" {
		t.Fatalf("popup/show answered %s %v", out, err)
	}
	return p.Popup
}

// isPopup matches a popup message for popup id, opening or closing.
func isPopup(id string, open bool) func(protocol.Message) bool {
	return func(m protocol.Message) bool { return m.Type == protocol.TypePopup && m.ID == id && m.Open == open }
}

func TestPopupFirstAnswerWins(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	one, two := windowOn(t, srv, x), windowOn(t, srv, x)
	later := windowOn(t, srv, y)

	id := showPopup(t, srv, "fake", x)
	want := protocol.Message{Type: protocol.TypePopup, ID: id, Tab: x, Name: "Reset?", Text: "Start\ncounting again", Open: true, Plugin: "fake",
		Choices: []protocol.Choice{{Key: "y", Label: "Yes"}, {Key: "n", Label: "No !"}}}
	for _, w := range []*testClient{one, two} {
		if m := w.next("the popup", isType(protocol.TypePopup)); !reflect.DeepEqual(m, want) {
			t.Fatalf("got %+v, want %+v", m, want)
		}
	}
	// A window that goes to x once it's showing gets it on arrival.
	later.show(x, 80, 24, x)
	if m := later.next("the popup on arrival", isType(protocol.TypePopup)); !reflect.DeepEqual(m, want) {
		t.Fatalf("on arrival got %+v", m)
	}

	one.send(protocol.Message{Type: protocol.TypePopupAnswer, ID: id, Choice: "y"})
	two.next("the popup closed", isPopup(id, false))
	later.next("the popup closed", isPopup(id, false))
	two.send(protocol.Message{Type: protocol.TypePopupAnswer, ID: id, Choice: "n"})
	eventually(t, 5*time.Second, "popup/answered", func() bool { return len(heard(msgs, "popup/answered")) >= 1 })
	time.Sleep(200 * time.Millisecond)
	answered := heard(msgs, "popup/answered")
	if len(answered) != 1 || answered[0]["popup"] != id || answered[0]["choice"] != "y" || answered[0]["tab"] != x {
		t.Fatalf("popup/answered %v", answered)
	}
	// Going back to x shows nothing: it's answered.
	later.show(y, 80, 24, y)
	later.show(x, 80, 24, x)
	later.none("the answered popup again", 300*time.Millisecond, isPopup(id, true))
	if _, err := callAs(t, srv, "fake", "popup/show", map[string]any{"tab": y, "title": "t", "choices": []map[string]string{{"key": "", "label": "x"}}}); err == nil {
		t.Fatal("a choice with no key was taken")
	}
	_, err := callAs(t, srv, "fake", "popup/show", map[string]any{"tab": "nope", "title": "t", "choices": []map[string]string{{"key": "y", "label": "x"}}})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
	srv.plugMu.Lock()
	left := len(srv.popups)
	srv.plugMu.Unlock()
	if left != 0 {
		t.Fatalf("%d popups kept after the answer", left)
	}
}

func TestPopupClosedWhenPluginStops(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	w := windowOn(t, srv, x)
	id := showPopup(t, srv, "fake", x)
	w.next("the popup", isPopup(id, true))

	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		t.Fatal(err)
	}
	reg.Remove("fake")
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		t.Fatal(err)
	}
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed"}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	w.next("the popup closed", isPopup(id, false))
	w.send(protocol.Message{Type: protocol.TypePopupAnswer, ID: id, Choice: "y"})
	time.Sleep(200 * time.Millisecond)
	if got := heard(msgs, "popup/answered"); len(got) != 0 {
		t.Fatalf("a stopped plugin's popup was answered: %v", got)
	}
}

func TestPopupReplaced(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	otherMsgs := installFake(t, "other", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "other", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	w := windowOn(t, srv, x)
	first := showPopup(t, srv, "fake", x)
	w.next("the first popup", isPopup(first, true))
	second := showPopup(t, srv, "other", x)
	w.next("the first popup closed", isPopup(first, false))
	w.next("the second popup", isPopup(second, true))
	eventually(t, 5*time.Second, "the first answered", func() bool { return len(heard(msgs, "popup/answered")) == 1 })
	if got := heard(msgs, "popup/answered")[0]; got["popup"] != first || got["choice"] != "" || got["tab"] != x {
		t.Fatalf("popup/answered %v", got)
	}

	// A tab that closes takes its popup with it, answered "".
	ts.Close(x)
	eventually(t, 5*time.Second, "the closed tab's popup to go", func() bool {
		srv.plugMu.Lock()
		defer srv.plugMu.Unlock()
		return len(srv.popups) == 0 && len(srv.popupOn) == 0
	})
	eventually(t, 5*time.Second, "the second answered", func() bool { return len(heard(otherMsgs, "popup/answered")) == 1 })
	if got := heard(otherMsgs, "popup/answered")[0]; got["popup"] != second || got["choice"] != "" || got["tab"] != x {
		t.Fatalf("popup/answered %v", got)
	}
}

// listMessage is the tabs message a server of build would send for list.
func listMessage(list []*Tab, build string) protocol.Message {
	s := &Server{tabs: &Tabs{}, build: build, clock: time.Now, host: plugin.NewHost(plugin.Options{})}
	return s.tabsMessage(list)
}

// none fails if a message that matches arrives within d.
func (c *testClient) none(what string, d time.Duration, match func(protocol.Message) bool) {
	c.t.Helper()
	timeout := time.After(d)
	for {
		select {
		case m, ok := <-c.msgs:
			if ok && match(m) {
				c.t.Fatalf("got %s: %+v", what, m)
			}
		case <-timeout:
			return
		}
	}
}

// fakeContributions is manifest text giving a fake plugin id a command run
// in the plugin, one that shows its panel, a key and the panel, whose
// program writes its environment to <data>/env and runs until <data>/stop
// exists.
func fakeContributions(id string) string {
	return fmt.Sprintf(`
[[commands]]
id = "%[1]s.reset"
title = "%[2]s: reset\x1b[31m\nnow"
when = "tab.claude"

[[commands]]
id = "%[1]s.panel"
title = "%[2]s: panel"
panel = "%[1]s"

[[keys]]
key = "ctrl+shift+y"
command = "%[1]s.reset"
when = ["float", "tab.claude"]

[[panels]]
id = "%[1]s"
title = "%[2]s"
command = ["sh", "-c", "env > \"$INOUT_PLUGIN_DATA/env\"; while [ ! -e \"$INOUT_PLUGIN_DATA/stop\" ]; do sleep 0.05; done"]
width = "48"
`, id, strings.ToUpper(id[:1])+id[1:])
}

func isPlugins(m protocol.Message) bool { return m.Type == protocol.TypePlugins && m.Plugins != nil }

func TestPluginsMessage(t *testing.T) {
	setup(t)
	oldBackoff := plugin.Backoff
	plugin.Backoff = []time.Duration{50 * time.Millisecond, 50 * time.Millisecond}
	t.Cleanup(func() { plugin.Backoff = oldBackoff })
	installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake"))
	srv, _ := pluginServer(t)

	c := pipeClient(t, srv)
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	var first []protocol.Message
	for range 4 {
		first = append(first, c.next("a message", func(protocol.Message) bool { return true }))
	}
	if first[0].Type != protocol.TypeWelcome || first[1].Type != protocol.TypeSplits || first[2].Type != protocol.TypeTabs || !isPlugins(first[3]) {
		t.Fatalf("first messages %+v", first)
	}
	want := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{
			{ID: "fake.reset", Title: "Fake: reset now", When: []string{"tab.claude"}, Plugin: "fake", PluginName: "Fake"},
			{ID: "fake.panel", Title: "Fake: panel", Panel: "fake", Plugin: "fake", PluginName: "Fake"},
		},
		Keys:      []protocol.PluginKey{{Key: "ctrl+shift+y", Command: "fake.reset", When: []string{"float", "tab.claude"}}},
		Panels:    []protocol.PluginPanel{{ID: "fake", Title: "Fake", Width: "48", Plugin: "fake", PluginName: "Fake"}},
		Installed: []protocol.PluginName{{ID: "fake", Name: "Fake"}},
	}
	if !reflect.DeepEqual(first[3].Plugins, want) {
		t.Fatalf("plugins %+v\nwant %+v", first[3].Plugins, want)
	}

	// A plugin that crashes three times: its commands come again, stopped.
	installFakeWith(t, "crashy", nil, []string{"startup"}, map[string]any{"exitAfterInit": true, "exitCode": 3}, fakeContributions("crashy"))
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed"}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	waitPlugin(t, srv, "crashy", plugin.StateStopped)
	c.next("crashy's commands, stopped", func(m protocol.Message) bool {
		if !isPlugins(m) || len(m.Plugins.Commands) != 4 {
			return false
		}
		for _, cmd := range m.Plugins.Commands {
			if cmd.Stopped != (cmd.Plugin == "crashy") {
				return false
			}
		}
		return true
	})
}

// TestPluginsMessageCarriesSpacesListsSettings: the windows' plugins
// message has each plugin's spaces, lists, selections and settings, a key's
// group, a command's space or list, and which commands are a built-in's.
func TestPluginsMessageCarriesSpacesListsSettings(t *testing.T) {
	long := strings.Repeat(" It says where the file is.", 12) // a page wraps it, so none of it goes
	setup(t)
	plugin.RegisterBuiltin(plugin.Builtin{ID: "inner", Manifest: []byte(`schema = 1
id = "inner"
name = "Inner"
version = "0.1.0"
api = 1

[[commands]]
id = "inner.go"
title = "Go"
`)})
	t.Cleanup(func() { plugin.ForgetBuiltin("inner") })
	installFakeWith(t, "fake", nil, nil, map[string]any{}, `
[[commands]]
id = "fake.open"
title = "Notes for this tab"
space = "fake"

[[commands]]
id = "fake.pick"
title = "Notes picker"
list = "fake.picker"

[[commands]]
id = "fake.add"
title = "Add selection"

[[keys]]
key = "prefix 0"
command = "fake.open"
label = "notes"
group = "View"

[[spaces]]
id = "fake"
title = "Notes"
icon = "✎"
command = ["sh", "-c", "sleep 1"]

[[lists]]
id = "fake.picker"
title = "Notes"
empty = "No notes yet"
mark_key = "d"

[[lists.keys]]
key = "d"
label = "delete"
stay = true

[[lists]]
id = "fake.links"
title = "Links"
filter = true
groups = [{ id = "urls", label = "URL\u001b[31ms" }]

[[selections]]
key = "Y"
command = "fake.add"
label = "add to notes"

[[settings]]
key = "record"
title = "Claude's record"
about = "Keeps a record.`+long+`"
type = "bool"
default = true

[[settings]]
key = "hours"
title = "Asks close after"
type = "number"
min = 1
max = 24
default = 4

[[settings]]
key = "model"
title = "Model"
type = "choice"
choices = ["haiku", "sonnet"]
default = "haiku"
`)
	srv, _ := pluginServer(t)

	c := pipeClient(t, srv)
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	got := c.next("the plugins", isPlugins).Plugins
	want := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{
			{ID: "inner.go", Title: "Go", Plugin: "inner", PluginName: "Inner", Builtin: true},
			{ID: "fake.open", Title: "Notes for this tab", Space: "fake", Plugin: "fake", PluginName: "Fake"},
			{ID: "fake.pick", Title: "Notes picker", List: "fake.picker", Plugin: "fake", PluginName: "Fake"},
			{ID: "fake.add", Title: "Add selection", Plugin: "fake", PluginName: "Fake"},
		},
		Keys:   []protocol.PluginKey{{Key: "prefix 0", Command: "fake.open", Group: "View", Label: "notes"}},
		Spaces: []protocol.PluginSpace{{ID: "fake", Title: "Notes", Icon: "✎", Plugin: "fake"}},
		Lists: []protocol.PluginList{{ID: "fake.picker", Title: "Notes", Empty: "No notes yet", MarkKey: "d", Keys: []protocol.PluginListKey{{Key: "d", Label: "delete", Stay: true}}},
			{ID: "fake.links", Title: "Links", Filter: true, Groups: []protocol.PluginListGroup{{ID: "urls", Label: "URLs"}}}},
		Selections: []protocol.PluginSelection{{Key: "Y", Command: "fake.add", Label: "add to notes"}},
		Settings: []protocol.PluginSetting{
			{Plugin: "fake", Key: "record", Title: "Claude's record", About: "Keeps a record." + long, Type: "bool", Default: true},
			{Plugin: "fake", Key: "hours", Title: "Asks close after", Type: "number", Min: 1, Max: 24, Default: float64(4)},
			{Plugin: "fake", Key: "model", Title: "Model", Type: "choice", Choices: []string{"haiku", "sonnet"}, Default: "haiku"},
		},
		Installed: []protocol.PluginName{{ID: "inner", Name: "Inner"}, {ID: "fake", Name: "Fake"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("plugins %+v\nwant %+v", got, want)
	}
}

func TestCommandRuns(t *testing.T) {
	dir := setup(t)
	oldBackoff := plugin.Backoff
	plugin.Backoff = []time.Duration{50 * time.Millisecond, 50 * time.Millisecond}
	t.Cleanup(func() { plugin.Backoff = oldBackoff })
	msgs := installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake"))
	installFakeWith(t, "crashy", nil, []string{"startup"}, map[string]any{"exitAfterInit": true, "exitCode": 3}, fakeContributions("crashy"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	c := windowOn(t, srv, id)
	if st, _ := srv.host.State("fake"); st != plugin.StateIdle {
		t.Fatalf("fake is %q before its command", st)
	}

	c.send(protocol.Message{Type: protocol.TypeCommand, Name: "fake.reset", Tab: id})
	eventually(t, 10*time.Second, "command/run", func() bool { return len(heard(msgs, "command/run")) == 1 })
	if got := heard(msgs, "command/run")[0]; got["command"] != "fake.reset" || got["tab"] != id || got["window"] != "client-1" {
		t.Fatalf("command/run %v", got)
	}
	if got := heard(msgs, "command/run")[0]; got["text"] != nil || got["source"] != nil {
		t.Fatalf("command/run without a selection has text or source: %v", got)
	}
	// A copy mode selection key's command has the selection and where it came from.
	c.send(protocol.Message{Type: protocol.TypeCommand, Name: "fake.reset", Tab: id, Text: "one\ntwo", Source: "go test"})
	eventually(t, 10*time.Second, "command/run", func() bool { return len(heard(msgs, "command/run")) == 2 })
	if got := heard(msgs, "command/run")[1]; got["text"] != "one\ntwo" || got["source"] != "go test" {
		t.Fatalf("command/run with a selection %v", got)
	}
	// A window that waits for the tab that comes of it: the plugin gets the ask.
	c.send(protocol.Message{Type: protocol.TypeCommand, ID: "ask-1", Name: "fake.reset", Tab: id, Text: "why?"})
	eventually(t, 10*time.Second, "command/run", func() bool { return len(heard(msgs, "command/run")) == 3 })
	if got := heard(msgs, "command/run")[2]; got["ask"] != "client-1/ask-1" {
		t.Fatalf("command/run with an ask %v", got)
	}
	// What the user typed in the palette is known as theirs, and a selection isn't.
	c.send(protocol.Message{Type: protocol.TypeCommand, Name: "fake.reset", Tab: id, Text: "picked\u200b", Source: "go test"})
	c.send(protocol.Message{Type: protocol.TypeCommand, Name: "fake.reset", Tab: id, Text: " typed\u200b "})
	eventually(t, 10*time.Second, "command/run", func() bool { return len(heard(msgs, "command/run")) == 5 })
	if got := srv.lastTyped("fake"); !slices.Equal(got, []string{"typed\u200b"}) {
		t.Fatalf("the user's own words are %+q", got)
	}

	waitPlugin(t, srv, "crashy", plugin.StateStopped)
	c.send(protocol.Message{Type: protocol.TypeCommand, Name: "crashy.reset", Tab: id})
	c.next("the stopped line", func(m protocol.Message) bool {
		return m.Type == protocol.TypeInfo && m.Text == "Crashy stopped after 3 crashes: inout plugin doctor crashy"
	})
	c.send(protocol.Message{Type: protocol.TypeCommand, ID: "ask-2", Name: "crashy.reset", Tab: id})
	c.next("that no tab comes", func(m protocol.Message) bool { return m.Type == protocol.TypeError && m.ID == "ask-2" })
}

// panelMessage waits for a panel message for panel name that is open (or
// not) and has a tab, and returns it.
func (c *testClient) panelMessage(name string, open bool) protocol.Message {
	c.t.Helper()
	return c.next(fmt.Sprintf("panel %s open=%v", name, open), func(m protocol.Message) bool {
		return m.Type == protocol.TypePanel && m.Name == name && m.Open == open && (!open || m.Tab != "")
	})
}

// panelTabs is every tab with PanelOf of.
func panelTabs(ts *Tabs, of string) []*Tab {
	var out []*Tab
	for _, tab := range ts.List() {
		if tab.Record.PanelOf == of {
			out = append(out, tab)
		}
	}
	return out
}

func TestPanelOpens(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", []string{"tabs.read"}, nil, map[string]any{}, fakeContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	c := windowOn(t, srv, id)

	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	m := c.panelMessage("fake", true)
	panel := ts.Get(m.Tab)
	if panel == nil || panel.Record.PanelOf != "fake/fake" || panel.Record.Kind != "panel" || panel.Record.InBar() {
		t.Fatalf("the panel's tab %+v", panel)
	}
	c.next("plugins naming the panel's tab", func(m protocol.Message) bool {
		return isPlugins(m) && len(m.Plugins.Panels) == 1 && m.Plugins.Panels[0].Tab == panel.Record.ID
	})
	eventually(t, busy, "panel/opened", func() bool { return len(heard(msgs, "panel/opened")) == 1 })
	if got := heard(msgs, "panel/opened")[0]; got["panel"] != "fake" || got["tab"] != id || got["window"] != "client-1" {
		t.Fatalf("panel/opened %v", got)
	}
	raw, err := callMethod(t, srv, "tabs/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), panel.Record.ID) {
		t.Fatalf("tabs/list has the panel: %s", raw)
	}

	envFile := filepath.Join(paths.PluginData("fake"), "env")
	eventually(t, busy, "the panel's environment", func() bool { _, err := os.Stat(envFile); return err == nil })
	eventually(t, busy, "the panel's environment written", func() bool {
		data, _ := os.ReadFile(envFile)
		env := strings.Split(string(data), "\n")
		return slices.Contains(env, "INOUT_TAB_ID="+panel.Record.ID) && slices.Contains(env, "INOUT_PANEL_ID=fake") &&
			slices.Contains(env, "INOUT_PLUGIN_ID=fake") && slices.Contains(env, "INOUT_PLUGIN_API=1") &&
			slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "INOUT_COLOUR_ACCENT=#") })
	})

	// Focus moves to it, then it closes.
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true, Focus: true})
	eventually(t, busy, "panel/focused", func() bool { return len(heard(msgs, "panel/focused")) == 1 })
	if got := heard(msgs, "panel/focused")[0]; got["panel"] != "fake" || got["focused"] != true || got["window"] != "client-1" {
		t.Fatalf("panel/focused %v", got)
	}
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake"})
	eventually(t, busy, "panel/closed", func() bool { return len(heard(msgs, "panel/closed")) == 1 })
	if got := heard(msgs, "panel/closed")[0]; got["panel"] != "fake" || got["window"] != "client-1" {
		t.Fatalf("panel/closed %v", got)
	}
	if ts.Get(panel.Record.ID) == nil {
		t.Fatal("undocking the panel closed its tab")
	}

	// A second window shares the same tab.
	w2 := windowOn(t, srv, id)
	w2.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	if got := w2.panelMessage("fake", true); got.Tab != panel.Record.ID {
		t.Fatalf("the second window got tab %s, want %s", got.Tab, panel.Record.ID)
	}
	if n := len(panelTabs(ts, "fake/fake")); n != 1 {
		t.Fatalf("%d panel tabs", n)
	}
	eventually(t, busy, "the second panel/opened", func() bool { return len(heard(msgs, "panel/opened")) == 2 })
	if got := heard(msgs, "panel/opened")[1]; got["window"] != "client-2" {
		t.Fatalf("the second panel/opened %v", got)
	}
}

func TestPanelOpenedTwiceAtOnceMakesOneTab(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	a := windowOn(t, srv, tab.Record.ID)
	b := windowOn(t, srv, tab.Record.ID)
	a.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	b.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	if a.panelMessage("fake", true).Tab != b.panelMessage("fake", true).Tab {
		t.Fatal("the windows were given different tabs")
	}
	if n := len(panelTabs(ts, "fake/fake")); n != 1 {
		t.Fatalf("%d panel tabs", n)
	}
}

func TestPanelShowFromPlugin(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, fakeContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	w1 := windowOn(t, srv, tab.Record.ID)
	w2 := windowOn(t, srv, tab.Record.ID)
	w1.typeText(tab.Record.ID, "x") // w1 is the window A last typed in
	eventually(t, 5*time.Second, "w1 to be the last used", func() bool { return srv.lastUsed() != nil && srv.lastUsed().name == "client-1" })
	// w2 reporting a panel's state isn't A typing there.
	w2.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	w2.panelMessage("fake", true)

	if _, err := callAs(t, srv, "fake", "panel/show", map[string]any{"panel": "fake", "focus": true}); err != nil {
		t.Fatal(err)
	}
	w1.next("panel/show", func(m protocol.Message) bool {
		return m.Type == protocol.TypePanel && m.Name == "fake" && m.Open && m.Focus
	})
	w2.none("panel/show", 300*time.Millisecond, func(m protocol.Message) bool { return m.Type == protocol.TypePanel && m.Focus })

	// The window docks it and says so; then the plugin hides it.
	w1.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true, Focus: true})
	w1.panelMessage("fake", true)
	if _, err := callAs(t, srv, "fake", "panel/focus", map[string]any{"panel": "fake", "focused": false}); err != nil {
		t.Fatal(err)
	}
	w1.next("panel/focus", func(m protocol.Message) bool {
		return m.Type == protocol.TypePanel && m.Name == "fake" && m.Open && !m.Focus
	})
	if _, err := callAs(t, srv, "fake", "panel/hide", map[string]any{"panel": "fake"}); err != nil {
		t.Fatal(err)
	}
	w1.next("panel/hide", func(m protocol.Message) bool {
		return m.Type == protocol.TypePanel && m.Name == "fake" && !m.Open
	})
}

func TestPanelExit(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := windowOn(t, srv, tab.Record.ID)
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	panel := c.panelMessage("fake", true).Tab
	waitPlugin(t, srv, "fake", plugin.StateRunning)

	if err := os.WriteFile(filepath.Join(paths.PluginData("fake"), "stop"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if !c.panelMessage("fake", false).Exited {
		t.Error("the window isn't told the program exited")
	}
	c.next("the exit line", func(m protocol.Message) bool {
		return m.Type == protocol.TypeInfo && m.Text == "Fake's panel exited"
	})
	if ts.Get(panel) != nil {
		t.Fatal("the panel's tab is still there")
	}
	eventually(t, 5*time.Second, "panel/closed", func() bool { return len(heard(msgs, "panel/closed")) == 1 })
	if st, _ := srv.host.State("fake"); st != plugin.StateRunning || crashes(t, "fake") != 0 {
		t.Fatalf("the plugin is %q with %d crashes", st, crashes(t, "fake"))
	}
}

func TestRemovingPluginClosesItsPanels(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := windowOn(t, srv, tab.Record.ID)
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	panel := c.panelMessage("fake", true).Tab

	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		t.Fatal(err)
	}
	reg.Remove("fake")
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		t.Fatal(err)
	}
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed"}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	eventually(t, 5*time.Second, "the panel's tab to close", func() bool { return ts.Get(panel) == nil })
	c.panelMessage("fake", false)
}

// The window is told a start it asked for from its plugin showing the panel,
// which a strip that was hidden meanwhile has to tell apart.
func TestStripStartIsNotAShow(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake"))
	ts := newTabs(t)
	srv := newServer(ts, "test")
	t.Cleanup(srv.close)
	srv.loadPlugins()
	go srv.readEvents()
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := windowOn(t, srv, tab.Record.ID)
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	if m := c.panelMessage("fake", true); !m.Started {
		t.Error("the answer to the window's own start isn't marked as one")
	}
	if err := srv.showPanel(nil, "fake", true, false); err != nil {
		t.Fatal(err)
	}
	if m := c.panelMessage("fake", true); m.Started {
		t.Error("the plugin showing it is marked as a start")
	}
}

// A panel that goes before the server has handled the event that added it
// (a busy Mac) is still undocked in its window.
func TestPanelThatGoesAtOnceIsUndocked(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake"))
	ts := newTabs(t)
	srv := newServer(ts, "test")
	t.Cleanup(srv.close)
	srv.loadPlugins()
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := windowOn(t, srv, tab.Record.ID)
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	panel := c.panelMessage("fake", true).Tab
	srv.closePanelTab(panel)
	eventually(t, 30*time.Second, "the panel's tab to close", func() bool { return ts.Get(panel) == nil })
	go srv.readEvents() // only now are the tab's events handled
	if m := c.panelMessage("fake", false); m.Exited {
		t.Error("the window was told the panel's program exited, but the server closed it")
	}
}

// TestPanelSurvivesServerRestart is Review Focus 4 at the server: a panel
// docked and a decoration shown, then the server restarts. The panel's
// program keeps running and the new server lists it as the same panel; the
// plugin starts afresh and its old decoration is gone.
func TestPanelSurvivesServerRestart(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", []string{"tabs.decorate"}, []string{"startup"}, map[string]any{},
		fakeContributions("fake")+badgeSlot)
	first := NewTabs(testSettings)
	srv := newServer(first, "test")
	go srv.readEvents()
	srv.loadPlugins()
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	tab, err := first.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	c := windowOn(t, srv, id)
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	panel := c.panelMessage("fake", true).Tab
	pid, _, _ := first.Get(panel).Term.Info()
	if _, err := callAs(t, srv, "fake", "tab/decorate", map[string]any{"tab": id, "slot": "tab.badge", "text": "#1", "style": "muted"}); err != nil {
		t.Fatal(err)
	}
	c.tabsWith(id, []protocol.Decoration{{Plugin: "fake", Slot: "tab.badge", Text: "#1", Style: "muted"}})

	// What Run does on a restart.
	srv.host.Stop()
	first.DetachAll()
	srv.close()

	second := newTabs(t)
	srv2 := newServer(second, "test")
	t.Cleanup(srv2.close)
	go srv2.readEvents()
	srv2.loadPlugins()
	Start(second, saved(t))
	back := second.Get(panel)
	if back == nil || back.Record.PanelOf != "fake/fake" || back.Record.Kind != "panel" {
		t.Fatalf("the panel after the restart: %+v", back)
	}
	if p, _, _ := back.Term.Info(); p != pid {
		t.Fatalf("the panel's program is %d, was %d", p, pid)
	}
	eventually(t, 10*time.Second, "the plugin to start afresh", func() bool { return len(heard(msgs, "initialize")) == 2 })

	w := pipeClient(t, srv2)
	w.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	w.next("welcome", isType(protocol.TypeWelcome))
	for _, info := range w.next("tabs", isType(protocol.TypeTabs)).Tabs {
		if info.ID == id && len(info.Decorations) != 0 {
			t.Fatalf("the old decoration came back: %+v", info.Decorations)
		}
	}
	if m := w.next("plugins", isType(protocol.TypePlugins)); len(m.Plugins.Panels) != 1 || m.Plugins.Panels[0].Tab != panel {
		t.Fatalf("plugins after the restart %+v, want the panel on tab %s", m.Plugins, panel)
	}
	w.show(id, 80, 24, id)
	w.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	if got := w.panelMessage("fake", true).Tab; got != panel {
		t.Fatalf("docked again on tab %s, want %s", got, panel)
	}
	if n := len(panelTabs(second, "fake/fake")); n != 1 {
		t.Fatalf("%d panel tabs", n)
	}
}

func TestPanelGoneUndocksOnlyItsTab(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := windowOn(t, srv, tab.Record.ID)
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	panel := c.panelMessage("fake", true).Tab

	// An older tab of the same panel going leaves the window docked.
	srv.panelGone("oldpanel")
	c.none("the panel undocked", 300*time.Millisecond, func(m protocol.Message) bool { return m.Type == protocol.TypePanel && !m.Open })
	w := srv.lastUsed()
	srv.mu.Lock()
	st := srv.docked[w]["fake"]
	srv.mu.Unlock()
	if !st.open || st.tab != panel {
		t.Fatalf("the window's panel %+v, want docked on %s", st, panel)
	}
}

func TestPanelDroppedByUpdateCloses(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := windowOn(t, srv, tab.Record.ID)
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	panel := c.panelMessage("fake", true).Tab

	// An update whose manifest has no panel any more.
	installFake(t, "fake", nil, nil, map[string]any{})
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed"}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	eventually(t, 5*time.Second, "the dropped panel's tab to close", func() bool { return ts.Get(panel) == nil })
	c.panelMessage("fake", false)
}

// TestStrayPanelClosedAtStart: a panel brought back with its holder still
// running, whose plugin was removed while no server ran, is closed.
func TestStrayPanelClosedAtStart(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	panel, err := first.OpenPanel("gone/gone", dir, []string{"sleep", "60"}, nil, "Gone")
	if err != nil {
		t.Fatal(err)
	}
	first.DetachAll()

	second := newTabs(t)
	srv := newServer(second, "test")
	t.Cleanup(srv.close)
	go srv.readEvents()
	srv.loadPlugins()
	Start(second, saved(t))
	eventually(t, 5*time.Second, "the stray panel to close", func() bool { return second.Get(panel.Record.ID) == nil })
	eventually(t, 5*time.Second, "its program to stop", func() bool { return !holderRunning(panel.Record.ID) })
}

// topbarSlot declares the window-wide slot, and a command a topbar item may name.
const topbarOnly = "\n[[decorations]]\nslot = \"topbar\"\n"

const topbarSlot = topbarOnly + "\n[[commands]]\nid = \"fake.open\"\ntitle = \"Open\"\n"

// topbarOf is the topbar items in a tabs message.
func topbarOf(m protocol.Message) ([]protocol.Decoration, bool) {
	return m.Topbar, m.Type == protocol.TypeTabs
}

func (c *testClient) topbarWith(want []protocol.Decoration) {
	c.t.Helper()
	c.next(fmt.Sprintf("tabs with top bar %v", want), func(m protocol.Message) bool {
		got, ok := topbarOf(m)
		return ok && reflect.DeepEqual(got, want)
	})
}

func TestDecorateTopbar(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.decorate"}, []string{"startup"}, map[string]any{}, topbarSlot+badgeSlot)
	installFakeWith(t, "other", []string{"tabs.decorate"}, []string{"startup"}, map[string]any{}, topbarOnly)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "other", plugin.StateRunning)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()
	set := func(plugin string, params map[string]any) error {
		t.Helper()
		params["slot"] = "topbar"
		_, err := callAs(t, srv, plugin, "tab/decorate", params)
		return err
	}

	// No tab: the item is window-wide, cut to 8 columns, on one line.
	if err := set("fake", map[string]any{"text": "◆ 2", "style": "needs-you", "command": "fake.open"}); err != nil {
		t.Fatal(err)
	}
	c.topbarWith([]protocol.Decoration{{Plugin: "fake", Slot: "topbar", Text: "◆ 2", Style: "needs-you", Command: "fake.open"}})
	cut := strings.Repeat("🎉", 5000) + "\n\x1b[31mx"
	if err := set("fake", map[string]any{"text": cut, "style": "muted"}); err != nil {
		t.Fatal(err)
	}
	c.topbarWith([]protocol.Decoration{{Plugin: "fake", Slot: "topbar", Text: "🎉🎉🎉🎉", Style: "muted"}})

	// Install order, whatever order they were set in.
	if err := set("other", map[string]any{"text": "B", "style": "done"}); err != nil {
		t.Fatal(err)
	}
	if err := set("fake", map[string]any{"text": "A", "style": "done"}); err != nil {
		t.Fatal(err)
	}
	c.topbarWith([]protocol.Decoration{
		{Plugin: "fake", Slot: "topbar", Text: "A", Style: "done"},
		{Plugin: "other", Slot: "topbar", Text: "B", Style: "done"},
	})

	// A tab's decorations never show up in the top bar, and a top bar item
	// never lands on a tab.
	if _, err := callAs(t, srv, "fake", "tab/decorate", map[string]any{"tab": tab.Record.ID, "slot": "tab.badge", "text": "x", "style": "muted"}); err != nil {
		t.Fatal(err)
	}
	c.next("tabs with the badge on the tab only", func(m protocol.Message) bool {
		got, _ := decorationsOf(m, tab.Record.ID)
		return m.Type == protocol.TypeTabs && len(got) == 1 && got[0].Slot == "tab.badge" && len(m.Topbar) == 2
	})

	// Refused: a tab on a window-wide slot, a slot that isn't declared, a
	// command the plugin doesn't have, a badge with no tab.
	wantCode(t, set("fake", map[string]any{"tab": tab.Record.ID, "text": "x", "style": "muted"}), plugin.CodeBadParams, "")
	wantCode(t, set("fake", map[string]any{"text": "x", "style": "muted", "command": "fake.nope"}), plugin.CodeBadParams, "")
	_, err = callAs(t, srv, "fake", "tab/decorate", map[string]any{"slot": "tab.badge", "text": "x", "style": "muted"})
	wantCode(t, err, plugin.CodeNoSuchThing, "")

	// "" clears; a plugin that stops takes its items with it.
	if err := set("fake", map[string]any{"text": "", "style": ""}); err != nil {
		t.Fatal(err)
	}
	c.topbarWith([]protocol.Decoration{{Plugin: "other", Slot: "topbar", Text: "B", Style: "done"}})
	srv.pluginGone("other")
	c.topbarWith(nil)
}

// TestBuiltinRuns needs the test built-in echo, which is only compiled in
// with -tags inouttest.
func TestBuiltinRuns(t *testing.T) {
	if !plugin.IsBuiltin("echo") {
		t.Skip("run with -tags inouttest")
	}
	setup(t)
	srv, _ := pluginServer(t)
	// Running means it answered initialize, through inout builtin echo.
	waitPlugin(t, srv, "echo", plugin.StateRunning)
	p := srv.host.Catalogue().Find("echo")
	if p == nil || !p.Builtin {
		t.Fatalf("echo not in the catalogue as a built-in: %+v", p)
	}
}

// TestPluginsChangedReadsTheKeysSettingAgain: a key InOut no longer uses,
// because the settings moved its action off it after the server started, is
// a plugin's once plugins-changed comes.
func TestPluginsChangedReadsTheKeysSettingAgain(t *testing.T) {
	setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, `
[[commands]]
id = "fake.go"
title = "Fake: go"

[[keys]]
key = "ctrl+shift+g"
command = "fake.go"
`)
	srv, _ := pluginServer(t)
	hasKey := func() bool {
		p := srv.host.Catalogue().Find("fake")
		return p != nil && len(p.Keys) == 1
	}
	if hasKey() {
		t.Fatal("the plugin has ctrl+shift+g while it is InOut's")
	}
	if err := os.WriteFile(paths.Settings(), []byte(`{"keys": {"go-to-needs-you": "ctrl+shift+o"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed"}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	if !hasKey() {
		t.Fatalf("after plugins-changed the plugin keeps %+v", srv.host.Catalogue().Find("fake"))
	}
}

// TestNotificationsAreLimited: toast/show, tab/flag and popup/show share one
// allowance per plugin, 10 at once and then 5 a second. Past it a call is
// refused, so a flood never pushes A's older notifications out of the
// history. Text is cut before it is kept or sent.
func TestNotificationsAreLimited(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"ui.notify", "ui.popup"}, []string{"startup"}, map[string]any{})
	installFake(t, "other", []string{"ui.notify"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "other", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)

	srv.record(protocol.NotifyLook, x, "an older note A hasn't read", "")
	ok, refused := 0, 0
	for i := range historyKept + 100 {
		_, err := callAs(t, srv, "fake", "toast/show", map[string]any{"text": fmt.Sprintf("flood %d", i)})
		if err == nil {
			ok++
			continue
		}
		wantCode(t, err, plugin.CodeRefused, "too many notifications")
		refused++
	}
	if ok < 10 || ok > 12 {
		t.Errorf("%d toasts taken from a flood, want about 10", ok)
	}
	list := srv.history.list()
	if !slices.ContainsFunc(list, func(n protocol.Notification) bool { return n.Text == "an older note A hasn't read" }) {
		t.Errorf("the flood pushed the older note out of the history (%d entries)", len(list))
	}
	// The allowance is shared by the three methods, and is the plugin's own.
	_, err := callAs(t, srv, "fake", "tab/flag", map[string]any{"tab": x, "text": "look"})
	wantCode(t, err, plugin.CodeRefused, "too many notifications")
	_, err = callAs(t, srv, "fake", "popup/show", map[string]any{"tab": x, "title": "t", "choices": []map[string]string{{"key": "y", "label": "Yes"}}})
	wantCode(t, err, plugin.CodeRefused, "too many notifications")
	if _, err := callAs(t, srv, "other", "toast/show", map[string]any{"text": "mine"}); err != nil {
		t.Errorf("another plugin was held back by fake's flood: %v", err)
	}
	// It comes back at 5 a second.
	time.Sleep(450 * time.Millisecond)
	if _, err := callAs(t, srv, "fake", "toast/show", map[string]any{"text": "later"}); err != nil {
		t.Errorf("after a wait: %v", err)
	}
}

func TestNotificationTextIsCut(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"ui.notify", "ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	onY := windowOn(t, srv, y)
	onX := windowOn(t, srv, x)

	long := strings.Repeat("é", 300)
	if _, err := callAs(t, srv, "fake", "toast/show", map[string]any{"text": long}); err != nil {
		t.Fatal(err)
	}
	if m := onY.next("the toast", isType(protocol.TypeToast)); utf8.RuneCountInString(m.Text) != 200 {
		t.Errorf("toast of %d characters, want 200", utf8.RuneCountInString(m.Text))
	}
	if n := srv.history.list()[0]; n.Kind != protocol.NotifyPlugin || utf8.RuneCountInString(n.Text) != 200 {
		t.Errorf("history kept %d characters, want 200", utf8.RuneCountInString(n.Text))
	}
	if _, err := callAs(t, srv, "fake", "tab/flag", map[string]any{"tab": x, "text": long}); err != nil {
		t.Fatal(err)
	}
	if m := onX.next("the note", isType(protocol.TypeNote)); utf8.RuneCountInString(m.Text) != 200 {
		t.Errorf("flag of %d characters, want 200", utf8.RuneCountInString(m.Text))
	}

	choices := func(n int) []map[string]string {
		var out []map[string]string
		for i := range n {
			out = append(out, map[string]string{"key": strconv.Itoa(i + 1), "label": "x"})
		}
		return out
	}
	if _, err := callAs(t, srv, "fake", "popup/show", map[string]any{"tab": x, "title": strings.Repeat("t", 100),
		"body": strings.Repeat("b", 3000), "choices": choices(9)}); err != nil {
		t.Fatal(err)
	}
	m := onX.next("the popup", isType(protocol.TypePopup))
	title, body := utf8.RuneCountInString(m.Name), utf8.RuneCountInString(m.Text)
	if title != 80 || body != 2000 || len(m.Choices) != 9 {
		t.Errorf("popup title %d, body %d, choices %d; want 80, 2000, 9", title, body, len(m.Choices))
	}
	_, err := callAs(t, srv, "fake", "popup/show", map[string]any{"tab": x, "title": "t", "choices": choices(10)})
	wantCode(t, err, plugin.CodeBadParams, "a popup has at most 9 choices")
}

// TestToastNeedsTheProcessRunning: as for the other methods, a toast from a
// plugin that isn't running is refused.
func TestToastNeedsTheProcessRunning(t *testing.T) {
	setup(t)
	installFake(t, "fake", []string{"ui.notify"}, nil, map[string]any{})
	srv, _ := pluginServer(t)
	_, err := callAs(t, srv, "fake", "toast/show", map[string]any{"text": "hello"})
	wantCode(t, err, plugin.CodeRefused, "plugin fake isn't running")
	if len(srv.history.list()) != 0 {
		t.Error("a refused toast was kept")
	}
}

// giveInstructions makes installed plugin id ship text as its instructions
// file. Call it before the server loads the plugins.
func giveInstructions(t *testing.T, id, text string) {
	t.Helper()
	dir := paths.PluginDir(id)
	file := filepath.Join(dir, plugin.ManifestFile)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(data), "\n[run]\n", "instructions = \"rules.md\"\n\n[run]\n", 1)
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rules.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPluginInstructions(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", nil, nil, map[string]any{})
	giveInstructions(t, "fake", "Ask before you add.")
	installFake(t, "plain", nil, nil, map[string]any{})
	srv, ts := pluginServer(t)
	c, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	data, fail := rawCall(t, srv, "plugin-instructions", c.Record.ID, nil)
	if fail != "" {
		t.Fatalf("plugin-instructions: %s", fail)
	}
	if want, _ := json.Marshal(map[string]string{"text": looseEndsNote + "\n\n## Fake\n\nAsk before you add."}); string(data) != string(want) {
		t.Errorf("plugin-instructions gave %s, want %s", data, want)
	}

	// A Claude InOut started is given them by its SessionStart hook, so once is
	// enough, but only when that hook is there.
	file := filepath.Join(t.TempDir(), "settings.json")
	t.Setenv("CLAUDE_SETTINGS_FILE", file)
	cl, err := ts.New("claude", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(id string) string {
		t.Helper()
		data, fail := rawCall(t, srv, "plugin-instructions", id, nil)
		if fail != "" {
			t.Fatalf("plugin-instructions: %s", fail)
		}
		return string(data)
	}
	if got := ask(cl.Record.ID); !strings.Contains(got, "Ask before you add.") {
		t.Errorf("with no hook, a Claude tab got %s", got)
	}
	if _, err := claudewire.UpdateSettings(file, `"/opt/x/inout" hook`, false, false); err != nil {
		t.Fatal(err)
	}
	if got := ask(cl.Record.ID); got != `{"text":""}` {
		t.Errorf("with the hook, a Claude tab got %s", got)
	}
	if got := ask(c.Record.ID); !strings.Contains(got, "Ask before you add.") {
		t.Errorf("with the hook, a shell tab got %s", got)
	}
}

// perWindowContributions is fakeContributions(id) with its panel run once
// per window.
func perWindowContributions(id string) string {
	return strings.Replace(fakeContributions(id), "width = \"48\"\n", "width = \"48\"\nperWindow = true\n", 1)
}

func TestSplitPanelOf(t *testing.T) {
	for _, c := range []struct{ of, plugin, panel, window string }{
		{"a/b", "a", "b", ""},
		{"a/b@client-3", "a", "b", "client-3"},
	} {
		if p, pn, w := splitPanelOf(c.of); p != c.plugin || pn != c.panel || w != c.window {
			t.Errorf("splitPanelOf(%q) = %q, %q, %q", c.of, p, pn, w)
		}
		if got := panelOf(c.plugin, c.panel, c.window); got != c.of {
			t.Errorf("panelOf(%q, %q, %q) = %q", c.plugin, c.panel, c.window, got)
		}
	}
}

func TestPerWindowPanelTwoWindows(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", nil, nil, map[string]any{}, perWindowContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	a := windowOn(t, srv, tab.Record.ID)
	b := windowOn(t, srv, tab.Record.ID)
	a.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	b.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	tabA, tabB := ts.Get(a.panelMessage("fake", true).Tab), ts.Get(b.panelMessage("fake", true).Tab)
	if tabA == nil || tabB == nil || tabA.Record.ID == tabB.Record.ID {
		t.Fatalf("the windows' panel tabs %+v and %+v", tabA, tabB)
	}
	for _, c := range []struct {
		tab    *Tab
		window string
	}{{tabA, "client-1"}, {tabB, "client-2"}} {
		if c.tab.Record.PanelOf != "fake/fake@"+c.window || c.tab.Record.Kind != "panel" {
			t.Errorf("%s's panel tab %+v", c.window, c.tab.Record)
		}
		if !slices.Contains(c.tab.Record.Env, "INOUT_PANEL_WINDOW="+c.window) || !slices.Contains(c.tab.Record.Env, "INOUT_PANEL_ID=fake") {
			t.Errorf("%s's panel env %v", c.window, c.tab.Record.Env)
		}
	}
	if len(panelTabs(ts, "fake/fake")) != 0 {
		t.Fatal("a shared tab was started too")
	}

	// Docking it again in the same window keeps its tab.
	a.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true, Focus: true})
	eventually(t, 5*time.Second, "panel/focused", func() bool { return len(heard(msgs, "panel/focused")) == 1 })
	if n := len(panelTabs(ts, "fake/fake@client-1")); n != 1 {
		t.Fatalf("%d panel tabs for client-1", n)
	}

	// Undocking it in one window closes that window's tab only.
	a.send(protocol.Message{Type: protocol.TypePanel, Name: "fake"})
	eventually(t, 5*time.Second, "client-1's panel tab to close", func() bool { return ts.Get(tabA.Record.ID) == nil })
	a.none("the exit line", 300*time.Millisecond, func(m protocol.Message) bool { return m.Type == protocol.TypeInfo })
	if ts.Get(tabB.Record.ID) == nil {
		t.Fatal("client-2's panel tab closed too")
	}
	b.none("client-2's panel undocked", 300*time.Millisecond, func(m protocol.Message) bool { return m.Type == protocol.TypePanel && !m.Open })

	// Docking it again starts a new one.
	a.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	if again := a.panelMessage("fake", true).Tab; again == tabA.Record.ID || ts.Get(again) == nil {
		t.Fatalf("docked again on %s", again)
	}
}

func TestPerWindowPanelClosesWithWindow(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", nil, nil, map[string]any{}, perWindowContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	a := windowOn(t, srv, tab.Record.ID)
	b := windowOn(t, srv, tab.Record.ID)
	a.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	b.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	tabA, tabB := a.panelMessage("fake", true).Tab, b.panelMessage("fake", true).Tab
	waitPlugin(t, srv, "fake", plugin.StateRunning)

	a.conn.Close()
	eventually(t, 5*time.Second, "client-1's panel tab to close", func() bool { return ts.Get(tabA) == nil })
	eventually(t, 5*time.Second, "its program to stop", func() bool { return !holderRunning(tabA) })
	eventually(t, 5*time.Second, "panel/closed", func() bool { return len(heard(msgs, "panel/closed")) == 1 })
	if got := heard(msgs, "panel/closed")[0]; got["window"] != "client-1" {
		t.Fatalf("panel/closed %v", got)
	}
	if ts.Get(tabB) == nil {
		t.Fatal("client-2's panel tab closed too")
	}
	b.none("client-2's panel undocked", 300*time.Millisecond, func(m protocol.Message) bool { return m.Type == protocol.TypePanel && !m.Open })
}

// TestStrayPerWindowPanelsClose: closeStrayPanels closes a per-window
// panel tab whose window isn't open, and one whose perWindow no longer
// matches the manifest, and leaves an open window's own tab running.
func TestStrayPerWindowPanelsClose(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, perWindowContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := windowOn(t, srv, tab.Record.ID)
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	own := c.panelMessage("fake", true).Tab

	noWindow, err := ts.OpenPanel("fake/fake@client-9", dir, []string{"sleep", "60"}, nil, "Fake")
	if err != nil {
		t.Fatal(err)
	}
	flipped, err := ts.OpenPanel("fake/fake", dir, []string{"sleep", "60"}, nil, "Fake")
	if err != nil {
		t.Fatal(err)
	}
	srv.closeStrayPanels()
	eventually(t, 5*time.Second, "the panel tab with no window to close", func() bool { return ts.Get(noWindow.Record.ID) == nil })
	eventually(t, 5*time.Second, "the shared tab of a per-window panel to close", func() bool { return ts.Get(flipped.Record.ID) == nil })
	if ts.Get(own) == nil {
		t.Fatal("the open window's own panel tab closed")
	}
	c.none("the window's panel undocked", 300*time.Millisecond, func(m protocol.Message) bool { return m.Type == protocol.TypePanel && !m.Open })
}

// A per-window panel still running another program than its plugin's, as after
// the plugin has become a built-in, is closed though its window is open. One
// that windows share is left until its program next starts.
func TestAPanelRunningAnotherProgramCloses(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, perWindowContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := windowOn(t, srv, tab.Record.ID)
	window := srv.clientsNow()[0].name
	old, err := ts.OpenPanel("fake/fake@"+window, dir, []string{"sleep", "59"}, nil, "Fake")
	if err != nil {
		t.Fatal(err)
	}
	srv.closeStrayPanels()
	eventually(t, 5*time.Second, "the panel running the old program to close", func() bool { return ts.Get(old.Record.ID) == nil })
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	own := c.panelMessage("fake", true).Tab
	srv.closeStrayPanels()
	time.Sleep(300 * time.Millisecond)
	if ts.Get(own) == nil {
		t.Error("the one running the plugin's own program closed")
	}
}

// A window that had a panel with the last server says which tab it was in, and
// the new program is told, so it can go on from there. Anything that isn't a tab's id
// isn't passed on.
func TestAPanelIsToldTheTabItHadBefore(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, perWindowContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for before, want := range map[string]string{"0123456789abcdef": "0123456789abcdef", "../../elsewhere": "", "": ""} {
		c := windowOn(t, srv, tab.Record.ID)
		c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true, Before: before})
		got, env := "", ts.Get(c.panelMessage("fake", true).Tab).Record.Env
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "INOUT_PANEL_BEFORE="); ok {
				got = v
			}
		}
		if got != want {
			t.Errorf("before %q: the program was told %q, want %q", before, got, want)
		}
	}
}

// A window can be given the name another had with the last server. Its panel is then a
// new one, and not the other's.
func TestAPanelLeftUnderTheWindowsNameIsntGivenToIt(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, perWindowContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := windowOn(t, srv, tab.Record.ID)
	p, pn, ok := srv.host.Catalogue().Panel("fake")
	if !ok {
		t.Fatal("no panel")
	}
	left, err := ts.OpenPanel("fake/fake@"+srv.clientsNow()[0].name, dir, p.Manifest.Argv(pn.Command), nil, "Fake")
	if err != nil {
		t.Fatal(err)
	}
	c.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true, Before: "0123456789abcdef"})
	if got := c.panelMessage("fake", true).Tab; got == left.Record.ID {
		t.Error("the window was given the panel another window had")
	}
	eventually(t, 5*time.Second, "the one left to close", func() bool { return ts.Get(left.Record.ID) == nil })
}

// TestSharedPanelUnchanged: a panel without perWindow still runs once,
// shared by every window, and stays when a window closes.
func TestSharedPanelUnchanged(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake"))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	a := windowOn(t, srv, tab.Record.ID)
	b := windowOn(t, srv, tab.Record.ID)
	a.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	b.send(protocol.Message{Type: protocol.TypePanel, Name: "fake", Open: true})
	panel := a.panelMessage("fake", true).Tab
	if b.panelMessage("fake", true).Tab != panel {
		t.Fatal("the windows were given different tabs")
	}
	if p := ts.Get(panel); p == nil || p.Record.PanelOf != "fake/fake" || slices.ContainsFunc(p.Record.Env, func(kv string) bool {
		return strings.HasPrefix(kv, "INOUT_PANEL_WINDOW=")
	}) {
		t.Fatalf("the shared panel's tab %+v", p)
	}
	a.conn.Close()
	b.none("the panel undocked", 500*time.Millisecond, func(m protocol.Message) bool { return m.Type == protocol.TypePanel && !m.Open })
	if ts.Get(panel) == nil {
		t.Fatal("a window closing closed the shared panel")
	}
}

// tab/open with resume starts a Claude tab as `claude --resume <session>`,
// and refuses a resume that isn't a plain session id, or isn't for a
// Claude tab.
func TestPluginTabOpenResumesClaude(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.write"}, []string{"startup"}, nil, sidePanel)
	srv, ts := pluginServer(t)
	exactClaude(t, dir)

	session := "3f2a9c1e-7b4d-4e8a-9f00-1234abcd5678"
	out, err := callMethod(t, srv, "tab/open", map[string]any{"kind": "claude", "cwd": dir, "resume": session, "group": "work"})
	if err != nil {
		t.Fatal(err)
	}
	var opened struct {
		Tab string `json:"tab"`
	}
	if err := json.Unmarshal(out, &opened); err != nil || opened.Tab == "" {
		t.Fatalf("tab/open %s %v", out, err)
	}
	rec := ts.Get(opened.Tab).Record
	if rec.Kind != "claude" || rec.ClaudeSession != session || rec.Group != "work" {
		t.Fatalf("the opened tab %+v", rec)
	}
	var got []string
	eventually(t, 10*time.Second, "the fake claude's arguments", func() bool {
		b, err := os.ReadFile(filepath.Join(dir, "args-"+opened.Tab))
		if err != nil {
			return false
		}
		got = strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
		return true
	})
	if want := []string{"--resume", session}; !slices.Equal(got, want) {
		t.Fatalf("claude got %q, want %q", got, want)
	}

	for _, bad := range []string{"--dangerously-skip-permissions", "abc def", "abc;rm", "a/b", "x\n"} {
		_, err = callMethod(t, srv, "tab/open", map[string]any{"kind": "claude", "resume": bad})
		wantCode(t, err, plugin.CodeBadParams, "")
	}
	_, err = callMethod(t, srv, "tab/open", map[string]any{"kind": "shell", "resume": session})
	wantCode(t, err, plugin.CodeBadParams, "")
}

// settings-changed tells each running plugin whose plugins.<id> changed
// its whole object again with settings/changed, and no one else; a plugin
// started after it gets the new object in initialize.
func TestPluginToldSettingsChanged(t *testing.T) {
	dir := setup(t)
	file := filepath.Join(dir, "settings.json")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"shell": "/bin/sh", "plugins": {"fake": {"askHours": 4}, "calm": {"on": true}, "late": {"n": 1}}}`)
	msgs := installFake(t, "fake", nil, []string{"startup"}, map[string]any{})
	calm := installFake(t, "calm", nil, []string{"startup"}, map[string]any{})
	late := installFake(t, "late", []string{"tabs.read"}, []string{"event:tab/opened"}, map[string]any{})
	set, err := settings.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	ts := NewTabs(set)
	ts.claudeHome = t.TempDir()
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "test", withSettingsFile(file))
	t.Cleanup(srv.close)
	go srv.readEvents()
	srv.loadPlugins()
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "calm", plugin.StateRunning)
	c := pipeClient(t, srv)
	c.hello()

	write(`{"shell": "/bin/sh", "plugins": {"fake": {"askHours": 6, "record": false}, "calm": {"on": true}, "late": {"n": 2}}}`)
	c.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	eventually(t, 10*time.Second, "settings/changed", func() bool { return len(heard(msgs, "settings/changed")) == 1 })
	got, _ := json.Marshal(heard(msgs, "settings/changed")[0])
	if string(got) != `{"settings":{"askHours":6,"record":false}}` {
		t.Fatalf("settings/changed %s", got)
	}

	// The same file again changes nothing, so nothing is sent.
	c.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	c.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: "after"})
	c.next("the reply after", isType(protocol.TypeClosedTabs))
	time.Sleep(200 * time.Millisecond)
	if n := len(heard(msgs, "settings/changed")); n != 1 {
		t.Errorf("fake told %d times", n)
	}
	if n := len(heard(calm, "settings/changed")); n != 0 {
		t.Errorf("calm, whose settings didn't change, was told %d times", n)
	}

	if _, err := ts.New("shell", dir, "", nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "late to start", func() bool { return len(heard(late, "initialize")) == 1 })
	if s, _ := json.Marshal(heard(late, "initialize")[0]["settings"]); string(s) != `{"n":2}` {
		t.Errorf("late started with %s", s)
	}
	if n := len(heard(late, "settings/changed")); n != 0 {
		t.Errorf("late, not running then, was told %d times", n)
	}
}

// Every running plugin is told when token use changes, whatever else it hears,
// and one started later has it from the start.
func TestPluginsAreToldTokenUse(t *testing.T) {
	dir := setup(t)
	file := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(file, []byte(`{"shell": "/bin/sh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs := installFake(t, "fake", nil, []string{"startup"}, map[string]any{})
	late := installFake(t, "late", []string{"tabs.read"}, []string{"event:tab/opened"}, map[string]any{})
	set, err := settings.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	ts := NewTabs(set)
	ts.claudeHome = t.TempDir()
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "test", withSettingsFile(file))
	t.Cleanup(srv.close)
	go srv.readEvents()
	srv.loadPlugins()
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	c := pipeClient(t, srv)
	c.hello()
	if got := heard(msgs, "initialize")[0]["tokenUse"]; got != "high" {
		t.Fatalf("it started with %v", got)
	}
	if err := os.WriteFile(file, []byte(`{"shell": "/bin/sh", "tokenUse": "low"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	eventually(t, 10*time.Second, "tokenUse/changed", func() bool { return len(heard(msgs, "tokenUse/changed")) == 1 })
	if got := heard(msgs, "tokenUse/changed")[0]["tokenUse"]; got != "low" {
		t.Fatalf("told %v", got)
	}
	if srv.spend.Level() != spend.Low {
		t.Error("the server's own is still high")
	}
	if _, err := ts.New("shell", dir, "", nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "late to start", func() bool { return len(heard(late, "initialize")) == 1 })
	if got := heard(late, "initialize")[0]["tokenUse"]; got != "low" {
		t.Errorf("late started with %v", got)
	}
}

// callGranted is callMethod from plugin id holding granted.
func callGranted(t *testing.T, srv *Server, id string, granted []string, method string, params any) (json.RawMessage, error) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	fn := srv.pluginMethods[method]
	if fn == nil {
		t.Fatalf("no method %s", method)
	}
	out, err := fn(plugin.Caller{Plugin: id, Granted: granted}, raw)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return b, nil
}

// openedTab reads the tab id from tab/open's answer.
func openedTab(t *testing.T) func(json.RawMessage, error) string {
	return func(out json.RawMessage, err error) string {
		t.Helper()
		var opened struct {
			Tab string `json:"tab"`
		}
		if err != nil || json.Unmarshal(out, &opened) != nil || opened.Tab == "" {
			t.Fatalf("tab/open %s %v", out, err)
		}
		return opened.Tab
	}
}

// pluginClaudeArgs waits for the fake claude in tab id to write its arguments.
func pluginClaudeArgs(t *testing.T, dir, id string) []string {
	t.Helper()
	var got []string
	eventually(t, 10*time.Second, "the fake claude's arguments", func() bool {
		b, err := os.ReadFile(filepath.Join(dir, "args-"+id))
		if err != nil {
			return false
		}
		got = strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
		return true
	})
	return got
}

// tab/open's claude options go on the command line before the prompt, a
// new session's and a resumed one's alike.
func TestTabOpenClaudeArgs(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.write"}, []string{"startup"}, nil, sidePanel)
	srv, ts := pluginServer(t)
	exactClaude(t, dir)

	opts := map[string]any{"appendSystemPrompt": "Answer briefly.\nNo tools.", "addDirs": []string{dir + "/notes", "/tmp"}, "model": "claude-sonnet-4.5"}
	id := openedTab(t)(callMethod(t, srv, "tab/open", map[string]any{"kind": "claude", "cwd": dir, "prompt": "what's left?", "claude": opts}))
	session := ts.Get(id).Record.ClaudeSession
	want := []string{"--session-id", session, "--append-system-prompt=Answer briefly.\nNo tools.", "--add-dir", dir + "/notes", "--add-dir", "/tmp",
		"--model", "claude-sonnet-4.5", "--", "what's left?"}
	if got := pluginClaudeArgs(t, dir, id); !slices.Equal(got, want) {
		t.Fatalf("claude got %q, want %q", got, want)
	}

	// A system prompt starting with - is still one item, never an option.
	id = openedTab(t)(callMethod(t, srv, "tab/open", map[string]any{"kind": "claude", "cwd": dir, "claude": map[string]any{"appendSystemPrompt": "--dangerously-skip-permissions"}}))
	session = ts.Get(id).Record.ClaudeSession
	if got, want := pluginClaudeArgs(t, dir, id), []string{"--session-id", session, "--append-system-prompt=--dangerously-skip-permissions"}; !slices.Equal(got, want) {
		t.Fatalf("claude got %q, want %q", got, want)
	}

	resume := "3f2a9c1e-7b4d-4e8a-9f00-1234abcd5678"
	id = openedTab(t)(callMethod(t, srv, "tab/open", map[string]any{"kind": "claude", "cwd": dir, "resume": resume, "claude": map[string]any{"model": "opus"}}))
	if got, want := pluginClaudeArgs(t, dir, id), []string{"--resume", resume, "--model", "opus"}; !slices.Equal(got, want) {
		t.Fatalf("resumed claude got %q, want %q", got, want)
	}

	for _, bad := range []string{"-x", "a b", "x;y", "a/b", "opus\n", "--dangerously-skip-permissions"} {
		_, err := callMethod(t, srv, "tab/open", map[string]any{"kind": "claude", "claude": map[string]any{"model": bad}})
		wantCode(t, err, plugin.CodeBadParams, "")
	}
	_, err := callMethod(t, srv, "tab/open", map[string]any{"kind": "shell", "claude": map[string]any{"model": "opus"}})
	wantCode(t, err, plugin.CodeBadParams, "")
}

func TestTabOpenClaudeRefusesRelativeDir(t *testing.T) {
	setup(t)
	installFakeWith(t, "fake", []string{"tabs.write"}, []string{"startup"}, nil, sidePanel)
	srv, ts := pluginServer(t)
	for _, dir := range []string{"notes", "./notes", "", "~/notes"} {
		_, err := callMethod(t, srv, "tab/open", map[string]any{"kind": "claude", "claude": map[string]any{"addDirs": []string{"/tmp", dir}}})
		wantCode(t, err, plugin.CodeBadParams, "")
	}
	if n := len(ts.List()); n != 0 {
		t.Fatalf("%d tabs opened", n)
	}
}

// tab/goto moves the window A last used, as inout goto does.
func TestTabGoto(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.write"}, []string{"startup"}, nil, sidePanel)
	srv, ts := pluginServer(t)
	a, b, _ := threeTabs(t, ts, dir)

	_, err := callMethod(t, srv, "tab/goto", map[string]any{"tab": b})
	wantCode(t, err, plugin.CodeRefused, "no InOut window is open")

	w := windowOn(t, srv, a)
	if _, err := callMethod(t, srv, "tab/goto", map[string]any{"tab": b}); err != nil {
		t.Fatal(err)
	}
	w.next("the window going to b", func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && m.Tab == b && m.Focused == b
	})

	float, err := ownedShell(ts, a, dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = callMethod(t, srv, "tab/goto", map[string]any{"tab": float.Record.ID})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
	_, err = callMethod(t, srv, "tab/goto", map[string]any{"tab": "nope"})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
}

// tab/notes is notes_path's file, made and given a note id if need be.
func TestTabNotesMakesFile(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.read"}, []string{"startup"}, nil, sidePanel)
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "fixing the build", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	out, err := callMethod(t, srv, "tab/notes", map[string]any{"tab": id})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	note := ts.Get(id).Record.NoteID
	if want := filepath.Join(paths.Notes(dir), note+".md"); note == "" || got.Path != want {
		t.Fatalf("path %q, want %q", got.Path, want)
	}
	if b, err := os.ReadFile(got.Path); err != nil || string(b) != "# fixing the build\n" {
		t.Fatalf("the file %q %v", b, err)
	}
	// Asked again it's the same file, untouched.
	if again, err := callMethod(t, srv, "tab/notes", map[string]any{"tab": id}); err != nil || string(again) != string(out) {
		t.Fatalf("again %s %v", again, err)
	}
	_, err = callMethod(t, srv, "tab/notes", map[string]any{"tab": "nope"})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
}

// A tab's repo can be known by a link to it, or by the folder itself (on a Mac
// /tmp is a link): it's one repo, so only one of its tabs has a note.
func TestANoteMovesBetweenTabsOfARepoWithTwoPaths(t *testing.T) {
	dir := setup(t)
	_, ts := pluginServer(t)
	a, b, c := threeTabs(t, ts, dir)
	repo, other := t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	for id, path := range map[string]string{a: repo, b: link, c: other} {
		eventually(t, 5*time.Second, "the tab's own repo to be known", func() bool {
			ts.mu.Lock()
			defer ts.mu.Unlock()
			e := ts.tabs[id]
			if e.repoBusy {
				return false
			}
			e.repoBusy, e.tab.Record.Repo = true, path // so it isn't worked out again
			return true
		})
	}
	const note = "20261205-ab12"
	ts.attachNote(c, note)
	for _, to := range [][2]string{{a, b}, {b, a}, {a, b}} {
		ts.attachNote(to[0], note)
		if has, had := ts.Get(to[0]).Record.NoteID, ts.Get(to[1]).Record.NoteID; has != note || had != "" {
			t.Fatalf("given to one path: it has %q, and the other still has %q", has, had)
		}
	}
	if got := ts.Get(c).Record.NoteID; got != note {
		t.Fatalf("another repo's tab lost its own note: %q", got)
	}
}

// tab/update's note attaches a note, taking it off any tab that had it.
func TestTabUpdateNoteMovesIt(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.write"}, []string{"startup"}, nil, sidePanel)
	srv, ts := pluginServer(t)
	a, b, _ := threeTabs(t, ts, dir)
	note := func(id string) string { return ts.Get(id).Record.NoteID }

	if _, err := callMethod(t, srv, "tab/update", map[string]any{"tab": a, "note": "20261205-ab12"}); err != nil {
		t.Fatal(err)
	}
	if note(a) != "20261205-ab12" {
		t.Fatalf("a's note %q", note(a))
	}
	if _, err := callMethod(t, srv, "tab/update", map[string]any{"tab": b, "note": "20261205-ab12"}); err != nil {
		t.Fatal(err)
	}
	if note(a) != "" || note(b) != "20261205-ab12" {
		t.Fatalf("after moving: a %q, b %q", note(a), note(b))
	}
	if _, err := callMethod(t, srv, "tab/update", map[string]any{"tab": b, "note": ""}); err != nil {
		t.Fatal(err)
	}
	if note(b) != "" {
		t.Fatalf("b kept %q", note(b))
	}
	for _, bad := range []string{"x", "2026120-ab12", "20261205-AB12", "20261205-ab1", "../20261205-ab12", "20261205-ab12\n"} {
		_, err := callMethod(t, srv, "tab/update", map[string]any{"tab": a, "note": bad})
		wantCode(t, err, plugin.CodeBadParams, "")
	}
	if note(a) != "" {
		t.Fatalf("a bad note was kept: %q", note(a))
	}

	// Many tabs asking for one note at once: one ends up with it.
	var many []string
	for range 8 {
		tab, err := ts.New("shell", dir, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		many = append(many, tab.Record.ID)
	}
	var wg sync.WaitGroup
	for _, id := range many {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := callMethod(t, srv, "tab/update", map[string]any{"tab": id, "note": "20261205-race"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	holders := 0
	for _, tab := range ts.List() {
		if tab.Record.NoteID == "20261205-race" {
			holders++
		}
	}
	if holders != 1 {
		t.Fatalf("%d tabs have the note", holders)
	}

	// Ids are only unique within one repo's notes folder: a tab in another
	// repo with the same id keeps its own note.
	elsewhere := t.TempDir()
	c, err := ts.New("shell", elsewhere, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ts.update(c.Record.ID, func(r *store.TabRecord) bool { r.Repo, r.NoteID = elsewhere, "20261205-same"; return true })
	ts.update(a, func(r *store.TabRecord) bool { r.Repo = dir; return true })
	if _, err := callMethod(t, srv, "tab/update", map[string]any{"tab": a, "note": "20261205-same"}); err != nil {
		t.Fatal(err)
	}
	if note(a) != "20261205-same" || note(c.Record.ID) != "20261205-same" {
		t.Fatalf("a note in another repo was taken: a %q, c %q", note(a), note(c.Record.ID))
	}
}

// A plugin's program can miss its first change of size, coming just as it
// starts, so it's told its size again. What the user opened isn't.
func TestAPluginsTabIsToldItsSizeAgain(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.write"}, []string{"startup"}, nil, sidePanel)
	srv, ts := pluginServer(t)
	argv := []string{"sh", "-c", `trap 'n=$((n+1)); echo told $n: $(stty size)' WINCH; echo "ready [$INOUT_HOLDER_SIZE_AGAIN]"; while :; do sleep 0.05; done`}
	plugins := openedTab(t)(callMethod(t, srv, "tab/open", map[string]any{"kind": "command", "cwd": dir, "argv": argv}))
	own, err := ts.New("command", dir, "", argv)
	if err != nil {
		t.Fatal(err)
	}
	shows := func(id, text string) func() bool {
		return func() bool { return strings.Contains(lastLines(ts.Get(id).Term, 10), text) }
	}
	for _, id := range []string{plugins, own.Record.ID} {
		eventually(t, 10*time.Second, "the program", shows(id, "ready []"))
		srv.resize(id, 68, 20, nil)
		eventually(t, 10*time.Second, "the program told", shows(id, "told 1: 20 68"))
	}
	eventually(t, 10*time.Second, "the plugin's told again", shows(plugins, "told 2: 20 68"))
	time.Sleep(time.Second)
	if shows(plugins, "told 3")() || shows(own.Record.ID, "told 2")() {
		t.Errorf("told too often:\n%s\n%s", lastLines(ts.Get(plugins).Term, 10), lastLines(own.Term, 10))
	}
}

// tab/open with resume and prompt resumes the session and gives it the
// prompt after --.
func TestTabOpenResumeWithPrompt(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.write"}, []string{"startup"}, nil, sidePanel)
	srv, _ := pluginServer(t)
	exactClaude(t, dir)
	resume := "3f2a9c1e-7b4d-4e8a-9f00-1234abcd5678"
	id := openedTab(t)(callMethod(t, srv, "tab/open", map[string]any{"kind": "claude", "cwd": dir, "resume": resume, "prompt": "-carry on",
		"claude": map[string]any{"model": "opus"}}))
	if got, want := pluginClaudeArgs(t, dir, id), []string{"--resume", resume, "--model", "opus", "--", "-carry on"}; !slices.Equal(got, want) {
		t.Fatalf("claude got %q, want %q", got, want)
	}
}

// A plugin with tabs.type typing on its own asks A first: the window goes to
// the tab, which needn't be the plugin's, a popup shows exactly what would
// be typed, and only y types it.
func TestTabSendAsksFirst(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"tabs.type"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	other, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := ts.New("command", dir, "", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}
	id := cat.Record.ID
	typer := []string{"tabs.type"}
	_, err = callGranted(t, srv, "fake", typer, "tab/send", map[string]any{"tab": id, "text": "x"})
	wantCode(t, err, plugin.CodeRefused, "no InOut window is open to ask in")

	w := windowOn(t, srv, other.Record.ID)
	popupOf := func(out json.RawMessage, err error) string {
		t.Helper()
		var p struct {
			Popup string `json:"popup"`
		}
		if err != nil || json.Unmarshal(out, &p) != nil || p.Popup == "" {
			t.Fatalf("tab/send answered %s %v", out, err)
		}
		return p.Popup
	}
	pop := popupOf(callGranted(t, srv, "fake", typer, "tab/send", map[string]any{"tab": id, "text": "said-yes\x1b[2J", "enter": true}))
	want := protocol.Message{Type: protocol.TypePopup, ID: pop, Tab: id, Name: "The Fake plugin wants to type here", Plugin: "fake",
		Text: "said-yes\u241b[2J", Open: true, Typing: true,
		Choices: []protocol.Choice{{Key: "n", Label: "Don't type it"}, {Key: "y", Label: "Type it, then press Enter"}}}
	if m := w.next("the popup", isType(protocol.TypePopup)); !reflect.DeepEqual(m, want) {
		t.Fatalf("got %+v, want %+v", m, want)
	}
	w.next("the window going to the tab", func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && m.Tab == id && m.Focused == id
	})
	// One at a time.
	_, err = callGranted(t, srv, "fake", typer, "tab/send", map[string]any{"tab": other.Record.ID, "text": "again"})
	wantCode(t, err, plugin.CodeRefused, "already waiting on an answer about typing")
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(lastLines(cat.Term, 10), "said-yes") {
		t.Fatal("typed before A said yes")
	}
	w.send(protocol.Message{Type: protocol.TypePopupAnswer, ID: pop, Choice: "y"})
	eventually(t, 10*time.Second, "the text on its screen", func() bool {
		return strings.Contains(lastLines(cat.Term, 10), "said-yes")
	})
	eventually(t, 5*time.Second, "popup/answered", func() bool { return len(heard(msgs, "popup/answered")) == 1 })
	if got := heard(msgs, "popup/answered")[0]; got["popup"] != pop || got["choice"] != "y" || got["tab"] != id {
		t.Fatalf("popup/answered %v", got)
	}

	// No types nothing.
	pop = popupOf(callGranted(t, srv, "fake", typer, "tab/send", map[string]any{"tab": id, "text": "said-no"}))
	w.next("the second popup", isPopup(pop, true))
	w.send(protocol.Message{Type: protocol.TypePopupAnswer, ID: pop, Choice: "n"})
	eventually(t, 5*time.Second, "the no", func() bool { return len(heard(msgs, "popup/answered")) == 2 })
	if got := heard(msgs, "popup/answered")[1]; got["choice"] != "n" {
		t.Fatalf("popup/answered %v", got)
	}
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(lastLines(cat.Term, 10), "said-no") {
		t.Fatal("typed after A said no")
	}

	// A tab closing answers "" and lets the plugin ask again.
	pop = popupOf(callGranted(t, srv, "fake", typer, "tab/send", map[string]any{"tab": other.Record.ID, "text": "gone"}))
	ts.Close(other.Record.ID)
	eventually(t, 5*time.Second, "the closed tab's answer", func() bool { return len(heard(msgs, "popup/answered")) == 3 })
	if got := heard(msgs, "popup/answered")[2]; got["popup"] != pop || got["choice"] != "" {
		t.Fatalf("popup/answered %v", got)
	}
	srv.plugMu.Lock()
	left := len(srv.popups)
	srv.plugMu.Unlock()
	if left != 0 {
		t.Fatalf("%d popups kept", left)
	}
}

// Enter would run what is half typed in the tab, which the popup doesn't show.
// So nothing that ends in Enter is asked about while something is, and a yes
// types nothing when it has been typed since.
func TestTabSendNeverRunsAHalfTypedLine(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"tabs.type"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	shell, err := ts.New("command", dir, "", []string{"sh"})
	if err != nil {
		t.Fatal(err)
	}
	id := shell.Record.ID
	w := windowOn(t, srv, id)
	send := func(text string, enter bool) (string, error) {
		out, err := callGranted(t, srv, "fake", []string{"tabs.type"}, "tab/send", map[string]any{"tab": id, "text": text, "enter": enter})
		var p struct {
			Popup string `json:"popup"`
		}
		json.Unmarshal(out, &p)
		return p.Popup, err
	}
	answered := func(n int) string {
		t.Helper()
		eventually(t, 5*time.Second, "popup/answered", func() bool { return len(heard(msgs, "popup/answered")) == n })
		return heard(msgs, "popup/answered")[n-1]["choice"].(string)
	}
	typed := func(line string) {
		t.Helper()
		w.typeText(id, line)
		eventually(t, 10*time.Second, "the line on its screen", func() bool { return strings.Contains(lastLines(shell.Term, 10), line) })
	}
	ran := func() bool {
		time.Sleep(200 * time.Millisecond)
		return strings.Contains(lastLines(shell.Term, 10), "ran-42")
	}

	// Asked with nothing typed there, and typed before the yes.
	pop, err := send("", true)
	if err != nil {
		t.Fatal(err)
	}
	w.next("the popup", isPopup(pop, true))
	typed("echo ran-$((6*7))")
	w.send(protocol.Message{Type: protocol.TypePopupAnswer, ID: pop, Choice: "y"})
	if got := answered(1); got != "" || ran() {
		t.Fatalf("answered %q, and the shell has\n%s", got, lastLines(shell.Term, 10))
	}
	w.next("why nothing was typed", func(m protocol.Message) bool {
		return m.Type == protocol.TypeInfo && strings.Contains(m.Text, "something typed and not sent")
	})

	// Asked with it there already.
	for _, c := range []struct {
		text  string
		enter bool
	}{{"", true}, {"; true", true}, {"; true\n", false}, {"\x0f", false}} {
		_, err := send(c.text, c.enter)
		wantCode(t, err, plugin.CodeRefused, "tab 1 has something typed and not sent, and enter would run it")
	}
	// Text alone runs nothing, so it's still asked about.
	pop, err = send("; true", false)
	if err != nil {
		t.Fatal(err)
	}
	w.next("the second popup", isPopup(pop, true))
	w.send(protocol.Message{Type: protocol.TypePopupAnswer, ID: pop, Choice: "y"})
	if got := answered(2); got != "y" || ran() {
		t.Fatalf("answered %q, and the shell has\n%s", got, lastLines(shell.Term, 10))
	}

	// Once the user has sent it, it's asked about as usual.
	w.typeText(id, "\r")
	eventually(t, 10*time.Second, "what the line printed", func() bool { return strings.Contains(lastLines(shell.Term, 10), "ran-42") })
	pop, err = send("echo then-$((6*7))", true)
	if err != nil {
		t.Fatal(err)
	}
	w.next("the third popup", isPopup(pop, true))
	w.send(protocol.Message{Type: protocol.TypePopupAnswer, ID: pop, Choice: "y"})
	if got := answered(3); got != "y" {
		t.Fatalf("answered %q", got)
	}
	eventually(t, 10*time.Second, "what the plugin's line printed", func() bool { return strings.Contains(lastLines(shell.Term, 10), "then-42") })

	// The start of a line that goes on has been sent, but not run.
	w.typeText(id, "echo ran-\\\r")
	eventually(t, 10*time.Second, "the shell waiting for the rest", func() bool { return shellWaits(shell.Term) })
	_, err = send("43", true)
	wantCode(t, err, plugin.CodeRefused, "tab 1 is waiting for the rest of a command or for an answer, and enter would send it")
}

// A question up in the tab is the user's to answer, and Enter would.
func TestTabSendNeverAnswersAQuestion(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"tabs.type"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	a, _, _ := threeTabs(t, ts, dir)
	windowOn(t, srv, a)
	ts.update(a, func(r *store.TabRecord) bool { r.Claude = &claude.Session{State: claude.NeedsYou}; return true })
	for _, enter := range []bool{true, false} {
		_, err := callGranted(t, srv, "fake", []string{"tabs.type"}, "tab/send", map[string]any{"tab": a, "text": "1", "enter": enter})
		wantCode(t, err, plugin.CodeRefused, "tab 1 is waiting on an answer from the user")
	}
}

func TestTabSendAskRefusals(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"tabs.type"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	a, _, _ := threeTabs(t, ts, dir)
	windowOn(t, srv, a)
	typer := []string{"tabs.type"}
	for _, c := range []struct {
		params map[string]any
		code   int
	}{
		{map[string]any{"tab": a, "text": "x", "as": "Asks"}, plugin.CodeBadParams},
		{map[string]any{"tab": a, "text": strings.Repeat("x", 2001)}, plugin.CodeBadParams},
		{map[string]any{"tab": a}, plugin.CodeBadParams},
		{map[string]any{"tab": "missing", "text": "x"}, plugin.CodeNoSuchThing},
	} {
		_, err := callGranted(t, srv, "fake", typer, "tab/send", c.params)
		wantCode(t, err, c.code, "")
	}
	// Without tabs.type it's the tool call rule, as before.
	_, err := callGranted(t, srv, "fake", []string{"tabs.input"}, "tab/send", map[string]any{"tab": a, "text": "nope"})
	wantCode(t, err, plugin.CodeRefused, "there's no open mcp/call with that id")
	// tabs.type alone doesn't answer a tool call.
	_, err = callGranted(t, srv, "fake", typer, "tab/send", map[string]any{"tab": a, "text": "nope", "call": 4})
	wantCode(t, err, plugin.CodeNotPermitted, "tab/send needs the tabs.input permission")
}

func TestTypingBody(t *testing.T) {
	for _, c := range []struct {
		text string
		want string
	}{
		{"ls -la", "ls -la"},
		{"ls\n", "ls\u23ce\n"},
		{"a\tb\r\nc\x1b[31m\x7f", "a\u21e5b\u240d\u23ce\nc\u241b[31m\u2421"},
		{"safe\u202eexe.txt\u061c\u200b\U000e0041\u2028", "safe\ufffdexe.txt\ufffd\ufffd\ufffd\ufffd"},
		{"\U0001F469\u200d\U0001F4BB", "\U0001F469\u200d\U0001F4BB"},
	} {
		if got := typingBody(c.text); got != c.want {
			t.Errorf("typingBody(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}

// A tab record has its note, its flag's text and whether the asking plugin
// opened it.
func TestPluginRecordNoteLookMine(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.read", "tabs.write"}, []string{"startup"}, nil, sidePanel)
	srv, ts := pluginServer(t)
	mine := openedTab(t)(callMethod(t, srv, "tab/open", map[string]any{"kind": "shell", "cwd": dir}))
	other, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := callMethod(t, srv, "tab/update", map[string]any{"tab": other.Record.ID, "note": "20261205-zz99"}); err != nil {
		t.Fatal(err)
	}
	ts.flagLook(other.Record.ID, "look here", false)
	list := func(id string) map[string]map[string]any {
		out, err := callAs(t, srv, id, "tabs/list", nil)
		if err != nil {
			t.Fatal(err)
		}
		var recs []map[string]any
		if err := json.Unmarshal(out, &recs); err != nil {
			t.Fatal(err)
		}
		by := map[string]map[string]any{}
		for _, r := range recs {
			by[r["id"].(string)] = r
		}
		return by
	}
	fake := list("fake")
	if r := fake[mine]; r["mine"] != true || r["note"] != "" || r["look"] != "" {
		t.Fatalf("its own tab %v", r)
	}
	if r := fake[other.Record.ID]; r["mine"] != false || r["note"] != "20261205-zz99" || r["look"] != "look here" {
		t.Fatalf("the other tab %v", r)
	}
	if r := list("someone")[mine]; r["mine"] != false {
		t.Fatalf("another plugin's view of it %v", r)
	}
	out, err := callAs(t, srv, "fake", "tab/get", map[string]any{"tab": mine})
	if err != nil || !strings.Contains(string(out), `"mine":true`) {
		t.Fatalf("tab/get %s %v", out, err)
	}
}

// A Claude in a tab's float is told as its tab's, with float its id.
func TestClaudeEventFromFloatHasFloat(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"tabs.read", "claude.events"}, []string{"startup"},
		map[string]any{"subscribe": []string{"claude/sessionStart", "claude/stop", "claude/state"}})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	float, err := ownedShell(ts, id, dir)
	if err != nil {
		t.Fatal(err)
	}
	hookVia(t, srv, float.Record.ID, float.Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "f1", Cwd: dir})
	hookVia(t, srv, float.Record.ID, float.Term.ProgramPID(), claude.Event{Name: "Stop", SessionID: "f1"})
	hookVia(t, srv, id, tab.Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "t1", Cwd: dir})
	eventually(t, 5*time.Second, "the events", func() bool {
		return len(heard(msgs, "claude/sessionStart")) == 2 && len(heard(msgs, "claude/stop")) == 1 && len(heard(msgs, "claude/state")) >= 1
	})
	for _, method := range []string{"claude/sessionStart", "claude/stop", "claude/state"} {
		for _, p := range heard(msgs, method) {
			want := map[string]any{"f1": float.Record.ID, "t1": nil}[p["session"].(string)]
			if p["tab"] != id || p["float"] != want {
				t.Fatalf("%s %v: want tab %s, float %v", method, p, id, want)
			}
		}
	}
}

// tab/open with first puts the tab first among its project's tabs (after
// the project's forum, which InOut pins first), whichever tab it was opened
// after, and it stays there; the newest such tab, moved to position 1,
// comes first of them. A window on a tab sees it as shown.
func TestTabOpenFirstInItsProject(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.read", "tabs.write"}, []string{"startup"}, nil, sidePanel)
	srv, ts := pluginServer(t)
	add := func(r store.TabRecord) string {
		t.Helper()
		r.ID, r.Cwd, r.Argv = newID(), dir, ts.shellArgv()
		if r.Kind == "" {
			r.Kind = "shell"
		}
		tab, err := ts.add(r, "", false)
		if err != nil {
			t.Fatal(err)
		}
		return tab.Record.ID
	}
	other := add(store.TabRecord{})
	main := add(store.TabRecord{ProjectID: "p", Key: "main"})
	child := add(store.TabRecord{ProjectID: "p", Parent: main})
	forum := add(store.TabRecord{ProjectID: "p", Kind: "forum"})

	first := openedTab(t)(callMethod(t, srv, "tab/open", map[string]any{"kind": "shell", "cwd": dir, "group": "Asks", "after": child, "first": true}))
	if r := ts.Get(first).Record; r.ProjectID != "p" || !r.First || r.Parent != "" {
		t.Fatalf("the tab %+v", r)
	}
	if got, want := recordIDs(treeOrder(tabRecords(ts.List()), "p")), []string{forum, first, main, child}; !slices.Equal(got, want) {
		t.Fatalf("project p = %v, want %v", got, want)
	}
	second := openedTab(t)(callMethod(t, srv, "tab/open", map[string]any{"kind": "shell", "cwd": dir, "after": main, "first": true}))
	if _, err := callMethod(t, srv, "tab/update", map[string]any{"tab": second, "position": 1}); err != nil {
		t.Fatal(err)
	}
	order := treeOrder(tabRecords(ts.List()), "p")
	if got, want := recordIDs(order), []string{forum, second, first, main, child}; !slices.Equal(got, want) {
		t.Fatalf("project p = %v, want %v", got, want)
	}
	if d := treeDepths(order); d[second] != 0 || d[first] != 0 || d[child] != 1 {
		t.Fatalf("depths %v", d)
	}
	if got := recordIDs(treeOrder(tabRecords(ts.List()), "")); !slices.Equal(got, []string{other}) {
		t.Fatalf("the top level %v", got)
	}

	windowOn(t, srv, child)
	out, err := callMethod(t, srv, "tabs/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	var list []pluginTab
	json.Unmarshal(out, &list)
	for _, tab := range list {
		if tab.Shown != (tab.ID == child) {
			t.Errorf("tab %s shown %v", tab.ID, tab.Shown)
		}
	}
	out, _ = callMethod(t, srv, "tab/get", map[string]any{"tab": child})
	if !strings.Contains(string(out), `"shown":true`) {
		t.Fatalf("tab/get %s", out)
	}
}

// A typing popup nobody answers is answered "" after typingWait, so the
// plugin can ask again; another plugin's popup on the tab outlives the
// typing plugin stopping; and popup/show can't pass for a typing popup.
func TestTypingPopupEnds(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"tabs.type"}, []string{"startup"}, map[string]any{})
	installFake(t, "other", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "other", plugin.StateRunning)
	a, _, _ := threeTabs(t, ts, dir)
	windowOn(t, srv, a)
	typer := []string{"tabs.type"}
	old := typingWait
	typingWait = 300 * time.Millisecond
	t.Cleanup(func() { typingWait = old })
	if _, err := callGranted(t, srv, "fake", typer, "tab/send", map[string]any{"tab": a, "text": "x"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the unanswered popup answered", func() bool { return len(heard(msgs, "popup/answered")) == 1 })
	if got := heard(msgs, "popup/answered")[0]; got["choice"] != "" {
		t.Fatalf("popup/answered %v", got)
	}
	typingWait = old

	theirs := showPopup(t, srv, "other", a)
	if _, err := callGranted(t, srv, "fake", typer, "tab/send", map[string]any{"tab": a, "text": "x"}); err != nil {
		t.Fatal(err)
	}
	srv.pluginGone("fake")
	srv.plugMu.Lock()
	on := srv.popupOn[a]
	srv.plugMu.Unlock()
	if on != theirs {
		t.Fatalf("the other plugin's popup lost its tab: %q", on)
	}

	for _, title := range []string{"Asks wants to type here", "Asks Wants\u00a0to  type here", "Asks wants to\u200b type"} {
		_, err := callAs(t, srv, "other", "popup/show", map[string]any{"tab": a, "title": title,
			"choices": []map[string]string{{"key": "y", "label": "Type it"}}})
		wantCode(t, err, plugin.CodeBadParams, "")
	}
}

// Plugins number each tab as the window and list_tabs do: its place in
// column 2 (its project's sessions, or the top level's loose tabs), not its
// place among all the tabs in the bar.
func TestPluginTabNumbersMatchList(t *testing.T) {
	srv, ts, ids, _ := projectWindow(t)
	msgs := installFake(t, "fake", []string{"tabs.read"}, []string{"startup"},
		map[string]any{"subscribe": []string{"tab/changed"}})
	srv.loadPlugins()
	waitPlugin(t, srv, "fake", plugin.StateRunning)

	var listed []listedTab
	opAnswer(t, srv, "list", ids["top"], nil, &listed)
	want := map[string]int{}
	for _, l := range listed {
		want[l.ID] = l.Number
	}
	// Bar order is harness, main, a2, top, b1, b2; the window shows top as
	// 1 (the only loose tab) and b2 as AB-700's 2.
	if want[ids["top"]] != 1 || want[ids["b2"]] != 2 {
		t.Fatalf("list numbers %v", want)
	}

	out, err := callMethod(t, srv, "tabs/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	var list []pluginTab
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatal(err)
	}
	// order is the tab's place among all the bar's tabs, unique, for
	// sorting; projectName the project the window shows it in.
	order := map[string]int{}
	for i, tab := range barTabs(srv.tabs.List()) {
		order[tab.Record.ID] = i + 1
	}
	wantProject := map[string]string{ids["main"]: "AB-642", ids["a2"]: "AB-642", ids["b1"]: "AB-700", ids["b2"]: "AB-700"}
	for _, p := range list {
		if p.Number != want[p.ID] {
			t.Errorf("tabs/list numbers %s %d, list_tabs %d", p.ID, p.Number, want[p.ID])
		}
		if p.Order != order[p.ID] || p.ProjectName != wantProject[p.ID] {
			t.Errorf("tabs/list gives %s order %d project %q, want %d %q", p.ID, p.Order, p.ProjectName, order[p.ID], wantProject[p.ID])
		}
		out, err := callMethod(t, srv, "tab/get", map[string]string{"tab": p.ID})
		if err != nil {
			t.Fatal(err)
		}
		var got pluginTab
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatal(err)
		}
		if got.Number != want[p.ID] {
			t.Errorf("tab/get numbers %s %d, list_tabs %d", p.ID, got.Number, want[p.ID])
		}
		if got.Order != order[p.ID] || got.ProjectName != wantProject[p.ID] {
			t.Errorf("tab/get gives %s order %d project %q, want %d %q", p.ID, got.Order, got.ProjectName, order[p.ID], wantProject[p.ID])
		}
	}

	// tab/close's refusal names the tab as the window does.
	for name, msg := range map[string]string{
		"b2":  "tab 2 in AB-700 wasn't opened by this plugin",
		"top": "tab 1 wasn't opened by this plugin",
	} {
		if _, err := callMethod(t, srv, "tab/close", map[string]string{"tab": ids[name]}); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("closing %s: %v, want %q", name, err, msg)
		}
	}

	ts.update(ids["b2"], func(r *store.TabRecord) bool { r.Name = "renamed"; return true })
	var changed map[string]any
	eventually(t, 5*time.Second, "tab/changed for b2", func() bool {
		for _, p := range heard(msgs, "tab/changed") {
			if r, _ := p["tab"].(map[string]any); r["id"] == ids["b2"] && r["name"] == "renamed" {
				changed = r
				return true
			}
		}
		return false
	})
	if changed["order"] != float64(order[ids["b2"]]) || changed["projectName"] != "AB-700" {
		t.Errorf("tab/changed gives b2 order %v project %v, want %d AB-700", changed["order"], changed["projectName"], order[ids["b2"]])
	}
	if changed["number"] != float64(want[ids["b2"]]) {
		t.Errorf("tab/changed numbers b2 %v, list_tabs %d", changed["number"], want[ids["b2"]])
	}
}

// tabLinksOf calls tab/links on tab id once want is true of what it returns.
func tabLinksOf(t *testing.T, srv *Server, id string, want func([]tabLink) bool) []tabLink {
	t.Helper()
	var got []tabLink
	eventually(t, 10*time.Second, "the links in the tab", func() bool {
		out, err := callMethod(t, srv, "tab/links", map[string]any{"tab": id})
		if err != nil {
			t.Fatal(err)
		}
		var r struct {
			Links []tabLink `json:"links"`
		}
		if err := json.Unmarshal(out, &r); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
		got = r.Links
		return want(got)
	})
	return got
}

func linkTexts(links []tabLink) []string {
	var out []string
	for _, l := range links {
		out = append(out, l.Text)
	}
	return out
}

func TestTabLinksJoinsWrappedRows(t *testing.T) {
	dir := setup(t)
	srv, ts := pluginServer(t)
	long := "https://example.com/" + strings.Repeat("abcdefghij", 40)
	a, err := ts.New("command", dir, "", []string{"sh", "-c", "echo see " + long + "; exec sleep 60"})
	if err != nil {
		t.Fatal(err)
	}
	got := tabLinksOf(t, srv, a.Record.ID, func(l []tabLink) bool { return len(l) > 0 })
	if len(got) != 1 || got[0].Text != long || got[0].Kind != "web" {
		t.Fatalf("got %+v, want the whole URL once, as web", got)
	}
}

func TestTabLinksWholeScrollback(t *testing.T) {
	dir := setup(t)
	srv, ts := pluginServer(t)
	set := testSettings
	set.Scrollback = 5000 // the default 1000 would drop line 10
	ts.setSettings(set)
	script := `i=1; while [ $i -le 2000 ]; do case $i in 10) echo https://first.example/a;; 1990) echo https://last.example/b;; *) echo line $i;; esac; i=$((i+1)); done; exec sleep 60`
	a, err := ts.New("command", dir, "", []string{"sh", "-c", script})
	if err != nil {
		t.Fatal(err)
	}
	got := tabLinksOf(t, srv, a.Record.ID, func(l []tabLink) bool { return len(l) >= 2 })
	if want := []string{"https://first.example/a", "https://last.example/b"}; !slices.Equal(linkTexts(got), want) {
		t.Fatalf("got %+v, want %v", got, want)
	}
	if got[0].Row != 9 || got[1].Row != 1989 {
		t.Fatalf("rows %d and %d, want 9 and 1989", got[0].Row, got[1].Row)
	}
}

func TestTabLinksDistinctLastAppearance(t *testing.T) {
	dir := setup(t)
	srv, ts := pluginServer(t)
	script := `i=1; while [ $i -le 60 ]; do case $i in 1|50) echo https://rep.example/x;; 20) echo https://once.example/y;; *) echo line $i;; esac; i=$((i+1)); done; exec sleep 60`
	a, err := ts.New("command", dir, "", []string{"sh", "-c", script})
	if err != nil {
		t.Fatal(err)
	}
	// Wait for the repeated link's later appearance, not just any two links.
	got := tabLinksOf(t, srv, a.Record.ID, func(l []tabLink) bool { return len(l) >= 2 && l[len(l)-1].Row == 49 })
	if want := []string{"https://once.example/y", "https://rep.example/x"}; !slices.Equal(linkTexts(got), want) {
		t.Fatalf("got %+v, want %v", got, want)
	}
	if got[1].Row != 49 {
		t.Fatalf("the repeated link's row is %d, want 49 (its last appearance)", got[1].Row)
	}
}

func TestTabLinksNeedsReadScreen(t *testing.T) {
	if perm := plugin.MethodPermission["tab/links"]; perm != "tabs.read-screen" {
		t.Fatalf("tab/links needs %q, want tabs.read-screen", perm)
	}
	srv, _ := pluginServer(t)
	_, err := callMethod(t, srv, "tab/links", map[string]any{"tab": "nope"})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
}

func TestTabLinksPlaceHyperlinkTargetsByRow(t *testing.T) {
	dir := setup(t)
	srv, ts := pluginServer(t)
	// Row 1 is an OSC 8 link, row 2 a plain URL after it; early.example is
	// plain text on row 0 and an OSC 8 link again on row 3.
	osc := func(u, label string) string { return `\033]8;;` + u + `\033\\` + label + `\033]8;;\033\\` }
	script := `printf 'https://early.example/z\n` + osc("https://first.example/a", "a") + `\nhttps://plain.example/b\n` + osc("https://early.example/z", "z") + `\n'; exec sleep 60`
	a, err := ts.New("command", dir, "", []string{"sh", "-c", script})
	if err != nil {
		t.Fatal(err)
	}
	// Wait for the last row too: a printf split across reads can show three
	// links before row 3's hyperlink is in.
	got := tabLinksOf(t, srv, a.Record.ID, func(l []tabLink) bool { return len(l) >= 3 && l[len(l)-1].Row == 3 })
	want := []string{"https://first.example/a", "https://plain.example/b", "https://early.example/z"}
	if !slices.Equal(linkTexts(got), want) {
		t.Fatalf("got %+v, want %v", got, want)
	}
	if got[2].Row != 3 {
		t.Fatalf("early.example's row is %d, want 3 (the later, hyperlink appearance)", got[2].Row)
	}
}

func TestHyperlinkTargetKinds(t *testing.T) {
	for _, c := range []struct {
		url, text, kind string
		ok              bool
	}{
		{"https://example.com/a", "https://example.com/a", "web", true},
		{"http://example.com/a", "http://example.com/a", "web", true},
		{"https://github.com/o/r/pull/7", "https://github.com/o/r/pull/7", "pull request", true},
		{"file:///Users/me/notes%20one.md", "/Users/me/notes one.md", "file", true},
		{"file://localhost/tmp/a.go", "/tmp/a.go", "file", true},
		{"file://otherhost/tmp/a.go", "", "", false},
		{"file:///", "/", "file", true},
		{"mailto:me@example.com", "", "", false},
		{"ssh://host/x", "", "", false},
		{"%zz", "", "", false},
	} {
		text, kind, ok := hyperlinkTarget(c.url)
		if text != c.text || kind != c.kind || ok != c.ok {
			t.Errorf("hyperlinkTarget(%q) = %q, %q, %v; want %q, %q, %v", c.url, text, kind, ok, c.text, c.kind, c.ok)
		}
	}
}

func TestTabLinksFileHyperlinks(t *testing.T) {
	dir := setup(t)
	srv, ts := pluginServer(t)
	osc := func(u, label string) string { return `\033]8;;` + u + `\033\\` + label + `\033]8;;\033\\` }
	script := `printf '` + osc("file:///tmp/some%%20dir/a.go", "a.go") + `\n` + osc("mailto:me@example.com", "me") + `\n` + osc("https://last.example/b", "b") + `\n'; exec sleep 60`
	a, err := ts.New("command", dir, "", []string{"sh", "-c", script})
	if err != nil {
		t.Fatal(err)
	}
	got := tabLinksOf(t, srv, a.Record.ID, func(l []tabLink) bool { return len(l) >= 2 && l[len(l)-1].Row == 2 })
	if len(got) != 2 || got[0].Text != "/tmp/some dir/a.go" || got[0].Kind != "file" || got[1].Text != "https://last.example/b" || got[1].Kind != "web" {
		t.Fatalf("got %+v, want the file path as file and the web link, no mailto", got)
	}
}

// A command of a panel docked below reaches its plugin: the window has the
// strip open already, and the plugin says what to show in it.
func TestStripCommandRuns(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", nil, nil, map[string]any{}, fakeContributions("fake")+`
[[commands]]
id = "fake.strip"
title = "Fake: strip"
panel = "fake.strip"

[[panels]]
id = "fake.strip"
title = "Strip"
command = ["true"]
dock = "below"
perWindow = true
`)
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := windowOn(t, srv, tab.Record.ID)
	c.send(protocol.Message{Type: protocol.TypeCommand, Name: "fake.strip", Tab: tab.Record.ID})
	eventually(t, 10*time.Second, "command/run", func() bool { return len(heard(msgs, "command/run")) == 1 })
	if got := heard(msgs, "command/run")[0]; got["command"] != "fake.strip" || got["tab"] != tab.Record.ID {
		t.Fatalf("command/run %v", got)
	}
}

// A setting's help is whole at any length it's likely to be, but can't fill
// the page its value is on.
func TestPluginProseHasALimit(t *testing.T) {
	if s := strings.Repeat("a", 600); pluginProse(s) != s {
		t.Error("600 characters are cut")
	}
	if got := pluginProse(strings.Repeat("a", 5000)); utf8.RuneCountInString(got) != 600 || !strings.HasSuffix(got, "…") {
		t.Errorf("5000 characters gave %d", utf8.RuneCountInString(got))
	}
}
