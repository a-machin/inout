package server

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// stuckRestore starts bringing records back in ts and leaves the restore
// waiting a few seconds for a Claude's turn, as a restore of many Claude tabs
// does most of the time. The first record must be a Claude tab.
func stuckRestore(t *testing.T, ts *Tabs, records ...store.TabRecord) {
	t.Helper()
	ts.claudeMu.Lock()
	ts.lastClaude = time.Now().Add(4 * time.Second)
	ts.claudeMu.Unlock()
	left := prepareStart(ts, records)
	done := make(chan struct{})
	go func() { ts.restore(left); close(done) }()
	t.Cleanup(func() { <-done })
	eventually(t, 5*time.Second, "the restore to wait its turn", func() bool {
		if ts.claudeMu.TryLock() {
			ts.claudeMu.Unlock()
			return false
		}
		return true
	})
}

// Nothing a plugin, a hook, an MCP tool or a window asks for waits for the
// tabs to be brought back, which takes over a minute with 50 Claude tabs.
func TestNothingWaitsForARestore(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "one", "two")
	fakeClaude(t, dir)
	installFakeWith(t, "fake", []string{"tabs.read", "tabs.write", "tabs.decorate", "claude.deliver", "ui.notify"}, []string{"startup"},
		map[string]any{}, badgeSlot+stripSlot)
	srv.loadPlugins()
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	one, two := ids["one"], ids["two"]
	w := windowOn(t, srv, one)
	stuckRestore(t, ts, store.TabRecord{ID: "late", Kind: "claude", Name: "late", Cwd: dir, Order: 9})

	quick := func(what string, f func()) {
		t.Helper()
		done := make(chan struct{})
		go func() { defer close(done); f() }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Errorf("%s waited for the restore", what)
			<-done
		}
	}
	type p = map[string]any
	for _, c := range []struct {
		method string
		params p
	}{
		{"tab/decorate", p{"tab": one, "slot": "tab.badge", "text": "1", "style": "muted"}},
		{"tab/attention", p{"tab": one, "text": "look"}},
		{"tabs/list", p{}}, {"tab/get", p{"tab": one}}, {"tab/read", p{"tab": one}}, {"tab/links", p{"tab": one}},
		{"claude/deliver", p{"tab": one, "id": "d", "text": "hi", "visible": true}},
		{"toast/show", p{"text": "hi"}}, {"tab/flag", p{"tab": one, "text": "hi"}}, {"strip/say", p{"tab": one, "text": "hi"}},
		{"popup/show", p{"tab": one, "title": "t", "choices": []p{{"key": "y", "label": "yes"}}}},
		{"tab/update", p{"tab": one, "name": "first"}}, {"tab/goto", p{"tab": two}}, {"tab/notes", p{"tab": one}},
		{"tab/open", p{"kind": "command", "argv": []string{"sleep", "60"}, "cwd": dir}},
	} {
		quick(c.method, func() {
			if _, err := callAs(t, srv, "fake", c.method, c.params); err != nil {
				t.Errorf("%s: %v", c.method, err)
			}
		})
	}
	for _, c := range []struct {
		op   string
		args p
	}{
		{"whoami", nil}, {"list", nil}, {"projects-list", nil}, {"plugin-tools", nil}, {"closed-tabs", p{}},
		{"notes-path", nil}, {"look", p{"text": "hi"}},
		{"new-tab", p{"kind": "command", "argv": []string{"sleep", "60"}, "cwd": dir}},
	} {
		quick(c.op, func() {
			if _, why := rawCall(t, srv, c.op, one, c.args); why != "" {
				t.Errorf("%s: %s", c.op, why)
			}
		})
	}
	quick("a hook", func() {
		hookVia(t, srv, one, ts.Get(one).Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "s1", Source: "resume", Cwd: dir})
	})
	quick("a window opening", func() { pipeClient(t, srv).hello() })
	quick("a window going to a tab", func() { w.show(two, 80, 24, two); w.next("its screen", isType(protocol.TypeScreen)) })
	quick("closing a tab not back yet", func() { ts.CloseFor("late", "closed by hand") })
	if ts.Get("late") != nil {
		t.Fatal("the restore had finished, so this tested nothing")
	}
}

// A panel's record comes after the tabs. It never starts a program, so it is
// brought back before them, or the panel couldn't open until they all were.
func TestPanelsComeBackBeforeTheClaudes(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	stuckRestore(t, ts,
		store.TabRecord{ID: "late", Kind: "claude", Name: "late", Cwd: dir, Order: 1},
		store.TabRecord{ID: "side", Kind: "panel", PanelOf: "fake/side", Cwd: dir, Argv: []string{"sleep", "60"}, Order: 2})
	if _, where := ts.findPanel("fake/side"); where == panelPending {
		t.Error("the panel is still waiting behind the Claude tabs")
	}
}

// A call that takes long is logged by name, so a stall can be told from a
// caller that isn't reading its answers.
func TestSlowCallsAreLogged(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	setWait(t, &slowCall, 20*time.Millisecond)
	srv.calls["quick"] = func(string, json.RawMessage) (any, error) { return nil, nil }
	srv.calls["slow"] = func(string, json.RawMessage) (any, error) { time.Sleep(40 * time.Millisecond); return nil, nil }
	var got bytes.Buffer
	log.SetOutput(&got)
	defer log.SetOutput(os.Stderr)
	rawCall(t, srv, "quick", "", nil)
	rawCall(t, srv, "slow", "", nil)
	if s := got.String(); !strings.Contains(s, "server: the call slow took ") || strings.Contains(s, "quick") {
		t.Errorf("logged %q", s)
	}
}
