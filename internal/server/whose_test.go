package server

import (
	"encoding/json"
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/store"
)

// startedFrom is who a tab opened with new-tab from tab from is put down to, "" for
// the user.
func startedFrom(t *testing.T, srv *Server, from string) string {
	t.Helper()
	id, fail := opCall(t, srv, "new-tab", from, map[string]any{"kind": "command", "argv": []string{"sleep", "60"}})
	if fail != "" {
		t.Fatal(fail)
	}
	if p := srv.tabs.Get(id).Record.Placed; p != nil {
		return p.By
	}
	return ""
}

// floatShellOf is a shell in project's float that the session in tab from started.
func floatShellOf(t *testing.T, srv *Server, from, project string) string {
	t.Helper()
	before := map[string]bool{}
	for _, r := range srv.tabs.allRecords() {
		before[r.ID] = true
	}
	actWindow(t, srv, did("done", ""))
	if _, fail := opCall(t, srv, "act", from, actArgs{"action": "float-shell", "project": project}); fail != "" {
		t.Fatal(fail)
	}
	for _, r := range srv.tabs.allRecords() {
		if r.FloatShell && !before[r.ID] {
			return r.ID
		}
	}
	t.Fatal("no shell was started")
	return ""
}

// claudeIn is as if a Claude had been started in tab id.
func claudeIn(ts *Tabs, id string) {
	ts.update(id, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "in " + id, State: claude.Working}
		return true
	})
}

// A Claude a session starts in a float's shell is that session's doing, and no
// plugin knows of the shell.
func TestAClaudeInAFloatsShellIsItsStarters(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	main, _ := sessionTab(t, ts, ts.Get(one).Record.Cwd, "main", claude.Working)
	inThe(ts, main, project)
	shell := floatShellOf(t, srv, one, project)
	claudeIn(ts, shell)
	if by := startedFrom(t, srv, shell); by != one {
		t.Errorf("what it starts is by %q, want %q", by, one)
	}
	users, err := ts.NewFloatShell(project, ts.Get(one).Record.Cwd)
	must(t, err)
	if by := startedFrom(t, srv, users.Record.ID); by != "" {
		t.Errorf("from the user's own shell there it's by %q", by)
	}
	claudeIn(ts, users.Record.ID)
	if by := startedFrom(t, srv, users.Record.ID); by != main {
		t.Errorf("from a Claude the user started there it's by %q, want the main agent %q", by, main)
	}
}

// What it asks a plugin for is asked as the session that started it, whose step
// that goes by.
func TestAPluginIsAskedByWhoeverStartedTheShell(t *testing.T) {
	dir := setup(t)
	msgs := installToolFake(t, nil, []string{"startup"}, map[string]any{"toolResult": json.RawMessage(`{"content":[]}`)})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	main, _ := sessionTab(t, ts, dir, "main", claude.Working)
	inThe(ts, one, "ab-642")
	inThe(ts, main, "ab-642")
	tab, err := ts.newFloatShell("ab-642", dir, openerFor(ts.Get(one).Record), one)
	must(t, err)
	shell := tab.Record.ID
	claudeIn(ts, shell)
	if _, fail := rawCall(t, srv, "plugin-tool", shell, map[string]any{"tool": "fake_get"}); fail != "" {
		t.Fatal(fail)
	}
	if calls := heard(msgs, "mcp/call"); len(calls) != 1 || calls[0]["tab"] != one || calls[0]["session"] != "s-1B1" {
		t.Fatalf("the plugin heard %v, want it from %q and its session", calls, one)
	}
	// The main agent only stands in for a Claude in the user's own shell there.
	users, err := ts.NewFloatShell("ab-642", dir)
	must(t, err)
	claudeIn(ts, users.Record.ID)
	if _, fail := rawCall(t, srv, "plugin-tool", users.Record.ID, map[string]any{"tool": "fake_get"}); fail != "" {
		t.Fatal(fail)
	}
	if calls := heard(msgs, "mcp/call"); len(calls) != 2 || calls[1]["tab"] != main || calls[1]["session"] != "in "+users.Record.ID {
		t.Fatalf("the plugin heard %v, want the last from %q with the shell's session", calls, main)
	}
	ts.Close(one)
	eventually(t, busy, "it to close", func() bool { return ts.Get(one) == nil })
	if _, fail := rawCall(t, srv, "plugin-tool", shell, map[string]any{"tool": "fake_get"}); fail == "" {
		t.Error("with that session closed it was asked as somebody else")
	}
}

// So is what another agent asks one for, from the user's shell an agent typed it in.
func TestAPluginIsAskedByWhoeverTypedTheAgent(t *testing.T) {
	dir := setup(t)
	msgs := installToolFake(t, nil, []string{"startup"}, map[string]any{"toolResult": json.RawMessage(`{"content":[]}`)})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	must(t, err)
	shell := tab.Record.ID
	for i, by := range []string{one, ""} {
		ts.sentBy(shell, by)
		ts.sent(shell, true)
		if by == "" {
			ts.sent(shell, false) // the user's own line
		}
		if _, fail := rawCall(t, srv, "plugin-tool", shell, map[string]any{"tool": "fake_get"}); fail != "" {
			t.Fatal(fail)
		}
		want := by
		if want == "" {
			want = shell
		}
		if calls := heard(msgs, "mcp/call"); len(calls) != i+1 || calls[i]["tab"] != want || calls[i]["session"] != map[string]string{one: "s-1B1", shell: ""}[want] {
			t.Fatalf("the plugin heard %v, want it from %q", calls, want)
		}
	}
}

// A shell stays its session's when that comes back under another id.
func TestAShellIsStillItsSessionsAfterAReopen(t *testing.T) {
	srv, ts, _, one, _ := decidesServer(t)
	its, err := ts.Open(one, Opening{Kind: "command", Argv: []string{"sleep", "60"}})
	must(t, err)
	r := ts.Get(one).Record
	ts.record.Reopened(r, "back")
	if by := srv.agentTab(its.Record, 0); by != "back" {
		t.Errorf("a call from it is by %q", by)
	}
	if by := startedFrom(t, srv, its.Record.ID); by != "back" {
		t.Errorf("what it opens is by %q", by)
	}
}

// A line a main agent types in the user's shell is its doing, until the user
// types one. So is a Claude it starts that way.
func TestALineTypedInTheUsersShellIsItsTypers(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	main, _ := sessionTab(t, ts, ts.Get(one).Record.Cwd, "main", claude.Working)
	inThe(ts, main, project)
	users, err := ts.New("shell", ts.Get(one).Record.Cwd, "", nil)
	must(t, err)
	id := users.Record.ID
	inThe(ts, id, project)
	eventually(t, busy, "the prompt", func() bool {
		_, fail := opCall(t, srv, "send-tab", main, map[string]any{"id": id, "text": "true", "enter": true})
		return fail == ""
	})
	if by := srv.agentTab(ts.Get(id).Record, 0); by != main {
		t.Errorf("a call from it is by %q, want %q", by, main)
	}
	pid := ts.Get(id).Term.ProgramPID()
	ts.Hook(id, pid, claude.Event{Name: "SessionStart", SessionID: "s1"})
	if p := ts.Get(id).Record.Placed; p == nil || p.By != main {
		t.Errorf("a Claude it typed there is placed %+v", p)
	}
	ts.Hook(id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "prompt_input_exit"})
	ts.sent(id, false) // the user's own line
	if by := srv.agentTab(ts.Get(id).Record, 0); by != "" {
		t.Errorf("after the user's own line it's by %q", by)
	}
}

// A dev server a session starts is its doing.
func TestADevServerIsItsStarters(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	for _, r := range w.ts.allRecords() {
		if r.Server == "" {
			continue
		}
		if by := w.srv.agentTab(r, 0); by != w.a {
			t.Errorf("a call from it is by %q, want %q", by, w.a)
		}
		return
	}
	t.Fatal("it has no tab")
}

// A shell a plugin opened isn't the user's.
func TestAPluginsShellIsntTheUsers(t *testing.T) {
	srv, ts, _, one, _ := decidesServer(t)
	tab, err := ts.OpenFor("fake", "", Opening{Kind: "command", Cwd: ts.Get(one).Record.Cwd, Argv: []string{"sleep", "60"}})
	must(t, err)
	if by := srv.agentTab(tab.Record, 0); by != tab.Record.ID {
		t.Errorf("a call from it is by %q", by)
	}
}

// A call from a tab that has closed meanwhile is never the user's.
func TestACallFromATabThatHasClosedIsntTheUsers(t *testing.T) {
	srv, ts, _, one, _ := decidesServer(t)
	ts.Close(one)
	eventually(t, busy, "it to close", func() bool { return ts.Get(one) == nil })
	if by := srv.whoseDoing(one, 0); by != one {
		t.Errorf("it's by %q", by)
	}
	if by := srv.whoseDoing("", 0); by != "" {
		t.Errorf("a window's is by %q", by)
	}
}

// A session a plugin resumes says which tab it was, so what the plugin keeps for
// that one goes with it.
func TestAResumedSessionSaysWhichTabItWas(t *testing.T) {
	_, ts, _, one, _ := decidesServer(t)
	ts.update(one, func(r *store.TabRecord) bool { r.ClaudeSession = r.Claude.ID; return true })
	r := ts.Get(one).Record
	ts.record.Saw([]store.TabRecord{r})
	ts.Close(one)
	eventually(t, busy, "it to close", func() bool { return ts.Get(one) == nil })
	tab, err := ts.OpenFor(decisionsPlugin, "", Opening{Kind: "claude", Cwd: r.Cwd, Resume: r.Conversation()})
	must(t, err)
	if tab.Record.Reopened != one {
		t.Errorf("it says it was %q, want %q", tab.Record.Reopened, one)
	}
}
