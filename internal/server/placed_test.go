package server

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/store"
)

// placedAs is the placed that a plugin's record of tab id has.
func placedAs(t *testing.T, srv *Server, id string) *store.Placed {
	t.Helper()
	tab := srv.tabs.Get(id)
	if tab == nil {
		t.Fatalf("no tab %s", id)
	}
	return srv.pluginRecord(tab.Record, 0, srv.tabs.List(), decisionsPlugin).Placed
}

// A tab says who put it where it is, and one opened in a way that doesn't say so
// isn't taken for the user's.
func TestATabSaysWhoPutItThere(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	dir := ts.Get(one).Record.Cwd
	sleeps := []string{"sleep", "60"}
	open := func(tab *Tab, err error) string {
		t.Helper()
		must(t, err)
		return tab.Record.ID
	}
	for what, c := range map[string]struct{ id, how, by string }{
		"from a window":          {open(ts.NewFromWindow(one, "command", dir, "", sleeps)), store.PlacedUser, ""},
		"from a window, no tab":  {open(ts.Open("", Opening{Kind: "command", Cwd: dir, Argv: sleeps, Project: project, ByUser: true})), store.PlacedUser, ""},
		"by a session":           {open(ts.Open(one, Opening{Kind: "command", Argv: sleeps})), store.PlacedStarted, one},
		"by a plugin":            {open(ts.OpenFor("fake", "", Opening{Kind: "command", Cwd: dir, Argv: sleeps})), store.PlacedPlugin, "fake"},
		"in a way that's missed": {open(ts.Open("", Opening{Kind: "command", Cwd: dir, Argv: sleeps, Project: project})), "", ""},
	} {
		p := placedAs(t, srv, c.id)
		if c.how == "" {
			if p != nil || ts.Get(c.id).Record.Placed == nil {
				t.Errorf("%s: a plugin is told %+v, and the record has %+v", what, p, ts.Get(c.id).Record.Placed)
			}
			continue
		}
		if p == nil || p.How != c.how || p.By != c.by || p.At <= store.PlacedBefore {
			t.Errorf("%s: placed is %+v, want %s by %q", what, p, c.how, c.by)
		}
	}
}

// Tabs from before it was kept are marked by what their record says, once, and one
// nobody knew about stays that.
func TestTabsFromBeforePlacedWasKept(t *testing.T) {
	forumServer(t) // for its folders
	was := &store.Placed{How: store.PlacedMoved, By: "a", At: 500}
	for what, c := range map[string]struct {
		r       store.TabRecord
		how, by string
		at      int64
	}{
		"the user's":                   {store.TabRecord{}, store.PlacedUser, "", 1},
		"an agent's":                   {store.TabRecord{OpenedFor: "a", ByAgent: true}, store.PlacedStarted, "a", 1},
		"an older agent's":             {store.TabRecord{OpenedBy: &store.Opener{Tab: "a", Session: "s"}}, store.PlacedStarted, "a", 1},
		"an agent's, which isn't said": {store.TabRecord{ByAgent: true}, store.PlacedUnknown, "", 1},
		"a plugin's":                   {store.TabRecord{OpenedBy: &store.Opener{Plugin: "fake"}}, store.PlacedPlugin, "fake", 1},
		"an agent's dev server":        {store.TabRecord{OpenedFor: "a", Server: "web"}, store.PlacedUnknown, "", 1},
		"one that has it":              {store.TabRecord{OpenedFor: "b", Placed: was}, store.PlacedMoved, "a", 500},
		"one nobody knew about":        {store.TabRecord{Placed: &store.Placed{How: store.PlacedUnknown, At: 700}}, store.PlacedUnknown, "", 700},
	} {
		c.r.ID, c.r.Kind = "x", "shell"
		data, err := json.Marshal([]store.TabRecord{c.r})
		must(t, err)
		must(t, os.WriteFile(paths.Tabs(), data, 0o600))
		got, err := loadRecords()
		must(t, err)
		if len(got) != 1 || got[0].Placed == nil || got[0].Placed.How != c.how || got[0].Placed.By != c.by || got[0].Placed.At != c.at {
			t.Errorf("%s: %+v, want %s by %q at %d", what, got, c.how, c.by, c.at)
		}
	}
}

// Nobody asked for a tab that InOut tries again, so it's still whoever's it was.
func TestATabTriedAgainIsWhoseItWas(t *testing.T) {
	_, ts, dir := forumServer(t)
	was := &store.Placed{How: store.PlacedStarted, By: "main-agent", At: 500}
	for _, c := range []struct {
		placed *store.Placed
		how    string
	}{{was, store.PlacedStarted}, {nil, store.PlacedUnknown}} {
		ts.closedTabs.push(closedTab{Record: closedRecord(store.TabRecord{ID: "was", Name: "zsh", Kind: "shell", Cwd: dir, Placed: c.placed}), At: time.Now().Unix()})
		got, err := ts.reopen("was", 0, "", true, whereItWas, "")
		must(t, err)
		if p := got.Tab.Record.Placed; p == nil || p.How != c.how || c.placed != nil && *p != *was {
			t.Errorf("with %+v it's placed %+v", c.placed, p)
		}
	}
}

// A Claude the user types in a shell is theirs whoever opened that, unless an agent
// moved it, and nothing changes in one that's theirs already.
func TestAClaudeTheUserTypesIsTheirs(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	for _, how := range []string{store.PlacedPlugin, store.PlacedUnknown, store.PlacedUser, store.PlacedMoved} {
		id := usersShellIn(t, srv, one, project)
		was := store.Placed{How: how, At: time.Now().Add(time.Hour).UnixMilli()}
		ts.update(id, func(r *store.TabRecord) bool { r.Placed = &was; return true })
		ts.Hook(id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "s1"})
		p := ts.Get(id).Record.Placed
		switch how {
		case store.PlacedPlugin, store.PlacedUnknown:
			if !p.ByUser() || p.At <= was.At {
				t.Errorf("in one that was %s it's placed %+v", how, p)
			}
		default:
			if p == nil || *p != was {
				t.Errorf("in one that was %s it's placed %+v, want no change", how, p)
			}
		}
	}
}

// Where a shell is all InOut knows of who did it, a plugin is told that shell did: one
// whose Claude has ended still has its step, and the plugin has a rule for the rest.
func TestWhatIsDoneFromAShellIsSaidToBeItsDoing(t *testing.T) {
	srv, ts, project, one, _ := decidesServer(t)
	other, err := srv.work.Create("Till", "", time.Now())
	must(t, err)
	shell := usersShellIn(t, srv, one, project)
	ts.sent(shell, true)

	typed := usersShellIn(t, srv, one, project)
	ts.sentBy(typed, shell)
	ts.sent(typed, true)
	ts.Hook(typed, ts.Get(typed).Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "s1"})

	moved := usersShellIn(t, srv, one, project)
	first := ts.Get(moved).Record.Placed.At
	ts.MoveToProject(moved, other.ID, shell)

	for how, id := range map[string]string{store.PlacedStarted: typed, store.PlacedMoved: moved} {
		if p := placedAs(t, srv, id); p == nil || p.How != how || p.By != shell {
			t.Errorf("a plugin is told %+v, want %s by %q", p, how, shell)
		}
	}
	if at := ts.Get(moved).Record.Placed.At; at <= first {
		t.Errorf("moved at %d, after %d", at, first)
	}
	ts.MoveToProject(moved, project, one)
	if p := placedAs(t, srv, moved); p == nil || p.How != store.PlacedMoved || p.By != one || p.Was != other.ID {
		t.Errorf("moved by a session it's placed %+v", p)
	}
}

// A tab a plugin was told somebody else started asks as itself, as the plugin holds
// it down. One that was there before that was said asks as whoever started it, which
// is whose step it has always gone by.
func TestAPluginIsAskedByATabItHoldsDown(t *testing.T) {
	dir := setup(t)
	msgs := installToolFake(t, nil, []string{"startup"}, map[string]any{"toolResult": json.RawMessage(`{"content":[]}`)})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	must(t, err)
	id, asked := tab.Record.ID, 0
	for what, c := range map[string]struct {
		placed store.Placed
		itself bool
	}{
		"started by it":                  {store.Placed{How: store.PlacedStarted, By: one, At: 500}, true},
		"started by it before":           {store.Placed{How: store.PlacedStarted, By: one, At: store.PlacedBefore}, false},
		"started by a shell":             {store.Placed{How: store.PlacedStarted, By: "shell", At: 500}, true},
		"started, and nobody said by it": {store.Placed{How: store.PlacedUnknown, At: 500}, false},
	} {
		ts.update(id, func(r *store.TabRecord) bool { r.OpenedFor, r.Placed = one, &c.placed; return true })
		if _, fail := rawCall(t, srv, "plugin-tool", id, map[string]any{"tool": "fake_get"}); fail != "" {
			t.Fatal(fail)
		}
		want := one
		if c.itself {
			want = id
		}
		calls := heard(msgs, "mcp/call")
		if asked++; len(calls) != asked || calls[asked-1]["tab"] != want {
			t.Errorf("%s: the plugin heard %v, want the last from %q", what, calls, want)
		}
	}
}

// What a Claude left running in its tab starts another from, once it has ended, and the
// step that tab was given still counts.
func TestWhatAnEndedClaudeLeftStartsIsSaidToBeItsDoing(t *testing.T) {
	srv, ts, _, one, _ := decidesServer(t)
	shell := usersShellIn(t, srv, one, ts.Get(one).Record.ProjectID)
	pid := ts.Get(shell).Term.ProgramPID()
	ts.Hook(shell, pid, claude.Event{Name: "SessionStart", SessionID: "s1"})
	ts.Hook(shell, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "prompt_input_exit"})
	id, fail := opCall(t, srv, "new-tab", shell, map[string]any{"kind": "command", "argv": []string{"sleep", "60"}})
	if fail != "" {
		t.Fatal(fail)
	}
	if p := placedAs(t, srv, id); p == nil || p.How != store.PlacedStarted || p.By != shell {
		t.Errorf("a plugin is told %+v, want started by %q", p, shell)
	}
}
